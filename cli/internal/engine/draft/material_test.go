package draft

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/shalb/kube-dc/cli/internal/bootstrap/clusterinit"
	"github.com/shalb/kube-dc/cli/internal/engine/protocol"
)

// validChanges make a complete draft.
var validChanges = []protocol.FieldChange{
	{ID: "basics.name", Value: "east"},
	{ID: "basics.domain", Value: "kdc.east.example.test"},
	{ID: "basics.node-ip", Value: "203.0.113.10"},
	{ID: "basics.email", Value: "ops@example.test"},
	{ID: "network.net-vlan-id", Value: "0"},
	{ID: "network.net-interface", Value: "eno1"},
	{ID: "network.kube-ovn-master-nodes", Value: "192.0.2.11"},
	{ID: "network.ext-net-cidr", Value: "192.0.2.0/24"},
	{ID: "network.ext-net-gateway", Value: "192.0.2.1"},
	{ID: "network.ingress-address-layer", Value: "none"},
	// What init itself requires beyond the form's required fields.
	{ID: "fleet.owner", Value: "example"},
	{ID: "fleet.repo-name", Value: "fleet"},
	{ID: "storage.layout", Value: "pvc"},
	{ID: "storage.storage-class", Value: "block-example"},
}

func caPEM(t *testing.T, name string) []byte {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: name},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(24 * time.Hour),
		IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
}

type draftClient struct {
	t *testing.T
	s *Session
}

func open(t *testing.T, b Backend) *draftClient {
	t.Helper()
	sess, err := b.Open(context.Background(), nil, protocol.ClientInfo{})
	if err != nil {
		t.Fatal(err)
	}
	return &draftClient{t, sess.(*Session)}
}

func (c *draftClient) set(changes ...protocol.FieldChange) protocol.SpecState {
	c.t.Helper()
	cur, _ := c.s.SpecGet(context.Background(), protocol.SpecGetParams{})
	st, err := c.s.SpecSet(context.Background(), protocol.SpecSetParams{Revision: cur.Revision, Changes: changes})
	if err != nil {
		c.t.Fatal(err)
	}
	return st
}

func (c *draftClient) get() protocol.SpecState {
	c.t.Helper()
	st, err := c.s.SpecGet(context.Background(), protocol.SpecGetParams{})
	if err != nil {
		c.t.Fatal(err)
	}
	return st
}

func fieldOf(st protocol.SpecState, id string) protocol.FieldState {
	for _, f := range st.Fields {
		if f.ID == id {
			return f
		}
	}
	return protocol.FieldState{}
}

// Review round 1: the input hash covers the private CA bundle's content, as
// init binds it before planning, not only the settings. The path names a
// file on the engine host, and the engine reads it there.
func TestInputHashFollowsTheCAMaterial(t *testing.T) {
	c := open(t, Backend{})
	base := c.set(validChanges...)
	if !base.Valid || base.InputHash == "" {
		t.Fatalf("base draft not valid: %+v", base)
	}
	path := filepath.Join(t.TempDir(), "ca.pem")
	if err := os.WriteFile(path, caPEM(t, "Example CA one"), 0o600); err != nil {
		t.Fatal(err)
	}
	one := c.set(protocol.FieldChange{ID: "certificates.trusted-ca-bundle", Value: path})
	if !one.Valid || one.InputHash == "" || one.InputHash == base.InputHash {
		t.Fatalf("adding a CA bundle: valid=%v hash %s, before %s", one.Valid, one.InputHash, base.InputHash)
	}
	// The same path with other content: a new hash at the same revision.
	if err := os.WriteFile(path, caPEM(t, "Example CA two"), 0o600); err != nil {
		t.Fatal(err)
	}
	two := c.get()
	if !two.Valid || two.Revision != one.Revision || two.InputHash == one.InputHash {
		t.Fatalf("replacing the CA material: revision %d→%d, hash %s→%s", one.Revision, two.Revision, one.InputHash, two.InputHash)
	}
	// The hash is the plan's, bound to the material.
	if want := initPlanHash(t, c, os.Getenv); two.InputHash != want {
		t.Fatalf("hash %s, the plan's %s", two.InputHash, want)
	}
	// Material init refuses makes the draft invalid, on its field.
	if err := os.WriteFile(path, []byte("not a certificate\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	bad := c.get()
	if f := fieldOf(bad, "certificates.trusted-ca-bundle"); bad.Valid || bad.InputHash != "" || f.Error == "" {
		t.Fatalf("unusable CA material: valid=%v hash %q error %q", bad.Valid, bad.InputHash, f.Error)
	}
}

// The other material init binds: the Route53 secret, read from the engine
// host's environment, is in the hash, and its absence is a field error.
func TestInputHashFollowsTheDNS01Secret(t *testing.T) {
	secret := "wJalrXUtnFEMI/K7MDENG/bPxRfiCYEXAMPLEKEY"
	c := open(t, Backend{Getenv: func(k string) string {
		if k == clusterinit.KubeDCDNS01SecretKeyEnv {
			return secret
		}
		return ""
	}})
	c.set(validChanges...)
	st := c.set(protocol.FieldChange{ID: "certificates.tls-mode", Value: clusterinit.TLSModeACMEDNS01Route53},
		protocol.FieldChange{ID: "certificates.dns01-route53-zone-id", Value: "Z0123456789ABCDEFGHIJ"},
		protocol.FieldChange{ID: "certificates.dns01-route53-access-key-id", Value: "AKIAEXAMPLEEXAMPLE12"})
	if !st.Valid {
		t.Fatalf("route53 draft not valid: %+v", fieldOf(st, "certificates.tls-mode"))
	}
	secret = "wJalrXUtnFEMI/K7MDENG/bPxRfiCYEXAMPLEKEZ"
	if again := c.get(); again.InputHash == st.InputHash {
		t.Fatal("another secret, the same input hash")
	}
	secret = ""
	if missing := c.get(); missing.Valid || fieldOf(missing, "certificates.tls-mode").Error == "" {
		t.Fatalf("no secret: valid=%v", missing.Valid)
	}
}

// Review round 1: a text value with a control character is stored with the
// form's own error and keeps the draft from being valid, as the terminal
// installer reports it for the same value.
func TestControlCharactersAreFieldErrorsInTheDraft(t *testing.T) {
	for _, value := range []string{"/tmp/a\tb", "/tmp/a\nb", "/tmp/a\x07b", "/tmp/a\x00b"} {
		c := open(t, Backend{})
		c.set(validChanges...)
		st := c.set(protocol.FieldChange{ID: "fleet.repo", Value: value})
		if f := fieldOf(st, "fleet.repo"); st.Valid || st.InputHash != "" || f.Value != value || f.Error != "must be one line without control characters" {
			t.Errorf("%q: valid=%v %+v", value, st.Valid, f)
		}
	}
}
