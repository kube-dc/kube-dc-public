package credential

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/shalb/kube-dc/cli/internal/config"
)

// The tests in this file answer one question: what happens when several
// processes find the same stored access token expired at the same moment?
// kubectl starts the exec plugin once per invocation, and a desktop app may
// refresh in the background, so this is ordinary use, not a corner case.
//
// The refreshers are real processes (this test binary re-executed), because
// what protects the credential file has to work between processes; goroutines
// sharing one address space would prove nothing about that.

const (
	refreshHelperEnv = "KUBE_DC_TEST_REFRESH_HELPER"
	// refreshHelperRealmEnv is the --realm a helper asks for. Empty is what a
	// kubeconfig context written before contexts named a realm sends.
	refreshHelperRealmEnv = "KUBE_DC_TEST_REFRESH_HELPER_REALM"
	testServer            = "https://kube-api.example.test:6443"
	testRealm             = "acme"
)

func TestMain(m *testing.M) {
	if os.Getenv(refreshHelperEnv) != "" {
		os.Exit(runRefreshHelper())
	}
	if os.Getenv(sessionHelperEnv) != "" {
		os.Exit(runSessionHelper())
	}
	os.Exit(m.Run())
}

// helperResult is the one line a helper process reports back.
type helperResult struct {
	Token string `json:"token,omitempty"`
	Error string `json:"error,omitempty"`
}

// runRefreshHelper is the body of a helper process. It does exactly what
// `kube-dc credential --server ... --realm ...` does, and stops at the one
// point that matters: after it has loaded the expired token and before it
// takes the lock. There it announces readiness and waits for the parent, which
// releases every helper only once all of them hold the same expired token. No
// timing is involved, so a loaded host cannot let a helper arrive late, find
// the token already refreshed and make an unserialised implementation pass.
func runRefreshHelper() int {
	held := false
	hold := func() {
		held = true
		fmt.Println("ready")
		if _, err := bufio.NewReader(os.Stdin).ReadString('\n'); err != nil {
			fmt.Fprintln(os.Stderr, "helper: no start signal:", err)
			os.Exit(2)
		}
	}
	expiredLoadedHook = hold
	var res helperResult
	provider, err := NewProvider()
	if err == nil {
		var cred *ExecCredential
		if cred, err = provider.GetCredentialForRealm(testServer, os.Getenv(refreshHelperRealmEnv)); err == nil {
			res.Token = cred.Status.Token
		}
	}
	if !held {
		// The token was not expired when this helper looked. Keep the
		// parent's handshake working; the result says what happened.
		hold()
		if err == nil {
			err = fmt.Errorf("helper found a live token before the parent released it")
		}
	}
	if err != nil {
		res.Error = err.Error()
	}
	line, _ := json.Marshal(res)
	fmt.Println("result " + string(line))
	return 0
}

// fakeIDP is a token endpoint that treats refresh tokens the two ways an
// OpenID Connect provider can: reusable (a used refresh token stays valid) or
// rotating with revocation (each grant returns a new refresh token and the one
// just used is rejected from then on).
type fakeIDP struct {
	rotate bool
	// hold delays every answer. It keeps a refresher inside its critical
	// section long enough for every other process to reach the same point, so
	// unserialised refreshers are certain to overlap.
	hold time.Duration
	// during, when set, runs while a token request is being served, before
	// the answer: the moment a login or logout in another process would land.
	during func()

	mu          sync.Mutex
	seq         int
	valid       map[string]bool // refresh tokens the endpoint accepts now
	issued      map[string]bool // access tokens it has handed out
	granted     int
	rejected    int
	inFlight    int
	maxInFlight int
}

func newFakeIDP(rotate bool, seedRefreshToken string) *fakeIDP {
	return &fakeIDP{
		rotate: rotate,
		hold:   300 * time.Millisecond,
		valid:  map[string]bool{seedRefreshToken: true},
		issued: map[string]bool{},
	}
}

