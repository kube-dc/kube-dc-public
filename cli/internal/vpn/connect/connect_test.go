package connect

import (
	"cmp"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/shalb/kube-dc/cli/internal/backend"
	"github.com/shalb/kube-dc/cli/internal/vpn/tunnel"
)

// cloud is the VPN API with a limit of one device per person.
type cloud struct {
	mu       sync.Mutex
	gateways []backend.VPNGateway
	devices  map[string]string // id: public key
	made     int
	life     time.Duration
	renewed  int
	slow     time.Duration // how long a renewal takes
	down     error         // answers to everything
	keeps    error         // answers to a revocation
	blind    error         // answers to the list of gateways
	answers  chan struct{} // a registration is answered when it closes
	badHost  bool
}

func newCloud() *cloud {
	return &cloud{life: time.Hour, devices: map[string]string{}, gateways: []backend.VPNGateway{gateway("main")}}
}

func gateway(name string) backend.VPNGateway {
	return backend.VPNGateway{Name: name, Engines: []string{"wireguard"}, Phase: "Ready", ReachKnown: true,
		Projects: []backend.VPNProject{{Name: "dev", CIDR: "10.0.10.0/24", DNSZone: "acme-dev.svc.cluster.local"}}}
}

func (c *cloud) set(f func()) { c.mu.Lock(); defer c.mu.Unlock(); f() }

func (c *cloud) ids() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	var out []string
	for id := range c.devices {
		out = append(out, id)
	}
	return out
}

func (c *cloud) Gateways(context.Context) ([]backend.VPNGateway, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return slices.Clone(c.gateways), cmp.Or(c.blind, c.down)
}

func (c *cloud) Register(_ context.Context, r backend.VPNRegisterRequest) (*backend.VPNRegistration, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.down != nil {
		return nil, c.down
	}
	if len(c.devices) > 0 {
		return nil, &backend.VPNError{Status: 409, Code: "DeviceLimit", Message: "You have a device already."}
	}
	if r.Kind != "app" || r.Engine != "wireguard" || r.WireGuardPublicKey == "" {
		return nil, &backend.VPNError{Status: 400, Code: "Invalid", Message: fmt.Sprintf("%+v", r)}
	}
	c.made++
	id := fmt.Sprintf("main-%d", c.made)
	c.devices[id] = r.WireGuardPublicKey
	if c.answers != nil {
		c.mu.Unlock()
		<-c.answers
		c.mu.Lock()
	}
	host := "gw.example.com"
	if c.badHost {
		host = "10.0.10.4"
	}
	return &backend.VPNRegistration{
		Device: backend.VPNDevice{ID: id, ExpiresAt: time.Now().Add(c.life).Format(time.RFC3339Nano)},
		Connection: backend.VPNConnection{Engine: "wireguard", Host: host, Port: 51820, TunnelAddress: "172.29.0.2", GatewayAddress: "172.29.0.1",
			ServerPublicKey: base64.StdEncoding.EncodeToString(slices.Repeat([]byte{7}, 32)), MTU: 1240,
			Routes: []string{"172.29.0.1/32", "10.0.10.0/24", "10.96.0.0/12"}, DNSZones: []string{"acme-dev.svc.cluster.local"},
			Projects: c.gateways[0].Projects},
	}, nil
}

func (c *cloud) Renew(_ context.Context, id string) (*backend.VPNDevice, error) {
	time.Sleep(c.slow)
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.down != nil {
		return nil, c.down
	}
	if _, ok := c.devices[id]; !ok {
		return nil, &backend.VPNError{Status: 404, Code: "NotFound", Message: "The device was not found."}
	}
	c.renewed++
	return &backend.VPNDevice{ID: id, ExpiresAt: time.Now().Add(c.life).Format(time.RFC3339Nano)}, nil
}

func (c *cloud) Revoke(_ context.Context, id string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := cmp.Or(c.keeps, c.down); err != nil {
		return err
	}
	if _, ok := c.devices[id]; !ok {
		return &backend.VPNError{Status: 404, Code: "NotFound", Message: "The device was not found."}
	}
	delete(c.devices, id)
	return nil
}

