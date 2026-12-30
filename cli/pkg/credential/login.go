package credential

// kube-dc session login and kube-dc session recover (DT1.32): a browser login
// that a program starts for one pinned binding and can withdraw. The rules:
//
//   - The binding (API server, issuer, client, CA certificates) is compared with
//     what the login is about to use before the browser opens, before the code
//     is exchanged and before anything is stored.
//   - The program is asked twice: before the exchange, and under the record's
//     lock before the store is written. Its answer is the ordering point: a
//     withdrawal before it means that step never starts.
//   - Under the lock the order of writes is journal, record, kubeconfig,
//     journal (config.LoginAttempt). The record's generation decides whether
//     the attempt's sign-in is stored; recover reads it and only ever goes
//     forward: it writes contexts that are missing, for a sign-in that is
//     still the attempt's.

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/shalb/kube-dc/cli/internal/auth"
	"github.com/shalb/kube-dc/cli/internal/config"
)

// Steps a program is asked to allow.
const (
	LoginStepExchange = "exchange"
	LoginStepCommit   = "commit"
)

// LoginOptions is the pinned binding and the authority of one login attempt.
type LoginOptions struct {
	Server     string
	Realm      string
	Issuer     string
	ClientID   string
	ApprovedCA []string
	// CACert is the approved CA bundle itself (PEM); empty for system trust.
	CACert string
	// Attempt identifies the login; the caller makes a new one for each.
	Attempt string
	// NotAfter ends the attempt: nothing is exchanged or stored after it.
	NotAfter time.Time
	// Authorize asks the program whether step may start now.
	Authorize func(ctx context.Context, step string) bool
	// WriteContexts writes the kubectl contexts of a stored sign-in.
	WriteContexts func(creds *config.Credentials, a config.LoginAttempt) error
}

// Login is one attempt. Record is the sign-in it will store: NewLogin fills in
// the binding, the caller adds what the provider issued.
type Login struct {
	Record *config.Credentials

	p        *Provider
	opts     LoginOptions
	b        *sessionBinding
	approved []string
}

func validAttempt(id string) bool {
	return len(id) >= 16 && len(id) <= 128 &&
		strings.Trim(id, "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-_") == ""
}

// NewLogin checks everything that can be checked before a browser opens.
func (p *Provider) NewLogin(opts LoginOptions) (*Login, error) {
	b, approved, err := prepareSession(SessionOptions{Server: opts.Server, Realm: opts.Realm, ApprovedCA: opts.ApprovedCA})
	if err != nil {
		return nil, err
	}
	if !validAttempt(opts.Attempt) {
		return nil, sessionErr(SessionFailed, "--attempt must be 16 to 128 letters, digits, - or _")
	}
	if opts.Issuer != b.issuer {
		return nil, sessionErr(SessionMismatch, "the pinned issuer is not %s, the one of %s", b.issuer, b.server)
	}
	if opts.ClientID != SessionClientID {
		return nil, sessionErr(SessionMismatch, "the pinned client is not %q", SessionClientID)
	}
	l := &Login{
		p: &Provider{credMgr: p.credMgr.Strict()}, opts: opts, b: b, approved: approved,
		Record: &config.Credentials{
			Server: b.server, KeycloakURL: b.keycloakURL, Realm: b.realm, ClientID: SessionClientID,
			CACert: opts.CACert, Generation: config.NewGeneration(),
		},
	}
	if err := l.checkBinding(); err != nil {
		return nil, err
	}
	if err := l.live(context.Background()); err != nil {
		return nil, err
	}
	// A store that would be refused at the end is refused before the person
	// signs in.
	l.p.credMgr.AdoptStore()
	if err := l.p.credMgr.CheckStore(); err != nil {
		return nil, sessionErr(SessionFailed, "%v", err)
	}
	used, err := l.p.credMgr.LoginAttempt(b.server, b.realm)
	if err != nil {
		return nil, sessionErr(SessionFailed, "cannot read the store: %v", err)
	}
	if used != nil && used.ID == opts.Attempt {
		return nil, sessionErr(SessionFailed, "this attempt was used before; every login needs a new one")
	}
	return l, nil
}

