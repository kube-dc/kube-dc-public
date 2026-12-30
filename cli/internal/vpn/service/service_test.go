package service

import (
	"bytes"
	"context"
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/netip"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"golang.zx2c4.com/wireguard/conn"
	"golang.zx2c4.com/wireguard/device"
	"golang.zx2c4.com/wireguard/tun"
	"golang.zx2c4.com/wireguard/tun/tuntest"

	"github.com/shalb/kube-dc/cli/internal/vpn/tunnel"
)

// fakeSystem has a real WireGuard device on an interface that is a channel.
type fakeSystem struct {
	mu        sync.Mutex
	forbidden bool
	on        tunnel.Networks
	links     []*fakeLink
	routesErr error
	names     func(context.Context) error // what SetNames does
}

type fakeLink struct {
	system *fakeSystem
	tun    *tuntest.ChannelTUN
	routes []netip.Prefix
	zones  []string
	closed bool
}

func (f *fakeSystem) Account(net.Conn) (string, error) { return "1000", nil }

func (f *fakeSystem) Authorize(context.Context, net.Conn) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.forbidden {
		return &tunnel.Error{Code: tunnel.CodeForbidden, Message: "no"}
	}
	return nil
}

func (f *fakeSystem) Networks(context.Context, string) (tunnel.Networks, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.on, nil
}

func (f *fakeSystem) forbid(v bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.forbidden = v
}

func (f *fakeSystem) join(p string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.on = tunnel.Networks{Local: []tunnel.Network{{Prefix: netip.MustParsePrefix(p), Interface: "wlan0"}}}
}

func (f *fakeSystem) Open(int) (Link, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	l := &fakeLink{system: f, tun: tuntest.NewChannelTUN()}
	f.links = append(f.links, l)
	return l, nil
}

func (f *fakeSystem) last() (routes []netip.Prefix, zones []string, closed bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.links) == 0 {
		return nil, nil, false
	}
	l := f.links[len(f.links)-1]
	return l.routes, l.zones, l.closed
}

func (l *fakeLink) Name() string        { return "vpn0" }
func (l *fakeLink) Device() tun.Device  { return l.tun.TUN() }
func (l *fakeLink) Up(netip.Addr) error { return nil }
func (l *fakeLink) SetRoutes(r []netip.Prefix) error {
	l.system.mu.Lock()
	defer l.system.mu.Unlock()
	l.routes = r
	return l.system.routesErr
}
func (l *fakeLink) SetNames(ctx context.Context, _ netip.Addr, z []string) (bool, error) {
	if l.system.names != nil {
		return false, l.system.names(ctx)
	}
	l.system.mu.Lock()
	defer l.system.mu.Unlock()
	l.zones = z
	return true, nil
}
func (l *fakeLink) Close() error {
	l.system.mu.Lock()
	defer l.system.mu.Unlock()
	l.closed = true
	return nil
}

func keyPair(t *testing.T) (private, public string) {
	t.Helper()
	k, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return base64.StdEncoding.EncodeToString(k.Bytes()), base64.StdEncoding.EncodeToString(k.PublicKey().Bytes())
}

func description(t *testing.T) *tunnel.Tunnel {
	private, _ := keyPair(t)
	_, peer := keyPair(t)
	return &tunnel.Tunnel{
		PrivateKey: private, PeerKey: peer, Endpoint: netip.MustParseAddrPort("203.0.113.7:51820"),
		Address: netip.MustParseAddr("172.29.0.2"), Gateway: netip.MustParseAddr("172.29.0.1"),
		Routes: []netip.Prefix{netip.MustParsePrefix("172.29.0.1/32"), netip.MustParsePrefix("10.0.10.0/24")},
		Zones:  []string{"acme-dev.svc.cluster.local"},
	}
}

type harness struct {
	t      *testing.T
	system *fakeSystem
	socket string
	log    *bytes.Buffer
	done   chan error
	stop   context.CancelFunc
}

