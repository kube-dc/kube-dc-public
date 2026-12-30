package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/spf13/cobra"
	"k8s.io/apimachinery/pkg/util/validation"

	"github.com/shalb/kube-dc/cli/internal/backend"
	"github.com/shalb/kube-dc/cli/internal/forward"
	"github.com/shalb/kube-dc/cli/internal/jwt"
	"github.com/shalb/kube-dc/cli/internal/k8sapi"
	"github.com/shalb/kube-dc/cli/internal/vpn/connect"
)

var (
	coreServices    = k8sapi.Resource{GroupVersion: "v1", Plural: "services", Kind: "Service"}
	virtualMachines = k8sapi.Resource{GroupVersion: "kubevirt.io/v1", Plural: "virtualmachines", Kind: "VirtualMachine"}
)

func tunnelCmd() *cobra.Command {
	var f sessionFlags
	cmd := &cobra.Command{
		Use:   "tunnel <project>/svc/<name> [<local port>:]<port>... | <project>/vm/<name> [<local port>:]<port>...",
		Short: "Open ports of a Service or virtual machine on this computer",
		Long: `Opens TCP ports of Services and virtual machines in your Projects on this
computer, until you press Ctrl-C. Nothing has to be public and no VPN is
needed: the connections go through the console with your own sign-in and
rights.

A port is <local port>:<port>, or one number for both. The local ports are
open on 127.0.0.1 only; every program of this computer can use them.

With -o json each change is one JSON object on a line, and the command ends
when standard input is closed. --server and --realm, as for kube-dc session,
name one stored sign-in instead of the current context.`,
		Example: `  # The database pg-1 of the Project web on 127.0.0.1:5432
  kube-dc tunnel web/svc/pg-1 5432

  # Several at once
  kube-dc tunnel web/svc/pg-1 5432 web/vm/build 8080:80 2222:22

  # SSH without a local port
  ssh -o ProxyCommand="kube-dc tunnel stdio web/vm/build 22" alice@build`,
		Args: cobra.MinimumNArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			forwards, err := parseForwards(args)
			if err != nil {
				return err
			}
			if f.output != "" && f.output != "json" {
				return errors.New("-o json is the only output format")
			}
			cmd.SilenceUsage = true
			return runTunnel(cmd, f, forwards)
		},
	}
	f.registerOptional(cmd)
	cmd.AddCommand(tunnelStdioCmd(), tunnelListCmd())
	return cmd
}

func tunnelStdioCmd() *cobra.Command {
	var f sessionFlags
	cmd := &cobra.Command{
		Use:   "stdio <project>/svc/<name> <port> | <project>/vm/<name> <port>",
		Short: "Connect standard input and output to one port",
		Long: `Connects standard input and output to one TCP port of a Service or virtual
machine, for programs that start their connection with a command, such as
OpenSSH with ProxyCommand. No local port is opened.`,
		Example: `  ssh -o ProxyCommand="kube-dc tunnel stdio web/vm/build 22" alice@build`,
		Args:    cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			t, err := parseTarget(args[0])
			if err != nil {
				return err
			}
			if t.Port, err = parsePort(args[1]); err != nil {
				return err
			}
			if cmd.Flags().Changed("output") {
				return errors.New("tunnel stdio has no output format: standard output is the connection")
			}
			cmd.SilenceUsage = true
			account, err := vpnAccountOf(cmd, f, "")
			if err != nil {
				return err
			}
			ctx, stop := vmSSHContext(cmd.Context())
			defer stop()
			forwards := []forward.Forward{t}
			if err := findTargets(ctx, account, forwards); err != nil {
				return err
			}
			err = newForwarder(account).Pipe(ctx, forwards[0], cmd.InOrStdin(), closer(cmd.OutOrStdout()))
			if err == nil && ctx.Err() != nil {
				// Stopped: the answer may not be whole. Without a word, as ssh
				// stops its ProxyCommand each time.
				return &exitCodeError{code: 1}
			}
			return err
		},
	}
	f.registerOptional(cmd)
	_ = cmd.Flags().MarkHidden("output")
	return cmd
}

// tunnelTargets is what `tunnel list -o json` prints.
type tunnelTargets struct {
	APIVersion   string `json:"apiVersion"`
	Kind         string `json:"kind"`
	Organization string `json:"organization"`
	// Available says whether this cloud has access tunnels.
	Available bool           `json:"available"`
	Projects  []string       `json:"projects"`
	Project   string         `json:"project,omitempty"`
	Targets   []tunnelTarget `json:"targets,omitzero"`
	Error     *forward.Error `json:"error,omitempty"`
}

type tunnelTarget struct {
	Kind string `json:"kind"` // service or vm
	Name string `json:"name"`
	// Ports are a Service's TCP ports. A virtual machine does not say which
	// it has.
	Ports []tunnelPort `json:"ports,omitempty"`
}

