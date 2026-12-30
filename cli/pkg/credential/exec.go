package credential

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"regexp"
	"strings"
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

// RetryableError: the sign-in was not renewed now and may be later. It says
// nothing about the sign-in itself.
type RetryableError struct{ error }

func (e *RetryableError) Unwrap() error { return e.error }

// expiredLoadedHook runs after an expired access token was loaded and before
// the lock is taken. Tests use it to hold several processes at exactly that
// point, so that they are certain to contend.
var expiredLoadedHook = func() {}

func (p *Provider) loadAndRefresh(server, realm string) (*config.Credentials, error) {
	return p.loadAndRefreshWith(server, realm, false, func(creds *config.Credentials) (*auth.TokenResponse, error) {
		return auth.RefreshToken(creds.KeycloakURL, creds.Realm, creds.ClientID, creds.RefreshToken, creds.CACert, creds.Insecure)
	})
}

// readRecord returns the snapshot kubectl's request selects and, when it is
// desktop-shared (config.CredentialsManager.Shared), the state recorded for it.
// A desktop-shared record is read through a strict manager: a store that is not
// restricted to the account is refused. Any other record is read as it always
// was, whatever filesystem it is on, and has no state.
func (p *Provider) readRecord(server, realm string) (snap *config.Snapshot, state *config.SessionState, shared bool, err error) {
	snap, err = p.credMgr.SnapshotForRealm(server, realm)
	if err != nil || !p.credMgr.Shared(snap.Creds) {
		return snap, nil, false, err
	}
	strict := p.credMgr.Strict()
	snap, state, err = strict.SnapshotAndState(func() (*config.Snapshot, error) {
		return strict.SnapshotForRealm(server, realm)
	})
	return snap, state, true, err
}

