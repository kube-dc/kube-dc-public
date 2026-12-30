// Package check is `kube-dc vpn check`: one report that says what of the VPN
// works on this computer and what is in the way. It needs no administrator
// rights and changes nothing.
//
// A report can be sent to support: it has no key, no token, and of the
// person's other networks only those that clash.
package check

import (
	"cmp"
	"context"
	"crypto/x509"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"slices"
	"strings"
	"time"

	"github.com/shalb/kube-dc/cli/internal/backend"
	"github.com/shalb/kube-dc/cli/internal/vpn/connect"
	"github.com/shalb/kube-dc/cli/internal/vpn/tunnel"
)

// Results of a Line.
const (
	OK      = "ok"
	Problem = "problem"
	// Skipped: it cannot be said now; Help says what has to come first.
	Skipped = "skipped"
)

// The lines, in this order. Each is in every report.
const (
	LineService    = "service"
	LineSignIn     = "signIn"
	LineGateway    = "gateway"
	LineConnection = "connection"
	LineAnswer     = "gatewayAnswers"
	LineNames      = "names"
	LineAddresses  = "addresses"
	LineOther      = "otherConnections"
)

// Line is one thing that was looked at.
type Line struct {
	ID     string `json:"id"`
	Result string `json:"result"`
	// Code names the problem for programs.
	Code    string `json:"code,omitempty"`
	Message string `json:"message"`
	// Help is what to do.
	Help string `json:"help,omitempty"`
}

// Report is the JSON output.
type Report struct {
	APIVersion   string `json:"apiVersion"`
	Kind         string `json:"kind"`
	Organization string `json:"organization,omitempty"`
	Gateway      string `json:"gateway,omitempty"`
	// Connected: the VPN is on for this Organization and gateway.
	Connected bool `json:"connected"`
	// OK: no line is a problem.
	OK     bool   `json:"ok"`
	Checks []Line `json:"checks"`
}

// Kind of a Report.
const Kind = "VPNCheck"

// Codes besides those of a connection (package connect) and of the service.
const (
	CodeWaking           = "GatewayStarting"
	CodeNamesUnavailable = "NamesNotSupported"
	CodeNamesTaken       = "NamesTaken"
	CodeNamesLost        = "NamesLost"
	CodeAddressClash     = "AddressClash"
	CodeOtherConnection  = "OtherConnection"
	CodeSystem           = "SystemNotSupported"
)

// NamesError is why Project names do not come through the VPN.
type NamesError struct{ Code, Message, Help string }

func (e *NamesError) Error() string { return e.Message }

// Checker has what a report looks at.
type Checker struct {
	// Unsupported: this system has no VPN service yet.
	Unsupported bool
	// Service asks the VPN service; a refusal is a *tunnel.Error.
	Service func(ctx context.Context) (installed bool, version int, err error)
	// Server and Organization are of the sign-in, and Gateways asks with it.
	// They are empty when nothing says which one is meant. SignIn is why
	// there is none, or nil.
	Server, Organization string
	// Token gets the sign-in ready, renewing it when needed. It has limits of
	// its own and none from here: a renewal cut short can end the old
	// sign-in and lose the new one.
	Token    func() error
	SignIn   error
	Gateways func(ctx context.Context) ([]backend.VPNGateway, error)
	// Gateway is the one asked about, or empty.
	Gateway string
	// Running is this person's connection, or nil.
	Running func() (*connect.Running, error)
	// Networks are those of this computer without the interface except.
	Networks func(ctx context.Context, except string) (tunnel.Networks, error)
	// WayTo is the interface an address is reached through.
	WayTo func(netip.Addr) (string, error)
	// Ask puts a name to a name server through the interface link. No
	// error: it answered, whatever it said.
	Ask func(ctx context.Context, link string, server netip.Addr, name string) error
	// Names says whether the computer's own resolver asks the VPN for the
	// zones: nil or a *NamesError.
	Names func(ctx context.Context, link string, server netip.Addr, zones []string) error
}

// Each step has its own time: one that hangs must not use up the others'.
const stepTime = 10 * time.Second

func step(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(ctx, stepTime)
}

