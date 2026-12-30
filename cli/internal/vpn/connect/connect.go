// Package connect is `kube-dc vpn connect`: it registers this computer with
// a gateway, hands the tunnel to the VPN service (package service) and keeps
// both going until its context ends. It runs as the person, has their
// sign-in, and makes the key pair, which exists in memory only.
package connect

import (
	"context"
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"slices"
	"strings"
	"time"

	"github.com/shalb/kube-dc/cli/internal/backend"
	"github.com/shalb/kube-dc/cli/internal/vpn/tunnel"
)

// The states of a connection. The contract is
// docs/prd/desktop/vpn-contract.md in the platform repository.
const (
	StateRegistering  = "registering"
	StateWaking       = "waking"
	StateConnecting   = "connecting"
	StateConnected    = "connected"
	StateReconnecting = "reconnecting"
	StateDisconnected = "disconnected"
	StateFailed       = "failed"
)

// Codes of a failure besides those of the VPN API and of package tunnel.
const (
	CodeNoGateway      = "NoGateway"
	CodeChooseGateway  = "ChooseGateway"
	CodeEngine         = "EngineNotSupported"
	CodeUnreachable    = "Unreachable"
	CodeSignIn         = "SignInNeeded"
	CodeServiceMissing = "ServiceMissing"
	CodeNoAnswer       = "NoAnswer"
	CodeAlready        = "AlreadyConnected"
	CodeUnexpected     = "UnexpectedAnswer"
	// CodeServiceEnded: the service is there and ends every time.
	CodeServiceEnded = "ServiceEnded"
)

// Error is a failure with a code for programs and a sentence for people.
type Error struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func (e *Error) Error() string { return e.Message }

func failure(code, format string, args ...any) *Error {
	return &Error{Code: code, Message: fmt.Sprintf(format, args...)}
}

// Status is one line of the JSON output: the whole picture, each time it
// changes.
type Status struct {
	APIVersion   string               `json:"apiVersion"`
	Kind         string               `json:"kind"`
	State        string               `json:"state"`
	Organization string               `json:"organization"`
	Gateway      string               `json:"gateway,omitempty"`
	Projects     []backend.VPNProject `json:"projects,omitempty"`
	// LeftOut are addresses the VPN has and this computer does not send
	// there.
	LeftOut []LeftOut `json:"leftOut,omitempty"`
	// Names is false when Project names cannot be resolved here.
	Names     bool   `json:"names"`
	Interface string `json:"interface,omitempty"`
	// ExpiresAt is when the device ends unless it is renewed, RFC 3339.
	ExpiresAt string `json:"expiresAt,omitempty"`
	Error     *Error `json:"error,omitempty"`
}

const (
	APIVersion = "vpn.kube-dc.com/v1"
	Kind       = "VPNConnection"
)

// LeftOut is a route the service left out.
type LeftOut struct {
	Route   string `json:"route"`
	Project string `json:"project,omitempty"`
	Reason  string `json:"reason"`
	Network string `json:"network,omitempty"`
}

// API is the VPN access API for one Organization and one sign-in. An error
// is *backend.VPNError (the API's answer), *Error (final) or anything else,
// which counts as a failure of the network.
type API interface {
	Gateways(ctx context.Context) ([]backend.VPNGateway, error)
	Register(ctx context.Context, req backend.VPNRegisterRequest) (*backend.VPNRegistration, error)
	Renew(ctx context.Context, id string) (*backend.VPNDevice, error)
	Revoke(ctx context.Context, id string) error
}

// Connector keeps one connection.
type Connector struct {
	API          API
	Organization string
	// Gateway is the wanted gateway, or empty for the only usable one.
	Gateway string
	// Device is the device's name in the person's list.
	Device string
	// Leftover keeps the ids of devices that are not known to be revoked.
	Leftover Leftover
	// Dial connects to the VPN service.
	Dial func(ctx context.Context) (net.Conn, error)
	// Resolve finds the gateway's addresses.
	Resolve func(ctx context.Context, host string) ([]netip.Addr, error)
	// Report is called with every change.
	Report func(Status, Setup)

	timing timing
	status Status
	setup  Setup
	device *backend.VPNDevice
	// phase is the gateway's, as last seen.
	phase string
	// renewAt is when device is renewed, in wall-clock time: a sleeping
	// computer's own timers stand still.
	renewAt time.Time
	// was is true once the tunnel worked: a failure of the network is then
	// waited out instead of reported.
	was bool
}

