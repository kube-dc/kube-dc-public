package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/pkg/browser"
)

// OAuthConfig holds the OAuth configuration for a Kube-DC server
type OAuthConfig struct {
	KeycloakURL string
	Realm       string
	ClientID    string
	RedirectURI string
	CACert      string // PEM-encoded CA certificate
	Insecure    bool   // Skip TLS verification

	// Program is set for a login that a program started and pinned (kube-dc
	// session login). A login from a terminal leaves it nil.
	Program *ProgramLogin
}

// ProgramLogin is what differs in a browser login started by a program. Nothing
// is printed; the provider's metadata must be readable and name the issuer
// before the browser opens; the callback must always name the issuer; and a
// browser that cannot be started ends the login, since nobody reads the URL.
type ProgramLogin struct {
	// AuthorizeExchange is called when the callback was accepted, as the last
	// step before the code is sent to the token endpoint. An error ends the
	// login with nothing sent.
	AuthorizeExchange func(ctx context.Context, cfg OAuthConfig) error
	// OpenBrowser replaces the system's browser in tests.
	OpenBrowser func(url string) error
}

// IssuerError means that the identity provider, or a response in its name, is
// not the issuer the login was started for.
type IssuerError struct{ msg string }

func (e *IssuerError) Error() string { return e.msg }

// TokenResponse represents the OAuth token response from Keycloak
type TokenResponse struct {
	AccessToken      string `json:"access_token"`
	RefreshToken     string `json:"refresh_token"`
	IDToken          string `json:"id_token"`
	ExpiresIn        int    `json:"expires_in"`
	RefreshExpiresIn int    `json:"refresh_expires_in"`
	TokenType        string `json:"token_type"`
	Scope            string `json:"scope"`
}

// LoginScopes are the scopes every kube-dc login asks for, in the browser and
// the device-code flow: an offline refresh token for kubectl, and the profile
// and e-mail claims the console shows (DT1.32).
const LoginScopes = "openid offline_access profile email"

// OAuthFlow handles the browser-based OAuth authentication flow
type OAuthFlow struct {
	config       *OAuthConfig
	codeVerifier string
	state        string
	server       *http.Server
	resultCh     chan *TokenResponse
	errCh        chan error

	// issuer is the issuer this attempt is pinned to, derived from the
	// configured Keycloak URL and realm.
	issuer string
	// requireIss: the callback must carry the authorization response's
	// "iss" parameter (RFC 9207). True unless the provider's metadata, read
	// over the attempt's TLS policy, says it does not send one.
	requireIss bool

	// mu guards consumed. The first request to the callback path ends the
	// attempt, whatever it carries: a later one, a replay of the same
	// response included, never reaches the token endpoint.
	mu       sync.Mutex
	consumed bool

	// ctx is the context of Login, which bounds the code exchange.
	ctx context.Context

	// openBrowser opens the authorization URL. Tests replace it.
	openBrowser func(string) error
}

// NewOAuthFlow creates a new OAuth flow handler
func NewOAuthFlow(config *OAuthConfig) *OAuthFlow {
	f := &OAuthFlow{
		config:      config,
		resultCh:    make(chan *TokenResponse, 1),
		errCh:       make(chan error, 1),
		openBrowser: browser.OpenURL,
	}
	if config.Program != nil && config.Program.OpenBrowser != nil {
		f.openBrowser = config.Program.OpenBrowser
	}
	return f
}

// Issuer is the issuer of a Keycloak realm: <Keycloak URL>/realms/<realm>.
func Issuer(keycloakURL, realm string) string {
	return strings.TrimRight(keycloakURL, "/") + "/realms/" + realm
}

// fail ends the attempt with err. Only the first outcome counts; a send never
// blocks a callback handler.
func (f *OAuthFlow) fail(err error) {
	select {
	case f.errCh <- err:
	default:
	}
}

