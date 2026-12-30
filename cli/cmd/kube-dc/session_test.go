package main

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/shalb/kube-dc/cli/internal/auth"
	"github.com/shalb/kube-dc/cli/internal/config"
	"github.com/shalb/kube-dc/cli/internal/testaccess"
	"github.com/shalb/kube-dc/cli/internal/testpki"
	"github.com/shalb/kube-dc/cli/pkg/credential"
)

// These tests run kube-dc session through the command tree, as Kube-DC
// Desktop runs the binary: exit codes, the one JSON object on standard output,
// and no refresh or ID token in either stream, also on failure.

const (
	cmdSessServer   = "https://kube-api.example.test:6443"
	cmdSessKeycloak = "https://login.example.test"
	cmdRefresh      = "REFRESH-SENTINEL-c0de"
	cmdIDToken      = "IDTOKEN-SENTINEL-c0de"
)

type cmdSessionStub struct {
	ca       *testpki.CA
	srv      *httptest.Server
	mu       sync.Mutex
	requests int
	answer   func(w http.ResponseWriter, r *http.Request)
}

func cmdAccessToken(expiry time.Time) string {
	enc := func(v any) string { b, _ := json.Marshal(v); return base64.RawURLEncoding.EncodeToString(b) }
	return enc(map[string]any{"alg": "none"}) + "." + enc(map[string]any{
		"exp": expiry.Unix(), "iss": cmdSessKeycloak + "/realms/acme", "azp": "kube-dc", "typ": "Bearer",
		"aud": "kube-dc", "sub": "user-1", "org": "acme", "sid": "s-1",
	}) + ".x"
}

// newCmdSession signs in to realm acme of example.test with a token that
// expires in accessLeft, and points the CLI's dialer at a stub provider.
func newCmdSession(t *testing.T, accessLeft time.Duration) (*cmdSessionStub, *config.CredentialsManager) {
	t.Helper()
	s := &cmdSessionStub{ca: testpki.NewCA(t, "test CA")}
	s.srv = httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		s.requests++
		answer := s.answer
		s.mu.Unlock()
		if answer != nil {
			answer(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"access_token": cmdAccessToken(time.Now().Add(15 * time.Minute)), "refresh_token": cmdRefresh + "-2",
			"id_token": cmdIDToken + "-2", "token_type": "Bearer",
		})
	}))
	s.srv.TLS = &tls.Config{Certificates: []tls.Certificate{s.ca.ServerCert(t, "login.example.test")}}
	s.srv.StartTLS()
	t.Cleanup(s.srv.Close)
	addr := s.srv.Listener.Addr().String()
	prev := auth.DialContext
	auth.DialContext = func(ctx context.Context, network, a string) (net.Conn, error) {
		if a != "login.example.test:443" {
			return nil, fmt.Errorf("test refuses %s", a)
		}
		return (&net.Dialer{}).DialContext(ctx, network, addr)
	}
	t.Cleanup(func() { auth.DialContext = prev })

	home := t.TempDir()
	testaccess.Private(t, home)
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	mgr, err := config.NewCredentialsManager()
	if err != nil {
		t.Fatal(err)
	}
	exp := time.Now().Add(accessLeft)
	if err := mgr.Save(&config.Credentials{
		Server: cmdSessServer, KeycloakURL: cmdSessKeycloak, Realm: "acme", ClientID: "kube-dc",
		AccessToken: cmdAccessToken(exp), RefreshToken: cmdRefresh + "-1", IDToken: cmdIDToken + "-1",
		AccessTokenExpiry: exp, CACert: s.ca.PEM, Generation: config.NewGeneration(),
	}); err != nil {
		t.Fatal(err)
	}
	return s, mgr
}

func (s *cmdSessionStub) count() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.requests
}

