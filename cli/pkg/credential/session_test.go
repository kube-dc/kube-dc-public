package credential

import (
	"context"
	"crypto/tls"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/shalb/kube-dc/cli/internal/atomicfile"
	"github.com/shalb/kube-dc/cli/internal/auth"
	"github.com/shalb/kube-dc/cli/internal/config"
	"github.com/shalb/kube-dc/cli/internal/testaccess"
	"github.com/shalb/kube-dc/cli/internal/testpki"
)

// The session tests run a TLS stub provider under the host name kube-dc login
// derives (login.example.test), reached through auth.DialContext, with a CA
// of their own. Every other host the CLI tries to reach is recorded and
// refused, so "no credential went to an unintended destination" is checked by
// counting.

const (
	sessServer   = "https://kube-api.example.test:6443"
	sessKeycloak = "https://login.example.test"
	sessRealm    = "acme"
	sessIssuer   = sessKeycloak + "/realms/" + sessRealm
	sessHost     = "login.example.test:443"
	// Sentinels: a refresh or ID token that ever reaches an output or an
	// error message fails the test that finds it.
	refreshSentinel = "REFRESH-SENTINEL-7c1f"
	idSentinel      = "IDTOKEN-SENTINEL-93ab"
)

// stubIDP is a token endpoint for one realm.
type stubIDP struct {
	t      testing.TB
	ca     *testpki.CA
	srv    *httptest.Server
	rotate bool
	// omitRefresh answers without a refresh_token, as a provider that keeps
	// the refresh token does.
	omitRefresh bool
	accessTTL   time.Duration
	sid         string
	// answer, when set, replaces the normal answer.
	answer func(w http.ResponseWriter, r *http.Request) bool
	during func()

	mu       sync.Mutex
	requests int
	seq      int
	valid    map[string]bool
	// presented: every refresh token presented.
	presented []string
}

func newStubIDP(t testing.TB, seed string) *stubIDP {
	t.Helper()
	ca := testpki.NewCA(t, "kube-dc test CA")
	i := &stubIDP{t: t, ca: ca, accessTTL: 15 * time.Minute, sid: "sid-1", valid: map[string]bool{seed: true}}
	i.srv = httptest.NewUnstartedServer(i)
	i.srv.TLS = &tls.Config{Certificates: []tls.Certificate{ca.ServerCert(t, "login.example.test")}}
	i.srv.StartTLS()
	t.Cleanup(i.srv.Close)
	return i
}

func (i *stubIDP) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	i.mu.Lock()
	i.requests++
	i.mu.Unlock()
	if i.during != nil {
		i.during()
	}
	if i.answer != nil && i.answer(w, r) {
		return
	}
	if r.Method != http.MethodPost || r.URL.Path != "/realms/"+sessRealm+"/protocol/openid-connect/token" {
		http.NotFound(w, r)
		return
	}
	if err := r.ParseForm(); err != nil || r.PostForm.Get("grant_type") != "refresh_token" || r.PostForm.Get("client_id") != "kube-dc" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "unsupported_grant_type"})
		return
	}
	i.mu.Lock()
	defer i.mu.Unlock()
	presented := r.PostForm.Get("refresh_token")
	i.presented = append(i.presented, presented)
	if !i.valid[presented] {
		writeJSON(w, http.StatusBadRequest, map[string]any{
			"error": "invalid_grant", "error_description": "Token is not active " + presented,
		})
		return
	}
	i.seq++
	body := map[string]any{
		"access_token": sessionAccessToken(i.seq, time.Now().Add(i.accessTTL), i.sid),
		"token_type":   "Bearer",
		"expires_in":   int(i.accessTTL.Seconds()),
		"id_token":     fmt.Sprintf("%s-%d", idSentinel, i.seq),
	}
	if !i.omitRefresh {
		next := fmt.Sprintf("%s-%d", refreshSentinel, i.seq)
		if i.rotate {
			delete(i.valid, presented)
		}
		i.valid[next] = true
		body["refresh_token"] = next
	}
	writeJSON(w, http.StatusOK, body)
}

func (i *stubIDP) count() int {
	i.mu.Lock()
	defer i.mu.Unlock()
	return i.requests
}

// sessionAccessToken builds an unsigned JWT-shaped access token with the
// claims kube-dc session checks.
func sessionAccessToken(serial int, expiry time.Time, sid string) string {
	enc := func(v any) string {
		b, _ := json.Marshal(v)
		return base64.RawURLEncoding.EncodeToString(b)
	}
	claims := map[string]any{
		"jti": fmt.Sprintf("access-%d", serial), "exp": expiry.Unix(), "iat": time.Now().Unix(),
		"iss": sessIssuer, "azp": "kube-dc", "typ": "Bearer", "aud": []string{"kube-dc", "account"},
		"sub": "user-1", "org": sessRealm, "email": "dev@example.test",
	}
	if sid != "" {
		claims["sid"] = sid
	}
	return enc(map[string]any{"alg": "none"}) + "." + enc(claims) + ".unsigned"
}

// dialStub routes the provider's host name to the stub and records every
// other destination, which it refuses.
type dialStub struct {
	mu    sync.Mutex
	other []string
}

func (d *dialStub) install(t testing.TB, stubAddr string) {
	t.Helper()
	prev := auth.DialContext
	auth.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
		if addr == sessHost {
			return (&net.Dialer{}).DialContext(ctx, network, stubAddr)
		}
		d.mu.Lock()
		d.other = append(d.other, addr)
		d.mu.Unlock()
		return nil, &net.OpError{Op: "dial", Net: network, Err: errors.New("refused by test")}
	}
	t.Cleanup(func() { auth.DialContext = prev })
}

func (d *dialStub) others() []string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return append([]string(nil), d.other...)
}

type sessionFixture struct {
	idp     *stubIDP
	dial    *dialStub
	mgr     *config.CredentialsManager
	p       *Provider
	home    string
	options SessionOptions
}

// newSessionFixture signs in (realm acme on example.test, with the stub's CA)
// with an access token that expires in accessLeft.
func newSessionFixture(t *testing.T, accessLeft time.Duration) *sessionFixture {
	t.Helper()
	const seed = refreshSentinel + "-0"
	idp := newStubIDP(t, seed)
	dial := &dialStub{}
	dial.install(t, idp.srv.Listener.Addr().String())
	home := t.TempDir()
	testaccess.Private(t, home)
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	mgr, err := config.NewCredentialsManager()
	if err != nil {
		t.Fatal(err)
	}
	mgr.LockWait = 2 * time.Second
	f := &sessionFixture{idp: idp, dial: dial, mgr: mgr, p: &Provider{credMgr: mgr}, home: home,
		options: SessionOptions{Server: sessServer, Realm: sessRealm, MinValid: DefaultMinValid, ApprovedCA: []string{idp.ca.SHA256}}}
	f.login(t, seed, accessLeft, config.NewGeneration())
	return f
}

// login stores a sign-in as kube-dc login does.
func (f *sessionFixture) login(t *testing.T, refresh string, accessLeft time.Duration, generation string) {
	t.Helper()
	exp := time.Now().Add(accessLeft)
	if err := f.mgr.Save(&config.Credentials{
		Server: sessServer, KeycloakURL: sessKeycloak, Realm: sessRealm, ClientID: "kube-dc",
		AccessToken: sessionAccessToken(0, exp, f.idp.sid), RefreshToken: refresh, IDToken: idSentinel + "-0",
		AccessTokenExpiry: exp, RefreshTokenExpiry: time.Now().Add(30 * 24 * time.Hour),
		CACert: f.idp.ca.PEM, Generation: generation,
	}); err != nil {
		t.Fatal(err)
	}
}

// share marks the stored sign-in as desktop-shared, as session token does.
func (f *sessionFixture) share(t *testing.T) {
	t.Helper()
	snap, err := f.mgr.RealmSnapshot(sessServer, sessRealm)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.mgr.Strict().MarkShared(snap); err != nil {
		t.Fatal(err)
	}
}

