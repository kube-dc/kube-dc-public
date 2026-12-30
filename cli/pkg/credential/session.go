package credential

// kube-dc session token and kube-dc session status (DT1.32): the stored
// sign-in of exactly one server and realm, for a program that holds the
// access token in memory (Kube-DC Desktop's main process). The rules:
//
//   - Only a realm-scoped record whose server, Keycloak address and client
//     are the ones kube-dc login derives from the server's domain
//     (https://kube-api.<domain>:6443, https://login.<domain>, kube-dc), with
//     verified TLS (not Insecure), is used. Anything else is refused before
//     any network request.
//   - TLS: system trust, or the record's CA only when it is exactly the CA
//     the caller approved (--ca-cert-sha256). No token request follows a
//     redirect.
//   - The store must be restricted to the account (config.Strict), and session
//     token marks the sign-in as desktop-shared, so that kubectl's plugin
//     applies the same rules to it (config.Shared).
//   - A renewal holds the record's lock from its last check to its commit,
//     like the credential plugin (V3), and checks the exact record again
//     under the lock.
//   - The refreshed record is committed before its access token is returned.
//   - Before a request that could leave an unexpired access token in doubt,
//     a "pending" state is recorded beside the record; a confirmed
//     invalid_grant records "ended". status reports both, and token does not
//     hand out the access token of either.
//   - Output is the access token and non-secret metadata. The refresh and ID
//     tokens are never printed, and no error quotes a token or a token
//     endpoint's answer.

import (
	"context"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"fmt"
	"net/url"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/shalb/kube-dc/cli/internal/auth"
	"github.com/shalb/kube-dc/cli/internal/config"
	"github.com/shalb/kube-dc/cli/internal/jwt"
)

// SessionAPIVersion is the apiVersion of the objects kube-dc session prints.
const SessionAPIVersion = "session.kube-dc.com/v1"

// SessionClientID is the only client whose sign-ins kube-dc session serves.
const SessionClientID = "kube-dc"

// Limits of --min-valid.
const (
	DefaultMinValid = 60 * time.Second
	MaxMinValid     = 5 * time.Minute
)

// Session states (Session.State).
const (
	// SessionActive: nothing is recorded against this snapshot.
	SessionActive = "active"
	// SessionUnresolved: a renewal of this snapshot did not record its
	// outcome. Its access token is not handed out until a renewal settles it.
	SessionUnresolved = "unresolved"
	// SessionEndedState: the provider refused this snapshot's refresh token.
	SessionEndedState = "ended"
)

// Session is what kube-dc session prints: one object, from one snapshot of the
// stored record.
type Session struct {
	APIVersion string `json:"apiVersion"`
	Kind       string `json:"kind"`
	// AccessToken is set by session token only.
	AccessToken string `json:"accessToken,omitempty"`
	// ExpiresAt is the access token's expiry, RFC 3339 in UTC.
	ExpiresAt    string `json:"expiresAt"`
	Issuer       string `json:"issuer"`
	ClientID     string `json:"clientId"`
	Organization string `json:"organization"`
	Realm        string `json:"realm"`
	Subject      string `json:"subject"`
	// Revision changes whenever the stored record changes.
	Revision string `json:"revision"`
	// Generation is the login generation; empty for a record written by a
	// kube-dc that does not keep one, which counts as replaced.
	Generation string `json:"generation"`
	// ProviderSession is an opaque digest of the provider session (sid),
	// scoped to issuer and client; empty when the token names none. Two
	// records with the same value share one provider grant.
	ProviderSession string `json:"providerSession"`
	// State is SessionActive, SessionUnresolved or SessionEndedState.
	State string `json:"state"`
	// Attempt is the attempt identity, for session login and recover only.
	Attempt string `json:"attempt,omitempty"`
}

// SessionErrorKind is what failed, which the command turns into its exit code.
type SessionErrorKind int

