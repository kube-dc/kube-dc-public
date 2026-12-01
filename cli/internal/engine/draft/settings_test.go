package draft

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/shalb/kube-dc/cli/internal/bootstrap/clusterinit"
	"github.com/shalb/kube-dc/cli/internal/bootstrap/formspec"
	"github.com/shalb/kube-dc/cli/internal/engine/protocol"
	"github.com/shalb/kube-dc/cli/internal/engine/server"
)

// inventoryKeys are the keys of docs/internal/installer-config-keys.md, the
// inventory of every settings key the platform knows, in its order.
func inventoryKeys(t *testing.T) []string {
	t.Helper()
	body, err := os.ReadFile(filepath.Join("..", "..", "..", "..", "docs", "internal", "installer-config-keys.md"))
	if err != nil {
		t.Skipf("the key inventory is not beside this module: %v", err)
	}
	var keys []string
	for _, m := range regexp.MustCompile("(?m)^\\| `([A-Z0-9_]+)` \\|").FindAllStringSubmatch(string(body), -1) {
		keys = append(keys, m[1])
	}
	want := regexp.MustCompile(`Distinct keys: \*\*([0-9]+)\*\*`).FindStringSubmatch(string(body))
	if want == nil || want[1] != strconv.Itoa(len(keys)) {
		t.Fatalf("read %d keys from the inventory, which says %v", len(keys), want)
	}
	return keys
}

const (
	primaryPin = "SHA256:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"
	nodePin    = "SHA256:CCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCA"
)

// inventoryFile is a settings file with every inventory key, each with a
// value the installer accepts, credential keys empty (a settings file holds
// no credentials), keys that hold a Secret's name with a name, credential
// file keys naming files that exist.
func inventoryFile(t *testing.T, keys []string, savedSpec bool, overrides ...map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	file := func(name string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte("example\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	special := map[string]string{
		"CLUSTER_NAME": "cloud-2", "DOMAIN": "cloud-2.example.test", "EMAIL": "ops@example.test", "NODE_EXTERNAL_IP": "192.0.2.10",
		"GPU_CATALOG_ENABLED": "false", "GPU_ENABLED": "false", "HAMI_ENABLED": "false", "GPU_NODE_MODES": "node-2=passthrough",
		"EXT_NET_CIDR": "192.0.2.0/24", "EXT_NET_GATEWAY": "192.0.2.1", "EXT_NET_MTU": "1500", "EXT_NET_VLAN_ID": "100",
		"EXT_PUBLIC_CIDR": "198.51.100.0/24", "EXT_PUBLIC_GATEWAY": "198.51.100.1", "EXT_PUBLIC_VLAN_ID": "200",
		"INGRESS_ADDRESS_LAYER": "metallb-l2", "INGRESS_HOST_CIDR": "192.0.2.0/28", "JOIN_CIDR": "100.64.0.0/16",
		"K8S_SERVICE_IP": "10.96.0.1", "KUBE_API_ARRIVAL_IP": "192.0.2.20", "KUBE_OVN_GW_TYPE": "centralized",
		"METALLB_MODE": "l2", "EXT_NET_INTERFACE": "eth0", "EXT_NET_ANCHOR_INTERFACE": "eth2", "METALLB_INTERFACE": "eth3", "NODE_CIDR": "192.0.2.0/24", "POD_CIDR": "10.16.0.0/16", "SVC_CIDR": "10.96.0.0/12",
		"CEPH_LOCAL_OSD_SIZE_GB": "50", "CEPH_OSD_COUNT": "3", "CEPH_OSD_VOLUME_SIZE_GB": "100", "SMTP_PORT": "587",
		"CEPH_NODE_1": "node-1", "CEPH_NODE_1_DEVICE": "sdb", "CEPH_NODE_2": "node-2", "CEPH_NODE_2_DEVICE": "sdc",
		"CEPH_NODE_3": "node-3", "CEPH_NODE_3_DEVICE": "sdd",
		"KUBE_DC_INIT_MODE": "install", "KUBE_DC_INIT_FLEET_MODE": "new-repo", "KUBE_DC_INIT_PRESET": "cloud-vlan",
		"KUBE_DC_INIT_PROVIDER": "github", "KUBE_DC_INIT_REPO": "/srv/kube-dc-fleet",
		"KUBE_DC_INIT_GITHUB_OWNER": "example", "KUBE_DC_INIT_GITHUB_REPO": "kube-dc-fleet",
		"KUBE_DC_INIT_SSH_HOST": "admin@node-1.example.test", "KUBE_DC_INIT_SSH_HOST_KEY_SHA256": primaryPin,
		"KUBE_DC_INIT_PRIMARY_NODE": "node-1", "KUBE_DC_INIT_NODE_SSH_HOSTS": "node-2=admin@node-2.example.test",
		"KUBE_DC_INIT_NODE_SSH_HOST_KEYS": "node-2=" + nodePin, "KUBE_DC_INIT_NODE_NICS": "node-2=eth1",
		"KUBE_DC_INIT_INGRESS_NODES": "node-1", "KUBE_DC_INIT_NODE_EGRESS_ENABLED": "false",
		"KUBE_DC_INIT_ALLOW_DNS_NOT_READY": "true", "KUBE_DC_INIT_ALLOW_NO_KVM": "true", "KUBE_DC_INIT_ALLOW_UNPINNED_ADOPT": "false",
		"KUBE_DC_INIT_GPU_ALLOW_UNASSIGNED": "false", "KUBE_DC_INIT_NO_KUBEVIRT": "false", "KUBE_DC_INIT_NO_S3_EXPOSURE": "true",
		"KUBE_DC_INIT_PAYG": "false", "KUBE_DC_INIT_VGPU_SECRET_READY": "false", "KUBE_DC_INIT_GPU_PLATFORM": "disabled",
		"KUBE_DC_INIT_INSTALLATION_KIND": "kube-dc", "KUBE_DC_INIT_MANAGED_SERVICES": "auto", "KUBE_DC_INIT_VM_STORAGE_MODE": "local",
		"KUBE_DC_INIT_SERVICES_EGRESS_PROBES": `["https://probe.example.test/"]`,
		"KUBE_DC_INIT_TLS_CERT":               file("tls.crt"), "KUBE_DC_INIT_TLS_KEY": file("tls.key"),
		"KUBE_DC_INIT_TRUSTED_CA_BUNDLE": file("ca.pem"), "KUBE_DC_INIT_DNS01_ROUTE53_SECRET_KEY_FILE": file("route53"),
		"KUBE_DC_INIT_DNS01_CLOUDFLARE_API_TOKEN_FILE": file("cloudflare"),
	}
	var b strings.Builder
	b.WriteString("# Every key of the inventory.\n\n")
	for i, k := range keys {
		if k == clusterinit.KeySpecVersion {
			if savedSpec {
				b.WriteString(k + "=1\n")
			}
			continue
		}
		v, ok := special[k]
		for _, o := range overrides {
			if ov, has := o[k]; has {
				v, ok = ov, true
			}
		}
		switch {
		case ok:
		case clusterinit.IsSecretConfigKey(k):
			v = ""
		default:
			v = "value-" + strings.ToLower(strings.ReplaceAll(k, "_", "-"))
		}
		if i%50 == 0 {
			b.WriteString("\n# Section " + strconv.Itoa(i/50+1) + "\n")
		}
		b.WriteString(k + "=" + v + "\n")
	}
	// Two keys the engine does not know, written as a person might.
	b.WriteString("\n# not in the inventory\nSITE_NOTE = \" kept as written \"\nSITE_EMPTY=\n")
	return b.String()
}

func newSettingsSession(t *testing.T, front server.Frontend) *Session {
	t.Helper()
	sess, err := Backend{Getenv: func(string) string { return "" }, Home: func() (string, error) { return "/home/operator", nil }}.Open(context.Background(), front, protocol.ClientInfo{Prompts: true})
	if err != nil {
		t.Fatal(err)
	}
	return sess.(*Session)
}

func importOK(t *testing.T, s *Session, content string) protocol.SpecImportResult {
	t.Helper()
	st, err := s.SpecGet(context.Background(), protocol.SpecGetParams{})
	if err != nil {
		t.Fatal(err)
	}
	res, err := s.SpecImport(context.Background(), protocol.SpecImportParams{Revision: st.Revision, Format: protocol.FormatEnv, Content: content})
	if err != nil {
		t.Fatalf("spec.import: %v", err)
	}
	return res
}

func exportOK(t *testing.T, s *Session) protocol.SpecExportResult {
	t.Helper()
	res, err := s.SpecExport(context.Background(), protocol.SpecExportParams{Format: protocol.FormatEnv})
	if err != nil {
		t.Fatalf("spec.export: %v", err)
	}
	return res
}

func trustAll(t *testing.T, s *Session, pins []protocol.HostKeyPin) {
	t.Helper()
	for _, p := range pins {
		hosts, _ := s.HostsList(context.Background(), protocol.HostsListParams{})
		if _, err := s.HostsTrust(context.Background(), protocol.HostsTrustParams{Revision: hosts.Revision, HostID: p.HostID, SSHTarget: p.SSHTarget, FingerprintSHA256: p.FingerprintSHA256}); err != nil {
			t.Fatalf("hosts.trust %+v: %v", p, err)
		}
	}
}

// The exit test of DT2.07: every key in installer-config-keys.md survives
// import, the draft and export unchanged, in a clone source and in a saved
// spec, read from LF and from CRLF; the output has LF line endings.
func TestEveryInventoryKeySurvivesTheRoundTrip(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("credential file paths are absolute Unix paths in the form's rule")
	}
	keys := inventoryKeys(t)
	for _, saved := range []bool{false, true} {
		for _, crlf := range []bool{false, true} {
			name := map[bool]string{false: "clone-source", true: "saved-spec"}[saved] + map[bool]string{false: "-lf", true: "-crlf"}[crlf]
			t.Run(name, func(t *testing.T) {
				want := inventoryFile(t, keys, saved)
				content := want
				if crlf {
					content = strings.ReplaceAll(want, "\n", "\r\n")
				}
				s := newSettingsSession(t, nil)
				res := importOK(t, s, content)
				if len(res.UnconfirmedHostKeys) != 2 {
					t.Fatalf("unconfirmed pins: %+v", res.UnconfirmedHostKeys)
				}
				trustAll(t, s, res.UnconfirmedHostKeys)
				// Every key is the form's (a field or host data) or listed as
				// kept as written.
				st, _ := s.Draft()
				known := formKeys(st)
				var form, kept int
				for _, k := range keys {
					if slices.Contains(res.PreservedKeys, k) {
						kept++
					}
					switch {
					case k == clusterinit.KeySpecVersion && !saved:
					case known(k):
						form++
						if slices.Contains(res.PreservedKeys, k) {
							t.Errorf("%s is a form key and listed as preserved", k)
						}
					case !slices.Contains(res.PreservedKeys, k):
						t.Errorf("%s is neither the form's nor listed as preserved", k)
					}
				}
				t.Logf("%d inventory keys: %d read by a field or host data, %d preserved; %d keys ignored by the install", len(keys), form, kept, len(res.IgnoredKeys))
				for _, k := range []string{"SITE_NOTE", "SITE_EMPTY"} {
					if !slices.Contains(res.PreservedKeys, k) {
						t.Errorf("unknown key %s is not listed as preserved", k)
					}
				}
				out := exportOK(t, s)
				if strings.Contains(out.Content, "\r") {
					t.Fatal("the export has a carriage return")
				}
				if out.Content != want {
					t.Fatalf("the export differs from the file:\n%s", lineDiff(want, out.Content))
				}
				if len(out.DroppedKeys) != 0 {
					t.Errorf("dropped: %v", out.DroppedKeys)
				}
				for _, k := range keys {
					if k == clusterinit.KeySpecVersion && !saved {
						continue
					}
					if !strings.Contains(out.Content, "\n"+k+"=") {
						t.Errorf("%s is not in the export", k)
					}
				}
				// DT2.08: a key that holds a Secret's name is a setting and
				// survives with its value; a credential key survives empty.
				var names, credentials int
				for _, k := range keys {
					switch {
					case clusterinit.IsSecretNameKey(k):
						names++
						if line := k + "=value-" + strings.ToLower(strings.ReplaceAll(k, "_", "-")) + "\n"; !strings.Contains(out.Content, "\n"+line) {
							t.Errorf("%s did not survive with its value", k)
						}
					case clusterinit.IsSecretConfigKey(k):
						credentials++
						if !strings.Contains(out.Content, "\n"+k+"=\n") {
							t.Errorf("credential key %s is not in the export empty", k)
						}
					}
				}
				if names != len(clusterinit.SecretNameKeys()) {
					t.Errorf("%d of the %d Secret-name keys are in the inventory", names, len(clusterinit.SecretNameKeys()))
				}
				t.Logf("%d Secret-name keys survived with their values, %d credential keys survived empty", names, credentials)
			})
		}
	}
}

