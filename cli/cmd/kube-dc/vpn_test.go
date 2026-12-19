package main

import (
	"bytes"
	"context"
	"crypto"
	"crypto/ecdh"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/shalb/kube-dc/cli/internal/backend"
)

const vpnPlaceholder = "REPLACE_WITH_DEVICE_PRIVATE_KEY"

type vpnFake struct {
	mu       sync.Mutex
	calls    []string
	register backend.VPNRegisterRequest
	revoked  []string
	// fileName and status of the registration answer
	fileName string
	regCode  int
	content  string
}

func (f *vpnFake) handler(t *testing.T) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.calls = append(f.calls, r.Method+" "+r.URL.RequestURI())
		if r.Header.Get("Authorization") != "Bearer t" {
			t.Errorf("no bearer token on %s", r.URL)
		}
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == "GET" && r.URL.Path == "/api/vpn/orgs/acme/gateways":
			_, _ = io.WriteString(w, `{"gateways":[
				{"name":"main","engines":["wireguard","openvpn"],"exposure":"Shared","phase":"Ready","endpoint":{"host":"203.0.113.5","ports":[{"engine":"wireguard","transport":"udp","port":51820}]},"mode":"roles","profilesAllowed":true,"profileDays":30,"appSessionHours":12,"maxPerPerson":3,"devices":{"current":1,"limit":5},"projects":[{"name":"dev","cidr":"10.0.28.0/22","dnsZone":"acme-dev.svc.cluster.local"}],"reachKnown":true},
				{"name":"ovpn","engines":["openvpn"],"exposure":"Dedicated","phase":"Ready","mode":"grants","profilesAllowed":true,"profileDays":30,"appSessionHours":12,"maxPerPerson":3,"devices":{"current":0},"projects":[],"reachKnown":false},
				{"name":"other","engines":["wireguard"],"exposure":"Shared","phase":"Ready","mode":"roles","profilesAllowed":true,"profileDays":30,"appSessionHours":12,"maxPerPerson":3,"devices":{"current":4},"projects":[],"reachKnown":true}]}`)
		case r.Method == "GET" && r.URL.Path == "/api/vpn/orgs/acme/devices":
			_, _ = io.WriteString(w, `{"devices":[
				{"id":"main-a1","uid":"u1","gateway":"main","name":"laptop","owner":"s1","kind":"profile","engine":"wireguard","tunnelAddress":"172.29.0.2","createdAt":"2026-12-11T00:00:00Z","expiresAt":"2027-01-10T00:00:00Z","phase":"Active","lastHandshake":"2026-12-11T01:00:00Z"},
				{"id":"main-b2","uid":"u2","gateway":"main","owner":"s1","kind":"profile","engine":"wireguard","tunnelAddress":"172.29.0.3","createdAt":"2026-12-10T00:00:00Z","expiresAt":"2026-12-11T00:00:00Z","phase":"Revoked","reason":"Rejoined"}]}`)
		case r.Method == "POST" && r.URL.Path == "/api/vpn/orgs/acme/devices":
			if err := json.NewDecoder(r.Body).Decode(&f.register); err != nil {
				t.Errorf("decode register: %v", err)
			}
			if f.regCode != 0 && f.regCode != 201 {
				w.WriteHeader(f.regCode)
				_, _ = io.WriteString(w, `{"code":"DeviceLimit","message":"You have reached the device limit of this gateway."}`)
				return
			}
			content := f.content
			if content == "" {
				content = "[Interface]\nPrivateKey = " + vpnPlaceholder + "\nAddress = 172.29.0.4/32\n"
				if f.register.Engine == "openvpn" {
					content = "client\n<key>\n" + vpnPlaceholder + "\n</key>\n"
				}
			}
			name := f.fileName
			if name == "" {
				name = "acme-main-main-x1.conf"
				if f.register.Engine == "openvpn" {
					name = "acme-ovpn-ovpn-x1.ovpn"
				}
			}
			w.WriteHeader(201)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"device":     map[string]any{"id": f.register.Gateway + "-x1", "uid": "u9", "gateway": f.register.Gateway, "owner": "s1", "kind": "profile", "engine": f.register.Engine, "tunnelAddress": "172.29.0.4", "createdAt": "2026-12-11T00:00:00Z", "expiresAt": "2027-01-10T00:00:00Z", "phase": "Active"},
				"connection": map[string]any{"engine": f.register.Engine, "host": "203.0.113.5", "port": 51820, "transport": "udp", "tunnelAddress": "172.29.0.4", "gatewayAddress": "172.29.0.1", "routes": []string{"10.0.28.0/22"}, "projects": []map[string]string{{"name": "dev", "cidr": "10.0.28.0/22"}}, "expiresAt": "2027-01-10T00:00:00Z"},
				"profile":    map[string]any{"fileName": name, "content": content, "privateKeyPlaceholder": vpnPlaceholder},
			})
		case r.Method == "DELETE" && strings.HasPrefix(r.URL.Path, "/api/vpn/orgs/acme/devices/"):
			f.revoked = append(f.revoked, strings.TrimPrefix(r.URL.Path, "/api/vpn/orgs/acme/devices/"))
			w.WriteHeader(http.StatusNoContent)
		default:
			w.WriteHeader(404)
			_, _ = io.WriteString(w, `{"code":"NotFound","message":"no fixture"}`)
		}
	}
}

