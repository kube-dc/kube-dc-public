package main

import (
	"context"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/shalb/kube-dc/cli/internal/backend"
)

// vpnCmd is `kube-dc vpn`: VPN access to Projects through the Organization's
// gateways. connect does it here, with the service of vpn_service.go;
// profile is for the stock WireGuard and OpenVPN clients.
func vpnCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "vpn",
		Short: "Reach Project services from this computer through the Organization's VPN",
		Long: `VPN access connects this computer to the Projects you may use in an
Organization, through a gateway the Organization admin runs.

On Linux and Windows, kube-dc vpn connect connects directly. Elsewhere,
download a profile and import it into the stock WireGuard or OpenVPN app.

The private key is made on this computer; the platform never has it.`,
	}
	cmd.AddCommand(vpnConnectCmd())
	cmd.AddCommand(vpnCheckCmd())
	cmd.AddCommand(vpnServiceCmd())
	cmd.AddCommand(vpnGatewaysCmd())
	cmd.AddCommand(vpnProfileCmd())
	cmd.AddCommand(vpnDevicesCmd())
	cmd.AddCommand(vpnRevokeCmd())
	cmd.AddCommand(vpnStatusCmd())
	return cmd
}

// vpnClient is replaced in tests.
var vpnClient = func() (*backend.Client, error) {
	cli, _, err := withBackend()
	return cli, err
}