func ok(id, format string, args ...any) Line {
	return Line{ID: id, Result: OK, Message: fmt.Sprintf(format, args...)}
}

func skipped(id, message, help string) Line {
	return Line{ID: id, Result: Skipped, Message: message, Help: help}
}

func problem(id, code, help, format string, args ...any) Line {
	return Line{ID: id, Result: Problem, Code: code, Message: fmt.Sprintf(format, args...), Help: help}
}

var helpInstall = "Install the VPN service: " + tunnel.InstallCommand()

const (
	helpSignIn  = "Sign in again."
	helpOn      = "Turn the VPN on first."
	helpProfile = "Use kube-dc vpn profile with the WireGuard or OpenVPN app."
)

// Run makes the report. It always has every line.
func (c *Checker) Run(ctx context.Context) Report {
	r := Report{APIVersion: connect.APIVersion, Kind: Kind, Organization: c.Organization}
	running, runningErr := c.Running()
	on := running
	same := func(have, asked string) bool { return asked == "" || have == asked }
	if on != nil && same(on.Server, c.Server) && same(on.Status.Organization, c.Organization) {
		if c.Gateway == "" {
			c.Gateway = on.Status.Gateway
		}
		if c.Gateway != on.Status.Gateway {
			on = nil
		}
	} else {
		on = nil
	}
	service := c.service(ctx)
	signIn, gateway, gw := c.cloud(ctx)
	if gw != nil {
		r.Gateway = gw.Name
	} else {
		r.Gateway = c.Gateway
	}
	connection := c.connection(running, on, runningErr)
	r.Connected = connection.Result == OK
	r.Checks = append(r.Checks, service, signIn, gateway, connection)
	r.Checks = append(r.Checks, c.inside(ctx, on, r.Connected)...)
	r.Checks = append(r.Checks, c.around(ctx, on, gw)...)
	r.OK = !slices.ContainsFunc(r.Checks, func(l Line) bool { return l.Result == Problem })
	return r
}

func (c *Checker) service(ctx context.Context) Line {
	if c.Unsupported {
		return problem(LineService, CodeSystem, helpProfile, "This kube-dc cannot connect this system to a VPN itself yet.")
	}
	ctx, cancel := step(ctx)
	defer cancel()
	installed, version, err := c.Service(ctx)
	var refused *tunnel.Error
	switch {
	case !installed:
		return problem(LineService, connect.CodeServiceMissing, helpInstall, "The VPN service is not installed on this computer.")
	case errors.As(err, &refused) && refused.Code == tunnel.CodeForbidden:
		return problem(LineService, refused.Code, "Sign in at this computer's own screen, not from another one.", "%s", refused.Message)
	case errors.As(err, &refused):
		return problem(LineService, refused.Code, helpInstall, "%s", refused.Message)
	case err != nil:
		return problem(LineService, connect.CodeServiceMissing, helpInstall, "The VPN service does not answer: %v.", err)
	case version != tunnel.Version:
		return problem(LineService, tunnel.CodeVersion, helpInstall, "The VPN service speaks version %d and this kube-dc version %d.", version, tunnel.Version)
	}
	return ok(LineService, "The VPN service is installed and fits this kube-dc (version %d).", version)
}

