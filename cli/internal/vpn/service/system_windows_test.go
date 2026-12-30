package service

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"log"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/Microsoft/go-winio"
	"golang.org/x/sys/windows"

	"github.com/shalb/kube-dc/cli/internal/vpn/tunnel"
)

func TestNetworksOfTheRoutes(t *testing.T) {
	ip, net := netip.MustParseAddr, netip.MustParsePrefix
	none := netip.IPv4Unspecified()
	adapters := map[uint32]adapter{
		1: {name: "Loopback", up: true, loopback: true, servers: []netip.Addr{ip("127.0.0.1")}},
		2: {name: "Wi-Fi", up: true, servers: []netip.Addr{ip("192.168.1.1"), ip("fe80::1")}},
		3: {name: "Ethernet", servers: []netip.Addr{ip("10.9.9.9")}},
		4: {name: "Corp", up: true, servers: []netip.Addr{ip("10.20.0.53")}},
		5: {name: interfaceName, up: true, servers: []netip.Addr{ip("172.29.0.1")}},
	}
	routes := []route{
		{to: net("0.0.0.0/0"), next: ip("192.168.1.1"), link: 2},
		{to: net("192.168.1.0/24"), next: none, link: 2, fromAddr: true},
		{to: net("192.168.1.7/32"), next: none, link: 2, fromAddr: true},
		{to: net("192.168.1.255/32"), next: none, link: 2, fromAddr: true},
		{to: net("224.0.0.0/4"), next: none, link: 2, fromAddr: true},
		{to: net("255.255.255.255/32"), next: none, link: 2, fromAddr: true},
		{to: net("127.0.0.0/8"), next: none, link: 1, fromAddr: true},
		{to: net("172.20.0.0/16"), next: none, link: 3, fromAddr: true},
		{to: net("10.20.0.4/32"), next: none, link: 4, fromAddr: true},
		{to: net("10.20.0.0/16"), next: none, link: 4},
		{to: net("0.0.0.0/1"), next: ip("10.20.0.1"), link: 4},
		{to: net("10.0.10.0/24"), next: none, link: 5},
		{to: net("10.7.0.0/16"), next: none, link: 99},
	}
	got := networks(adapters, routes, []netip.Addr{ip("10.30.0.53"), ip("192.168.1.1")}, interfaceName)
	want := tunnel.Networks{
		Local:  []tunnel.Network{{Prefix: net("192.168.1.0/24"), Interface: "Wi-Fi"}, {Prefix: net("10.20.0.4/32"), Interface: "Corp"}},
		Other:  []tunnel.Network{{Prefix: net("172.20.0.0/16"), Interface: "Ethernet"}, {Prefix: net("10.20.0.0/16"), Interface: "Corp"}, {Prefix: net("0.0.0.0/1"), Interface: "Corp"}},
		Needed: []netip.Addr{ip("10.20.0.53"), ip("10.30.0.53"), ip("192.168.1.1")},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
}

func TestRules(t *testing.T) {
	server := netip.MustParseAddr("172.29.0.1")
	zones := []string{"acme-dev.svc.cluster.local", "acme-dev.svc"}
	mine := newRule(strings.ToUpper(ruleKey(0)), []string{".Acme-Dev.svc.cluster.local", ".acme-dev.svc"}, "172.29.0.1")
	other := newRule("{0F0E0D0C-0000-4000-8000-000000000000}", []string{".corp.example", "acme-dev.svc."}, "10.0.0.1; 10.0.0.2,fd00::1")
	if !mine.ours() || other.ours() {
		t.Error("whose rule is whose")
	}
	if len(other.servers) != 3 {
		t.Errorf("servers: %v", other.servers)
	}
	under, above := rule{key: "{x}", zones: []string{"web." + zones[0]}}, rule{key: "{y}", zones: []string{"local", "x" + zones[0]}}
	if !taken([]rule{under}, zones) || taken([]rule{above}, zones) {
		t.Error("a rule for a name in a zone takes it, one for more than the zone does not")
	}
	if taken([]rule{mine}, zones) || !taken([]rule{mine, other}, zones) || taken([]rule{other}, zones[:1]) {
		t.Error("another program's rule for a zone")
	}
	if !complete([]rule{mine, other}, server, zones) {
		t.Error("the rules are there")
	}
	for name, rules := range map[string][]rule{
		"no rule":        {other},
		"a zone missing": {newRule(ruleKey(0), []string{".acme-dev.svc"}, "172.29.0.1")},
		"another server": {newRule(ruleKey(0), []string{".acme-dev.svc.cluster.local", ".acme-dev.svc"}, "172.29.0.9")},
		"no server":      {newRule(ruleKey(0), []string{".acme-dev.svc.cluster.local", ".acme-dev.svc"}, "")},
	} {
		if complete(rules, server, zones) {
			t.Errorf("%s: complete", name)
		}
	}
}

func TestSecurityOfPipeAndFiles(t *testing.T) {
	for _, s := range []string{pipeSecurity, fileSecurity, folderSecurity} {
		if _, err := windows.SecurityDescriptorFromString(s); err != nil {
			t.Errorf("%s: %v", s, err)
		}
	}
	if pipeAccess&windows.FILE_APPEND_DATA != 0 || pipeAccess&(windows.WRITE_DAC|windows.WRITE_OWNER) != 0 {
		t.Errorf("a caller could make another instance of the pipe or change its rights: %#x", pipeAccess)
	}
}

// A pipe of the test's own, with the service's rules for its callers.
func TestCallersOfAPipe(t *testing.T) {
	path := `\\.\pipe\kube-dc-vpn-test-` + filepath.Base(t.TempDir())
	me, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		t.Fatal(err)
	}
	ln, err := winio.ListenPipe(path, &winio.PipeConfig{SecurityDescriptor: "D:P(A;;GA;;;" + me.User.Sid.String() + ")"})
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	type seen struct {
		account string
		err     error
	}
	got := make(chan seen, 1)
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			// Before anything is read, as the service asks.
			account, err := windowsSystem{}.Account(c)
			got <- seen{account, err}
			_ = c.Close()
		}
	}()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	c, err := winio.DialPipeAccessImpLevel(ctx, path, pipeAccess, winio.PipeImpLevelIdentification)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if s := <-got; s.err != nil || s.account != me.User.Sid.String() {
		t.Errorf("the caller is %+v", s)
	}
	// The test does not run as the system, so this pipe is not the service's.
	h, err := handleOf(c)
	if err != nil {
		t.Fatal(err)
	}
	system, _ := windows.CreateWellKnownSid(windows.WinLocalSystemSid)
	if err := ownedBySystem(h); (err == nil) != me.User.Sid.Equals(system) {
		t.Errorf("the owner of a pipe of %s: %v", me.User.Sid, err)
	}
	// One that does not say who it is.
	c2, err := winio.DialPipeAccessImpLevel(ctx, path, pipeAccess, winio.PipeImpLevelAnonymous)
	if err != nil {
		t.Fatal(err)
	}
	defer c2.Close()
	if s := <-got; s.err == nil {
		t.Errorf("an anonymous caller is %s", s.account)
	}
}

