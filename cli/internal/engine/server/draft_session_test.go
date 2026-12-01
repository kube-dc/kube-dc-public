package server_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/shalb/kube-dc/cli/internal/bootstrap/clusterinit"
	"github.com/shalb/kube-dc/cli/internal/engine/draft"
	"github.com/shalb/kube-dc/cli/internal/engine/protocol"
	"github.com/shalb/kube-dc/cli/internal/engine/server"
)

// TestDraftSessionOverTheWire takes the form service layer's draft through
// the engine on its streams: describe, get, set (valid, invalid value, stale
// revision, unknown field, unknown option), hosts list and set, and the
// methods that are still another work package's.
func TestDraftSessionOverTheWire(t *testing.T) {
	c := server.ConnectForTest(t, draft.Backend{})
	c.Open(false)

	var shape protocol.SpecDescribeResult
	c.Call(1, protocol.MethodSpecDescribe, protocol.SpecDescribeParams{}, &shape)
	var sections []string
	byID := map[string]protocol.FormField{}
	for _, s := range shape.Sections {
		sections = append(sections, s.ID)
		for _, f := range s.Fields {
			byID[f.ID] = f
		}
	}
	if got := strings.Join(sections, ","); got != "basics,fleet,network,certificates,storage,accelerators,adopt,gates" {
		t.Fatalf("sections: %s", got)
	}
	if f := byID["basics.name"]; f.Label != "Cluster name" || f.Kind != protocol.FieldText || !f.Required || f.ConfigKey != "CLUSTER_NAME" {
		t.Errorf("basics.name: %+v", f)
	}
	if f := byID["network.pattern"]; f.Kind != protocol.FieldRadio || len(f.Options) != 3 || f.Options[1].Value != "cloud+public-vlan" || f.Options[1].Label != "Cloud + public network" {
		t.Errorf("network.pattern: %+v", f)
	}
	if f := byID["network.ingress-address-layer"]; f.Label != "Platform access" || f.Options[2].Value != "metallb-bgp" || f.Options[2].Label != "Routed VIP (BGP)" {
		t.Errorf("platform access: %+v", f)
	}
	if f := byID["network.ext-net-mtu"]; !f.Advanced || f.ConfigKey != "EXT_NET_MTU" {
		t.Errorf("folded network setting: %+v", f)
	}
	if f := byID["gates.allow-dns-not-ready"]; f.Kind != protocol.FieldToggle {
		t.Errorf("toggle: %+v", f)
	}
	for _, hidden := range []string{"basics.ssh-host", "hosts.host-id", "hosts.host-key-sha256", "network.preset", "storage.ceph-node-1"} {
		if _, ok := byID[hidden]; ok {
			t.Errorf("%s is a spec field; host data is served by hosts.*, and the plain form's rows are not in the guided form", hidden)
		}
	}

	var st protocol.SpecState
	st = spec(c, 2, protocol.MethodSpecGet, protocol.SpecGetParams{})
	if st.Revision != 1 || st.Valid || st.InputHash != "" || len(st.Fields) != len(byID) {
		t.Fatalf("initial draft: revision %d valid %v hash %q, %d fields for %d", st.Revision, st.Valid, st.InputHash, len(st.Fields), len(byID))
	}
	field := func(st protocol.SpecState, id string) protocol.FieldState {
		for _, f := range st.Fields {
			if f.ID == id {
				return f
			}
		}
		t.Fatalf("no field %s", id)
		return protocol.FieldState{}
	}
	if f := field(st, "basics.name"); f.Error != "required" || !f.Visible {
		t.Errorf("empty required name: %+v", f)
	}
	if f := field(st, "gates.allow-dns-not-ready"); f.Value != "false" {
		t.Errorf("toggle value: %+v", f)
	}
	if f := field(st, "adopt.allow-unpinned-adopt"); f.Visible {
		t.Errorf("adopt field visible for an install: %+v", f)
	}

	// A valid change, a toggle, and a choice that reveals fields.
	st = spec(c, 3, protocol.MethodSpecSet, protocol.SpecSetParams{Revision: 1, Changes: []protocol.FieldChange{
		{ID: "basics.name", Value: "  east  "},
		{ID: "gates.allow-dns-not-ready", Value: "true"},
		{ID: "basics.mode", Value: "adopt"},
	}})
	if st.Revision != 2 || field(st, "basics.name").Value != "east" || field(st, "basics.name").Error != "" ||
		field(st, "gates.allow-dns-not-ready").Value != "true" || !field(st, "adopt.allow-unpinned-adopt").Visible {
		t.Fatalf("after a valid set: %+v", st)
	}

	// A value that fails validation is stored with its error.
	st = spec(c, 4, protocol.MethodSpecSet, protocol.SpecSetParams{Revision: 2, Changes: []protocol.FieldChange{{ID: "basics.domain", Value: "not a domain"}}})
	if f := field(st, "basics.domain"); st.Revision != 3 || f.Value != "not a domain" || f.Error == "" {
		t.Fatalf("invalid value: revision %d %+v", st.Revision, f)
	}

	// The same values again are no change: the revision stays.
	st = spec(c, 5, protocol.MethodSpecSet, protocol.SpecSetParams{Revision: 3, Changes: []protocol.FieldChange{{ID: "basics.domain", Value: "not a domain"}}})
	if st.Revision != 3 {
		t.Fatalf("an unchanged value raised the revision to %d", st.Revision)
	}

	// Refusals change nothing, including the changes before the bad one.
	for i, refusal := range []struct {
		params protocol.SpecSetParams
		code   protocol.ErrorCode
		reason string
	}{
		{protocol.SpecSetParams{Revision: 2, Changes: []protocol.FieldChange{{ID: "basics.name", Value: "west"}}}, protocol.CodeStale, "stale-revision"},
		{protocol.SpecSetParams{Revision: 3, Changes: []protocol.FieldChange{{ID: "basics.name", Value: "west"}, {ID: "basics.colour", Value: "blue"}}}, protocol.CodeInvalidParams, "unknown-field"},
		{protocol.SpecSetParams{Revision: 3, Changes: []protocol.FieldChange{{ID: "basics.name", Value: "west"}, {ID: "basics.mode", Value: "auto"}}}, protocol.CodeInvalidParams, "unknown-option"},
		{protocol.SpecSetParams{Revision: 3, Changes: []protocol.FieldChange{{ID: "gates.allow-dns-not-ready", Value: "yes"}}}, protocol.CodeInvalidParams, "unknown-option"},
		{protocol.SpecSetParams{Revision: 3, Changes: []protocol.FieldChange{{ID: "network.pattern", Value: "custom"}}}, protocol.CodeInvalidParams, "needs-migration"},
	} {
		e := c.Fail(10+i, protocol.MethodSpecSet, refusal.params, refusal.code)
		if e.Data == nil || e.Data.Reason != refusal.reason {
			t.Errorf("refusal %d: %+v", i, e)
		}
	}
	st = spec(c, 20, protocol.MethodSpecGet, protocol.SpecGetParams{})
	if st.Revision != 3 || field(st, "basics.name").Value != "east" {
		t.Fatalf("a refused change was applied: %+v", st)
	}

	// Hosts: none yet, then the primary and an agent with a storage disk.
	st = spec(c, 21, protocol.MethodSpecSet, protocol.SpecSetParams{Revision: 3, Changes: []protocol.FieldChange{{ID: "basics.mode", Value: "install"}}})
	var hosts protocol.HostsListResult
	hosts = hostList(c, 22, protocol.MethodHostsList, protocol.HostsListParams{})
	if hosts.Revision != 4 || len(hosts.Hosts) != 0 {
		t.Fatalf("hosts of an empty draft: %+v", hosts)
	}
	declared := []protocol.Host{
		{ID: "server-1", SSHTarget: "admin@server-1.example.test", Role: protocol.RoleServer, Primary: true, ManagementAddress: "192.0.2.10", NIC: "eno1"},
		{ID: "server-2", SSHTarget: "admin@server-2.example.test", Role: protocol.RoleAgent, Disk: "sdb", Ingress: true},
	}
	hosts = hostList(c, 23, protocol.MethodHostsSet, protocol.HostsSetParams{Revision: 4, Hosts: declared})
	if hosts.Revision != 5 || len(hosts.Hosts) != 2 || hosts.Hosts[0] != declared[0] || hosts.Hosts[1] != declared[1] {
		t.Fatalf("declared hosts: %+v", hosts)
	}
	for i, refusal := range []struct {
		params protocol.HostsSetParams
		code   protocol.ErrorCode
		field  string
	}{
		{protocol.HostsSetParams{Revision: 4, Hosts: declared}, protocol.CodeStale, ""},
		{protocol.HostsSetParams{Revision: 5, Hosts: []protocol.Host{declared[0], {ID: "server-2", SSHTarget: "admin@server-2.example.test", Role: protocol.RoleServer}}}, protocol.CodeInvalidParams, "hosts[1].role"},
		{protocol.HostsSetParams{Revision: 5, Hosts: []protocol.Host{declared[0], {ID: "server-2", SSHTarget: "admin@server-2.example.test", Role: protocol.RoleAgent, HostKeySHA256: "SHA256:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"}}}, protocol.CodeInvalidParams, "hosts[1].hostKeySHA256"},
		{protocol.HostsSetParams{Revision: 5, Hosts: []protocol.Host{declared[0], {ID: "Server 2", SSHTarget: "admin@server-2.example.test", Role: protocol.RoleAgent}}}, protocol.CodeInvalidParams, "hosts[1].id"},
	} {
		e := c.Fail(30+i, protocol.MethodHostsSet, refusal.params, refusal.code)
		if refusal.field != "" && (e.Data == nil || e.Data.Field != refusal.field) {
			t.Errorf("host refusal %d: %+v", i, e)
		}
	}
	hosts = hostList(c, 40, protocol.MethodHostsList, protocol.HostsListParams{})
	if hosts.Revision != 5 || len(hosts.Hosts) != 2 {
		t.Fatalf("a refused host list was applied: %+v", hosts)
	}

	// A declared host list can be emptied, and then nothing is listed.
	if hosts = hostList(c, 50, protocol.MethodHostsSet, protocol.HostsSetParams{Revision: 5, Hosts: []protocol.Host{}}); hosts.Revision != 6 || len(hosts.Hosts) != 0 {
		t.Fatalf("hosts.set([]): %+v", hosts)
	}
	if hosts = hostList(c, 51, protocol.MethodHostsList, protocol.HostsListParams{}); len(hosts.Hosts) != 0 {
		t.Fatalf("hosts.list after hosts.set([]): %+v", hosts)
	}

	// Trusting a host key is a person's decision: this front end asks no one.
	if e := c.Fail(41, protocol.MethodHostsTrust, protocol.HostsTrustParams{Revision: 5, HostID: "server-1", SSHTarget: "admin@server-1.example.test", FingerprintSHA256: "SHA256:x"}, protocol.CodeRefused); e.Data == nil || e.Data.Reason != "no-person-to-ask" {
		t.Errorf("hosts.trust: %+v", e)
	}

	// The rest is another work package's.
	if e := c.Fail(42, protocol.MethodChecksRun, protocol.ChecksRunParams{}, protocol.CodeUnsupported); !strings.Contains(e.Message, "DT5") {
		t.Errorf("checks.run: %+v", e)
	}
	if e := c.Fail(43, protocol.MethodRunStart, protocol.RunStartParams{PlanHash: "sha256:x"}, protocol.CodeUnsupported); !strings.Contains(e.Message, "DT5") {
		t.Errorf("run.start: %+v", e)
	}
	if err := c.Shutdown(44); err != nil {
		t.Fatalf("the session did not end cleanly: %v", err)
	}
}