// Login performs the browser-based OAuth login flow
func (f *OAuthFlow) Login(ctx context.Context) (*TokenResponse, error) {
	// Pin the attempt to its issuer before anything is opened. The
	// provider's metadata says whether its authorization responses carry
	// "iss"; when it cannot be read, "iss" is required, which a provider that
	// sends it (Keycloak does) satisfies.
	// The attempt's context: it ends when Login returns, whatever the
	// reason, and with it any code exchange still running.
	ctx, cancelAttempt := context.WithCancel(ctx)
	defer cancelAttempt()
	f.ctx = ctx
	f.issuer = Issuer(f.config.KeycloakURL, f.config.Realm)
	f.requireIss = true
	mdClient := f.getHTTPClient()
	md, mdErr := FetchProviderMetadata(ctx, mdClient, f.config.KeycloakURL, f.config.Realm)
	mdClient.CloseIdleConnections()
	if err := ctx.Err(); err != nil {
		return nil, err // stopped while the metadata was read: no browser
	}
	if mdErr == nil {
		if md.Issuer != f.issuer {
			return nil, &IssuerError{fmt.Sprintf("the identity provider names issuer %q, not %q; the login was stopped before the browser opened", md.Issuer, f.issuer)}
		}
		f.requireIss = md.IssParameterSupported || f.config.Program != nil
	} else if f.config.Program != nil {
		return nil, fmt.Errorf("the sign-in service's metadata could not be read, so no browser was opened: %w", mdErr)
	}

	// Generate PKCE code verifier and challenge
	f.codeVerifier = generateCodeVerifier()
	codeChallenge := generateCodeChallenge(f.codeVerifier)
	f.state = generateState()

	// Find an available port for the callback server
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, fmt.Errorf("failed to start callback server: %w", err)
	}
	port := listener.Addr().(*net.TCPAddr).Port
	f.config.RedirectURI = fmt.Sprintf("http://localhost:%d/callback", port)

	// Start the callback server
	mux := http.NewServeMux()
	mux.HandleFunc("/callback", f.handleCallback)
	f.server = &http.Server{Handler: mux}

	go func() {
		if err := f.server.Serve(listener); err != nil && err != http.ErrServerClosed {
			f.fail(fmt.Errorf("callback server error: %w", err))
		}
	}()
	// After a success the callback page is written before the result is
	// handed over: the browser gets a moment to receive it before the server
	// goes away. Otherwise the listener closes at once.
	// A refused sign-in's page is also written before the error is handed
	// over; it gets a bounded graceful shutdown. A stopped or timed-out
	// login closes the listener and its connections at once.
	succeeded, handled := false, false
	defer func() {
		switch {
		case succeeded:
			go func() {
				time.Sleep(time.Second)
				_ = f.server.Shutdown(context.Background())
			}()
		case handled:
			sctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			if f.server.Shutdown(sctx) != nil {
				_ = f.server.Close()
			}
		default:
			_ = f.server.Close()
		}
	}()

	// Build authorization URL
	authURL := f.buildAuthorizationURL(codeChallenge)

	// Open browser
	if f.config.Program != nil {
		// Not waited for: the opener can stay for as long as the browser runs,
		// and its failure counts only while no answer has come.
		go func() {
			if err := f.openBrowser(authURL); err != nil && !f.answered() {
				f.fail(fmt.Errorf("the browser could not be opened"))
			}
		}()
	} else {
		fmt.Println("Opening browser for authentication...")
		fmt.Printf("If browser doesn't open, visit: %s\n\n", authURL)

		if err := f.openBrowser(authURL); err != nil {
			fmt.Printf("Failed to open browser: %v\n", err)
			fmt.Printf("Please open this URL manually: %s\n", authURL)
		}

		fmt.Println("Waiting for authentication...")
	}

	// Wait for result or timeout
	select {
	case token := <-f.resultCh:
		succeeded = true
		return token, nil
	case err := <-f.errCh:
		handled = true
		return nil, err
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-time.After(5 * time.Minute):
		return nil, fmt.Errorf("authentication timeout")
	}
}

// answered reports whether the attempt has its callback.
func (f *OAuthFlow) answered() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.consumed
}