func (i *fakeIDP) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost || r.URL.Path != "/realms/"+testRealm+"/protocol/openid-connect/token" {
		http.NotFound(w, r)
		return
	}
	if err := r.ParseForm(); err != nil || r.PostForm.Get("grant_type") != "refresh_token" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "unsupported_grant_type"})
		return
	}

	i.mu.Lock()
	i.inFlight++
	if i.inFlight > i.maxInFlight {
		i.maxInFlight = i.inFlight
	}
	i.mu.Unlock()

	time.Sleep(i.hold)
	if i.during != nil {
		i.during()
	}

	i.mu.Lock()
	defer i.mu.Unlock()
	i.inFlight--
	presented := r.PostForm.Get("refresh_token")
	if !i.valid[presented] {
		i.rejected++
		writeJSON(w, http.StatusBadRequest, map[string]any{
			"error":             "invalid_grant",
			"error_description": "Token is not active",
		})
		return
	}
	if i.rotate {
		delete(i.valid, presented)
	}
	i.seq++
	i.granted++
	refresh := fmt.Sprintf("refresh-%d", i.seq)
	access := testAccessToken(i.seq, time.Now().Add(15*time.Minute))
	i.valid[refresh] = true
	i.issued[access] = true
	writeJSON(w, http.StatusOK, map[string]any{
		"access_token":       access,
		"refresh_token":      refresh,
		"token_type":         "Bearer",
		"expires_in":         900,
		"refresh_expires_in": 0, // offline token
		"scope":              "openid offline_access",
	})
}

func (i *fakeIDP) snapshot() (granted, rejected, maxInFlight int) {
	i.mu.Lock()
	defer i.mu.Unlock()
	return i.granted, i.rejected, i.maxInFlight
}

func (i *fakeIDP) accepts(refreshToken string) bool {
	i.mu.Lock()
	defer i.mu.Unlock()
	return i.valid[refreshToken]
}

func (i *fakeIDP) issuedAccess(accessToken string) bool {
	i.mu.Lock()
	defer i.mu.Unlock()
	return i.issued[accessToken]
}

func writeJSON(w http.ResponseWriter, status int, body map[string]any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

// testAccessToken builds an unsigned JWT-shaped token. The CLI reads claims
// from it and never verifies the signature (the API server does that).
func testAccessToken(serial int, expiry time.Time) string {
	enc := func(v any) string {
		b, _ := json.Marshal(v)
		return base64.RawURLEncoding.EncodeToString(b)
	}
	return enc(map[string]any{"alg": "none"}) + "." + enc(map[string]any{
		"jti":        fmt.Sprintf("access-%d", serial),
		"typ":        "Bearer", // what Keycloak sets on an access token
		"exp":        expiry.Unix(),
		"iat":        time.Now().Unix(),
		"email":      "dev@example.test",
		"org":        testRealm,
		"groups":     []string{"org-admin"},
		"namespaces": []string{testRealm + "-dev"},
	}) + ".unsigned"
}

// seedExpiredCredentials points HOME at a temporary directory and stores a
// login whose access token has expired but whose refresh token is good.
func seedExpiredCredentials(t *testing.T, idpURL, refreshToken string) (home string, mgr *config.CredentialsManager) {
	t.Helper()
	home = t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home) // os.UserHomeDir on Windows
	mgr, err := config.NewCredentialsManager()
	if err != nil {
		t.Fatalf("credentials manager: %v", err)
	}
	expired := time.Now().Add(-time.Hour)
	if err := mgr.Save(&config.Credentials{
		Server:             testServer,
		KeycloakURL:        idpURL,
		Realm:              testRealm,
		ClientID:           "kube-dc",
		AccessToken:        testAccessToken(0, expired),
		RefreshToken:       refreshToken,
		AccessTokenExpiry:  expired,
		RefreshTokenExpiry: time.Now().Add(30 * 24 * time.Hour),
	}); err != nil {
		t.Fatalf("seed credentials: %v", err)
	}
	return home, mgr
}

// expireStoredAccessToken ages the stored access token again, leaving
// whatever refresh token the last refresh wrote.
func expireStoredAccessToken(t *testing.T, mgr *config.CredentialsManager) {
	t.Helper()
	creds, err := mgr.LoadForRealm(testServer, testRealm)
	if err != nil {
		t.Fatalf("load stored credentials: %v", err)
	}
	creds.AccessTokenExpiry = time.Now().Add(-time.Hour)
	if err := mgr.Save(creds); err != nil {
		t.Fatalf("expire stored access token: %v", err)
	}
}