type tunnelPort struct {
	Port int    `json:"port"`
	Name string `json:"name,omitempty"`
}

func tunnelListCmd() *cobra.Command {
	var f sessionFlags
	cmd := &cobra.Command{
		Use:   "list [project]",
		Short: "List your Projects, or what a tunnel can reach in one",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if f.output != "" && f.output != "json" {
				return errors.New("-o json is the only output format")
			}
			project := ""
			if len(args) == 1 {
				if project = args[0]; len(validation.IsDNS1123Label(project)) != 0 {
					return fmt.Errorf("%q is not the name of a Project", project)
				}
			}
			cmd.SilenceUsage = true
			account, err := vpnAccountOf(cmd, f, "")
			var usage *vpnUsageError
			if errors.As(err, &usage) {
				return err
			}
			list := tunnelTargets{APIVersion: forward.APIVersion, Kind: "TunnelTargets", Organization: account.organization, Projects: []string{}, Project: project}
			if err != nil {
				err = tunnelError(accountError(err))
			} else {
				ctx, cancel := context.WithTimeout(cmd.Context(), 30*time.Second)
				defer cancel()
				err = list.read(ctx, account)
			}
			if f.output == "json" {
				if err != nil {
					list.Error = &forward.Error{Code: connect.CodeUnexpected, Message: err.Error()}
					errors.As(err, &list.Error)
				}
				if e := json.NewEncoder(cmd.OutOrStdout()).Encode(list); e != nil {
					return e
				}
				if err != nil {
					return &exitCodeError{code: 1}
				}
				return nil
			}
			if err != nil {
				return err
			}
			if !list.Available {
				fmt.Fprintln(cmd.ErrOrStderr(), "This cloud has no access tunnel yet.")
			}
			list.print(cmd.OutOrStdout())
			return nil
		},
	}
	f.registerOptional(cmd)
	return cmd
}

func (l *tunnelTargets) read(ctx context.Context, account vpnAccount) error {
	kube, err := tunnelKube(ctx, account)
	if err != nil {
		return err
	}
	api, err := account.client(ctx)
	if err != nil {
		return tunnelError(err)
	}
	if l.Available, err = api.TunnelsOffered(ctx); err != nil {
		return cannotReach(err)
	}
	claims, err := jwt.ParseToken(kube.AccessToken)
	if err != nil {
		return err
	}
	for _, namespace := range claims.Namespaces {
		if project, ok := strings.CutPrefix(namespace, account.organization+"-"); ok && project != "" {
			l.Projects = append(l.Projects, project)
		}
	}
	slices.Sort(l.Projects)
	if l.Project == "" {
		return nil
	}
	at := &forward.Forward{Project: l.Project, Kind: "service"}
	namespace := account.organization + "-" + l.Project
	services, err := kube.List(ctx, coreServices, namespace)
	if err != nil {
		return targetError(at, err)
	}
	l.Targets = []tunnelTarget{}
	for _, each := range services.Items {
		// Kube-OVN makes a headless "slr-<rule>" Service for each load balancer rule,
		// also for those of a person's own Services. Nobody means that one.
		if strings.HasPrefix(each.Metadata.Name, "slr-") && each.Spec["clusterIP"] == "None" {
			continue
		}
		if ports := tcpPorts(each.Spec); len(ports) > 0 && each.Spec["type"] != "ExternalName" {
			l.Targets = append(l.Targets, tunnelTarget{Kind: "service", Name: each.Metadata.Name, Ports: ports})
		}
	}
	at.Kind = "vm"
	machines, err := kube.List(ctx, virtualMachines, namespace)
	var said *k8sapi.APIError
	if errors.As(err, &said) && (said.Status == http.StatusForbidden || said.Status == http.StatusNotFound) {
		return nil // an installation without machines, or a role without them
	}
	if err != nil {
		return targetError(at, err)
	}
	for _, each := range machines.Items {
		l.Targets = append(l.Targets, tunnelTarget{Kind: "vm", Name: each.Metadata.Name})
	}
	return nil
}

func (l *tunnelTargets) print(out io.Writer) {
	if l.Project == "" {
		for _, project := range l.Projects {
			fmt.Fprintln(out, project)
		}
		return
	}
	w := tabwriter.NewWriter(out, 0, 0, 3, ' ', 0)
	defer func() { _ = w.Flush() }()
	fmt.Fprintln(w, "TARGET\tPORTS")
	for _, each := range l.Targets {
		t := forward.Forward{Project: l.Project, Kind: each.Kind, Name: each.Name}
		ports := "any"
		if each.Kind == "service" {
			var all []string
			for _, p := range each.Ports {
				all = append(all, strconv.Itoa(p.Port))
			}
			ports = strings.Join(all, " ")
		}
		fmt.Fprintf(w, "%s\t%s\n", &t, ports)
	}
}

