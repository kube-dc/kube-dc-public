// Package service is the VPN service: the small part of `kube-dc vpn` that
// runs as administrator. It sets up one WireGuard tunnel for the program
// connected to its local socket and takes it down when that connection ends,
// however it ends. It has no sign-in, makes no request to a cloud and writes
// nothing to disk.
//
// What it may be asked for is in package tunnel. Who may ask, and how the
// interface, its routes and its names are set up, is each system's file.
package service

import (
	"context"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.zx2c4.com/wireguard/conn"
	"golang.zx2c4.com/wireguard/device"
	"golang.zx2c4.com/wireguard/tun"

	"github.com/shalb/kube-dc/cli/internal/vpn/tunnel"
)

const (
	requestTimeout = 10 * time.Second
	writeTimeout   = 10 * time.Second
	keepalive      = 25
	// The socket is open to every account of this computer. One account
	// cannot take the places of the others, and asking who is at the screen
	// is not free.
	maxConnections    = 64
	maxPerAccount     = 8
	maxAuthorizations = 4
	acceptRetry       = 100 * time.Millisecond

	interfaceName = "kube-dc-vpn"
)

// Why Project names do not come through the tunnel (NamesHere).
var (
	ErrNoNames    = errors.New("this computer cannot ask one name server for some names only")
	ErrNamesTaken = errors.New("another connection of this computer has the same names")
	ErrNamesLost  = errors.New("the tunnel's name server is no longer set")
)

// Interval of the looks at the peer and at this computer's networks. Tests
// shorten them.
var (
	peerInterval    = time.Second
	networkInterval = 5 * time.Second
)

// System is what the service needs from the operating system.
type System interface {
	// Account names the account of a caller. It is asked for every
	// connection and must be quick.
	Account(c net.Conn) (string, error)
	// Authorize refuses a caller that may not use the VPN.
	Authorize(ctx context.Context, c net.Conn) error
	// Networks says what this computer is connected to. except is the
	// tunnel's own interface, or empty.
	Networks(ctx context.Context, except string) (tunnel.Networks, error)
	// Open makes the interface. Closing the device removes it with its
	// addresses, routes and names.
	Open(mtu int) (Link, error)
}

// Link is the tunnel's interface.
type Link interface {
	Name() string
	Device() tun.Device
	// Up gives the interface its address and brings it up.
	Up(address netip.Addr) error
	// SetRoutes makes exactly these the interface's routes.
	SetRoutes(routes []netip.Prefix) error
	// SetNames sends the zones, and nothing else, to the name server. It
	// answers false when this system cannot do that.
	SetNames(ctx context.Context, server netip.Addr, zones []string) (bool, error)
	// Close removes what outlives the interface.
	Close() error
}

// Server serves one tunnel at a time.
type Server struct {
	System System
	Log    *log.Logger
	// Idle ends Serve when nobody has been connected for this long. The
	// system starts the service again for the next caller. 0: never.
	Idle time.Duration

	tunnel sync.Mutex // held by the caller that has the tunnel
	asking chan struct{}
}

// Serve accepts callers until ctx ends, the listener fails or the service is
// idle. It returns only when the last tunnel is down.
func (s *Server) Serve(ctx context.Context, ln net.Listener) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	stop := context.AfterFunc(ctx, func() { _ = ln.Close() })
	defer stop()
	s.asking = make(chan struct{}, maxAuthorizations)

	var (
		callers sync.WaitGroup
		mu      sync.Mutex
		count   int
		of      = map[string]int{} // connections of each account
		idle    *time.Timer
	)
	defer callers.Wait()
	defer cancel()
	if s.Idle > 0 {
		idle = time.AfterFunc(s.Idle, cancel)
		defer idle.Stop()
	}
	enter := func(account string) bool {
		mu.Lock()
		defer mu.Unlock()
		if count >= maxConnections || of[account] >= maxPerAccount {
			return false
		}
		count++
		of[account]++
		if idle != nil {
			idle.Stop()
		}
		return true
	}
	leave := func(account string) {
		mu.Lock()
		defer mu.Unlock()
		count--
		if of[account]--; of[account] == 0 {
			delete(of, account)
		}
		if idle != nil && count == 0 {
			idle.Reset(s.Idle)
		}
	}
	failing := false
	for {
		c, err := ln.Accept()
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			if errors.Is(err, net.ErrClosed) {
				return err
			}
			// Such as too many open files on this computer. It passes, and
			// must not end the tunnel there is.
			if !failing {
				failing = true
				s.Log.Printf("accept: %v", err)
			}
			select {
			case <-ctx.Done():
			case <-time.After(acceptRetry):
			}
			continue
		}
		failing = false
		account, err := s.System.Account(c)
		if err != nil || !enter(account) {
			_ = c.Close()
			continue
		}
		callers.Go(func() {
			defer leave(account)
			defer c.Close()
			s.serve(ctx, c)
		})
	}
}