func (f *OAuthFlow) handleCallback(w http.ResponseWriter, r *http.Request) {
	// The query is parsed strictly: a malformed pair is not dropped, and each
	// parameter the checks below rely on may appear once at most.
	query, err := url.ParseQuery(r.URL.RawQuery)
	if err == nil {
		for _, name := range []string{"state", "iss", "code", "error", "error_description"} {
			if len(query[name]) > 1 {
				err = fmt.Errorf("parameter %s repeated", name)
			}
		}
	}
	if err != nil {
		writeErrorPage(w, http.StatusBadRequest, "Malformed sign-in response", "The sign-in response could not be read.")
		return
	}
	// A request without this attempt's state is not its answer: it is
	// refused and the attempt keeps waiting, so an unrelated local request
	// cannot end the login.
	state := query.Get("state")
	if f.state == "" || subtle.ConstantTimeCompare([]byte(state), []byte(f.state)) != 1 {
		writeErrorPage(w, http.StatusBadRequest, "State mismatch", "The OAuth state parameter did not match this sign-in. If you started a sign-in, retry from your terminal.")
		return
	}
	// The answer is used once: a replay of it, or anything after it, never
	// reaches the token endpoint.
	f.mu.Lock()
	if f.consumed || f.ctx.Err() != nil {
		f.mu.Unlock()
		writeErrorPage(w, http.StatusBadRequest, "Sign-in already finished", "This sign-in attempt has already ended. Retry from your terminal.")
		return
	}
	f.consumed = true
	f.mu.Unlock()

	// The authorization response's issuer (RFC 9207), checked before an error
	// or a code is acted on: a response from another provider is not this
	// attempt's.
	if iss, ok := query["iss"]; ok || f.requireIss {
		if !ok || iss[0] != f.issuer {
			writeErrorPage(w, http.StatusBadRequest, "Wrong identity provider", "The sign-in response did not come from the identity provider this login started with. Please retry from your terminal.")
			f.fail(&IssuerError{"the sign-in response did not come from issuer " + f.issuer})
			return
		}
	}

	// Check for error. Only a known OAuth error code is shown; the
	// description is the provider's free text and is not repeated.
	if errParam := query.Get("error"); errParam != "" {
		writeErrorPage(w, http.StatusBadRequest, "Authentication error", "The identity provider refused the sign-in ("+safeCode(errParam)+").")
		f.fail(fmt.Errorf("the identity provider refused the sign-in (%s)", safeCode(errParam)))
		return
	}

	// Get authorization code
	code := query.Get("code")
	if code == "" {
		writeErrorPage(w, http.StatusBadRequest, "No authorization code", "Keycloak did not return an authorization code. Please retry from your terminal.")
		f.fail(fmt.Errorf("no authorization code received"))
		return
	}

	if p := f.config.Program; p != nil && p.AuthorizeExchange != nil {
		if err := p.AuthorizeExchange(f.ctx, *f.config); err != nil {
			writeErrorPage(w, http.StatusForbidden, "Sign-in stopped", "This sign-in was stopped before it was completed. Nothing was stored.")
			f.fail(err)
			return
		}
	}

	// Exchange code for tokens, within the attempt: when the login ends
	// (its timeout included), the exchange is cancelled.
	token, err := f.exchangeCode(f.ctx, code)
	if err != nil {
		writeErrorPage(w, http.StatusInternalServerError, "Token exchange failed", err.Error())
		f.fail(fmt.Errorf("token exchange failed: %w", err))
		return
	}

	// Send success response.
	// charset=utf-8 is critical: without it browsers on Cyrillic-locale
	// systems decoded the UTF-8 SVG/text as Windows-1251 and rendered
	// garbage like "вњ"" instead of "✓".
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	fmt.Fprint(w, successPageHTML)

	select {
	case f.resultCh <- token:
	default:
	}
}

func (f *OAuthFlow) buildAuthorizationURL(codeChallenge string) string {
	params := url.Values{
		"client_id":             {f.config.ClientID},
		"redirect_uri":          {f.config.RedirectURI},
		"response_type":         {"code"},
		"scope":                 {LoginScopes},
		"state":                 {f.state},
		"code_challenge":        {codeChallenge},
		"code_challenge_method": {"S256"},
	}

	return fmt.Sprintf("%s/realms/%s/protocol/openid-connect/auth?%s",
		f.config.KeycloakURL, f.config.Realm, params.Encode())
}

