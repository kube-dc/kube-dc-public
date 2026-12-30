package main

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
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
	"github.com/shalb/kube-dc/cli/internal/kubeconfig"
	"github.com/shalb/kube-dc/cli/internal/testaccess"
	"github.com/shalb/kube-dc/cli/internal/testpki"
	"github.com/shalb/kube-dc/cli/pkg/credential"
)

// testJWT is an unsigned token with claims and sig as its signature part.
func testJWT(claims map[string]any, sig string) string {
	enc := func(v any) string { b, _ := json.Marshal(v); return base64.RawURLEncoding.EncodeToString(b) }
	return enc(map[string]any{"alg": "none"}) + "." + enc(claims) + "." + sig
}

// These tests run kube-dc session login and recover as Kube-DC Desktop does,
// against a stub sign-in service and API server.

const (
	loginIssuer  = cmdSessKeycloak + "/realms/acme"
	loginAttempt = "attempt-0123456789abcdef"
	loginCode    = "CODE-SENTINEL-c0de"
	// In every access token the stub issues.
	accessSentinel = "ACCESS-SENTINEL-c0de"
)

type loginStub struct {
	ca   *testpki.CA
	addr string
	home string
	kube string

	mu         sync.Mutex
	exchanges  int
	redirected int
	metaIssuer string
	metadata   int // status, 0 = 200
	answer     func(w http.ResponseWriter, r *http.Request)
}

func loginToken(change map[string]any) string {
	claims := map[string]any{
		"exp": time.Now().Add(15 * time.Minute).Unix(), "iss": loginIssuer, "azp": "kube-dc", "typ": "Bearer",
		"aud": "kube-dc", "sub": "user-1", "org": "acme", "sid": "s-1", "email": "alice@example.com",
		"namespaces": []string{"acme-dev", "acme-prod"},
	}
	for k, v := range change {
		claims[k] = v
	}
	return testJWT(claims, accessSentinel)
}

func answerTokens(w http.ResponseWriter, access string) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"access_token": access, "refresh_token": cmdRefresh, "id_token": cmdIDToken, "token_type": "Bearer",
	})
}

func (s *loginStub) count() int { s.mu.Lock(); defer s.mu.Unlock(); return s.exchanges }

func newLoginStub(t *testing.T) *loginStub {
	t.Helper()
	s := &loginStub{ca: testpki.NewCA(t, "test CA"), metaIssuer: loginIssuer}
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		defer s.mu.Unlock()
		switch r.URL.Path {
		case "/version":
			w.WriteHeader(http.StatusForbidden)
		case "/realms/acme/.well-known/openid-configuration":
			if s.metadata != 0 {
				w.WriteHeader(s.metadata)
				return
			}
			// "iss" is not announced: a program's login requires it anyway.
			_ = json.NewEncoder(w).Encode(map[string]any{"issuer": s.metaIssuer})
		case "/realms/acme/protocol/openid-connect/token":
			s.exchanges++
			if s.answer != nil {
				s.answer(w, r)
				return
			}
			answerTokens(w, loginToken(nil))
		case "/redirected":
			s.redirected++
		default:
			http.NotFound(w, r)
		}
	}))
	srv.TLS = &tls.Config{Certificates: []tls.Certificate{s.ca.ServerCert(t, "login.example.test", "kube-api.example.test")}}
	srv.StartTLS()
	t.Cleanup(srv.Close)
	s.addr = srv.Listener.Addr().String()
	dialLoginStub(t, s.addr)

	// kubectl's route to the API server: a proxy that the kubeconfig names.
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodConnect || r.Host != "kube-api.example.test:6443" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		up, err := net.Dial("tcp", s.addr)
		if err != nil {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		// The answer goes out after the hijack, and the hijacked reader is the
		// one that is copied: the server may already hold the client's first bytes.
		down, buffered, err := http.NewResponseController(w).Hijack()
		if err != nil {
			up.Close()
			return
		}
		_, _ = io.WriteString(down, "HTTP/1.1 200 OK\r\n\r\n")
		go func() { _, _ = io.Copy(up, buffered); up.Close() }()
		go func() { _, _ = io.Copy(down, up); down.Close() }()
	}))
	t.Cleanup(proxy.Close)

	s.home = t.TempDir()
	testaccess.Private(t, s.home)
	s.kube = filepath.Join(s.home, ".kube", "config")
	t.Setenv("HOME", s.home)
	t.Setenv("USERPROFILE", s.home)
	t.Setenv("KUBECONFIG", s.kube)
	mgr, err := kubeconfig.NewManager()
	if err != nil {
		t.Fatal(err)
	}
	if err := mgr.Save(&kubeconfig.Config{
		APIVersion: "v1", Kind: "Config", CurrentContext: "other",
		Clusters: []kubeconfig.NamedCluster{
			{Name: "other", Cluster: kubeconfig.Cluster{Server: "https://other.example.test:6443"}},
			{Name: "kube-dc-example.test-acme", Cluster: kubeconfig.Cluster{Server: cmdSessServer, ProxyURL: proxy.URL}},
		},
		Users:    []kubeconfig.NamedUser{{Name: "other", User: kubeconfig.User{Extra: map[string]any{"token": "other-token"}}}},
		Contexts: []kubeconfig.NamedContext{{Name: "other", Context: kubeconfig.Context{Cluster: "other", User: "other"}}},
	}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(s.caFile(), []byte(s.ca.PEM), 0600); err != nil {
		t.Fatal(err)
	}
	return s
}

