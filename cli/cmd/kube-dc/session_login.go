package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"sync"
	"time"

	"github.com/pkg/browser"
	"github.com/shalb/kube-dc/cli/internal/auth"
	"github.com/shalb/kube-dc/cli/internal/config"
	"github.com/shalb/kube-dc/cli/internal/jwt"
	"github.com/shalb/kube-dc/cli/internal/kubeconfig"
	"github.com/shalb/kube-dc/cli/pkg/credential"
	"github.com/spf13/cobra"
)

// loginGatePrefix starts each question of session login on standard error.
const loginGatePrefix = "kube-dc-login-gate: "

// programLoginTimeout bounds one attempt, like a login from a terminal.
const programLoginTimeout = 5 * time.Minute

// loginAuthority is the program's say over a running login (--authorization
// stdin). Each question is one line on errOut; only the line "allow <step>"
// answers it, so an answer to one question never serves another. Anything else
// on in, its end included, withdraws the login at any time until the last
// question is answered.
type loginAuthority struct {
	attempt  string
	errOut   io.Writer
	withdraw context.CancelFunc

	mu       sync.Mutex
	question chan struct{} // the open question; nil when there is none
	step     string        // what it asks
}

// read runs until the last question is answered or the login is withdrawn.
func (a *loginAuthority) read(in io.Reader) {
	lines := bufio.NewReader(in)
	for {
		line, err := lines.ReadString('\n')
		a.mu.Lock()
		if err != nil || a.question == nil || strings.TrimRight(line, "\r\n") != "allow "+a.step {
			a.withdraw()
			a.mu.Unlock()
			return
		}
		close(a.question)
		a.question = nil
		last := a.step == credential.LoginStepCommit
		a.mu.Unlock()
		if last {
			return
		}
	}
}

func (a *loginAuthority) ask(ctx context.Context, step string) bool {
	line, err := json.Marshal(map[string]string{"attempt": a.attempt, "step": step})
	if err != nil {
		return false
	}
	allowed := make(chan struct{})
	a.mu.Lock()
	a.question, a.step = allowed, step
	a.mu.Unlock()
	limit := time.Now().Add(renewalGateTimeout)
	timer := time.NewTimer(renewalGateTimeout)
	defer timer.Stop()
	// A standard error nobody reads must not hold the record's lock.
	go func() { _, _ = fmt.Fprintf(a.errOut, "%s%s\n", loginGatePrefix, line) }()
	select {
	case <-allowed:
		return time.Now().Before(limit)
	case <-ctx.Done():
	case <-timer.C:
	}
	// A late answer finds no question, and withdraws.
	a.mu.Lock()
	a.question = nil
	a.mu.Unlock()
	return false
}

type sessionLoginFlags struct {
	sessionTarget
	issuer, client, caCert, attempt, notAfter, authorization, execCommand string
}

