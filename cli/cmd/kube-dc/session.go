package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/shalb/kube-dc/cli/pkg/credential"
	"github.com/spf13/cobra"
)

// Exit codes of kube-dc session (DT1.32). Kube-DC Desktop's main process
// acts on them, so they are part of the command's contract.
const (
	exitSessionOther       = 1                    // anything else: a refused record or option, an unusable answer
	exitSessionNotSignedIn = 3                    // no stored sign-in for the server and realm
	exitSessionEnded       = 4                    // the provider refused the refresh token (invalid_grant)
	exitSessionRetryable   = 5                    // transport failure, throttling, provider 5xx, lock contention
	exitSessionReplaced    = 6                    // not the expected login generation; left untouched
	exitSessionPersistence = 7                    // the credential store could not be written
	exitSessionIncomplete  = exitLogoutIncomplete // login: stored, without its contexts
	exitSessionWithdrawn   = 9                    // login: withdrawn, or out of time
	exitSessionMismatch    = 10                   // login: not the pinned binding
)

// renewalGateTimeout bounds how long a gated renewal waits for its answer.
// The record's lock is held meanwhile, so the wait must stay short.
const renewalGateTimeout = 10 * time.Second

// renewalGatePrefix starts the line a gated renewal writes to standard error
// when it asks for permission.
const renewalGatePrefix = "kube-dc-renewal-gate: "

// trustOverrideEnv are the variables that make Go's TLS stack trust other
// roots than the system's (Linux and other Unix systems). kube-dc session
// removes them before anything opens a connection: what it trusts is the
// system and the approved CA, not the environment it was started in.
var trustOverrideEnv = []string{"SSL_CERT_FILE", "SSL_CERT_DIR"}

func scrubTrustOverrides() {
	for _, name := range trustOverrideEnv {
		_ = os.Unsetenv(name)
	}
}

func sessionCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "session",
		Short: "Read the stored sign-in of one server and Organization (for programs such as Kube-DC Desktop)",
		Long: `Read the stored sign-in of one server and Organization realm, for a program
that keeps the access token in memory, such as Kube-DC Desktop.

"session token" prints the access token, renewing it first when it expires
within --min-valid. "session status" prints the same facts without the
token and never renews. Both print one JSON object on standard output and
nothing else; the refresh and ID tokens are never printed.

"session login" signs in through the browser for such a program, and "session
recover" says what an interrupted one stored; see their help.

Only a sign-in written by "kube-dc login --org" for that server is used: its
identity provider must be https://login.<domain> and its client kube-dc,
derived from the server https://kube-api.<domain>:6443, with TLS verified.
A private CA is used only when --ca-cert-sha256 names exactly its
certificates.

The credential store must be restricted to your account and on a local disk:
not on NFS, SMB, FUSE or FAT (nor NTFS, except on Windows, which needs NTFS or
ReFS), and not below a folder others can write to.
"session token" marks the sign-in as shared with the program. From then on,
until the next login, kubectl's use of it has the same requirement. A sign-in
that is not shared works on any home folder. An older kube-dc can still renew a
shared sign-in; both commands then exit with 6, and you sign in again.

Exit codes of token and status: 0 success; 1 other failure; 3 not signed in; 4 session ended
(the sign-in service refused it); 5 try again (network, throttling, the
service's own failure, another kube-dc renewing); 6 replaced by another
login (--expect-generation); 7 the credential store could not be written.`,
	}
	cmd.PersistentPreRun = func(*cobra.Command, []string) { scrubTrustOverrides() }
	cmd.AddCommand(sessionTokenCmd(), sessionStatusCmd(), sessionLoginCmd(nil), sessionRecoverCmd())
	return cmd
}

// sessionTarget is what every session command takes.
type sessionTarget struct {
	server, realm, output string
	caSHA256              []string
}

func (f *sessionTarget) register(cmd *cobra.Command) {
	f.registerOptional(cmd)
	_ = cmd.MarkFlagRequired("server")
	_ = cmd.MarkFlagRequired("realm")
	_ = cmd.MarkFlagRequired("output")
}

// registerOptional is register for a command that can do without them.
func (f *sessionTarget) registerOptional(cmd *cobra.Command) {
	cmd.Flags().StringVar(&f.server, "server", "", "Kube-DC API server URL, https://kube-api.<domain>:6443")
	cmd.Flags().StringVar(&f.realm, "realm", "", "Organization (Keycloak realm)")
	cmd.Flags().StringVarP(&f.output, "output", "o", "", "Output format; only json")
	cmd.Flags().StringSliceVar(&f.caSHA256, "ca-cert-sha256", nil, "SHA-256 fingerprint of an approved CA certificate (repeat for a bundle); without it only system trust is accepted")
}

func (f *sessionTarget) check() error {
	if f.output != "json" {
		return &exitCodeError{code: exitSessionOther, msg: "kube-dc session: -o json is the only output format"}
	}
	return nil
}

type sessionFlags struct {
	sessionTarget
	expectGeneration string
}