func lineDiff(want, got string) string {
	w, g := strings.Split(want, "\n"), strings.Split(got, "\n")
	var b strings.Builder
	for i := 0; i < len(w) || i < len(g); i++ {
		var a, c string
		if i < len(w) {
			a = w[i]
		}
		if i < len(g) {
			c = g[i]
		}
		if a != c {
			b.WriteString("line " + strconv.Itoa(i+1) + "\n  want: " + a + "\n   got: " + c + "\n")
		}
	}
	return b.String()
}

// Keys the engine does not know are kept as written, with the comments, the
// blank lines, the order, quotes and spacing, and written back. A changed
// setting is rewritten in its own line and nothing else moves.
func TestImportKeepsTheFileAndExportChangesOnlyWhatChanged(t *testing.T) {
	file := strings.Join([]string{
		"# Site settings for cloud-2",
		"",
		"CLUSTER_NAME=cloud-2",
		"DOMAIN = cloud-2.example.test",
		"EMAIL=\"ops@example.test\"",
		"# not a setting the installer knows",
		"SOME_FUTURE_FEATURE='on'",
		"KUBE_DC_VERSION=v9.9.9",
		"lowercase_is_kept_as_a_comment_line",
		"",
	}, "\n")
	s := newSettingsSession(t, nil)
	res := importOK(t, s, file)
	if want := []string{"SOME_FUTURE_FEATURE", "KUBE_DC_VERSION"}; !slices.Equal(res.PreservedKeys, want) {
		t.Errorf("preserved %v, want %v", res.PreservedKeys, want)
	}
	if want := []string{"KUBE_DC_VERSION"}; !slices.Equal(res.IgnoredKeys, want) {
		t.Errorf("ignored %v, want %v", res.IgnoredKeys, want)
	}
	if got := exportOK(t, s).Content; got != file {
		t.Fatalf("untouched export differs:\n%s", lineDiff(file, got))
	}
	st, _ := s.SpecGet(context.Background(), protocol.SpecGetParams{})
	if _, err := s.SpecSet(context.Background(), protocol.SpecSetParams{Revision: st.Revision, Changes: []protocol.FieldChange{{ID: "basics.email", Value: "admin@example.test"}}}); err != nil {
		t.Fatal(err)
	}
	want := strings.Replace(file, "EMAIL=\"ops@example.test\"", "EMAIL=admin@example.test", 1)
	if got := exportOK(t, s).Content; got != want {
		t.Fatalf("export after one change:\n%s", lineDiff(want, got))
	}
	// The export reads back as the same draft.
	s2 := newSettingsSession(t, nil)
	importOK(t, s2, want)
	a, _ := s.Draft()
	b, _ := s2.Draft()
	am, _ := a.ConfigMap()
	bm, _ := b.ConfigMap()
	if !mapsEqual(am, bm) {
		t.Fatalf("the export does not read back as the draft:\n%v\n%v", am, bm)
	}
}

func mapsEqual(a, b map[string]string) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if w, ok := b[k]; !ok || w != v {
			return false
		}
	}
	return true
}

// A setting the draft no longer has is removed, every line of it; a new one
// is added at the end.
func TestExportRemovesAndAddsSettings(t *testing.T) {
	file := "CLUSTER_NAME=cloud-2\nKUBE_DC_INIT_ALLOW_DNS_NOT_READY=1\nKUBE_DC_INIT_ALLOW_DNS_NOT_READY=yes\n# end\n"
	s := newSettingsSession(t, nil)
	importOK(t, s, file)
	if got := exportOK(t, s).Content; got != file {
		t.Fatalf("untouched:\n%s", lineDiff(file, got))
	}
	st, _ := s.SpecGet(context.Background(), protocol.SpecGetParams{})
	if _, err := s.SpecSet(context.Background(), protocol.SpecSetParams{Revision: st.Revision, Changes: []protocol.FieldChange{
		{ID: "gates.allow-dns-not-ready", Value: "false"}, {ID: "basics.domain", Value: "cloud-2.example.test"}}}); err != nil {
		t.Fatal(err)
	}
	want := "CLUSTER_NAME=cloud-2\n# end\nDOMAIN=cloud-2.example.test\n"
	if got := exportOK(t, s).Content; got != want {
		t.Fatalf("after removing and adding:\n%s", lineDiff(want, got))
	}
}