// timing is what tests shorten.
type timing struct {
	tick     time.Duration // looks at the clock
	answer   time.Duration // a gateway that is awake answers within this
	wake     time.Duration // a sleeping gateway is awake within this
	poll     time.Duration // looks at a waking gateway's phase
	silent   time.Duration // no handshake for this long: the tunnel is broken
	recover  time.Duration // it may still come back by itself for this long
	retry    time.Duration // the first wait after a failure, then doubled
	retryMax time.Duration
	request  time.Duration // one request of the API
	revoke   time.Duration
}

func defaultTiming() timing {
	return timing{
		tick:   time.Second,
		answer: 30 * time.Second,
		wake:   5 * time.Minute,
		poll:   5 * time.Second,
		// WireGuard renews its session every two minutes while anything,
		// keepalives included, is sent, and drops it after three.
		silent:   195 * time.Second,
		recover:  5 * time.Second,
		retry:    2 * time.Second,
		retryMax: time.Minute,
		request:  30 * time.Second,
		revoke:   10 * time.Second,
	}
}

// Why a tunnel's turn ended without a final error.
var (
	errAgain    = errors.New("open the tunnel again")
	errRegister = errors.New("the device has ended")
)

// Run connects and stays until ctx ends (nil) or the connection cannot go on
// (*Error). The last Status is disconnected or failed; the device is then
// revoked and the tunnel down.
func (c *Connector) Run(ctx context.Context) error {
	if c.timing == (timing{}) {
		c.timing = defaultTiming()
	}
	c.status = Status{APIVersion: APIVersion, Kind: Kind, Organization: c.Organization}
	err := c.run(ctx)
	c.release()
	c.status.Interface, c.status.Names, c.status.LeftOut, c.status.ExpiresAt = "", false, nil, ""
	if err == nil || ctx.Err() != nil {
		c.report(StateDisconnected)
		return nil
	}
	final := c.final(err)
	c.status.Error = final
	c.report(StateFailed)
	return final
}

func (c *Connector) report(state string) {
	c.status.State = state
	if state == StateReconnecting {
		// The interface is gone or of no use. The next one says its own.
		c.status.Interface, c.status.Names, c.status.LeftOut = "", false, nil
	}
	c.Report(c.status, c.setup)
}

func (c *Connector) run(ctx context.Context) error {
	c.report(StateRegistering)
	if err := c.hello(ctx); err != nil {
		return err
	}
	if err := c.choose(ctx); err != nil {
		return err
	}
	var reg *backend.VPNRegistration
	var key string
	wait := c.timing.retry
	ended := 0 // how often in a row the service ended without a word
	for {
		var worked bool
		var err error
		if c.device == nil {
			reg, key, err = c.register(ctx)
		}
		if err == nil {
			worked, err = c.tunnel(ctx, reg, key)
		}
		if worked {
			wait, ended = c.timing.retry, 0
		}
		again := false
		switch {
		case ctx.Err() != nil:
			return nil
		case errors.Is(err, errAgain):
			// A minute: an update of the service on Windows can take that long.
			if ended++; ended > 30 {
				return failure(CodeServiceEnded, "The VPN service of this computer keeps ending. Its log says why.")
			}
			again = true
		case errors.Is(err, errRegister):
			c.release()
			again = true
		case !c.was || !c.passes(err):
			return err
		}
		c.report(StateReconnecting)
		// The device and its key stay as long as the cloud knows them: a
		// network that is away says nothing about them.
		if again {
			err = pause(ctx, c.timing.retry)
		} else {
			err = pause(ctx, wait)
			wait = min(wait*2, c.timing.retryMax)
		}
		if err != nil {
			return nil
		}
	}
}

// passes: the failure can end by itself. One is only so here: a device this
// person could not revoke yet still has their place.
func (c *Connector) passes(err error) bool {
	var api *backend.VPNError
	if errors.As(err, &api) && api.Code == "DeviceLimit" && len(c.Leftover.Read()) > 0 {
		return true
	}
	return transient(err)
}