func (s *loginStub) caFile() string { return filepath.Join(s.home, "ca.pem") }

func dialLoginStub(t *testing.T, addr string) {
	prev := auth.DialContext
	auth.DialContext = func(ctx context.Context, network, a string) (net.Conn, error) {
		if a != "login.example.test:443" {
			return nil, fmt.Errorf("test refuses %s", a)
		}
		return (&net.Dialer{}).DialContext(ctx, network, addr)
	}
	t.Cleanup(func() { auth.DialContext = prev })
}

// loginArgs is a complete command; change replaces or, with "", drops flags.
func (s *loginStub) loginArgs(change map[string]string) []string {
	flags := map[string]string{
		"server": cmdSessServer, "realm": "acme", "output": "json", "issuer": loginIssuer, "client": "kube-dc",
		"ca-cert": s.caFile(), "ca-cert-sha256": s.ca.SHA256, "attempt": loginAttempt,
		"not-after": time.Now().Add(time.Minute).Format(time.RFC3339Nano), "authorization": "stdin",
	}
	for k, v := range change {
		flags[k] = v
	}
	args := []string{}
	for k, v := range flags {
		if v != "" {
			args = append(args, "--"+k+"="+v)
		}
	}
	return args
}

func (s *loginStub) recoverArgs(extra ...string) []string {
	return sessionArgsFor(s.ca.SHA256, "recover", append([]string{"--attempt", loginAttempt}, extra...)...)
}

func sessionArgsFor(ca, verb string, extra ...string) []string {
	return append([]string{"session", verb, "--server", cmdSessServer, "--realm", "acme", "-o", "json", "--ca-cert-sha256", ca}, extra...)
}

// gate is the program's side: it finds the questions on standard error and
// gives each to answer, which writes to the login's standard input.
type gate struct {
	mu     sync.Mutex
	all    bytes.Buffer
	line   string
	steps  []string
	answer func(step string, stdin io.WriteCloser)
	stdin  io.WriteCloser
}

func (g *gate) Write(p []byte) (int, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.all.Write(p)
	g.line += string(p)
	for {
		line, rest, ok := strings.Cut(g.line, "\n")
		if !ok {
			return len(p), nil
		}
		g.line = rest
		if q, ok := strings.CutPrefix(line, loginGatePrefix); ok {
			var question struct{ Attempt, Step string }
			_ = json.Unmarshal([]byte(q), &question)
			if question.Attempt != loginAttempt {
				question.Step = "wrong attempt"
			}
			g.steps = append(g.steps, question.Step)
			go g.answer(question.Step, g.stdin)
		}
	}
}

func allowAll(step string, stdin io.WriteCloser) { _, _ = io.WriteString(stdin, "allow "+step+"\n") }

type loginRun struct {
	args map[string]string
	// answer defaults to allowAll.
	answer func(step string, stdin io.WriteCloser)
	// browser defaults to a person who signs in.
	browser func(redirect string, q url.Values)
	// started can keep the attempt to change what it is about to use.
	started func(*credential.Login)

	opened bool
	stdin  io.WriteCloser
}

type loginResult struct {
	stdout, stderr string
	steps          []string
	code           int
	session        credential.Session
}

func signIn(redirect string, q url.Values) {
	visit(redirect, url.Values{"code": {loginCode}, "state": {q.Get("state")}, "iss": {loginIssuer}})
}

func visit(redirect string, q url.Values) {
	resp, err := http.Get(redirect + "?" + q.Encode())
	if err == nil {
		resp.Body.Close()
	}
}