// A clone source does not hand on the sibling's addresses. When the person
// sets one for this cluster, the export becomes a saved spec, which does, and
// the keys a clone source ignores are left out and named.
func TestCloneSourceBecomesASavedSpecWhenItMust(t *testing.T) {
	file := "CLUSTER_NAME=cloud-2\nEXT_NET_CIDR=203.0.113.0/24\nKUBE_DC_VERSION=v9.9.9\nSOME_FUTURE_FEATURE=on\n"
	s := newSettingsSession(t, nil)
	res := importOK(t, s, file)
	if !slices.Contains(res.IgnoredKeys, "EXT_NET_CIDR") {
		t.Fatalf("a clone source's EXT_NET_CIDR must be ignored: %v", res.IgnoredKeys)
	}
	st, _ := s.SpecGet(context.Background(), protocol.SpecGetParams{})
	if _, err := s.SpecSet(context.Background(), protocol.SpecSetParams{Revision: st.Revision, Changes: []protocol.FieldChange{{ID: "network.ext-net-cidr", Value: "192.0.2.0/24"}}}); err != nil {
		t.Fatal(err)
	}
	out := exportOK(t, s)
	if !slices.Equal(out.DroppedKeys, []string{"KUBE_DC_VERSION"}) {
		t.Errorf("dropped %v", out.DroppedKeys)
	}
	for _, line := range []string{"KUBE_DC_INIT_SPEC_VERSION=1\n", "EXT_NET_CIDR=192.0.2.0/24\n", "SOME_FUTURE_FEATURE=on\n", "CLUSTER_NAME=cloud-2\n"} {
		if !strings.Contains(out.Content, line) {
			t.Errorf("missing %q in\n%s", line, out.Content)
		}
	}
	if strings.Contains(out.Content, "KUBE_DC_VERSION") {
		t.Errorf("a saved spec would restore the sibling's release pin:\n%s", out.Content)
	}
}

// A fresh draft exports as the terminal installer saves it, and reads back.
func TestExportWithoutImportIsTheInstallersSavedDraft(t *testing.T) {
	s := newSettingsSession(t, nil)
	st, _ := s.Draft()
	o, err := st.DraftOptions()
	if err != nil {
		t.Fatal(err)
	}
	want, err := clusterinit.RenderSpec(o)
	if err != nil {
		t.Fatal(err)
	}
	out := exportOK(t, s)
	if out.Content != want || out.FileName != formspec.DraftFileName || out.Format != protocol.FormatEnv {
		t.Fatalf("export %+v, want\n%s", out, want)
	}
	importOK(t, s, out.Content)
	if again := exportOK(t, s).Content; again != want {
		t.Fatalf("export after reading it back:\n%s", lineDiff(want, again))
	}
}

type redactFront struct {
	server.Frontend
	values []string
}

func (f *redactFront) Redact(v ...string) error { f.values = append(f.values, v...); return nil }

func (f *redactFront) Redacts(text string) bool {
	for _, v := range f.values {
		if v != "" && strings.Contains(text, v) {
			return true
		}
	}
	return false
}

// A settings file holds no secrets. A file with a credential value on any
// line is refused whole; the answer names the keys and never a value, and the
// values go to the connection's redactor.
func TestImportRefusesCredentialMaterial(t *testing.T) {
	const password, token = "correct-horse-battery", "glpat-abcdefghijklmnopqrstuv"
	front := &redactFront{}
	s := newSettingsSession(t, front)
	before, _ := s.SpecGet(context.Background(), protocol.SpecGetParams{})
	file := "CLUSTER_NAME=cloud-2\nSMTP_PASSWORD=" + password + "\nSMTP_PASSWORD=\nKUBE_DC_INIT_TLS_KEY=" + token + "\nGRAFANA_ADMIN_PASSWORD=\n"
	_, err := s.SpecImport(context.Background(), protocol.SpecImportParams{Revision: before.Revision, Format: protocol.FormatEnv, Content: file})
	var pe *protocol.Error
	if !errors.As(err, &pe) || pe.Code != protocol.CodeInvalidParams || pe.Data == nil || pe.Data.Reason != "credential-material" || pe.Data.Field != "content" {
		t.Fatalf("want credential-material, got %v", err)
	}
	if !strings.Contains(pe.Message, "SMTP_PASSWORD") || !strings.Contains(pe.Message, "KUBE_DC_INIT_TLS_KEY") || strings.Contains(pe.Message, "GRAFANA_ADMIN_PASSWORD") {
		t.Errorf("message: %s", pe.Message)
	}
	if strings.Contains(pe.Message, password) || strings.Contains(pe.Message, token) {
		t.Fatalf("the refusal repeats a credential: %s", pe.Message)
	}
	if !slices.Contains(front.values, password) || !slices.Contains(front.values, token) || len(front.values) != 2 {
		t.Errorf("redactor got %d values, want the two credentials", len(front.values))
	}
	// A path that is merely missing on this host is not credential material
	// and is not handed to the redactor, even when the file is refused.
	_, _ = s.SpecImport(context.Background(), protocol.SpecImportParams{Revision: before.Revision, Format: protocol.FormatEnv,
		Content: "KUBE_DC_INIT_TLS_CERT=/nonexistent/tls.crt\nSMTP_PASSWORD=" + password + "\n"})
	if slices.Contains(front.values, "/nonexistent/tls.crt") {
		t.Error("a missing path was registered as a secret")
	}
	after, _ := s.SpecGet(context.Background(), protocol.SpecGetParams{})
	if after.Revision != before.Revision {
		t.Errorf("a refused import changed the draft")
	}
	// A comment is written back as read, so a credential in one is refused
	// too.
	_, err = s.SpecImport(context.Background(), protocol.SpecImportParams{Revision: before.Revision, Format: protocol.FormatEnv,
		Content: "CLUSTER_NAME=cloud-2\n#  SMTP_PASSWORD=\"" + password + "\"\n# GRAFANA_ADMIN_PASSWORD=\n"})
	if !errors.As(err, &pe) || pe.Data.Reason != "credential-material" || !strings.Contains(pe.Message, "SMTP_PASSWORD (in a comment or a line without =)") || strings.Contains(pe.Message, password) {
		t.Fatalf("commented-out credential: %v", err)
	}
	// Free text in a comment is not a setting and is never repeated; a
	// commented-out credential file key holding a token is refused.
	const prose = "Tr0ub4dor-and-3"
	_, err = s.SpecImport(context.Background(), protocol.SpecImportParams{Revision: before.Revision, Format: protocol.FormatEnv,
		Content: "# the old SMTP_PASSWORD was " + prose + " see ?a=b\n# export KUBE_DC_INIT_DNS01_CLOUDFLARE_API_TOKEN_FILE=abcdefghijklmnopqrstuvwxyz0123456789ABCD\n"})
	if !errors.As(err, &pe) || pe.Data.Reason != "credential-material" || strings.Contains(pe.Message, prose) ||
		!strings.Contains(pe.Message, "KUBE_DC_INIT_DNS01_CLOUDFLARE_API_TOKEN_FILE (in a comment or a line without =)") || strings.Contains(pe.Message, "SMTP_PASSWORD") {
		t.Fatalf("comments: %v", err)
	}
	// Empty credential keys are kept as written.
	res := importOK(t, s, "CLUSTER_NAME=cloud-2\nSMTP_PASSWORD=\n")
	if !slices.Contains(res.IgnoredKeys, "SMTP_PASSWORD") {
		t.Errorf("ignored %v", res.IgnoredKeys)
	}
	if got := exportOK(t, s).Content; got != "CLUSTER_NAME=cloud-2\nSMTP_PASSWORD=\n" {
		t.Errorf("export %q", got)
	}
	// A draft value equal to a value the connection keeps secret would
	// arrive redacted: export refuses instead of sending a changed file.
	st, _ := s.SpecGet(context.Background(), protocol.SpecGetParams{})
	if _, err := s.SpecSet(context.Background(), protocol.SpecSetParams{Revision: st.Revision, Changes: []protocol.FieldChange{{ID: "basics.name", Value: password}}}); err != nil {
		t.Fatal(err)
	}
	_, err = s.SpecExport(context.Background(), protocol.SpecExportParams{Format: protocol.FormatEnv})
	if !errors.As(err, &pe) || pe.Code != protocol.CodeBlocked || pe.Data.Reason != "redacted-content" || strings.Contains(pe.Message, password) {
		t.Fatalf("export of a redacted value: %v", err)
	}
}

// Line endings and the format's other refusals.
func TestImportLineEndingsAndRefusals(t *testing.T) {
	s := newSettingsSession(t, nil)
	importOK(t, s, "\uFEFFCLUSTER_NAME=cloud-2\r\n# comment\r\n")
	if got := exportOK(t, s).Content; got != "CLUSTER_NAME=cloud-2\n# comment\n" {
		t.Errorf("BOM and CRLF: %q", got)
	}
	importOK(t, s, "CLUSTER_NAME=cloud-2")
	if got := exportOK(t, s).Content; got != "CLUSTER_NAME=cloud-2\n" {
		t.Errorf("no final line break: %q", got)
	}
	for _, c := range []struct{ content, reason string }{
		{"CLUSTER_NAME=a\rDOMAIN=b\n", "line-ending"},
		{strings.Repeat("#", formspec.MaxSettingsBytes+1), "too-large"},
		{"KUBE_DC_INIT_NO_SUCH_SETTING=1\n", "invalid-settings"},
		{"cluster_name=a\n", "invalid-settings"},
		{"EXT_NET_MTU=9\n", "invalid-settings"},
		{"KUBE_DC_INIT_SPEC_VERSION=2\n", "invalid-settings"},
	} {
		st, _ := s.SpecGet(context.Background(), protocol.SpecGetParams{})
		_, err := s.SpecImport(context.Background(), protocol.SpecImportParams{Revision: st.Revision, Format: protocol.FormatEnv, Content: c.content})
		var pe *protocol.Error
		if !errors.As(err, &pe) || pe.Code != protocol.CodeInvalidParams || pe.Data.Reason != c.reason {
			t.Errorf("%.40q: want %s, got %v", c.content, c.reason, err)
		}
	}
	_, err := s.SpecImport(context.Background(), protocol.SpecImportParams{Revision: 999, Format: protocol.FormatEnv, Content: "CLUSTER_NAME=a\n"})
	var pe *protocol.Error
	if !errors.As(err, &pe) || pe.Code != protocol.CodeStale {
		t.Errorf("stale revision: %v", err)
	}
}