// local is the VPN service of this computer.
type local struct {
	again    time.Duration // the gateway answers once more after this
	t        *testing.T
	mu       sync.Mutex
	tunnels  []tunnel.Tunnel
	conns    []net.Conn
	missing  bool
	refuse   *tunnel.Error
	silent   bool // the gateway does not answer
	skipped  []tunnel.Skipped
	handover func(n int) bool // whether the n-th tunnel's gateway answers
}

func (l *local) set(f func()) { l.mu.Lock(); defer l.mu.Unlock(); f() }

func (l *local) dial(context.Context) (net.Conn, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.missing {
		return nil, errors.New("no such file")
	}
	here, there := net.Pipe()
	go l.serve(there)
	return here, nil
}

func (l *local) serve(c net.Conn) {
	var r tunnel.Request
	if tunnel.NewReader(c).Next(&r) != nil {
		return
	}
	if r == (tunnel.Request{}) {
		_ = tunnel.Write(c, tunnel.Event{Version: 1})
		return
	}
	if err := r.Tunnel.Validate(); err != nil {
		l.t.Errorf("the service would refuse: %v", err)
	}
	l.mu.Lock()
	refuse, skipped := l.refuse, l.skipped
	if refuse == nil {
		l.tunnels = append(l.tunnels, *r.Tunnel)
		l.conns = append(l.conns, c)
	}
	answers := !l.silent && (l.handover == nil || l.handover(len(l.tunnels)))
	l.mu.Unlock()
	if refuse != nil {
		_ = tunnel.Write(c, tunnel.Event{Version: 1, Error: refuse})
		_ = c.Close()
		return
	}
	_ = tunnel.Write(c, tunnel.Event{Version: 1, Up: &tunnel.Up{Interface: "vpn0", Names: true, Skipped: skipped}})
	if answers {
		now := time.Now()
		_ = tunnel.Write(c, tunnel.Event{Version: 1, Handshake: &now})
		if l.again > 0 {
			time.Sleep(l.again)
			now := time.Now().Add(time.Hour)
			_ = tunnel.Write(c, tunnel.Event{Version: 1, Handshake: &now})
		}
	}
}

func (l *local) count() int { l.mu.Lock(); defer l.mu.Unlock(); return len(l.tunnels) }

type memory struct {
	mu  sync.Mutex
	ids []string
}

func (m *memory) Read() []string { m.mu.Lock(); defer m.mu.Unlock(); return slices.Clone(m.ids) }
func (m *memory) Add(id string)  { m.mu.Lock(); defer m.mu.Unlock(); m.ids = append(m.ids, id) }
func (m *memory) Remove(id string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.ids = slices.DeleteFunc(m.ids, func(have string) bool { return have == id })
}

type run struct {
	t      *testing.T
	cloud  *cloud
	local  *local
	left   *memory
	c      *Connector
	mu     sync.Mutex
	seen   []Status
	cancel context.CancelFunc
	done   chan error
}

func prepare(t *testing.T) *run {
	r := &run{t: t, cloud: newCloud(), local: &local{t: t}, left: &memory{}, done: make(chan error, 1)}
	r.c = &Connector{API: r.cloud, Organization: "acme", Device: "laptop", Leftover: r.left, Dial: r.local.dial,
		Resolve: func(context.Context, string) ([]netip.Addr, error) {
			return []netip.Addr{netip.MustParseAddr("2001:db8::7"), netip.MustParseAddr("203.0.113.7")}, nil
		},
		Report: func(s Status, _ Setup) { r.mu.Lock(); defer r.mu.Unlock(); r.seen = append(r.seen, s) },
		timing: timing{tick: 5 * time.Millisecond, answer: 300 * time.Millisecond, wake: 5 * time.Second, poll: 10 * time.Millisecond,
			silent: time.Hour, recover: 50 * time.Millisecond, retry: 10 * time.Millisecond, retryMax: 50 * time.Millisecond, request: 2 * time.Second, revoke: time.Second},
	}
	return r
}