func (s *loginStub) login(t *testing.T, r *loginRun) loginResult {
	t.Helper()
	if r.answer == nil {
		r.answer = allowAll
	}
	if r.browser == nil {
		r.browser = signIn
	}
	in, stdin := io.Pipe()
	defer stdin.Close()
	r.stdin = stdin
	g := &gate{answer: r.answer, stdin: stdin}
	var out bytes.Buffer
	// The command as it is, with the browser replaced.
	cmd := sessionLoginCmd(func(l *credential.Login, cfg *auth.OAuthConfig) {
		if r.started != nil {
			r.started(l)
		}
		cfg.Program.OpenBrowser = func(u string) error {
			r.opened = true
			parsed, err := url.Parse(u)
			if err != nil {
				return err
			}
			r.browser(parsed.Query().Get("redirect_uri"), parsed.Query())
			return nil
		}
	})
	cmd.SetArgs(s.loginArgs(r.args))
	cmd.SetIn(in)
	cmd.SetOut(&out)
	cmd.SetErr(g)
	cmd.SilenceErrors = true
	res := loginResult{}
	res.code, res.stderr = classifyExecuteErr(cmd.ExecuteContext(context.Background()))
	if res.code == 0 {
		if err := json.Unmarshal(out.Bytes(), &res.session); err != nil {
			t.Fatalf("not one JSON object: %q", out.String())
		}
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	res.stdout, res.stderr, res.steps = out.String(), g.all.String()+res.stderr, append([]string(nil), g.steps...)
	noSecrets(t, "standard output", res.stdout)
	noSecrets(t, "standard error", res.stderr)
	s.checkStoreSecrets(t)
	return res
}

func noSecrets(t *testing.T, where, text string) {
	t.Helper()
	for _, secret := range []string{cmdRefresh, cmdIDToken, accessSentinel, loginCode} {
		if strings.Contains(text, secret) {
			t.Errorf("%s holds %s", where, secret)
		}
	}
}

// checkStoreSecrets looks for tokens in every file of the home folder. Only a
// credential file, or the temporary file of one, may hold any.
func (s *loginStub) checkStoreSecrets(t *testing.T) {
	t.Helper()
	store := filepath.Join(s.home, ".kube-dc", "credentials")
	err := filepath.Walk(s.home, func(p string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() || filepath.Dir(p) == store && strings.Contains(info.Name(), ".json") && !strings.HasSuffix(p, ".lock") {
			return err
		}
		if strings.HasSuffix(p, ".lock") {
			// Always empty, and Windows lets nobody read one that is held.
			if info.Size() != 0 {
				t.Errorf("the lock file %s is not empty", p)
			}
			return nil
		}
		data, err := os.ReadFile(p)
		noSecrets(t, p, string(data))
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}

func (s *loginStub) record(t *testing.T) *config.Credentials {
	t.Helper()
	mgr, err := config.NewCredentialsManager()
	if err != nil {
		t.Fatal(err)
	}
	c, err := mgr.LoadForRealm(cmdSessServer, "acme")
	if err != nil {
		return nil
	}
	return c
}

func (s *loginStub) contexts(t *testing.T) (current string, names map[string]bool) {
	t.Helper()
	mgr, err := kubeconfig.NewManager()
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := mgr.Load()
	if err != nil {
		t.Fatal(err)
	}
	names = map[string]bool{}
	for _, c := range cfg.Contexts {
		names[c.Name] = true
	}
	return cfg.CurrentContext, names
}

// nothingStored fails unless the store has no sign-in and the kubeconfig only
// what was there before.
func (s *loginStub) nothingStored(t *testing.T) {
	t.Helper()
	if c := s.record(t); c != nil {
		t.Errorf("a sign-in was stored: generation %s", c.Generation)
	}
	if current, names := s.contexts(t); current != "other" || len(names) != 1 {
		t.Errorf("the kubeconfig changed: current %q, contexts %v", current, names)
	}
}

func (s *loginStub) allStored(t *testing.T, generation string) {
	t.Helper()
	if c := s.record(t); c == nil || c.Generation != generation || c.RefreshToken != cmdRefresh {
		t.Errorf("the sign-in is not stored as generation %s", generation)
	}
	current, names := s.contexts(t)
	if current != "other" || !names["other"] || !names["kube-dc/example.test/acme/dev"] || !names["kube-dc/example.test/acme/prod"] {
		t.Errorf("current %q, contexts %v", current, names)
	}
}

func TestSessionLoginStoresTheSignInAndSaysWhich(t *testing.T) {
	s := newLoginStub(t)
	r := s.login(t, &loginRun{})
	if r.code != 0 || strings.Join(r.steps, " ") != "exchange commit" {
		t.Fatalf("exit %d, steps %v: %s", r.code, r.steps, r.stderr)
	}
	var got map[string]any
	if err := json.Unmarshal([]byte(r.stdout), &got); err != nil {
		t.Fatalf("not one JSON object: %q", r.stdout)
	}
	for k, want := range map[string]string{
		"apiVersion": "session.kube-dc.com/v1", "kind": "SessionLogin", "attempt": loginAttempt, "issuer": loginIssuer,
		"clientId": "kube-dc", "organization": "acme", "realm": "acme", "subject": "user-1", "state": "active",
	} {
		if got[k] != want {
			t.Errorf("%s = %v, want %s", k, got[k], want)
		}
	}
	if _, ok := got["accessToken"]; ok {
		t.Error("the result holds a token")
	}
	s.allStored(t, r.session.Generation)

	// The app's next step, with that generation.
	if _, errOut, code := runSession(t, nil, sessionArgsFor(s.ca.SHA256, "status", "--expect-generation", r.session.Generation)...); code != 0 {
		t.Errorf("session status: exit %d: %s", code, errOut)
	}
	// Killed before its reply: the same answer, and contexts that the person
	// deleted since are not written again.
	mgr, _ := kubeconfig.NewManager()
	if err := mgr.RemoveContext("kube-dc/example.test/acme/prod"); err != nil {
		t.Fatal(err)
	}
	out, errOut, code := runSession(t, nil, s.recoverArgs()...)
	if code != 0 || out != r.stdout {
		t.Errorf("recover: exit %d, %q, want %q: %s", code, out, r.stdout, errOut)
	}
	if _, names := s.contexts(t); names["kube-dc/example.test/acme/prod"] {
		t.Error("recover wrote a context the person had deleted")
	}
	// An attempt is used once.
	if r := s.login(t, &loginRun{}); r.code != exitSessionOther || s.count() != 1 {
		t.Errorf("a used attempt: exit %d, %d exchanges", r.code, s.count())
	}
}

func TestSessionLoginMismatchBeforeTheBrowser(t *testing.T) {
	for name, change := range map[string]map[string]string{
		"server":        {"server": "https://kube-api.other.test:6443"},
		"issuer":        {"issuer": "https://login.other.test/realms/acme"},
		"client":        {"client": "kube-dc-admin"},
		"CA missing":    {"ca-cert": ""},
		"CA not pinned": {"ca-cert-sha256": ""},
		"another CA":    {"ca-cert-sha256": strings.Repeat("ab", 32)},
	} {
		t.Run(name, func(t *testing.T) {
			s := newLoginStub(t)
			run := &loginRun{args: change}
			if r := s.login(t, run); r.code != exitSessionMismatch || run.opened || s.count() != 0 {
				t.Errorf("exit %d, browser %v, %d exchanges: %s", r.code, run.opened, s.count(), r.stderr)
			}
			s.nothingStored(t)
		})
	}
	t.Run("the provider names another issuer", func(t *testing.T) {
		s := newLoginStub(t)
		s.metaIssuer = "https://login.other.test/realms/acme"
		run := &loginRun{}
		if r := s.login(t, run); r.code != exitSessionMismatch || run.opened || s.count() != 0 {
			t.Errorf("exit %d, browser %v: %s", r.code, run.opened, r.stderr)
		}
	})
	t.Run("the API server has another CA", func(t *testing.T) {
		s := newLoginStub(t)
		other := testpki.NewCA(t, "other CA")
		if err := os.WriteFile(s.caFile(), []byte(other.PEM), 0600); err != nil {
			t.Fatal(err)
		}
		run := &loginRun{args: map[string]string{"ca-cert-sha256": other.SHA256}}
		if r := s.login(t, run); r.code != exitSessionMismatch || run.opened {
			t.Errorf("exit %d, browser %v: %s", r.code, run.opened, r.stderr)
		}
	})
	t.Run("the provider cannot be read", func(t *testing.T) {
		s := newLoginStub(t)
		s.metadata = http.StatusBadGateway
		run := &loginRun{}
		if r := s.login(t, run); r.code != exitSessionRetryable || run.opened {
			t.Errorf("exit %d, browser %v: %s", r.code, run.opened, r.stderr)
		}
	})
}

// Each pinned field changed after the browser opened, and again after the
// exchange.
func TestSessionLoginMismatchLater(t *testing.T) {
	other := testpki.NewCA(t, "other CA")
	for name, change := range map[string]func(*config.Credentials){
		"server":   func(c *config.Credentials) { c.Server = "https://kube-api.other.test:6443" },
		"issuer":   func(c *config.Credentials) { c.KeycloakURL = "https://login.other.test" },
		"realm":    func(c *config.Credentials) { c.Realm = "other" },
		"client":   func(c *config.Credentials) { c.ClientID = "other" },
		"CA":       func(c *config.Credentials) { c.CACert = other.PEM },
		"no CA":    func(c *config.Credentials) { c.CACert = "" },
		"insecure": func(c *config.Credentials) { c.Insecure = true },
	} {
		t.Run("before the exchange/"+name, func(t *testing.T) {
			s := newLoginStub(t)
			var l *credential.Login
			r := s.login(t, &loginRun{started: func(started *credential.Login) { l = started }, browser: func(redirect string, q url.Values) {
				change(l.Record)
				signIn(redirect, q)
			}})
			if r.code != exitSessionMismatch || s.count() != 0 || len(r.steps) != 0 {
				t.Errorf("exit %d, %d exchanges, steps %v: %s", r.code, s.count(), r.steps, r.stderr)
			}
			s.nothingStored(t)
		})
		t.Run("before the store/"+name, func(t *testing.T) {
			s := newLoginStub(t)
			var l *credential.Login
			s.answer = func(w http.ResponseWriter, _ *http.Request) {
				change(l.Record)
				answerTokens(w, loginToken(nil))
			}
			r := s.login(t, &loginRun{started: func(started *credential.Login) { l = started }})
			if r.code != exitSessionMismatch || s.count() != 1 || len(r.steps) != 1 {
				t.Errorf("exit %d, %d exchanges, steps %v: %s", r.code, s.count(), r.steps, r.stderr)
			}
			s.nothingStored(t)
		})
	}
	for name, claims := range map[string]map[string]any{
		"issuer": {"iss": "https://login.other.test/realms/acme"}, "client": {"azp": "other"}, "organization": {"org": "other"},
	} {
		t.Run("a token of another "+name, func(t *testing.T) {
			s := newLoginStub(t)
			s.answer = func(w http.ResponseWriter, _ *http.Request) { answerTokens(w, loginToken(claims)) }
			if r := s.login(t, &loginRun{}); r.code != exitSessionMismatch {
				t.Errorf("exit %d: %s", r.code, r.stderr)
			}
			s.nothingStored(t)
		})
	}
}

func TestSessionLoginCallbacks(t *testing.T) {
	short := func() map[string]string {
		return map[string]string{"not-after": time.Now().Add(700 * time.Millisecond).Format(time.RFC3339Nano)}
	}
	t.Run("wrong state", func(t *testing.T) {
		s := newLoginStub(t)
		r := s.login(t, &loginRun{args: short(), browser: func(redirect string, _ url.Values) {
			visit(redirect, url.Values{"code": {loginCode}, "state": {"other"}, "iss": {loginIssuer}})
		}})
		if r.code != exitSessionWithdrawn || s.count() != 0 {
			t.Errorf("exit %d, %d exchanges", r.code, s.count())
		}
		s.nothingStored(t)
	})
	for name, iss := range map[string][]string{"wrong issuer": {"https://login.other.test/realms/acme"}, "no issuer": nil} {
		t.Run(name, func(t *testing.T) {
			s := newLoginStub(t)
			r := s.login(t, &loginRun{browser: func(redirect string, q url.Values) {
				answer := url.Values{"code": {loginCode}, "state": {q.Get("state")}}
				if iss != nil {
					answer["iss"] = iss
				}
				visit(redirect, answer)
				signIn(redirect, q) // the attempt is over
			}})
			if r.code != exitSessionMismatch || s.count() != 0 {
				t.Errorf("exit %d, %d exchanges: %s", r.code, s.count(), r.stderr)
			}
			s.nothingStored(t)
		})
	}
	t.Run("replayed", func(t *testing.T) {
		s := newLoginStub(t)
		r := s.login(t, &loginRun{
			// The first callback is held at the question, then refused; the
			// replay comes before and after.
			answer: func(_ string, stdin io.WriteCloser) {
				time.Sleep(200 * time.Millisecond)
				_, _ = io.WriteString(stdin, "deny\n")
			},
			browser: func(redirect string, q url.Values) {
				go signIn(redirect, q)
				time.Sleep(50 * time.Millisecond)
				signIn(redirect, q)
				signIn(redirect, q)
			}})
		if r.code != exitSessionWithdrawn || s.count() != 0 || len(r.steps) != 1 {
			t.Errorf("exit %d, %d exchanges, steps %v", r.code, s.count(), r.steps)
		}
		s.nothingStored(t)
	})
}

func TestSessionLoginWithdrawn(t *testing.T) {
	refuse := func(at string, how func(io.WriteCloser)) func(string, io.WriteCloser) {
		return func(step string, stdin io.WriteCloser) {
			if step == at {
				how(stdin)
			} else {
				allowAll(step, stdin)
			}
		}
	}
	for how, answer := range map[string]func(io.WriteCloser){
		"denied":        func(in io.WriteCloser) { _, _ = io.WriteString(in, "deny\n") },
		"input closed":  func(in io.WriteCloser) { in.Close() },
		"half an allow": func(in io.WriteCloser) { _, _ = io.WriteString(in, "allow"); in.Close() },
		"another step":  func(in io.WriteCloser) { allowAll("other", in) },
	} {
		for step, exchanges := range map[string]int{"exchange": 0, "commit": 1} {
			t.Run(step+"/"+how, func(t *testing.T) {
				s := newLoginStub(t)
				if r := s.login(t, &loginRun{answer: refuse(step, answer)}); r.code != exitSessionWithdrawn || s.count() != exchanges || r.stdout != "" {
					t.Errorf("exit %d, %d exchanges: %s", r.code, s.count(), r.stderr)
				}
				s.nothingStored(t)
				if _, _, code := runSession(t, nil, s.recoverArgs()...); code != exitSessionNotSignedIn {
					t.Errorf("recover: exit %d", code)
				}
			})
		}
	}
	t.Run("a question nobody answers", func(t *testing.T) {
		s := newLoginStub(t)
		if r := s.login(t, &loginRun{answer: func(string, io.WriteCloser) {}}); r.code != exitSessionWithdrawn || s.count() != 0 {
			t.Errorf("exit %d, %d exchanges: %s", r.code, s.count(), r.stderr)
		}
	})
	t.Run("while the browser is open", func(t *testing.T) {
		s := newLoginStub(t)
		run := &loginRun{}
		run.browser = func(redirect string, q url.Values) {
			run.stdin.Close()
			time.Sleep(200 * time.Millisecond)
			signIn(redirect, q)
		}
		if r := s.login(t, run); r.code != exitSessionWithdrawn || s.count() != 0 {
			t.Errorf("exit %d, %d exchanges: %s", r.code, s.count(), r.stderr)
		}
		s.nothingStored(t)
	})
	t.Run("an answer nobody asked for", func(t *testing.T) {
		s := newLoginStub(t)
		run := &loginRun{}
		run.browser = func(redirect string, q url.Values) {
			allowAll("exchange", run.stdin)
			time.Sleep(200 * time.Millisecond)
			signIn(redirect, q)
		}
		if r := s.login(t, run); r.code != exitSessionWithdrawn || s.count() != 0 {
			t.Errorf("exit %d, %d exchanges: %s", r.code, s.count(), r.stderr)
		}
	})
	t.Run("while waiting for the lock", func(t *testing.T) {
		s := newLoginStub(t)
		mgr, err := config.NewCredentialsManager()
		if err != nil {
			t.Fatal(err)
		}
		release, err := mgr.LockRealm(cmdSessServer, "acme", time.Time{})
		if err != nil {
			t.Fatal(err)
		}
		defer release()
		run := &loginRun{}
		s.answer = func(w http.ResponseWriter, _ *http.Request) {
			time.AfterFunc(500*time.Millisecond, func() { run.stdin.Close() })
			answerTokens(w, loginToken(nil))
		}
		start := time.Now()
		if r := s.login(t, run); r.code != exitSessionWithdrawn || s.count() != 1 || len(r.steps) != 1 {
			t.Errorf("exit %d, %d exchanges, steps %v: %s", r.code, s.count(), r.steps, r.stderr)
		}
		if took := time.Since(start); took > 10*time.Second {
			t.Errorf("a withdrawn login waited %s for the lock", took)
		}
		s.nothingStored(t)
	})
}

func TestSessionLoginDeadline(t *testing.T) {
	soon := func(d time.Duration) map[string]string {
		return map[string]string{"not-after": time.Now().Add(d).Format(time.RFC3339Nano)}
	}
	t.Run("passed", func(t *testing.T) {
		s := newLoginStub(t)
		run := &loginRun{args: soon(-time.Second)}
		if r := s.login(t, run); r.code != exitSessionWithdrawn || run.opened {
			t.Errorf("exit %d, browser %v", r.code, run.opened)
		}
	})
	for step, exchanges := range map[string]int{"exchange": 0, "commit": 1} {
		t.Run("passes at "+step, func(t *testing.T) {
			s := newLoginStub(t)
			r := s.login(t, &loginRun{args: soon(4 * time.Second), answer: func(at string, stdin io.WriteCloser) {
				if at == step {
					time.Sleep(4100 * time.Millisecond)
				}
				allowAll(at, stdin)
			}})
			if r.code != exitSessionWithdrawn || s.count() != exchanges {
				t.Errorf("exit %d, %d exchanges: %s", r.code, s.count(), r.stderr)
			}
			s.nothingStored(t)
		})
	}
	// Allowed in time, but the disk took until after the deadline.
	t.Run("passes during the save", func(t *testing.T) {
		s := newLoginStub(t)
		atomicfile.AtStep = func(path string, step atomicfile.Step) {
			if strings.HasSuffix(path, ".json") && step == atomicfile.StepWritten {
				time.Sleep(1600 * time.Millisecond)
			}
		}
		defer func() { atomicfile.AtStep = nil }()
		if r := s.login(t, &loginRun{args: soon(1500 * time.Millisecond)}); r.code != exitSessionWithdrawn {
			t.Errorf("exit %d: %s", r.code, r.stderr)
		}
		s.nothingStored(t)
	})
}

func TestSessionLoginProviderFailures(t *testing.T) {
	for name, c := range map[string]struct {
		answer func(w http.ResponseWriter, r *http.Request)
		code   int
	}{
		"redirect": {func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Location", cmdSessKeycloak+"/redirected?"+cmdRefresh)
			w.WriteHeader(http.StatusTemporaryRedirect)
		}, exitSessionOther},
		"unavailable": {func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = io.WriteString(w, cmdRefresh)
		}, exitSessionRetryable},
		"refused": {func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = io.WriteString(w, `{"error":"invalid_grant","error_description":"`+cmdRefresh+`"}`)
		}, exitSessionOther},
		"no refresh token": {func(w http.ResponseWriter, _ *http.Request) {
			_ = json.NewEncoder(w).Encode(map[string]any{"access_token": loginToken(nil)})
		}, exitSessionOther},
		"not a token": {func(w http.ResponseWriter, _ *http.Request) { answerTokens(w, accessSentinel) }, exitSessionOther},
	} {
		t.Run(name, func(t *testing.T) {
			s := newLoginStub(t)
			s.answer = c.answer
			if r := s.login(t, &loginRun{}); r.code != c.code || s.count() != 1 || s.redirected != 0 {
				t.Errorf("exit %d, want %d; %d exchanges, %d redirected: %s", r.code, c.code, s.count(), s.redirected, r.stderr)
			}
			s.nothingStored(t)
		})
	}
}