// runConcurrentRefreshers starts n helper processes against one credentials
// directory, releases them together once all are running, and returns what
// each reported.
func runConcurrentRefreshers(t *testing.T, home string, n int, realm string) []helperResult {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	type helper struct {
		cmd   *exec.Cmd
		stdin io.WriteCloser
		out   *bufio.Reader
	}
	helpers := make([]helper, n)
	for i := range helpers {
		cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^$")
		cmd.Env = append(os.Environ(),
			refreshHelperEnv+"=1",
			refreshHelperRealmEnv+"="+realm,
			"HOME="+home,
			"USERPROFILE="+home,
			// A cloud-shell environment changes the error text, nothing else.
			"REFRESH_TOKEN=",
			"SERVER_ENDPOINT=",
		)
		cmd.Stderr = os.Stderr
		stdin, err := cmd.StdinPipe()
		if err != nil {
			t.Fatalf("helper %d stdin: %v", i, err)
		}
		stdout, err := cmd.StdoutPipe()
		if err != nil {
			t.Fatalf("helper %d stdout: %v", i, err)
		}
		if err := cmd.Start(); err != nil {
			t.Fatalf("start helper %d: %v", i, err)
		}
		helpers[i] = helper{cmd: cmd, stdin: stdin, out: bufio.NewReader(stdout)}
	}
	for i, h := range helpers {
		line, err := h.out.ReadString('\n')
		if err != nil || strings.TrimSpace(line) != "ready" {
			t.Fatalf("helper %d did not become ready: %q, %v", i, line, err)
		}
	}
	for i, h := range helpers {
		if _, err := io.WriteString(h.stdin, "go\n"); err != nil {
			t.Fatalf("release helper %d: %v", i, err)
		}
	}

	results := make([]helperResult, n)
	for i, h := range helpers {
		found := false
		for {
			line, err := h.out.ReadString('\n')
			if rest, ok := strings.CutPrefix(strings.TrimSpace(line), "result "); ok {
				if jerr := json.Unmarshal([]byte(rest), &results[i]); jerr != nil {
					t.Fatalf("helper %d result %q: %v", i, rest, jerr)
				}
				found = true
			}
			if err != nil {
				break
			}
		}
		if err := h.cmd.Wait(); err != nil {
			t.Fatalf("helper %d: %v", i, err)
		}
		if !found {
			t.Fatalf("helper %d reported no result", i)
		}
	}
	return results
}

// Processes that find the access token expired together must all end up with a
// working token, whichever way the identity provider treats refresh tokens,
// and must leave a credential file the next refresh can still use.
//
// With a rotating provider this fails without cross-process serialisation: both
// processes present the same refresh token, the provider honours the first and
// rejects the second, and the second tells the user "session expired. Run:
// kube-dc login ..." although the session is alive.
func TestConcurrentRefreshAcrossProcesses(t *testing.T) {
	for _, tc := range []struct {
		name      string
		rotate    bool
		processes int
	}{
		{name: "reusable refresh tokens, two processes", rotate: false, processes: 2},
		{name: "rotating refresh tokens, two processes", rotate: true, processes: 2},
		{name: "rotating refresh tokens, burst of six", rotate: true, processes: 6},
	} {
		t.Run(tc.name, func(t *testing.T) {
			const seed = "refresh-0"
			idp := newFakeIDP(tc.rotate, seed)
			srv := httptest.NewServer(idp)
			defer srv.Close()
			home, mgr := seedExpiredCredentials(t, srv.URL, seed)

			// Two rounds: the second starts from whatever refresh token the
			// first round left on disk, so a round that stored a revoked one
			// is caught as a failed login, the way a user would meet it.
			for round := 1; round <= 2; round++ {
				if round > 1 {
					expireStoredAccessToken(t, mgr)
				}
				results := runConcurrentRefreshers(t, home, tc.processes, testRealm)

				for i, res := range results {
					if res.Error != "" {
						t.Errorf("round %d: process %d failed: %s", round, i, res.Error)
						continue
					}
					if !idp.issuedAccess(res.Token) {
						t.Errorf("round %d: process %d returned a token the provider never issued", round, i)
					}
				}

				stored, err := mgr.LoadForRealm(testServer, testRealm)
				if err != nil {
					t.Fatalf("round %d: credential file unreadable after concurrent refresh: %v", round, err)
				}
				if !stored.IsAccessTokenValid() || !idp.issuedAccess(stored.AccessToken) {
					t.Errorf("round %d: stored access token is not a live token from the provider", round)
				}
				if !idp.accepts(stored.RefreshToken) {
					t.Errorf("round %d: stored refresh token %q is no longer accepted by the provider", round, stored.RefreshToken)
				}

				// One expiry needs one grant. More than one means the
				// processes did not see each other's work; under rotation the
				// extra grants are the ones that get rejected.
				granted, rejected, maxInFlight := idp.snapshot()
				if granted != round || rejected != 0 || maxInFlight > 1 {
					t.Errorf("round %d: provider saw %d granted and %d rejected refreshes (want %d and 0), up to %d at once (want 1)",
						round, granted, rejected, round, maxInFlight)
				}
			}
		})
	}
}