func pause(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

func (c *Connector) call(ctx context.Context, f func(context.Context) error) error {
	ctx, cancel := context.WithTimeout(ctx, c.timing.request)
	defer cancel()
	return f(ctx)
}

// transient: trying the same again later may work.
func transient(err error) bool {
	var final *Error
	var api *backend.VPNError
	switch {
	case err == nil, errors.As(err, &final):
		return false
	case errors.As(err, &api):
		// A redirect, which is not followed, is some proxy's.
		return api.Status >= 500 || api.Status < 400 || api.Status == 429 || api.Code == "Conflict" || api.Code == "GatewayNotReady"
	}
	return true
}

func (c *Connector) final(err error) *Error {
	var final *Error
	if errors.As(err, &final) {
		return final
	}
	var api *backend.VPNError
	if errors.As(err, &api) {
		code := api.Code
		switch {
		case api.Status == 401:
			code = CodeSignIn
		case code == "":
			code = CodeUnexpected
		}
		return &Error{Code: code, Message: api.Message}
	}
	return failure(CodeUnreachable, "The cloud cannot be reached: %v", err)
}

// hello asks the service before anything is registered: without it nothing
// can work.
func (c *Connector) hello(ctx context.Context) error {
	conn, err := c.Dial(ctx)
	if err != nil {
		return serviceMissing(err)
	}
	defer conn.Close()
	defer context.AfterFunc(ctx, func() { _ = conn.Close() })()
	_ = conn.SetDeadline(time.Now().Add(c.timing.request))
	version, err := tunnel.Hello(conn)
	var refused *tunnel.Error
	switch {
	case errors.As(err, &refused):
		return &Error{Code: refused.Code, Message: refused.Message}
	case err != nil:
		return serviceMissing(err)
	case version != tunnel.Version:
		return failure(tunnel.CodeVersion, "The VPN service of this computer is of another kube-dc version. Install it again: %s.", tunnel.InstallCommand())
	}
	return nil
}

func serviceMissing(err error) *Error {
	return failure(CodeServiceMissing, "The VPN service of this computer does not answer (%v). Install it once: %s.", err, tunnel.InstallCommand())
}

func (c *Connector) gateways(ctx context.Context) (out []backend.VPNGateway, err error) {
	err = c.call(ctx, func(ctx context.Context) error {
		all, err := c.API.Gateways(ctx)
		out = backend.UsableVPNGateways(all)
		return err
	})
	return out, err
}

// choose settles which gateway this connection uses.
func (c *Connector) choose(ctx context.Context) error {
	gws, err := c.gateways(ctx)
	if err != nil {
		return err
	}
	names := make([]string, 0, len(gws))
	for _, g := range gws {
		names = append(names, g.Name)
	}
	if c.Gateway == "" {
		switch len(gws) {
		case 0:
			return failure(CodeNoGateway, "No VPN gateway of %s reaches a Project you can use.", c.Organization)
		case 1:
			c.Gateway = names[0]
		default:
			return failure(CodeChooseGateway, "%s has more than one VPN gateway you can use; name one: %s.", c.Organization, strings.Join(names, ", "))
		}
	}
	i := slices.Index(names, c.Gateway)
	if i < 0 {
		return failure(CodeNoGateway, "No VPN gateway %q of %s reaches a Project you can use.", c.Gateway, c.Organization)
	}
	if !slices.Contains(gws[i].Engines, "wireguard") {
		return failure(CodeEngine, "The gateway %s offers no WireGuard, which this kube-dc needs. Use kube-dc vpn profile %s.", c.Gateway, c.Gateway)
	}
	c.status.Gateway, c.phase = c.Gateway, gws[i].Phase
	return nil
}

// register makes a device with a new key, after the old ones are gone: a
// person may be allowed only one.
func (c *Connector) register(ctx context.Context) (*backend.VPNRegistration, string, error) {
	c.cleanUp(ctx)
	k, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		return nil, "", failure(CodeUnexpected, "make the device key: %v", err)
	}
	var reg *backend.VPNRegistration
	// The cloud makes the device also when nobody waits for its answer, and
	// without the answer it cannot be revoked: the end of ctx only shortens
	// the wait.
	asking, cancel := context.WithCancel(context.WithoutCancel(ctx))
	defer cancel()
	defer context.AfterFunc(ctx, func() { time.AfterFunc(c.timing.revoke, cancel) })()
	if err := c.call(asking, func(ctx context.Context) (err error) {
		reg, err = c.API.Register(ctx, backend.VPNRegisterRequest{
			Gateway: c.Gateway, Engine: "wireguard", Kind: "app", Name: c.Device,
			WireGuardPublicKey: base64.StdEncoding.EncodeToString(k.PublicKey().Bytes()),
		})
		return err
	}); err != nil {
		return nil, "", err
	}
	c.device = &reg.Device
	c.Leftover.Add(reg.Device.ID)
	c.status.Projects = reg.Connection.Projects
	if err := c.lives(reg.Device.ExpiresAt); err != nil {
		return nil, "", err
	}
	return reg, base64.StdEncoding.EncodeToString(k.Bytes()), nil
}