func vpnGatewaysCmd() *cobra.Command {
	var f sessionFlags
	var org string
	cmd := &cobra.Command{
		Use:   "gateways",
		Short: "List the VPN gateways you can use and the Projects each reaches",
		Long: `Lists the VPN gateways you can use and the Projects each reaches.

--server and --realm, as for kube-dc session, name one stored sign-in instead
of the current context.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			out, err := parseOutput(f.output)
			if err != nil {
				return err
			}
			// Standard output is for the list: programs read it.
			cmd.SilenceUsage = true
			gws, err := vpnGateways(cmd, f, org)
			if err != nil {
				return err
			}
			gws = backend.UsableVPNGateways(gws)
			if out != outTable {
				return printSerialized(out, gws)
			}
			printVPNGateways(cmd.OutOrStdout(), gws)
			return nil
		},
	}
	f.registerOptional(cmd)
	cmd.Flags().Lookup("expect-generation").Usage = "Refuse unless the stored sign-in is this login generation"
	o := cmd.Flags().Lookup("output")
	o.Usage, o.DefValue = "table|json|yaml", "table"
	f.output = "table"
	cmd.Flags().StringVar(&org, "org", "", "Organization (default: current context's Organization)")
	return cmd
}

// vpnGateways lists the gateways for the sign-in the flags name, or for the
// current context's.
func vpnGateways(cmd *cobra.Command, f sessionFlags, org string) ([]backend.VPNGateway, error) {
	ctx, cancel := ctxWithTimeout()
	defer cancel()
	if slices.ContainsFunc([]string{"server", "realm", "expect-generation", "ca-cert-sha256"}, cmd.Flags().Changed) {
		account, err := vpnAccountOf(cmd, f, org)
		if err != nil {
			return nil, err
		}
		return account.Gateways(ctx)
	}
	o, err := orgFromContextOrFlag(org)
	if err != nil {
		return nil, err
	}
	cli, err := vpnClient()
	if err != nil {
		return nil, err
	}
	return cli.VPNGateways(ctx, o)
}

func printVPNGateways(w io.Writer, gws []backend.VPNGateway) {
	if len(gws) == 0 {
		fmt.Fprintln(w, "No VPN gateway reaches a Project you can use.")
		return
	}
	fmt.Fprintf(w, "%-20s  %-20s  %-9s  %-8s  %-24s  %s\n", "NAME", "ENGINES", "STATE", "DEVICES", "ADDRESS", "PROJECTS")
	for _, g := range gws {
		fmt.Fprintf(w, "%-20s  %-20s  %-9s  %-8s  %-24s  %s\n",
			truncCLI(g.Name, 20), strings.Join(g.Engines, ","), dash(g.Phase),
			vpnCount(g.Devices), truncCLI(vpnAddress(g.Endpoint), 24), vpnProjects(g))
	}
}

func vpnCount(c backend.VPNCount) string {
	if c.Limit > 0 {
		return fmt.Sprintf("%d/%d", c.Current, c.Limit)
	}
	return fmt.Sprint(c.Current)
}

func vpnAddress(e *backend.VPNEndpoint) string {
	if e == nil || e.Host == "" {
		return "-"
	}
	ports := make([]string, 0, len(e.Ports))
	for _, p := range e.Ports {
		// OpenVPN may listen on the same port over UDP and TCP.
		if p.Transport != "" {
			ports = append(ports, fmt.Sprintf("%d/%s", p.Port, p.Transport))
		} else {
			ports = append(ports, fmt.Sprint(p.Port))
		}
	}
	if len(ports) == 0 {
		return e.Host
	}
	return e.Host + ":" + strings.Join(ports, ",")
}

func vpnProjects(g backend.VPNGateway) string {
	if !g.ReachKnown {
		return "(cannot be checked now)"
	}
	if len(g.Projects) == 0 {
		return "-"
	}
	names := make([]string, 0, len(g.Projects))
	for _, p := range g.Projects {
		names = append(names, p.Name)
	}
	return strings.Join(names, ",")
}

func dash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

func vpnProfileCmd() *cobra.Command {
	var org, engine, name, subject, file, dns string
	cmd := &cobra.Command{
		Use:   "profile <gateway>",
		Short: "Download a profile for the stock WireGuard or OpenVPN app",
		Long: `Registers this computer with the gateway and writes a profile file for
the stock WireGuard or OpenVPN app. The key is made here and written only
into the file (mode 0600). Keep the file private and delete it once
imported. The gateway enforces current Project grants. Replace a WireGuard
profile if it lacks routes for a newly attached Project network.

On macOS, a WireGuard profile keeps system DNS by default. Use Project IP
addresses or select --dns vpn for Service names. With VPN DNS on a Mac,
websites can stop resolving if the tunnel cannot connect.

Organization admins can issue a profile for another person with --for
<user ID>; that person's access decides what the profile reaches.`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			o, err := orgFromContextOrFlag(org)
			if err != nil {
				return err
			}
			cli, err := vpnClient()
			if err != nil {
				return err
			}
			ctx, cancel := ctxWithTimeout()
			defer cancel()
			res, err := vpnDownloadProfile(ctx, cli, o, vpnProfileRequest{
				Gateway: args[0], Engine: engine, Name: name, Subject: subject, File: file, DNS: dns,
			})
			if err != nil {
				return err
			}
			w := cmd.OutOrStdout()
			if res.Path == "-" {
				_, err := io.WriteString(w, res.Content)
				return err
			}
			fmt.Fprintf(cmd.ErrOrStderr(), "Wrote %s (device %s, %s, expires %s).\n", res.Path, res.Device.ID, res.Device.Engine, res.Device.ExpiresAt)
			if len(res.Projects) > 0 {
				fmt.Fprintf(cmd.ErrOrStderr(), "Reaches now: %s.\n", strings.Join(res.Projects, ", "))
			}
			app := "WireGuard"
			if res.Device.Engine == "openvpn" {
				app = "OpenVPN"
			} else if res.SystemDNS {
				fmt.Fprintln(cmd.ErrOrStderr(), "Device DNS is unchanged. Use Project IP addresses.")
			}
			fmt.Fprintf(cmd.ErrOrStderr(), "Import it into the %s app, then delete the file.\n", app)
			return nil
		},
	}
	cmd.Flags().StringVar(&org, "org", "", "Organization (default: current context's Organization)")
	cmd.Flags().StringVar(&engine, "engine", "", "wireguard or openvpn (default: WireGuard when the gateway offers it)")
	cmd.Flags().StringVar(&dns, "dns", "auto", "WireGuard DNS mode: system, vpn, or auto (system on macOS, vpn elsewhere and for --for)")
	cmd.Flags().StringVar(&name, "name", "", "A name for this device, such as Work laptop (default: this computer's host name)")
	cmd.Flags().StringVar(&subject, "for", "", "Organization admins: the user ID of the person the profile is for")
	cmd.Flags().StringVarP(&file, "file", "f", "", "File to write (default: the name the gateway proposes, in this directory); - writes to standard output")
	return cmd
}