func (f *sessionFixture) record(t *testing.T) *config.Credentials {
	t.Helper()
	c, err := f.mgr.LoadForRealm(sessServer, sessRealm)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func (f *sessionFixture) edit(t *testing.T, change func(*config.Credentials)) {
	t.Helper()
	c := f.record(t)
	change(c)
	if err := f.mgr.Save(c); err != nil {
		t.Fatal(err)
	}
}

func sessionKind(err error) (SessionErrorKind, bool) {
	var se *SessionError
	if errors.As(err, &se) {
		return se.Kind, true
	}
	return 0, false
}

func assertNoSecrets(t *testing.T, where string, texts ...string) {
	t.Helper()
	for _, s := range texts {
		if strings.Contains(s, refreshSentinel) || strings.Contains(s, idSentinel) {
			t.Errorf("%s contains a refresh or ID token: %q", where, s)
		}
	}
}

func TestSessionTokenReturnsTheStoredTokenWithItsFacts(t *testing.T) {
	f := newSessionFixture(t, 10*time.Minute)
	s, err := f.p.SessionToken(context.Background(), f.options)
	if err != nil {
		t.Fatal(err)
	}
	stored := f.record(t)
	if s.AccessToken != stored.AccessToken || s.APIVersion != SessionAPIVersion || s.Kind != "SessionToken" ||
		s.Issuer != sessIssuer || s.ClientID != "kube-dc" || s.Organization != sessRealm || s.Realm != sessRealm ||
		s.Subject != "user-1" || s.Generation != stored.Generation || s.State != SessionActive ||
		!strings.HasPrefix(s.Revision, "r1.") || !strings.HasPrefix(s.ProviderSession, "ps1.") {
		t.Fatalf("unexpected session: %+v", s)
	}
	if want := stored.AccessTokenExpiry.UTC().Format(time.RFC3339); s.ExpiresAt != want {
		t.Errorf("expiresAt %s, want %s", s.ExpiresAt, want)
	}
	out, _ := json.Marshal(s)
	assertNoSecrets(t, "output", string(out))
	if n := f.idp.count(); n != 0 {
		t.Errorf("a valid token made %d provider requests", n)
	}
	st, err := f.p.SessionStatus(f.options)
	if err != nil || st.AccessToken != "" || st.Revision != s.Revision || st.Kind != "SessionStatus" {
		t.Fatalf("status: %+v, %v", st, err)
	}
}

func TestSessionRefusesRecordsItMustNotUseWithoutARequest(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(t *testing.T, f *sessionFixture)
		opts   func(*SessionOptions)
		want   SessionErrorKind
	}{
		{name: "insecure", change: func(t *testing.T, f *sessionFixture) {
			f.edit(t, func(c *config.Credentials) { c.Insecure = true })
		}},
		{name: "another Keycloak address", change: func(t *testing.T, f *sessionFixture) {
			f.edit(t, func(c *config.Credentials) { c.KeycloakURL = "https://login.attacker.test" })
		}},
		{name: "another client", change: func(t *testing.T, f *sessionFixture) {
			f.edit(t, func(c *config.Credentials) { c.ClientID = "kube-dc-admin" })
		}},
		{name: "stored CA other than the approved one", opts: func(o *SessionOptions) {
			o.ApprovedCA = []string{strings.Repeat("ab", 32)}
		}},
		{name: "approved CA but the record uses system trust", change: func(t *testing.T, f *sessionFixture) {
			f.edit(t, func(c *config.Credentials) { c.CACert = "" })
		}},
		{name: "a stored CA but none approved", opts: func(o *SessionOptions) { o.ApprovedCA = nil }},
		{name: "legacy record without a realm", want: SessionFailed, change: func(t *testing.T, f *sessionFixture) {
			c := f.record(t)
			if err := f.mgr.Delete(sessServer); err != nil {
				t.Fatal(err)
			}
			c.Realm = ""
			if err := f.mgr.Save(c); err != nil {
				t.Fatal(err)
			}
		}},
		{name: "a record for another realm on the same server", want: SessionNotSignedIn, change: func(t *testing.T, f *sessionFixture) {
			c := f.record(t)
			if err := f.mgr.Delete(sessServer); err != nil {
				t.Fatal(err)
			}
			c.Realm = "beta"
			if err := f.mgr.Save(c); err != nil {
				t.Fatal(err)
			}
		}},
		{name: "server URL that login does not write", opts: func(o *SessionOptions) { o.Server = "https://kube-api.example.test:6443/" }},
		{name: "server URL without the kube-api host", opts: func(o *SessionOptions) { o.Server = "https://example.test:6443" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// Expired, so that anything that got past the checks would renew.
			f := newSessionFixture(t, -time.Minute)
			if tc.change != nil {
				tc.change(t, f)
			}
			opts := f.options
			if tc.opts != nil {
				tc.opts(&opts)
			}
			for _, run := range []func() error{
				func() error { _, err := f.p.SessionToken(context.Background(), opts); return err },
				func() error { _, err := f.p.SessionStatus(opts); return err },
			} {
				err := run()
				kind, ok := sessionKind(err)
				if !ok || kind != tc.want {
					t.Fatalf("got %v (kind %v), want kind %v", err, kind, tc.want)
				}
				assertNoSecrets(t, "error", err.Error())
			}
			if n := f.idp.count(); n != 0 || len(f.dial.others()) != 0 {
				t.Errorf("refused record made %d provider requests and dialled %v", n, f.dial.others())
			}
		})
	}
}

func TestSessionRevisionAndGeneration(t *testing.T) {
	f := newSessionFixture(t, 10*time.Minute)
	first, err := f.p.SessionStatus(f.options)
	if err != nil {
		t.Fatal(err)
	}
	again, _ := f.p.SessionStatus(f.options)
	if again.Revision != first.Revision {
		t.Fatal("two reads of an unchanged record gave different revisions")
	}

	// A forced renewal: new revision, same generation.
	opts := f.options
	opts.Force, opts.ExpectRevision = true, first.Revision
	renewed, err := f.p.SessionToken(context.Background(), opts)
	if err != nil {
		t.Fatal(err)
	}
	if renewed.Revision == first.Revision || renewed.Generation != first.Generation || f.idp.count() != 1 {
		t.Fatalf("refresh: revision %s -> %s, generation %s -> %s, %d requests", first.Revision, renewed.Revision, first.Generation, renewed.Generation, f.idp.count())
	}
	if renewed.ProviderSession != first.ProviderSession {
		t.Error("the provider session changed on a refresh")
	}

	// A new login that reuses the provider session (same sid): new
	// generation, new revision, same providerSession.
	f.login(t, refreshSentinel+"-1", 10*time.Minute, config.NewGeneration())
	relogin, err := f.p.SessionStatus(f.options)
	if err != nil {
		t.Fatal(err)
	}
	if relogin.Generation == renewed.Generation || relogin.Revision == renewed.Revision || relogin.ProviderSession != renewed.ProviderSession {
		t.Fatalf("new login: generation %s -> %s, revision %s -> %s", renewed.Generation, relogin.Generation, renewed.Revision, relogin.Revision)
	}

	// With the old generation expected, the replacement is neither renewed
	// nor deleted.
	before := f.idp.count()
	opts = f.options
	opts.ExpectGeneration = renewed.Generation
	opts.Force, opts.ExpectRevision = true, relogin.Revision
	if _, err := f.p.SessionToken(context.Background(), opts); err == nil {
		t.Fatal("a replaced record was served")
	} else if kind, _ := sessionKind(err); kind != SessionReplaced {
		t.Fatalf("got %v, want replaced", err)
	}
	if _, err := f.p.SessionStatus(opts); err == nil {
		t.Fatal("status served a replaced record")
	}
	if now, err := f.p.SessionStatus(f.options); err != nil || now.Revision != relogin.Revision || f.idp.count() != before {
		t.Fatalf("the replacement was changed or renewed: %v", err)
	}

	// Logout: not signed in.
	if err := f.mgr.Delete(sessServer); err != nil {
		t.Fatal(err)
	}
	if _, err := f.p.SessionStatus(f.options); err == nil {
		t.Fatal("status after logout")
	} else if kind, _ := sessionKind(err); kind != SessionNotSignedIn {
		t.Fatalf("after logout: %v", err)
	}

	// A record an older kube-dc wrote (no generation) is "replaced" for the
	// session commands; kubectl keeps using it.
	f.login(t, refreshSentinel+"-1", 10*time.Minute, "")
	if _, err := f.p.SessionStatus(f.options); err == nil {
		t.Fatal("status served a record without a generation")
	} else if kind, _ := sessionKind(err); kind != SessionReplaced {
		t.Fatalf("record without a generation: %v", err)
	}
	if _, err := f.p.SessionToken(context.Background(), f.options); err == nil {
		t.Fatal("token served a record without a generation")
	} else if kind, _ := sessionKind(err); kind != SessionReplaced {
		t.Fatalf("token for a record without a generation: %v", err)
	}
	if _, err := f.p.GetCredentialForRealm(sessServer, sessRealm); err != nil {
		t.Fatalf("kubectl cannot use a record without a generation: %v", err)
	}
	if n := f.idp.count(); n != 1 {
		t.Errorf("status made provider requests: %d in total, want the one forced renewal", n)
	}
}