// closer is w with a Close: the end of the target's answer is the end of
// standard output.
func closer(w io.Writer) io.WriteCloser {
	if c, ok := w.(io.WriteCloser); ok {
		return c
	}
	return nopCloser{w}
}

type nopCloser struct{ io.Writer }

func (nopCloser) Close() error { return nil }

func newForwarder(account vpnAccount) *forward.Forwarder {
	return &forward.Forwarder{Organization: account.organization, Client: func(ctx context.Context) (*backend.Client, error) {
		c, err := account.client(ctx)
		if err != nil {
			return nil, tunnelError(err)
		}
		return c, nil
	}}
}

func runTunnel(cmd *cobra.Command, f sessionFlags, forwards []forward.Forward) error {
	asJSON := f.output == "json"
	out, errOut := newPatientWriter(cmd.OutOrStdout()), newPatientWriter(cmd.ErrOrStderr())
	defer errOut.finish()
	defer out.finish()
	report := tunnelReporter(out, errOut, asJSON)
	fail := func(org string, err error) error {
		if !asJSON {
			return err
		}
		var said *forward.Error
		if !errors.As(err, &said) {
			said = &forward.Error{Code: connect.CodeUnexpected, Message: err.Error()}
		}
		report(forward.Status{APIVersion: forward.APIVersion, Kind: forward.Kind, State: forward.StateFailed,
			Organization: org, Forwards: forwards, Error: said})
		return &exitCodeError{code: 1}
	}

	account, err := vpnAccountOf(cmd, f, "")
	var usage *vpnUsageError
	if errors.As(err, &usage) {
		return err
	}
	if err != nil {
		return fail(cmp.Or(account.organization, f.realm), tunnelError(accountError(err)))
	}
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
	if err := findTargets(ctx, account, forwards); err != nil {
		if ctx.Err() != nil {
			report(forward.Status{APIVersion: forward.APIVersion, Kind: forward.Kind, State: forward.StateEnded,
				Organization: account.organization, Forwards: forwards})
			return nil
		}
		return fail(account.organization, err)
	}
	forwarder := newForwarder(account)
	forwarder.Report = report
	if err := forwarder.Run(ctx, forwards); err != nil {
		if asJSON {
			// The last line says it.
			return &exitCodeError{code: 1}
		}
		return err
	}
	return nil
}

// tunnelError is a failure of the account in the tunnel's form.
func tunnelError(err error) error {
	var said *connect.Error
	if errors.As(err, &said) {
		return &forward.Error{Code: said.Code, Message: said.Message}
	}
	return err
}

// parseForwards reads targets, each followed by its ports.
func parseForwards(args []string) ([]forward.Forward, error) {
	var forwards []forward.Forward
	var target forward.Forward
	ports := 0
	local := map[int]bool{}
	for _, arg := range args {
		if strings.Contains(arg, "/") {
			if target.Name != "" && ports == 0 {
				return nil, fmt.Errorf("%s needs a port", &target)
			}
			var err error
			if target, err = parseTarget(arg); err != nil {
				return nil, err
			}
			ports = 0
			continue
		}
		if target.Name == "" {
			return nil, fmt.Errorf("name the target before its port: <project>/svc/<name> or <project>/vm/<name>")
		}
		here, there, two := strings.Cut(arg, ":")
		if !two {
			there = here
		}
		t := target
		var err error
		if t.Local, err = parsePort(here); err != nil {
			return nil, err
		}
		if t.Port, err = parsePort(there); err != nil {
			return nil, err
		}
		if local[t.Local] {
			return nil, fmt.Errorf("port %d of this computer is named twice", t.Local)
		}
		local[t.Local] = true
		forwards = append(forwards, t)
		ports++
	}
	if ports == 0 {
		return nil, fmt.Errorf("%s needs a port", &target)
	}
	return forwards, nil
}

func parseTarget(arg string) (forward.Forward, error) {
	parts := strings.Split(arg, "/")
	if len(parts) == 3 && len(validation.IsDNS1123Label(parts[0])) == 0 && len(validation.IsDNS1123Subdomain(parts[2])) == 0 {
		t := forward.Forward{Project: parts[0], Name: parts[2]}
		switch parts[1] {
		case "svc", "service":
			t.Kind = "service"
			return t, nil
		case "vm":
			t.Kind = "vm"
			return t, nil
		}
	}
	return forward.Forward{}, fmt.Errorf("%q is not a target: use <project>/svc/<name> or <project>/vm/<name>", arg)
}

