package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/spf13/cobra"

	"github.com/shalb/kube-dc/cli/internal/backend"
	"github.com/shalb/kube-dc/cli/internal/config"
	"github.com/shalb/kube-dc/cli/internal/k8sapi"
	"github.com/shalb/kube-dc/cli/internal/vpn/connect"
	"github.com/shalb/kube-dc/cli/internal/vpn/service"
	"github.com/shalb/kube-dc/cli/internal/vpn/tunnel"
	"github.com/shalb/kube-dc/cli/pkg/credential"
)

func vpnConnectCmd() *cobra.Command {
	var f sessionFlags
	var org, name string
	cmd := &cobra.Command{
		Use:   "connect [gateway]",
		Short: "Connect this computer to a VPN gateway until you stop it",
		Long: `Connects this computer to the Projects you may use through one of the
Organization's VPN gateways, and stays connected until you press Ctrl-C. Only
Project and Service addresses and Project names go through the VPN; the rest
of your network does not change. Being connected signs in to nothing.

The VPN service must be installed once: ` + tunnel.InstallCommand() + `.

Without a gateway name, the only gateway you can use is taken. The key is made
for this connection and is never written to disk.

With -o json each change is one JSON object on a line, and the connection ends
when standard input is closed. --server and --realm, as for kube-dc session,
name one stored sign-in instead of the current context.`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			cmd.SilenceUsage = true
			if f.output != "" && f.output != "json" {
				return errors.New("-o json is the only output format")
			}
			account, err := vpnAccountOf(cmd, f, org)
			var usage *vpnUsageError
			if errors.As(err, &usage) {
				return err
			}
			if err != nil {
				return vpnFailed(cmd, org+f.realm, f.output == "json", accountError(err))
			}
			c := &connect.Connector{
				API: account, Organization: account.organization, Device: vpnDeviceName(name),
				Dial: service.Dial, Resolve: resolveIP,
			}
			if len(args) == 1 {
				c.Gateway = args[0]
			}
			return runVPNConnect(cmd, c, account.server, f.output == "json")
		},
	}
	f.registerOptional(cmd)
	cmd.Flags().Lookup("expect-generation").Usage = "Refuse unless the stored sign-in is this login generation"
	cmd.Flags().StringVar(&org, "org", "", "Organization (default: current context's Organization)")
	cmd.Flags().StringVar(&name, "name", "", "A name for this device (default: this computer's host name)")
	return cmd
}

// vpnFolder is where a person's connection keeps its lock and its notes.
func vpnFolder() (string, error) {
	home, err := os.UserHomeDir()
	return filepath.Join(home, ".kube-dc", "vpn"), err
}

func runVPNConnect(cmd *cobra.Command, c *connect.Connector, server string, asJSON bool) error {
	path, err := vpnFolder()
	if err != nil {
		return err
	}
	out, errOut := newPatientWriter(cmd.OutOrStdout()), newPatientWriter(cmd.ErrOrStderr())
	defer errOut.finish()
	defer out.finish()
	folder, err := connect.OpenFolder(path, server, c.Organization)
	if err != nil {
		return vpnFailed(cmd, c.Organization, asJSON, err)
	}
	defer folder.Close()
	c.Leftover = folder
	report := vpnReporter(out, errOut, asJSON)
	c.Report = func(s connect.Status, setup connect.Setup) {
		folder.Note(s, setup)
		report(s)
	}

	// A reader that went away must not end this process before it has
	// revoked its device: with the signal asked for, writes fail instead.
	broken := make(chan os.Signal, 1)
	signal.Notify(broken, syscall.SIGPIPE)
	defer signal.Stop(broken)
	ctx, stop := vmSSHContext(cmd.Context())
	defer stop()
	if asJSON {
		var cancel context.CancelFunc
		ctx, cancel = context.WithCancel(ctx)
		defer cancel()
		go func() {
			defer cancel()
			_, _ = io.Copy(io.Discard, cmd.InOrStdin())
		}()
	}
	if err := c.Run(ctx); err != nil {
		if asJSON {
			// The last line says it.
			return &exitCodeError{code: 1}
		}
		return err
	}
	return nil
}

// patientWriter never makes its caller wait: a reader that stopped reading
// must not keep the VPN from ending. While nothing is read, the oldest lines
// go first; each line of a connection replaces the ones before it.
type patientWriter struct {
	lines chan []byte
	done  chan struct{}
}

const (
	patientLines = 64
	patientEnd   = 2 * time.Second
)

func newPatientWriter(w io.Writer) *patientWriter {
	p := &patientWriter{lines: make(chan []byte, patientLines), done: make(chan struct{})}
	go func() {
		defer close(p.done)
		for b := range p.lines {
			_, _ = w.Write(b)
		}
	}()
	return p
}

// Write is called by one goroutine.
func (p *patientWriter) Write(b []byte) (int, error) {
	line := slices.Clone(b)
	for {
		select {
		case p.lines <- line:
			return len(b), nil
		default:
		}
		select {
		case <-p.lines:
		default:
		}
	}
}