// spec and hostList decode an answer into a fresh value: decoding into an
// earlier one would keep the members the new answer leaves out.
func spec(c *server.TestClient, id any, method string, params any) protocol.SpecState {
	var st protocol.SpecState
	c.Call(id, method, params, &st)
	return st
}

func hostList(c *server.TestClient, id any, method string, params any) protocol.HostsListResult {
	var hosts protocol.HostsListResult
	c.Call(id, method, params, &hosts)
	return hosts
}

// A draft that is complete is valid and has an input hash; the hash follows
// the input.
func TestDraftSessionValidDraftHasAnInputHash(t *testing.T) {
	c := server.ConnectForTest(t, draft.Backend{})
	c.Open(false)
	var st protocol.SpecState
	st = spec(c, 1, protocol.MethodSpecSet, protocol.SpecSetParams{Revision: 1, Changes: []protocol.FieldChange{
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
	}})
	if !st.Valid || !strings.HasPrefix(st.InputHash, "sha256:") {
		var errs []string
		for _, f := range st.Fields {
			if f.Error != "" {
				errs = append(errs, f.ID+": "+f.Error)
			}
		}
		t.Fatalf("a complete draft is not valid: hash %q, %v", st.InputHash, errs)
	}
	first := st.InputHash
	st = spec(c, 2, protocol.MethodSpecSet, protocol.SpecSetParams{Revision: st.Revision, Changes: []protocol.FieldChange{{ID: "basics.name", Value: "west"}}})
	if !st.Valid || st.InputHash == first || st.InputHash == "" {
		t.Fatalf("the input hash did not follow the input: %q then %q", first, st.InputHash)
	}
	if err := c.Shutdown(3); err != nil {
		t.Fatal(err)
	}
}