// A file cannot trust a host. Its pins are applied only when the draft
// already holds them for the same host and target; the others are listed
// and the draft holds no pin, until a person trusts them.
func TestImportedPinsNeedAPerson(t *testing.T) {
	file := "KUBE_DC_INIT_PRIMARY_NODE=node-1\nKUBE_DC_INIT_SSH_HOST=admin@node-1.example.test\nKUBE_DC_INIT_SSH_HOST_KEY_SHA256=" + primaryPin +
		"\nKUBE_DC_INIT_NODE_SSH_HOSTS=node-2=admin@node-2.example.test\nKUBE_DC_INIT_NODE_SSH_HOST_KEYS=node-2=" + nodePin + "\n"
	s := newSettingsSession(t, nil)
	res := importOK(t, s, file)
	want := []protocol.HostKeyPin{
		{HostID: "node-1", SSHTarget: "admin@node-1.example.test", FingerprintSHA256: primaryPin},
		{HostID: "node-2", SSHTarget: "admin@node-2.example.test", FingerprintSHA256: nodePin},
	}
	if !slices.Equal(res.UnconfirmedHostKeys, want) {
		t.Fatalf("unconfirmed %+v", res.UnconfirmedHostKeys)
	}
	hosts, _ := s.HostsList(context.Background(), protocol.HostsListParams{})
	for _, h := range hosts.Hosts {
		if h.HostKeySHA256 != "" {
			t.Fatalf("the import pinned %s", h.ID)
		}
	}
	// Exported before anyone trusted them, the pins are not in the file.
	out := exportOK(t, s).Content
	if strings.Contains(out, primaryPin) || strings.Contains(out, nodePin) {
		t.Fatalf("export carries pins the draft does not hold:\n%s", out)
	}
	// A person trusts the primary only.
	trustAll(t, s, want[:1])
	out = exportOK(t, s).Content
	if !strings.Contains(out, "KUBE_DC_INIT_SSH_HOST_KEY_SHA256="+primaryPin+"\n") || strings.Contains(out, nodePin) {
		t.Fatalf("export after trusting the primary:\n%s", out)
	}
	// Reading a file again keeps the pins the draft holds for the same host
	// and target, and nothing else.
	trustAll(t, s, want[1:])
	res = importOK(t, s, file)
	if len(res.UnconfirmedHostKeys) != 0 {
		t.Fatalf("pins the draft held were not kept: %+v", res.UnconfirmedHostKeys)
	}
	moved := strings.Replace(file, "node-2=admin@node-2.example.test", "node-2=admin@other.example.test", 1)
	res = importOK(t, s, moved)
	if len(res.UnconfirmedHostKeys) != 1 || res.UnconfirmedHostKeys[0].HostID != "node-2" || res.UnconfirmedHostKeys[0].SSHTarget != "admin@other.example.test" {
		t.Fatalf("a pin for another target was kept: %+v", res.UnconfirmedHostKeys)
	}
}

// A pin key written twice: the import offers only the line that is read,
// and the export never writes back the other line, which no person saw.
func TestDuplicatePinLineIsNotWrittenBack(t *testing.T) {
	file := "KUBE_DC_INIT_PRIMARY_NODE=node-1\nKUBE_DC_INIT_SSH_HOST=admin@node-1.example.test\n" +
		"KUBE_DC_INIT_SSH_HOST_KEY_SHA256=" + nodePin + "\nKUBE_DC_INIT_SSH_HOST_KEY_SHA256=" + primaryPin + "\n"
	s := newSettingsSession(t, nil)
	res := importOK(t, s, file)
	if len(res.UnconfirmedHostKeys) != 1 || res.UnconfirmedHostKeys[0].FingerprintSHA256 != primaryPin {
		t.Fatalf("unconfirmed %+v", res.UnconfirmedHostKeys)
	}
	if out := exportOK(t, s).Content; strings.Contains(out, nodePin) || strings.Contains(out, primaryPin) {
		t.Fatalf("untrusted export:\n%s", out)
	}
	trustAll(t, s, res.UnconfirmedHostKeys)
	want := "KUBE_DC_INIT_PRIMARY_NODE=node-1\nKUBE_DC_INIT_SSH_HOST=admin@node-1.example.test\nKUBE_DC_INIT_SSH_HOST_KEY_SHA256=" + primaryPin + "\n"
	if out := exportOK(t, s).Content; out != want {
		t.Fatalf("trusted export:\n%s", lineDiff(want, out))
	}
}

// Every accepted import is a new revision, also one that changes only the
// file (its comments, a key the install ignores): what export writes changed.
func TestEveryImportIsANewRevision(t *testing.T) {
	s := newSettingsSession(t, nil)
	a := importOK(t, s, "# a\nCLUSTER_NAME=cloud-2\n")
	b := importOK(t, s, "# b\nCLUSTER_NAME=cloud-2\nKUBE_DC_VERSION=v9.9.9\n")
	if b.State.Revision != a.State.Revision+1 {
		t.Fatalf("revisions %d then %d", a.State.Revision, b.State.Revision)
	}
	_, err := s.SpecImport(context.Background(), protocol.SpecImportParams{Revision: a.State.Revision, Format: protocol.FormatEnv, Content: "# c\n"})
	var pe *protocol.Error
	if !errors.As(err, &pe) || pe.Code != protocol.CodeStale {
		t.Fatalf("an import at the old revision: %v", err)
	}
}

// An imported credential file path that names no file on the engine host
// is dropped, as the form drops it; export refuses, as the terminal
// installer's save does, until it is entered again or cleared, and a cleared
// one is not written back.
func TestImportedCredentialPathMustBeEnteredAgain(t *testing.T) {
	file := "TLS_MODE=byo-wildcard\nKUBE_DC_INIT_TLS_CERT=/nonexistent/tls.crt\nCLUSTER_NAME=cloud-2\n"
	s := newSettingsSession(t, nil)
	importOK(t, s, file)
	_, err := s.SpecExport(context.Background(), protocol.SpecExportParams{Format: protocol.FormatEnv})
	var pe *protocol.Error
	if !errors.As(err, &pe) || pe.Code != protocol.CodeBlocked || pe.Data.Reason != "credential-file-unresolved" || pe.Data.Field != "certificates.tls-cert" {
		t.Fatalf("want credential-file-unresolved, got %v", err)
	}
	st, _ := s.SpecGet(context.Background(), protocol.SpecGetParams{})
	if _, err := s.SpecSet(context.Background(), protocol.SpecSetParams{Revision: st.Revision, Changes: []protocol.FieldChange{{ID: "certificates.tls-cert", Value: ""}}}); err != nil {
		t.Fatal(err)
	}
	if got := exportOK(t, s).Content; got != "TLS_MODE=byo-wildcard\nCLUSTER_NAME=cloud-2\n" {
		t.Fatalf("export %q", got)
	}
	// A dropped path the selected TLS mode does not use is not written
	// back either, and the export says so.
	importOK(t, s, "KUBE_DC_INIT_TLS_CERT=/nonexistent/tls.crt\nCLUSTER_NAME=cloud-2\n")
	out := exportOK(t, s)
	if out.Content != "CLUSTER_NAME=cloud-2\n" || !slices.Equal(out.DroppedKeys, []string{"KUBE_DC_INIT_TLS_CERT"}) {
		t.Fatalf("unused dropped path: %q %v", out.Content, out.DroppedKeys)
	}
}

// Every served field writes a known key: its ConfigKey, or the keys listed
// for it here, so that preservedKeys never lists a key a field edits.
func TestEveryServedFieldHasItsKeys(t *testing.T) {
	s := newSettingsSession(t, nil)
	st, _ := s.Draft()
	for _, f := range fields(st) {
		if _, listed := fieldlessKeys[f.ID]; f.ConfigKey == "" && !listed {
			t.Errorf("%s has no ConfigKey and no entry in fieldlessKeys", f.ID)
		}
	}
}

