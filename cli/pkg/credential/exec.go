package credential

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"regexp"
	"time"

	"github.com/shalb/kube-dc/cli/internal/auth"
	"github.com/shalb/kube-dc/cli/internal/config"
	"github.com/shalb/kube-dc/cli/internal/jwt"
)

// reloginCmd returns a copy-pasteable login command for the given
// server + realm pair. master realm → admin login; everything else →
// tenant login. Used in error messages so the operator's next move is
// always the right one for the identity that just expired.
func reloginCmd(server, realm string) string {
	domain := extractDomain(server)

	// Inside the console's cloud shell there is no browser and no way to
	// complete an OAuth redirect, so telling the user to run `kube-dc login`
	// is advice they cannot act on — they just see the command fail again.
	//
	// The shell is seeded with a REFRESH_TOKEN copied from the browser session
	// at creation time, and that token is NOT an offline token (the console
	// requests `openid profile email`), so it dies after the realm's
	// ssoSessionIdleTimeout — 30 minutes by default, while the shell's own TTL
	// is 7200s. The shell therefore outlives its credential roughly 4x, and the
	// only real remedy from inside is to get a fresh one: close the shell and
	// reopen it from the console.
	if inCloudShell() {
		return "close this shell and open a new one from the console " +
			"(the shell's credential is issued when it starts, and cannot be renewed from inside)"
	}

	if realm == "master" {
		return fmt.Sprintf("kube-dc login --domain %s --admin", domain)
	}
	if realm != "" {
		return fmt.Sprintf("kube-dc login --domain %s --org %s", domain, realm)
	}
	return fmt.Sprintf("kube-dc login --domain %s --org <your-org>", domain)
}

// inCloudShell reports whether we are running inside a console-spawned shell
// pod. The job template sets REFRESH_TOKEN and SERVER_ENDPOINT from the
// browser session (ui/backend/controllers/cloud-shell/kube-dc-job-standalone.yaml);
// neither is present in a normal workstation login, which stores credentials on
// disk instead.
func inCloudShell() bool {
	return os.Getenv("REFRESH_TOKEN") != "" && os.Getenv("SERVER_ENDPOINT") != ""
}

// notLoggedInErr is the consistent "no creds for this (server, realm)"
// surface every Load path bubbles up.
func notLoggedInErr(server, realm string) error {
	return fmt.Errorf("not logged in. Run: %s", reloginCmd(server, realm))
}

// extractDomain extracts the domain from a server URL
// e.g., https://kube-api.stage.kube-dc.com:6443 -> stage.kube-dc.com
func extractDomain(server string) string {
	re := regexp.MustCompile(`https?://kube-api\.([^:/]+)`)
	matches := re.FindStringSubmatch(server)
	if len(matches) > 1 {
		return matches[1]
	}
	// Fallback: try to extract domain without kube-api prefix
	re = regexp.MustCompile(`https?://([^:/]+)`)
	matches = re.FindStringSubmatch(server)
	if len(matches) > 1 {
		return matches[1]
	}
	return server
}

// ExecCredential represents the Kubernetes ExecCredential response
type ExecCredential struct {
	APIVersion string               `json:"apiVersion"`
	Kind       string               `json:"kind"`
	Status     ExecCredentialStatus `json:"status"`
}

// ExecCredentialStatus contains the token and expiration
type ExecCredentialStatus struct {
	Token               string `json:"token"`
	ExpirationTimestamp string `json:"expirationTimestamp,omitempty"`
}

// Provider handles credential provisioning for kubectl
type Provider struct {
	credMgr *config.CredentialsManager
}

// NewProvider creates a new credential provider
func NewProvider() (*Provider, error) {
	credMgr, err := config.NewCredentialsManager()
	if err != nil {
		return nil, err
	}
	return &Provider{credMgr: credMgr}, nil
}

// GetCredential returns a valid access token from a legacy single-file
// credential cache. Realm-aware contexts must call GetCredentialForRealm;
// unqualified realm-specific lookup fails closed so identities cannot collide.
func (p *Provider) GetCredential(server string) (*ExecCredential, error) {
	return p.getCredential(server, "")
}