func (r *run) start() {
	ctx, cancel := context.WithCancel(r.t.Context())
	r.cancel = cancel
	go func() { r.done <- r.c.Run(ctx) }()
}

func (r *run) statuses() []Status { r.mu.Lock(); defer r.mu.Unlock(); return slices.Clone(r.seen) }

func (r *run) states() []string {
	var out []string
	for _, s := range r.statuses() {
		if len(out) == 0 || out[len(out)-1] != s.State {
			out = append(out, s.State)
		}
	}
	return out
}

func (r *run) until(what string, ok func() bool) {
	r.t.Helper()
	for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(2 * time.Millisecond) {
		if ok() {
			return
		}
	}
	r.t.Fatalf("not in time: %s; states %v", what, r.states())
}

func (r *run) connected(times int) {
	r.t.Helper()
	r.until(fmt.Sprintf("connected %d times", times), func() bool {
		n := 0
		for _, s := range r.states() {
			if s == StateConnected {
				n++
			}
		}
		return n >= times
	})
}

func (r *run) end() error {
	r.t.Helper()
	select {
	case err := <-r.done:
		return err
	case <-time.After(10 * time.Second):
		r.t.Fatalf("does not end; states %v", r.states())
		return nil
	}
}

func (r *run) failed(code string) {
	r.t.Helper()
	var e *Error
	if err := r.end(); !errors.As(err, &e) || e.Code != code || e.Message == "" {
		r.t.Fatalf("ended with %v, want %s", err, code)
	}
	all := r.statuses()
	if last := all[len(all)-1]; last.State != StateFailed || last.Error == nil || last.Error.Code != code {
		r.t.Fatalf("the last status is %+v", last)
	}
}

func TestConnect(t *testing.T) {
	r := prepare(t)
	r.local.skipped = []tunnel.Skipped{{Route: netip.MustParsePrefix("10.0.10.0/24"), Reason: tunnel.ReasonLocalNetwork, Network: "10.0.10.0/24 on wlan0"}}
	r.start()
	r.connected(1)
	got := r.statuses()[len(r.statuses())-1]
	if got.Gateway != "main" || got.Interface != "vpn0" || !got.Names || got.ExpiresAt == "" || len(got.Projects) != 1 ||
		len(got.LeftOut) != 1 || got.LeftOut[0].Project != "dev" || got.LeftOut[0].Reason != tunnel.ReasonLocalNetwork {
		t.Fatalf("got %+v", got)
	}
	tun := r.local.tunnels[0]
	if tun.Endpoint.String() != "203.0.113.7:51820" || !slices.Contains(tun.Zones, "acme-dev.svc") || tun.MTU != 1240 {
		t.Fatalf("got %v %v %v", tun.Endpoint, tun.Zones, tun.MTU)
	}
	if ids := r.left.Read(); !slices.Equal(ids, []string{"main-1"}) {
		t.Fatalf("the devices kept for a crash are %q", ids)
	}
	r.cancel()
	if err := r.end(); err != nil {
		t.Fatal(err)
	}
	if want := []string{StateRegistering, StateConnecting, StateConnected, StateDisconnected}; !slices.Equal(r.states(), want) {
		t.Fatalf("states %v, want %v", r.states(), want)
	}
	if ids := r.cloud.ids(); len(ids) != 0 || len(r.left.Read()) != 0 {
		t.Fatalf("devices %v and %q are left", ids, r.left.Read())
	}
	for _, s := range r.statuses() {
		if b, _ := json.Marshal(s); strings.Contains(string(b), tun.PrivateKey) {
			t.Fatal("the key is in the output")
		}
	}
}