func TestSessionOutcomeOrdering(t *testing.T) {
	t.Run("a replacement with another CA is replaced, not refused", func(t *testing.T) {
		f := newSessionFixture(t, 10*time.Minute)
		old, _ := f.p.SessionStatus(f.options)
		f.login(t, refreshSentinel+"-n", 10*time.Minute, config.NewGeneration())
		f.edit(t, func(c *config.Credentials) { c.CACert = testpki.NewCA(t, "other").PEM })
		opts := f.options
		opts.ExpectGeneration = old.Generation
		if _, err := f.p.SessionStatus(opts); err == nil {
			t.Fatal("served")
		} else if kind, _ := sessionKind(err); kind != SessionReplaced {
			t.Fatalf("got %v", err)
		}
	})
	t.Run("no refresh token is not a confirmed end", func(t *testing.T) {
		f := newSessionFixture(t, -time.Minute)
		f.edit(t, func(c *config.Credentials) { c.RefreshToken = "" })
		_, err := f.p.SessionToken(context.Background(), f.options)
		if kind, _ := sessionKind(err); kind != SessionFailed {
			t.Fatalf("got %v", err)
		}
	})
	t.Run("a legacy file does not hide that a named login is gone", func(t *testing.T) {
		f := newSessionFixture(t, -time.Minute)
		c := f.record(t)
		f.options.ExpectGeneration = c.Generation
		if err := f.mgr.Delete(sessServer); err != nil {
			t.Fatal(err)
		}
		c.Realm = ""
		if err := f.mgr.Save(c); err != nil { // the legacy file
			t.Fatal(err)
		}
		_, err := f.p.SessionStatus(f.options)
		if kind, _ := sessionKind(err); kind != SessionNotSignedIn {
			t.Fatalf("got %v", err)
		}
	})
	t.Run("a legacy file for another realm does not hide not-signed-in", func(t *testing.T) {
		f := newSessionFixture(t, -time.Minute)
		c := f.record(t)
		if err := f.mgr.Delete(sessServer); err != nil {
			t.Fatal(err)
		}
		c.Realm = ""
		if err := f.mgr.Save(c); err != nil { // the legacy file
			t.Fatal(err)
		}
		// The legacy file names another realm of the same server.
		data, _ := os.ReadFile(filepath.Join(f.home, ".kube-dc", "credentials", legacyName(t, f)))
		var m map[string]any
		_ = json.Unmarshal(data, &m)
		m["realm"] = "beta"
		data, _ = json.Marshal(m)
		if err := os.WriteFile(filepath.Join(f.home, ".kube-dc", "credentials", legacyName(t, f)), data, 0600); err != nil {
			t.Fatal(err)
		}
		_, err := f.p.SessionStatus(f.options)
		if kind, _ := sessionKind(err); kind != SessionNotSignedIn {
			t.Fatalf("got %v", err)
		}
	})
}

func legacyName(t *testing.T, f *sessionFixture) string {
	t.Helper()
	matches, _ := filepath.Glob(filepath.Join(f.home, ".kube-dc", "credentials", "*.json"))
	for _, m := range matches {
		if !strings.Contains(filepath.Base(m), "-") {
			return filepath.Base(m)
		}
	}
	t.Fatal("no legacy file")
	return ""
}

// kubectl's credential plugin does not hand out a renewed token of a
// desktop-shared sign-in that it could not store: with a rotating provider the next call would present a retired
// refresh token after this one reported success.
func TestCredentialPluginRefusesAnUnstoredRenewal(t *testing.T) {
	f := newSessionFixture(t, -time.Minute)
	f.share(t)
	refuse, allow := testaccess.RefuseNewFiles(t, filepath.Join(f.home, ".kube-dc", "credentials"))
	f.idp.during = refuse
	cred, err := f.p.GetCredentialForRealm(sessServer, sessRealm)
	allow()
	if err == nil || cred != nil {
		t.Fatal("the plugin handed out a token it did not store")
	}
	assertNoSecrets(t, "error", err.Error())
}

func TestSessionMinValid(t *testing.T) {
	for _, tc := range []struct {
		left     time.Duration
		minValid time.Duration
		requests int
	}{
		{left: 30 * time.Second, minValid: 60 * time.Second, requests: 1},
		{left: 10 * time.Minute, minValid: 60 * time.Second, requests: 0},
		{left: 10 * time.Minute, minValid: 5 * time.Minute, requests: 0},
		{left: 4 * time.Minute, minValid: 5 * time.Minute, requests: 1},
	} {
		t.Run(fmt.Sprintf("%s left, min %s", tc.left, tc.minValid), func(t *testing.T) {
			f := newSessionFixture(t, tc.left)
			opts := f.options
			opts.MinValid = tc.minValid
			if _, err := f.p.SessionToken(context.Background(), opts); err != nil {
				t.Fatal(err)
			}
			if n := f.idp.count(); n != tc.requests {
				t.Errorf("%d provider requests, want %d", n, tc.requests)
			}
		})
	}
	f := newSessionFixture(t, time.Hour)
	for _, bad := range []time.Duration{-time.Second, 5*time.Minute + time.Second} {
		opts := f.options
		opts.MinValid = bad
		if _, err := f.p.SessionToken(context.Background(), opts); err == nil {
			t.Errorf("--min-valid %s accepted", bad)
		}
	}
}

func TestSessionFailureKinds(t *testing.T) {
	t.Run("no file", func(t *testing.T) {
		f := newSessionFixture(t, -time.Minute)
		if err := f.mgr.Delete(sessServer); err != nil {
			t.Fatal(err)
		}
		_, err := f.p.SessionToken(context.Background(), f.options)
		if kind, _ := sessionKind(err); kind != SessionNotSignedIn {
			t.Fatalf("got %v", err)
		}
	})
	t.Run("invalid_grant ends the session, also for the next run", func(t *testing.T) {
		f := newSessionFixture(t, -time.Minute)
		f.idp.valid = map[string]bool{} // the provider no longer knows the grant
		_, err := f.p.SessionToken(context.Background(), f.options)
		if kind, _ := sessionKind(err); kind != SessionEnded {
			t.Fatalf("got %v", err)
		}
		assertNoSecrets(t, "error", err.Error())
		st, err := f.p.SessionStatus(f.options)
		if err != nil || st.State != SessionEndedState {
			t.Fatalf("status after invalid_grant: %+v, %v", st, err)
		}
		before := f.idp.count()
		if _, err := f.p.SessionToken(context.Background(), f.options); err == nil {
			t.Fatal("an ended session was served")
		} else if kind, _ := sessionKind(err); kind != SessionEnded {
			t.Fatalf("second run: %v", err)
		}
		// The credential plugin respects it too.
		if _, err := f.p.GetCredentialForRealm(sessServer, sessRealm); err == nil {
			t.Fatal("kubectl's plugin used an ended session")
		}
		if f.idp.count() != before {
			t.Error("an ended session made provider requests")
		}
		// A new login supersedes the ended snapshot.
		f.idp.valid[refreshSentinel+"-new"] = true
		f.login(t, refreshSentinel+"-new", -time.Minute, config.NewGeneration())
		if _, err := f.p.SessionToken(context.Background(), f.options); err != nil {
			t.Fatalf("after a new login: %v", err)
		}
	})
	t.Run("closed port is retryable and keeps the record", func(t *testing.T) {
		f := newSessionFixture(t, -time.Minute)
		addr := f.idp.srv.Listener.Addr().String()
		f.idp.srv.Close()
		f.dial.install(t, addr)
		before := f.record(t)
		_, err := f.p.SessionToken(context.Background(), f.options)
		if kind, _ := sessionKind(err); kind != SessionRetryable {
			t.Fatalf("got %v", err)
		}
		if after := f.record(t); after.RefreshToken != before.RefreshToken || after.AccessToken != before.AccessToken {
			t.Error("a failed renewal changed the record")
		}
	})
	for _, status := range []int{http.StatusTooManyRequests, http.StatusServiceUnavailable} {
		t.Run(fmt.Sprintf("HTTP %d is retryable", status), func(t *testing.T) {
			f := newSessionFixture(t, -time.Minute)
			f.idp.answer = func(w http.ResponseWriter, r *http.Request) bool {
				writeJSON(w, status, map[string]any{"error": "temporarily_unavailable", "error_description": refreshSentinel})
				return true
			}
			_, err := f.p.SessionToken(context.Background(), f.options)
			if kind, _ := sessionKind(err); kind != SessionRetryable {
				t.Fatalf("got %v", err)
			}
			assertNoSecrets(t, "error", err.Error())
		})
	}
	t.Run("an error answer is never quoted", func(t *testing.T) {
		f := newSessionFixture(t, -time.Minute)
		f.idp.answer = func(w http.ResponseWriter, r *http.Request) bool {
			r.ParseForm()
			writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "invalid_client", "error_description": "bad " + r.PostForm.Get("refresh_token")})
			return true
		}
		_, err := f.p.SessionToken(context.Background(), f.options)
		if kind, _ := sessionKind(err); kind != SessionFailed {
			t.Fatalf("got %v", err)
		}
		assertNoSecrets(t, "error", err.Error())
	})
}

func TestSessionRefusesRedirects(t *testing.T) {
	f := newSessionFixture(t, -time.Minute)
	var elsewhere int
	var mu sync.Mutex
	target := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		elsewhere++
		mu.Unlock()
	}))
	defer target.Close()
	for _, code := range []int{http.StatusTemporaryRedirect, http.StatusPermanentRedirect, http.StatusFound} {
		f.idp.answer = func(w http.ResponseWriter, r *http.Request) bool {
			http.Redirect(w, r, target.URL+"/token", code)
			return true
		}
		_, err := f.p.SessionToken(context.Background(), f.options)
		if err == nil {
			t.Fatalf("HTTP %d: a redirected renewal succeeded", code)
		}
		assertNoSecrets(t, "error", err.Error())
	}
	if elsewhere != 0 || len(f.dial.others()) != 0 {
		t.Errorf("the redirect target was contacted: %d requests, dialled %v", elsewhere, f.dial.others())
	}
	// The credential plugin's refresh does not follow one either.
	if _, err := f.p.GetCredentialForRealm(sessServer, sessRealm); err == nil {
		t.Fatal("the plugin followed a redirect")
	}
	if elsewhere != 0 || len(f.dial.others()) != 0 {
		t.Errorf("the plugin contacted the redirect target")
	}
}