// A kubeconfig context written before contexts named a realm asks for none and
// is served from the legacy single file, while a refresh saves under the realm
// stored inside that file. The processes that waited for the lock must find
// that save; reading the legacy file again would hand them the refresh token
// the first process has just used up.
func TestConcurrentRefreshFromTheLegacyFile(t *testing.T) {
	const seed = "refresh-0"
	idp := newFakeIDP(true, seed)
	srv := httptest.NewServer(idp)
	defer srv.Close()
	home, mgr := seedExpiredCredentials(t, srv.URL, seed)

	// Turn the seeded realm file into a legacy file that names its realm.
	dir := filepath.Join(home, ".kube-dc", "credentials")
	files, err := filepath.Glob(filepath.Join(dir, "*.json"))
	if err != nil || len(files) != 1 {
		t.Fatalf("want one seeded credential file, got %v (%v)", files, err)
	}
	legacy, err := mgr.Load(testServer)
	if err != nil {
		t.Fatal(err)
	}
	legacy.Realm = ""
	if err := mgr.Save(legacy); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(files[0]); err != nil {
		t.Fatal(err)
	}
	legacyFiles, _ := filepath.Glob(filepath.Join(dir, "*.json"))
	if len(legacyFiles) != 1 {
		t.Fatalf("want one legacy credential file, got %v", legacyFiles)
	}
	data, err := os.ReadFile(legacyFiles[0])
	if err != nil {
		t.Fatal(err)
	}
	var raw map[string]any
	if err := json.Unmarshal(data, &raw); err != nil {
		t.Fatal(err)
	}
	raw["realm"] = testRealm
	if data, err = json.Marshal(raw); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(legacyFiles[0], data, 0600); err != nil {
		t.Fatal(err)
	}

	for round := 1; round <= 2; round++ {
		if round > 1 {
			expireStoredAccessToken(t, mgr)
		}
		for i, res := range runConcurrentRefreshers(t, home, 3, "") {
			if res.Error != "" {
				t.Errorf("round %d: process %d failed: %s", round, i, res.Error)
			} else if !idp.issuedAccess(res.Token) {
				t.Errorf("round %d: process %d returned a token the provider never issued", round, i)
			}
		}
		granted, rejected, maxInFlight := idp.snapshot()
		if granted != round || rejected != 0 || maxInFlight > 1 {
			t.Errorf("round %d: provider saw %d granted and %d rejected refreshes (want %d and 0), up to %d at once (want 1)",
				round, granted, rejected, round, maxInFlight)
		}
	}
}

// The lock exists to stop refreshers colliding; it must never be the reason a
// user cannot get a credential. When it cannot be taken at all (here: its path
// is occupied by a directory, standing in for a filesystem without lock
// support), the refresh goes ahead unlocked, as it did before the lock existed.
func TestRefreshProceedsWhenTheLockIsUnavailable(t *testing.T) {
	const seed = "refresh-0"
	idp := newFakeIDP(true, seed)
	idp.hold = 0
	srv := httptest.NewServer(idp)
	defer srv.Close()
	home, mgr := seedExpiredCredentials(t, srv.URL, seed)

	files, err := filepath.Glob(filepath.Join(home, ".kube-dc", "credentials", "*.json"))
	if err != nil || len(files) != 1 {
		t.Fatalf("want exactly one seeded credential file, got %v (%v)", files, err)
	}
	if err := os.Mkdir(files[0]+".lock", 0700); err != nil {
		t.Fatalf("occupy lock path: %v", err)
	}

	provider, err := NewProvider()
	if err != nil {
		t.Fatalf("provider: %v", err)
	}
	cred, err := provider.GetCredentialForRealm(testServer, testRealm)
	if err != nil {
		t.Fatalf("refresh without a lock: %v", err)
	}
	if !idp.issuedAccess(cred.Status.Token) {
		t.Error("returned a token the provider never issued")
	}
	stored, err := mgr.LoadForRealm(testServer, testRealm)
	if err != nil {
		t.Fatalf("load stored credentials: %v", err)
	}
	if stored.AccessToken != cred.Status.Token || !idp.accepts(stored.RefreshToken) {
		t.Error("the refreshed tokens were not written back to the credential file")
	}
}