type vpnProfileRequest struct {
	Gateway, Engine, Name, Subject, File string
	DNS                                  string
}

type vpnProfileResult struct {
	SystemDNS bool
	Device    backend.VPNDevice
	Projects  []string
	Path      string
	Content   string // set only when Path is "-"
}

// vpnKey is the device's key pair in the forms the API and the profile take.
type vpnKey struct {
	public  string // WireGuard public key, or a PEM certificate request
	private string // what replaces the profile's placeholder
}

func newWireGuardKey() (vpnKey, error) {
	k, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		return vpnKey{}, err
	}
	return vpnKey{
		public:  base64.StdEncoding.EncodeToString(k.PublicKey().Bytes()),
		private: base64.StdEncoding.EncodeToString(k.Bytes()),
	}, nil
}

// newOpenVPNKey makes a P-256 key and a certificate request signed by it.
// The Organization's CA takes the certificate's name from the device, not
// from the request.
func newOpenVPNKey() (vpnKey, error) {
	k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return vpnKey{}, err
	}
	csr, err := x509.CreateCertificateRequest(rand.Reader, &x509.CertificateRequest{Subject: pkix.Name{CommonName: "device"}}, k)
	if err != nil {
		return vpnKey{}, err
	}
	der, err := x509.MarshalPKCS8PrivateKey(k)
	if err != nil {
		return vpnKey{}, err
	}
	return vpnKey{
		public:  string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE REQUEST", Bytes: csr})),
		private: strings.TrimSpace(string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}))),
	}, nil
}

func vpnUseSystemDNS(req vpnProfileRequest, engine, goos string) (bool, error) {
	switch req.DNS {
	case "", "auto":
		// The recipient of an admin-issued profile may have a different OS.
		return engine == "wireguard" && goos == "darwin" && req.Subject == "", nil
	case "system", "vpn":
		if engine != "wireguard" {
			return false, errors.New("--dns system and --dns vpn apply only to WireGuard")
		}
		return req.DNS == "system", nil
	default:
		return false, errors.New("--dns must be auto, system or vpn")
	}
}

// WireGuard on macOS sends even unrelated DNS queries to the gateway before
// the handshake. Omit only the DNS setting, leaving all routes intact.
func vpnKeepSystemDNS(content string) string {
	var out strings.Builder
	for line := range strings.SplitAfterSeq(content, "\n") {
		if key, _, ok := strings.Cut(line, "="); ok && strings.EqualFold(strings.TrimSpace(key), "DNS") {
			continue
		}
		out.WriteString(line)
	}
	return out.String()
}