func (f *sessionFlags) register(cmd *cobra.Command) {
	f.sessionTarget.register(cmd)
	f.registerGeneration(cmd)
}

func (f *sessionFlags) registerOptional(cmd *cobra.Command) {
	f.sessionTarget.registerOptional(cmd)
	f.registerGeneration(cmd)
}

func (f *sessionFlags) registerGeneration(cmd *cobra.Command) {
	cmd.Flags().StringVar(&f.expectGeneration, "expect-generation", "", "Refuse, with exit code 6, unless the stored sign-in is this login generation")
}

func (f *sessionFlags) options(cmd *cobra.Command) (credential.SessionOptions, error) {
	if err := f.check(); err != nil {
		return credential.SessionOptions{}, err
	}
	// An empty value would silently turn the check off.
	if cmd.Flags().Changed("expect-generation") && f.expectGeneration == "" {
		return credential.SessionOptions{}, &exitCodeError{code: exitSessionOther, msg: "kube-dc session: --expect-generation needs a generation"}
	}
	if fl := cmd.Flags().Lookup("expect-revision"); fl != nil && fl.Changed && fl.Value.String() == "" {
		return credential.SessionOptions{}, &exitCodeError{code: exitSessionOther, msg: "kube-dc session: --expect-revision needs a revision"}
	}
	return credential.SessionOptions{
		Server:           f.server,
		Realm:            f.realm,
		ApprovedCA:       f.caSHA256,
		ExpectGeneration: f.expectGeneration,
	}, nil
}

func sessionTokenCmd() *cobra.Command {
	var f sessionFlags
	var minValid time.Duration
	var force bool
	var expectRevision, notAfter, gate string
	cmd := &cobra.Command{
		Use:   "token",
		Short: "Print the access token of the stored sign-in, renewed when it is about to expire",
		Example: `  kube-dc session token --server https://kube-api.example.com:6443 --realm acme -o json
  kube-dc session token --server https://kube-api.example.com:6443 --realm acme -o json \
    --min-valid 2m --expect-generation <generation>`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			cmd.SilenceUsage = true
			opts, err := f.options(cmd)
			if err != nil {
				return err
			}
			opts.MinValid = minValid
			opts.Force = force
			opts.ExpectRevision = expectRevision
			for _, name := range []string{"not-after", "renewal-gate"} {
				if fl := cmd.Flags().Lookup(name); fl.Changed && fl.Value.String() == "" {
					return &exitCodeError{code: exitSessionOther, msg: "kube-dc session: --" + name + " needs a value"}
				}
			}
			if notAfter != "" {
				t, err := time.Parse(time.RFC3339, notAfter)
				if err != nil {
					return &exitCodeError{code: exitSessionOther, msg: "kube-dc session: --not-after must be an RFC 3339 time"}
				}
				// Set also when t is the zero time: an explicit deadline
				// in the past is still a deadline.
				opts.NotAfter, opts.NotAfterSet = t, true
			}
			switch gate {
			case "":
			case "stdin":
				opts.Gate = stdinRenewalGate(cmd.InOrStdin(), cmd.ErrOrStderr())
			default:
				return &exitCodeError{code: exitSessionOther, msg: `kube-dc session: --renewal-gate takes "stdin"`}
			}
			// The result is written under the record's lock (Emit), and
			// must be written by its deadline.
			out := cmd.OutOrStdout()
			opts.Emit = func(s *credential.Session, until time.Time) error { return emitBounded(out, s, until) }
			provider, err := credential.NewProvider()
			if err != nil {
				return sessionFailure(err)
			}
			if _, err := provider.SessionToken(cmd.Context(), opts); err != nil {
				return sessionFailure(err)
			}
			return nil
		},
	}
	f.register(cmd)
	cmd.Flags().DurationVar(&minValid, "min-valid", credential.DefaultMinValid, "Renew when the access token expires within this (at most 5m)")
	cmd.Flags().BoolVar(&force, "force", false, "Renew even while the access token is valid, unless the stored sign-in is no longer --expect-revision")
	cmd.Flags().StringVar(&expectRevision, "expect-revision", "", "With --force: the revision the caller wants replaced")
	cmd.Flags().StringVar(&notAfter, "not-after", "", "RFC 3339 time after which nothing is renewed or handed out")
	cmd.Flags().StringVar(&gate, "renewal-gate", "", `"stdin": before each token request, ask on standard error and wait for "allow" on standard input`)
	return cmd
}

func sessionStatusCmd() *cobra.Command {
	var f sessionFlags
	cmd := &cobra.Command{
		Use:   "status",
		Short: "Print the stored sign-in's facts without its token; never renews",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			cmd.SilenceUsage = true
			opts, err := f.options(cmd)
			if err != nil {
				return err
			}
			provider, err := credential.NewProvider()
			if err != nil {
				return sessionFailure(err)
			}
			s, err := provider.SessionStatus(opts)
			if err != nil {
				return sessionFailure(err)
			}
			return printSession(cmd.OutOrStdout(), s)
		},
	}
	f.register(cmd)
	return cmd
}