func (f *OAuthFlow) exchangeCode(ctx context.Context, code string) (*TokenResponse, error) {
	tokenURL := Issuer(f.config.KeycloakURL, f.config.Realm) + "/protocol/openid-connect/token"

	data := url.Values{
		"grant_type":    {"authorization_code"},
		"client_id":     {f.config.ClientID},
		"code":          {code},
		"redirect_uri":  {f.config.RedirectURI},
		"code_verifier": {f.codeVerifier},
	}

	client := f.getHTTPClient()
	defer client.CloseIdleConnections()
	// postToken never follows a redirect: the code and its verifier go to
	// the pinned token endpoint or nowhere.
	return postToken(ctx, client, tokenURL, data)
}

// getHTTPClient returns an HTTP client configured with CA cert or insecure mode
func (f *OAuthFlow) getHTTPClient() *http.Client {
	return CreateHTTPClient(f.config.CACert, f.config.Insecure)
}

// CreateHTTPClient creates an HTTP client with optional CA cert or insecure mode
func CreateHTTPClient(caCert string, insecure bool) *http.Client {
	tlsConfig := &tls.Config{}

	if caCert != "" {
		// The Kubernetes API can use a private CA while Keycloak uses a
		// public certificate. A supplied bundle supplements system trust.
		certPool, _ := x509.SystemCertPool()
		if certPool == nil {
			certPool = x509.NewCertPool()
		}
		if ok := certPool.AppendCertsFromPEM([]byte(caCert)); ok {
			tlsConfig.RootCAs = certPool
		}
	}

	if insecure {
		tlsConfig.InsecureSkipVerify = true
	}

	transport := &http.Transport{
		TLSClientConfig: tlsConfig,
	}
	if DialContext != nil {
		transport.DialContext = DialContext
	}
	return &http.Client{
		Transport: transport,
		Timeout:   30 * time.Second,
	}
}

// DialContext, when set, replaces the dialer of every client CreateHTTPClient
// builds. Only tests set it, to reach a stub provider under a real host name.
var DialContext func(ctx context.Context, network, addr string) (net.Conn, error)

// RefreshToken uses a refresh token to get new access tokens. It never
// follows a redirect of the request, and its errors are *TokenError values
// that quote no part of the response.
func RefreshToken(keycloakURL, realm, clientID, refreshToken, caCert string, insecure bool) (*TokenResponse, error) {
	tokenURL := fmt.Sprintf("%s/realms/%s/protocol/openid-connect/token", keycloakURL, realm)
	client := CreateHTTPClient(caCert, insecure)
	defer client.CloseIdleConnections()
	return refreshWithClient(context.Background(), client, tokenURL, clientID, refreshToken)
}

// RefreshTokenVerified refreshes the session over verified HTTPS without following redirects.
func RefreshTokenVerified(ctx context.Context, keycloakURL, realm, clientID, refreshToken, caCert string) (*TokenResponse, error) {
	tokenURL, err := VerifiedTokenURL(keycloakURL, realm)
	if err != nil {
		return nil, err
	}
	client := CreateHTTPClient(caCert, false)
	defer client.CloseIdleConnections()
	return refreshWithClient(ctx, client, tokenURL, clientID, refreshToken)
}

// VerifiedTokenURL is the token endpoint of a realm on an HTTPS Keycloak URL
// with no user, query or fragment. It refuses anything else.
func VerifiedTokenURL(keycloakURL, realm string) (string, error) {
	idp, err := url.Parse(keycloakURL)
	if err != nil || idp.Scheme != "https" || idp.Hostname() == "" || idp.User != nil ||
		idp.Opaque != "" || idp.RawQuery != "" || idp.ForceQuery || idp.Fragment != "" {
		return "", fmt.Errorf("the session's identity provider must use a verified HTTPS endpoint")
	}
	if !ValidRealm(realm) {
		return "", fmt.Errorf("the session's identity provider realm is invalid")
	}
	return idp.JoinPath("realms", realm, "protocol", "openid-connect", "token").String(), nil
}

// ValidRealm reports whether realm can be used as one path segment of a
// Keycloak URL unchanged.
func ValidRealm(realm string) bool {
	return realm != "" && realm != "." && realm != ".." && url.PathEscape(realm) == realm && !strings.ContainsAny(realm, "/\\")
}