func vpnDownloadProfile(ctx context.Context, cli *backend.Client, org string, req vpnProfileRequest) (*vpnProfileResult, error) {
	engine := req.Engine
	if engine == "" {
		gws, err := cli.VPNGateways(ctx, org)
		if err != nil {
			return nil, err
		}
		if req.Subject == "" {
			gws = backend.UsableVPNGateways(gws)
		}
		i := slices.IndexFunc(gws, func(g backend.VPNGateway) bool { return g.Name == req.Gateway })
		if i < 0 && req.Subject != "" {
			return nil, fmt.Errorf("the Organization has no VPN gateway %q", req.Gateway)
		}
		if i < 0 {
			return nil, fmt.Errorf("no VPN gateway %q reaches a Project you can use; see kube-dc vpn gateways", req.Gateway)
		}
		switch {
		case slices.Contains(gws[i].Engines, "wireguard"):
			engine = "wireguard"
		case slices.Contains(gws[i].Engines, "openvpn"):
			engine = "openvpn"
		default:
			return nil, fmt.Errorf("gateway %q offers no engine this command knows", req.Gateway)
		}
	}
	systemDNS, err := vpnUseSystemDNS(req, engine, runtime.GOOS)
	if err != nil {
		return nil, err
	}
	var key vpnKey
	switch engine {
	case "wireguard":
		key, err = newWireGuardKey()
	case "openvpn":
		key, err = newOpenVPNKey()
	default:
		return nil, fmt.Errorf("--engine must be wireguard or openvpn, not %q", engine)
	}
	if err != nil {
		return nil, fmt.Errorf("make the device key: %w", err)
	}
	name := req.Name
	if name == "" {
		name, _ = os.Hostname()
	}
	if len(name) > 64 {
		name = name[:64]
	}
	body := backend.VPNRegisterRequest{Gateway: req.Gateway, Engine: engine, Kind: "profile", Name: name, Subject: req.Subject}
	if engine == "wireguard" {
		body.WireGuardPublicKey = key.public
	} else {
		body.CertificateRequest = key.public
	}
	// Refuse a file that exists before registering, so a refusal does not
	// leave a device behind.
	path := req.File
	if path != "" && path != "-" {
		if _, err := os.Lstat(path); err == nil {
			return nil, fmt.Errorf("%s exists; choose another --file", path)
		}
	}
	reg, err := cli.VPNRegister(ctx, org, body)
	if err != nil {
		return nil, err
	}
	content, err := vpnFillProfile(reg.Profile, key.private)
	if err != nil {
		return nil, vpnUndo(cli, org, reg.Device.ID, err)
	}
	if systemDNS {
		content = vpnKeepSystemDNS(content)
	}
	res := &vpnProfileResult{Device: reg.Device, SystemDNS: systemDNS}
	for _, p := range reg.Connection.Projects {
		res.Projects = append(res.Projects, p.Name)
	}
	if path == "-" {
		res.Path, res.Content = "-", content
		return res, nil
	}
	if path == "" {
		path, err = vpnProfileFileName(reg.Profile.FileName, engine)
		if err != nil {
			return nil, vpnUndo(cli, org, reg.Device.ID, err)
		}
	}
	if err := writeNewPrivateFile(path, []byte(content)); err != nil {
		return nil, vpnUndo(cli, org, reg.Device.ID, err)
	}
	res.Path = path
	return res, nil
}

// vpnFillProfile puts the private key where the profile's placeholder is.
func vpnFillProfile(p *backend.VPNProfile, private string) (string, error) {
	if p == nil || p.Content == "" || p.PrivateKeyPlaceholder == "" {
		return "", errors.New("the gateway returned no profile")
	}
	if n := strings.Count(p.Content, p.PrivateKeyPlaceholder); n != 1 {
		return "", fmt.Errorf("the profile has %d places for the private key, not one", n)
	}
	return strings.Replace(p.Content, p.PrivateKeyPlaceholder, private, 1), nil
}

// vpnProfileFileName keeps the proposed name only as a plain file name.
func vpnProfileFileName(proposed, engine string) (string, error) {
	ext := ".conf"
	if engine == "openvpn" {
		ext = ".ovpn"
	}
	name := filepath.Base(proposed)
	if name != proposed || name == "." || name == ".." || strings.ContainsAny(name, `/\:`) || strings.HasPrefix(name, ".") || !strings.HasSuffix(name, ext) {
		return "", fmt.Errorf("the gateway proposed an unusable file name %q; pass --file", proposed)
	}
	return name, nil
}

// writeNewPrivateFile writes data to a file that must not exist, mode 0600.
func writeNewPrivateFile(path string, data []byte) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		_ = os.Remove(path)
		return err
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(path)
		return err
	}
	return nil
}