// cloud looks at the sign-in and the gateway, which is nil unless it can be
// used.
func (c *Checker) cloud(ctx context.Context) (signIn, gateway Line, gw *backend.VPNGateway) {
	err := c.SignIn
	var all []backend.VPNGateway
	if err == nil {
		err = c.Token()
	}
	if err == nil {
		ctx, cancel := step(ctx)
		defer cancel()
		all, err = c.Gateways(ctx)
	}
	later := skipped(LineGateway, "The gateways are not known without the cloud.", "Solve the sign-in first.")
	var final *connect.Error
	var api *backend.VPNError
	switch {
	case errors.As(err, &final) && final.Code == connect.CodeSignIn, errors.As(err, &api) && api.Status == 401:
		return problem(LineSignIn, connect.CodeSignIn, helpSignIn, "There is no valid sign-in: %s.", noAddress(trim(err))), later, nil
	case errors.As(err, &api):
		signIn = ok(LineSignIn, "You are signed in to %s.", c.Organization)
		code := api.Code
		if code == "" {
			code = connect.CodeUnexpected
		}
		return signIn, problem(LineGateway, code, "Ask an administrator of the Organization.", "The cloud refuses: %s.", noAddress(strings.TrimRight(api.Message, ". \n"))), nil
	case err != nil:
		return problem(LineSignIn, connect.CodeUnreachable, "Check this computer's internet connection.", "The cloud cannot be asked: %s.", why(err)), later, nil
	}
	signIn = ok(LineSignIn, "You are signed in to %s.", c.Organization)

	usable := backend.UsableVPNGateways(all)
	if c.Gateway == "" && len(usable) == 1 {
		c.Gateway = usable[0].Name
	}
	named := func(g backend.VPNGateway) bool { return g.Name == c.Gateway }
	switch i := slices.IndexFunc(all, named); {
	case len(all) == 0:
		gateway = problem(LineGateway, connect.CodeNoGateway, "An administrator of the Organization can make one.", "%s has no VPN gateway.", c.Organization)
	case len(usable) == 0, c.Gateway != "" && i >= 0 && !slices.ContainsFunc(usable, named):
		gateway = problem(LineGateway, connect.CodeNoGateway, "Ask an administrator of the Organization for access to a Project the gateway serves.", "The VPN of %s reaches no Project you can use.", c.Organization)
	case c.Gateway == "":
		var names []string
		for _, g := range usable {
			names = append(names, g.Name)
		}
		gateway = skipped(LineGateway, fmt.Sprintf("%s has %d gateways you can use: %s.", c.Organization, len(usable), strings.Join(names, ", ")), "Name one to check it.")
	case i < 0:
		gateway = problem(LineGateway, connect.CodeNoGateway, "kube-dc vpn gateways lists those there are.", "%s has no VPN gateway %q.", c.Organization, c.Gateway)
	case !slices.Contains(all[i].Engines, "wireguard"):
		gateway = problem(LineGateway, connect.CodeEngine, "Use kube-dc vpn profile "+c.Gateway, "The gateway %s offers no WireGuard, which this kube-dc needs.", c.Gateway)
	default:
		gw = &all[i]
		gateway = ready(gw)
	}
	return signIn, gateway, gw
}

func ready(g *backend.VPNGateway) Line {
	var names []string
	for _, p := range g.Projects {
		names = append(names, p.Name)
	}
	reaches := "It reaches " + strings.Join(names, ", ") + "."
	if !g.ReachKnown {
		reaches = "What it reaches for you cannot be told now."
	}
	switch g.Phase {
	case "Ready":
		return ok(LineGateway, "The gateway %s is ready. %s", g.Name, reaches)
	case "Sleeping":
		return ok(LineGateway, "The gateway %s sleeps and starts when you connect. %s", g.Name, reaches)
	}
	return problem(LineGateway, CodeWaking, "Wait a few minutes. If it stays so, tell an administrator of the Organization.", "The gateway %s is not ready (%s).", g.Name, cmp.Or(g.Phase, "no state yet"))
}

func (c *Checker) connection(running, on *connect.Running, err error) Line {
	switch {
	case err != nil:
		return problem(LineConnection, connect.CodeUnexpected, "Turn the VPN off and on.", "The state of the VPN on this computer cannot be read: %v.", trim(err))
	case running == nil:
		return skipped(LineConnection, "The VPN is off.", helpOn)
	case on == nil:
		return skipped(LineConnection, fmt.Sprintf("The VPN is on for the gateway %s of %s, which is not the one checked.", running.Status.Gateway, running.Status.Organization), "Turn it off and turn this one on.")
	}
	switch on.Status.State {
	case connect.StateConnected:
		return ok(LineConnection, "The VPN is on, through the gateway %s.", on.Status.Gateway)
	case connect.StateReconnecting:
		return problem(LineConnection, connect.CodeNoAnswer, "Try another network: this one may block UDP.", "The VPN is on, but the gateway %s no longer answers.", on.Status.Gateway)
	}
	return skipped(LineConnection, "The VPN is being turned on.", "Wait until it is on and check again.")
}