func vpnTestClient(t *testing.T) (*backend.Client, *vpnFake) {
	t.Helper()
	f := &vpnFake{}
	srv := httptest.NewServer(f.handler(t))
	t.Cleanup(srv.Close)
	cli, err := backend.New("example.test", "t", "", true)
	if err != nil {
		t.Fatal(err)
	}
	cli.BaseURL = srv.URL
	return cli, f
}

func TestVPNProfileDNS(t *testing.T) {
	for _, tt := range []struct {
		os, engine, dns, subject string
		system, invalid          bool
	}{
		{"darwin", "wireguard", "auto", "", true, false},
		{"darwin", "wireguard", "vpn", "", false, false},
		{"darwin", "wireguard", "auto", "other", false, false},
		{"linux", "wireguard", "", "", false, false},
		{"linux", "wireguard", "system", "", true, false},
		{"darwin", "openvpn", "auto", "", false, false},
		{"darwin", "openvpn", "system", "", false, true},
		{"linux", "wireguard", "typo", "", false, true},
	} {
		got, err := vpnUseSystemDNS(vpnProfileRequest{DNS: tt.dns, Subject: tt.subject}, tt.engine, tt.os)
		if got != tt.system || (err != nil) != tt.invalid {
			t.Errorf("%+v got system=%t err=%v", tt, got, err)
		}
	}
	for _, dns := range []string{"vpn", "system"} {
		cli, f := vpnTestClient(t)
		const resolver = "DNS = 172.29.0.1, acme-dev.svc\r\n dns=acme-dev.svc\n"
		const routes = "MTU = 1240\n[Peer]\nAllowedIPs = 172.29.0.1/32, 10.101.0.0/16\n"
		f.content = "[Interface]\nPrivateKey = " + vpnPlaceholder + "\n" + resolver + routes
		res, err := vpnDownloadProfile(context.Background(), cli, "acme", vpnProfileRequest{Gateway: "main", File: "-", DNS: dns})
		if err != nil {
			t.Fatal(err)
		}
		if !strings.HasSuffix(res.Content, routes) || strings.Contains(res.Content, vpnPlaceholder) ||
			strings.Contains(res.Content, resolver) != (dns == "vpn") ||
			(dns == "system" && (strings.Contains(res.Content, "\nDNS =") || strings.Contains(res.Content, "\n dns="))) {
			t.Errorf("unexpected profile for --dns %s", dns)
		}
	}
}