// Review round 1: a local OSD on the primary with its device cleared kept its
// node after the host list was emptied, so the node came back as an agent
// without an SSH target.
func TestDraftSessionEmptiedHostListDropsTheLocalOSDNode(t *testing.T) {
	c := server.ConnectForTest(t, draft.Backend{})
	c.Open(false)
	hosts := hostList(c, 1, protocol.MethodHostsSet, protocol.HostsSetParams{Revision: 1, Hosts: []protocol.Host{
		{ID: "server-1", SSHTarget: "admin@server-1.example.test", Role: protocol.RoleServer, Primary: true}}})
	st := spec(c, 2, protocol.MethodSpecSet, protocol.SpecSetParams{Revision: hosts.Revision, Changes: []protocol.FieldChange{
		{ID: "storage.layout", Value: "file-one"}, {ID: "storage.osd-device", Value: ""}}})
	hosts = hostList(c, 3, protocol.MethodHostsSet, protocol.HostsSetParams{Revision: st.Revision, Hosts: []protocol.Host{}})
	if len(hosts.Hosts) != 0 {
		t.Fatalf("hosts.set([]) answered %+v", hosts.Hosts)
	}
	if hosts = hostList(c, 4, protocol.MethodHostsList, protocol.HostsListParams{}); len(hosts.Hosts) != 0 {
		t.Fatalf("hosts.list after hosts.set([]): %+v", hosts.Hosts)
	}
	st = spec(c, 5, protocol.MethodSpecGet, protocol.SpecGetParams{})
	for _, f := range st.Fields {
		if f.ID == "storage.osd-node" && f.Value != "" {
			t.Fatalf("the local OSD still belongs to %q", f.Value)
		}
	}
	if err := c.Shutdown(6); err != nil {
		t.Fatal(err)
	}
}