// runSession runs kube-dc with args and returns what main would print and
// its exit code.
func runSession(t *testing.T, stdin io.Reader, args ...string) (stdout, stderr string, code int) {
	t.Helper()
	root := newRootCmd()
	var out, errOut bytes.Buffer
	root.SetOut(&out)
	root.SetErr(&errOut)
	if stdin != nil {
		root.SetIn(stdin)
	}
	root.SetArgs(args)
	root.SilenceErrors = true
	err := root.ExecuteContext(context.Background())
	code, msg := classifyExecuteErr(err)
	if msg != "" {
		errOut.WriteString(msg + "\n")
	}
	for _, s := range []string{out.String(), errOut.String()} {
		if strings.Contains(s, cmdRefresh) || strings.Contains(s, cmdIDToken) {
			t.Errorf("a refresh or ID token was printed: %q", s)
		}
	}
	return out.String(), errOut.String(), code
}

func sessionArgs(s *cmdSessionStub, verb string, extra ...string) []string {
	return append([]string{"session", verb, "--server", cmdSessServer, "--realm", "acme", "-o", "json", "--ca-cert-sha256", s.ca.SHA256}, extra...)
}

func TestSessionCommandPrintsOneObject(t *testing.T) {
	s, _ := newCmdSession(t, -time.Minute)
	t.Setenv("SSL_CERT_FILE", "/nonexistent/override.pem")
	out, errOut, code := runSession(t, nil, sessionArgs(s, "token")...)
	if code != 0 {
		t.Fatalf("exit %d: %s", code, errOut)
	}
	if os.Getenv("SSL_CERT_FILE") != "" {
		t.Error("the trust override was not removed")
	}
	dec := json.NewDecoder(strings.NewReader(out))
	var obj map[string]any
	if err := dec.Decode(&obj); err != nil {
		t.Fatalf("stdout is not a JSON object: %q", out)
	}
	if dec.More() || strings.Count(out, "\n") != 1 {
		t.Fatalf("stdout holds more than one object: %q", out)
	}
	for _, k := range []string{"apiVersion", "kind", "accessToken", "expiresAt", "issuer", "clientId", "organization", "realm", "subject", "revision", "generation", "providerSession", "state"} {
		if _, ok := obj[k]; !ok {
			t.Errorf("field %s missing", k)
		}
	}
	if len(obj) != 13 {
		t.Errorf("unexpected fields: %v", obj)
	}
	if _, err := time.Parse(time.RFC3339, obj["expiresAt"].(string)); err != nil {
		t.Errorf("expiresAt: %v", err)
	}
	if s.count() != 1 {
		t.Errorf("%d requests", s.count())
	}

	out, _, code = runSession(t, nil, sessionArgs(s, "status")...)
	if code != 0 || strings.Contains(out, "accessToken") || strings.Count(out, "\n") != 1 || s.count() != 1 {
		t.Fatalf("status: exit %d, %q, %d requests", code, out, s.count())
	}
}