func TestChooseGateway(t *testing.T) {
	unreachable := gateway("other")
	unreachable.Projects = nil
	openvpn := gateway("tcp")
	openvpn.Engines = []string{"openvpn"}
	for name, tc := range map[string]struct {
		gateways []backend.VPNGateway
		want     string
		code     string
	}{
		"none":              {nil, "", CodeNoGateway},
		"none for me":       {[]backend.VPNGateway{unreachable}, "", CodeNoGateway},
		"another name":      {[]backend.VPNGateway{gateway("main")}, "nope", CodeNoGateway},
		"two":               {[]backend.VPNGateway{gateway("main"), gateway("lab")}, "", CodeChooseGateway},
		"OpenVPN only":      {[]backend.VPNGateway{openvpn}, "", CodeEngine},
		"the only for me":   {[]backend.VPNGateway{gateway("main"), unreachable}, "", ""},
		"the one asked for": {[]backend.VPNGateway{gateway("main"), gateway("lab")}, "main", ""},
	} {
		t.Run(name, func(t *testing.T) {
			r := prepare(t)
			r.cloud.gateways, r.c.Gateway = tc.gateways, tc.want
			r.start()
			if tc.code != "" {
				r.failed(tc.code)
				if r.cloud.made != 0 {
					t.Fatal("a device was made")
				}
				return
			}
			r.connected(1)
			r.cancel()
			_ = r.end()
		})
	}
}

func TestFailures(t *testing.T) {
	for name, tc := range map[string]struct {
		change func(*run)
		code   string
	}{
		"no service":           {func(r *run) { r.local.missing = true }, CodeServiceMissing},
		"another version":      {func(r *run) { r.local.refuse = &tunnel.Error{Code: tunnel.CodeVersion, Message: "old"} }, tunnel.CodeVersion},
		"busy":                 {func(r *run) { r.local.refuse = &tunnel.Error{Code: tunnel.CodeBusy, Message: "busy"} }, tunnel.CodeBusy},
		"UDP is blocked":       {func(r *run) { r.local.silent = true }, CodeNoAnswer},
		"no network":           {func(r *run) { r.cloud.down = errors.New("dial tcp: no route to host") }, CodeUnreachable},
		"signed out":           {func(r *run) { r.cloud.down = failure(CodeSignIn, "Sign in.") }, CodeSignIn},
		"the API says 401":     {func(r *run) { r.cloud.down = &backend.VPNError{Status: 401, Message: "no"} }, CodeSignIn},
		"too many devices":     {func(r *run) { r.cloud.devices["phone"] = "x" }, "DeviceLimit"},
		"an unusable answer":   {func(r *run) { r.cloud.badHost = true }, CodeUnexpected},
		"the clock is far off": {func(r *run) { r.cloud.life = -time.Hour }, CodeUnexpected},
		"the service is broken": {func(r *run) {
			r.local.handover = func(int) bool { _ = r.local.conns[len(r.local.conns)-1].Close(); return false }
		}, CodeServiceEnded},
	} {
		t.Run(name, func(t *testing.T) {
			r := prepare(t)
			tc.change(r)
			r.start()
			r.failed(tc.code)
			if ids := r.cloud.ids(); slices.ContainsFunc(ids, func(id string) bool { return strings.HasPrefix(id, "main-") }) {
				t.Fatalf("devices are left: %v", ids)
			}
		})
	}
}

func TestLeftoverOfACrash(t *testing.T) {
	r := prepare(t)
	r.cloud.devices["main-0"] = "old"
	r.left.Add("main-0")
	r.start()
	r.connected(1)
	r.cancel()
	_ = r.end()
}

// Only the cloud's word that a device is gone makes it forgotten.
func TestRevocationFails(t *testing.T) {
	for name, keeps := range map[string]error{
		"no network":  errors.New("timeout"),
		"signed out":  failure(CodeSignIn, "Sign in."),
		"API refuses": &backend.VPNError{Status: 403, Code: "Forbidden", Message: "no"},
	} {
		t.Run(name, func(t *testing.T) {
			r := prepare(t)
			r.start()
			r.connected(1)
			r.cloud.set(func() { r.cloud.keeps = keeps })
			r.cancel()
			_ = r.end()
			if ids := r.left.Read(); !slices.Equal(ids, []string{"main-1"}) {
				t.Fatalf("kept %q", ids)
			}
		})
	}
}