func start(t *testing.T, idle time.Duration) *harness {
	t.Helper()
	h := &harness{t: t, system: &fakeSystem{}, socket: filepath.Join(t.TempDir(), "s"), log: &bytes.Buffer{}, done: make(chan error, 1)}
	ln, err := net.Listen("unix", h.socket)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	h.stop = cancel
	s := &Server{System: h.system, Log: log.New(h.log, "", 0), Idle: idle}
	go func() { h.done <- s.Serve(ctx, ln) }()
	return h
}

// end stops the service and returns what it logged.
func (h *harness) end() string {
	h.t.Helper()
	h.stop()
	select {
	case err := <-h.done:
		if err != nil {
			h.t.Fatal(err)
		}
	case <-time.After(10 * time.Second):
		h.t.Fatal("the service did not end")
	}
	return h.log.String()
}

func (h *harness) send(line string) (net.Conn, *tunnel.Reader) {
	h.t.Helper()
	c, err := net.Dial("unix", h.socket)
	if err != nil {
		h.t.Fatal(err)
	}
	h.t.Cleanup(func() { _ = c.Close() })
	_ = c.SetDeadline(time.Now().Add(20 * time.Second))
	if _, err := io.WriteString(c, line+"\n"); err != nil {
		h.t.Fatal(err)
	}
	return c, tunnel.NewReader(c)
}

func (h *harness) ask(tun *tunnel.Tunnel) (net.Conn, *tunnel.Reader) {
	h.t.Helper()
	var b strings.Builder
	if err := tunnel.Write(&b, tunnel.Request{Version: tunnel.Version, Tunnel: tun}); err != nil {
		h.t.Fatal(err)
	}
	return h.send(strings.TrimSpace(b.String()))
}

func next(t *testing.T, r *tunnel.Reader) tunnel.Event {
	t.Helper()
	var e tunnel.Event
	if err := r.Next(&e); err != nil {
		t.Fatal(err)
	}
	return e
}

func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		if ok() {
			return
		}
	}
	t.Fatal("not in time: " + what)
}

func TestRefusals(t *testing.T) {
	ok := description(t)
	hostile := *ok
	hostile.Routes = append(slices.Clone(ok.Routes), netip.MustParsePrefix("0.0.0.0/0"))
	for name, tc := range map[string]struct {
		line      string
		tun       *tunnel.Tunnel
		forbidden bool
		on        string
		code      string
	}{
		"another version":                  {line: `{"version":2,"script":"x"}`, code: tunnel.CodeVersion},
		"no version":                       {line: `{"tunnel":{}}`, code: tunnel.CodeVersion},
		"a question, not at this computer": {line: `{}`, forbidden: true, code: tunnel.CodeForbidden},
		"not a message":                    {line: `hello`, code: tunnel.CodeInvalid},
		"no tunnel":                        {line: `{"version":1}`, code: tunnel.CodeInvalid},
		"a default route":                  {tun: &hostile, code: tunnel.CodeInvalid},
		"not at this computer":             {tun: ok, forbidden: true, code: tunnel.CodeForbidden},
		"the network is the VPN's":         {tun: ok, on: "172.29.0.0/16", code: tunnel.CodeNoRoute},
	} {
		t.Run(name, func(t *testing.T) {
			h := start(t, 0)
			h.system.forbid(tc.forbidden)
			if tc.on != "" {
				h.system.join(tc.on)
			}
			var r *tunnel.Reader
			if tc.tun != nil {
				_, r = h.ask(tc.tun)
			} else {
				_, r = h.send(tc.line)
			}
			if e := next(t, r); e.Error == nil || e.Error.Code != tc.code || e.Error.Message == "" {
				t.Fatalf("got %+v, want %s", e, tc.code)
			}
			var e tunnel.Event
			if err := r.Next(&e); err != io.EOF {
				t.Fatalf("the connection stays open: %v", err)
			}
			h.end()
			if len(h.system.links) != 0 {
				t.Fatal("an interface was made")
			}
		})
	}
}