func TestSessionChecksTheRecordAgainUnderTheLock(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(t *testing.T, f *sessionFixture)
		want   SessionErrorKind
	}{
		{name: "replaced by a record for another provider", want: SessionFailed, change: func(t *testing.T, f *sessionFixture) {
			f.edit(t, func(c *config.Credentials) { c.KeycloakURL = "https://login.attacker.test" })
		}},
		{name: "replaced by a login of another generation", want: SessionReplaced, change: func(t *testing.T, f *sessionFixture) {
			f.login(t, refreshSentinel+"-other", -time.Minute, config.NewGeneration())
		}},
		{name: "signed out", want: SessionNotSignedIn, change: func(t *testing.T, f *sessionFixture) {
			if err := f.mgr.Delete(sessServer); err != nil {
				t.Fatal(err)
			}
		}},
		{name: "renewed by another process", change: func(t *testing.T, f *sessionFixture) {
			f.edit(t, func(c *config.Credentials) {
				exp := time.Now().Add(10 * time.Minute)
				c.AccessToken, c.AccessTokenExpiry = sessionAccessToken(99, exp, f.idp.sid), exp
			})
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newSessionFixture(t, -time.Minute)
			st, _ := f.p.SessionStatus(f.options)
			opts := f.options
			opts.ExpectGeneration = st.Generation
			prev := beforeSessionLockHook
			beforeSessionLockHook = func() { tc.change(t, f) }
			defer func() { beforeSessionLockHook = prev }()
			s, err := f.p.SessionToken(context.Background(), opts)
			if tc.name == "renewed by another process" {
				if err != nil || s.AccessToken != f.record(t).AccessToken {
					t.Fatalf("the renewal of another process was not used: %v", err)
				}
			} else if kind, ok := sessionKind(err); !ok || kind != tc.want {
				t.Fatalf("got %v, want kind %v", err, tc.want)
			}
			if n := f.idp.count(); n != 0 || len(f.dial.others()) != 0 {
				t.Errorf("%d provider requests, dialled %v", n, f.dial.others())
			}
		})
	}
}

// The lock is held by another process while a renewal waits; meanwhile the
// caller withdraws its approval, the cloud's record is switched, the person
// signs out, or --not-after passes. None of them makes a provider request
// after the lock is released.
func TestSessionWaitsAtTheLockAndChecksAfterwards(t *testing.T) {
	for _, tc := range []struct {
		name   string
		opts   func(*SessionOptions)
		change func(t *testing.T, f *sessionFixture)
	}{
		{name: "approval withdrawn", opts: func(o *SessionOptions) {
			o.Gate = func(context.Context, RenewalRequest) bool { return false }
		}},
		{name: "not-after passed", opts: func(o *SessionOptions) {
			o.NotAfter = time.Now().Add(300 * time.Millisecond)
		}},
		{name: "signed out", change: func(t *testing.T, f *sessionFixture) {
			if err := os.Remove(filepath.Join(f.home, ".kube-dc", "credentials", filepathOf(t, f))); err != nil {
				t.Fatal(err)
			}
		}},
		{name: "cloud switched", change: func(t *testing.T, f *sessionFixture) {
			f.editUnlocked(t, func(c *config.Credentials) { c.KeycloakURL = "https://login.other.test" })
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newSessionFixture(t, -time.Minute)
			snap, err := f.mgr.RealmSnapshot(sessServer, sessRealm)
			if err != nil {
				t.Fatal(err)
			}
			release, err := f.mgr.LockSnapshot(snap, time.Time{})
			if err != nil {
				t.Fatal(err)
			}
			opts := f.options
			if tc.opts != nil {
				tc.opts(&opts)
			}
			done := make(chan error, 1)
			go func() { _, err := f.p.SessionToken(context.Background(), opts); done <- err }()
			time.Sleep(500 * time.Millisecond)
			if tc.change != nil {
				tc.change(t, f)
			}
			release()
			if err := <-done; err == nil {
				t.Fatal("the renewal went ahead")
			}
			if n := f.idp.count(); n != 0 {
				t.Errorf("%d provider requests after the lock was released", n)
			}
		})
	}
	t.Run("lock contention is retryable", func(t *testing.T) {
		f := newSessionFixture(t, -time.Minute)
		f.mgr.LockWait = 100 * time.Millisecond
		snap, _ := f.mgr.RealmSnapshot(sessServer, sessRealm)
		release, err := f.mgr.LockSnapshot(snap, time.Time{})
		if err != nil {
			t.Fatal(err)
		}
		defer release()
		_, err = f.p.SessionToken(context.Background(), f.options)
		if kind, _ := sessionKind(err); kind != SessionRetryable || f.idp.count() != 0 {
			t.Fatalf("got %v and %d requests", err, f.idp.count())
		}
	})
}

func filepathOf(t *testing.T, f *sessionFixture) string {
	t.Helper()
	s, err := f.mgr.RealmSnapshot(sessServer, sessRealm)
	if err != nil {
		t.Fatal(err)
	}
	return filepath.Base(s.Path)
}

// editUnlocked rewrites the record without the lock, as a writer that gave up
// waiting for it does (Save does not take the lock).
func (f *sessionFixture) editUnlocked(t *testing.T, change func(*config.Credentials)) {
	t.Helper()
	f.edit(t, change)
}

func TestSessionGateAllowsOneRequest(t *testing.T) {
	f := newSessionFixture(t, -time.Minute)
	var asked []RenewalRequest
	opts := f.options
	opts.Gate = func(_ context.Context, r RenewalRequest) bool { asked = append(asked, r); return true }
	st, _ := f.p.SessionStatus(f.options)
	if _, err := f.p.SessionToken(context.Background(), opts); err != nil {
		t.Fatal(err)
	}
	if len(asked) != 1 || asked[0].Revision != st.Revision || asked[0].Generation != st.Generation || f.idp.count() != 1 {
		t.Fatalf("gate asked %v, %d requests", asked, f.idp.count())
	}
}

func TestSessionForceReusesANewerRevision(t *testing.T) {
	f := newSessionFixture(t, 10*time.Minute)
	old, _ := f.p.SessionStatus(f.options)
	// Another process renewed meanwhile.
	f.edit(t, func(c *config.Credentials) {
		exp := time.Now().Add(14 * time.Minute)
		c.AccessToken, c.AccessTokenExpiry = sessionAccessToken(42, exp, f.idp.sid), exp
	})
	opts := f.options
	opts.Force, opts.ExpectRevision = true, old.Revision
	s, err := f.p.SessionToken(context.Background(), opts)
	if err != nil || s.Revision == old.Revision || f.idp.count() != 0 {
		t.Fatalf("force with a newer revision: %v, %d requests", err, f.idp.count())
	}
	opts.ExpectRevision = s.Revision
	if _, err := f.p.SessionToken(context.Background(), opts); err != nil || f.idp.count() != 1 {
		t.Fatalf("force of the current revision: %v, %d requests", err, f.idp.count())
	}
	opts.ExpectRevision = ""
	if _, err := f.p.SessionToken(context.Background(), opts); err == nil {
		t.Fatal("--force without --expect-revision accepted")
	}
}

// A provider that keeps refresh tokens (it omits refresh_token on success):
// two successive expiries, one through kube-dc session and one through the
// credential plugin as a terminal would, renew without a new sign-in.
func TestSessionKeepsTheRefreshTokenAProviderOmits(t *testing.T) {
	f := newSessionFixture(t, -time.Minute)
	f.idp.omitRefresh = true
	seed := f.record(t).RefreshToken
	if _, err := f.p.SessionToken(context.Background(), f.options); err != nil {
		t.Fatal(err)
	}
	if got := f.record(t).RefreshToken; got != seed {
		t.Fatalf("refresh token changed to %q", got)
	}
	f.edit(t, func(c *config.Credentials) { c.AccessTokenExpiry = time.Now().Add(-time.Minute) })
	// A new process (an app restart) through the plugin path.
	p2, err := NewProvider()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p2.GetCredentialForRealm(sessServer, sessRealm); err != nil {
		t.Fatal(err)
	}
	if got := f.record(t).RefreshToken; got != seed || f.idp.count() != 2 {
		t.Fatalf("after the plugin's refresh: refresh token %q, %d requests", got, f.idp.count())
	}
}

