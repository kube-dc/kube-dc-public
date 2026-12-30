// Command cloud is the cloud of the Windows test (../run.ps1): a WireGuard
// gateway, its names, a Service and the VPN API, as ../../peer.py is for
// Linux. It needs no rights: WireGuard and the networks behind it are in this
// process, so it runs as an ordinary pod. Test material only.
//
//	cloud -address <this machine's address> -dns <a name server for the rest>
//
// It answers as the backend does (ui/backend/openapi/paths/vpn.yaml) for one
// Organization, one gateway and a limit of one device. GET /control/<what>
// changes it: silent, answers, no-project, project, ca, log, token.
//
// Kube-DC Desktop can use it too, as the cloud test.example with the
// Organization acme: it has a console page, the discovery document and the
// keys of its sign-in service. Nobody can sign in there; run.ps1 stores the
// sign-in that /control/token gives.
package main

import (
	"context"
	"crypto"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"flag"
	"fmt"
	"io"
	"log"
	"math/big"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"sync"
	"time"

	"golang.zx2c4.com/wireguard/conn"
	"golang.zx2c4.com/wireguard/device"
	"golang.zx2c4.com/wireguard/tun/netstack"
)

const (
	zone    = "acme-dev.svc.cluster.local"
	service = "10.0.10.9"
	gateway = "172.29.0.1"
	client  = "172.29.0.2"
	life    = time.Hour
	udpPort = 51820
)

type cloud struct {
	mu        sync.Mutex
	log       strings.Builder
	devices   map[string]string // id: public key in hex
	made      int
	noProject bool
	tokens    map[string]bool
	key       *rsa.PrivateKey // of the sign-in service

	dev    *device.Device
	stack  *netstack.Net
	public string
	names  map[string]string // the public ones
	other  string
}

func (c *cloud) note(format string, args ...any) {
	c.mu.Lock()
	defer c.mu.Unlock()
	fmt.Fprintf(&c.log, time.Now().UTC().Format("15:04:05 ")+format+"\n", args...)
}

func check(err error) {
	if err != nil {
		log.Fatal(err)
	}
}

func main() {
	address := flag.String("address", "", "this machine's address")
	other := flag.String("dns", "", "a name server for all other names")
	flag.Parse()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	check(err)
	c := &cloud{devices: map[string]string{}, tokens: map[string]bool{}, key: key, other: *other, names: map[string]string{
		"www.test.example": "192.0.2.80", "backend.test.example": *address, "gw.test.example": *address,
		"console.test.example": *address, "login.test.example": *address,
	}}
	c.network()
	cert, ca := certificate("*.test.example")
	// The networks behind the gateway.
	names, err := c.stack.ListenUDPAddrPort(netip.MustParseAddrPort(gateway + ":53"))
	check(err)
	go c.answer(names, "vpn", map[string]string{"web." + zone: service, "web.acme-dev.svc": service}, "")
	web, err := c.stack.ListenTCPAddrPort(netip.MustParseAddrPort(service + ":80"))
	check(err)
	go func() {
		check(http.Serve(web, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			fmt.Fprintf(w, `{"from":%q}`, r.RemoteAddr)
		})))
	}()
	public, err := net.ListenPacket("udp4", *address+":53")
	check(err)
	go c.answer(public, "public", c.names, c.other)

	mux := http.NewServeMux()
	mux.HandleFunc("backend.test.example/api/vpn/orgs/acme/", c.api)
	c.desktop(mux)
	go func() {
		s := &http.Server{Addr: *address + ":443", Handler: mux, TLSConfig: &tls.Config{Certificates: []tls.Certificate{cert}}}
		check(s.ListenAndServeTLS("", ""))
	}()
	control := http.NewServeMux()
	control.HandleFunc("/control/", func(w http.ResponseWriter, r *http.Request) {
		c.control(w, strings.TrimPrefix(r.URL.Path, "/control/"), ca)
	})
	log.Print("ready")
	check(http.ListenAndServe(*address+":8080", control))
}

func (c *cloud) network() {
	key, err := ecdh.X25519().GenerateKey(rand.Reader)
	check(err)
	c.public = base64.StdEncoding.EncodeToString(key.PublicKey().Bytes())
	t, stack, err := netstack.CreateNetTUN([]netip.Addr{netip.MustParseAddr(gateway), netip.MustParseAddr(service)}, nil, 1240)
	check(err)
	c.stack = stack
	c.dev = device.NewDevice(t, conn.NewDefaultBind(), device.NewLogger(device.LogLevelError, "wireguard: "))
	check(c.dev.IpcSet(fmt.Sprintf("private_key=%s\nlisten_port=%d\n", hex.EncodeToString(key.Bytes()), udpPort)))
	check(c.dev.Up())
}