// inside looks through the tunnel.
func (c *Checker) inside(ctx context.Context, on *connect.Running, connected bool) []Line {
	if !connected {
		return []Line{
			skipped(LineAnswer, "Whether the gateway answers is seen only with the VPN on.", helpOn),
			skipped(LineNames, "Whether Project names work is seen only with the VPN on.", helpOn),
		}
	}
	// It can have ended since the report began.
	off := func() []Line {
		if now, err := c.Running(); err == nil && now != nil && now.Status.State == connect.StateConnected {
			return nil
		}
		const changed = "The VPN went off during this check."
		return []Line{skipped(LineAnswer, changed, "Check again."), skipped(LineNames, changed, "Check again.")}
	}
	if lines := off(); lines != nil {
		return lines
	}
	zone := "svc.cluster.local"
	if len(on.Setup.Zones) > 0 {
		zone = on.Setup.Zones[0]
	}
	asking, cancel := step(ctx)
	defer cancel()
	if err := c.Ask(asking, on.Status.Interface, on.Setup.Gateway, "kube-dc-vpn-check."+zone); err != nil {
		if lines := off(); lines != nil {
			return lines
		}
		return []Line{
			problem(LineAnswer, connect.CodeNoAnswer, "Wait a minute, or turn the VPN off and on. If it stays so, this network may block UDP.", "The gateway does not answer at %s, its address in the VPN.", on.Setup.Gateway),
			skipped(LineNames, "Project names need a gateway that answers.", "Solve that first."),
		}
	}
	answer := ok(LineAnswer, "The gateway answers at %s, its address in the VPN.", on.Setup.Gateway)
	if len(on.Setup.Zones) == 0 {
		return []Line{answer, skipped(LineNames, "This gateway has no names for you.", "Use addresses.")}
	}
	naming, stop := step(ctx)
	defer stop()
	err := c.Names(naming, on.Status.Interface, on.Setup.Gateway, on.Setup.Zones)
	if lines := off(); err != nil && lines != nil {
		return lines
	}
	var reason *NamesError
	switch {
	case err == nil:
		return []Line{answer, ok(LineNames, "Names under %s are asked through the VPN.", zone)}
	case errors.As(err, &reason):
		return []Line{answer, problem(LineNames, reason.Code, reason.Help, "%s", reason.Message)}
	}
	return []Line{answer, problem(LineNames, connect.CodeUnexpected, "Use addresses.", "Whether Project names work cannot be told: %v.", trim(err))}
}

