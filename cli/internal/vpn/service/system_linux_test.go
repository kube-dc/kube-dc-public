package service

import (
	"net/netip"
	"os"
	"path/filepath"
	"testing"
)

func TestClaimed(t *testing.T) {
	out := "Global:\nLink 2 (eth0): example.com\nLink 7 (tun0): ~acme-dev.svc.cluster.local. ~corp\nLink 9 (kube-dc-vpn): ~mine.svc\n                       ~more.svc\nLink 11 (tun1): ~a.svc\n                ~b.svc ~c.svc\n"
	for zone, want := range map[string]bool{"acme-dev.svc.cluster.local": true, "acme-dev.svc": false, "mine.svc": false, "corp": true,
		"more.svc": false, "b.svc": true, "c.svc": true, "example.com": true} {
		if got := claimed(out, "kube-dc-vpn", []string{zone}); got != want {
			t.Errorf("%s: %v, want %v", zone, got, want)
		}
	}
}

func TestLocalSession(t *testing.T) {
	for props, want := range map[string]bool{
		"Remote=no\nClass=user\nState=active\n":    true,
		"Remote=yes\nClass=user\nState=active\n":   false,
		"Remote=no\nClass=user\nState=online\n":    false,
		"Remote=no\nClass=user\nState=closing\n":   false,
		"Remote=no\nClass=greeter\nState=active\n": false,
		"": false,
	} {
		if got := localSession(props); got != want {
			t.Errorf("%q: %v, want %v", props, got, want)
		}
	}
}

func TestServersPerLink(t *testing.T) {
	links := perLink("Global: 9.9.9.9#dns.quad9.net\n        fe80::1%eth0\nLink 2 (eth0): 192.168.1.1 10.0.0.53:5353\nLink 3 (kube-dc-vpn): 172.29.0.1\nLink 4 (wlan0):\n")
	for link, want := range map[string][]string{
		global: {"9.9.9.9", "fe80::1"}, "eth0": {"192.168.1.1", "10.0.0.53"}, "kube-dc-vpn": {"172.29.0.1"}, "wlan0": nil,
	} {
		if len(links[link]) != len(want) {
			t.Fatalf("%s: %v", link, links[link])
		}
		for i, s := range links[link] {
			if serverAddress(s) != netip.MustParseAddr(want[i]) {
				t.Errorf("%s: %v, want %s", s, serverAddress(s), want[i])
			}
		}
	}
	if serverAddress("nonsense").IsValid() {
		t.Error("nonsense is an address")
	}
}

func TestOnlyAdministrator(t *testing.T) {
	if err := onlyAdministrator("/usr/bin"); err != nil {
		t.Skipf("this computer is unusual: %v", err)
	}
	if os.Geteuid() == 0 {
		t.Skip("everything here is the administrator's")
	}
	dir := t.TempDir()
	if onlyAdministrator(dir) == nil {
		t.Error("a folder of an ordinary user")
	}
	link := filepath.Join(dir, "bin")
	if err := os.Symlink("/usr/bin", link); err != nil {
		t.Fatal(err)
	}
	if onlyAdministrator(link) == nil {
		t.Error("a link an ordinary user can change")
	}
}

func TestSetHere(t *testing.T) {
	domains := "Global:\nLink 9 (kube-dc-vpn): ~a.svc.cluster.local\n    ~a.svc\n"
	servers := "Global: 9.9.9.9\nLink 9 (kube-dc-vpn): 172.29.0.1\n"
	gateway := netip.MustParseAddr("172.29.0.1")
	for name, tc := range map[string]struct {
		server netip.Addr
		zones  []string
		want   bool
	}{
		"both":           {gateway, []string{"a.svc.cluster.local", "a.svc"}, true},
		"another zone":   {gateway, []string{"a.svc", "b.svc"}, false},
		"another server": {netip.MustParseAddr("172.29.0.9"), []string{"a.svc"}, false},
	} {
		if got := setHere(domains, servers, "kube-dc-vpn", tc.server, tc.zones); got != tc.want {
			t.Errorf("%s: %v", name, got)
		}
	}
	if setHere(domains, "Link 9 (kube-dc-vpn): 172.29.0.1 9.9.9.9\n", "kube-dc-vpn", gateway, []string{"a.svc"}) {
		t.Error("a second server on the interface")
	}
}

func TestLinksOnTheWay(t *testing.T) {
	if os.Geteuid() == 0 || onlyAdministrator("/usr/bin") != nil {
		t.Skip("needs an ordinary user on an ordinary system")
	}
	// Ends at a good folder, by way of one an ordinary user can change.
	dir := t.TempDir()
	if err := os.Symlink("/usr", filepath.Join(dir, "way")); err != nil {
		t.Fatal(err)
	}
	if onlyAdministrator(filepath.Join(dir, "way", "bin")) == nil {
		t.Error("a link an ordinary user can change is on the way")
	}
	// /proc/self/cwd and its like are links of the caller.
	if err := onlyAdministrator("/usr/../usr/./bin/"); err != nil {
		t.Error(err)
	}
}

func TestServersOf(t *testing.T) {
	file := filepath.Join(t.TempDir(), "resolv.conf")
	if err := os.WriteFile(file, []byte("# x\nsearch a\nnameserver 10.0.0.53\nnameserver fe80::1%eth0\nnameserver x\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := serversOf(file); len(got) != 2 || got[0] != netip.MustParseAddr("10.0.0.53") {
		t.Fatalf("got %v", got)
	}
}