// control is for the test, from the machine under test or beside it.
func (c *cloud) control(w http.ResponseWriter, what string, ca []byte) {
	switch what {
	case "silent":
		_ = c.dev.Down()
	case "answers":
		_ = c.dev.Up()
	case "no-project", "project":
		c.mu.Lock()
		c.noProject = what == "no-project"
		c.mu.Unlock()
	case "ca":
		_, _ = w.Write(ca)
	case "token":
		_, _ = io.WriteString(w, c.token())
	case "log":
		c.mu.Lock()
		_, _ = io.WriteString(w, c.log.String())
		c.mu.Unlock()
	case "reach": // the client, from the network behind the gateway
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		tcp, err := c.stack.DialContext(ctx, "tcp", client+":8081")
		if err == nil {
			_ = tcp.Close()
		}
		ping, perr := c.stack.Dial("ping4", client)
		answered := false
		if perr == nil {
			_ = ping.SetDeadline(time.Now().Add(2 * time.Second))
			_, _ = ping.Write([]byte{8, 0, 0, 0, 0, 1, 0, 1})
			_, rerr := ping.Read(make([]byte, 100))
			answered = rerr == nil
			_ = ping.Close()
		}
		fmt.Fprintf(w, "tcp=%v ping=%v", err == nil, answered)
	default:
		http.NotFound(w, nil)
	}
}

func (c *cloud) answer(s net.PacketConn, tag string, names map[string]string, other string) {
	b := make([]byte, 1500)
	for {
		n, who, err := s.ReadFrom(b)
		if err != nil {
			return
		}
		q := append([]byte(nil), b[:n]...)
		var labels []string
		i := 12
		for i < n && q[i] > 0 && i+1+int(q[i]) < n {
			labels = append(labels, string(q[i+1:i+1+int(q[i])]))
			i += 1 + int(q[i])
		}
		if i+5 > n {
			continue
		}
		name, kind := strings.ToLower(strings.Join(labels, ".")), binary.BigEndian.Uint16(q[i+1:])
		c.note("dns %s %s", tag, name)
		ip, known := names[name]
		if !known && other != "" && !strings.HasSuffix(name, ".example") {
			go func() { // everything else is the network's own
				up, err := net.Dial("udp", net.JoinHostPort(other, "53"))
				if err != nil {
					return
				}
				defer up.Close()
				_ = up.SetDeadline(time.Now().Add(4 * time.Second))
				_, _ = up.Write(q)
				a := make([]byte, 4096)
				if n, err := up.Read(a); err == nil {
					_, _ = s.WriteTo(a[:n], who)
				}
			}()
			continue
		}
		head := binary.BigEndian.AppendUint16(q[:2:2], 0x8580)
		if !known {
			head[3] |= 3
		}
		answers := uint16(0)
		body := append([]byte(nil), q[12:i+5]...)
		if known && kind == 1 {
			answers = 1
			body = append(body, 0xc0, 0x0c, 0, 1, 0, 1, 0, 0, 0, 5, 0, 4)
			body = append(body, net.ParseIP(ip).To4()...)
		}
		head = binary.BigEndian.AppendUint16(head, 1)
		head = binary.BigEndian.AppendUint16(head, answers)
		head = append(head, 0, 0, 0, 0)
		_, _ = s.WriteTo(append(head, body...), who)
	}
}

func (c *cloud) api(w http.ResponseWriter, r *http.Request) {
	p := strings.TrimPrefix(r.URL.Path, "/api/vpn/orgs/acme")
	c.note("api %s %s", r.Method, p)
	say := func(code int, v any) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(code)
		_ = json.NewEncoder(w).Encode(v)
	}
	token, bearer := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	c.mu.Lock()
	known := c.tokens[token]
	c.mu.Unlock()
	if !bearer || !known {
		say(401, map[string]string{"code": "Unauthorized", "message": "sign in"})
		return
	}
	type object = map[string]any
	end := time.Now().Add(life).UTC().Format(time.RFC3339)
	project := object{"name": "dev", "cidr": "10.0.10.0/24", "dnsZone": zone}
	c.mu.Lock()
	defer c.mu.Unlock()
	id := strings.TrimSuffix(strings.TrimPrefix(p, "/devices/"), "/renew")
	switch {
	case r.Method == "GET" && p == "/gateways":
		projects := []object{project}
		if c.noProject {
			projects = nil
		}
		say(200, object{"gateways": []object{{"name": "main", "engines": []string{"wireguard"}, "phase": "Ready", "reachKnown": true, "projects": projects}}})
	case r.Method == "POST" && p == "/devices":
		if len(c.devices) > 0 {
			say(409, object{"code": "DeviceLimit", "message": "one device only"})
			return
		}
		var ask struct{ WireguardPublicKey string }
		_ = json.NewDecoder(r.Body).Decode(&ask)
		key, err := base64.StdEncoding.DecodeString(ask.WireguardPublicKey)
		if err != nil || c.dev.IpcSet(fmt.Sprintf("public_key=%x\nallowed_ip=%s/32\n", key, client)) != nil {
			say(400, object{"code": "Invalid", "message": "no key"})
			return
		}
		c.made++
		dev := fmt.Sprintf("main-%d", c.made)
		c.devices[dev] = hex.EncodeToString(key)
		say(201, object{
			"device": object{"id": dev, "gateway": "main", "kind": "app", "engine": "wireguard", "expiresAt": end},
			"connection": object{"engine": "wireguard", "host": "gw.test.example", "port": udpPort, "transport": "udp",
				"tunnelAddress": client, "gatewayAddress": gateway, "serverPublicKey": c.public, "mtu": 1240,
				"routes": []string{gateway + "/32", "10.0.10.0/24", "10.96.0.0/12"}, "dnsZones": []string{zone},
				"projects": []object{project}, "expiresAt": end}})
	case c.devices[id] == "":
		say(404, object{"code": "NotFound", "message": "no such device"})
	case r.Method == "DELETE":
		_ = c.dev.IpcSet(fmt.Sprintf("public_key=%s\nremove=true\n", c.devices[id]))
		delete(c.devices, id)
		w.WriteHeader(204)
	default:
		say(200, object{"id": id, "expiresAt": end})
	}
}

