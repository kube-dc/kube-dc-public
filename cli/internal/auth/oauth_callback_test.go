package auth

import (
	"context"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"
)

// stubProvider serves a realm's metadata and token endpoint for the browser
// login tests, and counts code exchanges.
type stubProvider struct {
	// metadataBody, when set, is served as the metadata document.
	metadataBody string
	// metadataHook runs before the metadata is answered.
	metadataHook func()
	srv          *httptest.Server
	mu           sync.Mutex
	exchanges    int
	metadataIss  string // "" = the real issuer
	issSupport   bool
	tokenAnswer  func(w http.ResponseWriter, r *http.Request)
}

func newStubProvider(t *testing.T) *stubProvider {
	t.Helper()
	p := &stubProvider{issSupport: true}
	p.srv = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/realms/acme/.well-known/openid-configuration":
			if p.metadataHook != nil {
				p.metadataHook()
			}
			if p.metadataBody != "" {
				_, _ = w.Write([]byte(strings.ReplaceAll(p.metadataBody, "ISSUER", p.srv.URL+"/realms/acme")))
				return
			}
			iss := p.metadataIss
			if iss == "" {
				iss = p.srv.URL + "/realms/acme"
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"issuer": iss, "authorization_response_iss_parameter_supported": p.issSupport})
		case "/realms/acme/protocol/openid-connect/token":
			p.mu.Lock()
			p.exchanges++
			p.mu.Unlock()
			if p.tokenAnswer != nil {
				p.tokenAnswer(w, r)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "a.b.c", "refresh_token": "r", "token_type": "Bearer"})
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(p.srv.Close)
	return p
}

func (p *stubProvider) count() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.exchanges
}

func (p *stubProvider) config() *OAuthConfig {
	return &OAuthConfig{
		KeycloakURL: p.srv.URL,
		Realm:       "acme",
		ClientID:    "kube-dc",
		CACert:      string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: p.srv.Certificate().Raw})),
	}
}

// callback sends one browser request to the login's callback.
func callback(t *testing.T, redirectURI string, params url.Values) int {
	t.Helper()
	resp, err := http.Get(redirectURI + "?" + params.Encode())
	if err != nil {
		t.Fatalf("callback: %v", err)
	}
	resp.Body.Close()
	return resp.StatusCode
}