// A forced renewal of an unexpired token whose answer is lost after the
// provider rotated the grant leaves the snapshot unresolved: status says so,
// and neither kube-dc session token nor the credential plugin hands out the
// cached bearer before a renewal settles it. Each entry point is checked on a
// snapshot of its own: it must itself go to the provider, not return the
// still-valid bearer.
func TestSessionUnresolvedRenewal(t *testing.T) {
	for _, tc := range []struct {
		name string
		drop func(w http.ResponseWriter)
	}{
		{name: "the connection is dropped after the request", drop: func(w http.ResponseWriter) {
			conn, _, err := w.(http.Hijacker).Hijack()
			if err == nil {
				conn.Close()
			}
		}},
		{name: "a proxy answers 502 after the provider rotated", drop: func(w http.ResponseWriter) {
			w.WriteHeader(http.StatusBadGateway)
		}},
		{name: "a malformed 200", drop: func(w http.ResponseWriter) {
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("<html>"))
		}},
	} {
		for _, entry := range []string{"session token", "credential plugin"} {
			t.Run(tc.name+", then "+entry, func(t *testing.T) {
				f := newSessionFixture(t, 10*time.Minute)
				f.idp.rotate = true
				st, _ := f.p.SessionStatus(f.options)
				cached := f.record(t).AccessToken
				f.idp.answer = func(w http.ResponseWriter, r *http.Request) bool {
					// The provider handles the grant (rotating it), then
					// the answer is lost on the way back.
					r.ParseForm()
					f.idp.mu.Lock()
					delete(f.idp.valid, r.PostForm.Get("refresh_token"))
					f.idp.mu.Unlock()
					tc.drop(w)
					return true
				}
				opts := f.options
				opts.Force, opts.ExpectRevision = true, st.Revision
				if _, err := f.p.SessionToken(context.Background(), opts); err == nil {
					t.Fatal("renewal succeeded")
				}
				f.idp.answer = nil
				if now, err := f.p.SessionStatus(f.options); err != nil || now.State != SessionUnresolved || now.Revision != st.Revision {
					t.Fatalf("status: %+v, %v", now, err)
				}
				before := f.idp.count()
				var got string
				var err error
				if entry == "session token" {
					var s *Session
					if s, err = f.p.SessionToken(context.Background(), f.options); s != nil {
						got = s.AccessToken
					}
				} else {
					var c *ExecCredential
					if c, err = f.p.GetCredentialForRealm(sessServer, sessRealm); c != nil {
						got = c.Status.Token
					}
				}
				if err == nil || got == cached {
					t.Fatalf("%s handed out the in-doubt bearer", entry)
				}
				if f.idp.count() != before+1 {
					t.Fatalf("%s did not settle the doubt with the provider", entry)
				}
				if now, _ := f.p.SessionStatus(f.options); now.State != SessionEndedState {
					t.Fatalf("state after the rotated grant was refused: %s", now.State)
				}
			})
		}
	}
}

// A provider that cannot be reached keeps an unresolved snapshot unresolved,
// and a renewal that succeeds settles it.
func TestSessionUnresolvedSettlesOnRenewal(t *testing.T) {
	f := newSessionFixture(t, 10*time.Minute)
	st, _ := f.p.SessionStatus(f.options)
	snap, _ := f.mgr.RealmSnapshot(sessServer, sessRealm)
	if err := f.mgr.RecordSessionState(snap, config.StatePending); err != nil {
		t.Fatal(err)
	}
	addr := f.idp.srv.Listener.Addr().String()
	f.dial.install(t, "127.0.0.1:1")
	if _, err := f.p.SessionToken(context.Background(), f.options); err == nil {
		t.Fatal("the in-doubt bearer was handed out")
	}
	if now, _ := f.p.SessionStatus(f.options); now.State != SessionUnresolved {
		t.Fatalf("an unreachable provider settled the doubt: %s", now.State)
	}
	f.dial.install(t, addr)
	s, err := f.p.SessionToken(context.Background(), f.options)
	if err != nil || s.State != SessionActive || s.Revision == st.Revision {
		t.Fatalf("after settling: %+v, %v", s, err)
	}
	if now, _ := f.p.SessionStatus(f.options); now.State != SessionActive {
		t.Fatalf("state after settling: %s", now.State)
	}
}

// untilDeadline is time enough to get to the request: files are slow to write
// on Windows.
func untilDeadline() time.Duration {
	if runtime.GOOS == "windows" {
		return 3 * time.Second
	}
	return 300 * time.Millisecond
}

// The gate answers after --not-after: no request, and the pending state the
// run recorded for the still-valid token is withdrawn.
func TestSessionDeadlineIsCheckedRightBeforeTheRequest(t *testing.T) {
	f := newSessionFixture(t, 10*time.Minute)
	st, _ := f.p.SessionStatus(f.options)
	opts := f.options
	opts.Force, opts.ExpectRevision = true, st.Revision
	opts.NotAfter = time.Now().Add(untilDeadline())
	var sawPending bool
	opts.Gate = func(ctx context.Context, _ RenewalRequest) bool {
		now, _ := f.p.SessionStatus(f.options)
		sawPending = now.State == SessionUnresolved
		<-ctx.Done() // the deadline ends the gate's wait
		return true
	}
	if _, err := f.p.SessionToken(context.Background(), opts); err == nil {
		t.Fatal("the renewal went ahead after --not-after")
	}
	if !sawPending {
		t.Error("the gate was asked before the pending state was recorded")
	}
	if n := f.idp.count(); n != 0 {
		t.Errorf("%d provider requests after --not-after", n)
	}
	if now, _ := f.p.SessionStatus(f.options); now.State != SessionActive {
		t.Errorf("a renewal that sent nothing left the state %s", now.State)
	}
}

// A request in flight at --not-after is cut off by it.
func TestSessionDeadlineBoundsTheRequest(t *testing.T) {
	f := newSessionFixture(t, -time.Minute)
	received := make(chan struct{}, 1)
	f.idp.during = func() { received <- struct{}{}; time.Sleep(untilDeadline() + 2*time.Second) }
	opts := f.options
	opts.NotAfter = time.Now().Add(untilDeadline())
	_, err := f.p.SessionToken(context.Background(), opts)
	select {
	case <-received:
	default:
		t.Fatal("the request never reached the provider")
	}
	if err == nil {
		t.Fatal("a renewal answered after --not-after was handed out")
	}
	if late := time.Since(opts.NotAfter); late > 1200*time.Millisecond {
		t.Errorf("the request outlived --not-after by %s", late)
	}
}

// A gate that refuses after the pending state was recorded withdraws it.
func TestSessionGateRefusalWithdrawsThePendingState(t *testing.T) {
	f := newSessionFixture(t, 10*time.Minute)
	st, _ := f.p.SessionStatus(f.options)
	opts := f.options
	opts.Force, opts.ExpectRevision = true, st.Revision
	opts.Gate = func(context.Context, RenewalRequest) bool { return false }
	if _, err := f.p.SessionToken(context.Background(), opts); err == nil {
		t.Fatal("renewed without authorization")
	}
	if now, _ := f.p.SessionStatus(f.options); now.State != SessionActive || f.idp.count() != 0 {
		t.Fatalf("state %s, %d requests", now.State, f.idp.count())
	}
}

// A refresh answer for another account is not stored, by either entry point.
func TestRefreshForAnotherAccountIsNotStored(t *testing.T) {
	for _, entry := range []string{"session token", "credential plugin"} {
		t.Run(entry, func(t *testing.T) {
			f := newSessionFixture(t, -time.Minute)
			f.idp.answer = func(w http.ResponseWriter, r *http.Request) bool {
				tok := sessionAccessToken(9, time.Now().Add(time.Hour), "s")
				claims := map[string]any{}
				part := strings.Split(tok, ".")[1]
				b, _ := base64.RawURLEncoding.DecodeString(part)
				_ = json.Unmarshal(b, &claims)
				claims["sub"] = "user-2"
				nb, _ := json.Marshal(claims)
				tok = strings.Split(tok, ".")[0] + "." + base64.RawURLEncoding.EncodeToString(nb) + ".x"
				writeJSON(w, http.StatusOK, map[string]any{"access_token": tok, "refresh_token": refreshSentinel + "-o"})
				return true
			}
			before := f.record(t)
			var err error
			if entry == "session token" {
				_, err = f.p.SessionToken(context.Background(), f.options)
			} else {
				_, err = f.p.GetCredentialForRealm(sessServer, sessRealm)
			}
			if err == nil {
				t.Fatal("a token for another account was handed out")
			}
			if after := f.record(t); after.AccessToken != before.AccessToken || after.RefreshToken != before.RefreshToken {
				t.Fatal("a token for another account was stored")
			}
		})
	}
}

// An error answer that is not unambiguous JSON does not end the session: the
// run fails as "other", hands out nothing and leaves the record unchanged;
// for a renewal of a still-valid token the snapshot stays unresolved.
func TestAmbiguousErrorDoesNotEndTheSession(t *testing.T) {
	for _, body := range []string{
		`{"error":"invalid_grant","error":1}`,
		`{"error":"invalid_grant","error":"invalid_grant"}`,
		`{"error":"invalid_grant"} trailing`,
		`{"error":["invalid_grant"]}`,
		`{"error":null}`,
	} {
		f := newSessionFixture(t, 10*time.Minute)
		st, _ := f.p.SessionStatus(f.options)
		before := f.record(t)
		f.idp.answer = func(w http.ResponseWriter, r *http.Request) bool {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(body))
			return true
		}
		opts := f.options
		opts.Force, opts.ExpectRevision = true, st.Revision
		s, err := f.p.SessionToken(context.Background(), opts)
		if kind, ok := sessionKind(err); s != nil || !ok || kind != SessionFailed {
			t.Errorf("%s: got %v, %v", body, s, err)
		}
		if after := f.record(t); after.RefreshToken != before.RefreshToken || after.AccessToken != before.AccessToken {
			t.Errorf("%s changed the record", body)
		}
		if now, _ := f.p.SessionStatus(f.options); now.State != SessionUnresolved {
			t.Errorf("%s left the state %s, want unresolved", body, now.State)
		}
	}
}