const (
	// SessionFailed: anything not listed below (a refused record, a refused
	// option, a provider answer that is not usable).
	SessionFailed SessionErrorKind = iota
	// SessionNotSignedIn: there is no stored sign-in for the server and realm.
	SessionNotSignedIn
	// SessionEnded: the provider refused the refresh token (invalid_grant),
	// now or in an earlier run for this exact snapshot.
	SessionEnded
	// SessionRetryable: a transport failure, throttling, a provider 5xx, or
	// the record's lock held by another process. The record is kept.
	SessionRetryable
	// SessionReplaced: the record is not the login generation the caller
	// expected (--expect-generation). It is left untouched.
	SessionReplaced
	// SessionPersistence: the store could not be written. When a renewal's
	// answer could not be committed, the answer is discarded.
	SessionPersistence
	// SessionDeadline: --not-after passed before the token could be renewed
	// or handed out. The command ends with exit 1 without writing anything,
	// since its standard error may be as blocked as its output.
	SessionDeadline
	// SessionIncomplete: the login's sign-in is stored, its kubectl contexts
	// are not.
	SessionIncomplete
	// SessionWithdrawn: the login attempt was cancelled, not allowed to go on,
	// or ran out of time. Nothing was stored.
	SessionWithdrawn
	// SessionMismatch: the login does not match the binding it was started
	// for. Nothing was stored.
	SessionMismatch
)

// SessionError is the error of a session command.
type SessionError struct {
	Kind SessionErrorKind
	msg  string
}

func (e *SessionError) Error() string { return e.msg }

func sessionErr(kind SessionErrorKind, format string, args ...any) *SessionError {
	return &SessionError{Kind: kind, msg: fmt.Sprintf(format, args...)}
}

// RenewalRequest is what a renewal gate is asked about: a token request for
// this snapshot is about to start.
type RenewalRequest struct {
	Generation string `json:"generation"`
	Revision   string `json:"revision"`
}

// RenewalGate is asked, under the record's lock, as the last step before the
// token request starts: everything local (the pending state) is done first. It returns true to let it start. The caller that supplies
// it (Kube-DC Desktop's main process) answers only while its authorization
// for the attachment holds, so a withdrawal before the answer means no
// request.
//
// ctx ends at --not-after when one is set; the gate must give up then.
type RenewalGate func(ctx context.Context, req RenewalRequest) bool

// SessionOptions selects the record and the rules of one run.
type SessionOptions struct {
	Server string
	Realm  string
	// MinValid: renew when the access token expires within this. Between 0
	// and MaxMinValid.
	MinValid time.Duration
	// ApprovedCA lists the SHA-256 fingerprints (hex, colons allowed) of the
	// CA certificates the caller approved. The record's CA must be exactly
	// this set; empty means the record must have no CA (system trust).
	ApprovedCA []string
	// ExpectGeneration, when set, must be the record's generation.
	ExpectGeneration string
	// Force renews even while the access token is valid, unless the record
	// is no longer ExpectRevision (required with Force) and is usable.
	Force          bool
	ExpectRevision string
	// NotAfter, when set (NotAfterSet, also for the zero time), ends what
	// the run may do: once it has passed, nothing is renewed or handed out.
	NotAfter    time.Time
	NotAfterSet bool
	// Gate, when set, must allow each token request (see RenewalGate).
	Gate RenewalGate
	// Emit, when set, writes the result of session token. It is called
	// while the record's lock is still held, after the last checks, so the
	// token leaves this process before any other process can start renewing
	// or replacing that record. SessionToken then returns the same result.
	// until is the latest moment the write may complete: the earlier of
	// --not-after and the token's expiry. An Emit that cannot finish by
	// then must make sure the result is not taken as delivered.
	Emit func(s *Session, until time.Time) error
}

// sessionNow is the clock of the session commands. Tests move it.
var sessionNow = time.Now

// beforeSessionLockHook runs after the first look at the record and before
// the lock is taken. Tests use it to change the record at exactly that point.
var beforeSessionLockHook = func() {}

