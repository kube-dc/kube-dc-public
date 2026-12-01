package draft

import (
	"bytes"
	"context"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/shalb/kube-dc/cli/internal/bootstrap/clusterinit"
	"github.com/shalb/kube-dc/cli/internal/engine/protocol"
)

// Review round 3: a CA bundle over init's bound is a field error naming the
// limit, never the path; one at the bound is read.
func TestOversizedCABundleIsAFieldError(t *testing.T) {
	c := open(t, Backend{})
	c.set(validChanges...)
	dir := t.TempDir()
	over := filepath.Join(dir, "ca-over.pem")
	if err := os.WriteFile(over, bytes.Repeat([]byte("\n"), clusterinit.MaxTrustedCABundleBytes+1), 0o600); err != nil {
		t.Fatal(err)
	}
	st := c.set(protocol.FieldChange{ID: "certificates.trusted-ca-bundle", Value: over})
	if f := fieldOf(st, "certificates.trusted-ca-bundle"); st.Valid || !strings.Contains(f.Error, "4 MiB") || strings.Contains(f.Error, over) {
		t.Fatalf("an oversized CA bundle: valid=%v %+v", st.Valid, f)
	}
	at := filepath.Join(dir, "ca.pem")
	body := caPEM(t, "Example CA")
	if err := os.WriteFile(at, append(body, bytes.Repeat([]byte("\n"), clusterinit.MaxTrustedCABundleBytes-len(body))...), 0o600); err != nil {
		t.Fatal(err)
	}
	if st = c.set(protocol.FieldChange{ID: "certificates.trusted-ca-bundle", Value: at}); !st.Valid || st.InputHash == "" {
		t.Fatalf("a CA bundle of exactly 4 MiB: %+v", fieldOf(st, "certificates.trusted-ca-bundle"))
	}
}

// Review round 3, the reported case: init refuses an existing-repo draft
// without its owner and repository, and maps the refusal to fleet.owner,
// which the form shows only for a new repository. The refusal is shown on
// the section's first visible field, Fleet mode.
func TestARefusalOnAHiddenFieldIsShownInItsSection(t *testing.T) {
	c := open(t, Backend{})
	c.set(validChanges...)
	st := c.set(protocol.FieldChange{ID: "fleet.fleet-mode", Value: "existing-repo"},
		protocol.FieldChange{ID: "fleet.owner", Value: ""}, protocol.FieldChange{ID: "fleet.repo-name", Value: ""})
	owner, mode := fieldOf(st, "fleet.owner"), fieldOf(st, "fleet.fleet-mode")
	if st.Valid || owner.Visible || !mode.Visible || !strings.Contains(mode.Error, "--github-owner") {
		t.Fatalf("valid=%v owner %+v mode %+v", st.Valid, owner, mode)
	}
}

// Review round 3: a draft that is not valid always says why on a visible
// field, and a valid one always has an input hash, over generated drafts.
func TestAnInvalidDraftAlwaysShowsAnError(t *testing.T) {
	r := rand.New(rand.NewPCG(2026, 1122))
	t.Setenv("HOME", t.TempDir())
	c := open(t, Backend{Getenv: func(k string) string {
		if k == clusterinit.KubeDCDNS01SecretKeyEnv {
			return "wJalrXUtnFEMI/K7MDENG/bPxRfiCYEXAMPLEKEY"
		}
		return ""
	}})
	shape, err := c.s.SpecDescribe(context.Background(), protocol.SpecDescribeParams{})
	if err != nil {
		t.Fatal(err)
	}
	var fields []protocol.FormField
	for _, sec := range shape.Sections {
		fields = append(fields, sec.Fields...)
	}
	texts := []string{"", "east", "kdc.east.example.test", "203.0.113.10", "192.0.2.11", "ops@example.test", "eno1", "0", "2", "sdb", "/dev/sdb", "100Gi", "not valid!", "Z0123456789ABCDEFGHIJ", "AKIAEXAMPLEEXAMPLE12"}
	invalid, valid := 0, 0
	getenv := c.s.host.Getenv
	for round := range 60 {
		// Every round starts again from the defaults.
		c = open(t, Backend{Getenv: getenv})
		c.set(validChanges...)
		for range 1 + r.IntN(6) {
			f := fields[r.IntN(len(fields))]
			value := texts[r.IntN(len(texts))]
			switch f.Kind {
			case protocol.FieldToggle:
				value = []string{"true", "false"}[r.IntN(2)]
			case protocol.FieldSelect, protocol.FieldRadio:
				value = f.Options[r.IntN(len(f.Options))].Value
			}
			cur := c.get()
			_, _ = c.s.SpecSet(context.Background(), protocol.SpecSetParams{Revision: cur.Revision, Changes: []protocol.FieldChange{{ID: f.ID, Value: value}}})
		}
		// Fields that hide others: init's refusals of the hidden ones must
		// still show.
		if r.IntN(2) == 0 {
			cur := c.get()
			_, _ = c.s.SpecSet(context.Background(), protocol.SpecSetParams{Revision: cur.Revision, Changes: []protocol.FieldChange{
				{ID: "fleet.owner", Value: ""}, {ID: "fleet.fleet-mode", Value: []string{"existing-repo", "existing-fleet", "new-repo"}[r.IntN(3)]}}})
		}
		if round%3 == 0 {
			list, _ := c.s.HostsList(context.Background(), protocol.HostsListParams{})
			_, _ = c.s.HostsSet(context.Background(), protocol.HostsSetParams{Revision: list.Revision, Hosts: []protocol.Host{
				{ID: "server-1", SSHTarget: "admin@server-1.example.test", Role: protocol.RoleServer, Primary: true, Disk: []string{"", "sdb"}[r.IntN(2)]}}})
		}
		st := c.get()
		if st.Valid {
			valid++
			if st.InputHash == "" {
				t.Fatalf("round %d: a valid draft without an input hash", round)
			}
			continue
		}
		invalid++
		if !anyVisibleError(st) {
			t.Fatalf("round %d: a draft that is not valid shows no error: %+v", round, st)
		}
	}
	if invalid == 0 || valid == 0 {
		t.Fatalf("the generator is lopsided: %d invalid, %d valid", invalid, valid)
	}
}