// finish gives the reader a moment to take the last lines.
func (p *patientWriter) finish() {
	close(p.lines)
	select {
	case <-p.done:
	case <-time.After(patientEnd):
	}
}

// vpnFailed is a failure before the connection starts, in the output's form.
func vpnFailed(cmd *cobra.Command, org string, asJSON bool, err error) error {
	if !asJSON {
		return err
	}
	var e *connect.Error
	if !errors.As(err, &e) {
		e = &connect.Error{Code: connect.CodeUnexpected, Message: err.Error()}
	}
	vpnReporter(cmd.OutOrStdout(), cmd.ErrOrStderr(), true)(connect.Status{
		APIVersion: connect.APIVersion, Kind: connect.Kind, State: connect.StateFailed, Organization: org, Error: e})
	return &exitCodeError{code: 1}
}

// vpnReporter writes each status: a JSON line for programs, a sentence for
// people.
func vpnReporter(out, errOut io.Writer, asJSON bool) func(connect.Status) {
	if asJSON {
		enc := json.NewEncoder(out)
		return func(s connect.Status) { _ = enc.Encode(s) }
	}
	last, gaps := "", ""
	return func(s connect.Status) {
		if s.State == connect.StateConnected {
			var b strings.Builder
			for _, l := range s.LeftOut {
				what := l.Route
				if l.Project != "" {
					what += " (Project " + l.Project + ")"
				}
				fmt.Fprintf(&b, "Not reachable from this network: %s, because of %s.\n", what, l.Network)
			}
			if !s.Names {
				b.WriteString("Project names do not work on this computer; use addresses.\n")
			}
			if now := b.String(); now != gaps {
				gaps = now
				defer fmt.Fprint(errOut, now)
			}
		}
		if s.State == last {
			return
		}
		last = s.State
		switch s.State {
		case connect.StateWaking:
			fmt.Fprintf(errOut, "The gateway %s is starting. This takes up to a few minutes.\n", s.Gateway)
		case connect.StateConnecting:
			fmt.Fprintf(errOut, "Connecting to %s…\n", s.Gateway)
		case connect.StateConnected:
			names := make([]string, 0, len(s.Projects))
			for _, p := range s.Projects {
				names = append(names, p.Name)
			}
			fmt.Fprintf(errOut, "Connected to %s. Projects: %s. Press Ctrl-C to disconnect.\n", s.Gateway, strings.Join(names, ", "))
		case connect.StateReconnecting:
			fmt.Fprintln(errOut, "Connection lost; connecting again…")
		case connect.StateDisconnected:
			fmt.Fprintln(errOut, "Disconnected.")
		}
	}
}

func resolveIP(ctx context.Context, host string) ([]netip.Addr, error) {
	return net.DefaultResolver.LookupNetIP(ctx, "ip", host)
}

func vpnDeviceName(name string) string {
	if name == "" {
		name, _ = os.Hostname()
	}
	return name[:min(len(name), 64)]
}

// vpnAccount is one sign-in and Organization, settled when the connection
// starts: switching the kubectl context later must not move it to another
// cloud. client and kube give a client with a token that is valid now.
type vpnAccount struct {
	server, organization string
	client               func(ctx context.Context) (*backend.Client, error)
	kube                 func(ctx context.Context) (*k8sapi.Client, error)
}

func (a vpnAccount) Gateways(ctx context.Context) ([]backend.VPNGateway, error) {
	c, err := a.client(ctx)
	if err != nil {
		return nil, err
	}
	return c.VPNGateways(ctx, a.organization)
}

func (a vpnAccount) Register(ctx context.Context, r backend.VPNRegisterRequest) (*backend.VPNRegistration, error) {
	c, err := a.client(ctx)
	if err != nil {
		return nil, err
	}
	return c.VPNRegister(ctx, a.organization, r)
}

func (a vpnAccount) Renew(ctx context.Context, id string) (*backend.VPNDevice, error) {
	c, err := a.client(ctx)
	if err != nil {
		return nil, err
	}
	return c.VPNRenew(ctx, a.organization, id)
}

func (a vpnAccount) Revoke(ctx context.Context, id string) error {
	c, err := a.client(ctx)
	if err != nil {
		return err
	}
	return c.VPNRevoke(ctx, a.organization, id)
}

// vpnUsageError is a wrong command line.
type vpnUsageError struct{ error }

// vpnAccountOf is the sign-in the flags name, or the current context's.
func vpnAccountOf(cmd *cobra.Command, f sessionFlags, org string) (vpnAccount, error) {
	// By their presence, not their value: a program that has lost a value
	// must not get the current context's cloud instead.
	set := cmd.Flags().Changed
	switch {
	case f.server != "" && f.realm != "":
		if org != "" {
			return vpnAccount{}, &vpnUsageError{errors.New("--org is for the current context; --realm names the Organization")}
		}
		return vpnSessionAccount(cmd, f)
	case set("server") || set("realm") || set("expect-generation") || set("ca-cert-sha256"):
		return vpnAccount{}, &vpnUsageError{errors.New("--server and --realm go together, and the other sign-in options need them")}
	}
	return vpnContextAccount(org)
}