type sessionBinding struct {
	server, domain, keycloakURL, issuer, realm string
}

// deriveSessionBinding derives the Keycloak address and issuer from the server
// URL the way kube-dc login does, and refuses a server URL that login would
// not have written.
func deriveSessionBinding(server, realm string) (*sessionBinding, error) {
	u, err := url.Parse(server)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Opaque != "" || u.Path != "" ||
		u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.Port() != "6443" {
		return nil, sessionErr(SessionFailed, "--server must be https://kube-api.<domain>:6443, as kube-dc login writes it")
	}
	domain, ok := strings.CutPrefix(u.Hostname(), "kube-api.")
	if !ok || !validDomain(domain) || server != "https://kube-api."+domain+":6443" {
		return nil, sessionErr(SessionFailed, "--server must be https://kube-api.<domain>:6443, as kube-dc login writes it")
	}
	if !auth.ValidRealm(realm) {
		return nil, sessionErr(SessionFailed, "--realm is not a valid realm name")
	}
	keycloakURL := "https://login." + domain
	return &sessionBinding{
		server:      server,
		domain:      domain,
		keycloakURL: keycloakURL,
		issuer:      auth.Issuer(keycloakURL, realm),
		realm:       realm,
	}, nil
}

// validDomain accepts a lower-case DNS name of at least two labels.
func validDomain(d string) bool {
	if len(d) == 0 || len(d) > 253 {
		return false
	}
	labels := strings.Split(d, ".")
	if len(labels) < 2 {
		return false
	}
	for _, l := range labels {
		if len(l) == 0 || len(l) > 63 || l[0] == '-' || l[len(l)-1] == '-' {
			return false
		}
		for i := 0; i < len(l); i++ {
			c := l[i]
			if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-') {
				return false
			}
		}
	}
	return true
}

// normalizeFingerprints turns the approved fingerprints into a sorted set of
// lower-case hex strings.
func normalizeFingerprints(in []string) ([]string, error) {
	seen := map[string]bool{}
	var out []string
	for _, f := range in {
		h := strings.ToLower(strings.ReplaceAll(strings.TrimSpace(f), ":", ""))
		if b, err := hex.DecodeString(h); err != nil || len(b) != sha256.Size {
			return nil, sessionErr(SessionFailed, "--ca-cert-sha256 must be a SHA-256 fingerprint in hex")
		}
		if !seen[h] {
			seen[h] = true
			out = append(out, h)
		}
	}
	sort.Strings(out)
	return out, nil
}

// caFingerprints returns the sorted SHA-256 fingerprints of the certificates
// of a stored CA bundle.
func caFingerprints(bundle string) ([]string, error) {
	rest := []byte(bundle)
	seen := map[string]bool{}
	var out []string
	for {
		var block *pem.Block
		block, rest = pem.Decode(rest)
		if block == nil {
			break
		}
		if block.Type != "CERTIFICATE" {
			return nil, fmt.Errorf("the stored CA bundle holds something other than certificates")
		}
		if _, err := x509.ParseCertificate(block.Bytes); err != nil {
			return nil, fmt.Errorf("the stored CA bundle holds an invalid certificate")
		}
		sum := sha256.Sum256(block.Bytes)
		h := hex.EncodeToString(sum[:])
		if !seen[h] {
			seen[h] = true
			out = append(out, h)
		}
	}
	if len(strings.TrimSpace(string(rest))) != 0 || len(out) == 0 {
		return nil, fmt.Errorf("the stored CA bundle is invalid")
	}
	sort.Strings(out)
	return out, nil
}