// checkBinding compares the record this login will store, and so what it signs
// in to, with the pinned binding.
func (l *Login) checkBinding() error {
	c, ca := l.Record, ""
	if c.CACert != "" {
		prints, err := caFingerprints(c.CACert)
		if err != nil {
			return sessionErr(SessionMismatch, "the CA bundle of this login is invalid")
		}
		ca = strings.Join(prints, ",")
	}
	for _, f := range []struct{ name, got, want string }{
		{"API server", c.Server, l.opts.Server},
		{"issuer", c.KeycloakURL + "/realms/" + c.Realm, l.opts.Issuer},
		{"client", c.ClientID, l.opts.ClientID},
		{"CA certificates", ca, strings.Join(l.approved, ",")},
	} {
		if f.got != f.want {
			return sessionErr(SessionMismatch, "the %s of this login: not the pinned one", f.name)
		}
	}
	if c.Insecure {
		return sessionErr(SessionMismatch, "this login skips TLS verification")
	}
	return nil
}

// live reports an attempt that was withdrawn or has run out of time.
func (l *Login) live(ctx context.Context) error {
	if ctx.Err() != nil || !sessionNow().Before(l.opts.NotAfter) {
		return sessionErr(SessionWithdrawn, "the login was withdrawn or ran out of time; nothing was stored")
	}
	return nil
}

// authorize asks the program for step, the last thing before the step starts.
func (l *Login) authorize(ctx context.Context, step string) error {
	if err := l.live(ctx); err != nil {
		return err
	}
	if !l.opts.Authorize(ctx, step) {
		return sessionErr(SessionWithdrawn, "the login was not allowed to go on (%s); nothing was stored", step)
	}
	return l.live(ctx)
}

// AuthorizeExchange is auth.ProgramLogin's hook: cfg is what the exchange is
// about to use.
func (l *Login) AuthorizeExchange(ctx context.Context, cfg auth.OAuthConfig) error {
	if err := l.checkBinding(); err != nil {
		return err
	}
	c := l.Record
	if cfg.KeycloakURL != c.KeycloakURL || cfg.Realm != c.Realm || cfg.ClientID != c.ClientID || cfg.CACert != c.CACert || cfg.Insecure {
		return sessionErr(SessionMismatch, "the exchange would not use the pinned issuer, client and CA certificates")
	}
	return l.authorize(ctx, LoginStepExchange)
}

// lock takes the record's lock. It gives up as soon as the attempt is
// withdrawn.
func (l *Login) lock(ctx context.Context) (release func(), err error) {
	if err := l.live(ctx); err != nil {
		return nil, err
	}
	release, err = l.p.lockLogin(ctx, l.b)
	if live := l.live(ctx); live != nil {
		if err == nil {
			release()
		}
		return nil, live
	}
	return release, err
}

func (p *Provider) lockLogin(ctx context.Context, b *sessionBinding) (release func(), err error) {
	for limit := time.Now().Add(p.credMgr.LockWait); ; {
		release, err = p.credMgr.LockRealm(b.server, b.realm, time.Now().Add(200*time.Millisecond))
		switch {
		case err == nil:
			return release, nil
		case !errors.Is(err, config.ErrLockBusy):
			return nil, sessionErr(SessionFailed, "cannot lock the stored sign-in: %v", err)
		case ctx.Err() != nil || time.Now().After(limit):
			return nil, sessionErr(SessionRetryable, "another kube-dc process is still using this sign-in; try again")
		}
	}
}