func TestTunnelLivesAsLongAsItsCaller(t *testing.T) {
	h := start(t, 0)
	d := description(t)
	c, r := h.ask(d)
	e := next(t, r)
	if e.Up == nil || e.Up.Interface != "vpn0" || !e.Up.Names || !slices.Equal(e.Up.Routes, d.Routes) || e.Version != tunnel.Version {
		t.Fatalf("got %+v", e)
	}
	if routes, zones, closed := h.system.last(); !slices.Equal(routes, d.Routes) || !slices.Equal(zones, d.Zones) || closed {
		t.Fatalf("routes %v, zones %v, closed %v", routes, zones, closed)
	}
	// A second caller is refused and the first keeps its tunnel.
	_, r2 := h.ask(description(t))
	if e := next(t, r2); e.Error == nil || e.Error.Code != tunnel.CodeBusy {
		t.Fatalf("got %+v", e)
	}
	if _, _, closed := h.system.last(); closed {
		t.Fatal("the second caller ended the first one's tunnel")
	}
	_ = c.Close()
	eventually(t, "the interface is gone", func() bool { _, _, closed := h.system.last(); return closed })
	// And the next caller gets one.
	eventually(t, "a new tunnel", func() bool {
		_, r := h.ask(description(t))
		return next(t, r).Up != nil
	})
	if out := h.end(); strings.Contains(out, d.PrivateKey) {
		t.Fatal("the private key is in the log")
	}
	if _, _, closed := h.system.last(); !closed {
		t.Fatal("the service ended and left an interface")
	}
}

func TestHello(t *testing.T) {
	h := start(t, 0)
	c, err := net.Dial("unix", h.socket)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if v, err := tunnel.Hello(c); v != tunnel.Version || err != nil {
		t.Fatalf("version %d, %v", v, err)
	}
	h.end()
}

func TestFailedSetupLeavesNothing(t *testing.T) {
	h := start(t, 0)
	h.system.mu.Lock()
	h.system.routesErr = errors.New("file exists")
	h.system.mu.Unlock()
	_, r := h.ask(description(t))
	if e := next(t, r); e.Error == nil || e.Error.Code != tunnel.CodeSystem {
		t.Fatalf("got %+v", e)
	}
	h.end()
	if _, _, closed := h.system.last(); !closed {
		t.Fatal("the interface is left")
	}
}

func TestIdleServiceEnds(t *testing.T) {
	h := start(t, 300*time.Millisecond)
	c, r := h.ask(description(t))
	if next(t, r).Up == nil {
		t.Fatal("not up")
	}
	select {
	case <-h.done:
		t.Fatal("the service ended with a tunnel up")
	case <-time.After(700 * time.Millisecond):
	}
	_ = c.Close()
	select {
	case err := <-h.done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the idle service did not end")
	}
}

func TestAnotherNetwork(t *testing.T) {
	defer func(d time.Duration) { networkInterval = d }(networkInterval)
	networkInterval = 20 * time.Millisecond
	h := start(t, 0)
	_, r := h.ask(description(t))
	next(t, r)
	h.system.join("10.0.10.0/24")
	e := next(t, r)
	if e.Up == nil || len(e.Up.Routes) != 1 || len(e.Up.Skipped) != 1 || e.Up.Skipped[0].Reason != tunnel.ReasonLocalNetwork {
		t.Fatalf("got %+v", e.Up)
	}
	h.system.join("192.168.1.0/24")
	if e := next(t, r); e.Up == nil || len(e.Up.Routes) != 2 || len(e.Up.Skipped) != 0 {
		t.Fatalf("got %+v", e.Up)
	}
	// Another person takes the computer over.
	h.system.forbid(true)
	if e := next(t, r); e.Error == nil || e.Error.Code != tunnel.CodeForbidden {
		t.Fatalf("got %+v", e)
	}
	eventually(t, "the interface is gone", func() bool { _, _, closed := h.system.last(); return closed })
	h.end()
}

