package check

import (
	"context"
	"encoding/json"
	"errors"
	"net/netip"
	"strings"
	"testing"

	"github.com/shalb/kube-dc/cli/internal/backend"
	"github.com/shalb/kube-dc/cli/internal/vpn/connect"
	"github.com/shalb/kube-dc/cli/internal/vpn/tunnel"
)

type world struct {
	*Checker
	installed bool
	version   int
	refused   error
	gateways  []backend.VPNGateway
	cloud     error
	running   *connect.Running
	here      tunnel.Networks
	silent    error
	names     error
	renewal   error
	way       map[string]string // address: interface; else the VPN's
	leaves    int               // the VPN goes off after so many looks
}

func gateway(name, phase string) backend.VPNGateway {
	return backend.VPNGateway{Name: name, Engines: []string{"wireguard"}, Phase: phase, ReachKnown: true,
		Projects: []backend.VPNProject{{Name: "dev", CIDR: "10.0.10.0/24"}}}
}

// working is a connection without a problem.
func working() *world {
	w := &world{installed: true, version: tunnel.Version, gateways: []backend.VPNGateway{gateway("main", "Ready")}}
	w.running = &connect.Running{Server: "https://a",
		Status: connect.Status{State: connect.StateConnected, Organization: "acme", Gateway: "main", Interface: "vpn0", Projects: w.gateways[0].Projects},
		Setup: connect.Setup{Gateway: netip.MustParseAddr("172.29.0.1"), Zones: []string{"acme-dev.svc.cluster.local"},
			Routes: []netip.Prefix{netip.MustParsePrefix("172.29.0.1/32"), netip.MustParsePrefix("10.0.10.0/24"), netip.MustParsePrefix("10.96.0.0/12")}}}
	w.Checker = &Checker{Server: "https://a", Organization: "acme",
		Service:  func(context.Context) (bool, int, error) { return w.installed, w.version, w.refused },
		Gateways: func(context.Context) ([]backend.VPNGateway, error) { return w.gateways, w.cloud },
		Token:    func() error { return w.renewal },
		WayTo: func(a netip.Addr) (string, error) {
			if way := w.way[a.String()]; way != "" {
				return way, nil
			}
			return "vpn0", nil
		},
		Running: func() (*connect.Running, error) {
			if w.leaves--; w.leaves == 0 {
				w.running = nil
			}
			return w.running, nil
		},
		Networks: func(context.Context, string) (tunnel.Networks, error) { return w.here, nil },
		Ask:      func(context.Context, string, netip.Addr, string) error { return w.silent },
		Names:    func(context.Context, string, netip.Addr, []string) error { return w.names },
	}
	return w
}

func network(prefix, link string) []tunnel.Network {
	return []tunnel.Network{{Prefix: netip.MustParsePrefix(prefix), Interface: link}}
}