func TestSessionLoginWithoutContextsIsFinishedByRecover(t *testing.T) {
	s := newLoginStub(t)
	if err := os.Chmod(s.kube, 0400); err != nil {
		t.Fatal(err)
	}
	if os.Geteuid() == 0 {
		t.Skip("root can write a read-only file")
	}
	if r := s.login(t, &loginRun{}); r.code != exitSessionIncomplete || r.stdout != "" {
		t.Fatalf("exit %d: %s", r.code, r.stderr)
	}
	if _, _, code := runSession(t, nil, s.recoverArgs()...); code != exitSessionIncomplete {
		t.Errorf("recover: exit %d", code)
	}
	if err := os.Chmod(s.kube, 0600); err != nil {
		t.Fatal(err)
	}
	out, errOut, code := runSession(t, nil, s.recoverArgs()...)
	if code != 0 {
		t.Fatalf("recover: exit %d: %s", code, errOut)
	}
	var got credential.Session
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatal(err)
	}
	s.allStored(t, got.Generation)
}

// killPoints are the durable writes of a login, in order: just before and
// just after each replace, and before the reply.
var killPoints = []struct {
	name           string
	signIn, finish bool // the sign-in is stored; recover finishes it
}{
	{"1 attempt synced", false, false}, {"1 attempt renamed", false, false},
	{"1 record synced", false, false}, {"1 record renamed", true, true},
	{"1 kubeconfig synced", true, true}, {"1 kubeconfig renamed", true, true},
	{"2 attempt synced", true, true}, {"2 attempt renamed", true, true},
	{"reply", true, true},
}