// desktop is what Kube-DC Desktop asks of a cloud before it shows a VPN.
func (c *cloud) desktop(mux *http.ServeMux) {
	type object = map[string]any
	const console, login = "https://console.test.example", "https://login.test.example"
	document := func(path string, v any) {
		mux.HandleFunc(path, func(w http.ResponseWriter, _ *http.Request) {
			c.note("desktop %s", path)
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(v)
		})
	}
	document("console.test.example/runtime-config.json", object{
		"schemaVersion": 1, "application": "tenant", "environment": "production", "environmentLabel": "", "basePath": "/",
		"apiBaseUrl": "/api/ui/v1", "keycloakBaseUrl": login, "clientId": "kube-dc", "defaultOrganization": "acme",
		"consoleUrl": console + "/", "adminUrl": "https://admin.test.example/", "buildLabel": "vpn-e2e", "ssoEnabled": false})
	document("backend.test.example/.well-known/kube-dc-config", object{
		"apiVersion": "v1", "apiServer": "https://kube-api.test.example:6443",
		"desktop": object{"contract": 1, "signIn": object{"status": "available"}, "connectOrigins": []string{},
			"consoleOrigins": []string{console}, "issuerBases": []string{login}, "clientId": "kube-dc"}})
	document("login.test.example/realms/acme/protocol/openid-connect/certs", object{"keys": []object{{
		"kty": "RSA", "alg": "RS256", "use": "sig", "kid": "k1",
		"n": base64.RawURLEncoding.EncodeToString(c.key.N.Bytes()), "e": "AQAB"}}})
	mux.HandleFunc("console.test.example/", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = io.WriteString(w, `<!doctype html><title>Console</title><h1>Test console</h1><script>
const bridge = window.kubeDcDesktop;
if (bridge) bridge.connect(1).then(() => bridge.auth.session());
</script>`)
	})
}

// token is an access token of the sign-in service.
func (c *cloud) token() string {
	part := func(v any) string {
		b, err := json.Marshal(v)
		check(err)
		return base64.RawURLEncoding.EncodeToString(b)
	}
	now := time.Now()
	body := part(map[string]string{"alg": "RS256", "typ": "JWT", "kid": "k1"}) + "." + part(map[string]any{
		"iss": "https://login.test.example/realms/acme", "azp": "kube-dc", "typ": "Bearer", "aud": []string{"kube-dc"}, "org": "acme",
		"sub": "dev", "name": "Test Person", "email": "dev@test.example", "namespaces": []string{"acme-dev"},
		"iat": now.Unix(), "exp": now.Add(5 * time.Hour).Unix()})
	sum := sha256.Sum256([]byte(body))
	signature, err := rsa.SignPKCS1v15(rand.Reader, c.key, crypto.SHA256, sum[:])
	check(err)
	token := body + "." + base64.RawURLEncoding.EncodeToString(signature)
	c.mu.Lock()
	defer c.mu.Unlock()
	c.tokens[token] = true
	return token
}

func certificate(name string) (tls.Certificate, []byte) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	check(err)
	t := &x509.Certificate{SerialNumber: big.NewInt(time.Now().Unix()), Subject: pkix.Name{CommonName: "VPN test"}, DNSNames: []string{name},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(72 * time.Hour), IsCA: true, BasicConstraintsValid: true,
		KeyUsage: x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	der, err := x509.CreateCertificate(rand.Reader, t, t, key.Public(), key)
	check(err)
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
}