// GetCredentialForRealm is the realm-aware variant invoked by exec
// plugins whose kubeconfig context includes `--realm <name>` in args.
func (p *Provider) GetCredentialForRealm(server, realm string) (*ExecCredential, error) {
	return p.getCredential(server, realm)
}

// LoadAndRefresh returns the cached *config.Credentials for
// (server, realm), refreshing the access token first when expired.
// Public callers that need more than just the bearer token — e.g.
// CACert + Insecure for in-process HTTPS clients — use this instead
// of GetCredential/GetCredentialForRealm (which return the kubectl
// exec-plugin ExecCredential shape). Pass realm="" only for the legacy
// single-file load path; new callers should pass the realm parsed from the
// kubeconfig context name.
func (p *Provider) LoadAndRefresh(server, realm string) (*config.Credentials, error) {
	return p.loadAndRefresh(server, realm)
}

// LoadAndRefreshVerified loads the exact cached realm and requires verified
// HTTPS without redirects when refreshing its access token.
func (p *Provider) LoadAndRefreshVerified(ctx context.Context, server, realm string) (*config.Credentials, error) {
	if realm == "" {
		return nil, notLoggedInErr(server, realm)
	}
	return p.loadAndRefreshWith(server, realm, true, func(creds *config.Credentials) (*auth.TokenResponse, error) {
		return auth.RefreshTokenVerified(ctx, creds.KeycloakURL, creds.Realm, creds.ClientID, creds.RefreshToken, creds.CACert)
	})
}

// expiredLoadedHook runs after an expired access token was loaded and before
// the lock is taken. Tests use it to hold several processes at exactly that
// point, so that they are certain to contend.
var expiredLoadedHook = func() {}

func (p *Provider) loadAndRefresh(server, realm string) (*config.Credentials, error) {
	return p.loadAndRefreshWith(server, realm, false, func(creds *config.Credentials) (*auth.TokenResponse, error) {
		return auth.RefreshToken(creds.KeycloakURL, creds.Realm, creds.ClientID, creds.RefreshToken, creds.CACert, creds.Insecure)
	})
}