// Found by DT2.07, fixed by DT2.09: a draft whose GPU platform was off when it
// was opened compiled an empty GPU shared allocator (the legacy device
// plugin) once the platform was turned on, while a settings file without the
// key reads as init's default, auto, so export refused it. The draft now
// keeps the allocator it was opened with, and exports it: init's default when
// none was chosen, the file's when the file chose one.
func TestGPUAllocatorSurvivesTurningThePlatformOn(t *testing.T) {
	enable := func(s *Session) {
		t.Helper()
		st, _ := s.SpecGet(context.Background(), protocol.SpecGetParams{})
		if _, err := s.SpecSet(context.Background(), protocol.SpecSetParams{Revision: st.Revision, Changes: []protocol.FieldChange{{ID: "accelerators.gpu-platform", Value: "enabled"}}}); err != nil {
			t.Fatal(err)
		}
	}
	s := newSettingsSession(t, nil)
	enable(s)
	if out := exportOK(t, s).Content; !strings.Contains(out, "\nGPU_SHARED_ALLOCATOR=auto\n") {
		t.Fatalf("export without init's allocator:\n%s", out)
	}
	// A file that chose an allocator with the platform off.
	for _, allocator := range []string{"dra", "hami-device-plugin"} {
		s := newSettingsSession(t, nil)
		importOK(t, s, "GPU_SHARED_ALLOCATOR="+allocator+"\n")
		enable(s)
		out := exportOK(t, s).Content
		if !strings.HasPrefix(out, "GPU_SHARED_ALLOCATOR="+allocator+"\n") || strings.Count(out, "GPU_SHARED_ALLOCATOR=") != 1 {
			t.Fatalf("export does not keep %s:\n%s", allocator, out)
		}
		back := newSettingsSession(t, nil)
		importOK(t, back, out)
		if st, _ := back.Draft(); st.RetainedInputs["GPU_SHARED_ALLOCATOR"] != allocator {
			t.Fatalf("the export reads back with %q", st.RetainedInputs["GPU_SHARED_ALLOCATOR"])
		}
	}
	// A draft opened with the platform on keeps init's allocator.
	importOK(t, s, "KUBE_DC_INIT_GPU_PLATFORM=enabled\n")
	if out := exportOK(t, s).Content; out != "KUBE_DC_INIT_GPU_PLATFORM=enabled\n" {
		t.Fatalf("export %q", out)
	}
}

// One setting written as numbered keys: the storage disks per host
// (CEPH_NODE_<n>, CEPH_NODE_<n>_DEVICE), which the installer numbers by node
// name. Rewriting only the changed line would give node-b's slot node-a's
// new disk; the export notices that it would not read back and rewrites the
// slots in the installer's form, and nothing else: an empty value and a
// quoted one stay as written.
func TestExportRenumbersStorageSlotsWhenItMust(t *testing.T) {
	file := "KUBE_DC_INIT_SPEC_VERSION=1\nOBJECT_STORAGE_MODE=rook-ceph-multi-node\nKUBE_DC_INIT_PRIMARY_NODE=node-a\nKUBE_DC_INIT_SSH_HOST=admin@a.example.test\n" +
		"KUBE_DC_INIT_NODE_SSH_HOSTS=node-b=admin@b.example.test\nCEPH_NODE_1=node-b\nCEPH_NODE_1_DEVICE=sdc\nCEPH_NODE_2=node-a\nCEPH_NODE_2_DEVICE=sdb\n" +
		"INFRA_ATTACHMENT_PLATFORM_INGRESS_VIP=\nSOME_FLAG=\" yes \"\n"
	s := newSettingsSession(t, nil)
	importOK(t, s, file)
	if got := exportOK(t, s).Content; got != file {
		t.Fatalf("untouched:\n%s", lineDiff(file, got))
	}
	h, _ := s.HostsList(context.Background(), protocol.HostsListParams{})
	for i := range h.Hosts {
		if h.Hosts[i].ID == "node-a" {
			h.Hosts[i].Disk = "sdd"
		}
	}
	if _, err := s.HostsSet(context.Background(), protocol.HostsSetParams{Revision: h.Revision, Hosts: h.Hosts}); err != nil {
		t.Fatal(err)
	}
	want := "KUBE_DC_INIT_SPEC_VERSION=1\nOBJECT_STORAGE_MODE=rook-ceph-multi-node\nKUBE_DC_INIT_PRIMARY_NODE=node-a\nKUBE_DC_INIT_SSH_HOST=admin@a.example.test\n" +
		"KUBE_DC_INIT_NODE_SSH_HOSTS=node-b=admin@b.example.test\nCEPH_NODE_1=node-a\nCEPH_NODE_1_DEVICE=sdd\nCEPH_NODE_2=node-b\nCEPH_NODE_2_DEVICE=sdc\n" +
		"INFRA_ATTACHMENT_PLATFORM_INGRESS_VIP=\nSOME_FLAG=\" yes \"\n"
	if out := exportOK(t, s); out.Content != want || len(out.DroppedKeys) != 0 {
		t.Fatalf("after a disk change:\n%s", lineDiff(want, out.Content))
	}
}

// An edit a clone source can hold keeps the file a clone source: the
// export adds the keys that must be added and turns nothing into a saved
// spec. Here a VIP needs the platform access layer written too.
func TestCloneSourceStaysOneWhenItCan(t *testing.T) {
	s := newSettingsSession(t, nil)
	importOK(t, s, "# my site\nCLUSTER_NAME=cloud-2\n")
	st, _ := s.SpecGet(context.Background(), protocol.SpecGetParams{})
	if _, err := s.SpecSet(context.Background(), protocol.SpecSetParams{Revision: st.Revision, Changes: []protocol.FieldChange{{ID: "network.metallb-vip", Value: "192.0.2.5"}}}); err != nil {
		t.Fatal(err)
	}
	out := exportOK(t, s)
	want := "# my site\nCLUSTER_NAME=cloud-2\nINGRESS_ADDRESS_LAYER=metallb-l2\nMETALLB_FLOATING_IP=192.0.2.5\n"
	if out.Content != want || out.SavedSpec || len(out.DroppedKeys) != 0 {
		t.Fatalf("export %+v:\n%s", out, lineDiff(want, out.Content))
	}
	// When it cannot, the answer says the file became a saved spec, and a
	// quoted preserved value stays as written.
	importOK(t, s, "CLUSTER_NAME=cloud-2\nSITE_NOTE = \" kept as written \"\nKUBE_DC_VERSION=v9.9.9\n")
	st, _ = s.SpecGet(context.Background(), protocol.SpecGetParams{})
	if _, err := s.SpecSet(context.Background(), protocol.SpecSetParams{Revision: st.Revision, Changes: []protocol.FieldChange{{ID: "network.ext-net-cidr", Value: "192.0.2.0/24"}}}); err != nil {
		t.Fatal(err)
	}
	out = exportOK(t, s)
	if !out.SavedSpec || !strings.Contains(out.Content, "SITE_NOTE = \" kept as written \"\n") || !slices.Equal(out.DroppedKeys, []string{"KUBE_DC_VERSION"}) {
		t.Fatalf("saved spec %+v", out)
	}
}

// A key written twice that changes is rewritten in place of its last line,
// the one that is read, and its other lines go.
func TestChangedDuplicateStaysInPlace(t *testing.T) {
	s := newSettingsSession(t, nil)
	importOK(t, s, "EMAIL=a@example.test\nCLUSTER_NAME=cloud-2\nEMAIL=b@example.test\n# end\n")
	st, _ := s.SpecGet(context.Background(), protocol.SpecGetParams{})
	if _, err := s.SpecSet(context.Background(), protocol.SpecSetParams{Revision: st.Revision, Changes: []protocol.FieldChange{{ID: "basics.email", Value: "c@example.test"}}}); err != nil {
		t.Fatal(err)
	}
	if got, want := exportOK(t, s).Content, "CLUSTER_NAME=cloud-2\nEMAIL=c@example.test\n# end\n"; got != want {
		t.Fatalf("export:\n%s", lineDiff(want, got))
	}
}