func (p *Provider) loadAndRefreshWith(server, realm string, exactIdentity bool, refresh func(*config.Credentials) (*auth.TokenResponse, error)) (*config.Credentials, error) {
	matches := func(creds *config.Credentials) bool {
		return !exactIdentity || creds.Server == server && creds.Realm == realm
	}
	// usable sorts one look at the store: the record to hand out as it is,
	// or an error that ends the run, or neither (it must be renewed).
	usable := func(snap *config.Snapshot, state *config.SessionState, err error) (*config.Credentials, error) {
		var unsafe *config.UnsafeStoreError
		switch {
		case errors.As(err, &unsafe), errors.Is(err, config.ErrSnapshotChanging):
			return nil, err
		case err != nil, !matches(snap.Creds):
			return nil, notLoggedInErr(server, realm)
		case state != nil && state.State == config.StateEnded:
			// The provider already refused this exact sign-in. Its access
			// token is not used again, and no request is made for it.
			return nil, sessionEndedErr(server, snap.Creds.Realm)
		case state == nil && snap.Creds.IsAccessTokenValid():
			return snap.Creds, nil
		}
		return nil, nil
	}
	snap, state, shared, err := p.readRecord(server, realm)
	if creds, err := usable(snap, state, err); creds != nil || err != nil {
		return creds, err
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
	// as it did before the lock existed, except for a desktop-shared record.
	// When the lock exists but another process still holds it after the wait,
	// this process does not refresh: presenting the refresh token beside the
	// holder is exactly what the lock is there to stop.
	expiredLoadedHook()
	// Look again under the identity that was loaded, not the one that was
	// asked for. A context written before contexts named a realm asks for
	// none and is served from the legacy file, but Save writes the file of
	// the realm stored inside it; reloading by that realm is what finds the
	// refresh another process just saved there.
	pinned := realm
	if snap.Creds.Realm != "" {
		pinned = snap.Creds.Realm
	}
	locker := p.credMgr
	if shared {
		locker = locker.Strict()
	}
	lockFile := locker.LockFile(snap.Creds)
	release, lockErr := locker.Lock(snap.Creds)
	if lockErr == nil {
		defer release()
	}
	// Again after the wait: the record can have been renewed, replaced,
	// removed or shared meanwhile. Where nothing can lock, an ordinary record
	// is refreshed as it was read, as before.
	if lockErr == nil || errors.Is(lockErr, config.ErrLockBusy) || p.credMgr.Shared(snap.Creds) {
		snap, state, shared, err = p.readRecord(server, pinned)
		if creds, err := usable(snap, state, err); creds != nil || err != nil {
			return creds, err
		}
	}
	if errors.Is(lockErr, config.ErrLockBusy) {
		return nil, &RetryableError{errors.New("another kube-dc process is still refreshing this session and has not finished. Try again; if a kube-dc or kubectl command is suspended, resume or stop it first")}
	}
	mgr := p.credMgr
	if shared {
		// Nothing renews a desktop-shared record without its own lock: a
		// second renewal could end the grant the desktop is using.
		if lockErr != nil {
			return nil, fmt.Errorf("cannot lock the stored session, so it was not refreshed: %w", lockErr)
		}
		mgr = mgr.Strict()
		if mgr.LockFile(snap.Creds) != lockFile {
			return nil, fmt.Errorf("the stored session changed while it was being refreshed. Try again")
		}
	}
	creds := snap.Creds
	inDoubt := state != nil // a renewal of this snapshot did not record its outcome

	// Always try to refresh - let Keycloak be the source of truth for token validity
	if creds.RefreshToken == "" {
		return nil, fmt.Errorf("session expired (no refresh token). Run: %s", reloginCmd(server, creds.Realm))
	}
	// While a shared record's access token is still unexpired, a request whose
	// outcome is lost (a crash, a failed write) would leave it in doubt: the
	// provider may end or rotate the grant. Record that before the request,
	// so that nothing uses the token again before a renewal settles it.
	wrotePending := false
	if shared && !inDoubt && time.Now().Before(creds.AccessTokenExpiry) {
		if err := mgr.RecordSessionState(snap, config.StatePending); err != nil {
			return nil, fmt.Errorf("could not record the session's refresh state, so it was not refreshed: %w", err)
		}
		inDoubt, wrotePending = true, true
	}
	// unusable ends a run whose answer is not stored: the grant may have
	// rotated, so a shared snapshot stays in doubt.
	unusable := func(err error) (*config.Credentials, error) {
		if shared && !inDoubt {
			_ = mgr.RecordSessionState(snap, config.StatePending)
		}
		return nil, err
	}
	usedRefreshToken := creds.RefreshToken
	newTokens, err := refresh(creds)
	if err != nil {
		// Nothing reached the provider: the pending state this run wrote
		// is withdrawn, so a still-valid bearer is not left in doubt.
		var te *auth.TokenError
		if wrotePending && errors.As(err, &te) && !te.Sent {
			if cerr := mgr.ClearSessionState(snap); cerr != nil {
				return nil, fmt.Errorf("the session was not refreshed (nothing was sent), and its refresh record could not be removed (%v). Try again", cerr)
			}
		}
		if auth.IsInvalidGrant(err) {
			if shared {
				// When this write fails, the next run asks the provider
				// again and is refused again.
				_ = mgr.RecordSessionState(snap, config.StateEnded)
			}
			return nil, sessionEndedErr(server, creds.Realm)
		}
		if auth.IsRetryable(err) {
			return nil, &RetryableError{fmt.Errorf("could not renew the session (%w). Try again", err)}
		}
		return nil, fmt.Errorf("session expired. Run: %s", reloginCmd(server, creds.Realm))
	}

	updated, err := applyTokens(creds, newTokens)
	if err != nil {
		return unusable(err)
	}
	// The answer must be an access token, which Keycloak marks "typ": "Bearer":
	// a refresh or ID token in its place, or a token that does not say what it
	// is, is not stored and never handed to kubectl.
	after, err := jwt.ParseToken(updated.AccessToken)
	if err != nil || !strings.EqualFold(after.Type, "Bearer") {
		return unusable(fmt.Errorf("the sign-in service returned something other than an access token; it was not stored. Try again"))
	}
	// A refresh renews the same account's sign-in. An answer for another
	// subject is not stored over it.
	if before, err := jwt.ParseToken(creds.AccessToken); err == nil && before.Subject != "" && after.Subject != before.Subject {
		return unusable(fmt.Errorf("the sign-in service returned a token for another account; it was not stored. Run: %s", reloginCmd(server, creds.Realm)))
	}
	// A renewal that ends with an expired token has nothing to hand out.
	if !time.Now().Before(updated.AccessTokenExpiry) {
		return unusable(fmt.Errorf("the sign-in service returned an access token that has already expired. Try again"))
	}
	// The new revision of a shared record and the one it replaces are recorded
	// as in doubt before the new one can appear on disk (see SaveGuarded).
	var guard func(string) error
	if shared {
		guard = func(candidate string) error {
			return mgr.RecordSessionState(snap, config.StatePending, candidate)
		}
	}
	current, saved, err := mgr.SaveRefreshed(updated, usedRefreshToken, guard)
	switch {
	case err != nil && shared:
		// The provider may have rotated the refresh token: a token that was
		// not stored is not handed out, or the next run would present a
		// refresh token the provider already retired while this one
		// reported success (DT1.32).
		return nil, fmt.Errorf("the session was renewed but could not be stored, so it was not used (%v). Check that ~/.kube-dc/credentials can be written, then try again", err)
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
	case shared:
		// The renewal settled the snapshot it started from, and the new
		// revision is committed.
		if err := mgr.ClearSessionState(snap); err != nil {
			return nil, fmt.Errorf("the session was renewed and stored, but its renewal record could not be removed (%v). Try again", err)
		}
	}
	// The commit took time: a token that expired meanwhile is not handed
	// out (the committed refresh token is kept for the next run).
	if !time.Now().Before(updated.AccessTokenExpiry) {
		return nil, fmt.Errorf("the renewed access token expired while it was being stored. Try again")
	}
	return updated, nil
}

// applyTokens returns a copy of creds updated with a refresh's answer. A
// provider that keeps the refresh token (it omits refresh_token from the
// answer) keeps the current one; a refresh never changes the login
// generation.
func applyTokens(creds *config.Credentials, newTokens *auth.TokenResponse) (*config.Credentials, error) {
	claims, err := jwt.ParseToken(newTokens.AccessToken)
	if err != nil {
		return nil, fmt.Errorf("failed to parse token: %w", err)
	}
	updated := *creds
	updated.User.Groups = append([]string(nil), creds.User.Groups...)
	updated.User.Namespaces = append([]string(nil), creds.User.Namespaces...)
	updated.AccessToken = newTokens.AccessToken
	if newTokens.RefreshToken != "" {
		updated.RefreshToken = newTokens.RefreshToken
	}
	updated.AccessTokenExpiry = claims.ExpiryTime()
	// For offline tokens, RefreshExpiresIn is 0 which means "never expires"
	// We set a reasonable default of 30 days (standard for CLI tools)
	if newTokens.RefreshExpiresIn <= 0 {
		updated.RefreshTokenExpiry = time.Now().Add(30 * 24 * time.Hour)
	} else {
		updated.RefreshTokenExpiry = time.Now().Add(time.Duration(newTokens.RefreshExpiresIn) * time.Second)
	}
	if newTokens.IDToken != "" {
		updated.IDToken = newTokens.IDToken
	}
	updated.User.Email = claims.Email
	updated.User.Org = claims.Org
	updated.User.Groups = claims.Groups
	updated.User.Namespaces = claims.Namespaces
	return &updated, nil
}

// sessionEndedErr: the provider refused the stored refresh token.
func sessionEndedErr(server, realm string) error {
	return fmt.Errorf("session ended (the sign-in service no longer accepts it). Run: %s", reloginCmd(server, realm))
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