func (p *Provider) loadAndRefreshWith(server, realm string, exactIdentity bool, refresh func(*config.Credentials) (*auth.TokenResponse, error)) (*config.Credentials, error) {
	matches := func(creds *config.Credentials) bool {
		return !exactIdentity || creds.Server == server && creds.Realm == realm
	}
	creds, err := p.credMgr.LoadForRealm(server, realm)
	if err != nil || !matches(creds) {
		return nil, notLoggedInErr(server, realm)
	}
	if creds.IsAccessTokenValid() {
		return creds, nil
	}

	// The access token has expired. kubectl starts this plugin once per
	// invocation, so several processes commonly get here together, each holding
	// the same refresh token. Take turns: whoever is first refreshes and saves,
	// and the others find a fresh access token when they look again, without a
	// token request of their own. Without this an identity provider that
	// rotates refresh tokens rejects every request but the first, and those
	// processes would report an expired session that is in fact alive.
	//
	// On a filesystem that cannot lock at all the refresh goes ahead unlocked,
	// as it did before the lock existed. When the lock exists but another
	// process still holds it after the wait, this process does not refresh:
	// presenting the refresh token beside the holder is exactly what the lock
	// is there to stop.
	expiredLoadedHook()
	// Look again under the identity that was loaded, not the one that was
	// asked for. A context written before contexts named a realm asks for
	// none and is served from the legacy file, but Save writes the file of
	// the realm stored inside it; reloading by that realm is what finds the
	// refresh another process just saved there.
	pinned := realm
	if creds.Realm != "" {
		pinned = creds.Realm
	}
	release, lockErr := p.credMgr.Lock(creds)
	if lockErr == nil {
		defer release()
	}
	if lockErr == nil || errors.Is(lockErr, config.ErrLockBusy) {
		creds, err = p.credMgr.LoadForRealm(server, pinned)
		if err != nil || !matches(creds) {
			// Logged out while we waited.
			return nil, notLoggedInErr(server, realm)
		}
		if creds.IsAccessTokenValid() {
			return creds, nil
		}
	}
	if errors.Is(lockErr, config.ErrLockBusy) {
		return nil, fmt.Errorf("another kube-dc process is still refreshing this session and has not finished. Try again; if a kube-dc or kubectl command is suspended, resume or stop it first")
	}

	// Always try to refresh - let Keycloak be the source of truth for token validity
	if creds.RefreshToken == "" {
		return nil, fmt.Errorf("session expired (no refresh token). Run: %s", reloginCmd(server, creds.Realm))
	}
	usedRefreshToken := creds.RefreshToken
	newTokens, err := refresh(creds)
	if err != nil {
		return nil, fmt.Errorf("session expired. Run: %s", reloginCmd(server, creds.Realm))
	}

	// Parse the new access token to get expiry and user info
	claims, err := jwt.ParseToken(newTokens.AccessToken)
	if err != nil {
		return nil, fmt.Errorf("failed to parse token: %w", err)
	}

	// Update cached credentials
	creds.AccessToken = newTokens.AccessToken
	creds.RefreshToken = newTokens.RefreshToken
	creds.AccessTokenExpiry = claims.ExpiryTime()
	// For offline tokens, RefreshExpiresIn is 0 which means "never expires"
	// We set a reasonable default of 30 days (standard for CLI tools)
	if newTokens.RefreshExpiresIn <= 0 {
		creds.RefreshTokenExpiry = time.Now().Add(30 * 24 * time.Hour)
	} else {
		creds.RefreshTokenExpiry = time.Now().Add(time.Duration(newTokens.RefreshExpiresIn) * time.Second)
	}
	if newTokens.IDToken != "" {
		creds.IDToken = newTokens.IDToken
	}

	// Update user info from new token
	creds.User.Email = claims.Email
	creds.User.Org = claims.Org
	creds.User.Groups = claims.Groups
	creds.User.Namespaces = claims.Namespaces

	current, saved, err := p.credMgr.SaveRefreshed(creds, usedRefreshToken)
	switch {
	case err != nil:
		// Warn but don't fail - we still have a valid token in memory. The
		// warning goes to stderr: kubectl parses this plugin's stdout as the
		// ExecCredential, and a stray line there fails the whole command.
		fmt.Fprintf(os.Stderr, "Warning: failed to cache refreshed credentials: %v\n", err)
	case current == nil || !matches(current):
		// A logout removed the credentials while the token request was out.
		// It wins: nothing is written back and this command is logged out.
		return nil, notLoggedInErr(server, realm)
	case !saved:
		// A login stored other credentials meanwhile. They win.
		if current.IsAccessTokenValid() {
			return current, nil
		}
		return nil, fmt.Errorf("the stored session changed while it was being refreshed. Try again")
	}
	return creds, nil
}

func (p *Provider) getCredential(server, realm string) (*ExecCredential, error) {
	creds, err := p.loadAndRefresh(server, realm)
	if err != nil {
		return nil, err
	}
	return p.buildExecCredential(creds.AccessToken, creds.AccessTokenExpiry), nil
}

// buildExecCredential creates the ExecCredential JSON structure
func (p *Provider) buildExecCredential(token string, expiry time.Time) *ExecCredential {
	return &ExecCredential{
		APIVersion: "client.authentication.k8s.io/v1",
		Kind:       "ExecCredential",
		Status: ExecCredentialStatus{
			Token:               token,
			ExpirationTimestamp: expiry.UTC().Format(time.RFC3339),
		},
	}
}

// Output prints the ExecCredential as JSON to stdout
func (e *ExecCredential) Output() error {
	data, err := json.Marshal(e)
	if err != nil {
		return fmt.Errorf("failed to marshal credential: %w", err)
	}
	fmt.Println(string(data))
	return nil
}