// around looks for other networks with the VPN's addresses. With the VPN off
// it knows those of the Projects only.
func (c *Checker) around(ctx context.Context, on *connect.Running, gw *backend.VPNGateway) []Line {
	project := map[string]string{}
	var routes []netip.Prefix
	if gw != nil {
		for _, p := range gw.Projects {
			if r, err := netip.ParsePrefix(p.CIDR); err == nil {
				project[r.Masked().String()] = p.Name
				routes = append(routes, r.Masked())
			}
		}
	}
	link := ""
	if on != nil && len(on.Setup.Routes) > 0 {
		link, routes = on.Status.Interface, on.Setup.Routes
		for _, p := range on.Status.Projects {
			project[p.CIDR] = p.Name
		}
	}
	if c.Unsupported {
		const unknown = "This kube-dc cannot look at the networks of this system yet."
		return []Line{skipped(LineAddresses, unknown, helpProfile), skipped(LineOther, unknown, helpProfile)}
	}
	if len(routes) == 0 {
		return []Line{
			skipped(LineAddresses, "The VPN's addresses are not known without a gateway.", "Solve that first."),
			skipped(LineOther, "The VPN's addresses are not known without a gateway.", "Solve that first."),
		}
	}
	ctx, cancel := step(ctx)
	defer cancel()
	here, err := c.Networks(ctx, link)
	if err != nil {
		cannot := problem(LineAddresses, connect.CodeUnexpected, "Check again.", "This computer's networks cannot be read: %v.", trim(err))
		other := cannot
		other.ID = LineOther
		return []Line{cannot, other}
	}
	what := func(r netip.Prefix) string {
		if name := project[r.String()]; name != "" {
			return fmt.Sprintf("Project %s (%s)", name, r)
		}
		return r.String()
	}
	var local, other []string
	use, left := tunnel.Select(routes, here)
	if on != nil && on.Status.State == connect.StateConnected {
		// The list of routes does not say everything: a VPN can have a
		// table of its own.
		for _, r := range use {
			at := r.Addr()
			if r.Bits() < 31 {
				at = at.Next()
			}
			in := func(n tunnel.Network) bool { return n.Prefix.Bits() > r.Bits() && n.Prefix.Contains(at) }
			if slices.ContainsFunc(here.Local, in) || slices.ContainsFunc(here.Other, in) {
				continue
			}
			if way, err := c.WayTo(at); err == nil && way != link {
				other = append(other, fmt.Sprintf("%s: goes to %s", what(r), way))
			}
		}
	}
	for _, s := range left {
		line := fmt.Sprintf("%s: %s", what(s.Route), s.Network)
		if s.Reason == tunnel.ReasonOtherRoute {
			other = append(other, line)
		} else {
			local = append(local, line)
		}
	}
	// A part of a route that another network has: the system prefers the
	// more precise one.
	for _, r := range routes {
		within := func(n tunnel.Network) bool { return n.Prefix.Bits() > r.Bits() && r.Contains(n.Prefix.Addr()) }
		for _, n := range here.Local {
			// A local network inside the wide range of Service addresses
			// is no clash with a Project.
			if within(n) && project[r.String()] != "" {
				local = append(local, fmt.Sprintf("a part of %s: %s", what(r), n))
			}
		}
		for _, n := range here.Other {
			if within(n) {
				other = append(other, fmt.Sprintf("a part of %s: %s", what(r), n))
			}
		}
	}
	addresses := ok(LineAddresses, "No network this computer is on has the VPN's addresses.")
	if len(local) > 0 {
		addresses = problem(LineAddresses, CodeAddressClash, "Use another network, or ask an administrator for a Project with other addresses.",
			"A network this computer is on has the same addresses, and keeps them: %s.", strings.Join(local, "; "))
	}
	others := ok(LineOther, "No other connection takes the VPN's addresses.")
	if len(other) > 0 {
		others = problem(LineOther, CodeOtherConnection, "Turn the other VPN off, or change the addresses it takes.",
			"Another connection of this computer, such as another VPN, takes the same addresses: %s.", strings.Join(other, "; "))
	}
	return []Line{addresses, others}
}

// why is a failure of the network in words of its own: an error can quote
// an address of the person's network or an answer.
func why(err error) string {
	var dns *net.DNSError
	var unknown x509.UnknownAuthorityError
	var name x509.HostnameError
	var invalid x509.CertificateInvalidError
	var api *backend.APIError
	var final *connect.Error
	var timeout net.Error
	switch {
	case errors.As(err, &final):
		return "the sign-in could not be renewed now"
	case errors.As(err, &api):
		return fmt.Sprintf("it answered with status %d", api.Status)
	case errors.As(err, &dns):
		return "its name cannot be resolved"
	case errors.As(err, &unknown), errors.As(err, &name), errors.As(err, &invalid):
		return "its certificate is not accepted"
	case errors.Is(err, context.DeadlineExceeded), errors.As(err, &timeout) && timeout.Timeout():
		return "it does not answer in time"
	}
	return "the connection to it fails"
}

// noAddress takes addresses out of a refusal: it can name the network the
// person is in.
func noAddress(s string) string {
	words := strings.Fields(s)
	for i, w := range words {
		bare := strings.Trim(w, `()[]{}<>"',;.!?`)
		host := bare
		if h, _, err := net.SplitHostPort(bare); err == nil {
			host = h
		}
		_, notAddress := netip.ParseAddr(strings.Trim(host, "[]"))
		_, notPrefix := netip.ParsePrefix(bare)
		if notAddress == nil || notPrefix == nil {
			words[i] = strings.Replace(w, bare, "(an address)", 1)
		}
	}
	return strings.Join(words, " ")
}

// trim is err as the end of a sentence.
func trim(err error) string { return strings.TrimRight(err.Error(), ". \n") }