// The device's place is still taken while the new one is made: it waits.
func TestPlaceNotFreeYet(t *testing.T) {
	r := prepare(t)
	r.cloud.life = 300 * time.Millisecond
	r.start()
	r.connected(1)
	r.cloud.set(func() {
		r.cloud.devices["main-0"] = "old"
		delete(r.cloud.devices, "main-1")
		r.cloud.keeps, r.cloud.life = errors.New("timeout"), time.Hour
	})
	r.left.Add("main-0")
	r.until("reconnecting", func() bool { return slices.Contains(r.states(), StateReconnecting) })
	time.Sleep(100 * time.Millisecond)
	r.cloud.set(func() { r.cloud.keeps = nil })
	r.connected(2)
	r.cancel()
	_ = r.end()
}

func TestWaking(t *testing.T) {
	r := prepare(t)
	r.cloud.gateways[0].Phase = "Sleeping"
	r.local.silent = true
	r.start()
	r.until("waking", func() bool { return slices.Contains(r.states(), StateWaking) })
	// A failed look at it says nothing.
	r.cloud.set(func() { r.cloud.blind = errors.New("timeout") })
	time.Sleep(r.c.timing.answer)
	r.cloud.set(func() { r.cloud.blind = nil })
	// Longer than an awake gateway may take.
	time.Sleep(2 * r.c.timing.answer)
	if s := r.states(); s[len(s)-1] != StateWaking {
		t.Fatalf("states %v", s)
	}
	r.cloud.set(func() { r.cloud.gateways[0].Phase = "Ready" })
	r.until("connecting", func() bool { return slices.Contains(r.states(), StateConnecting) })
	r.failed(CodeNoAnswer)
}

func TestRenewal(t *testing.T) {
	r := prepare(t)
	r.cloud.life = 400 * time.Millisecond
	r.start()
	r.until("renewed three times", func() bool { r.cloud.mu.Lock(); defer r.cloud.mu.Unlock(); return r.cloud.renewed >= 3 })
	if r.local.count() != 1 || r.cloud.made != 1 {
		t.Fatal("a renewal must not touch the tunnel")
	}
	// A short outage of the API does not either.
	r.cloud.set(func() { r.cloud.down = errors.New("timeout"); r.cloud.life = time.Hour })
	time.Sleep(300 * time.Millisecond)
	r.cloud.set(func() { r.cloud.down = nil })
	r.until("renewed again", func() bool { r.cloud.mu.Lock(); defer r.cloud.mu.Unlock(); return r.cloud.renewed >= 4 })
	if r.local.count() != 1 {
		t.Fatal("the outage ended the tunnel")
	}
	r.cancel()
	_ = r.end()
}

// The device ended, as after a long sleep: a new one, with a new key.
func TestDeviceEnded(t *testing.T) {
	r := prepare(t)
	r.cloud.life = 300 * time.Millisecond
	r.start()
	r.connected(1)
	r.cloud.set(func() { clear(r.cloud.devices); r.cloud.life = time.Hour })
	r.connected(2)
	if r.cloud.made != 2 || r.local.tunnels[0].PrivateKey == r.local.tunnels[1].PrivateKey {
		t.Fatalf("%d devices, the same key: %v", r.cloud.made, r.local.tunnels[0].PrivateKey == r.local.tunnels[1].PrivateKey)
	}
	r.cancel()
	_ = r.end()
}

func TestServiceRestarts(t *testing.T) {
	r := prepare(t)
	r.start()
	r.connected(1)
	r.local.set(func() { _ = r.local.conns[0].Close() })
	r.connected(2)
	if r.cloud.made != 1 {
		t.Fatal("the device was replaced")
	}
	r.cancel()
	_ = r.end()
}