func TestVPNProfileWireGuard(t *testing.T) {
	cli, f := vpnTestClient(t)
	dir := t.TempDir()
	t.Chdir(dir)
	res, err := vpnDownloadProfile(context.Background(), cli, "acme", vpnProfileRequest{Gateway: "main", Name: "laptop"})
	if err != nil {
		t.Fatal(err)
	}
	if f.register.Engine != "wireguard" || f.register.Kind != "profile" || f.register.Name != "laptop" || f.register.CertificateRequest != "" {
		t.Fatalf("registration %+v: want a WireGuard profile chosen from the gateway's engines", f.register)
	}
	pub, err := base64.StdEncoding.DecodeString(f.register.WireGuardPublicKey)
	if err != nil || len(pub) != 32 {
		t.Fatalf("public key %q is not a WireGuard key", f.register.WireGuardPublicKey)
	}
	if res.Path != "acme-main-main-x1.conf" || res.Device.ID != "main-x1" || strings.Join(res.Projects, ",") != "dev" {
		t.Fatalf("result %+v", res)
	}
	st, err := os.Stat(filepath.Join(dir, res.Path))
	if err != nil || st.Mode().Perm() != 0o600 {
		t.Fatalf("profile file %v mode %v; want 0600", err, st)
	}
	b, _ := os.ReadFile(filepath.Join(dir, res.Path))
	var priv string
	for _, l := range strings.Split(string(b), "\n") {
		if v, ok := strings.CutPrefix(l, "PrivateKey = "); ok {
			priv = v
		}
	}
	raw, err := base64.StdEncoding.DecodeString(priv)
	if err != nil {
		t.Fatalf("profile private key %q: %v", priv, err)
	}
	k, err := ecdh.X25519().NewPrivateKey(raw)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(k.PublicKey().Bytes(), pub) {
		t.Fatal("the profile's private key does not match the public key that was registered")
	}
	if strings.Contains(string(b), vpnPlaceholder) {
		t.Fatal("placeholder left in the profile")
	}
	if strings.Contains(strings.Join(f.calls, "\n"), priv) {
		t.Fatal("the private key reached the backend")
	}
}

func TestVPNProfileForSomeoneOnAGatewayTheAdminCannotUse(t *testing.T) {
	cli, f := vpnTestClient(t)
	t.Chdir(t.TempDir())
	// "other" reaches none of the caller's Projects: the caller cannot use it,
	// but an Organization admin may still issue a profile on it for a person.
	if _, err := vpnDownloadProfile(context.Background(), cli, "acme", vpnProfileRequest{Gateway: "other"}); err == nil || !strings.Contains(err.Error(), "reaches a Project you can use") {
		t.Fatalf("own profile on a gateway that reaches nothing: %v", err)
	}
	subject := "0b7a3c4e-1111-4222-8333-944455556666"
	res, err := vpnDownloadProfile(context.Background(), cli, "acme", vpnProfileRequest{Gateway: "other", Subject: subject})
	if err != nil {
		t.Fatal(err)
	}
	if f.register.Gateway != "other" || f.register.Subject != subject || f.register.Engine != "wireguard" || res.Device.ID != "other-x1" {
		t.Fatalf("registration %+v result %+v: want a profile for the person, the engine chosen from every gateway", f.register, res)
	}
	if _, err := vpnDownloadProfile(context.Background(), cli, "acme", vpnProfileRequest{Gateway: "none", Subject: subject}); err == nil || !strings.Contains(err.Error(), "has no VPN gateway") {
		t.Fatalf("unknown gateway: %v", err)
	}
}

func TestVPNProfileOpenVPN(t *testing.T) {
	cli, f := vpnTestClient(t)
	t.Chdir(t.TempDir())
	res, err := vpnDownloadProfile(context.Background(), cli, "acme", vpnProfileRequest{Gateway: "ovpn", File: "mine.ovpn"})
	if err != nil {
		t.Fatal(err)
	}
	if f.register.Engine != "openvpn" || f.register.WireGuardPublicKey != "" {
		t.Fatalf("an OpenVPN-only gateway must get an OpenVPN request: %+v", f.register)
	}
	block, _ := pem.Decode([]byte(f.register.CertificateRequest))
	if block == nil || block.Type != "CERTIFICATE REQUEST" {
		t.Fatalf("certificate request %q", f.register.CertificateRequest)
	}
	csr, err := x509.ParseCertificateRequest(block.Bytes)
	if err != nil || csr.CheckSignature() != nil {
		t.Fatalf("certificate request does not verify: %v", err)
	}
	b, _ := os.ReadFile(res.Path)
	kb, _ := pem.Decode([]byte(strings.SplitN(string(b), "<key>\n", 2)[1]))
	if kb == nil || kb.Type != "PRIVATE KEY" {
		t.Fatalf("profile key block: %q", b)
	}
	key, err := x509.ParsePKCS8PrivateKey(kb.Bytes)
	if err != nil {
		t.Fatal(err)
	}
	pk, _ := x509.MarshalPKIXPublicKey(csr.PublicKey)
	mine, _ := x509.MarshalPKIXPublicKey(key.(crypto.Signer).Public())
	if !bytes.Equal(pk, mine) {
		t.Fatal("the profile's key does not match the certificate request")
	}
	if strings.Contains(f.register.CertificateRequest, "PRIVATE KEY") {
		t.Fatal("the private key reached the backend")
	}
}