// authorize is Authorize for a new caller: only so many at a time. The
// caller that has the tunnel does not wait for them.
func (s *Server) authorize(ctx context.Context, c net.Conn) error {
	select {
	case s.asking <- struct{}{}:
	case <-ctx.Done():
		return ctx.Err()
	}
	defer func() { <-s.asking }()
	return s.System.Authorize(ctx, c)
}

// refusal gives err the code the caller sees.
func refusal(code string, err error) *tunnel.Error {
	var e *tunnel.Error
	if errors.As(err, &e) {
		return e
	}
	return &tunnel.Error{Code: code, Message: err.Error()}
}

func (s *Server) serve(ctx context.Context, c net.Conn) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	stop := context.AfterFunc(ctx, func() { _ = c.Close() })
	defer stop()

	send := func(e tunnel.Event) error {
		e.Version = tunnel.Version
		_ = c.SetWriteDeadline(time.Now().Add(writeTimeout))
		return tunnel.Write(c, e)
	}
	refuse := func(e *tunnel.Error) {
		s.Log.Printf("refused: %s: %s", e.Code, e.Message)
		_ = send(tunnel.Event{Error: e})
	}

	// The request is read before anything is refused: closing a socket with
	// unread input can lose the refusal.
	_ = c.SetReadDeadline(time.Now().Add(requestTimeout))
	var req tunnel.Request
	err := tunnel.NewReader(c).Next(&req)
	if err == io.EOF {
		return
	}
	if denied := s.authorize(ctx, c); denied != nil {
		refuse(refusal(tunnel.CodeForbidden, denied))
		return
	}
	if err != nil {
		// Another version's message may have other fields; its version comes
		// first and has been read.
		if req.Version != 0 && req.Version != tunnel.Version {
			err = versionError(req.Version)
		}
		refuse(refusal(tunnel.CodeInvalid, err))
		return
	}
	if req == (tunnel.Request{}) {
		_ = send(tunnel.Event{})
		return
	}
	if req.Version != tunnel.Version {
		refuse(versionError(req.Version))
		return
	}
	if err := req.Tunnel.Validate(); err != nil {
		refuse(refusal(tunnel.CodeInvalid, err))
		return
	}
	if !s.tunnel.TryLock() {
		refuse(&tunnel.Error{Code: tunnel.CodeBusy, Message: "Another VPN connection of Kube-DC is active on this computer. Disconnect it first."})
		return
	}
	defer s.tunnel.Unlock()

	// The caller says nothing more; the end of its connection ends the tunnel.
	_ = c.SetReadDeadline(time.Time{})
	go func() {
		defer cancel()
		_, _ = io.Copy(io.Discard, c)
	}()
	allowed := func() error { return s.System.Authorize(ctx, c) }
	if err := s.run(ctx, req.Tunnel, allowed, send); err != nil && ctx.Err() == nil {
		refuse(refusal(tunnel.CodeSystem, err))
	}
}

func versionError(v int) *tunnel.Error {
	return &tunnel.Error{Code: tunnel.CodeVersion, Message: fmt.Sprintf(
		"The VPN service speaks version %d and the caller version %d. Install the service again: %s.", tunnel.Version, v, tunnel.InstallCommand())}
}