// A real WireGuard peer on this computer answers the handshake.
func TestHandshake(t *testing.T) {
	defer func(d time.Duration) { peerInterval = d }(peerInterval)
	peerInterval = 20 * time.Millisecond
	private, public := keyPair(t)
	peerPrivate, peerPublic := keyPair(t)
	peer := device.NewDevice(tuntest.NewChannelTUN().TUN(), conn.NewDefaultBind(), device.NewLogger(device.LogLevelSilent, ""))
	defer peer.Close()
	hexOf := func(s string) string {
		h, err := hexKey(s)
		if err != nil {
			t.Fatal(err)
		}
		return h
	}
	if err := peer.IpcSet(fmt.Sprintf("private_key=%s\npublic_key=%s\nallowed_ip=172.29.0.2/32\n", hexOf(peerPrivate), hexOf(public))); err != nil {
		t.Fatal(err)
	}
	if err := peer.Up(); err != nil {
		t.Fatal(err)
	}
	conf, err := peer.IpcGet()
	if err != nil {
		t.Fatal(err)
	}
	_, port, _ := strings.Cut(conf, "listen_port=")
	port, _, _ = strings.Cut(port, "\n")

	d := description(t)
	d.PrivateKey, d.PeerKey, d.Endpoint = private, peerPublic, netip.MustParseAddrPort("127.0.0.1:"+port)
	events := make(chan tunnel.Event, 100)
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	done := make(chan error, 1)
	s := &Server{System: &fakeSystem{}, Log: log.New(io.Discard, "", 0)}
	go func() {
		done <- s.run(ctx, d, func() error { return nil }, func(e tunnel.Event) error { events <- e; return nil })
	}()
	for e := range events {
		if e.Handshake != nil {
			if time.Since(*e.Handshake).Abs() > time.Minute {
				t.Fatalf("handshake at %v", e.Handshake)
			}
			break
		}
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// A caller that goes away while its tunnel is set up ends the setup.
func TestCallerLeavesDuringSetup(t *testing.T) {
	h := start(t, 0)
	began := make(chan struct{})
	h.system.names = func(ctx context.Context) error {
		close(began)
		<-ctx.Done()
		return ctx.Err()
	}
	c, _ := h.ask(description(t))
	<-began
	_ = c.Close()
	eventually(t, "the interface is gone", func() bool { _, _, closed := h.system.last(); return closed })
	if out := h.end(); strings.Contains(out, "refused") {
		t.Fatalf("logged %q", out)
	}
}

// One account cannot take every place, and what it has is given back.
func TestConnectionsOfOneAccount(t *testing.T) {
	h := start(t, 0)
	var held []net.Conn
	for range maxPerAccount {
		c, err := net.Dial("unix", h.socket)
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
		held = append(held, c)
	}
	hello := func() error {
		c, err := net.Dial("unix", h.socket)
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
		_, err = tunnel.Hello(c)
		return err
	}
	eventually(t, "the next one is closed", func() bool { return hello() != nil })
	_ = held[0].Close()
	eventually(t, "a place is free again", func() bool { return hello() == nil })
	h.end()
}

type failingListener struct {
	net.Listener
	left int
}

func (l *failingListener) Accept() (net.Conn, error) {
	if l.left > 0 {
		l.left--
		return nil, syscall.EMFILE
	}
	return l.Listener.Accept()
}

func TestAcceptFailsForAWhile(t *testing.T) {
	socket := filepath.Join(t.TempDir(), "s")
	ln, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	s := &Server{System: &fakeSystem{}, Log: log.New(io.Discard, "", 0)}
	go func() { done <- s.Serve(ctx, &failingListener{ln, 3}) }()
	c, err := net.Dial("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(10 * time.Second))
	if _, err := tunnel.Hello(c); err != nil {
		t.Fatal(err)
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}
