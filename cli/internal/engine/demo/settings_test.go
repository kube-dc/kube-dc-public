package demo_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/shalb/kube-dc/cli/internal/engine/demo"
	"github.com/shalb/kube-dc/cli/internal/engine/demo/demotest"
	"github.com/shalb/kube-dc/cli/internal/engine/draft"
	"github.com/shalb/kube-dc/cli/internal/engine/protocol"
)

// What the settings transcripts say happened, checked on the recorded lines
// so that recording again cannot quietly change it (DT2.07).
func TestSettingsTranscriptsRoundTrip(t *testing.T) {
	t.Run("spec-import", func(t *testing.T) {
		conv := read(t, demotest.Golden(t, "spec-import"))
		imports := conv.answersTo(protocol.MethodSpecImport)
		if len(imports) != 3 || imports[0].Error == nil || imports[0].Error.Code != protocol.CodeStale ||
			imports[1].Error == nil || imports[1].Error.Data.Reason != "credential-material" {
			t.Fatalf("imports: %+v", imports)
		}
		if msg := imports[1].Error.Message; !strings.Contains(msg, "SMTP_PASSWORD") || strings.Contains(msg, demotest.ImportedCredential) {
			t.Fatalf("the refusal must name the key, never the value: %s", msg)
		}
		var res protocol.SpecImportResult
		decode(t, imports[2].Result, &res)
		if len(res.UnconfirmedHostKeys) != 2 || res.UnconfirmedHostKeys[0].FingerprintSHA256 != demotest.PrimaryKey ||
			res.UnconfirmedHostKeys[1].FingerprintSHA256 != demotest.OtherKey {
			t.Fatalf("a file's pins must wait for a person: %+v", res.UnconfirmedHostKeys)
		}
		if strings.Join(res.PreservedKeys, ",") != "KUBE_DC_VERSION,SMTP_HOST,SMTP_PASSWORD,SOME_FUTURE_FEATURE" ||
			strings.Join(res.IgnoredKeys, ",") != "KUBE_DC_VERSION,SMTP_PASSWORD" {
			t.Fatalf("preserved %v, ignored %v", res.PreservedKeys, res.IgnoredKeys)
		}
		exports := conv.answersTo(protocol.MethodSpecExport)
		var before, after protocol.SpecExportResult
		decode(t, exports[0].Result, &before)
		decode(t, exports[1].Result, &after)
		if strings.Contains(before.Content, demotest.PrimaryKey) || strings.Contains(before.Content, demotest.OtherKey) {
			t.Fatalf("exported before a person trusted them, the pins are in the file:\n%s", before.Content)
		}
		if after.Content != demotest.ImportedSettings || strings.Contains(after.Content, "\r") {
			t.Fatalf("the file does not come back as read, with LF:\n%s", after.Content)
		}
	})
	t.Run("spec-export", func(t *testing.T) {
		conv := read(t, demotest.Golden(t, "spec-export"))
		exports := conv.answersTo(protocol.MethodSpecExport)
		var fresh, changed, again protocol.SpecExportResult
		decode(t, exports[0].Result, &fresh)
		decode(t, exports[1].Result, &changed)
		decode(t, exports[2].Result, &again)
		if !strings.HasPrefix(fresh.Content, "# kube-dc bootstrap init spec\n") || fresh.FileName != "kube-dc-init.draft.env" {
			t.Fatalf("a fresh draft exports as the installer saves it:\n%s", fresh.Content)
		}
		if strings.Replace(fresh.Content, "EMAIL=ops@example.test\n", "EMAIL=admin@example.test\n", 1) != changed.Content {
			t.Fatalf("one change must rewrite one line:\n%s\n%s", fresh.Content, changed.Content)
		}
		if again.Content != changed.Content {
			t.Fatalf("read back, the file exports differently")
		}
		var res protocol.SpecImportResult
		decode(t, conv.answersTo(protocol.MethodSpecImport)[0].Result, &res)
		if len(res.UnconfirmedHostKeys) != 0 {
			t.Fatalf("the draft's own pins are kept: %+v", res.UnconfirmedHostKeys)
		}
	})
}