// run keeps the tunnel up until ctx ends, or the caller may no longer use it.
// Once ctx has ended it changes nothing more, and its error means nothing.
func (s *Server) run(ctx context.Context, t *tunnel.Tunnel, allowed func() error, send func(tunnel.Event) error) (err error) {
	on, err := s.System.Networks(ctx, "")
	if err != nil {
		return fmt.Errorf("read this computer's networks: %w", err)
	}
	use, skipped, err := selectRoutes(t, on)
	if err != nil {
		return err
	}
	mtu := t.MTU
	if mtu == 0 {
		mtu = tunnel.DefaultMTU
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	link, err := s.System.Open(mtu)
	if err != nil {
		return fmt.Errorf("make the network interface: %w", err)
	}
	defer func() {
		if cerr := link.Close(); cerr != nil {
			s.Log.Printf("remove %s: %v", link.Name(), cerr)
		}
	}()
	dev := device.NewDevice(newFilter(link.Device(), t.Address), conn.NewDefaultBind(), &device.Logger{
		Verbosef: device.DiscardLogf,
		Errorf:   func(format string, args ...any) { s.Log.Printf("wireguard: "+format, args...) },
	})
	// Closes the interface too.
	defer dev.Close()
	conf, err := configuration(t)
	if err != nil {
		return err
	}
	if err := dev.IpcSet(conf); err != nil {
		// Its message can quote the configuration, which has the key.
		return errors.New("WireGuard refused the tunnel's settings")
	}
	if err := dev.Up(); err != nil {
		return fmt.Errorf("start WireGuard: %w", err)
	}
	if err := link.Up(t.Address); err != nil {
		return fmt.Errorf("bring up %s: %w", link.Name(), err)
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err := link.SetRoutes(use); err != nil {
		return fmt.Errorf("set the routes: %w", err)
	}
	names := false
	if len(t.Zones) > 0 {
		if names, err = link.SetNames(ctx, t.Gateway, t.Zones); err != nil {
			return fmt.Errorf("set the Project names: %w", err)
		}
	}
	up := tunnel.Up{Interface: link.Name(), Routes: use, Skipped: skipped, Names: names}
	if err := send(tunnel.Event{Up: &up}); err != nil {
		return nil
	}
	s.Log.Printf("%s is up: %d routes, %d left out", up.Interface, len(use), len(skipped))
	defer s.Log.Printf("%s is down", up.Interface)

	peer, network := time.NewTicker(peerInterval), time.NewTicker(networkInterval)
	defer peer.Stop()
	defer network.Stop()
	var last time.Time
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-dev.Wait():
			return errors.New("the tunnel's network interface went away")
		case <-peer.C:
			at, err := lastHandshake(dev)
			if err != nil {
				return err
			}
			if !at.After(last) {
				continue
			}
			last = at
			if send(tunnel.Event{Handshake: &at}) != nil {
				return nil
			}
		case <-network.C:
			// Another person may be at this computer now.
			if err := allowed(); err != nil {
				return refusal(tunnel.CodeForbidden, err)
			}
			// Another Wi-Fi or a second VPN can take or free addresses.
			on, err := s.System.Networks(ctx, up.Interface)
			if err != nil {
				s.Log.Printf("read this computer's networks: %v", err)
				continue
			}
			use, skipped, err := selectRoutes(t, on)
			if err != nil {
				return err
			}
			if slices.Equal(use, up.Routes) && slices.Equal(skipped, up.Skipped) {
				continue
			}
			if err := link.SetRoutes(use); err != nil {
				return fmt.Errorf("set the routes: %w", err)
			}
			up.Routes, up.Skipped = use, skipped
			if send(tunnel.Event{Up: &up}) != nil {
				return nil
			}
		}
	}
}

// selectRoutes is Select for a tunnel. Without its own addresses there is no
// tunnel; without a Project's, there is one to the others.
func selectRoutes(t *tunnel.Tunnel, on tunnel.Networks) ([]netip.Prefix, []tunnel.Skipped, error) {
	_, own := tunnel.Select([]netip.Prefix{netip.PrefixFrom(t.Address, 32), netip.PrefixFrom(t.Gateway, 32)}, on)
	use, skipped := tunnel.Select(t.Routes, on)
	if len(own) > 0 {
		return nil, nil, &tunnel.Error{Code: tunnel.CodeNoRoute, Message: fmt.Sprintf(
			"This computer's own networks use the VPN's addresses (%s).", own[0].Network)}
	}
	if !slices.ContainsFunc(use, func(r netip.Prefix) bool { return r.Contains(t.Gateway) }) {
		return nil, nil, &tunnel.Error{Code: tunnel.CodeNoRoute, Message: "This computer's own networks use the VPN's addresses."}
	}
	return use, skipped, nil
}

// configuration is t in WireGuard's cross-platform form. Every value has
// been checked by Validate and none can hold a line break. The peer may send
// from every route, also from those left out: which are used here can change
// while the tunnel is up.
func configuration(t *tunnel.Tunnel) (string, error) {
	private, err := hexKey(t.PrivateKey)
	if err != nil {
		return "", err
	}
	peer, err := hexKey(t.PeerKey)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	fmt.Fprintf(&b, "private_key=%s\nreplace_peers=true\npublic_key=%s\nendpoint=%s\npersistent_keepalive_interval=%d\nreplace_allowed_ips=true\n",
		private, peer, t.Endpoint, keepalive)
	for _, r := range t.Routes {
		fmt.Fprintf(&b, "allowed_ip=%s\n", r)
	}
	return b.String(), nil
}

func hexKey(s string) (string, error) {
	b, err := base64.StdEncoding.Strict().DecodeString(s)
	if err != nil {
		return "", errors.New("a key is not a WireGuard key")
	}
	return hex.EncodeToString(b), nil
}

// lastHandshake is the zero time before the gateway's first answer.
func lastHandshake(dev *device.Device) (time.Time, error) {
	conf, err := dev.IpcGet()
	if err != nil {
		return time.Time{}, errors.New("WireGuard does not report its state")
	}
	var sec, nsec int64
	for line := range strings.SplitSeq(conf, "\n") {
		k, v, _ := strings.Cut(line, "=")
		switch k {
		case "last_handshake_time_sec":
			sec, _ = strconv.ParseInt(v, 10, 64)
		case "last_handshake_time_nsec":
			nsec, _ = strconv.ParseInt(v, 10, 64)
		}
	}
	if sec == 0 && nsec == 0 {
		return time.Time{}, nil
	}
	return time.Unix(sec, nsec), nil
}
