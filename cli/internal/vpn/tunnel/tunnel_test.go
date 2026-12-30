package tunnel

import (
	"bytes"
	"encoding/base64"
	"io"
	"net/netip"
	"slices"
	"strings"
	"testing"
)

func key(b byte) string { return base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{b}, 32)) }

func prefixes(s ...string) []netip.Prefix {
	out := make([]netip.Prefix, 0, len(s))
	for _, p := range s {
		out = append(out, netip.MustParsePrefix(p))
	}
	return out
}

func valid() *Tunnel {
	return &Tunnel{
		PrivateKey: key(1), PeerKey: key(2),
		Endpoint: netip.MustParseAddrPort("203.0.113.7:51820"),
		Address:  netip.MustParseAddr("172.29.0.2"), Gateway: netip.MustParseAddr("172.29.0.1"),
		Routes: prefixes("172.29.0.1/32", "10.0.10.0/24", "10.96.0.0/12"),
		Zones:  []string{"acme-dev.svc.cluster.local", "acme-dev.svc"}, MTU: 1240,
	}
}

func TestValidate(t *testing.T) {
	if err := valid().Validate(); err != nil {
		t.Fatal(err)
	}
	for name, change := range map[string]func(*Tunnel){
		"private key":             func(t *Tunnel) { t.PrivateKey = "secret-key-material" },
		"zero private key":        func(t *Tunnel) { t.PrivateKey = key(0) },
		"peer key":                func(t *Tunnel) { t.PeerKey = "" },
		"endpoint missing":        func(t *Tunnel) { t.Endpoint = netip.AddrPort{} },
		"endpoint port":           func(t *Tunnel) { t.Endpoint = netip.MustParseAddrPort("203.0.113.7:0") },
		"endpoint loopback":       func(t *Tunnel) { t.Endpoint = netip.MustParseAddrPort("127.0.0.1:53") },
		"endpoint link-local":     func(t *Tunnel) { t.Endpoint = netip.MustParseAddrPort("169.254.169.254:80") },
		"endpoint multicast":      func(t *Tunnel) { t.Endpoint = netip.MustParseAddrPort("224.0.0.1:80") },
		"endpoint inside a route": func(t *Tunnel) { t.Endpoint = netip.MustParseAddrPort("10.0.10.9:51820") },
		"public address":          func(t *Tunnel) { t.Address = netip.MustParseAddr("8.8.8.8") },
		"IPv6 address":            func(t *Tunnel) { t.Address = netip.MustParseAddr("fd00::1") },
		"same addresses":          func(t *Tunnel) { t.Address = t.Gateway },
		"gateway not routed":      func(t *Tunnel) { t.Routes = prefixes("10.0.10.0/24") },
		"no routes":               func(t *Tunnel) { t.Routes = nil },
		"default route":           func(t *Tunnel) { t.Routes = append(t.Routes, netip.MustParsePrefix("0.0.0.0/0")) },
		"half the internet":       func(t *Tunnel) { t.Routes = append(t.Routes, netip.MustParsePrefix("0.0.0.0/1")) },
		"public route":            func(t *Tunnel) { t.Routes = append(t.Routes, netip.MustParsePrefix("8.8.8.0/24")) },
		"IPv6 route":              func(t *Tunnel) { t.Routes = append(t.Routes, netip.MustParsePrefix("::/0")) },
		"all of 10":               func(t *Tunnel) { t.Routes = append(t.Routes, netip.MustParsePrefix("10.0.0.0/8")) },
		"wider than its range":    func(t *Tunnel) { t.Routes = append(t.Routes, netip.MustParsePrefix("192.0.0.0/9")) },
		"host bits":               func(t *Tunnel) { t.Routes = append(t.Routes, netip.MustParsePrefix("10.0.10.7/24")) },
		"too many routes":         func(t *Tunnel) { t.Routes = slices.Repeat(t.Routes, 100) },
		"public zone":             func(t *Tunnel) { t.Zones = []string{"example.com"} },
		"root zone":               func(t *Tunnel) { t.Zones = []string{"."} },
		"all Projects' zone":      func(t *Tunnel) { t.Zones = []string{"svc.cluster.local"} },
		"the short parent zone":   func(t *Tunnel) { t.Zones = []string{"svc"} },
		"zone with an option":     func(t *Tunnel) { t.Zones = []string{"-x.svc.cluster.local"} },
		"zone with a line":        func(t *Tunnel) { t.Zones = []string{"a.svc.cluster.local\nb"} },
		"too many zones":          func(t *Tunnel) { t.Zones = slices.Repeat(t.Zones, 600) },
		"small MTU":               func(t *Tunnel) { t.MTU = 68 },
		"large MTU":               func(t *Tunnel) { t.MTU = 9000 },
	} {
		t.Run(name, func(t *testing.T) {
			tun := valid()
			change(tun)
			err := tun.Validate()
			if err == nil {
				t.Fatal("accepted")
			}
			if strings.Contains(err.Error(), tun.PrivateKey) {
				t.Fatalf("the error quotes the private key: %v", err)
			}
		})
	}
	var none *Tunnel
	if none.Validate() == nil {
		t.Fatal("no tunnel is accepted")
	}
}