// RefreshWithClient sends a refresh_token grant with client, which the caller
// has configured for the approved TLS policy. Like every token request here it
// never follows a redirect.
func RefreshWithClient(ctx context.Context, client *http.Client, tokenURL, clientID, refreshToken string) (*TokenResponse, error) {
	return refreshWithClient(ctx, client, tokenURL, clientID, refreshToken)
}

func refreshWithClient(ctx context.Context, client *http.Client, tokenURL, clientID, refreshToken string) (*TokenResponse, error) {
	data := url.Values{
		"grant_type":    {"refresh_token"},
		"client_id":     {clientID},
		"refresh_token": {refreshToken},
	}
	return postToken(ctx, client, tokenURL, data)
}

// generateCodeVerifier generates a random PKCE code verifier
func generateCodeVerifier() string {
	b := make([]byte, 32)
	rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

// generateCodeChallenge generates the PKCE code challenge from the verifier
func generateCodeChallenge(verifier string) string {
	hash := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(hash[:])
}

// generateState generates a random state parameter
func generateState() string {
	b := make([]byte, 16)
	rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

// writeErrorPage renders a styled error page matching the success page
// (utf-8, kube-dc card styling). Replaces http.Error which produces
// bare "text/plain" output that doesn't tell the user what to do next.
// title is the short headline, detail is the underlying error message
// (HTML-escaped before render).
func writeErrorPage(w http.ResponseWriter, status int, title, detail string) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	page := strings.NewReplacer(
		"{{title}}", htmlEscape(title),
		"{{detail}}", htmlEscape(detail),
	).Replace(errorPageHTML)
	fmt.Fprint(w, page)
}

func htmlEscape(s string) string {
	r := strings.NewReplacer(
		"&", "&amp;",
		"<", "&lt;",
		">", "&gt;",
		`"`, "&quot;",
		"'", "&#39;",
	)
	return r.Replace(s)
}

// successPageHTML is rendered to the user's browser after the CLI's
// OAuth callback successfully exchanges the authorization code for a
// token. Styled to match the kube-dc console (#0066CC primary).
// The check mark is an inline SVG so it can't be misrendered by
// browsers that ignore the charset header.
const successPageHTML = `<!DOCTYPE html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width,initial-scale=1">
<title>Kube-DC — Authentication Successful</title>
<style>
  :root { --kube-dc-primary: #0066CC; --kube-dc-success: #3E8635; }
  * { box-sizing: border-box; }
  html, body { margin: 0; padding: 0; height: 100%; }
  body {
    font-family: "RedHatText", -apple-system, BlinkMacSystemFont, "Segoe UI",
                 Roboto, "Helvetica Neue", Arial, sans-serif;
    background: #f0f3f7;
    color: #151515;
    display: flex;
    align-items: center;
    justify-content: center;
    padding: 24px;
  }
  .card {
    background: #ffffff;
    max-width: 460px;
    width: 100%;
    padding: 40px 32px 32px;
    border-radius: 8px;
    box-shadow: 0 4px 16px rgba(0, 0, 0, 0.08);
    text-align: center;
    border-top: 4px solid var(--kube-dc-primary);
  }
  .check-circle {
    width: 72px; height: 72px;
    border-radius: 50%;
    background: var(--kube-dc-success);
    display: inline-flex;
    align-items: center;
    justify-content: center;
    margin-bottom: 24px;
  }
  h1 {
    font-size: 24px;
    margin: 0 0 12px;
    font-weight: 600;
    color: #151515;
  }
  p {
    margin: 0 0 8px;
    color: #6a6e73;
    font-size: 15px;
    line-height: 1.5;
  }
  .countdown {
    margin-top: 24px;
    font-size: 13px;
    color: #6a6e73;
  }
  .brand {
    margin-top: 32px;
    padding-top: 16px;
    border-top: 1px solid #f0f0f0;
    font-size: 12px;
    color: #6a6e73;
    letter-spacing: 0.5px;
    text-transform: uppercase;
  }
  .brand strong { color: var(--kube-dc-primary); font-weight: 700; }
</style>
</head>
<body>
  <main class="card" role="status" aria-live="polite">
    <div class="check-circle" aria-hidden="true">
      <svg xmlns="http://www.w3.org/2000/svg" width="36" height="36" viewBox="0 0 24 24" fill="none" stroke="#ffffff" stroke-width="3" stroke-linecap="round" stroke-linejoin="round">
        <polyline points="20 6 9 17 4 12"></polyline>
      </svg>
    </div>
    <h1>Authentication successful</h1>
    <p>You're signed in to Kube-DC.</p>
    <p>You can close this window and return to your terminal.</p>
    <p class="countdown" id="countdown">This window will close automatically in 3 seconds…</p>
    <div class="brand"><strong>Kube-DC</strong> CLI</div>
  </main>
<script>
  (function () {
    var seconds = 3;
    var el = document.getElementById('countdown');
    var t = setInterval(function () {
      seconds -= 1;
      if (seconds <= 0) {
        clearInterval(t);
        window.close();
        if (el) el.textContent = 'You can close this window now.';
      } else if (el) {
        el.textContent = 'This window will close automatically in ' + seconds + ' second' + (seconds === 1 ? '' : 's') + '…';
      }
    }, 1000);
  })();
</script>
</body>
</html>`

// errorPageHTML is rendered when the OAuth callback fails. Shares the
// success-page styling (utf-8, kube-dc card) but with a red accent and
// no auto-close — the user needs to read the message and retry from
// the terminal. {{title}} and {{detail}} are replaced before serving.
const errorPageHTML = `<!DOCTYPE html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width,initial-scale=1">
<title>Kube-DC — Authentication failed</title>
<style>
  :root { --kube-dc-primary: #0066CC; --kube-dc-danger: #C9190B; }
  * { box-sizing: border-box; }
  html, body { margin: 0; padding: 0; height: 100%; }
  body {
    font-family: "RedHatText", -apple-system, BlinkMacSystemFont, "Segoe UI",
                 Roboto, "Helvetica Neue", Arial, sans-serif;
    background: #f0f3f7;
    color: #151515;
    display: flex;
    align-items: center;
    justify-content: center;
    padding: 24px;
  }
  .card {
    background: #ffffff;
    max-width: 520px;
    width: 100%;
    padding: 40px 32px 32px;
    border-radius: 8px;
    box-shadow: 0 4px 16px rgba(0, 0, 0, 0.08);
    text-align: center;
    border-top: 4px solid var(--kube-dc-danger);
  }
  .x-circle {
    width: 72px; height: 72px;
    border-radius: 50%;
    background: var(--kube-dc-danger);
    display: inline-flex;
    align-items: center;
    justify-content: center;
    margin-bottom: 24px;
  }
  h1 {
    font-size: 22px;
    margin: 0 0 12px;
    font-weight: 600;
    color: #151515;
  }
  p {
    margin: 0 0 12px;
    color: #6a6e73;
    font-size: 15px;
    line-height: 1.5;
  }
  .detail {
    margin-top: 20px;
    padding: 12px 16px;
    background: #faf2f2;
    border-left: 3px solid var(--kube-dc-danger);
    border-radius: 4px;
    text-align: left;
    font-family: "RedHatMono", "SFMono-Regular", Menlo, Consolas, monospace;
    font-size: 13px;
    color: #3c0000;
    word-break: break-word;
  }
  .brand {
    margin-top: 32px;
    padding-top: 16px;
    border-top: 1px solid #f0f0f0;
    font-size: 12px;
    color: #6a6e73;
    letter-spacing: 0.5px;
    text-transform: uppercase;
  }
  .brand strong { color: var(--kube-dc-primary); font-weight: 700; }
</style>
</head>
<body>
  <main class="card" role="alert" aria-live="assertive">
    <div class="x-circle" aria-hidden="true">
      <svg xmlns="http://www.w3.org/2000/svg" width="36" height="36" viewBox="0 0 24 24" fill="none" stroke="#ffffff" stroke-width="3" stroke-linecap="round" stroke-linejoin="round">
        <line x1="18" y1="6" x2="6" y2="18"></line>
        <line x1="6" y1="6" x2="18" y2="18"></line>
      </svg>
    </div>
    <h1>{{title}}</h1>
    <p>You can close this window and retry the login from your terminal.</p>
    <div class="detail">{{detail}}</div>
    <div class="brand"><strong>Kube-DC</strong> CLI</div>
  </main>
</body>
</html>`