// checkRecord refuses a record that is not the one the binding names, before
// anything is sent anywhere.
func checkRecord(s *config.Snapshot, b *sessionBinding, approved []string) error {
	c := s.Creds
	switch {
	case c.Server != b.server || c.Realm != b.realm:
		return sessionErr(SessionFailed, "the stored sign-in is not the one for %s realm %s", b.server, b.realm)
	case c.Insecure:
		return sessionErr(SessionFailed, "the stored sign-in skips TLS verification (--insecure); kube-dc session does not use it. Sign in again without --insecure")
	case c.KeycloakURL != b.keycloakURL:
		return sessionErr(SessionFailed, "the stored sign-in uses another identity provider than %s", b.keycloakURL)
	case c.ClientID != SessionClientID:
		return sessionErr(SessionFailed, "the stored sign-in belongs to another client than %q", SessionClientID)
	}
	if c.CACert == "" {
		if len(approved) != 0 {
			return sessionErr(SessionFailed, "the stored sign-in uses system trust, not the approved CA")
		}
		return nil
	}
	got, err := caFingerprints(c.CACert)
	if err != nil {
		return sessionErr(SessionFailed, "%v", err)
	}
	if strings.Join(got, ",") != strings.Join(approved, ",") {
		return sessionErr(SessionFailed, "the stored sign-in trusts a CA other than the approved one")
	}
	return nil
}

// tokenFacts are the checked claims of an access token.
type tokenFacts struct {
	expiry          time.Time
	subject         string
	providerSession string
}

// checkAccessToken reads the access token's claims (without verifying its
// signature, which its receivers do) and refuses one that does not belong to
// the binding: issuer, client, token type, audience, organization, subject.
func checkAccessToken(token string, b *sessionBinding, recordExpiry time.Time) (*tokenFacts, error) {
	claims, err := jwt.ParseToken(token)
	if err != nil {
		return nil, sessionErr(SessionFailed, "the access token cannot be read")
	}
	hasAudience := false
	for _, a := range claims.GetAudience() {
		if a == SessionClientID {
			hasAudience = true
		}
	}
	switch {
	case claims.Issuer != b.issuer:
		return nil, sessionErr(SessionFailed, "the access token was not issued by %s", b.issuer)
	case claims.AuthorizedParty != SessionClientID:
		return nil, sessionErr(SessionFailed, "the access token was not issued to client %q", SessionClientID)
	case !strings.EqualFold(claims.Type, "Bearer"):
		return nil, sessionErr(SessionFailed, "the token is not an access token")
	case !hasAudience:
		return nil, sessionErr(SessionFailed, "the access token is not for audience %q", SessionClientID)
	case claims.Org != "" && claims.Org != b.realm:
		return nil, sessionErr(SessionFailed, "the access token names another organization than %q", b.realm)
	case claims.Subject == "":
		return nil, sessionErr(SessionFailed, "the access token names no subject")
	case claims.ExpiresAt <= 0:
		return nil, sessionErr(SessionFailed, "the access token has no expiry")
	}
	expiry := claims.ExpiryTime()
	if !recordExpiry.IsZero() && recordExpiry.Before(expiry) {
		expiry = recordExpiry
	}
	f := &tokenFacts{expiry: expiry, subject: claims.Subject}
	if claims.SessionID != "" {
		sum := sha256.Sum256([]byte(b.issuer + "\n" + SessionClientID + "\n" + claims.SessionID))
		f.providerSession = "ps1." + base64.RawURLEncoding.EncodeToString(sum[:16])
	}
	return f, nil
}

// sessionView is one checked snapshot with its recorded state.
type sessionView struct {
	snap  *config.Snapshot
	state *config.SessionState
	facts *tokenFacts
}

func (v *sessionView) stateName() string {
	switch {
	case v.state == nil:
		return SessionActive
	case v.state.State == config.StateEnded:
		return SessionEndedState
	default:
		return SessionUnresolved
	}
}

// usableFor reports whether the snapshot's access token may be handed out
// without a renewal: nothing recorded against it, and valid for minValid more.
func (v *sessionView) usableFor(minValid time.Duration) bool {
	return v.state == nil && sessionNow().Add(minValid).Before(v.facts.expiry)
}