// TestSettingsFileOverTheWire is spec.import and spec.export for a front end
// that asks no person, an agent's: the file's pins are not applied, the agent
// cannot trust them, and the export holds none. A file with a credential is
// refused without the value in the answer, and the value is redacted from
// everything the connection sends afterwards.
func TestSettingsFileOverTheWire(t *testing.T) {
	const pin = "SHA256:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"
	const secret = "s3cret-smtp-password"
	c := server.ConnectForTest(t, draft.Backend{})
	c.Open(false)

	file := "# cloud-2\r\nCLUSTER_NAME=cloud-2\r\nKUBE_DC_INIT_PRIMARY_NODE=node-1\r\nKUBE_DC_INIT_SSH_HOST=admin@node-1.example.test\r\n" +
		"KUBE_DC_INIT_SSH_HOST_KEY_SHA256=" + pin + "\r\nSOME_FUTURE_FEATURE=on\r\n"
	var res protocol.SpecImportResult
	c.Call(1, protocol.MethodSpecImport, protocol.SpecImportParams{Revision: 1, Format: protocol.FormatEnv, Content: file}, &res)
	if len(res.UnconfirmedHostKeys) != 1 || res.UnconfirmedHostKeys[0].FingerprintSHA256 != pin || res.PreservedKeys[0] != "SOME_FUTURE_FEATURE" {
		t.Fatalf("import: %+v", res)
	}
	if e := c.Fail(2, protocol.MethodHostsTrust, protocol.HostsTrustParams{Revision: res.State.Revision, HostID: "node-1", SSHTarget: "admin@node-1.example.test", FingerprintSHA256: pin}, protocol.CodeRefused); e.Data == nil || e.Data.Reason != "no-person-to-ask" {
		t.Fatalf("an agent trusted an imported pin: %+v", e)
	}
	var out protocol.SpecExportResult
	c.Call(3, protocol.MethodSpecExport, protocol.SpecExportParams{Format: protocol.FormatEnv}, &out)
	if want := "# cloud-2\nCLUSTER_NAME=cloud-2\nKUBE_DC_INIT_PRIMARY_NODE=node-1\nKUBE_DC_INIT_SSH_HOST=admin@node-1.example.test\nSOME_FUTURE_FEATURE=on\n"; out.Content != want {
		t.Fatalf("export:\n%s", out.Content)
	}

	e := c.Fail(4, protocol.MethodSpecImport, protocol.SpecImportParams{Revision: res.State.Revision, Format: protocol.FormatEnv, Content: "SMTP_PASSWORD=" + secret + "\n"}, protocol.CodeInvalidParams)
	if e.Data == nil || e.Data.Reason != "credential-material" || !strings.Contains(e.Message, "SMTP_PASSWORD") {
		t.Fatalf("credential: %+v", e)
	}
	// A later echo of the value, here a person typing it as a name, is
	// removed from what the engine sends.
	var st protocol.SpecState
	c.Call(5, protocol.MethodSpecSet, protocol.SpecSetParams{Revision: res.State.Revision, Changes: []protocol.FieldChange{{ID: "basics.name", Value: secret}}}, &st)
	// A value in capitals, such as a base32 seed, is a value like any other.
	const caps = "JBSWY3DPEHPK3PXPJBSW"
	c.Fail(6, protocol.MethodSpecImport, protocol.SpecImportParams{Revision: st.Revision, Format: protocol.FormatEnv, Content: "SMTP_PASSWORD=" + caps + "\n"}, protocol.CodeInvalidParams)
	c.Call(7, protocol.MethodSpecSet, protocol.SpecSetParams{Revision: st.Revision, Changes: []protocol.FieldChange{{ID: "basics.domain", Value: caps}}}, &st)
	for _, line := range c.Transcript() {
		if strings.Contains(line, secret) || strings.Contains(line, caps) {
			t.Fatalf("the engine sent the credential: %s", line)
		}
	}
	if err := c.Shutdown(8); err != nil {
		t.Fatalf("the session did not end cleanly: %v", err)
	}
}