func TestSessionCommandExitCodes(t *testing.T) {
	for _, tc := range []struct {
		name  string
		setup func(t *testing.T, s *cmdSessionStub, mgr *config.CredentialsManager) []string
		code  int
	}{
		{name: "not signed in", code: exitSessionNotSignedIn, setup: func(t *testing.T, s *cmdSessionStub, mgr *config.CredentialsManager) []string {
			if err := mgr.Delete(cmdSessServer); err != nil {
				t.Fatal(err)
			}
			return sessionArgs(s, "token")
		}},
		{name: "session ended", code: exitSessionEnded, setup: func(t *testing.T, s *cmdSessionStub, mgr *config.CredentialsManager) []string {
			s.answer = func(w http.ResponseWriter, r *http.Request) {
				r.ParseForm()
				w.WriteHeader(http.StatusBadRequest)
				_ = json.NewEncoder(w).Encode(map[string]any{"error": "invalid_grant", "error_description": "not active " + r.PostForm.Get("refresh_token")})
			}
			return sessionArgs(s, "token")
		}},
		{name: "closed port", code: exitSessionRetryable, setup: func(t *testing.T, s *cmdSessionStub, mgr *config.CredentialsManager) []string {
			s.srv.Close()
			return sessionArgs(s, "token")
		}},
		{name: "provider 503", code: exitSessionRetryable, setup: func(t *testing.T, s *cmdSessionStub, mgr *config.CredentialsManager) []string {
			s.answer = func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusServiceUnavailable) }
			return sessionArgs(s, "token")
		}},
		{name: "replaced", code: exitSessionReplaced, setup: func(t *testing.T, s *cmdSessionStub, mgr *config.CredentialsManager) []string {
			return sessionArgs(s, "token", "--expect-generation", "g1.other")
		}},
		{name: "unapproved CA", code: exitSessionOther, setup: func(t *testing.T, s *cmdSessionStub, mgr *config.CredentialsManager) []string {
			return []string{"session", "token", "--server", cmdSessServer, "--realm", "acme", "-o", "json"}
		}},
		{name: "another output format", code: exitSessionOther, setup: func(t *testing.T, s *cmdSessionStub, mgr *config.CredentialsManager) []string {
			return append(sessionArgs(s, "token")[:6], "-o", "yaml")
		}},
		{name: "not-after passed", code: exitSessionOther, setup: func(t *testing.T, s *cmdSessionStub, mgr *config.CredentialsManager) []string {
			return sessionArgs(s, "token", "--not-after", time.Now().Add(-time.Second).UTC().Format(time.RFC3339))
		}},
		{name: "an explicitly empty expected generation", code: exitSessionOther, setup: func(t *testing.T, s *cmdSessionStub, mgr *config.CredentialsManager) []string {
			return sessionArgs(s, "token", "--expect-generation=")
		}},
		{name: "an explicitly empty --not-after", code: exitSessionOther, setup: func(t *testing.T, s *cmdSessionStub, mgr *config.CredentialsManager) []string {
			return sessionArgs(s, "token", "--not-after=")
		}},
		{name: "the zero time as --not-after", code: exitSessionOther, setup: func(t *testing.T, s *cmdSessionStub, mgr *config.CredentialsManager) []string {
			return sessionArgs(s, "token", "--not-after", "0001-01-01T00:00:00Z")
		}},
		{name: "an explicitly empty --renewal-gate", code: exitSessionOther, setup: func(t *testing.T, s *cmdSessionStub, mgr *config.CredentialsManager) []string {
			return sessionArgs(s, "token", "--renewal-gate=")
		}},
		{name: "a malformed redirect", code: exitSessionOther, setup: func(t *testing.T, s *cmdSessionStub, mgr *config.CredentialsManager) []string {
			s.answer = func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Location", "https://x/%zz")
				w.WriteHeader(http.StatusTemporaryRedirect)
			}
			return sessionArgs(s, "token")
		}},
		{name: "min-valid above 5m", code: exitSessionOther, setup: func(t *testing.T, s *cmdSessionStub, mgr *config.CredentialsManager) []string {
			return sessionArgs(s, "token", "--min-valid", "6m")
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, mgr := newCmdSession(t, -time.Minute)
			// A deadline outcome ends the process silently (emitExit);
			// here it is recorded and the command returns as usual.
			prev := emitExit
			emitExit = func(int) {}
			defer func() { emitExit = prev }()
			out, errOut, code := runSession(t, nil, tc.setup(t, s, mgr)...)
			if code != tc.code || out != "" || !strings.HasPrefix(errOut, "kube-dc session: ") {
				t.Fatalf("exit %d (want %d), stdout %q, stderr %q", code, tc.code, out, errOut)
			}
			if tc.name == "the zero time as --not-after" && s.count() != 0 {
				t.Fatalf("%d provider requests", s.count())
			}
		})
	}
}