func (v *sessionView) output(kind string, withToken bool) *Session {
	s := &Session{
		APIVersion:      SessionAPIVersion,
		Kind:            kind,
		ExpiresAt:       v.facts.expiry.UTC().Format(time.RFC3339),
		Issuer:          auth.Issuer(v.snap.Creds.KeycloakURL, v.snap.Creds.Realm),
		ClientID:        v.snap.Creds.ClientID,
		Organization:    v.snap.Creds.Realm,
		Realm:           v.snap.Creds.Realm,
		Subject:         v.facts.subject,
		Revision:        v.snap.Revision,
		Generation:      v.snap.Creds.Generation,
		ProviderSession: v.facts.providerSession,
		State:           v.stateName(),
	}
	if withToken {
		s.AccessToken = v.snap.Creds.AccessToken
	}
	return s
}

// look reads and checks the record of the binding. It makes no network
// request.
func (p *Provider) look(b *sessionBinding, approved []string, expectGeneration string) (*sessionView, error) {
	snap, state, err := p.credMgr.SnapshotAndState(func() (*config.Snapshot, error) {
		return p.credMgr.RealmSnapshot(b.server, b.realm)
	})
	if err != nil {
		var unsafe *config.UnsafeStoreError
		switch {
		case errors.As(err, &unsafe):
			return nil, sessionErr(SessionFailed, "%v", err)
		case errors.Is(err, config.ErrSnapshotChanging):
			return nil, sessionErr(SessionRetryable, "%v", err)
		case errors.Is(err, os.ErrNotExist):
			// The legacy single file predates realm-scoped sign-ins.
			// kube-dc session does not use it: signing in again writes the
			// realm-scoped record. One for another realm does not count, nor
			// does any for a caller that names a login: that one had a
			// realm-scoped record, which is gone.
			if realm, ok := p.credMgr.LegacyRealm(b.server); ok && expectGeneration == "" && (realm == "" || realm == b.realm) {
				return nil, sessionErr(SessionFailed, "the stored sign-in for %s predates realm-scoped sign-ins; kube-dc session does not use it. Sign in again with kube-dc login", b.server)
			}
			return nil, sessionErr(SessionNotSignedIn, "not signed in to %s realm %s", b.server, b.realm)
		default:
			return nil, sessionErr(SessionFailed, "cannot read the stored sign-in: %v", err)
		}
	}
	// A different login generation is "replaced", whatever else that login
	// changed (another CA, another provider): the caller's sign-in is gone.
	// A record without a generation was written by an older kube-dc (or
	// rewritten by one): kube-dc session treats it as replaced too, so that
	// nothing is ever attached to a sign-in it cannot tell apart from the
	// next. kubectl keeps using it.
	if snap.Creds.Generation == "" {
		return nil, sessionErr(SessionReplaced, "the stored sign-in was written by an older kube-dc; sign in again")
	}
	if expectGeneration != "" && snap.Creds.Generation != expectGeneration {
		return nil, sessionErr(SessionReplaced, "the stored sign-in was replaced by another login")
	}
	if err := checkRecord(snap, b, approved); err != nil {
		return nil, err
	}
	facts, err := checkAccessToken(snap.Creds.AccessToken, b, snap.Creds.AccessTokenExpiry)
	if err != nil {
		return nil, err
	}
	return &sessionView{snap: snap, state: state, facts: facts}, nil
}

func prepareSession(opts SessionOptions) (*sessionBinding, []string, error) {
	b, err := deriveSessionBinding(opts.Server, opts.Realm)
	if err != nil {
		return nil, nil, err
	}
	approved, err := normalizeFingerprints(opts.ApprovedCA)
	if err != nil {
		return nil, nil, err
	}
	return b, approved, nil
}

// SessionStatus reports the stored sign-in of the server and realm without
// its token. It never renews and makes no network request.
func (p *Provider) SessionStatus(opts SessionOptions) (*Session, error) {
	b, approved, err := prepareSession(opts)
	if err != nil {
		return nil, err
	}
	p = &Provider{credMgr: p.credMgr.Strict()}
	v, err := p.look(b, approved, opts.ExpectGeneration)
	if err != nil {
		return nil, err
	}
	return v.output("SessionStatus", false), nil
}