func signInNeeded(err error) error {
	return &connect.Error{Code: connect.CodeSignIn, Message: err.Error()}
}

// signInRetryable: the sign-in could not be renewed now, such as without a
// network. It may be as good as ever.
func signInRetryable(err error) bool {
	var later *credential.RetryableError
	return errors.As(err, &later) || errors.Is(err, config.ErrSnapshotChanging)
}

// accountError is why there is no account to begin with.
func accountError(err error) error {
	if signInRetryable(err) {
		return &connect.Error{Code: connect.CodeUnreachable, Message: err.Error()}
	}
	return signInNeeded(err)
}

// vpnContextAccount is the current context's sign-in.
func vpnContextAccount(org string) (vpnAccount, error) {
	o, err := orgFromContextOrFlag(org)
	if err != nil {
		return vpnAccount{}, err
	}
	server := ""
	scope, err := resolveScopeWithCredentialLoad("", func(p *credential.Provider, s, realm string) (*config.Credentials, error) {
		server = s
		return p.LoadAndRefresh(s, realm)
	})
	if err != nil {
		// Which cloud and Organization were meant is known all the same.
		return vpnAccount{server: server, organization: o}, err
	}
	// The login it starts with is the only one it uses: another may be
	// another person's.
	generation, begun := "", false
	current := func(ctx context.Context) (*secretsScope, error) {
		p, err := credential.NewProvider()
		if err != nil {
			return nil, err
		}
		// It cannot be interrupted, and saves a renewed sign-in when it
		// gets one; only the waiting ends.
		type loaded struct {
			creds *config.Credentials
			err   error
		}
		got := make(chan loaded, 1)
		go func() {
			creds, err := p.LoadAndRefresh(scope.APIServer, scope.Realm)
			got <- loaded{creds, err}
		}()
		var creds *config.Credentials
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case l := <-got:
			creds, err = l.creds, l.err
		}
		if err != nil {
			if signInRetryable(err) {
				return nil, err
			}
			return nil, signInNeeded(err)
		}
		if begun && creds.Generation != generation {
			return nil, signInNeeded(errors.New("the stored sign-in was replaced by another login"))
		}
		generation, begun = creds.Generation, true
		now := *scope
		now.AccessToken = creds.AccessToken
		return &now, nil
	}
	return vpnAccount{server: scope.APIServer, organization: o, client: func(ctx context.Context) (*backend.Client, error) {
		now, err := current(ctx)
		if err != nil {
			return nil, err
		}
		c, err := newBackendClient(now)
		if err != nil {
			return nil, err
		}
		return c.RefuseRedirects(), nil
	}, kube: func(ctx context.Context) (*k8sapi.Client, error) {
		now, err := current(ctx)
		if err != nil {
			return nil, err
		}
		return now.k8s()
	}}, nil
}

// vpnSessionAccount is exactly one stored sign-in, for Kube-DC Desktop. Its
// rules are those of kube-dc session: the login generation it starts with is
// the only one it uses.
func vpnSessionAccount(cmd *cobra.Command, f sessionFlags) (vpnAccount, error) {
	scrubTrustOverrides()
	f.output = "json"
	opts, err := f.options(cmd)
	if err != nil {
		return vpnAccount{}, err
	}
	opts.MinValid = time.Minute
	current := func(ctx context.Context) (token, ca string, err error) {
		p, err := credential.NewProvider()
		if err != nil {
			return "", "", err
		}
		s, err := p.SessionToken(ctx, opts)
		if err != nil {
			var se *credential.SessionError
			if errors.As(err, &se) && se.Kind == credential.SessionRetryable {
				return "", "", err
			}
			return "", "", signInNeeded(err)
		}
		opts.ExpectGeneration = s.Generation
		if len(opts.ApprovedCA) > 0 {
			if ca, err = sessionCA(f.server, f.realm, s.Generation); err != nil {
				return "", "", err
			}
		}
		return s.AccessToken, ca, nil
	}
	return vpnAccount{server: f.server, organization: f.realm, client: func(ctx context.Context) (*backend.Client, error) {
		token, ca, err := current(ctx)
		if err != nil {
			return nil, err
		}
		c, err := backend.New(domainFromAPI(f.server), token, ca, false)
		if err != nil {
			return nil, err
		}
		return c.RefuseRedirects(), nil
	}, kube: func(ctx context.Context) (*k8sapi.Client, error) {
		token, ca, err := current(ctx)
		if err != nil {
			return nil, err
		}
		return k8sapi.New(f.server, token, ca, false)
	}}, nil
}

// sessionCA is the CA of the stored sign-in that SessionToken has just
// compared with the approved fingerprints.
func sessionCA(server, realm, generation string) (string, error) {
	m, err := config.NewCredentialsManager()
	if err != nil {
		return "", err
	}
	creds, err := m.Strict().LoadForRealm(server, realm)
	if err != nil {
		return "", err
	}
	if creds.Generation != generation {
		return "", signInNeeded(errors.New("the stored sign-in was replaced by another login"))
	}
	return creds.CACert, nil
}