// A success answer with exactly one defect is refused: keeping the old
// refresh token after the provider retired it would end the session at the
// next renewal, and a repeated access token is ambiguous.
func TestAmbiguousSuccessIsRefused(t *testing.T) {
	tok := sessionAccessToken(3, time.Now().Add(time.Hour), "s")
	for _, body := range []string{
		`{"access_token":"` + tok + `","refresh_token":""}`,
		`{"access_token":"` + tok + `","refresh_token":null}`,
		`{"access_token":"` + tok + `","refresh_token":"` + refreshSentinel + `-a","refresh_token":"` + refreshSentinel + `-b"}`,
		`{"access_token":"` + tok + `","access_token":"` + tok + `"}`,
		`{"access_token":"` + tok + `","expires_in":"900"}`,
	} {
		f := newSessionFixture(t, -time.Minute)
		before, _ := f.mgr.RealmSnapshot(sessServer, sessRealm)
		f.idp.answer = func(w http.ResponseWriter, r *http.Request) bool {
			r.ParseForm()
			f.idp.mu.Lock()
			delete(f.idp.valid, r.PostForm.Get("refresh_token")) // retired
			f.idp.mu.Unlock()
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(body))
			return true
		}
		s, err := f.p.SessionToken(context.Background(), f.options)
		if kind, ok := sessionKind(err); s != nil || !ok || kind != SessionFailed {
			t.Errorf("%.60s: got %v, %v", body, s, err)
		}
		if f.idp.count() != 1 {
			t.Errorf("%.60s: the provider got %d requests", body, f.idp.count())
		}
		if after, _ := f.mgr.RealmSnapshot(sessServer, sessRealm); after.Revision != before.Revision {
			t.Errorf("%.60s: the record changed", body)
		}
	}
}

// A process that dies after the new revision is renamed into place, before
// its commit is confirmed, leaves it in doubt: a fresh run of either entry
// point goes to the provider instead of handing out its token.
func TestSessionCrashAfterRenameLeavesTheNewRevisionInDoubt(t *testing.T) {
	for _, entry := range []string{"session token", "credential plugin"} {
		t.Run(entry, func(t *testing.T) {
			f := newSessionFixture(t, -time.Minute)
			prev := atomicfile.AtStep
			t.Cleanup(func() { atomicfile.AtStep = prev })
			atomicfile.AtStep = func(path string, step atomicfile.Step) {
				if step == atomicfile.StepRenamed && strings.HasSuffix(path, "-"+sessRealm+".json") {
					runtime.Goexit() // the process dies here
				}
			}
			done := make(chan struct{})
			go func() {
				defer close(done)
				_, _ = f.p.SessionToken(context.Background(), f.options)
			}()
			<-done
			atomicfile.AtStep = prev
			renamed := f.record(t) // the new revision is on disk
			if now, err := f.p.SessionStatus(f.options); err != nil || now.State != SessionUnresolved {
				t.Fatalf("after the crash: %+v, %v", now, err)
			}
			p2, err := NewProvider()
			if err != nil {
				t.Fatal(err)
			}
			before := f.idp.count()
			var got string
			if entry == "session token" {
				if s, err := p2.SessionToken(context.Background(), f.options); err == nil {
					got = s.AccessToken
				}
			} else if c, err := p2.GetCredentialForRealm(sessServer, sessRealm); err == nil {
				got = c.Status.Token
			}
			if got == renamed.AccessToken || f.idp.count() != before+1 {
				t.Fatalf("%s handed out the unconfirmed revision without asking the provider", entry)
			}
		})
	}
}