// SessionToken returns the access token of the stored sign-in of the server
// and realm, renewing it first when it expires within opts.MinValid (or when
// forced). A token is handed out only under the record's lock, so it is never
// one whose renewal another process has started.
func (p *Provider) SessionToken(ctx context.Context, opts SessionOptions) (*Session, error) {
	b, approved, err := prepareSession(opts)
	if err != nil {
		return nil, err
	}
	p = &Provider{credMgr: p.credMgr.Strict()}
	if opts.MinValid < 0 || opts.MinValid > MaxMinValid {
		return nil, sessionErr(SessionFailed, "--min-valid must be between 0s and %s", MaxMinValid)
	}
	if opts.Force && opts.ExpectRevision == "" {
		return nil, sessionErr(SessionFailed, "--force needs --expect-revision")
	}
	hasDeadline := opts.NotAfterSet || !opts.NotAfter.IsZero()
	deadlinePassed := func() bool { return hasDeadline && !sessionNow().Before(opts.NotAfter) }
	notRenewed := func() error {
		return sessionErr(SessionDeadline, "--not-after has passed; nothing was renewed or handed out")
	}
	// deliver hands out v's token, unless the deadline has passed or the
	// token has expired meanwhile.
	deliver := func(v *sessionView, renewed bool) (*Session, error) {
		switch {
		case deadlinePassed() && renewed:
			return nil, sessionErr(SessionDeadline, "--not-after passed after the session was renewed and stored; the token was not handed out")
		case deadlinePassed():
			return nil, notRenewed()
		case !sessionNow().Before(v.facts.expiry):
			return nil, sessionErr(SessionRetryable, "the access token expired before it could be handed out; try again")
		}
		out := v.output("SessionToken", true)
		if opts.Emit != nil {
			until := v.facts.expiry
			if hasDeadline && opts.NotAfter.Before(until) {
				until = opts.NotAfter
			}
			if err := opts.Emit(out, until); err != nil {
				return nil, sessionErr(SessionFailed, "cannot write the result: %v", err)
			}
		}
		return out, nil
	}
	if deadlinePassed() {
		return nil, notRenewed()
	}

	// A first look without the lock refuses what must not be used before
	// anything waits.
	v, err := p.look(b, approved, opts.ExpectGeneration)
	if deadlinePassed() {
		return nil, notRenewed()
	}
	if err != nil {
		return nil, err
	}
	if v.stateName() == SessionEndedState {
		return nil, sessionErr(SessionEnded, "the session has ended; sign in again")
	}

	beforeSessionLockHook()
	var until time.Time
	if hasDeadline {
		until = opts.NotAfter
	}
	release, err := p.credMgr.LockSnapshot(v.snap, until)
	if err == nil {
		defer release()
	}
	switch {
	case deadlinePassed():
		return nil, notRenewed()
	case errors.Is(err, config.ErrLockBusy):
		return nil, sessionErr(SessionRetryable, "another kube-dc process is still renewing this sign-in; try again")
	case err != nil:
		// Without the lock a renewal could race another one and lose the
		// grant; kube-dc session does not renew, or hand out, unlocked.
		return nil, sessionErr(SessionFailed, "cannot lock the stored sign-in: %v", err)
	}

	// Everything again, under the lock: another process may have renewed,
	// replaced or removed the record while this one waited.
	v, err = p.look(b, approved, opts.ExpectGeneration)
	if deadlinePassed() {
		return nil, notRenewed()
	}
	if err != nil {
		return nil, err
	}
	if v.stateName() == SessionEndedState {
		return nil, sessionErr(SessionEnded, "the session has ended; sign in again")
	}
	// From here on a program relies on this sign-in, so kubectl's plugin must
	// treat it as desktop-shared too, before a token leaves this process or
	// a renewal starts.
	if err := p.credMgr.MarkShared(v.snap); err != nil {
		return nil, sessionErr(SessionPersistence, "cannot mark the sign-in as shared in the credential store, so nothing was sent or handed out: %v", err)
	}
	if v.usableFor(opts.MinValid) && (!opts.Force || v.snap.Revision != opts.ExpectRevision) {
		return deliver(v, false)
	}
	if deadlinePassed() {
		return nil, notRenewed()
	}
	creds := v.snap.Creds
	if creds.RefreshToken == "" {
		return nil, sessionErr(SessionFailed, "the stored sign-in has no refresh token, so it cannot be renewed; sign in again")
	}
	tokenURL, err := auth.VerifiedTokenURL(b.keycloakURL, b.realm)
	if err != nil {
		return nil, sessionErr(SessionFailed, "%v", err)
	}

	// Record the doubt before the request when the access token is still
	// unexpired: if this run's outcome is lost, nothing hands that token out
	// again before a renewal settles it.
	wrotePending := false
	// clearOwnPending withdraws the pending state this run wrote, when it
	// sent nothing. A failure to remove it leaves an otherwise usable sign-in
	// unresolved, which the caller must hear about.
	clearOwnPending := func() error {
		if !wrotePending {
			return nil
		}
		if err := p.credMgr.ClearSessionState(v.snap); err != nil {
			return sessionErr(SessionPersistence, "nothing was sent, but the renewal's record could not be removed, so the sign-in stays unresolved until the next renewal: %v", err)
		}
		return nil
	}
	if v.state == nil && sessionNow().Before(v.facts.expiry) {
		if err := p.credMgr.RecordSessionState(v.snap, config.StatePending); err != nil {
			return nil, sessionErr(SessionPersistence, "cannot record the renewal in the credential store, so nothing was sent: %v", err)
		}
		wrotePending = true
	}
	reqCtx := ctx
	if hasDeadline {
		var cancel context.CancelFunc
		reqCtx, cancel = context.WithDeadline(ctx, opts.NotAfter)
		defer cancel()
	}
	// The gate is the last step before the request: its "allow" is the
	// authorization to send now.
	if opts.Gate != nil && !opts.Gate(reqCtx, RenewalRequest{Generation: creds.Generation, Revision: v.snap.Revision}) {
		if err := clearOwnPending(); err != nil {
			return nil, err
		}
		if deadlinePassed() {
			return nil, notRenewed()
		}
		return nil, sessionErr(SessionFailed, "the renewal was not authorized; nothing was sent")
	}
	if deadlinePassed() || reqCtx.Err() != nil {
		if err := clearOwnPending(); err != nil {
			return nil, err
		}
		if deadlinePassed() {
			return nil, notRenewed()
		}
		return nil, sessionErr(SessionFailed, "stopped before the renewal was sent")
	}

	// The record's CA was checked against the approved one; the client
	// trusts the system's roots and, only when approved, that CA.
	client := auth.CreateHTTPClient(creds.CACert, false)
	defer client.CloseIdleConnections()
	tokens, err := auth.RefreshWithClient(reqCtx, client, tokenURL, creds.ClientID, creds.RefreshToken)
	if err != nil {
		// Only a request that certainly never reached anything settles the
		// doubt this run recorded. Any answer, even an error, may come from
		// a proxy after the provider rotated the grant.
		var te *auth.TokenError
		if errors.As(err, &te) && !te.Sent {
			// Nothing reached the provider: withdraw this run's pending
			// state, and say so when that fails, since the sign-in then
			// stays unresolved.
			if cerr := clearOwnPending(); cerr != nil {
				return nil, cerr
			}
		}
		// A confirmed refusal is recorded first, whatever the clock says
		// now: the next run must not present a grant the provider refused.
		var endedErr error
		if auth.IsInvalidGrant(err) {
			endedErr = p.credMgr.RecordSessionState(v.snap, config.StateEnded)
		}
		// Only --not-after's own expiry is the deadline outcome; the
		// caller's context ending is not.
		notAfterHit := deadlinePassed() || (hasDeadline && ctx.Err() == nil && errors.Is(reqCtx.Err(), context.DeadlineExceeded))
		switch {
		case notAfterHit:
			// A request that may have left keeps its pending state
			// (cleared above only when nothing was sent).
			return nil, sessionErr(SessionDeadline, "--not-after passed while the session was being renewed; nothing was handed out")
		case endedErr != nil:
			return nil, sessionErr(SessionPersistence, "the session has ended (the sign-in service refused it), but that could not be recorded in the credential store: %v", endedErr)
		case auth.IsInvalidGrant(err):
			return nil, sessionErr(SessionEnded, "the session has ended (the sign-in service refused it); sign in again")
		case auth.IsRetryable(err):
			return nil, sessionErr(SessionRetryable, "could not renew the session: %v", err)
		default:
			return nil, sessionErr(SessionFailed, "could not renew the session: %v", err)
		}
	}

	// The answer is checked before it is stored: an answer that does not
	// belong to the binding, or to the same account, must not replace a
	// usable record. The grant may have rotated, so the snapshot stays in
	// doubt.
	updated, err := applyTokens(creds, tokens)
	var facts *tokenFacts
	if err == nil {
		facts, err = checkAccessToken(updated.AccessToken, b, updated.AccessTokenExpiry)
	}
	if err == nil && facts.subject != v.facts.subject {
		err = sessionErr(SessionFailed, "the sign-in service returned a token for another account")
	}
	if err == nil && !sessionNow().Before(facts.expiry) {
		err = sessionErr(SessionFailed, "the sign-in service returned an access token that has already expired")
	}
	if err != nil {
		if !wrotePending && v.state == nil {
			_ = p.credMgr.RecordSessionState(v.snap, config.StatePending)
		}
		return nil, sessionErr(SessionFailed, "the sign-in service returned an unusable access token; it was not stored")
	}
	// The lock is held, but a writer that does not take it (an older
	// kube-dc, or a filesystem without locks) may have changed the record.
	// Then that change wins and this answer is discarded.
	unchanged := func() error {
		current, err := p.credMgr.RealmSnapshot(b.server, b.realm)
		switch {
		case errors.Is(err, os.ErrNotExist):
			return sessionErr(SessionNotSignedIn, "signed out while the session was renewed; the renewal was discarded")
		case err != nil:
			// The provider may have rotated the grant, and the answer cannot
			// be committed: a persistence failure.
			return sessionErr(SessionPersistence, "cannot read the stored sign-in, so the renewal could not be stored and was discarded: %v", err)
		case current.Revision != v.snap.Revision && current.Creds.Generation == creds.Generation:
			return sessionErr(SessionRetryable, "the stored sign-in changed while it was renewed; its renewal was discarded, try again")
		case current.Revision != v.snap.Revision:
			return sessionErr(SessionReplaced, "the stored sign-in was replaced while it was renewed; its renewal was discarded")
		}
		return nil
	}
	if err := unchanged(); err != nil {
		return nil, err
	}
	// Before the new revision can appear on disk, both it and the one this
	// run started from are recorded as in doubt: if the commit fails at any
	// point (the folder's flush included) or the process dies, whichever of
	// the two is on disk is not handed out before a renewal settles it.
	saved, err := p.credMgr.SaveGuarded(updated, func(candidate string) error {
		return p.credMgr.RecordSessionState(v.snap, config.StatePending, candidate)
	}, unchanged)
	if err != nil {
		var changed *SessionError
		if errors.As(err, &changed) {
			return nil, changed
		}
		return nil, sessionErr(SessionPersistence, "the session was renewed but could not be stored, so the new token was discarded: %v", err)
	}
	if err := p.credMgr.ClearSessionState(v.snap); err != nil {
		return nil, sessionErr(SessionPersistence, "the session was renewed and stored, but its renewal record could not be removed; try again: %v", err)
	}
	return deliver(&sessionView{snap: saved, facts: facts}, true)
}