// Credential material is found on lines the parser does not read as
// settings too, and a refusal names settings keys only; every refusal,
// a stale revision and a stray carriage return included, hands the values
// to the redactor.
func TestCredentialMaterialOnEveryLineAndEveryRefusal(t *testing.T) {
	const part, rest = "Sup3rS3cr3tPart", "rest-of-the-secret"
	for _, c := range []struct {
		name, content, reason string
		values                []string
	}{
		{"key with a space", "SMTP_PASSWORD " + part + "=" + rest + "\n", "credential-material", []string{part, rest}},
		{"export with a tab", "#export\tSMTP_PASSWORD=" + rest + "\n", "credential-material", []string{rest}},
		{"no equals sign", "SMTP_PASSWORD " + rest + "\n", "credential-material", []string{rest}},
		{"stray carriage return", "SMTP_PASSWORD=" + rest + "\nA=a\rB=b\n", "line-ending", []string{rest}},
		{"yaml style", "SMTP_PASSWORD: " + rest + "\n", "credential-material", []string{rest}},
		{"second assignment in a comment", "# A=x SMTP_PASSWORD=" + rest + "\n", "credential-material", []string{rest}},
		{"all capitals", "SMTP_PASSWORD=JBSWY3DPEHPK3PXPJBSW\n", "credential-material", []string{"JBSWY3DPEHPK3PXPJBSW"}},
		{"all capitals in a comment", "# SMTP_PASSWORD=JBSWY3DPEHPK3PXPJBSW\n", "credential-material", []string{"JBSWY3DPEHPK3PXPJBSW"}},
		{"inside another value", "SITE_NOTE=see SMTP_PASSWORD=" + rest + "\n", "credential-material", []string{rest}},
		{"inside a structured value", "SITE_HELM_VALUES={smtp: {SMTP_PASSWORD: " + rest + "}}\n", "credential-material", []string{rest}},
		{"encrypted pem with headers", "# -----BEGIN RSA PRIVATE KEY-----\n# Proc-Type: 4,ENCRYPTED\n# DEK-Info: AES-128-CBC,0011\n#\n# MIIEvQIBADANBgkqhkiG9w0BAQEFAASC\n# -----END RSA PRIVATE KEY-----\n", "credential-material", []string{"MIIEvQIBADANBgkqhkiG9w0BAQEFAASC"}},
		{"pem in a value", "SITE_TLS_KEY=\"-----BEGIN PRIVATE KEY-----\\nMIIEvQIBADANBgkqhkiG9w0BAQEFAASC\\n-----END PRIVATE KEY-----\"\n", "credential-material", []string{"MIIEvQIBADANBgkqhkiG9w0BAQEFAASC"}},
		{"json-quoted key", "SITE_JSON={\"SMTP_PASSWORD\":\"" + rest + "\"}\n", "credential-material", []string{rest}},
		{"lowercase key in a comment", "# smtp_password: " + rest + "\n", "credential-material", []string{rest}},
		{"pem body", "KUBE_DC_INIT_TLS_KEY=-----BEGIN PRIVATE KEY-----\nMIIEvQIBADANBgkqhkiG9w0BAQEFAASC\n-----END PRIVATE KEY-----\n", "credential-material", []string{"MIIEvQIBADANBgkqhkiG9w0BAQEFAASC"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			front := &redactFront{}
			s := newSettingsSession(t, front)
			st, _ := s.SpecGet(context.Background(), protocol.SpecGetParams{})
			_, err := s.SpecImport(context.Background(), protocol.SpecImportParams{Revision: st.Revision, Format: protocol.FormatEnv, Content: c.content})
			var pe *protocol.Error
			if !errors.As(err, &pe) || pe.Data.Reason != c.reason {
				t.Fatalf("want %s, got %v", c.reason, err)
			}
			for _, v := range c.values {
				if strings.Contains(pe.Message, v) {
					t.Errorf("the refusal repeats %q: %s", v, pe.Message)
				}
				if !front.Redacts(v) {
					t.Errorf("%q was not handed to the redactor", v)
				}
			}
		})
	}
	front := &redactFront{}
	s := newSettingsSession(t, front)
	if _, err := s.SpecImport(context.Background(), protocol.SpecImportParams{Revision: 99, Format: protocol.FormatEnv, Content: "SMTP_PASSWORD=" + rest + "\n"}); err == nil || !front.Redacts(rest) {
		t.Fatalf("stale: %v, redactor %v", err, front.values)
	}
}

// A cleared fleet path reads back as the default the plan uses.
func TestClearedFleetPathExports(t *testing.T) {
	s := newSettingsSession(t, nil)
	importOK(t, s, "CLUSTER_NAME=cloud-2\nKUBE_DC_INIT_REPO=/srv/fleet\n")
	st, _ := s.SpecGet(context.Background(), protocol.SpecGetParams{})
	if _, err := s.SpecSet(context.Background(), protocol.SpecSetParams{Revision: st.Revision, Changes: []protocol.FieldChange{{ID: "fleet.repo", Value: ""}}}); err != nil {
		t.Fatal(err)
	}
	if got := exportOK(t, s).Content; got != "CLUSTER_NAME=cloud-2\n" {
		t.Fatalf("export %q", got)
	}
}

// A real "export KEY=value" line names the key, and the key's own name is
// never taken for a secret: after the person fixes the file, its exports
// are not refused.
func TestExportPrefixedCredentialRegistersOnlyTheValue(t *testing.T) {
	front := &redactFront{}
	s := newSettingsSession(t, front)
	st, _ := s.SpecGet(context.Background(), protocol.SpecGetParams{})
	_, err := s.SpecImport(context.Background(), protocol.SpecImportParams{Revision: st.Revision, Format: protocol.FormatEnv, Content: "export SMTP_PASSWORD=hunter2hunter2\n"})
	var pe *protocol.Error
	if !errors.As(err, &pe) || pe.Data.Reason != "credential-material" || !strings.Contains(pe.Message, "in SMTP_PASSWORD;") {
		t.Fatalf("got %v", err)
	}
	if !slices.Equal(front.values, []string{"hunter2hunter2"}) {
		t.Fatalf("registered %q", front.values)
	}
	importOK(t, s, "CLUSTER_NAME=cloud-2\nSMTP_PASSWORD=\n")
	exportOK(t, s)
}

// realistic are settings that put the form in states the inventory's
// placeholder values do not reach: local storage, a byo-wildcard
// certificate, a BGP platform address, the shared-rbd VM root disk with
// goldens, the cloud and public network, GPUs on.
var realistic = []map[string]string{
	{"OBJECT_STORAGE_MODE": "rook-ceph-local", "CEPH_LOCAL_OSD_NODE": "node-1", "CEPH_LOCAL_OSD_DEVICE": "sdb",
		"TLS_MODE": "byo-wildcard", "INGRESS_MODE": "", "INGRESS_ADDRESS_LAYER": "metallb-bgp", "METALLB_MODE": "bgp",
		"KUBE_DC_INIT_VM_STORAGE_MODE": "shared-rbd", "KUBE_DC_INIT_VM_GOLDEN": "ubuntu-24-04", "KUBE_DC_INIT_VM_GOLDEN_BLOCK": "debian-12",
		"KUBE_DC_INIT_PRESET": "cloud+public-vlan", "GPU_DRIVER_SOURCE": "operator", "GPU_SHARED_ALLOCATOR": "auto"},
	{"OBJECT_STORAGE_MODE": "rook-ceph-multi-node", "TLS_MODE": "acme", "INGRESS_MODE": "",
		"KUBE_DC_INIT_VM_STORAGE_MODE": "shared-rbd", "KUBE_DC_INIT_VM_GOLDEN": "ubuntu-24-04",
		"KUBE_DC_INIT_GPU_PLATFORM": "enabled", "GPU_ENABLED": "true", "GPU_DRIVER_SOURCE": "operator", "GPU_SHARED_ALLOCATOR": "auto"},
}

// A cleared fleet path reads back as the default only where init gives
// one: an existing fleet has none, so its draft without a path is not
// exported as a file that reads with the default path.
func TestClearedFleetPathOfAnExistingFleetIsNotExported(t *testing.T) {
	s := newSettingsSession(t, nil)
	importOK(t, s, "CLUSTER_NAME=cloud-2\nKUBE_DC_INIT_FLEET_MODE=existing-fleet\nKUBE_DC_INIT_REPO=/srv/fleet\n")
	st, _ := s.SpecGet(context.Background(), protocol.SpecGetParams{})
	if _, err := s.SpecSet(context.Background(), protocol.SpecSetParams{Revision: st.Revision, Changes: []protocol.FieldChange{{ID: "fleet.repo", Value: ""}}}); err != nil {
		t.Fatal(err)
	}
	_, err := s.SpecExport(context.Background(), protocol.SpecExportParams{Format: protocol.FormatEnv})
	var pe *protocol.Error
	if !errors.As(err, &pe) || pe.Data.Reason != "does-not-read-back" || !strings.Contains(pe.Message, "KUBE_DC_INIT_REPO") {
		t.Fatalf("want does-not-read-back naming KUBE_DC_INIT_REPO, got %v", err)
	}
}