func (s *loginStub) killAt(t *testing.T, point string) {
	t.Helper()
	s.runHelper(t, point, syscall.SIGKILL)
}

// runHelper runs the login in a process of its own, sends sig when it stands at
// point, and returns its exit code.
func (s *loginStub) runHelper(t *testing.T, point string, sig syscall.Signal) int {
	t.Helper()
	ready := filepath.Join(s.home, "ready")
	_ = os.Remove(ready)
	args, _ := json.Marshal(s.loginArgs(nil))
	cmd := exec.Command(os.Args[0], "-test.run=^TestSessionLoginHelperProcess$", "-test.count=1")
	cmd.Env = append(os.Environ(), "KUBE_DC_TEST_LOGIN_ARGS="+string(args), "KUBE_DC_TEST_LOGIN_ADDR="+s.addr,
		"KUBE_DC_TEST_LOGIN_POINT="+point, "KUBE_DC_TEST_LOGIN_READY="+ready)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	g := &gate{answer: allowAll, stdin: stdin}
	cmd.Stdout, cmd.Stderr = &out, g
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	exited := make(chan error, 1)
	go func() { exited <- cmd.Wait() }()
	for deadline := time.Now().Add(30 * time.Second); ; time.Sleep(2 * time.Millisecond) {
		if _, err := os.Stat(ready); err == nil {
			break
		}
		select {
		case err := <-exited:
			t.Fatalf("the login ended before %q: %v\n%s", point, err, g.all.String())
		default:
		}
		if time.Now().After(deadline) {
			_ = cmd.Process.Kill()
			t.Fatalf("the login did not reach %q", point)
		}
	}
	if err := cmd.Process.Signal(sig); err != nil {
		t.Fatal(err)
	}
	err = <-exited
	var ended *exec.ExitError
	if err != nil && !errors.As(err, &ended) {
		t.Fatalf("wait: %v", err)
	}
	code := cmd.ProcessState.ExitCode()
	noSecrets(t, "standard output", out.String())
	noSecrets(t, "standard error", g.all.String())
	s.checkStoreSecrets(t)
	return code
}