func printSession(out io.Writer, s *credential.Session) error {
	data, err := json.Marshal(s)
	if err != nil {
		return &exitCodeError{code: exitSessionOther, msg: "kube-dc session: cannot encode the result"}
	}
	if _, err := fmt.Fprintf(out, "%s\n", data); err != nil {
		return &exitCodeError{code: exitSessionOther, msg: "kube-dc session: cannot write the result"}
	}
	return nil
}

// emitExit ends the process when a result could not be written by its
// deadline, and emitNow is the clock that decides it. Tests replace them.
var (
	emitExit = os.Exit
	emitNow  = time.Now
)

// emitBounded writes the result, which must be complete by until (the
// earlier of --not-after and the token's expiry). When it cannot be, because
// the deadline has passed, the write is still blocked then (standard output
// not read) or it completed late, the process ends at once with exit code 1
// and writes nothing more: the lock is released, and whatever part of the
// object the reader may have got comes with a failed exit, which it must not
// take as a token. Callers use the token only when kube-dc exits 0.
func emitBounded(out io.Writer, s *credential.Session, until time.Time) error {
	data, err := json.Marshal(s)
	if err != nil {
		return fmt.Errorf("cannot encode the result")
	}
	data = append(data, '\n')
	wait := time.Until(until)
	if wait <= 0 {
		// Nothing is written, not even a message: standard error may be
		// blocked as well, and the exit code says it all.
		emitExit(exitSessionOther)
		return fmt.Errorf("the deadline passed before the result could be written")
	}
	timer := time.NewTimer(wait)
	defer timer.Stop()
	done := make(chan error, 1)
	go func() {
		_, err := out.Write(data)
		done <- err
	}()
	select {
	case err := <-done:
		if !emitNow().Before(until) {
			// Written, but late: the exit code alone says it was not
			// delivered (nothing more is written).
			emitExit(exitSessionOther)
			return fmt.Errorf("the result was written after its deadline; it must not be used")
		}
		return err
	case <-timer.C:
		// Nothing more is written (standard error may be blocked too): the
		// exit code alone says that nothing was delivered.
		emitExit(exitSessionOther)
		return fmt.Errorf("the result could not be written before its deadline")
	}
}

// sessionFailure gives a session error its exit code. Its message names no
// token and quotes no token endpoint's answer (credential.SessionError).
func sessionFailure(err error) error {
	var coded *exitCodeError
	if errors.As(err, &coded) {
		return coded
	}
	var se *credential.SessionError
	if !errors.As(err, &se) {
		return &exitCodeError{code: exitSessionOther, msg: "kube-dc session: " + err.Error()}
	}
	code := exitSessionOther
	switch se.Kind {
	case credential.SessionNotSignedIn:
		code = exitSessionNotSignedIn
	case credential.SessionEnded:
		code = exitSessionEnded
	case credential.SessionRetryable:
		code = exitSessionRetryable
	case credential.SessionReplaced:
		code = exitSessionReplaced
	case credential.SessionPersistence:
		code = exitSessionPersistence
	case credential.SessionIncomplete:
		code = exitSessionIncomplete
	case credential.SessionWithdrawn:
		code = exitSessionWithdrawn
	case credential.SessionMismatch:
		code = exitSessionMismatch
	case credential.SessionDeadline:
		// Like a result that missed its deadline: exit 1 at once, writing
		// nothing, so a blocked standard error cannot keep the process.
		emitExit(exitSessionOther)
	}
	return &exitCodeError{code: code, msg: "kube-dc session: " + se.Error()}
}

// stdinRenewalGate asks for each renewal on errOut, as one line
// "kube-dc-renewal-gate: {json}", and waits for one line on in. Only the
// complete line "allow" (ended by a newline) lets the request start; anything
// else, the end of input, the end of ctx (--not-after) or no answer within
// renewalGateTimeout, counted from the question, refuses it. Writing the
// question counts against the same limit, so a blocked standard error cannot
// hold the record's lock either.
func stdinRenewalGate(in io.Reader, errOut io.Writer) credential.RenewalGate {
	asked := false
	return func(ctx context.Context, req credential.RenewalRequest) bool {
		if asked {
			return false // one request per run
		}
		asked = true
		data, err := json.Marshal(req)
		if err != nil {
			return false
		}
		answer := make(chan bool, 1)
		go func() {
			if _, err := fmt.Fprintf(errOut, "%s%s\n", renewalGatePrefix, data); err != nil {
				answer <- false
				return
			}
			line, err := bufio.NewReader(in).ReadString('\n')
			// No complete line (the end of input came first): no answer.
			answer <- err == nil && (line == "allow\n" || line == "allow\r\n")
		}()
		limit := time.Now().Add(renewalGateTimeout)
		timer := time.NewTimer(renewalGateTimeout)
		defer timer.Stop()
		select {
		case ok := <-answer:
			// An answer that arrives together with the limit counts only
			// if the limit has not passed.
			return ok && ctx.Err() == nil && time.Now().Before(limit)
		case <-ctx.Done():
			return false
		case <-timer.C:
			return false
		}
	}
}