// Over the wire, with the connection's real redactor: a refused credential
// line whose key is quoted or followed by more text registers the value,
// never the key's own name, so the fixed file imports and exports.
func TestRefusedCredentialNeverRedactsTheKeyName(t *testing.T) {
	for i, line := range []string{"SMTP_PASSWORD c2VjcmV0cGFzc3dvcmQ=", "SMTP_PASSWORD Sup3rS3cr3tPart=rest-of-the-secret", `"SMTP_PASSWORD"=hunter2hunter2`, "SMTP_PASSWORD CLUSTER_NAME="} {
		c := server.ConnectForTest(t, draft.Backend{})
		c.Open(false)
		c.Fail(1, protocol.MethodSpecImport, protocol.SpecImportParams{Revision: 1, Format: protocol.FormatEnv, Content: line + "\n"}, protocol.CodeInvalidParams)
		var res protocol.SpecImportResult
		c.Call(2, protocol.MethodSpecImport, protocol.SpecImportParams{Revision: 1, Format: protocol.FormatEnv, Content: "CLUSTER_NAME=cloud-2\nSMTP_PASSWORD=\n"}, &res)
		var out protocol.SpecExportResult
		c.Call(3, protocol.MethodSpecExport, protocol.SpecExportParams{Format: protocol.FormatEnv}, &out)
		var shape protocol.SpecDescribeResult
		c.Call(4, protocol.MethodSpecDescribe, protocol.SpecDescribeParams{}, &shape)
		for _, l := range c.Transcript() {
			if strings.Contains(l, server.RedactedMarker) {
				t.Fatalf("line %d (%q): a key name was redacted: %s", i, line, l)
			}
		}
		if err := c.Shutdown(5); err != nil {
			t.Fatal(err)
		}
	}
}