func parsePort(s string) (int, error) {
	n, err := strconv.Atoi(s)
	if err != nil || n < 1 || n > 65535 {
		return 0, fmt.Errorf("%q is not a port: use a number from 1 to 65535, or <local port>:<port>", s)
	}
	return n, nil
}

// findTargets reads each target with the person's own rights, for its UID and
// to say at once what is wrong with a name or a port.
func findTargets(ctx context.Context, account vpnAccount, forwards []forward.Forward) error {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	kube, err := tunnelKube(ctx, account)
	if err != nil {
		return err
	}
	found := map[string]*k8sapi.Object{}
	for i := range forwards {
		t := &forwards[i]
		t.Namespace = account.organization + "-" + t.Project
		resource := coreServices
		if t.Kind == "vm" {
			resource = virtualMachines
		}
		object := found[t.String()]
		if object == nil {
			if object, err = kube.Get(ctx, resource, t.Namespace, t.Name); err != nil {
				return targetError(t, err)
			}
			found[t.String()] = object
		}
		t.UID = object.Metadata.UID
		if t.Kind == "service" {
			if err := servicePort(t, object.Spec); err != nil {
				return err
			}
		}
	}
	return nil
}

func tunnelKube(ctx context.Context, account vpnAccount) (*k8sapi.Client, error) {
	kube, err := account.kube(ctx)
	var said *connect.Error
	if errors.As(err, &said) {
		return nil, tunnelError(said)
	}
	if err != nil {
		return nil, cannotReach(err)
	}
	return kube, nil
}

func cannotReach(err error) error {
	return &forward.Error{Code: forward.CodeUnreachable, Message: fmt.Sprintf("The cloud cannot be reached: %v", err)}
}

func targetError(t *forward.Forward, err error) error {
	var said *k8sapi.APIError
	if !errors.As(err, &said) {
		return cannotReach(err)
	}
	switch said.Status {
	case http.StatusNotFound:
		return &forward.Error{Code: "not-found", Message: fmt.Sprintf("%s does not exist.", t)}
	case http.StatusForbidden:
		// What a Project that does not exist answers as well.
		return &forward.Error{Code: "forbidden", Message: fmt.Sprintf("You have no access to %s, or there is no such Project.", t)}
	case http.StatusUnauthorized:
		return &forward.Error{Code: forward.CodeSignIn, Message: "The cloud does not accept the stored sign-in; sign in again."}
	}
	return &forward.Error{Code: forward.CodeUnreachable, Message: said.Error()}
}

// servicePort checks that the Service has the port. The backend checks it
// again for each connection.
func servicePort(t *forward.Forward, spec map[string]any) error {
	if spec["type"] == "ExternalName" {
		return &forward.Error{Code: "external", Message: fmt.Sprintf("%s stands for a name outside the Project; a tunnel cannot lead there.", t)}
	}
	var has []string
	for _, p := range tcpPorts(spec) {
		if p.Port == t.Port {
			return nil
		}
		has = append(has, strconv.Itoa(p.Port))
	}
	if len(has) == 0 {
		return &forward.Error{Code: "no-port", Message: fmt.Sprintf("%s has no TCP port.", t)}
	}
	return &forward.Error{Code: "no-port", Message: fmt.Sprintf("%s has no TCP port %d; it has %s.", t, t.Port, strings.Join(has, ", "))}
}

func tcpPorts(spec map[string]any) []tunnelPort {
	var found []tunnelPort
	ports, _ := spec["ports"].([]any)
	for _, p := range ports {
		port, _ := p.(map[string]any)
		number, _ := port["port"].(float64)
		name, _ := port["name"].(string)
		if protocol, _ := port["protocol"].(string); number > 0 && (protocol == "" || protocol == "TCP") {
			found = append(found, tunnelPort{Port: int(number), Name: name})
		}
	}
	return found
}

// tunnelReporter writes each status: a JSON line for programs, sentences for
// people.
func tunnelReporter(out, errOut io.Writer, asJSON bool) func(forward.Status) {
	if asJSON {
		enc := json.NewEncoder(out)
		return func(s forward.Status) { _ = enc.Encode(s) }
	}
	begun := false
	said := map[string]string{} // by address, the last problem
	return func(s forward.Status) {
		if s.State != forward.StateListening {
			return
		}
		for i := range s.Forwards {
			f := &s.Forwards[i]
			if !begun {
				fmt.Fprintf(errOut, "%s is port %d of %s.\n", f.Address, f.Port, f)
			}
			problem := ""
			if f.Error != nil {
				problem = f.Error.Message
			}
			if problem != said[f.Address] && problem != "" {
				fmt.Fprintf(errOut, "%s: %s\n", f.Address, problem)
			}
			said[f.Address] = problem
		}
		if !begun {
			begun = true
			fmt.Fprintln(errOut, "Press Ctrl-C to end.")
		}
	}
}