// runLogin runs Login with a browser that calls respond with the
// authorization URL's parameters.
func runLogin(t *testing.T, p *stubProvider, respond func(redirectURI string, auth url.Values)) (*TokenResponse, error, bool) {
	t.Helper()
	flow := NewOAuthFlow(p.config())
	opened := false
	flow.openBrowser = func(authURL string) error {
		opened = true
		u, err := url.Parse(authURL)
		if err != nil {
			t.Fatal(err)
		}
		q := u.Query()
		go respond(q.Get("redirect_uri"), q)
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	tok, err := flow.Login(ctx)
	return tok, err, opened
}

func TestAuthorizationURLAsksForTheFourScopes(t *testing.T) {
	p := newStubProvider(t)
	_, _, _ = runLogin(t, p, func(redirectURI string, q url.Values) {
		if got := q.Get("scope"); got != "openid offline_access profile email" {
			t.Errorf("scope %q", got)
		}
		if q.Get("code_challenge_method") != "S256" || q.Get("code_challenge") == "" || q.Get("state") == "" {
			t.Errorf("PKCE or state missing: %v", q)
		}
		callback(t, redirectURI, url.Values{"state": {q.Get("state")}, "code": {"c"}, "iss": {p.srv.URL + "/realms/acme"}})
	})
}

// A request without the attempt's state, or one that repeats a parameter, is
// refused without an exchange and does not end the login: the real answer
// that follows it still signs in, once.
func TestUnrelatedCallbackDoesNotEndTheLogin(t *testing.T) {
	for _, bad := range []func(p *stubProvider, q url.Values) url.Values{
		func(p *stubProvider, q url.Values) url.Values {
			return url.Values{"state": {"forged"}, "code": {"c"}, "iss": {p.srv.URL + "/realms/acme"}}
		},
		func(p *stubProvider, q url.Values) url.Values { return url.Values{"code": {"c"}} },
		func(p *stubProvider, q url.Values) url.Values {
			return url.Values{"state": {q.Get("state"), "other"}, "code": {"c"}, "iss": {p.srv.URL + "/realms/acme"}}
		},
		func(p *stubProvider, q url.Values) url.Values {
			return url.Values{"state": {q.Get("state")}, "code": {"c"}, "iss": {p.srv.URL + "/realms/acme", "https://x"}}
		},
		func(p *stubProvider, q url.Values) url.Values {
			return url.Values{"state": {q.Get("state")}, "code": {"c", "d"}, "iss": {p.srv.URL + "/realms/acme"}}
		},
	} {
		p := newStubProvider(t)
		tok, err, _ := runLogin(t, p, func(redirectURI string, q url.Values) {
			if code := callback(t, redirectURI, bad(p, q)); code != http.StatusBadRequest {
				t.Errorf("an unrelated callback got HTTP %d", code)
			}
			callback(t, redirectURI, url.Values{"state": {q.Get("state")}, "code": {"c"}, "iss": {p.srv.URL + "/realms/acme"}})
		})
		if err != nil || tok == nil || p.count() != 1 {
			t.Fatalf("login after an unrelated callback: %v, %d exchanges", err, p.count())
		}
	}
}

// An error answer is reported with its code only, never the provider's text,
// and the browser receives the whole error page.
func TestCallbackErrorIsNotEchoed(t *testing.T) {
	p := newStubProvider(t)
	page := make(chan string, 1)
	_, err, _ := runLogin(t, p, func(redirectURI string, q url.Values) {
		params := url.Values{"state": {q.Get("state")}, "iss": {p.srv.URL + "/realms/acme"},
			"error": {"SECRET-code"}, "error_description": {"SECRET text"}}
		resp, err := http.Get(redirectURI + "?" + params.Encode())
		if err != nil {
			page <- "request failed: " + err.Error()
			return
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		page <- fmt.Sprintf("%d %s", resp.StatusCode, body)
	})
	if err == nil || strings.Contains(err.Error(), "SECRET") || p.count() != 0 {
		t.Fatalf("got %v, %d exchanges", err, p.count())
	}
	got := <-page
	if !strings.HasPrefix(got, "400 ") || !strings.Contains(got, "</html>") || strings.Contains(got, "SECRET") {
		t.Fatalf("the browser got %.120q", got)
	}
}

func TestCallbackIsBoundToTheAttemptAndItsIssuer(t *testing.T) {
	for _, tc := range []struct {
		name      string
		noSupport bool
		params    func(p *stubProvider, q url.Values) url.Values
		exchanges int
	}{
		{name: "the right answer", exchanges: 1, params: func(p *stubProvider, q url.Values) url.Values {
			return url.Values{"state": {q.Get("state")}, "code": {"c"}, "iss": {p.srv.URL + "/realms/acme"}}
		}},
		{name: "wrong issuer", params: func(p *stubProvider, q url.Values) url.Values {
			return url.Values{"state": {q.Get("state")}, "code": {"c"}, "iss": {"https://login.attacker.test/realms/acme"}}
		}},
		{name: "no issuer from a provider that sends one", params: func(p *stubProvider, q url.Values) url.Values {
			return url.Values{"state": {q.Get("state")}, "code": {"c"}}
		}},
		{name: "no issuer from a provider that sends none", noSupport: true, exchanges: 1, params: func(p *stubProvider, q url.Values) url.Values {
			return url.Values{"state": {q.Get("state")}, "code": {"c"}}
		}},
		{name: "a wrong issuer is refused even from a provider that sends none", noSupport: true, params: func(p *stubProvider, q url.Values) url.Values {
			return url.Values{"state": {q.Get("state")}, "code": {"c"}, "iss": {"https://x/realms/acme"}}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := newStubProvider(t)
			p.issSupport = !tc.noSupport
			tok, err, _ := runLogin(t, p, func(redirectURI string, q url.Values) {
				callback(t, redirectURI, tc.params(p, q))
			})
			if n := p.count(); n != tc.exchanges {
				t.Errorf("%d code exchanges, want %d", n, tc.exchanges)
			}
			if (tc.exchanges == 1) != (err == nil && tok != nil) {
				t.Errorf("login result: %v", err)
			}
		})
	}
}

// A malformed pair that a lenient parser would drop (here a second "iss")
// makes the whole response unreadable: no exchange. The attempt goes on and
// the real answer still signs in.
func TestMalformedCallbackMakesNoExchange(t *testing.T) {
	p := newStubProvider(t)
	afterMalformed := -1
	tok, err, _ := runLogin(t, p, func(redirectURI string, q url.Values) {
		good := url.Values{"state": {q.Get("state")}, "code": {"c"}, "iss": {p.srv.URL + "/realms/acme"}}
		resp, err := http.Get(redirectURI + "?" + good.Encode() + "&iss=%zz")
		if err == nil {
			resp.Body.Close()
		}
		afterMalformed = p.count()
		callback(t, redirectURI, good)
	})
	if afterMalformed != 0 || err != nil || tok == nil || p.count() != 1 {
		t.Fatalf("malformed answer: %d exchanges; then %v, %d exchanges", afterMalformed, err, p.count())
	}
}

func TestReplayedCallbackMakesNoExchange(t *testing.T) {
	p := newStubProvider(t)
	second := make(chan int, 1)
	_, err, _ := runLogin(t, p, func(redirectURI string, q url.Values) {
		params := url.Values{"state": {q.Get("state")}, "code": {"c"}, "iss": {p.srv.URL + "/realms/acme"}}
		callback(t, redirectURI, params)
		second <- callback(t, redirectURI, params)
	})
	if err != nil {
		t.Fatal(err)
	}
	if code := <-second; code != http.StatusBadRequest {
		t.Errorf("the replay got HTTP %d", code)
	}
	if n := p.count(); n != 1 {
		t.Errorf("%d code exchanges, want 1", n)
	}
}

func TestLoginStopsBeforeTheBrowserOnAnotherIssuer(t *testing.T) {
	p := newStubProvider(t)
	p.metadataIss = "https://login.attacker.test/realms/acme"
	_, err, opened := runLogin(t, p, func(string, url.Values) {})
	if err == nil || opened || p.count() != 0 {
		t.Fatalf("login went on: err=%v opened=%v exchanges=%d", err, opened, p.count())
	}
}

func TestCodeExchangeRefusesRedirectsAndQuotesNoAnswer(t *testing.T) {
	var elsewhere int
	var mu sync.Mutex
	target := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		elsewhere++
		mu.Unlock()
	}))
	defer target.Close()
	for _, tc := range []struct {
		name   string
		answer func(w http.ResponseWriter, r *http.Request)
	}{
		{name: "307", answer: func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, target.URL+"/token", http.StatusTemporaryRedirect)
		}},
		{name: "308", answer: func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, target.URL+"/token", http.StatusPermanentRedirect)
		}},
		{name: "a malformed Location", answer: func(w http.ResponseWriter, r *http.Request) {
			r.ParseForm()
			w.Header().Set("Location", "https://x/%zz"+"SECRET"+r.PostForm.Get("code_verifier"))
			w.WriteHeader(http.StatusFound)
		}},
		{name: "a credential in the error code", answer: func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]any{"error": "SECRET-short"})
		}},
		{name: "error with a description", answer: func(w http.ResponseWriter, r *http.Request) {
			r.ParseForm()
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]any{"error": "invalid_grant", "error_description": "SECRET " + r.PostForm.Get("code_verifier")})
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := newStubProvider(t)
			p.tokenAnswer = tc.answer
			_, err, _ := runLogin(t, p, func(redirectURI string, q url.Values) {
				callback(t, redirectURI, url.Values{"state": {q.Get("state")}, "code": {"c"}, "iss": {p.srv.URL + "/realms/acme"}})
			})
			if err == nil {
				t.Fatal("login succeeded")
			}
			if strings.Contains(err.Error(), "SECRET") {
				t.Errorf("the error quotes the answer: %v", err)
			}
		})
	}
	if elsewhere != 0 {
		t.Errorf("the redirect target got %d requests", elsewhere)
	}
}

