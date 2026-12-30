// Package tunnel is what `kube-dc vpn connect` and the VPN service say to
// each other over a local socket: one tunnel description in, states out, one
// JSON object per line.
//
// The service runs as administrator and the caller does not, so everything
// here is checked as hostile input: Tunnel.Validate says what the service may
// be asked for, and Select which of the routes this computer's networks
// leave room for. The tunnel lives as long as the caller's connection.
package tunnel

import (
	"bufio"
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/netip"
	"regexp"
	"runtime"
	"slices"
	"time"
)

// Version is the protocol's version. The service and the caller can be of
// different kube-dc releases; both refuse another version.
const Version = 1

// InstallCommand is what a person types to set the service up. Windows asks
// for the administrator's approval by itself.
func InstallCommand() string {
	if runtime.GOOS == "windows" {
		return "kube-dc vpn service install"
	}
	return "sudo kube-dc vpn service install"
}

const (
	maxMessage = 64 << 10
	maxRoutes  = 256
	maxZones   = 512
	minMTU     = 576
	maxMTU     = 1420
	// DefaultMTU is used while the gateway has not reported its own.
	DefaultMTU = 1240
	// The shortest accepted route: half of 10.0.0.0/8. Real Project and
	// Service ranges are far smaller.
	minRouteBits = 9
)

// Codes of a refusal by the service.
const (
	CodeVersion   = "VersionMismatch"
	CodeBusy      = "Busy"
	CodeForbidden = "Forbidden"
	CodeInvalid   = "InvalidTunnel"
	CodeNoRoute   = "AddressesInUse"
	CodeSystem    = "SystemError"
)

// Error is a refusal by the service.
type Error struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func (e *Error) Error() string { return e.Message }

// Tunnel is one WireGuard tunnel to one gateway.
type Tunnel struct {
	// PrivateKey is this connection's key. It is in memory only, on both
	// sides, and in no message but this one.
	PrivateKey string         `json:"privateKey"`
	PeerKey    string         `json:"peerKey"`
	Endpoint   netip.AddrPort `json:"endpoint"`
	// Address is this computer's address in the tunnel.
	Address netip.Addr `json:"address"`
	// Gateway is the gateway's address in the tunnel. It answers names.
	Gateway netip.Addr     `json:"gateway"`
	Routes  []netip.Prefix `json:"routes"`
	Zones   []string       `json:"zones,omitempty"`
	MTU     int            `json:"mtu,omitempty"`
}

// Request is the caller's only message. An empty one asks whether the caller
// may use the service: the answer is an Error or an Event with nothing but
// the version.
type Request struct {
	Version int     `json:"version"`
	Tunnel  *Tunnel `json:"tunnel"`
}

// Skipped is a route the service left out.
type Skipped struct {
	Route  netip.Prefix `json:"route"`
	Reason string       `json:"reason"`
	// Network is the local network in the way.
	Network string `json:"network,omitempty"`
}

// Reasons of a Skipped route.
const (
	// ReasonLocalNetwork: this computer is directly on a network with
	// these addresses.
	ReasonLocalNetwork = "LocalNetwork"
	// ReasonOtherRoute: another program, such as a company VPN, already
	// sends exactly these addresses somewhere.
	ReasonOtherRoute = "OtherRoute"
	// ReasonNeeded: the route covers an address this computer needs, such
	// as its name server.
	ReasonNeeded = "NeededAddress"
)

// Event is a message of the service. The first is an Error, or Up.
type Event struct {
	Version int    `json:"version"`
	Error   *Error `json:"error,omitempty"`
	Up      *Up    `json:"up,omitempty"`
	// Handshake is the time of the gateway's last answer.
	Handshake *time.Time `json:"handshake,omitempty"`
}

// Up is what the service has set up. It is sent again when this computer's
// networks changed it.
type Up struct {
	Interface string         `json:"interface"`
	Routes    []netip.Prefix `json:"routes"`
	Skipped   []Skipped      `json:"skipped,omitempty"`
	// Names is false when the Project zones cannot be resolved here.
	Names bool `json:"names"`
}

var tunnelRanges = []netip.Prefix{
	netip.MustParsePrefix("10.0.0.0/8"),
	netip.MustParsePrefix("172.16.0.0/12"),
	netip.MustParsePrefix("192.168.0.0/16"),
	netip.MustParsePrefix("100.64.0.0/10"),
}

func inTunnelRanges(p netip.Prefix) bool {
	return slices.ContainsFunc(tunnelRanges, func(r netip.Prefix) bool {
		return r.Bits() <= p.Bits() && r.Contains(p.Addr())
	})
}