// vpnUndo revokes a device whose profile could not be written, so it does
// not count against the person's limit.
func vpnUndo(cli *backend.Client, org, id string, cause error) error {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := cli.VPNRevoke(ctx, org, id); err != nil {
		return fmt.Errorf("%w (device %s was registered and could not be revoked: %v; revoke it with kube-dc vpn revoke %s)", cause, id, err, id)
	}
	return fmt.Errorf("%w (the device was revoked)", cause)
}

func vpnDevicesCmd() *cobra.Command {
	var org, output, gateway string
	var all bool
	cmd := &cobra.Command{
		Use:   "devices",
		Short: "List your VPN devices and profiles",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			out, err := parseOutput(output)
			if err != nil {
				return err
			}
			o, err := orgFromContextOrFlag(org)
			if err != nil {
				return err
			}
			cli, err := vpnClient()
			if err != nil {
				return err
			}
			ctx, cancel := ctxWithTimeout()
			defer cancel()
			devs, err := cli.VPNDevices(ctx, o, all, gateway)
			if err != nil {
				return err
			}
			if out != outTable {
				return printSerialized(out, devs)
			}
			printVPNDevices(cmd.OutOrStdout(), devs, all)
			return nil
		},
	}
	cmd.Flags().StringVar(&org, "org", "", "Organization (default: current context's Organization)")
	cmd.Flags().StringVarP(&output, "output", "o", "table", "table|json|yaml")
	cmd.Flags().StringVar(&gateway, "gateway", "", "Only devices of this gateway")
	cmd.Flags().BoolVar(&all, "all", false, "Organization admins: every device of the Organization")
	return cmd
}

func printVPNDevices(w io.Writer, devs []backend.VPNDevice, withOwner bool) {
	if len(devs) == 0 {
		fmt.Fprintln(w, "No VPN devices.")
		return
	}
	if withOwner {
		fmt.Fprintf(w, "%-24s  %-36s  ", "ID", "OWNER")
	} else {
		fmt.Fprintf(w, "%-24s  ", "ID")
	}
	fmt.Fprintf(w, "%-20s  %-16s  %-9s  %-7s  %-15s  %-26s  %s\n", "NAME", "GATEWAY", "ENGINE", "KIND", "ADDRESS", "STATE", "EXPIRES")
	for _, d := range devs {
		if withOwner {
			fmt.Fprintf(w, "%-24s  %-36s  ", truncCLI(d.ID, 24), truncCLI(d.Owner, 36))
		} else {
			fmt.Fprintf(w, "%-24s  ", truncCLI(d.ID, 24))
		}
		state := dash(d.Phase)
		// An Active device with a reason is past a limit and not served.
		if d.Reason != "" && d.Reason != d.Phase {
			state += " (" + d.Reason + ")"
		}
		fmt.Fprintf(w, "%-20s  %-16s  %-9s  %-7s  %-15s  %-26s  %s\n",
			truncCLI(dash(d.Name), 20), truncCLI(d.Gateway, 16), d.Engine, d.Kind, d.TunnelAddress, state, d.ExpiresAt)
	}
}

func vpnRevokeCmd() *cobra.Command {
	var org string
	cmd := &cobra.Command{
		Use:   "revoke <device ID>",
		Short: "Revoke a VPN device or profile: its connection ends and it cannot connect again",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			o, err := orgFromContextOrFlag(org)
			if err != nil {
				return err
			}
			cli, err := vpnClient()
			if err != nil {
				return err
			}
			ctx, cancel := ctxWithTimeout()
			defer cancel()
			if err := cli.VPNRevoke(ctx, o, args[0]); err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "Revoked %s.\n", args[0])
			return nil
		},
	}
	cmd.Flags().StringVar(&org, "org", "", "Organization (default: current context's Organization)")
	return cmd
}