// A damaged state file counts as unresolved, never as "nothing recorded".
func TestDamagedStateIsUnresolved(t *testing.T) {
	for _, content := range []string{"null", "{}", `{"revision":"r1.x","state":"other"}`, "not json",
		`{"revision":"broken","state":"pending"}`,
		`{"generation":"","revision":"r1.AAAAAAAAAAAAAAAAAAAAAA","state":"pending"}`,
		`{"generation":"","revision":"r1.AAAAAAAAAAAAAAAAAAAAAA","state":"pending","since":"2026-11-28T00:00:00Z","also":["bad"]}`,
	} {
		f := newSessionFixture(t, 10*time.Minute)
		snap, _ := f.mgr.RealmSnapshot(sessServer, sessRealm)
		state := strings.TrimSuffix(snap.Path, ".json") + ".state"
		if err := os.WriteFile(state, []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
		if now, err := f.p.SessionStatus(f.options); err != nil || now.State != SessionUnresolved {
			t.Errorf("%s: %+v, %v", content, now, err)
		}
	}
}

// The credential plugin does not hand out, or store, a renewal whose token
// has already expired.
func TestCredentialPluginRefusesAnExpiredRenewal(t *testing.T) {
	f := newSessionFixture(t, -time.Minute)
	f.idp.accessTTL = -time.Minute
	before, _ := f.mgr.RealmSnapshot(sessServer, sessRealm)
	if c, err := f.p.GetCredentialForRealm(sessServer, sessRealm); err == nil || c != nil {
		t.Fatal("an expired renewal was handed out")
	}
	if after, _ := f.mgr.RealmSnapshot(sessServer, sessRealm); after.Revision != before.Revision {
		t.Fatal("an expired renewal was stored")
	}
}

// A redirect whose body never ends is refused from its status at once.
func TestStalledRedirectIsRefusedAtOnce(t *testing.T) {
	f := newSessionFixture(t, -time.Minute)
	flushed := make(chan struct{}, 1)
	release := make(chan struct{})
	defer close(release)
	f.idp.answer = func(w http.ResponseWriter, r *http.Request) bool {
		w.Header().Set("Location", "https://login.example.test/elsewhere")
		w.WriteHeader(http.StatusTemporaryRedirect)
		w.(http.Flusher).Flush()
		flushed <- struct{}{}
		select { // the body stays open
		case <-release:
		case <-time.After(5 * time.Second):
		}
		return true
	}
	start := time.Now()
	_, err := f.p.SessionToken(context.Background(), f.options)
	took := time.Since(start)
	select {
	case <-flushed:
	case <-time.After(2 * time.Second):
		t.Fatal("the redirect was never sent")
	}
	if kind, _ := sessionKind(err); kind != SessionFailed || !strings.Contains(err.Error(), "HTTP 307") || took > 2*time.Second {
		t.Fatalf("got %v after %s", err, took)
	}
}

// A state file whose "also" holds a null in place of the candidate, or that
// repeats a member, is not a state: unresolved, and each entry point goes to
// the provider instead of handing out the cached bearer.
func TestStateWithANullCandidateIsUnresolved(t *testing.T) {
	for _, content := range []string{
		`{"generation":"","revision":"r1.AAAAAAAAAAAAAAAAAAAAAA","state":"pending","since":"2026-11-28T00:00:00Z","also":[null]}`,
		`{"generation":"","revision":"r1.AAAAAAAAAAAAAAAAAAAAAA","state":"pending","state":"ended","since":"2026-11-28T00:00:00Z"}`,
	} {
		for _, entry := range []string{"session token", "credential plugin"} {
			f := newSessionFixture(t, 10*time.Minute)
			f.share(t)
			snap, _ := f.mgr.RealmSnapshot(sessServer, sessRealm)
			state := strings.TrimSuffix(snap.Path, ".json") + ".state"
			if err := os.WriteFile(state, []byte(content), 0600); err != nil {
				t.Fatal(err)
			}
			if now, err := f.p.SessionStatus(f.options); err != nil || now.State != SessionUnresolved {
				t.Errorf("%s: %+v, %v", content, now, err)
			}
			var got string
			if entry == "session token" {
				if s, err := f.p.SessionToken(context.Background(), f.options); err == nil {
					got = s.AccessToken
				}
			} else if c, err := f.p.GetCredentialForRealm(sessServer, sessRealm); err == nil {
				got = c.Status.Token
			}
			if f.idp.count() != 1 {
				t.Errorf("%s, %s: %d provider requests, want 1", content, entry, f.idp.count())
			}
			if got == snap.Creds.AccessToken {
				t.Errorf("%s, %s: the cached bearer was handed out", content, entry)
			}
		}
	}
}

// A reply that is both an error and a success does not end the session, and
// is not stored.
func TestContradictoryRepliesAreRefused(t *testing.T) {
	tok := sessionAccessToken(4, time.Now().Add(time.Hour), "s")
	for _, tc := range []struct {
		status int
		body   string
	}{
		{http.StatusBadRequest, `{"error":"invalid_grant","access_token":"` + tok + `","refresh_token":"` + refreshSentinel + `-c"}`},
		{http.StatusOK, `{"error":"invalid_grant","access_token":"` + tok + `","refresh_token":"` + refreshSentinel + `-c"}`},
	} {
		f := newSessionFixture(t, 10*time.Minute)
		st, _ := f.p.SessionStatus(f.options)
		f.idp.answer = func(w http.ResponseWriter, r *http.Request) bool {
			w.WriteHeader(tc.status)
			_, _ = w.Write([]byte(tc.body))
			return true
		}
		opts := f.options
		opts.Force, opts.ExpectRevision = true, st.Revision
		_, err := f.p.SessionToken(context.Background(), opts)
		if kind, _ := sessionKind(err); kind != SessionFailed {
			t.Errorf("HTTP %d: got %v", tc.status, err)
		}
		if now, _ := f.p.SessionStatus(f.options); now.State != SessionUnresolved || now.Revision != st.Revision {
			t.Errorf("HTTP %d: state %s, revision changed %v", tc.status, now.State, now.Revision != st.Revision)
		}
	}
}

// A renewed token that expires while it is being stored is not handed out
// by the plugin; the committed refresh token is kept.
func TestPluginRefusesATokenThatExpiredDuringTheCommit(t *testing.T) {
	f := newSessionFixture(t, -time.Minute)
	f.idp.accessTTL = 2 * time.Second
	prev := atomicfile.AtStep
	t.Cleanup(func() { atomicfile.AtStep = prev })
	atomicfile.AtStep = func(p string, step atomicfile.Step) {
		if step == atomicfile.StepSynced && strings.HasSuffix(p, "-"+sessRealm+".json") {
			time.Sleep(3 * time.Second)
		}
	}
	before := f.record(t).RefreshToken
	if c, err := f.p.GetCredentialForRealm(sessServer, sessRealm); err == nil || c != nil {
		t.Fatal("an expired token was handed out")
	}
	atomicfile.AtStep = prev
	if f.record(t).RefreshToken == before {
		t.Error("the committed refresh token was not kept")
	}
}

// A redirect the client cannot even parse is an ordinary refusal ("other"),
// not something to retry, and nothing is sent anywhere else.
func TestMalformedRedirectIsNotRetryable(t *testing.T) {
	f := newSessionFixture(t, -time.Minute)
	f.idp.answer = func(w http.ResponseWriter, r *http.Request) bool {
		w.Header().Set("Location", "https://x/%zz")
		w.WriteHeader(http.StatusTemporaryRedirect)
		return true
	}
	_, err := f.p.SessionToken(context.Background(), f.options)
	if kind, _ := sessionKind(err); kind != SessionFailed || len(f.dial.others()) != 0 {
		t.Fatalf("got %v, dialled %v", err, f.dial.others())
	}
}

// The token is written while the record's lock is still held.
func TestSessionTokenEmitsUnderTheLock(t *testing.T) {
	f := newSessionFixture(t, 10*time.Minute)
	other, err := config.NewCredentialsManager()
	if err != nil {
		t.Fatal(err)
	}
	other.LockWait = 50 * time.Millisecond
	opts := f.options
	held := false
	opts.Emit = func(*Session, time.Time) error {
		snap, err := other.RealmSnapshot(sessServer, sessRealm)
		if err != nil {
			return err
		}
		_, err = other.LockSnapshot(snap, time.Time{})
		held = errors.Is(err, config.ErrLockBusy)
		return nil
	}
	if _, err := f.p.SessionToken(context.Background(), opts); err != nil {
		t.Fatal(err)
	}
	if !held {
		t.Fatal("the result was written after the lock was released")
	}
}

// A context written before contexts named a realm is served from the legacy
// file while its token is valid, as it always was, also beside a record of the
// same realm. Once it has expired, the realm's own record is used.
func TestLegacyContextIsServedAsBefore(t *testing.T) {
	f := newSessionFixture(t, 10*time.Minute)
	realmToken := f.record(t).AccessToken
	legacy := *f.record(t)
	legacy.Realm, legacy.Generation = "", ""
	legacy.AccessToken = sessionAccessToken(8, time.Now().Add(time.Hour), "sid-legacy")
	legacy.AccessTokenExpiry = time.Now().Add(time.Hour)
	if err := f.mgr.Save(&legacy); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(f.home, ".kube-dc", "credentials", legacyName(t, f))
	write := func(expiry time.Time) {
		t.Helper()
		named := legacy
		named.Realm, named.AccessTokenExpiry = sessRealm, expiry // the file names its realm
		data, _ := json.Marshal(named)
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	for want, expiry := range map[string]time.Time{
		legacy.AccessToken: time.Now().Add(time.Hour),
		realmToken:         time.Now().Add(-time.Hour),
	} {
		write(expiry)
		c, err := f.p.GetCredentialForRealm(sessServer, "")
		if err != nil || c.Status.Token != want {
			t.Fatalf("expiry %s: wrong token, %v", expiry, err)
		}
	}
	if f.idp.count() != 0 {
		t.Fatal("refreshed although the realm's record is valid")
	}
}

// An answer that does not belong to the binding is not stored over the
// usable record, and the snapshot stays in doubt (the grant may have rotated).
func TestSessionDoesNotStoreAnUnusableAnswer(t *testing.T) {
	for _, tc := range []struct {
		name  string
		token func() string
	}{
		{name: "another issuer", token: func() string { return foreignIssuerToken(time.Now().Add(time.Hour)) }},
		{name: "already expired", token: func() string { return sessionAccessToken(5, time.Now().Add(-time.Second), "s") }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newSessionFixture(t, 10*time.Minute)
			st, _ := f.p.SessionStatus(f.options)
			before := f.record(t)
			f.idp.answer = func(w http.ResponseWriter, r *http.Request) bool {
				writeJSON(w, http.StatusOK, map[string]any{"access_token": tc.token(), "refresh_token": refreshSentinel + "-x"})
				return true
			}
			opts := f.options
			opts.Force, opts.ExpectRevision = true, st.Revision
			if _, err := f.p.SessionToken(context.Background(), opts); err == nil {
				t.Fatal("an unusable answer was handed out")
			}
			if after := f.record(t); after.AccessToken != before.AccessToken || after.RefreshToken != before.RefreshToken {
				t.Fatal("an unusable answer replaced the stored record")
			}
			if now, _ := f.p.SessionStatus(f.options); now.State != SessionUnresolved {
				t.Fatalf("state: %s", now.State)
			}
		})
	}
}

func foreignIssuerToken(expiry time.Time) string {
	enc := func(v any) string { b, _ := json.Marshal(v); return base64.RawURLEncoding.EncodeToString(b) }
	return enc(map[string]any{"alg": "none"}) + "." + enc(map[string]any{
		"exp": expiry.Unix(), "iss": "https://login.attacker.test/realms/acme", "azp": "kube-dc", "typ": "Bearer",
		"aud": "kube-dc", "sub": "user-1",
	}) + ".x"
}

// A record is read with its state as one revision: a renewal that commits
// and clears the state between the two reads is noticed.
func TestSessionReadsRecordAndStateAsOneRevision(t *testing.T) {
	f := newSessionFixture(t, 10*time.Minute)
	a, _ := f.mgr.RealmSnapshot(sessServer, sessRealm)
	if err := f.mgr.RecordSessionState(a, config.StatePending); err != nil {
		t.Fatal(err)
	}
	calls := 0
	snap, state, err := f.mgr.SnapshotAndState(func() (*config.Snapshot, error) {
		calls++
		got, err := f.mgr.RealmSnapshot(sessServer, sessRealm)
		if calls == 1 {
			// After the record was read as A and before its state is
			// read: a renewal commits B and clears A's state.
			f.edit(t, func(c *config.Credentials) { c.AccessToken = sessionAccessToken(7, time.Now().Add(time.Hour), "s") })
			_ = f.mgr.ClearSessionState(a)
		}
		return got, err
	})
	if err != nil {
		t.Fatal(err)
	}
	if snap.Revision == a.Revision || state != nil {
		t.Fatalf("returned revision A (%v) or a state for B (%+v)", snap.Revision == a.Revision, state)
	}
}

// The provider rotated the refresh token, and the store refused the commit.
// The new token is not handed out, the failure is a persistence failure, and
// what the next run can do depends on the provider: with reuse it renews,
// with rotation the session has ended (a new sign-in is needed).
func TestSessionPersistenceFailureAfterRotation(t *testing.T) {
	for _, rotate := range []bool{false, true} {
		t.Run(fmt.Sprintf("rotate=%v", rotate), func(t *testing.T) {
			f := newSessionFixture(t, -time.Minute)
			f.idp.rotate = rotate
			refuse, allow := testaccess.RefuseNewFiles(t, filepath.Join(f.home, ".kube-dc", "credentials"))
			f.idp.during = refuse
			s, err := f.p.SessionToken(context.Background(), f.options)
			allow()
			f.idp.during = nil
			if s != nil {
				t.Fatal("an uncommitted token was handed out")
			}
			if kind, _ := sessionKind(err); kind != SessionPersistence {
				t.Fatalf("got %v", err)
			}
			// The next run (an app restart or a terminal).
			p2, _ := NewProvider()
			_, err = p2.SessionToken(context.Background(), f.options)
			if rotate {
				if kind, _ := sessionKind(err); kind != SessionEnded {
					t.Fatalf("rotating provider: %v", err)
				}
			} else if err != nil {
				t.Fatalf("reusing provider: %v", err)
			}
		})
	}
}

func TestSessionRefusesAnUnsafeStore(t *testing.T) {
	for _, tc := range []struct {
		name   string
		break_ func(t *testing.T, dir, record string)
	}{
		{name: "folder readable by others", break_: func(t *testing.T, dir, record string) { testaccess.OthersRead(t, dir) }},
		{name: "record readable by others", break_: func(t *testing.T, dir, record string) { testaccess.OthersRead(t, record) }},
		{name: "temporary file readable by others", break_: func(t *testing.T, dir, record string) {
			if err := os.WriteFile(record+".123.tmp", []byte("{}"), 0600); err != nil {
				t.Fatal(err)
			}
			testaccess.OthersRead(t, record+".123.tmp")
		}},
		{name: "state file readable by others", break_: func(t *testing.T, dir, record string) {
			state := strings.TrimSuffix(record, ".json") + ".state"
			if err := os.WriteFile(state, []byte("{}"), 0600); err != nil {
				t.Fatal(err)
			}
			testaccess.OthersRead(t, state)
		}},
		{name: "parent writable by others", break_: func(t *testing.T, dir, record string) { testaccess.OthersReplace(t, filepath.Dir(dir)) }},
		{name: "home writable by others", break_: func(t *testing.T, dir, record string) {
			testaccess.OthersReplace(t, filepath.Dir(filepath.Dir(dir)))
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newSessionFixture(t, -time.Minute)
			if _, err := f.p.SessionStatus(f.options); err != nil {
				t.Fatal(err)
			}
			dir := filepath.Join(f.home, ".kube-dc", "credentials")
			snap, _ := f.mgr.RealmSnapshot(sessServer, sessRealm)
			f.share(t)
			tc.break_(t, dir, snap.Path)
			// A permission change after enablement: the open manager refuses.
			if _, err := f.p.SessionToken(context.Background(), f.options); err == nil {
				t.Fatal("session token used an unsafe store")
			}
			if _, err := f.p.SessionStatus(f.options); err == nil {
				t.Fatal("session status used an unsafe store")
			}
			// The plugin refuses the shared sign-in too, in a new process.
			p2, err := NewProvider()
			if err != nil {
				t.Fatal(err)
			}
			var unsafe *config.UnsafeStoreError
			if _, err := p2.GetCredentialForRealm(sessServer, sessRealm); !errors.As(err, &unsafe) {
				t.Fatalf("the plugin used a shared sign-in in an unsafe store: %v", err)
			}
			if n := f.idp.count(); n != 0 {
				t.Errorf("%d provider requests", n)
			}
		})
	}
}

// The credential plugin withdraws the pending state it wrote when its request
// never left: a still-valid bearer is not left unresolved.
func TestPluginWithdrawsItsPendingStateWhenNothingWasSent(t *testing.T) {
	f := newSessionFixture(t, 20*time.Second) // inside the plugin's 30 s margin
	f.share(t)
	prev := auth.DialContext
	t.Cleanup(func() { auth.DialContext = prev })
	dials, sawUnresolved := 0, false
	auth.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
		dials++
		if now, err := f.p.SessionStatus(f.options); err == nil && now.State == SessionUnresolved {
			sawUnresolved = true
		}
		return nil, &net.OpError{Op: "dial", Net: network, Err: syscall.ECONNREFUSED}
	}
	if _, err := f.p.GetCredentialForRealm(sessServer, sessRealm); err == nil {
		t.Fatal("refreshed without a provider")
	}
	if dials != 1 || !sawUnresolved {
		t.Fatalf("dials %d, pending recorded before the request: %v", dials, sawUnresolved)
	}
	if now, err := f.p.SessionStatus(f.options); err != nil || now.State != SessionActive {
		t.Fatalf("state after a refresh that sent nothing: %+v, %v", now, err)
	}
}