// VM goldens have no row and go with the shared-rbd root disk. Switching
// to the local root disk drops them from the draft (init refuses goldens
// with it), so the export leaves them out, and the file reads back as a
// draft that is just as valid, with the same input hash.
func TestVMGoldensGoWithTheSharedRootDisk(t *testing.T) {
	file := "OBJECT_STORAGE_MODE=rook-ceph-pvc\nKUBE_DC_INIT_VM_STORAGE_MODE=shared-rbd\nKUBE_DC_INIT_VM_GOLDEN=ubuntu-24-04\n"
	s := newSettingsSession(t, nil)
	res := importOK(t, s, file)
	if slices.Contains(res.PreservedKeys, "KUBE_DC_INIT_VM_GOLDEN") {
		t.Fatalf("goldens are the root disk's, not preserved: %v", res.PreservedKeys)
	}
	if out := exportOK(t, s); out.Content != file {
		t.Fatalf("untouched:\n%s", lineDiff(file, out.Content))
	}
	st, _ := s.SpecGet(context.Background(), protocol.SpecGetParams{})
	after, err := s.SpecSet(context.Background(), protocol.SpecSetParams{Revision: st.Revision, Changes: []protocol.FieldChange{{ID: "storage.vm-storage-mode", Value: "local"}}})
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range after.Fields {
		if f.Visible && strings.Contains(f.Error, "vm-golden") {
			t.Fatalf("the draft keeps goldens the person cannot clear: %s: %s", f.ID, f.Error)
		}
	}
	out := exportOK(t, s)
	if strings.Contains(out.Content, "GOLDEN") || len(out.DroppedKeys) != 0 || out.SavedSpec {
		t.Fatalf("export %+v", out)
	}
	back := newSettingsSession(t, nil)
	again := importOK(t, back, out.Content)
	if again.State.Valid != after.Valid || again.State.InputHash != after.InputHash {
		t.Fatalf("read back: valid %v hash %q, draft valid %v hash %q", again.State.Valid, again.State.InputHash, after.Valid, after.InputHash)
	}
}

// Storage slots with a gap in their numbers: a disk change renumbers them
// and the file stays a clone source.
func TestStorageSlotGapIsRenumbered(t *testing.T) {
	file := "OBJECT_STORAGE_MODE=rook-ceph-multi-node\nKUBE_DC_INIT_PRIMARY_NODE=node-a\nKUBE_DC_INIT_SSH_HOST=admin@a.example.test\n" +
		"KUBE_DC_INIT_NODE_SSH_HOSTS=node-b=admin@b.example.test\nCEPH_NODE_1=node-a\nCEPH_NODE_1_DEVICE=sdb\nCEPH_NODE_3=node-b\nCEPH_NODE_3_DEVICE=sdc\n"
	s := newSettingsSession(t, nil)
	importOK(t, s, file)
	h, _ := s.HostsList(context.Background(), protocol.HostsListParams{})
	for i := range h.Hosts {
		if h.Hosts[i].ID == "node-b" {
			h.Hosts[i].Disk = "sdd"
		}
	}
	if _, err := s.HostsSet(context.Background(), protocol.HostsSetParams{Revision: h.Revision, Hosts: h.Hosts}); err != nil {
		t.Fatal(err)
	}
	out := exportOK(t, s)
	want := "OBJECT_STORAGE_MODE=rook-ceph-multi-node\nKUBE_DC_INIT_PRIMARY_NODE=node-a\nKUBE_DC_INIT_SSH_HOST=admin@a.example.test\n" +
		"KUBE_DC_INIT_NODE_SSH_HOSTS=node-b=admin@b.example.test\nCEPH_NODE_1=node-a\nCEPH_NODE_1_DEVICE=sdb\nCEPH_NODE_2=node-b\nCEPH_NODE_2_DEVICE=sdd\n"
	if out.SavedSpec || len(out.DroppedKeys) != 0 || out.Content != want {
		t.Fatalf("export %+v:\n%s", out, lineDiff(want, out.Content))
	}
}

// Clearing a folded field a clone source does not set records an explicit
// empty, as the terminal installer's form does ("disable the Fleet
// default"). A clone source cannot carry one, so the export says it became
// a saved spec and names what a saved spec would wrongly restore.
func TestClearingAFoldedFieldIsAnExplicitEmpty(t *testing.T) {
	s := newSettingsSession(t, nil)
	res := importOK(t, s, "CLUSTER_NAME=cloud-2\nKUBE_DC_VERSION=v9.9.9\n")
	if _, err := s.SpecSet(context.Background(), protocol.SpecSetParams{Revision: res.State.Revision, Changes: []protocol.FieldChange{{ID: "network.ext-net-exclude-ips", Value: ""}}}); err != nil {
		t.Fatal(err)
	}
	out := exportOK(t, s)
	if !out.SavedSpec || !slices.Equal(out.DroppedKeys, []string{"KUBE_DC_VERSION"}) || !strings.Contains(out.Content, "\nEXT_NET_EXCLUDE_IPS=\n") {
		t.Fatalf("export %+v", out)
	}
}

// A comment banner is not a PEM block: nothing after it is taken for a
// secret, and the file is not refused for it.
func TestCommentBannerIsNotAPEMBlock(t *testing.T) {
	front := &redactFront{}
	s := newSettingsSession(t, front)
	importOK(t, s, "# -----BEGIN site block-----\nCLUSTER_NAME=cloud-2\nSOME_SETTING=ABCDEFGHIJKLMNOPQRSTUV\n")
	if len(front.values) != 0 {
		t.Fatalf("registered %q", front.values)
	}
}

// Storage slots renumbered on the way to a saved spec are not dropped.
func TestRenumberedSlotsAreNotDropped(t *testing.T) {
	file := "OBJECT_STORAGE_MODE=rook-ceph-multi-node\nKUBE_DC_INIT_PRIMARY_NODE=node-a\nKUBE_DC_INIT_SSH_HOST=admin@a.example.test\n" +
		"KUBE_DC_INIT_NODE_SSH_HOSTS=node-b=admin@b.example.test\nCEPH_NODE_1=node-a\nCEPH_NODE_1_DEVICE=sdb\nCEPH_NODE_3=node-b\nCEPH_NODE_3_DEVICE=sdc\nKUBE_DC_VERSION=v9.9.9\n"
	s := newSettingsSession(t, nil)
	importOK(t, s, file)
	st, _ := s.SpecGet(context.Background(), protocol.SpecGetParams{})
	if _, err := s.SpecSet(context.Background(), protocol.SpecSetParams{Revision: st.Revision, Changes: []protocol.FieldChange{{ID: "network.ext-net-cidr", Value: "192.0.2.0/24"}}}); err != nil {
		t.Fatal(err)
	}
	out := exportOK(t, s)
	if !out.SavedSpec || !slices.Equal(out.DroppedKeys, []string{"KUBE_DC_VERSION"}) || !strings.Contains(out.Content, "CEPH_NODE_2=node-b\n") {
		t.Fatalf("export %+v", out)
	}
}

// A pin key written twice whose last line, the one read, is empty: the
// other line is a pin no one saw, and the export never writes it back.
func TestPinLineBeforeAnEmptyOneIsNotWrittenBack(t *testing.T) {
	for _, c := range []struct{ key, pin string }{
		{"KUBE_DC_INIT_SSH_HOST_KEY_SHA256", primaryPin},
		{"KUBE_DC_INIT_NODE_SSH_HOST_KEYS", "node-2=" + nodePin},
	} {
		file := "KUBE_DC_INIT_PRIMARY_NODE=node-1\nKUBE_DC_INIT_SSH_HOST=admin@node-1.example.test\nKUBE_DC_INIT_NODE_SSH_HOSTS=node-2=admin@node-2.example.test\n" +
			c.key + "=" + c.pin + "\n" + c.key + "=\n"
		s := newSettingsSession(t, nil)
		res := importOK(t, s, file)
		if len(res.UnconfirmedHostKeys) != 0 {
			t.Fatalf("%s: unconfirmed %+v", c.key, res.UnconfirmedHostKeys)
		}
		for _, edit := range []bool{false, true} {
			if edit {
				st, _ := s.SpecGet(context.Background(), protocol.SpecGetParams{})
				if _, err := s.SpecSet(context.Background(), protocol.SpecSetParams{Revision: st.Revision, Changes: []protocol.FieldChange{{ID: "basics.email", Value: "ops@example.test"}}}); err != nil {
					t.Fatal(err)
				}
			}
			if out := exportOK(t, s).Content; strings.Contains(out, "SHA256:") {
				t.Fatalf("%s (edit %v): export carries a pin no one saw:\n%s", c.key, edit, out)
			}
		}
	}
}

// The node-egress switch is spelled without the prefix in a live
// cluster-config.env. Setting it through its field leaves one spelling in
// the file, and a saved spec does not list the other as dropped.
func TestNodeEgressSpellingsDoNotContradict(t *testing.T) {
	s := newSettingsSession(t, nil)
	importOK(t, s, "KUBE_DC_INIT_SPEC_VERSION=1\nCLUSTER_NAME=cloud-2\nEXT_NET_NODE_EGRESS_ENABLED=false\n")
	st, _ := s.SpecGet(context.Background(), protocol.SpecGetParams{})
	if _, err := s.SpecSet(context.Background(), protocol.SpecSetParams{Revision: st.Revision, Changes: []protocol.FieldChange{{ID: "network.ext-net-node-egress-enabled", Value: "true"}}}); err != nil {
		t.Fatal(err)
	}
	out := exportOK(t, s)
	if strings.Contains(out.Content, "\nEXT_NET_NODE_EGRESS_ENABLED=") || !strings.Contains(out.Content, "KUBE_DC_INIT_NODE_EGRESS_ENABLED=true\n") || len(out.DroppedKeys) != 0 {
		t.Fatalf("export %+v", out)
	}
}