// A zone is one Project's: <namespace>.svc.cluster.local, or the short form
// <namespace>.svc a ServiceBinding hands out.
var zonePattern = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.svc(\.cluster\.local)?$`)

func validKey(s string) bool {
	b, err := base64.StdEncoding.Strict().DecodeString(s)
	return err == nil && len(b) == 32 && !bytes.Equal(b, make([]byte, 32))
}

// Validate says whether the service may set t up at all. It does not quote
// the private key.
func (t *Tunnel) Validate() error {
	switch {
	case t == nil:
		return errors.New("no tunnel is described")
	case !validKey(t.PrivateKey):
		return errors.New("the private key is not a WireGuard key")
	case !validKey(t.PeerKey):
		return errors.New("the gateway's key is not a WireGuard key")
	case t.MTU != 0 && (t.MTU < minMTU || t.MTU > maxMTU):
		return fmt.Errorf("the MTU %d is not between %d and %d", t.MTU, minMTU, maxMTU)
	case len(t.Routes) == 0:
		return errors.New("no route is described")
	case len(t.Routes) > maxRoutes:
		return fmt.Errorf("more than %d routes", maxRoutes)
	case len(t.Zones) > maxZones:
		return fmt.Errorf("more than %d zones", maxZones)
	}
	ep := t.Endpoint.Addr()
	if !t.Endpoint.IsValid() || t.Endpoint.Port() == 0 || ep.Zone() != "" || ep.Is4In6() ||
		!ep.IsGlobalUnicast() {
		return fmt.Errorf("the gateway's address %s cannot be used", t.Endpoint)
	}
	for _, a := range []netip.Addr{t.Address, t.Gateway} {
		if !a.Is4() || !inTunnelRanges(netip.PrefixFrom(a, 32)) {
			return fmt.Errorf("the tunnel address %s is not a private IPv4 address", a)
		}
	}
	if t.Address == t.Gateway {
		return errors.New("the tunnel's two addresses are the same")
	}
	gateway := false
	for _, r := range t.Routes {
		if !r.IsValid() || !r.Addr().Is4() || r != r.Masked() || r.Bits() < minRouteBits || !inTunnelRanges(r) {
			return fmt.Errorf("the route %s is not a private IPv4 network", r)
		}
		if r.Contains(ep) {
			return fmt.Errorf("the route %s contains the gateway's own address", r)
		}
		gateway = gateway || r.Contains(t.Gateway)
	}
	if !gateway {
		return errors.New("no route leads to the gateway's tunnel address")
	}
	for _, z := range t.Zones {
		if !zonePattern.MatchString(z) {
			return fmt.Errorf("%q is not a Project's zone", z)
		}
	}
	return nil
}

// Networks is what this computer is connected to, apart from the tunnel.
type Networks struct {
	// Local are the networks this computer is directly on.
	Local []Network
	// Other are the remaining routes, without a default route.
	Other []Network
	// Needed are the addresses this computer must keep reaching: default
	// gateways and name servers.
	Needed []netip.Addr
}

// Network is one of this computer's routes.
type Network struct {
	Prefix    netip.Prefix
	Interface string
}

// Select splits routes into those the tunnel takes and those it leaves out.
//
// A route is left out when it would take addresses from a network this
// computer is directly on, when another program has the same route, or when
// it covers a needed address. A wider route than the local network's is
// taken: the system prefers the more precise one, so the local network keeps
// its addresses.
func Select(routes []netip.Prefix, on Networks) (use []netip.Prefix, skipped []Skipped) {
	for _, r := range routes {
		if s, ok := conflict(r, on); ok {
			skipped = append(skipped, s)
			continue
		}
		if !slices.Contains(use, r) {
			use = append(use, r)
		}
	}
	return use, skipped
}

func conflict(r netip.Prefix, on Networks) (Skipped, bool) {
	for _, n := range on.Local {
		if n.Prefix.Bits() <= r.Bits() && n.Prefix.Contains(r.Addr()) {
			return Skipped{Route: r, Reason: ReasonLocalNetwork, Network: n.String()}, true
		}
	}
	for _, n := range on.Other {
		if n.Prefix == r {
			return Skipped{Route: r, Reason: ReasonOtherRoute, Network: n.String()}, true
		}
	}
	for _, a := range on.Needed {
		if !r.Contains(a) {
			continue
		}
		kept := func(n Network) bool { return n.Prefix.Bits() > r.Bits() && n.Prefix.Contains(a) }
		if !slices.ContainsFunc(on.Local, kept) && !slices.ContainsFunc(on.Other, kept) {
			return Skipped{Route: r, Reason: ReasonNeeded, Network: a.String()}, true
		}
	}
	return Skipped{}, false
}

func (n Network) String() string {
	if n.Interface == "" {
		return n.Prefix.String()
	}
	return n.Prefix.String() + " on " + n.Interface
}

// Reader reads one side's messages.
type Reader struct{ s *bufio.Scanner }

func NewReader(r io.Reader) *Reader {
	s := bufio.NewScanner(r)
	s.Buffer(make([]byte, 0, 4096), maxMessage)
	return &Reader{s: s}
}

// Next reads the next message into v. The end of the messages is io.EOF. An
// unknown field is refused: the sender means something this side would drop.
func (r *Reader) Next(v any) error {
	if !r.s.Scan() {
		if err := r.s.Err(); err != nil {
			return err
		}
		return io.EOF
	}
	d := json.NewDecoder(bytes.NewReader(r.s.Bytes()))
	d.DisallowUnknownFields()
	if err := d.Decode(v); err != nil {
		// The decoder's message can quote its input, which has a key.
		return errors.New("the message is not understood")
	}
	if d.More() {
		return errors.New("the message is not understood")
	}
	return nil
}

// Hello asks the service on c whether this caller may use it, and which
// version it speaks.
func Hello(c io.ReadWriter) (version int, err error) {
	if err := Write(c, Request{}); err != nil {
		return 0, err
	}
	var e Event
	if err := NewReader(c).Next(&e); err != nil {
		return 0, err
	}
	if e.Error != nil {
		return e.Version, e.Error
	}
	return e.Version, nil
}

// Write writes one message.
func Write(w io.Writer, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	_, err = w.Write(append(b, '\n'))
	return err
}