// lives sets the time of the next renewal: half of what is left.
func (c *Connector) lives(expiresAt string) error {
	at, err := time.Parse(time.RFC3339, expiresAt)
	left := time.Until(at)
	if err != nil || left <= 0 {
		return failure(CodeUnexpected, "The device ends at %q; is this computer's clock right?", expiresAt)
	}
	c.status.ExpiresAt = expiresAt
	c.renewAt = wall().Add(left / 2)
	return nil
}

// wall is the time without the monotonic clock, which stands still while a
// computer sleeps.
func wall() time.Time { return time.Now().Round(0) }

// release revokes the current device, also when the run's context has ended.
func (c *Connector) release() {
	if c.device == nil {
		return
	}
	id := c.device.ID
	c.device = nil
	ctx, cancel := context.WithTimeout(context.Background(), c.timing.revoke)
	defer cancel()
	c.revoke(ctx, id)
}

// cleanUp revokes devices of runs that could not do it themselves. Their
// place under the person's limit is freed. When that fails they end by
// themselves, and the next connection tries again.
func (c *Connector) cleanUp(ctx context.Context) {
	for _, id := range c.Leftover.Read() {
		if c.device != nil && c.device.ID == id {
			continue
		}
		if err := c.call(ctx, func(ctx context.Context) error { return c.revoke(ctx, id) }); err != nil {
			return
		}
	}
}

// revoke forgets a device only when the cloud says that it is gone.
func (c *Connector) revoke(ctx context.Context, id string) error {
	err := c.API.Revoke(ctx, id)
	var api *backend.VPNError
	if errors.As(err, &api) && api.Status == 404 {
		err = nil
	}
	if err == nil {
		c.Leftover.Remove(id)
	}
	return err
}

// renew keeps the device. errRegister: it has ended for the API.
func (c *Connector) renew(ctx context.Context) error {
	var d *backend.VPNDevice
	err := c.call(ctx, func(ctx context.Context) (err error) {
		d, err = c.API.Renew(ctx, c.device.ID)
		return err
	})
	var api *backend.VPNError
	if errors.As(err, &api) && (api.Status == 404 || api.Code == "NotRenewable") {
		return errRegister
	}
	if err != nil {
		return err
	}
	return c.lives(d.ExpiresAt)
}

// describe is the tunnel of a registration.
func (c *Connector) describe(ctx context.Context, conn *backend.VPNConnection, key string) (*tunnel.Tunnel, error) {
	bad := func(what, value string) error {
		return failure(CodeUnexpected, "The gateway answered with %s %q, which cannot be used.", what, value)
	}
	if conn.Port < 1 || conn.Port > 65535 {
		return nil, bad("the port", fmt.Sprint(conn.Port))
	}
	t := &tunnel.Tunnel{PrivateKey: key, PeerKey: conn.ServerPublicKey, MTU: conn.MTU}
	var err error
	if t.Address, err = netip.ParseAddr(conn.TunnelAddress); err != nil {
		return nil, bad("the address", conn.TunnelAddress)
	}
	if t.Gateway, err = netip.ParseAddr(conn.GatewayAddress); err != nil {
		return nil, bad("the address", conn.GatewayAddress)
	}
	for _, r := range conn.Routes {
		p, err := netip.ParsePrefix(r)
		if err != nil {
			return nil, bad("the network", r)
		}
		t.Routes = append(t.Routes, p.Masked())
	}
	for _, z := range conn.DNSZones {
		t.Zones = append(t.Zones, z)
		// The gateway answers <service>.<namespace>.svc too, the name a
		// ServiceBinding hands out.
		if short, ok := strings.CutSuffix(z, ".cluster.local"); ok {
			t.Zones = append(t.Zones, short)
		}
	}
	host := strings.Trim(conn.Host, "[]")
	addr, err := netip.ParseAddr(host)
	if err != nil {
		var found []netip.Addr
		if err := c.call(ctx, func(ctx context.Context) (err error) {
			found, err = c.Resolve(ctx, host)
			return err
		}); err != nil {
			return nil, err
		}
		if len(found) == 0 {
			return nil, fmt.Errorf("%s has no address", host)
		}
		// Gateways have an IPv4 address; prefer it.
		i := max(0, slices.IndexFunc(found, func(a netip.Addr) bool { return a.Unmap().Is4() }))
		addr = found[i]
	}
	t.Endpoint = netip.AddrPortFrom(addr.Unmap(), uint16(conn.Port))
	if err := t.Validate(); err != nil {
		return nil, failure(CodeUnexpected, "The gateway's answer cannot be used: %v.", err)
	}
	return t, nil
}