func TestReport(t *testing.T) {
	off := func(w *world) { w.running = nil }
	for name, tc := range map[string]struct {
		change  func(*world)
		problem string // "line code", or empty
		skipped int
		says    string
	}{
		"all is well":           {func(*world) {}, "", 0, "through the gateway main"},
		"the VPN is off":        {off, "", 3, "The VPN is off."},
		"no service":            {func(w *world) { off(w); w.installed = false }, "service ServiceMissing", 3, tunnel.InstallCommand()},
		"another version":       {func(w *world) { off(w); w.version = 9 }, "service VersionMismatch", 3, "version 9"},
		"not at this computer":  {func(w *world) { off(w); w.refused = &tunnel.Error{Code: tunnel.CodeForbidden, Message: "Not you."} }, "service Forbidden", 3, "Not you."},
		"the service is broken": {func(w *world) { off(w); w.refused = errors.New("EOF") }, "service ServiceMissing", 3, "does not answer: EOF."},
		"signed out": {func(w *world) {
			off(w)
			w.SignIn, w.Organization = &connect.Error{Code: connect.CodeSignIn, Message: "not logged in"}, ""
		}, "signIn SignInNeeded", 6, "not logged in."},
		"signed out while on": {func(w *world) {
			w.SignIn, w.Organization = &connect.Error{Code: connect.CodeSignIn, Message: "not logged in"}, ""
		}, "signIn SignInNeeded", 1, "through the gateway main"},
		"the cloud says 401": {func(w *world) { off(w); w.cloud = &backend.VPNError{Status: 401} }, "signIn SignInNeeded", 6, "no valid sign-in"},
		"no internet":        {func(w *world) { off(w); w.cloud = errors.New("dial tcp: no route") }, "signIn Unreachable", 6, "internet connection"},
		"not a member":       {func(w *world) { off(w); w.cloud = &backend.VPNError{Status: 403, Code: "NotAMember", Message: "No."} }, "gateway NotAMember", 5, "The cloud refuses: No."},
		"refused by address": {func(w *world) {
			off(w)
			w.cloud = &backend.VPNError{Status: 403, Code: "Blocked", Message: "Not from 192.168.7.4:443, fd42::1 or [2001:db8::7]."}
		}, "gateway Blocked", 5, "Not from (an address), (an address) or [(an address)]."},
		"no gateway":          {func(w *world) { off(w); w.gateways = nil }, "gateway NoGateway", 5, "has no VPN gateway."},
		"no Project":          {func(w *world) { off(w); w.gateways[0].Projects = nil }, "gateway NoGateway", 5, "no Project you can use"},
		"another name":        {func(w *world) { off(w); w.Gateway = "lab" }, "gateway NoGateway", 5, `"lab"`},
		"two gateways":        {func(w *world) { off(w); w.gateways = append(w.gateways, gateway("lab", "Ready")) }, "", 6, "main, lab"},
		"two, one is on":      {func(w *world) { w.gateways = append(w.gateways, gateway("lab", "Ready")) }, "", 0, "The gateway main is ready"},
		"another one is on":   {func(w *world) { w.gateways = append(w.gateways, gateway("lab", "Ready")); w.Gateway = "lab" }, "", 3, "not the one checked"},
		"another cloud is on": {func(w *world) { w.Server = "https://b" }, "", 3, "not the one checked"},
		"OpenVPN only":        {func(w *world) { off(w); w.gateways[0].Engines = []string{"openvpn"} }, "gateway EngineNotSupported", 5, "vpn profile main"},
		"asleep":              {func(w *world) { off(w); w.gateways[0].Phase = "Sleeping" }, "", 3, "starts when you connect"},
		"starting":            {func(w *world) { off(w); w.gateways[0].Phase = "Pending" }, "gateway GatewayStarting", 3, "(Pending)"},
		"lost":                {func(w *world) { w.running.Status.State = connect.StateReconnecting }, "connection NoAnswer", 2, "may block UDP"},
		"signed out, another one is on": {func(w *world) {
			w.SignIn, w.Server, w.Organization = &connect.Error{Code: connect.CodeSignIn, Message: "not logged in"}, "", "other"
		}, "signIn SignInNeeded", 6, "not the one checked"},
		"no renewal now":              {func(w *world) { off(w); w.renewal = errors.New("lookup x on 192.168.7.1:53: no such host") }, "signIn Unreachable", 6, "the connection to it fails"},
		"a strange answer":            {func(w *world) { off(w); w.cloud = &backend.APIError{Status: 502, Raw: "192.168.7.9"} }, "signIn Unreachable", 6, "status 502"},
		"no such system":              {func(w *world) { off(w); w.Unsupported = true }, "service SystemNotSupported", 5, "kube-dc vpn profile"},
		"connecting":                  {func(w *world) { w.running.Status.State = connect.StateConnecting }, "", 3, "being turned on"},
		"turned off during the names": {func(w *world) { w.leaves, w.names = 3, errors.New("timeout") }, "", 2, "went off during this check"},
		"turned off meanwhile":        {func(w *world) { w.leaves = 2 }, "", 2, "went off during this check"},
		"a table of its own":          {func(w *world) { w.way = map[string]string{"10.0.10.1": "corp"} }, "otherConnections OtherConnection", 0, "Project dev (10.0.10.0/24): goes to corp"},
		"just begun":                  {func(w *world) { w.running.Status.State = connect.StateWaking }, "", 3, "being turned on"},
		"silent":                      {func(w *world) { w.silent = context.DeadlineExceeded }, "gatewayAnswers NoAnswer", 1, "172.29.0.1"},
		"no names here": {func(w *world) {
			w.names = &NamesError{Code: CodeNamesUnavailable, Message: "No.", Help: "Use addresses."}
		}, "names NamesNotSupported", 0, "Use addresses."},
		"names fail":                           {func(w *world) { w.names = errors.New("timeout") }, "names UnexpectedAnswer", 0, "timeout"},
		"the local network":                    {func(w *world) { w.here.Local = network("10.0.0.0/16", "wlan0") }, "addresses AddressClash", 0, "Project dev (10.0.10.0/24): 10.0.0.0/16 on wlan0"},
		"the same, off":                        {func(w *world) { off(w); w.here.Local = network("10.0.10.0/24", "wlan0") }, "addresses AddressClash", 3, "Project dev"},
		"a part of a Project":                  {func(w *world) { w.here.Local = network("10.0.10.128/25", "wlan0") }, "addresses AddressClash", 0, "a part of Project dev"},
		"a small network in the Service range": {func(w *world) { w.here.Local = network("10.100.1.0/24", "wlan0") }, "", 0, "No network this computer is on"},
		"a company VPN":                        {func(w *world) { w.here.Other = network("10.0.10.0/24", "tun0") }, "otherConnections OtherConnection", 0, "10.0.10.0/24 on tun0"},
		"a part of one":                        {func(w *world) { w.here.Other = network("10.96.0.0/16", "tun0") }, "otherConnections OtherConnection", 0, "a part of 10.96.0.0/12: 10.96.0.0/16 on tun0"},
		"a wider company VPN":                  {func(w *world) { w.here.Other = network("10.0.0.0/8", "tun0") }, "", 0, "No other connection"},
		"an unrelated network":                 {func(w *world) { w.here.Local = network("192.168.7.0/24", "wlan0") }, "", 0, "is ready"},
	} {
		t.Run(name, func(t *testing.T) {
			w := working()
			tc.change(w)
			r := w.Run(t.Context())
			var problems []string
			skipped := 0
			for _, l := range r.Checks {
				if l.Message == "" || l.Result != OK && l.Help == "" {
					t.Errorf("says too little: %+v", l)
				}
				switch l.Result {
				case Problem:
					problems = append(problems, l.ID+" "+l.Code)
				case Skipped:
					skipped++
				}
			}
			b, _ := json.Marshal(r)
			if strings.Join(problems, ", ") != tc.problem || skipped != tc.skipped || r.OK != (tc.problem == "") || len(r.Checks) != 8 {
				t.Errorf("problems %q, %d skipped: %s", problems, skipped, b)
			}
			var all strings.Builder
			for _, l := range r.Checks {
				all.WriteString(l.Message + l.Help + "\n")
			}
			if !strings.Contains(all.String(), tc.says) {
				t.Errorf("does not say %q:\n%s", tc.says, all.String())
			}
			if strings.Contains(all.String(), "192.168.7") {
				t.Error("tells of a network that does not clash")
			}
		})
	}
}