// vpnStatusEntry is one gateway with the caller's devices on it.
type vpnStatusEntry struct {
	Gateway backend.VPNGateway  `json:"gateway" yaml:"gateway"`
	Devices []backend.VPNDevice `json:"devices" yaml:"devices"`
}

func vpnStatusCmd() *cobra.Command {
	var org, output string
	cmd := &cobra.Command{
		Use:   "status",
		Short: "Show what you can reach through VPN and when your devices last connected",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			out, err := parseOutput(output)
			if err != nil {
				return err
			}
			o, err := orgFromContextOrFlag(org)
			if err != nil {
				return err
			}
			cli, err := vpnClient()
			if err != nil {
				return err
			}
			ctx, cancel := ctxWithTimeout()
			defer cancel()
			st, err := vpnStatus(ctx, cli, o)
			if err != nil {
				return err
			}
			if out != outTable {
				return printSerialized(out, st)
			}
			printVPNStatus(cmd.OutOrStdout(), st)
			return nil
		},
	}
	cmd.Flags().StringVar(&org, "org", "", "Organization (default: current context's Organization)")
	cmd.Flags().StringVarP(&output, "output", "o", "table", "table|json|yaml")
	return cmd
}

func vpnStatus(ctx context.Context, cli *backend.Client, org string) ([]vpnStatusEntry, error) {
	gws, err := cli.VPNGateways(ctx, org)
	if err != nil {
		return nil, err
	}
	devs, err := cli.VPNDevices(ctx, org, false, "")
	if err != nil {
		return nil, err
	}
	usable := backend.UsableVPNGateways(gws)
	out := make([]vpnStatusEntry, 0, len(gws))
	for _, g := range gws {
		e := vpnStatusEntry{Gateway: g, Devices: []backend.VPNDevice{}}
		for _, d := range devs {
			if d.Gateway == g.Name && d.Phase == "Active" {
				e.Devices = append(e.Devices, d)
			}
		}
		// A gateway that reaches none of your Projects is shown only while
		// you still hold an active device on it.
		if len(e.Devices) > 0 || slices.ContainsFunc(usable, func(u backend.VPNGateway) bool { return u.Name == g.Name }) {
			out = append(out, e)
		}
	}
	return out, nil
}

func printVPNStatus(w io.Writer, st []vpnStatusEntry) {
	if len(st) == 0 {
		fmt.Fprintln(w, "No VPN gateway reaches a Project you can use.")
		return
	}
	for i, e := range st {
		if i > 0 {
			fmt.Fprintln(w)
		}
		g := e.Gateway
		fmt.Fprintf(w, "Gateway %s (%s, %s)\n", g.Name, strings.Join(g.Engines, ", "), dash(g.Phase))
		fmt.Fprintf(w, "  Address:  %s\n", vpnAddress(g.Endpoint))
		if !g.ReachKnown {
			fmt.Fprintln(w, "  Projects: cannot be checked now")
		} else if len(g.Projects) == 0 {
			fmt.Fprintln(w, "  Projects: none")
		} else {
			fmt.Fprintln(w, "  Projects:")
			for _, p := range g.Projects {
				fmt.Fprintf(w, "    %-24s  %-18s  %s\n", truncCLI(p.Name, 24), p.CIDR, p.DNSZone)
			}
		}
		if len(e.Devices) == 0 {
			fmt.Fprintln(w, "  Devices:  none; kube-dc vpn profile "+g.Name+" makes one")
			continue
		}
		fmt.Fprintln(w, "  Devices:")
		for _, d := range e.Devices {
			last := "never connected"
			if d.LastHandshake != "" {
				last = "last connected " + d.LastHandshake
			}
			fmt.Fprintf(w, "    %-24s  %-20s  %-9s  %-15s  %s, expires %s\n", truncCLI(d.ID, 24), truncCLI(dash(d.Name), 20), d.Engine, d.TunnelAddress, last, d.ExpiresAt)
		}
	}
}