// TestSessionLoginHelperProcess is that process.
func TestSessionLoginHelperProcess(t *testing.T) {
	point := os.Getenv("KUBE_DC_TEST_LOGIN_POINT")
	if point == "" {
		t.Skip("helper process")
	}
	dialLoginStub(t, os.Getenv("KUBE_DC_TEST_LOGIN_ADDR"))
	pause := func() {
		_ = os.WriteFile(os.Getenv("KUBE_DC_TEST_LOGIN_READY"), nil, 0600)
		time.Sleep(2 * time.Second)
	}
	writes := map[string]int{}
	atomicfile.AtStep = func(path string, step atomicfile.Step) {
		kind := map[string]string{".attempt": "attempt", ".json": "record", "": "kubeconfig"}[filepath.Ext(path)]
		if step == atomicfile.StepCreated {
			writes[kind]++
		}
		if fmt.Sprintf("%d %s %s", writes[kind], kind, step) == point {
			pause()
		}
	}
	var args []string
	if err := json.Unmarshal([]byte(os.Getenv("KUBE_DC_TEST_LOGIN_ARGS")), &args); err != nil {
		os.Exit(90)
	}
	cmd := sessionLoginCmd(func(_ *credential.Login, cfg *auth.OAuthConfig) {
		cfg.Program.OpenBrowser = func(u string) error {
			parsed, _ := url.Parse(u)
			if point == "browser" {
				pause()
			}
			signIn(parsed.Query().Get("redirect_uri"), parsed.Query())
			return nil
		}
	})
	cmd.SetArgs(args)
	cmd.SetOut(replyPause(func() {
		if point == "reply" {
			pause()
		}
	}))
	cmd.SetErr(os.Stderr)
	cmd.SilenceErrors = true
	code, msg := classifyExecuteErr(cmd.ExecuteContext(context.Background()))
	fmt.Fprintln(os.Stderr, msg)
	os.Exit(code)
}