// From a complete, valid draft (the demo's): a file with VM goldens and the
// shared-rbd root disk reads as a valid draft; switching the root disk to
// local keeps it valid, the golden goes, and the export reads back as a
// draft just as valid, with the same input hash. A block golden, which init
// takes only with live migration, is not used with shared-rbd.
func TestGoldensRoundTripOnAValidDraft(t *testing.T) {
	demotest.SkipWhereHashesDiffer(t)
	ctx := context.Background()
	host := draft.Host{Getenv: func(string) string { return "" }, Home: func() (string, error) { return demo.Home, nil }}
	s := draft.NewSessionOn("s-1", demo.InitialState(), host)
	fresh, err := s.SpecExport(ctx, protocol.SpecExportParams{Format: protocol.FormatEnv})
	if err != nil {
		t.Fatal(err)
	}
	st, _ := s.SpecGet(ctx, protocol.SpecGetParams{})
	if !st.Valid {
		t.Fatalf("the demo draft is not valid: %+v", st)
	}
	file := fresh.Content + "KUBE_DC_INIT_VM_STORAGE_MODE=shared-rbd\nKUBE_DC_INIT_VM_GOLDEN=ubuntu-24-04\nKUBE_DC_INIT_VM_GOLDEN_BLOCK=debian-12\n"
	res, err := s.SpecImport(ctx, protocol.SpecImportParams{Revision: st.Revision, Format: protocol.FormatEnv, Content: file})
	if err != nil {
		t.Fatal(err)
	}
	if !res.State.Valid {
		t.Fatalf("shared-rbd with a golden is not valid: %+v", res.State)
	}
	after, err := s.SpecSet(ctx, protocol.SpecSetParams{Revision: res.State.Revision, Changes: []protocol.FieldChange{{ID: "storage.vm-storage-mode", Value: "local"}}})
	if err != nil {
		t.Fatal(err)
	}
	if !after.Valid || after.InputHash == "" {
		t.Fatalf("local root disk: valid %v hash %q", after.Valid, after.InputHash)
	}
	out, err := s.SpecExport(ctx, protocol.SpecExportParams{Format: protocol.FormatEnv})
	if err != nil {
		t.Fatal(err)
	}
	// The file-system golden went with the person's change; the block
	// golden, which the draft never used, is written back as it was read.
	if strings.Contains(out.Content, "KUBE_DC_INIT_VM_GOLDEN=") || !strings.Contains(out.Content, "\nKUBE_DC_INIT_VM_GOLDEN_BLOCK=debian-12\n") {
		t.Fatalf("export:\n%s", out.Content)
	}
	back := draft.NewSessionOn("s-2", demo.InitialState(), host)
	bst, _ := back.SpecGet(ctx, protocol.SpecGetParams{})
	again, err := back.SpecImport(ctx, protocol.SpecImportParams{Revision: bst.Revision, Format: protocol.FormatEnv, Content: out.Content})
	if err != nil {
		t.Fatal(err)
	}
	if !again.State.Valid || again.State.InputHash != after.InputHash {
		t.Fatalf("read back: valid %v hash %q, draft hash %q", again.State.Valid, again.State.InputHash, after.InputHash)
	}
}

// A value a refused settings file held is kept secret on the connection.
// When a host then presents a key whose fingerprint is that value, the
// person is not asked to trust a "[REDACTED]": discovery is refused.
func TestHostKeyPromptIsNotShownRedacted(t *testing.T) {
	demotest.SkipWhereHashesDiffer(t)
	c, wait := demotest.Start(t, "success")
	if err := json.Unmarshal(c.Read(), &protocol.Message{}); err != nil {
		t.Fatal(err)
	}
	init, _ := c.Call(1, protocol.MethodInitialize, protocol.InitializeParams{Protocol: protocol.Current, Client: demotest.Client})
	demotest.Result[protocol.InitializeResult](t, init)
	m, _ := c.Call(2, protocol.MethodHostsList, protocol.HostsListParams{})
	hosts := demotest.Result[protocol.HostsListResult](t, m)
	pin := hosts.Hosts[0].HostKeySHA256
	// The file names the key the host will present, as a "credential".
	m, _ = c.Call(3, protocol.MethodSpecImport, protocol.SpecImportParams{Revision: hosts.Revision, Format: protocol.FormatEnv, Content: "# GRAFANA_ADMIN_PASSWORD=" + pin + "\n"})
	if m.Error == nil || m.Error.Data.Reason != "credential-material" {
		t.Fatalf("import: %+v", m)
	}
	// A new target drops the pin, so discovery would offer the key.
	hosts.Hosts[0].SSHTarget, hosts.Hosts[0].HostKeySHA256 = "admin@server-1.example.test", ""
	m, _ = c.Call(4, protocol.MethodHostsSet, protocol.HostsSetParams{Revision: hosts.Revision, Hosts: hosts.Hosts})
	demotest.Result[protocol.HostsListResult](t, m)
	m, _ = c.Call(5, protocol.MethodHostsDiscover, protocol.HostsDiscoverParams{Invocation: "discover"})
	if m.Error == nil || m.Error.Code != protocol.CodeBlocked || m.Error.Data.Reason != "redacted-content" {
		t.Fatalf("discovery: %+v", m)
	}
	c.Call(6, protocol.MethodShutdown, protocol.ShutdownParams{})
	c.Ended()
	if err := wait(); err != nil {
		t.Fatal(err)
	}
}
