package initform

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"math/big"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/shalb/kube-dc/cli/internal/bootstrap/clusterinit"
	"github.com/shalb/kube-dc/cli/internal/engine/draft"
	"github.com/shalb/kube-dc/cli/internal/engine/protocol"
)

// typeInto sets one row of the panel the way a person does: it opens the
// section, moves to the row and uses the row's own keys.
func typeInto(t *testing.T, m *PanelModel, section, label, value string) {
	t.Helper()
	m.openSection(section)
	if m.currentSection() != section {
		t.Fatalf("section %s is not shown", section)
	}
	row := -1
	for i, f := range m.currentFields() {
		if f.Label == label {
			row = i
		}
	}
	if row < 0 {
		t.Fatalf("%s has no row %q", section, label)
	}
	m.fieldCursor = row
	f := m.currentFields()[row]
	switch f.Kind {
	case panelText:
		m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
		m.Update(tea.KeyPressMsg{Code: 'u', Mod: tea.ModCtrl})
		for _, r := range value {
			m.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
		}
		m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
		if m.editing {
			t.Fatalf("%s/%s refused %q: %s", section, label, value, m.editError)
		}
	case panelSelect:
		for n := 0; n < len(f.Options) && f.Get(m.st) != value; n++ {
			m.Update(tea.KeyPressMsg{Code: tea.KeyRight})
		}
	case panelToggle:
		if f.Get(m.st) != value {
			m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
		}
	case panelRadio:
		m.Update(tea.KeyPressMsg{Code: tea.KeySpace})
		return
	}
	if got := f.Get(m.st); got != value {
		t.Fatalf("%s/%s is %q, want %q", section, label, got, value)
	}
}