// replyPause is standard output with a pause before each write.
type replyPause func()

func (p replyPause) Write(b []byte) (int, error) {
	p()
	return os.Stdout.Write(b)
}

func TestSessionLoginKilledAfterEachWrite(t *testing.T) {
	for _, p := range killPoints {
		for _, previous := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/previous sign-in %v", p.name, previous), func(t *testing.T) {
				s := newLoginStub(t)
				old := &config.Credentials{
					Server: cmdSessServer, KeycloakURL: cmdSessKeycloak, Realm: "acme", ClientID: "kube-dc", CACert: s.ca.PEM,
					AccessToken: testJWT(map[string]any{"sub": "old"}, "old"), RefreshToken: "old", Generation: config.NewGeneration(),
				}
				if previous {
					mgr, err := config.NewCredentialsManager()
					if err != nil {
						t.Fatal(err)
					}
					if err := mgr.Store(old); err != nil {
						t.Fatal(err)
					}
				}
				s.killAt(t, p.name)
				killed := s.record(t)
				if stored := killed != nil && killed.RefreshToken == cmdRefresh; stored != p.signIn {
					t.Fatalf("the sign-in is stored: %v, want %v", stored, p.signIn)
				}
				for i := 0; i < 2; i++ { // and again
					out, errOut, code := runSession(t, nil, s.recoverArgs()...)
					s.checkStoreSecrets(t)
					if !p.finish {
						if code != exitSessionNotSignedIn || out != "" {
							t.Fatalf("recover: exit %d %q: %s", code, out, errOut)
						}
						if now := s.record(t); previous && (now == nil || now.Generation != old.Generation) {
							t.Error("the previous sign-in is gone")
						}
						if _, names := s.contexts(t); len(names) != 1 {
							t.Errorf("contexts %v", names)
						}
						continue
					}
					var got credential.Session
					if code != 0 || json.Unmarshal([]byte(out), &got) != nil {
						t.Fatalf("recover: exit %d %q: %s", code, out, errOut)
					}
					if got.Generation != killed.Generation || got.Attempt != loginAttempt {
						t.Errorf("recover names %+v, stored is %s", got, killed.Generation)
					}
					s.allStored(t, killed.Generation)
				}
				// Another attempt is not answered for.
				if _, _, code := runSession(t, nil, s.recoverArgs("--attempt", "another-0123456789")...); code != exitSessionNotSignedIn {
					t.Errorf("another attempt: exit %d", code)
				}
			})
		}
	}
}