func TestRefreshErrorsAreClassifiedAndQuoteNothing(t *testing.T) {
	for _, tc := range []struct {
		status    int
		body      map[string]any
		invalid   bool
		retryable bool
	}{
		{status: 400, body: map[string]any{"error": "invalid_grant", "error_description": "SECRET"}, invalid: true},
		{status: 400, body: map[string]any{"error": "invalid_request", "error_description": "SECRET"}},
		{status: 401, body: map[string]any{"error": "invalid_client", "error_description": "SECRET"}},
		{status: 429, body: map[string]any{"error_description": "SECRET"}, retryable: true},
		{status: 503, body: map[string]any{"error_description": "SECRET"}, retryable: true},
	} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(tc.status)
			_ = json.NewEncoder(w).Encode(tc.body)
		}))
		_, err := RefreshToken(srv.URL, "acme", "kube-dc", "rt", "", false)
		srv.Close()
		if err == nil || IsInvalidGrant(err) != tc.invalid || IsRetryable(err) != tc.retryable || strings.Contains(err.Error(), "SECRET") {
			t.Errorf("HTTP %d %v: %v (invalid %v, retryable %v)", tc.status, tc.body, err, IsInvalidGrant(err), IsRetryable(err))
		}
	}
	// A closed port.
	srv := httptest.NewServer(http.NotFoundHandler())
	addr := srv.URL
	srv.Close()
	if _, err := RefreshToken(addr, "acme", "kube-dc", "rt", "", false); !IsRetryable(err) {
		t.Errorf("closed port: %v", err)
	}
}