// A protocol switch (101) whose connection stays open is refused at once;
// the renewal does not hang holding the lock, and a forced renewal stays
// unresolved.
func TestSwitchingProtocolsIsRefusedAtOnce(t *testing.T) {
	f := newSessionFixture(t, 10*time.Minute)
	st, _ := f.p.SessionStatus(f.options)
	release := make(chan struct{})
	defer close(release)
	switched := make(chan struct{}, 1)
	f.idp.answer = func(w http.ResponseWriter, r *http.Request) bool {
		conn, buf, err := w.(http.Hijacker).Hijack()
		if err != nil {
			return true
		}
		_, _ = buf.WriteString("HTTP/1.1 101 Switching Protocols\r\nConnection: Upgrade\r\nUpgrade: x\r\n\r\n")
		_ = buf.Flush()
		switched <- struct{}{}
		go func() {
			select { // held open; closed at the end or after a bound
			case <-release:
			case <-time.After(10 * time.Second):
			}
			conn.Close()
		}()
		return true
	}
	opts := f.options
	opts.Force, opts.ExpectRevision = true, st.Revision
	start := time.Now()
	_, err := f.p.SessionToken(context.Background(), opts)
	took := time.Since(start)
	select {
	case <-switched:
	case <-time.After(2 * time.Second):
		t.Fatal("the stub never sent the 101")
	}
	if kind, _ := sessionKind(err); kind != SessionFailed || !strings.Contains(err.Error(), "HTTP 101") || took > 3*time.Second {
		t.Fatalf("got %v after %s", err, took)
	}
	if now, _ := f.p.SessionStatus(f.options); now.State != SessionUnresolved {
		t.Fatalf("state %s, want unresolved", now.State)
	}
}

// The lock wait ends at --not-after: the deadline outcome, not 35 seconds of
// waiting and "retryable".
func TestSessionLockWaitEndsAtTheDeadline(t *testing.T) {
	f := newSessionFixture(t, -time.Minute)
	f.mgr.LockWait = 5 * time.Second
	snap, _ := f.mgr.RealmSnapshot(sessServer, sessRealm)
	release, err := f.mgr.LockSnapshot(snap, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	opts := f.options
	opts.NotAfter = time.Now().Add(300 * time.Millisecond)
	start := time.Now()
	_, err = f.p.SessionToken(context.Background(), opts)
	if kind, _ := sessionKind(err); kind != SessionDeadline || time.Since(start) > 2*time.Second {
		t.Fatalf("got %v after %s", err, time.Since(start))
	}
}

// A lock that arrives only after --not-after is the deadline outcome too:
// nothing is marked, sent or handed out.
func TestSessionLockTakenAfterTheDeadline(t *testing.T) {
	f := newSessionFixture(t, 10*time.Minute)
	opts := f.options
	opts.NotAfter = time.Now().Add(300 * time.Millisecond)
	prev := config.TryLock
	t.Cleanup(func() { config.TryLock = prev })
	config.TryLock = func(lock *os.File) (bool, error) {
		time.Sleep(time.Until(opts.NotAfter) + 10*time.Millisecond)
		return prev(lock)
	}
	s, err := f.p.SessionToken(context.Background(), opts)
	if kind, _ := sessionKind(err); s != nil || kind != SessionDeadline {
		t.Fatalf("got %v", err)
	}
	if f.mgr.Shared(f.record(t)) || f.idp.count() != 0 {
		t.Fatal("the run went on after the deadline")
	}
}

// A confirmed end that cannot be recorded is a persistence failure: status
// would go on saying "active".
func TestSessionEndThatCannotBeRecorded(t *testing.T) {
	f := newSessionFixture(t, -time.Minute)
	refuse, allow := testaccess.RefuseNewFiles(t, filepath.Join(f.home, ".kube-dc", "credentials"))
	f.idp.answer = func(w http.ResponseWriter, r *http.Request) bool {
		refuse()
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid_grant"})
		return true
	}
	_, err := f.p.SessionToken(context.Background(), f.options)
	allow()
	if kind, _ := sessionKind(err); kind != SessionPersistence {
		t.Fatalf("got %v", err)
	}
}

// The caller's own context ending is not --not-after: without the flag, a
// request cut off by it is an ordinary retryable failure.
func TestCallerContextIsNotTheDeadline(t *testing.T) {
	f := newSessionFixture(t, -time.Minute)
	release := make(chan struct{})
	defer close(release)
	f.idp.during = func() {
		select {
		case <-release:
		case <-time.After(5 * time.Second):
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	_, err := f.p.SessionToken(ctx, f.options)
	if kind, _ := sessionKind(err); kind == SessionDeadline || kind != SessionRetryable {
		t.Fatalf("got %v", err)
	}
}

// The plugin stores and hands out only a token that says it is an access
// token: not a refresh or ID token in its place, nor one without a type. The
// same for an ordinary and a desktop-shared sign-in.
func TestPluginRefusesAnotherTokenAsAccessToken(t *testing.T) {
	for _, typ := range []any{"Offline", "ID", nil} {
		for _, shared := range []bool{false, true} {
			t.Run(fmt.Sprintf("typ=%v, shared=%v", typ, shared), func(t *testing.T) {
				f := newSessionFixture(t, -time.Minute)
				if shared {
					f.share(t)
				}
				f.idp.answer = func(w http.ResponseWriter, r *http.Request) bool {
					enc := func(v any) string { b, _ := json.Marshal(v); return base64.RawURLEncoding.EncodeToString(b) }
					claims := map[string]any{"exp": time.Now().Add(time.Hour).Unix(), "iss": sessIssuer, "azp": "kube-dc", "aud": "kube-dc", "sub": "user-1"}
					if typ != nil {
						claims["typ"] = typ
					}
					writeJSON(w, http.StatusOK, map[string]any{
						"access_token":  enc(map[string]any{"alg": "none"}) + "." + enc(claims) + ".x",
						"refresh_token": refreshSentinel + "-r",
					})
					return true
				}
				before, _ := f.mgr.RealmSnapshot(sessServer, sessRealm)
				if c, err := f.p.GetCredentialForRealm(sessServer, sessRealm); err == nil || c != nil {
					t.Fatal("it was handed to kubectl")
				}
				if after, _ := f.mgr.RealmSnapshot(sessServer, sessRealm); after.Revision != before.Revision {
					t.Fatal("it was stored")
				}
			})
		}
	}
}