// The terminal installer and the engine are two clients of one service
// layer: the same answers given through the panel's keys and through a draft
// session produce the same install input.
func TestPanelAndEngineProduceTheSameInput(t *testing.T) {
	// The panel opens as `bootstrap init` opens it: over init's flag
	// defaults and the default fleet path.
	t.Setenv("HOME", t.TempDir())
	initial := clusterinit.InitDefaults()
	clusterinit.DefaultFleetRepo(initial, os.UserHomeDir)
	m := NewEmbeddedPanel(initial, "", nil)
	m.ConfigureServices(PanelServices{})
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})

	// init reads the Route53 secret from the environment and the CA bundle
	// from its file; both front ends must hash what init will hash.
	getenv := func(key string) string {
		if key == clusterinit.KubeDCDNS01SecretKeyEnv {
			return "wJalrXUtnFEMI/K7MDENG/bPxRfiCYEXAMPLEKEY"
		}
		return ""
	}
	caFile := filepath.Join(t.TempDir(), "ca.pem")
	if err := os.WriteFile(caFile, testCAPEM(t, "Parity CA"), 0o600); err != nil {
		t.Fatal(err)
	}

	b, err := draft.Backend{Getenv: getenv}.Open(context.Background(), nil, protocol.ClientInfo{})
	if err != nil {
		t.Fatal(err)
	}
	session := b.(*draft.Session)
	revision := int64(1)
	specSet := func(changes ...protocol.FieldChange) {
		t.Helper()
		st, err := session.SpecSet(context.Background(), protocol.SpecSetParams{Revision: revision, Changes: changes})
		if err != nil {
			t.Fatal(err)
		}
		revision = st.Revision
	}

	// Basics, through both.
	for _, v := range []struct{ label, id, value string }{
		{"Cluster name", "basics.name", "parity"},
		{"Domain", "basics.domain", "kdc.parity.example.test"},
		{"Node external IP", "basics.node-ip", "203.0.113.20"},
		{"Operator email", "basics.email", "ops@example.test"},
	} {
		typeInto(t, m, "Basics", v.label, v.value)
		specSet(protocol.FieldChange{ID: v.id, Value: v.value})
	}
	// A new fleet repository: init requires its owner and name.
	typeInto(t, m, "Fleet", "Owner / group", "example")
	typeInto(t, m, "Fleet", "Repo name", "parity-fleet")
	specSet(protocol.FieldChange{ID: "fleet.owner", Value: "example"}, protocol.FieldChange{ID: "fleet.repo-name", Value: "parity-fleet"})

	// Hosts: fields in the panel, a host list in the engine.
	typeInto(t, m, "Basics", "SSH host", "admin@server-1.example.test")
	typeInto(t, m, "Hosts", "Primary node name", "server-1")
	typeInto(t, m, "Hosts", "Primary management IP", "192.0.2.10")
	typeInto(t, m, "Hosts", "Other SSH targets", "server-2=admin@server-2.example.test")
	typeInto(t, m, "Storage", "Disk · server-1", "/dev/sdb")
	typeInto(t, m, "Storage", "Disk · server-2", "sdb,sdc")
	typeInto(t, m, "Network", "Interface · server-2", "eno2")
	if _, err := session.HostsSet(context.Background(), protocol.HostsSetParams{Revision: revision, Hosts: []protocol.Host{
		{ID: "server-1", SSHTarget: "admin@server-1.example.test", Role: protocol.RoleServer, Primary: true, ManagementAddress: "192.0.2.10", Disk: "/dev/sdb"},
		{ID: "server-2", SSHTarget: "admin@server-2.example.test", Role: protocol.RoleAgent, NIC: "eno2", Disk: "sdb,sdc"},
	}}); err != nil {
		t.Fatal(err)
	}
	_, revision = session.Draft()

	// Network: the pattern, then the platform access choice by its label in
	// the panel and by its value in the engine, then its details.
	typeInto(t, m, "Network", "Cloud + public network", "")
	specSet(protocol.FieldChange{ID: "network.pattern", Value: "cloud+public-vlan"})
	typeInto(t, m, "Network", "Platform access", "Routed VIP (BGP)")
	specSet(protocol.FieldChange{ID: "network.ingress-address-layer", Value: "metallb-bgp"})
	for _, v := range []struct{ label, id, value string }{
		{"Cloud VLAN", "network.net-vlan-id", "1103"},
		{"Default interface", "network.net-interface", "eno1"},
		{"Cloud CIDR", "network.ext-net-cidr", "192.0.2.0/24"},
		{"Cloud gateway", "network.ext-net-gateway", "192.0.2.1"},
		{"Control-plane IPs", "network.kube-ovn-master-nodes", "192.0.2.11"},
		{"Public VLAN", "network.pub-vlan-id", "1100"},
		{"Public CIDR", "network.pub-cidr", "203.0.113.48/29"},
		{"Public gateway", "network.pub-gateway", "203.0.113.49"},
		{"Public reserved range 1", "network.pub-exclude-1", "203.0.113.49"},
		{"Public reserved range 2", "network.pub-exclude-2", "203.0.113.50..203.0.113.51"},
		{"Platform VIP", "network.metallb-vip", "203.0.113.51"},
		{"BGP local ASN", "network.metallb-local-asn", "64512"},
		{"BGP peer ASN", "network.metallb-peer-asn", "64513"},
		{"BGP peer address", "network.metallb-peer-address", "192.0.2.1"},
	} {
		typeInto(t, m, "Network", v.label, v.value)
		specSet(protocol.FieldChange{ID: v.id, Value: v.value})
	}

	// Certificates, storage and gates.
	typeInto(t, m, "Certificates", "TLS mode", clusterinit.TLSModeACMEDNS01Route53)
	specSet(protocol.FieldChange{ID: "certificates.tls-mode", Value: clusterinit.TLSModeACMEDNS01Route53})
	for _, v := range []struct{ section, label, id, value string }{
		{"Certificates", "Route53 hosted zone ID", "certificates.dns01-route53-zone-id", "Z0123456789ABCDEFGHIJ"},
		{"Certificates", "Route53 access key ID", "certificates.dns01-route53-access-key-id", "AKIAEXAMPLEEXAMPLE12"},
		{"Certificates", "Private CA bundle file", "certificates.trusted-ca-bundle", caFile},
		{"Storage", "Data copies", "storage.ceph-replication-size", "2"},
		{"Storage", "Services storage budget", "storage.services-storage-budget", "100Gi"},
	} {
		typeInto(t, m, v.section, v.label, v.value)
		specSet(protocol.FieldChange{ID: v.id, Value: v.value})
	}
	typeInto(t, m, "Gates", "Allow DNS not ready", "yes")
	specSet(protocol.FieldChange{ID: "gates.allow-dns-not-ready", Value: "true"})

	engine, _ := session.Draft()
	tui := m.st.spec()
	// RunPanel applies the panel onto the options init opened it with.
	fromPanel, fromEngine := *clusterinit.InitDefaults(), *clusterinit.InitDefaults()
	fromPanel.Repo = initial.Repo
	if err := tui.Apply(&fromPanel); err != nil {
		t.Fatalf("panel: %v", err)
	}
	if err := engine.Apply(&fromEngine); err != nil {
		t.Fatalf("engine: %v", err)
	}
	if p, e := clusterinit.ExportMap(&fromPanel), clusterinit.ExportMap(&fromEngine); !reflect.DeepEqual(p, e) {
		t.Fatalf("the settings differ:\npanel  %v\nengine %v", p, e)
	}
	if p, e := tui.EquivalentFlags(&fromPanel), engine.EquivalentFlags(&fromEngine); p != e {
		t.Fatalf("the equivalent commands differ:\n%s\n%s", p, e)
	}
	if p, e := mustJSON(t, tui), mustJSON(t, engine); p != e {
		t.Fatalf("the form states differ:\npanel  %s\nengine %s", p, e)
	}
	// Hash the panel's result the way init does before it plans: init's
	// validation (which normalises), the material its files and
	// environment hold, then the plan.
	bound := fromPanel
	if err := bound.Validate(); err != nil {
		t.Fatal(err)
	}
	if err := clusterinit.BindInputMaterial(&bound, getenv, nil); err != nil {
		t.Fatal(err)
	}
	if bound.TrustedCAFingerprint == "" || bound.DNS01SecretKeyFingerprint == "" {
		t.Fatal("the panel's input was not bound to its material")
	}
	plan, err := clusterinit.BuildPlan(&bound, clusterinit.FleetState{})
	if err != nil {
		t.Fatal(err)
	}
	ph := plan.InputHash
	st, err := session.SpecGet(context.Background(), protocol.SpecGetParams{})
	if err != nil {
		t.Fatal(err)
	}
	if errs := m.validationErrors(); len(errs) > 0 || !st.Valid || st.InputHash != "sha256:"+ph {
		t.Fatalf("the two disagree on the draft: panel %v; engine valid=%v hash %s, panel hash %s", errs, st.Valid, st.InputHash, ph)
	}
}