func network(p, dev string) Network {
	return Network{Prefix: netip.MustParsePrefix(p), Interface: dev}
}

func TestSelect(t *testing.T) {
	routes := prefixes("172.29.0.1/32", "10.0.10.0/24", "10.96.0.0/12")
	for name, tc := range map[string]struct {
		on      Networks
		use     []netip.Prefix
		reasons map[string]string
	}{
		"an ordinary home network": {
			on:  Networks{Local: []Network{network("192.168.1.0/24", "wlan0")}, Needed: []netip.Addr{netip.MustParseAddr("192.168.1.1")}},
			use: routes,
		},
		"the local network is the Project's": {
			on:      Networks{Local: []Network{network("10.0.10.0/24", "eth0")}},
			use:     prefixes("172.29.0.1/32", "10.96.0.0/12"),
			reasons: map[string]string{"10.0.10.0/24": ReasonLocalNetwork},
		},
		"the local network is wider than the Project's": {
			on:      Networks{Local: []Network{network("10.0.0.0/16", "eth0")}},
			use:     prefixes("172.29.0.1/32", "10.96.0.0/12"),
			reasons: map[string]string{"10.0.10.0/24": ReasonLocalNetwork},
		},
		"the local network is a part of the Service range": {
			on:  Networks{Local: []Network{network("10.100.1.0/24", "eth0")}, Needed: []netip.Addr{netip.MustParseAddr("10.100.1.1")}},
			use: routes,
		},
		"the name server is in the Service range, elsewhere": {
			on:      Networks{Local: []Network{network("192.168.1.0/24", "eth0")}, Needed: []netip.Addr{netip.MustParseAddr("10.100.0.53")}},
			use:     prefixes("172.29.0.1/32", "10.0.10.0/24"),
			reasons: map[string]string{"10.96.0.0/12": ReasonNeeded},
		},
		"a company VPN for all of 10": {
			on:  Networks{Other: []Network{network("10.0.0.0/8", "tun0")}},
			use: routes,
		},
		"a company VPN with the same route": {
			on:      Networks{Other: []Network{network("10.0.10.0/24", "tun0")}},
			use:     prefixes("172.29.0.1/32", "10.96.0.0/12"),
			reasons: map[string]string{"10.0.10.0/24": ReasonOtherRoute},
		},
	} {
		t.Run(name, func(t *testing.T) {
			use, skipped := Select(routes, tc.on)
			if !slices.Equal(use, tc.use) {
				t.Errorf("uses %v, want %v", use, tc.use)
			}
			if len(skipped) != len(tc.reasons) {
				t.Errorf("left out %v, want %v", skipped, tc.reasons)
			}
			for _, s := range skipped {
				if tc.reasons[s.Route.String()] != s.Reason || s.Network == "" {
					t.Errorf("left out %+v, want %v", s, tc.reasons)
				}
			}
		})
	}
}

func TestMessages(t *testing.T) {
	var b bytes.Buffer
	if err := Write(&b, Request{Version: Version, Tunnel: valid()}); err != nil {
		t.Fatal(err)
	}
	r := NewReader(&b)
	var got Request
	if err := r.Next(&got); err != nil {
		t.Fatal(err)
	}
	if err := got.Tunnel.Validate(); err != nil || got.Tunnel.Endpoint != valid().Endpoint {
		t.Fatalf("%v, %+v", err, got.Tunnel.Endpoint)
	}
	if err := r.Next(&got); err != io.EOF {
		t.Fatalf("got %v, want the end", err)
	}
	for name, line := range map[string]string{
		"unknown field": `{"version":1,"script":"/bin/sh"}`,
		"two objects":   `{"version":1}{"version":1}`,
		"not JSON":      key(1),
		"too long":      `{"version":1,"tunnel":{"peerKey":"` + strings.Repeat("a", maxMessage) + `"}}`,
	} {
		t.Run(name, func(t *testing.T) {
			var got Request
			err := NewReader(strings.NewReader(line + "\n")).Next(&got)
			if err == nil || err == io.EOF {
				t.Fatalf("got %v, want a refusal", err)
			}
			if strings.Contains(err.Error(), key(1)) {
				t.Fatalf("the error quotes the message: %v", err)
			}
		})
	}
}