// Commit stores Record and its contexts, if the attempt is still authorized.
// contexts says how to write those (config.LoginAttempt).
func (l *Login) Commit(ctx context.Context, contexts config.LoginAttempt) (*Session, error) {
	contexts.ID = l.opts.Attempt
	path, err := filepath.Abs(contexts.Kubeconfig)
	if err != nil {
		return nil, sessionErr(SessionFailed, "cannot resolve the kubeconfig's path: %v", err)
	}
	contexts.Kubeconfig = path
	release, err := l.lock(ctx)
	if err != nil {
		return nil, err
	}
	defer release()
	if err := l.checkBinding(); err != nil {
		return nil, err
	}
	if _, err := checkAccessToken(l.Record.AccessToken, l.b, l.Record.AccessTokenExpiry); err != nil {
		return nil, sessionErr(SessionMismatch, "%v", err)
	}
	if l.Record.RefreshToken == "" {
		return nil, sessionErr(SessionFailed, "the sign-in service returned no refresh token; nothing was stored")
	}
	if err := l.authorize(ctx, LoginStepCommit); err != nil {
		return nil, err
	}
	// Allowed: from here on only the deadline can stop it, until the record is
	// replaced. After that it runs to its end.
	err = l.p.credMgr.SaveLoginAttempt(l.Record, contexts, func() error { return l.live(context.Background()) })
	var stopped *SessionError
	switch {
	case errors.As(err, &stopped):
		return nil, stopped
	case err != nil:
		return nil, sessionErr(SessionPersistence, "the sign-in could not be stored: %v", err)
	}
	s, err := l.p.finishLogin(l.b, l.approved, l.opts.Attempt, l.opts.WriteContexts)
	var se *SessionError
	if errors.As(err, &se) {
		// The sign-in was stored, so no outcome that says otherwise will do.
		switch se.Kind {
		case SessionReplaced, SessionIncomplete, SessionPersistence:
		case SessionNotSignedIn:
			return nil, sessionErr(SessionReplaced, "the sign-in was stored and then removed by a logout")
		default:
			return nil, sessionErr(SessionPersistence, "the sign-in was stored, but could not be read back: %v", err)
		}
	}
	return s, err
}

// RecoverLogin says whether the sign-in of an attempt is stored, and writes its
// contexts when the attempt ended before it could. Only Server, Realm,
// ApprovedCA, Attempt and WriteContexts of opts are used. It makes no network
// request.
func (p *Provider) RecoverLogin(ctx context.Context, opts LoginOptions) (*Session, error) {
	b, approved, err := prepareSession(SessionOptions{Server: opts.Server, Realm: opts.Realm, ApprovedCA: opts.ApprovedCA})
	if err != nil {
		return nil, err
	}
	p = &Provider{credMgr: p.credMgr.Strict()}
	// An attempt that is still storing holds the lock: its outcome is known
	// once the lock is free.
	release, err := p.lockLogin(ctx, b)
	if err != nil {
		return nil, err
	}
	defer release()
	s, err := p.finishLogin(b, approved, opts.Attempt, opts.WriteContexts)
	var se *SessionError
	if errors.As(err, &se) && se.Kind == SessionReplaced {
		return nil, notStored()
	}
	return s, err
}

func notStored() error {
	return sessionErr(SessionNotSignedIn, "no sign-in of this login attempt is stored")
}

// finishLogin completes and reports the attempt whose sign-in is in the store.
// The caller holds the record's lock.
func (p *Provider) finishLogin(b *sessionBinding, approved []string, attempt string, writeContexts func(*config.Credentials, config.LoginAttempt) error) (*Session, error) {
	a, err := p.credMgr.LoginAttempt(b.server, b.realm)
	if err != nil {
		return nil, sessionErr(SessionFailed, "cannot read the store: %v", err)
	}
	if a == nil || a.ID != attempt {
		return nil, notStored()
	}
	// look has another answer when only a legacy record is there.
	if _, err := p.credMgr.RealmSnapshot(b.server, b.realm); errors.Is(err, os.ErrNotExist) {
		return nil, notStored()
	}
	v, err := p.look(b, approved, a.Generation)
	if err != nil {
		return nil, err
	}
	if !a.ContextsWritten {
		if err := writeContexts(v.snap.Creds, *a); err != nil {
			return nil, sessionErr(SessionIncomplete, "the sign-in was stored, but its kubectl contexts were not: %v", err)
		}
		a.ContextsWritten = true
		if err := p.credMgr.RecordLoginAttempt(b.server, b.realm, *a); err != nil {
			return nil, sessionErr(SessionPersistence, "the sign-in and its kubectl contexts were stored, but that could not be recorded: %v", err)
		}
	}
	out := v.output("SessionLogin", false)
	out.Attempt = attempt
	return out, nil
}