// tunnel runs the service's tunnel once. worked: the gateway answered.
func (c *Connector) tunnel(ctx context.Context, reg *backend.VPNRegistration, key string) (worked bool, err error) {
	t, err := c.describe(ctx, &reg.Connection, key)
	if err != nil {
		return false, err
	}
	c.setup = Setup{Gateway: t.Gateway, Routes: t.Routes, Zones: t.Zones}
	conn, err := c.Dial(ctx)
	if err != nil {
		if c.was {
			return false, errAgain
		}
		return false, serviceMissing(err)
	}
	defer conn.Close()
	defer context.AfterFunc(ctx, func() { _ = conn.Close() })()
	_ = conn.SetDeadline(time.Now().Add(c.timing.request))
	// A refusal can come before the whole request is written.
	werr := tunnel.Write(conn, tunnel.Request{Version: tunnel.Version, Tunnel: t})
	events := make(chan tunnel.Event)
	ended := make(chan struct{})
	stop := make(chan struct{})
	defer close(stop)
	in := tunnel.NewReader(conn)
	var first tunnel.Event
	if err := in.Next(&first); err != nil {
		if werr != nil || err == io.EOF {
			return false, errAgain
		}
		return false, failure(CodeUnexpected, "The VPN service's answer is not understood.")
	}
	_ = conn.SetDeadline(time.Time{})
	go func() {
		defer close(ended)
		e := first
		for {
			select {
			case events <- e:
			case <-stop:
				return
			}
			e = tunnel.Event{}
			if in.Next(&e) != nil {
				return
			}
		}
	}()

	opened := wall()
	var handshake, polled, silentSince time.Time
	var up *tunnel.Up
	_ = c.look(ctx, reg)
	waking := c.asleep()
	if !c.was {
		if waking {
			c.report(StateWaking)
		} else {
			c.report(StateConnecting)
		}
	}
	tick := time.NewTicker(c.timing.tick)
	defer tick.Stop()
	renewWait := c.timing.retry
	show := func() {
		if up != nil {
			c.status.Interface, c.status.Names = up.Interface, up.Names
			c.status.LeftOut = leftOut(up.Skipped, reg.Connection.Projects)
		}
		if worked {
			c.report(StateConnected)
		}
	}
	take := func(e tunnel.Event) error {
		switch {
		case e.Error != nil:
			return &Error{Code: e.Error.Code, Message: e.Error.Message}
		case e.Up != nil:
			up = e.Up
			show()
		case e.Handshake != nil:
			handshake = e.Handshake.Round(0)
			if !worked {
				worked, c.was = true, true
				show()
			}
		}
		return nil
	}
	for {
		select {
		case <-ctx.Done():
			return worked, nil
		case <-ended:
			return worked, errAgain
		case e := <-events:
			if err := take(e); err != nil {
				return worked, err
			}
		case <-tick.C:
			now := wall()
			switch {
			case now.After(c.renewAt):
				err := c.renew(ctx)
				if err != nil && !transient(err) {
					return worked, err
				}
				if errors.Is(err, errRegister) {
					return worked, err
				}
				if err != nil {
					// The network, for now. The device may still end.
					c.renewAt = wall().Add(renewWait)
					renewWait = min(renewWait*2, c.timing.retryMax)
					continue
				}
				renewWait = c.timing.retry
				// What the person may reach can have changed too.
				if gws, err := c.gateways(ctx); err == nil {
					for _, g := range gws {
						if g.Name == c.Gateway && g.ReachKnown {
							c.status.Projects = reached(g.Projects, reg.Connection.Routes)
						}
					}
				}
				if worked {
					c.report(StateConnected)
				}
			case worked && now.Sub(handshake) <= c.timing.silent:
				silentSince = time.Time{}
			case worked && silentSince.IsZero():
				// After a sleep WireGuard finds the gateway by itself, in
				// a moment. The tunnel stays for that.
				silentSince = now
			case worked && now.Sub(silentSince) > c.timing.recover:
				// Another network, or a gateway that went away. Asking for
				// a renewal says whether the device still lives, and wakes
				// the gateway.
				c.report(StateReconnecting)
				if err := c.renew(ctx); err != nil {
					return worked, err
				}
				// It can have come back meanwhile.
				for quiet := time.After(c.timing.tick); quiet != nil; {
					select {
					case e := <-events:
						if err := take(e); err != nil {
							return worked, err
						}
					case <-ended:
						return worked, errAgain
					case <-quiet:
						quiet = nil
					}
				}
				if wall().Sub(handshake) > c.timing.silent {
					return worked, errAgain
				}
				silentSince = time.Time{}
				show()
			case !worked && waking && now.Sub(opened) < c.timing.wake:
				if now.Sub(polled) >= c.timing.poll {
					polled = now
					_ = c.look(ctx, reg)
					if waking = c.asleep(); !waking {
						opened = now
						if !c.was {
							c.report(StateConnecting)
						}
					}
				}
			case !worked && now.Sub(opened) > c.timing.answer:
				if !c.was {
					return false, failure(CodeNoAnswer, "The VPN gateway at %s does not answer. This network may block UDP port %d.", reg.Connection.Host, reg.Connection.Port)
				}
				if err := c.renew(ctx); err != nil {
					return false, err
				}
				if err := c.look(ctx, reg); err != nil {
					return false, err
				}
				return false, errors.New("the gateway does not answer")
			}
		}
	}
}