func TestVPNProfileRefusals(t *testing.T) {
	t.Run("existing file is kept and nothing registers", func(t *testing.T) {
		cli, f := vpnTestClient(t)
		t.Chdir(t.TempDir())
		_ = os.WriteFile("taken.conf", []byte("x"), 0o600)
		_, err := vpnDownloadProfile(context.Background(), cli, "acme", vpnProfileRequest{Gateway: "main", Engine: "wireguard", File: "taken.conf"})
		if err == nil || len(f.calls) != 0 {
			t.Fatalf("err %v calls %v", err, f.calls)
		}
		if b, _ := os.ReadFile("taken.conf"); string(b) != "x" {
			t.Fatal("existing file overwritten")
		}
	})
	t.Run("API refusal carries code and message", func(t *testing.T) {
		cli, f := vpnTestClient(t)
		f.regCode = 409
		t.Chdir(t.TempDir())
		_, err := vpnDownloadProfile(context.Background(), cli, "acme", vpnProfileRequest{Gateway: "main", Engine: "wireguard"})
		var ve *backend.VPNError
		if !errors.As(err, &ve) || ve.Code != "DeviceLimit" || ve.Status != 409 || !strings.Contains(err.Error(), "device limit") {
			t.Fatalf("err %v", err)
		}
	})
	for _, tc := range []struct{ name, fileName, content string }{
		{"path in the proposed name", "../evil.conf", ""},
		{"hidden proposed name", ".bashrc.conf", ""},
		{"no placeholder", "", "[Interface]\n"},
		{"two placeholders", "", vpnPlaceholder + vpnPlaceholder},
	} {
		t.Run(tc.name+" revokes the device", func(t *testing.T) {
			cli, f := vpnTestClient(t)
			f.fileName, f.content = tc.fileName, tc.content
			dir := t.TempDir()
			t.Chdir(dir)
			if _, err := vpnDownloadProfile(context.Background(), cli, "acme", vpnProfileRequest{Gateway: "main", Engine: "wireguard"}); err == nil {
				t.Fatal("want an error")
			}
			if strings.Join(f.revoked, ",") != "main-x1" {
				t.Fatalf("revoked %v; want the registered device", f.revoked)
			}
			if ents, _ := os.ReadDir(dir); len(ents) != 0 {
				t.Fatalf("files written: %v", ents)
			}
		})
	}
	t.Run("unknown gateway", func(t *testing.T) {
		cli, f := vpnTestClient(t)
		_, err := vpnDownloadProfile(context.Background(), cli, "acme", vpnProfileRequest{Gateway: "nope"})
		if err == nil || strings.Contains(strings.Join(f.calls, ","), "POST") {
			t.Fatalf("err %v calls %v", err, f.calls)
		}
	})
	t.Run("stdout", func(t *testing.T) {
		cli, _ := vpnTestClient(t)
		dir := t.TempDir()
		t.Chdir(dir)
		res, err := vpnDownloadProfile(context.Background(), cli, "acme", vpnProfileRequest{Gateway: "main", Engine: "wireguard", File: "-"})
		if err != nil || res.Path != "-" || !strings.Contains(res.Content, "PrivateKey = ") {
			t.Fatalf("%+v %v", res, err)
		}
		if ents, _ := os.ReadDir(dir); len(ents) != 0 {
			t.Fatalf("files written: %v", ents)
		}
	})
}