// DT2.08 over the wire: a file whose keys name Secrets imports and exports
// with their values, unredacted; the same file with one real credential is
// refused, and the credential is in no line the engine writes and not in
// its log.
func TestSecretNameKeysTravelAndACredentialDoesNot(t *testing.T) {
	const credential = "gcs-0123456789abcdefABCDEF"
	var file strings.Builder
	file.WriteString("CLUSTER_NAME=cloud-2\n")
	for _, k := range clusterinit.SecretNameKeys() {
		file.WriteString(k + "=secret-name-" + strings.ToLower(strings.ReplaceAll(k, "_", "-")) + "\n")
	}
	file.WriteString("GOOGLE_CLIENT_SECRET=\n")
	c := server.ConnectForTest(t, draft.Backend{})
	c.Open(false)
	withCredential := strings.Replace(file.String(), "GOOGLE_CLIENT_SECRET=\n", "GOOGLE_CLIENT_SECRET="+credential+"\n", 1)
	pe := c.Fail(1, protocol.MethodSpecImport, protocol.SpecImportParams{Revision: 1, Format: protocol.FormatEnv, Content: withCredential}, protocol.CodeInvalidParams)
	if pe.Data == nil || pe.Data.Reason != "credential-material" || !strings.Contains(pe.Message, "GOOGLE_CLIENT_SECRET") {
		t.Fatalf("want a credential-material refusal naming GOOGLE_CLIENT_SECRET, got %+v", pe)
	}
	for _, k := range clusterinit.SecretNameKeys() {
		if strings.Contains(pe.Message, k) {
			t.Errorf("the refusal names %s, which holds a Secret's name", k)
		}
	}
	var res protocol.SpecImportResult
	c.Call(2, protocol.MethodSpecImport, protocol.SpecImportParams{Revision: 1, Format: protocol.FormatEnv, Content: file.String()}, &res)
	var out protocol.SpecExportResult
	c.Call(3, protocol.MethodSpecExport, protocol.SpecExportParams{Format: protocol.FormatEnv}, &out)
	if out.Content != file.String() {
		t.Fatalf("the export differs:\n%s\nwant:\n%s", out.Content, file.String())
	}
	for _, k := range clusterinit.SecretNameKeys() {
		// Kept as written. A clone source hands on no SERVICES_* setting, so
		// the install ignores that one, as it ignores every SERVICES_* key.
		if !slices.Contains(res.PreservedKeys, k) || slices.Contains(res.IgnoredKeys, k) != strings.HasPrefix(k, "SERVICES_") {
			t.Errorf("%s: preserved %v, ignored %v", k, slices.Contains(res.PreservedKeys, k), slices.Contains(res.IgnoredKeys, k))
		}
	}
	if !slices.Contains(res.IgnoredKeys, "GOOGLE_CLIENT_SECRET") {
		t.Errorf("the empty credential key is not ignored: %v", res.IgnoredKeys)
	}
	if err := c.Shutdown(4); err != nil {
		t.Fatal(err)
	}
	for _, l := range c.Transcript() {
		if strings.Contains(l, credential) || strings.Contains(l, server.RedactedMarker) {
			t.Fatalf("the engine sent the credential or redacted a name: %s", l)
		}
	}
	if strings.Contains(c.Log(), credential) {
		t.Fatal("the engine logged the credential")
	}
}