// Storage slots a clone source carries but the draft does not use (a
// layout without host disks) are dropped, and named, when the export
// becomes a saved spec.
func TestUnusedSlotsAreNamedWhenDropped(t *testing.T) {
	s := newSettingsSession(t, nil)
	importOK(t, s, "OBJECT_STORAGE_MODE=rook-ceph-pvc\nCEPH_NODE_1=node-a\nCEPH_NODE_1_DEVICE=sdb\nCLUSTER_NAME=cloud-2\n")
	st, _ := s.SpecGet(context.Background(), protocol.SpecGetParams{})
	if _, err := s.SpecSet(context.Background(), protocol.SpecSetParams{Revision: st.Revision, Changes: []protocol.FieldChange{{ID: "network.ext-net-cidr", Value: "192.0.2.0/24"}}}); err != nil {
		t.Fatal(err)
	}
	out := exportOK(t, s)
	if !out.SavedSpec || !slices.Equal(out.DroppedKeys, []string{"CEPH_NODE_1", "CEPH_NODE_1_DEVICE"}) {
		t.Fatalf("export %+v", out)
	}
}

// A file cannot take away a pin a person confirmed: when its pin differs
// for the same host and target, the draft keeps the confirmed one, the
// answer shows the conflict, and hosts.trust of the file's key is a
// mismatch. A NODE=pin entry for the primary's own node is never applied.
func TestImportedPinConflictKeepsTheConfirmedPin(t *testing.T) {
	file := "KUBE_DC_INIT_PRIMARY_NODE=node-1\nKUBE_DC_INIT_SSH_HOST=admin@node-1.example.test\nKUBE_DC_INIT_NODE_SSH_HOSTS=node-2=admin@node-2.example.test\n" +
		"KUBE_DC_INIT_NODE_SSH_HOST_KEYS=node-2=" + nodePin + "\n"
	s := newSettingsSession(t, nil)
	trustAll(t, s, importOK(t, s, file).UnconfirmedHostKeys)
	other := strings.Replace(file, "node-2="+nodePin, "node-2="+primaryPin+",node-1="+nodePin, 1)
	res := importOK(t, s, other)
	var conflict, primary *protocol.HostKeyPin
	for i, p := range res.UnconfirmedHostKeys {
		switch p.HostID {
		case "node-2":
			conflict = &res.UnconfirmedHostKeys[i]
		case "node-1":
			primary = &res.UnconfirmedHostKeys[i]
		}
	}
	if conflict == nil || conflict.FingerprintSHA256 != primaryPin || conflict.PinnedFingerprintSHA256 != nodePin || primary == nil {
		t.Fatalf("unconfirmed %+v", res.UnconfirmedHostKeys)
	}
	hosts, _ := s.HostsList(context.Background(), protocol.HostsListParams{})
	for _, h := range hosts.Hosts {
		if h.ID == "node-2" && h.HostKeySHA256 != nodePin {
			t.Fatalf("the confirmed pin was taken away: %+v", h)
		}
		if h.Primary && h.HostKeySHA256 != "" {
			t.Fatalf("the primary got a pin from a node entry: %+v", h)
		}
	}
	_, err := s.HostsTrust(context.Background(), protocol.HostsTrustParams{Revision: hosts.Revision, HostID: "node-2", SSHTarget: "admin@node-2.example.test", FingerprintSHA256: primaryPin})
	var pe *protocol.Error
	if !errors.As(err, &pe) || pe.Code != protocol.CodeHostKeyMismatch {
		t.Fatalf("trusting the file's key: %v", err)
	}
	if out := exportOK(t, s).Content; strings.Contains(out, "node-1="+nodePin) || !strings.Contains(out, "node-2="+nodePin) {
		t.Fatalf("export:\n%s", out)
	}
}

// Shell and list spellings of a credential line name the key and hand on
// the value, never the key's own name.
func TestShellSpellingsRegisterOnlyTheValue(t *testing.T) {
	for _, line := range []string{"- SMTP_PASSWORD=hunter2hunter2", "readonly SMTP_PASSWORD=hunter2hunter2", "local SMTP_PASSWORD=hunter2hunter2"} {
		front := &redactFront{}
		s := newSettingsSession(t, front)
		st, _ := s.SpecGet(context.Background(), protocol.SpecGetParams{})
		_, err := s.SpecImport(context.Background(), protocol.SpecImportParams{Revision: st.Revision, Format: protocol.FormatEnv, Content: line + "\n"})
		var pe *protocol.Error
		if !errors.As(err, &pe) || pe.Data.Reason != "credential-material" {
			t.Fatalf("%q: %v", line, err)
		}
		for _, v := range front.values {
			if !strings.Contains(v, "hunter2hunter2") {
				t.Fatalf("%q: registered %q, which is not the secret", line, v)
			}
		}
		if !front.Redacts("hunter2hunter2") {
			t.Fatalf("%q: the secret was not registered", line)
		}
	}
}

// Round 7: decorated credential keys, inline comments, other keys' names
// and free text in the refusal.
func TestCredentialScanRoundSeven(t *testing.T) {
	refused := func(t *testing.T, content string, registered ...string) *protocol.Error {
		t.Helper()
		front := &redactFront{}
		s := newSettingsSession(t, front)
		st, _ := s.SpecGet(context.Background(), protocol.SpecGetParams{})
		_, err := s.SpecImport(context.Background(), protocol.SpecImportParams{Revision: st.Revision, Format: protocol.FormatEnv, Content: content})
		var pe *protocol.Error
		if !errors.As(err, &pe) || pe.Data.Reason != "credential-material" {
			t.Fatalf("%q: want credential-material, got %v", content, err)
		}
		for _, v := range registered {
			if !slices.Contains(front.values, v) {
				t.Errorf("%q: %q not registered (%q)", content, v, front.values)
			}
		}
		return pe
	}
	refused(t, "SMTP_PASSWORD=hunter2hunter2xyz  # rotated\n", "hunter2hunter2xyz")
	refused(t, "SMTP_PASSWORD=\"hunter2hunter2xyz\" # rotated\n", "hunter2hunter2xyz")
	refused(t, "GITHUB_TOKEN+=ghp_abcdefghijklmnop\n", "ghp_abcdefghijklmnop")
	refused(t, "CLOUDFLARE_API_TOKEN[0]=cf_abcdefghijklmnop\n", "cf_abcdefghijklmnop")
	refused(t, "SMTP_PASSWORD c2VjcmV0cGFzc3dvcmQ=\n", "c2VjcmV0cGFzc3dvcmQ")
	if pe := refused(t, "# Hunter2Password: rotated-value-here\n", "rotated-value-here"); strings.Contains(strings.ToUpper(pe.Message), "HUNTER2PASSWORD") {
		t.Errorf("free text repeated: %s", pe.Message)
	}
	// A comment that names two keys holds no secret.
	front := &redactFront{}
	s := newSettingsSession(t, front)
	importOK(t, s, "# SMTP_PASSWORD SMTP_USERNAME\nCLUSTER_NAME=cloud-2\n")
	if len(front.values) != 0 {
		t.Fatalf("registered %q", front.values)
	}
}

// A file that makes an agent the primary at the same target, with a NODE=pin
// entry of its own for that node, does not pin the primary with the file's
// entry. Since DT2.10 a pin is bound to its SSH target, so the primary at
// that target has the pin a person confirmed for it, and only that one.
func TestAgentPinIsNotMovedToThePrimary(t *testing.T) {
	s := newSettingsSession(t, nil)
	first := "KUBE_DC_INIT_PRIMARY_NODE=node-1\nKUBE_DC_INIT_SSH_HOST=admin@node-1.example.test\nKUBE_DC_INIT_NODE_SSH_HOSTS=node-2=admin@node-2.example.test\n" +
		"KUBE_DC_INIT_NODE_SSH_HOST_KEYS=node-2=" + nodePin + "\n"
	trustAll(t, s, importOK(t, s, first).UnconfirmedHostKeys)
	second := "KUBE_DC_INIT_PRIMARY_NODE=node-2\nKUBE_DC_INIT_SSH_HOST=admin@node-2.example.test\nKUBE_DC_INIT_NODE_SSH_HOSTS=node-2=admin@node-2.example.test\n" +
		"KUBE_DC_INIT_NODE_SSH_HOST_KEYS=node-2=" + primaryPin + "\n"
	importOK(t, s, second)
	hosts, _ := s.HostsList(context.Background(), protocol.HostsListParams{})
	for _, h := range hosts.Hosts {
		if h.Primary && h.HostKeySHA256 != nodePin {
			t.Fatalf("the primary at the confirmed target does not have the confirmed pin: %+v", h)
		}
	}
}