// When another process still holds the lock after the wait, this one must not
// refresh beside it: that is the collision the lock exists to prevent. It
// reports a retryable error and asks the provider for nothing.
func TestRefreshDoesNotRunBesideAHolderThatHasNotFinished(t *testing.T) {
	const seed = "refresh-0"
	idp := newFakeIDP(true, seed)
	idp.hold = 0
	srv := httptest.NewServer(idp)
	defer srv.Close()
	_, mgr := seedExpiredCredentials(t, srv.URL, seed)

	stored, err := mgr.LoadForRealm(testServer, testRealm)
	if err != nil {
		t.Fatal(err)
	}
	release, err := mgr.Lock(stored)
	if err != nil {
		t.Fatal(err)
	}
	provider, err := NewProvider()
	if err != nil {
		t.Fatal(err)
	}
	provider.credMgr.LockWait = 100 * time.Millisecond

	if _, err := provider.GetCredentialForRealm(testServer, testRealm); err == nil || !strings.Contains(err.Error(), "Try again") {
		t.Errorf("want a retryable error while the lock is held, got %v", err)
	} else if strings.Contains(err.Error(), "session expired") {
		t.Errorf("the session is not expired, it is being refreshed: %v", err)
	}
	if granted, rejected, _ := idp.snapshot(); granted != 0 || rejected != 0 {
		t.Errorf("the provider saw %d granted and %d rejected requests; want none", granted, rejected)
	}

	// The holder finishes: the next attempt works and makes the one request.
	release()
	cred, err := provider.GetCredentialForRealm(testServer, testRealm)
	if err != nil || !idp.issuedAccess(cred.Status.Token) {
		t.Fatalf("after the holder released: %v", err)
	}
}

// A login or a logout that lands while the token request is out wins. The
// refresh must not write its own result over it.
func TestRefreshYieldsToALoginOrLogoutDuringTheRequest(t *testing.T) {
	const seed = "refresh-0"
	t.Run("login", func(t *testing.T) {
		idp := newFakeIDP(true, seed)
		idp.hold = 0
		srv := httptest.NewServer(idp)
		defer srv.Close()
		_, mgr := seedExpiredCredentials(t, srv.URL, seed)
		live := time.Now().Add(15 * time.Minute)
		login := &config.Credentials{
			Server: testServer, KeycloakURL: srv.URL, Realm: testRealm, ClientID: "kube-dc",
			AccessToken: testAccessToken(900, live), RefreshToken: "refresh-from-login",
			AccessTokenExpiry: live, RefreshTokenExpiry: time.Now().Add(24 * time.Hour),
		}
		// Save, not Store: this is the login that gave up waiting for the lock.
		idp.during = func() {
			if err := mgr.Save(login); err != nil {
				t.Error(err)
			}
		}
		provider, err := NewProvider()
		if err != nil {
			t.Fatal(err)
		}
		cred, err := provider.GetCredentialForRealm(testServer, testRealm)
		if err != nil {
			t.Fatal(err)
		}
		if cred.Status.Token != login.AccessToken {
			t.Error("the command did not use the credentials of the login that just happened")
		}
		stored, err := mgr.LoadForRealm(testServer, testRealm)
		if err != nil || stored.RefreshToken != "refresh-from-login" {
			t.Errorf("the refresh overwrote the login (stored refresh token %q, err %v)", stored.RefreshToken, err)
		}
	})
	t.Run("logout", func(t *testing.T) {
		idp := newFakeIDP(true, seed)
		idp.hold = 0
		srv := httptest.NewServer(idp)
		defer srv.Close()
		home, _ := seedExpiredCredentials(t, srv.URL, seed)
		dir := filepath.Join(home, ".kube-dc", "credentials")
		// Remove the file directly: this is the logout that gave up waiting.
		idp.during = func() {
			files, _ := filepath.Glob(filepath.Join(dir, "*.json"))
			for _, f := range files {
				if err := os.Remove(f); err != nil {
					t.Error(err)
				}
			}
		}
		provider, err := NewProvider()
		if err != nil {
			t.Fatal(err)
		}
		if _, err := provider.GetCredentialForRealm(testServer, testRealm); err == nil {
			t.Error("a command was given a credential after the logout")
		}
		if left, _ := filepath.Glob(filepath.Join(dir, "*.json")); len(left) != 0 {
			t.Errorf("the refresh brought back credentials the logout removed: %v", left)
		}
	})
}