// testCAPEM is a self-signed CA certificate, valid now.
func testCAPEM(t *testing.T, name string) []byte {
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

func mustJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// Review round 1: the panel and the engine agree on a value with a control
// character. The panel's editor turns a pasted tab into a space before a
// value exists, as it always has; a value that reaches the form another way
// (a draft file, a prefill) gets the same field error in both front ends.
func TestPanelAndEngineAgreeOnControlCharacters(t *testing.T) {
	m := NewEmbeddedPanel(&clusterinit.InitOptions{}, "", nil)
	m.ConfigureServices(PanelServices{})
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})

	m.openSection("Fleet")
	for i, f := range m.currentFields() {
		if f.Label == "Fleet repo path" {
			m.fieldCursor = i
		}
	}
	m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m.Update(tea.PasteMsg{Content: "/tmp/a\tb"})
	m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if m.st.Repo != "/tmp/a b" {
		t.Fatalf("the editor stored %q", m.st.Repo)
	}

	b, err := draft.Backend{}.Open(context.Background(), nil, protocol.ClientInfo{})
	if err != nil {
		t.Fatal(err)
	}
	session := b.(*draft.Session)
	revision := int64(1)
	for _, value := range []string{"/tmp/a\tb", "/tmp/a\x07b"} {
		rowByLabel(t, m, "Fleet", "Fleet repo path").Set(m.st, value)
		m.changed()
		want := "Fleet/Fleet repo path: must be one line without control characters"
		found := false
		for _, e := range m.validationErrors() {
			found = found || e == want
		}
		st, err := session.SpecSet(context.Background(), protocol.SpecSetParams{Revision: revision, Changes: []protocol.FieldChange{{ID: "fleet.repo", Value: value}}})
		if err != nil {
			t.Fatal(err)
		}
		revision = st.Revision
		engineErr := ""
		for _, f := range st.Fields {
			if f.ID == "fleet.repo" {
				engineErr = f.Error
			}
		}
		if !found || "Fleet/Fleet repo path: "+engineErr != want {
			t.Fatalf("%q: panel %v; engine %q", value, m.validationErrors(), engineErr)
		}
	}
}