// The login's kubeconfig is finished, whatever KUBECONFIG names by then; and a
// record from before realm-scoped ones is not taken for the attempt's.
func TestSessionRecoverInAnotherEnvironment(t *testing.T) {
	s := newLoginStub(t)
	s.killAt(t, "1 record renamed")
	other := filepath.Join(s.home, "other-config")
	t.Setenv("KUBECONFIG", other)
	if _, errOut, code := runSession(t, nil, s.recoverArgs()...); code != 0 {
		t.Fatalf("recover: exit %d: %s", code, errOut)
	}
	if _, err := os.Stat(other); !os.IsNotExist(err) {
		t.Errorf("recover wrote the other kubeconfig: %v", err)
	}
	t.Setenv("KUBECONFIG", s.kube)
	s.allStored(t, s.record(t).Generation)

	s = newLoginStub(t)
	mgr, err := config.NewCredentialsManager()
	if err != nil {
		t.Fatal(err)
	}
	if err := mgr.Save(&config.Credentials{Server: cmdSessServer, AccessToken: "legacy"}); err != nil {
		t.Fatal(err)
	}
	s.killAt(t, "1 attempt renamed")
	if _, errOut, code := runSession(t, nil, s.recoverArgs()...); code != exitSessionNotSignedIn {
		t.Errorf("recover beside a legacy record: exit %d: %s", code, errOut)
	}
}

func TestSessionLoginSignals(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows has no signal to send: a program closes standard input, or ends the process (killPoints)")
	}
	s := newLoginStub(t)
	if code := s.runHelper(t, "browser", syscall.SIGTERM); code != exitSessionWithdrawn {
		t.Errorf("stopped at the browser: exit %d", code)
	}
	if s.count() != 0 {
		t.Errorf("%d exchanges", s.count())
	}
	s.nothingStored(t)
	// During the save the stop waits for its end.
	if code := s.runHelper(t, "1 record renamed", syscall.SIGTERM); code != 0 {
		t.Errorf("stopped during the save: exit %d", code)
	}
	s.allStored(t, s.record(t).Generation)
}

// terminalLogin stores a sign-in the way kube-dc login does.
func terminalLogin(t *testing.T, realm, namespace string) *config.Credentials {
	t.Helper()
	credMgr, err := config.NewCredentialsManager()
	if err != nil {
		t.Fatal(err)
	}
	kubeMgr, err := kubeconfig.NewManager()
	if err != nil {
		t.Fatal(err)
	}
	creds := &config.Credentials{
		Server: cmdSessServer, KeycloakURL: cmdSessKeycloak, Realm: realm, ClientID: "kube-dc",
		AccessToken: "terminal", RefreshToken: "terminal", Generation: config.NewGeneration(),
	}
	g, _, _ := fakeGuard()
	if err := storeLogin(g, credMgr, creds, kubeMgr, []kubeconfig.AddContextParams{
		tenantContextParams("example.test", realm, cmdSessServer, namespace, "", false, true, ""),
	}); err != nil {
		t.Fatal(err)
	}
	return creds
}

func TestSessionRecoverLeavesALaterLoginAlone(t *testing.T) {
	for _, point := range []string{"1 attempt renamed", "1 record renamed", "2 attempt renamed"} {
		t.Run(point, func(t *testing.T) {
			s := newLoginStub(t)
			s.killAt(t, point)
			later := terminalLogin(t, "acme", "acme-later")
			before, err := os.ReadFile(s.kube)
			if err != nil {
				t.Fatal(err)
			}
			if out, _, code := runSession(t, nil, s.recoverArgs()...); code != exitSessionNotSignedIn || out != "" {
				t.Errorf("recover: exit %d %q", code, out)
			}
			if c := s.record(t); c == nil || c.Generation != later.Generation {
				t.Error("the later sign-in was changed")
			}
			if after, _ := os.ReadFile(s.kube); !bytes.Equal(before, after) {
				t.Error("the kubeconfig was changed")
			}
		})
	}
	t.Run("a logout", func(t *testing.T) {
		s := newLoginStub(t)
		s.killAt(t, "1 record renamed")
		if _, _, code := runSession(t, nil, "logout", "--realm", "acme", "--server", cmdSessServer); code != 0 {
			t.Fatalf("logout: exit %d", code)
		}
		if _, _, code := runSession(t, nil, s.recoverArgs()...); code != exitSessionNotSignedIn {
			t.Errorf("recover: exit %d", code)
		}
		if left, _ := filepath.Glob(filepath.Join(s.home, ".kube-dc", "credentials", "*.attempt")); len(left) != 0 {
			t.Errorf("left after the logout: %v", left)
		}
	})
}

// Recovery and logins to other realms edit one kubeconfig at the same time.
func TestSessionRecoverKeepsOtherRealmsContexts(t *testing.T) {
	s := newLoginStub(t)
	s.killAt(t, "1 record renamed")
	var wg sync.WaitGroup
	const others = 8
	for i := 0; i < others; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			realm := fmt.Sprintf("org%d", i)
			terminalLogin(t, realm, realm+"-web")
		}()
	}
	_, errOut, code := runSession(t, nil, s.recoverArgs()...)
	wg.Wait()
	if code != 0 {
		t.Fatalf("recover: exit %d: %s", code, errOut)
	}
	_, names := s.contexts(t)
	for i := 0; i < others; i++ {
		if !names[fmt.Sprintf("kube-dc/example.test/org%d/web", i)] {
			t.Errorf("the contexts of org%d are gone: %v", i, names)
		}
	}
	if !names["kube-dc/example.test/acme/dev"] || !names["other"] {
		t.Errorf("contexts %v", names)
	}
}