// sessionLoginCmd is kube-dc session login. started, which only tests pass, gets
// the attempt and its OAuth configuration before the login begins.
func sessionLoginCmd(started func(*credential.Login, *auth.OAuthConfig)) *cobra.Command {
	var f sessionLoginFlags
	cmd := &cobra.Command{
		Use:   "login",
		Short: "Sign in through the browser for a program that can withdraw it (Kube-DC Desktop)",
		Long: `Sign in to one Organization through the browser, for a program such as Kube-DC
Desktop. Use "kube-dc login" in a terminal.

The program names the exact API server, issuer, client and CA certificates. They
are compared with what the login uses before the browser opens, before the code
is exchanged and before anything is stored; a mismatch stops it.

With --authorization stdin, kube-dc asks twice on standard error, as one line
"kube-dc-login-gate: {json}": before the code exchange and before the store is
written. Only the line "allow exchange", then "allow commit", on standard input
lets it go on, each within 10 seconds. Until the second answer, any other input, the end of input or a signal
withdraws the login. Nothing is exchanged or stored then, nor after --not-after.

It stores the sign-in and the kubectl contexts as "kube-dc login" does, but keeps
a current context that is already set. The result is one JSON object without a
token. If the process ends without one of the exit codes 0, 1, 5, 6, 9 and 10,
run "kube-dc session recover" with the same --attempt.

Exit codes: 0 signed in; 1 other failure; 5 try again (network, the service's own
failure, another kube-dc at work); 6 stored, and already replaced or removed; 7 the
store or the result could not be written; 8 the sign-in is stored, its contexts are
not; 9 withdrawn or out of time; 10 not the pinned binding. With 1, 5, 9 and 10
nothing was stored. On Windows a kube-dc that another program ended exits with 1
too: there, run "kube-dc session recover" after a 1 as well.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			cmd.SilenceUsage = true
			s, err := f.run(cmd, started)
			if err != nil {
				return sessionFailure(err)
			}
			if printSession(cmd.OutOrStdout(), s) != nil {
				return &exitCodeError{code: exitSessionPersistence, msg: "kube-dc session: the sign-in was stored, but the result could not be written"}
			}
			return nil
		},
	}
	f.register(cmd)
	flags := cmd.Flags()
	flags.StringVar(&f.issuer, "issuer", "", "Pinned issuer, https://login.<domain>/realms/<org>")
	flags.StringVar(&f.client, "client", "", "Pinned client ID, kube-dc")
	flags.StringVar(&f.caCert, "ca-cert", "", "File with the approved CA certificates, exactly those of --ca-cert-sha256")
	flags.StringVar(&f.attempt, "attempt", "", "Identity of this login: a new random value of 16 to 128 letters, digits, - or _")
	flags.StringVar(&f.notAfter, "not-after", "", "RFC 3339 time after which nothing is exchanged or stored")
	flags.StringVar(&f.authorization, "authorization", "", `"stdin": ask on standard error and wait for "allow <step>" on standard input`)
	flags.StringVar(&f.execCommand, "exec-command", "", "Absolute path of the kube-dc binary kubectl runs as its credential plugin (default: kube-dc, found through PATH)")
	for _, name := range []string{"issuer", "client", "attempt", "not-after", "authorization"} {
		_ = cmd.MarkFlagRequired(name)
	}
	return cmd
}

func sessionFailed(format string, args ...any) error {
	return &exitCodeError{code: exitSessionOther, msg: "kube-dc session: " + fmt.Sprintf(format, args...)}
}

// run is the whole login.
func (f *sessionLoginFlags) run(cmd *cobra.Command, started func(*credential.Login, *auth.OAuthConfig)) (*credential.Session, error) {
	if err := f.check(); err != nil {
		return nil, err
	}
	if f.authorization != "stdin" {
		return nil, sessionFailed(`--authorization takes "stdin"`)
	}
	notAfter, err := time.Parse(time.RFC3339, f.notAfter)
	if err != nil {
		return nil, sessionFailed("--not-after must be an RFC 3339 time")
	}
	if limit := time.Now().Add(programLoginTimeout); notAfter.After(limit) {
		notAfter = limit
	}
	execPath, err := resolveExecCommand(f.execCommand)
	if err != nil {
		return nil, sessionFailed("%v", err)
	}
	var ca string
	if f.caCert != "" {
		if ca, err = readLoginCA(f.caCert); err != nil {
			return nil, sessionFailed("%v", err)
		}
	}

	ctx, cancel := context.WithDeadline(cmd.Context(), notAfter)
	defer cancel()
	if sigs := loginStopSignals(); len(sigs) > 0 {
		var stop context.CancelFunc
		ctx, stop = signal.NotifyContext(ctx, sigs...)
		defer stop()
	}
	ctx, withdraw := context.WithCancel(ctx)
	defer withdraw()
	authority := &loginAuthority{attempt: f.attempt, errOut: cmd.ErrOrStderr(), withdraw: withdraw}

	provider, err := credential.NewProvider()
	if err != nil {
		return nil, err
	}
	login, err := provider.NewLogin(credential.LoginOptions{
		Server: f.server, Realm: f.realm, Issuer: f.issuer, ClientID: f.client, ApprovedCA: f.caSHA256, CACert: ca,
		Attempt: f.attempt, NotAfter: notAfter, Authorize: authority.ask, WriteContexts: writeSessionContexts,
	})
	if err != nil {
		return nil, err
	}
	go authority.read(cmd.InOrStdin())

	kubeMgr, err := kubeconfig.NewManager()
	if err != nil {
		return nil, err
	}
	apiCA, err := pinnedAPICA(ctx, kubeMgr, f.server, f.realm, ca)
	if err != nil {
		return nil, err
	}

	rec := login.Record
	oauth := &auth.OAuthConfig{
		KeycloakURL: rec.KeycloakURL, Realm: rec.Realm, ClientID: rec.ClientID, CACert: rec.CACert,
		Program: &auth.ProgramLogin{AuthorizeExchange: login.AuthorizeExchange},
	}
	if started != nil {
		started(login, oauth)
	}
	// Whatever the browser's opener prints is not part of either stream.
	if null, err := os.OpenFile(os.DevNull, os.O_WRONLY, 0); err == nil {
		browser.Stdout, browser.Stderr = null, null
	}
	tokens, err := auth.NewOAuthFlow(oauth).Login(ctx)
	if err != nil {
		return nil, programLoginError(ctx, err)
	}
	claims, err := jwt.ParseToken(tokens.AccessToken)
	if err != nil {
		return nil, sessionFailed("the access token cannot be read; nothing was stored")
	}
	storeTokens(rec, tokens, claims)
	return login.Commit(ctx, config.LoginAttempt{APICACert: apiCA, ExecCommand: execPath, Kubeconfig: kubeMgr.Path()})
}

// programLoginError gives a failed browser login its kind. No message quotes
// what the provider sent.
func programLoginError(ctx context.Context, err error) error {
	var se *credential.SessionError
	var issuer *auth.IssuerError
	switch {
	case errors.As(err, &se):
		return se
	case ctx.Err() != nil:
		return &exitCodeError{code: exitSessionWithdrawn, msg: "kube-dc session: the login was withdrawn or ran out of time; nothing was stored"}
	case errors.As(err, &issuer):
		return &exitCodeError{code: exitSessionMismatch, msg: "kube-dc session: " + err.Error()}
	case auth.IsRetryable(err):
		return &exitCodeError{code: exitSessionRetryable, msg: "kube-dc session: login failed: " + err.Error()}
	}
	return sessionFailed("login failed: %v", err)
}

func sessionDomain(server string) string {
	return strings.TrimSuffix(strings.TrimPrefix(server, "https://kube-api."), ":6443")
}

// pinnedAPICA establishes which CA the contexts trust for the API server, and
// that the server answers under it: the approved CA, or else the system's trust,
// or else the CA that the domain's own backend names over verified HTTPS, as
// kube-dc login does. A CA that an existing kubeconfig names is not used.
func pinnedAPICA(ctx context.Context, mgr *kubeconfig.Manager, server, realm, ca string) (string, error) {
	domain := sessionDomain(server)
	cluster, err := mgr.ClusterConnection(fmt.Sprintf("kube-dc-%s-%s", domain, realm), server)
	if err != nil {
		return "", err
	}
	trust, err := resolveAPICA(ctx, server, ca, "", auth.APIConnection{TLSServerName: cluster.TLSServerName, ProxyURL: cluster.ProxyURL},
		func(ctx context.Context) (string, error) {
			return auth.DiscoverAPICA(ctx, "https://backend."+domain+"/.well-known/kube-dc-config", server)
		})
	if err == nil {
		return trust.CACert, nil
	}
	code := exitSessionRetryable
	switch {
	case ctx.Err() != nil:
		return "", programLoginError(ctx, err)
	case auth.IsCertificateTrustError(err):
		code = exitSessionMismatch
	}
	return "", &exitCodeError{code: code, msg: "kube-dc session: " + err.Error()}
}

// writeSessionContexts writes the contexts of a stored sign-in, those kube-dc
// login writes. It leaves a current context as it is: this runs because of a
// sign-in in another program, possibly long after it.
func writeSessionContexts(creds *config.Credentials, a config.LoginAttempt) error {
	mgr, err := kubeconfig.NewManagerAt(a.Kubeconfig)
	if err != nil {
		return err
	}
	var contexts []kubeconfig.AddContextParams
	for i, ns := range creds.User.Namespaces {
		p := tenantContextParams(sessionDomain(creds.Server), creds.Realm, creds.Server, ns, a.APICACert, false, i == 0, a.ExecCommand)
		p.UseSystemCA = a.APICACert == ""
		p.KeepCurrent = true
		contexts = append(contexts, p)
	}
	return mgr.AddKubeDCContexts(contexts)
}

func sessionRecoverCmd() *cobra.Command {
	var f sessionTarget
	var attempt string
	cmd := &cobra.Command{
		Use:   "recover",
		Short: "Say whether a login attempt stored its sign-in, and finish its contexts",
		Long: `After a "kube-dc session login" that ended without saying how, say whether its
sign-in is stored. When it is, and its kubectl contexts are missing, they are
written. A later login, and other changes to the kubeconfig, are left alone. It
opens no browser and makes no network request.

Exit codes: 0 the attempt's sign-in is stored (the same JSON object as session
login); 3 it is not; 5 another kube-dc is at work, try again; 7 the store could not
be written; 8 the contexts could not be written; 1 other failure.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			cmd.SilenceUsage = true
			if err := f.check(); err != nil {
				return err
			}
			provider, err := credential.NewProvider()
			if err != nil {
				return sessionFailure(err)
			}
			s, err := provider.RecoverLogin(cmd.Context(), credential.LoginOptions{
				Server: f.server, Realm: f.realm, ApprovedCA: f.caSHA256, Attempt: attempt, WriteContexts: writeSessionContexts,
			})
			if err != nil {
				return sessionFailure(err)
			}
			return printSession(cmd.OutOrStdout(), s)
		},
	}
	f.register(cmd)
	cmd.Flags().StringVar(&attempt, "attempt", "", "The --attempt of that login")
	_ = cmd.MarkFlagRequired("attempt")
	return cmd
}