func TestOnlyTheKnownLibrary(t *testing.T) {
	dir := t.TempDir()
	if _, err := readWintun(dir); err == nil || !strings.Contains(err.Error(), "missing") {
		t.Errorf("no file: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, wintunName), []byte("MZ"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := readWintun(dir); err == nil || !strings.Contains(err.Error(), "another file") {
		t.Errorf("another file: %v", err)
	}
}

func TestHeldFileStays(t *testing.T) {
	path := filepath.Join(t.TempDir(), "kube-dc.exe")
	if err := os.WriteFile(path, []byte("one"), 0o600); err != nil {
		t.Fatal(err)
	}
	f, err := openHeld(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := os.WriteFile(path, []byte("two"), 0o600); err == nil {
		t.Error("it can be written")
	}
	if err := os.Rename(path, path+".old"); err == nil {
		t.Error("it can be renamed")
	}
	if err := os.Rename(filepath.Dir(path), filepath.Dir(path)+"-2"); err == nil {
		t.Error("its folder can be renamed")
	}
	sum := sha256.Sum256([]byte("one"))
	if err := same(path, hex.EncodeToString(sum[:])); err != nil {
		t.Error(err)
	}
	if err := same(path, wintun["amd64"]); err == nil {
		t.Error("another content passes")
	}
}

// The whole server over a pipe: a refusal arrives although the service closes
// at once.
func TestRefusalOverAPipe(t *testing.T) {
	path := `\\.\pipe\kube-dc-vpn-test-` + filepath.Base(t.TempDir())
	ln, err := winio.ListenPipe(path, pipeConfig(""))
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	ctx, cancel := context.WithCancel(t.Context())
	ended := make(chan error, 1)
	go func() { ended <- (&Server{System: &fakeSystem{}, Log: log.New(&out, "", 0)}).Serve(ctx, ln) }()
	for range 20 {
		c, err := winio.DialPipe(path, nil)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := c.Write([]byte(`{"version":1,"tunnel":{"mtu":1}}` + "\n")); err != nil {
			t.Fatal(err)
		}
		time.Sleep(5 * time.Millisecond)
		var e tunnel.Event
		if err := tunnel.NewReader(c).Next(&e); err != nil || e.Error == nil || e.Error.Code != tunnel.CodeInvalid {
			t.Fatalf("%+v %v", e, err)
		}
		_ = c.Close()
	}
	cancel()
	if err := <-ended; err != nil {
		t.Error(err)
	}
}

// connect asks the cloud between two reads, for up to half a minute.
func TestEventsDoNotWaitForTheReader(t *testing.T) {
	path := `\\.\pipe\kube-dc-vpn-test-` + filepath.Base(t.TempDir())
	ln, err := winio.ListenPipe(path, pipeConfig(""))
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	dialed := make(chan net.Conn, 1)
	go func() {
		c, _ := winio.DialPipe(path, nil)
		dialed <- c
	}()
	s, err := ln.Accept()
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	c := <-dialed
	if c == nil {
		t.Fatal("no connection")
	}
	defer c.Close()
	if err := s.SetWriteDeadline(time.Now().Add(2 * time.Second)); err != nil {
		t.Fatal(err)
	}
	for range 50 {
		if err := tunnel.Write(s, tunnel.Event{Up: &tunnel.Up{Interface: "kube-dc-vpn"}}); err != nil {
			t.Fatal(err)
		}
	}
}

type fullDisk struct{}

func (fullDisk) Read([]byte) (int, error) { return 0, windows.ERROR_DISK_FULL }

// As an administrator only: the files are the administrators'.
func TestFailedCopyLeavesTheOldFiles(t *testing.T) {
	if !windows.GetCurrentProcessToken().IsElevated() {
		t.Skip("needs an administrator")
	}
	dir := t.TempDir()
	old := filepath.Join(dir, "20260101-000000.000", wintunName)
	if err := os.Mkdir(filepath.Dir(old), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(old, []byte("in use"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := install(fullDisk{}, nil, dir); !errors.Is(err, windows.ERROR_DISK_FULL) {
		t.Fatalf("install: %v", err)
	}
	if _, err := os.Stat(old); err != nil {
		t.Error(err)
	}
	if left, err := os.ReadDir(dir); err != nil || len(left) != 1 {
		t.Errorf("left: %v %v", left, err)
	}
}