// The gateway stops answering, as after a change of network: the tunnel is
// opened again until it does, with the same device and key.
func TestSilentGateway(t *testing.T) {
	r := prepare(t)
	r.c.timing.silent = 100 * time.Millisecond
	r.local.handover = func(n int) bool { return n != 2 }
	r.start()
	r.connected(2)
	if r.cloud.renewed == 0 || r.cloud.made != 1 || r.local.tunnels[0].PrivateKey != r.local.tunnels[2].PrivateKey {
		t.Fatalf("%d renewals, %d devices", r.cloud.renewed, r.cloud.made)
	}
	for _, s := range r.statuses() {
		if s.State == StateReconnecting && (s.Interface != "" || s.Names) {
			t.Fatalf("a lost connection has %+v", s)
		}
	}
	r.cancel()
	_ = r.end()
}

// The whole network is away for a while.
func TestOutage(t *testing.T) {
	r := prepare(t)
	r.c.timing.silent = 100 * time.Millisecond
	r.local.handover = func(n int) bool { return n == 1 }
	r.start()
	r.connected(1)
	r.cloud.set(func() { r.cloud.down = errors.New("no route to host") })
	time.Sleep(time.Second)
	r.local.set(func() { r.local.handover = nil })
	r.cloud.set(func() { r.cloud.down = nil })
	r.connected(2)
	if r.cloud.made != 1 {
		t.Fatalf("%d devices", r.cloud.made)
	}
	r.cancel()
	_ = r.end()
}

// Only a registration tells everything about a gateway that has moved.
func TestGatewayMoved(t *testing.T) {
	r := prepare(t)
	r.c.timing.silent = 100 * time.Millisecond
	r.local.handover = func(n int) bool { return n != 2 }
	r.start()
	r.connected(1)
	r.cloud.set(func() { r.cloud.gateways[0].Endpoint = &backend.VPNEndpoint{Host: "new.example.com"} })
	r.connected(2)
	if r.cloud.made != 2 {
		t.Fatalf("%d devices", r.cloud.made)
	}
	r.cancel()
	_ = r.end()
}

// A service that takes the connection and says nothing.
func TestCancelDuringHello(t *testing.T) {
	r := prepare(t)
	r.c.timing.request = time.Minute
	dialed := make(chan struct{})
	r.c.Dial = func(context.Context) (net.Conn, error) {
		here, there := net.Pipe()
		go func() { _, _ = io.Copy(io.Discard, there) }()
		close(dialed)
		return here, nil
	}
	r.start()
	<-dialed
	r.cancel()
	if err := r.end(); err != nil {
		t.Fatal(err)
	}
}

func TestAccessTakenAway(t *testing.T) {
	r := prepare(t)
	r.cloud.life = 300 * time.Millisecond
	r.start()
	r.connected(1)
	r.cloud.set(func() { r.cloud.down = &backend.VPNError{Status: 403, Code: "NoProject", Message: "No Project."} })
	r.failed("NoProject")
}

func TestFolder(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "vpn")
	f, err := OpenFolder(dir, "https://a", "acme")
	if err != nil {
		t.Fatal(err)
	}
	var e *Error
	if _, err := OpenFolder(dir, "https://a", "acme"); !errors.As(err, &e) || e.Code != CodeAlready {
		t.Fatalf("got %v", err)
	}
	f.Add("main-1")
	f.Add("main-2")
	_ = f.Close()
	// Another cloud cannot revoke them, and does not forget them.
	if f, err = OpenFolder(dir, "https://b", "acme"); err != nil || len(f.Read()) != 0 {
		t.Fatalf("%v, %q", err, f.Read())
	}
	f.Add("lab-1")
	f.Remove("lab-1")
	_ = f.Close()
	if f, err = OpenFolder(dir, "https://a", "acme"); err != nil || !slices.Equal(f.Read(), []string{"main-1", "main-2"}) {
		t.Fatalf("%v, %q", err, f.Read())
	}
	f.Remove("main-1")
	f.Remove("main-2")
	_ = f.Close()
	if left, err := os.ReadDir(dir); err != nil || len(left) != 1 {
		t.Fatalf("left %v, %v", left, err)
	}
}