func TestSessionCommandRenewalGate(t *testing.T) {
	for _, answer := range []string{"deny\n", "", "allow", "allowed\n", "allow\r\r\n", " allow\n", "allow\r\n", "allow\n"} {
		t.Run(fmt.Sprintf("%q", answer), func(t *testing.T) {
			s, _ := newCmdSession(t, -time.Minute)
			out, errOut, code := runSession(t, strings.NewReader(answer), sessionArgs(s, "token", "--renewal-gate", "stdin")...)
			if !strings.Contains(errOut, renewalGatePrefix+`{"generation":"g1.`) {
				t.Errorf("no gate request on stderr: %q", errOut)
			}
			if answer == "allow\n" || answer == "allow\r\n" {
				if code != 0 || s.count() != 1 || out == "" {
					t.Fatalf("allowed: exit %d, %d requests, %s", code, s.count(), errOut)
				}
				return
			}
			if code != exitSessionOther || s.count() != 0 || out != "" {
				t.Fatalf("refused: exit %d, %d requests", code, s.count())
			}
		})
	}
}

// A login does not replace a desktop-shared sign-in beside a renewal that
// still holds its lock: the renewal's commit could overwrite it.
func TestLoginStoresNothingWhileTheLockIsBusy(t *testing.T) {
	_, mgr := newCmdSession(t, time.Hour)
	mgr.LockWait = 100 * time.Millisecond
	before, err := mgr.RealmSnapshot(cmdSessServer, "acme")
	if err != nil {
		t.Fatal(err)
	}
	if err := mgr.Strict().MarkShared(before); err != nil {
		t.Fatal(err)
	}
	release, err := mgr.LockSnapshot(before, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	replacement := *before.Creds
	replacement.Generation = config.NewGeneration()
	guard := &loginGuard{exit: func(int) {}, stderr: io.Discard}
	if err := storeLogin(guard, mgr, &replacement, nil, nil); err == nil {
		t.Fatal("the login stored while the lock was held")
	}
	if after, _ := mgr.RealmSnapshot(cmdSessServer, "acme"); after.Revision != before.Revision {
		t.Fatal("the record changed")
	}
}

// blockedWriter never returns, like a standard output nobody reads.
type blockedWriter struct{}

func (blockedWriter) Write([]byte) (int, error) { select {} }

// A result that cannot be written by its deadline ends the process with a
// failure exit, which releases the lock; the caller never takes it as
// delivered.
func TestEmitBoundedEndsAStalledWrite(t *testing.T) {
	exited := make(chan int, 1)
	prev := emitExit
	emitExit = func(code int) { exited <- code }
	t.Cleanup(func() { emitExit = prev })
	start := time.Now()
	err := emitBounded(blockedWriter{}, &credential.Session{}, time.Now().Add(100*time.Millisecond))
	if err == nil || time.Since(start) > time.Second {
		t.Fatalf("got %v after %s", err, time.Since(start))
	}
	if code := <-exited; code != exitSessionOther {
		t.Fatalf("exit %d", code)
	}
	var buf bytes.Buffer
	if err := emitBounded(&buf, &credential.Session{}, time.Now().Add(-time.Second)); err == nil || buf.Len() != 0 {
		t.Fatal("a result was written after its deadline")
	}
	if code := <-exited; code != exitSessionOther {
		t.Fatalf("a deadline already passed: exit %d", code)
	}
	// A write that completes, but after its deadline, also exits 1: the
	// timer is an hour away, and the clock says the deadline has passed
	// when the write returns.
	until := time.Now().Add(time.Hour)
	prevNow := emitNow
	emitNow = func() time.Time { return until.Add(time.Second) }
	defer func() { emitNow = prevNow }()
	if err := emitBounded(&buf, &credential.Session{}, until); err == nil {
		t.Fatal("a late write was taken as delivered")
	}
	if code := <-exited; code != exitSessionOther {
		t.Fatalf("a late write: exit %d", code)
	}
	// The same when the late write also failed.
	if err := emitBounded(failingWriter{}, &credential.Session{}, until); err == nil {
		t.Fatal("a late failed write was taken as delivered")
	}
	if code := <-exited; code != exitSessionOther {
		t.Fatalf("a late failed write: exit %d", code)
	}
}

type failingWriter struct{}

func (failingWriter) Write([]byte) (int, error) { return 0, io.ErrClosedPipe }