// Metadata that is ambiguous about the RFC 9207 flag is invalid, so "iss"
// stays required: a callback without it makes no exchange.
func TestAmbiguousMetadataKeepsIssRequired(t *testing.T) {
	for _, body := range []string{
		`{"issuer":"ISSUER","authorization_response_iss_parameter_supported":true,"authorization_response_iss_parameter_supported":false}`,
		`{"issuer":"ISSUER","authorization_response_iss_parameter_supported":null}`,
		`{"issuer":"ISSUER","authorization_response_iss_parameter_supported":"false"}`,
	} {
		p := newStubProvider(t)
		p.metadataBody = body
		_, err, _ := runLogin(t, p, func(redirectURI string, q url.Values) {
			callback(t, redirectURI, url.Values{"state": {q.Get("state")}, "code": {"c"}})
		})
		if err == nil || p.count() != 0 {
			t.Errorf("%s: %v, %d exchanges", body, err, p.count())
		}
	}
}

// A login stopped while the metadata is read never opens the browser.
func TestLoginStoppedDuringDiscoveryOpensNoBrowser(t *testing.T) {
	p := newStubProvider(t)
	ctx, cancel := context.WithCancel(context.Background())
	hooked := false
	p.metadataHook = func() { hooked = true; cancel(); time.Sleep(100 * time.Millisecond) }
	flow := NewOAuthFlow(p.config())
	opened := false
	flow.openBrowser = func(string) error { opened = true; return nil }
	if _, err := flow.Login(ctx); !errors.Is(err, context.Canceled) || opened || !hooked {
		t.Fatalf("err=%v opened=%v discovery reached=%v", err, opened, hooked)
	}
}