func TestVPNStatusAndLists(t *testing.T) {
	cli, f := vpnTestClient(t)
	st, err := vpnStatus(context.Background(), cli, "acme")
	if err != nil {
		t.Fatal(err)
	}
	if len(st) != 2 || len(st[0].Devices) != 1 || st[0].Devices[0].ID != "main-a1" || len(st[1].Devices) != 0 {
		t.Fatalf("status %+v: want the active device under its gateway, and no gateway that reaches nothing", st)
	}
	var b bytes.Buffer
	printVPNStatus(&b, st)
	for _, want := range []string{"Gateway main (wireguard, openvpn, Ready)", "203.0.113.5:51820", "acme-dev.svc.cluster.local", "last connected 2026-12-11T01:00:00Z", "Projects: cannot be checked now", "kube-dc vpn profile ovpn"} {
		if !strings.Contains(b.String(), want) {
			t.Errorf("status output lacks %q:\n%s", want, b.String())
		}
	}
	b.Reset()
	all, _ := cli.VPNGateways(context.Background(), "acme")
	gws := backend.UsableVPNGateways(all)
	if len(all) != 3 || len(gws) != 2 || gws[0].Name != "main" || gws[1].Name != "ovpn" {
		t.Fatalf("gateways %+v: want the one that reaches nothing left out", gws)
	}
	printVPNGateways(&b, gws)
	if !strings.Contains(b.String(), "1/5") || !strings.Contains(b.String(), "(cannot be checked now)") {
		t.Errorf("gateways table:\n%s", b.String())
	}
	b.Reset()
	devs, err := cli.VPNDevices(context.Background(), "acme", true, "main")
	if err != nil {
		t.Fatal(err)
	}
	printVPNDevices(&b, devs, true)
	if !strings.Contains(b.String(), "Revoked (Rejoined)") || !strings.Contains(b.String(), "OWNER") {
		t.Errorf("devices table:\n%s", b.String())
	}
	if last := f.calls[len(f.calls)-1]; last != "GET /api/vpn/orgs/acme/devices?all=true&gateway=main" {
		t.Errorf("devices call %q", last)
	}
	if err := cli.VPNRevoke(context.Background(), "acme", "main-a1"); err != nil || f.revoked[0] != "main-a1" {
		t.Fatalf("revoke: %v %v", err, f.revoked)
	}
}

func TestVPNErrorWhenOff(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(404)
		_, _ = io.WriteString(w, "Cannot GET")
	}))
	defer srv.Close()
	cli, _ := backend.New("example.test", "t", "", true)
	cli.BaseURL = srv.URL
	_, err := cli.VPNGateways(context.Background(), "acme")
	var ve *backend.VPNError
	if !errors.As(err, &ve) || ve.Code != "NotFound" {
		t.Fatalf("err %v", err)
	}
}

func TestVPNCommandIsHiddenUntilRelease(t *testing.T) {
	root := newRootCmd()
	for _, c := range root.Commands() {
		if c.Name() == "vpn" {
			if !c.Hidden {
				t.Fatal("kube-dc vpn must stay hidden until VPN access is released (VPN1.6)")
			}
			return
		}
	}
	t.Fatal("kube-dc vpn is not registered")
}

// An Active device that is past a limit is not served: the table says why.
func TestVPNDevicesShowAnActiveDeviceThatIsNotServed(t *testing.T) {
	var b strings.Builder
	printVPNDevices(&b, []backend.VPNDevice{
		{ID: "main-a1", Gateway: "main", Kind: "app", Engine: "wireguard", Phase: "Active"},
		{ID: "main-c3", Gateway: "main", Kind: "app", Engine: "wireguard", Phase: "Active", Reason: "GatewayFull"},
		{ID: "main-d4", Gateway: "main", Kind: "app", Engine: "wireguard", Phase: "Expired", Reason: "Expired"},
	}, false)
	if !strings.Contains(b.String(), "Active (GatewayFull)") || strings.Contains(b.String(), "Active ()") || strings.Contains(b.String(), "Expired (Expired)") {
		t.Errorf("devices table:\n%s", b.String())
	}
}

func TestVPNAddressShowsTransports(t *testing.T) {
	e := &backend.VPNEndpoint{Host: "203.0.113.4", Ports: []backend.VPNEndpointPort{
		{Engine: "openvpn", Transport: "udp", Port: 1194}, {Engine: "openvpn", Transport: "tcp", Port: 1194}}}
	if got := vpnAddress(e); got != "203.0.113.4:1194/udp,1194/tcp" {
		t.Fatalf("got %q", got)
	}
}