// look asks for the gateway's phase; when that cannot be told, the last one
// counts. errRegister: the gateway answers at another place now, which only
// a registration tells in full.
func (c *Connector) look(ctx context.Context, reg *backend.VPNRegistration) error {
	gws, err := c.gateways(ctx)
	if err != nil {
		return nil
	}
	i := slices.IndexFunc(gws, func(g backend.VPNGateway) bool { return g.Name == c.Gateway })
	if i < 0 {
		return nil
	}
	c.phase = gws[i].Phase
	at := gws[i].Endpoint
	if at == nil || at.Host == "" {
		return nil
	}
	port := slices.IndexFunc(at.Ports, func(p backend.VPNEndpointPort) bool { return p.Engine == "wireguard" })
	if at.Host != reg.Connection.Host || port >= 0 && at.Ports[port].Port != reg.Connection.Port {
		return errRegister
	}
	return nil
}

// asleep: the gateway is starting.
func (c *Connector) asleep() bool {
	return slices.Contains([]string{"Sleeping", "Pending", "Programming"}, c.phase)
}

// reached are the Projects the person reaches now, of those this connection
// has a route to. One attached to the gateway later comes with the next
// registration.
func reached(now []backend.VPNProject, routes []string) []backend.VPNProject {
	return slices.DeleteFunc(slices.Clone(now), func(p backend.VPNProject) bool {
		cidr, err := netip.ParsePrefix(p.CIDR)
		return err != nil || !slices.ContainsFunc(routes, func(s string) bool {
			r, err := netip.ParsePrefix(s)
			return err == nil && r.Bits() <= cidr.Bits() && r.Contains(cidr.Addr())
		})
	})
}

func leftOut(skipped []tunnel.Skipped, projects []backend.VPNProject) []LeftOut {
	out := make([]LeftOut, 0, len(skipped))
	for _, s := range skipped {
		l := LeftOut{Route: s.Route.String(), Reason: s.Reason, Network: s.Network}
		for _, p := range projects {
			if p.CIDR == l.Route {
				l.Project = p.Name
			}
		}
		out = append(out, l)
	}
	return out
}