func TestFindRunning(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "vpn")
	if r, err := FindRunning(dir); r != nil || err != nil {
		t.Fatalf("got %+v, %v", r, err)
	}
	f, err := OpenFolder(dir, "https://a", "acme")
	if err != nil {
		t.Fatal(err)
	}
	setup := Setup{Gateway: netip.MustParseAddr("172.29.0.1"), Zones: []string{"a.svc"}}
	f.Note(Status{State: StateConnected, Gateway: "main"}, setup)
	r, err := FindRunning(dir)
	if err != nil || r == nil || r.Server != "https://a" || r.Status.Gateway != "main" || r.Setup.Gateway != setup.Gateway {
		t.Fatalf("got %+v, %v", r, err)
	}
	// What a crash left counts for nothing.
	_, _ = f.lock.Close(), f.alive.Close()
	if r, err := FindRunning(dir); r != nil || err != nil {
		t.Fatalf("got %+v, %v", r, err)
	}
}

// A look at the lock does not get in the way of a connection that starts.
func TestFindRunningIsNotAConnection(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "vpn")
	stop, done := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(done)
		for {
			select {
			case <-stop:
				return
			default:
				if r, err := FindRunning(dir); err != nil || r != nil && r.Status.Gateway != "main" {
					t.Errorf("got %+v, %v", r, err)
				}
			}
		}
	}()
	for range 50 {
		f, err := OpenFolder(dir, "https://a", "acme")
		if err != nil {
			t.Error(err)
			break
		}
		f.Note(Status{State: StateConnected, Gateway: "main"}, Setup{})
		_ = f.Close()
	}
	close(stop)
	<-done
}

// After a sleep the tunnel comes back by itself: it is not touched.
func TestTunnelRecovers(t *testing.T) {
	r := prepare(t)
	r.c.timing.silent, r.c.timing.recover = 100*time.Millisecond, 5*time.Second
	r.local.again = 300 * time.Millisecond
	r.start()
	r.connected(1)
	time.Sleep(600 * time.Millisecond)
	if r.local.count() != 1 || slices.Contains(r.states(), StateReconnecting) {
		t.Fatalf("%d tunnels, states %v", r.local.count(), r.states())
	}
	r.cancel()
	_ = r.end()
}

// Interrupted while the cloud makes the device: the device is revoked.
func TestCancelDuringRegistration(t *testing.T) {
	r := prepare(t)
	r.cloud.answers = make(chan struct{})
	r.start()
	r.until("a device", func() bool { return len(r.cloud.ids()) == 1 })
	r.cancel()
	time.Sleep(50 * time.Millisecond)
	close(r.cloud.answers)
	if err := r.end(); err != nil {
		t.Fatal(err)
	}
	if ids := r.cloud.ids(); len(ids) != 0 {
		t.Fatalf("devices %v are left", ids)
	}
}

func TestReached(t *testing.T) {
	dev, lab := backend.VPNProject{Name: "dev", CIDR: "10.0.10.0/24"}, backend.VPNProject{Name: "lab", CIDR: "10.0.11.0/24"}
	for routes, want := range map[string][]backend.VPNProject{
		"10.0.10.0/24 172.29.0.1/32": {dev}, "10.0.10.0/24 10.0.11.0/24": {dev, lab}, "10.0.8.0/22": {dev, lab}, "": {},
	} {
		if got := reached([]backend.VPNProject{dev, lab}, strings.Fields(routes)); !slices.Equal(got, want) {
			t.Errorf("%s: %v", routes, got)
		}
	}
}

// It comes back while the renewal is under way.
func TestTunnelRecoversDuringRenewal(t *testing.T) {
	r := prepare(t)
	r.c.timing.silent, r.c.timing.tick = 100*time.Millisecond, 50*time.Millisecond
	r.local.again = 500 * time.Millisecond
	r.cloud.slow = 600 * time.Millisecond
	r.start()
	r.connected(2)
	time.Sleep(200 * time.Millisecond)
	last := r.statuses()[len(r.statuses())-1]
	if r.local.count() != 1 || last.State != StateConnected || last.Interface == "" || !last.Names {
		t.Fatalf("%d tunnels, %+v", r.local.count(), last)
	}
	r.cancel()
	_ = r.end()
}
