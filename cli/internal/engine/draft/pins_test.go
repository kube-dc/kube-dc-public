package draft

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/shalb/kube-dc/cli/internal/bootstrap/clusterinit"
	"github.com/shalb/kube-dc/cli/internal/bootstrap/formspec"
	"github.com/shalb/kube-dc/cli/internal/engine/protocol"
)

// DT2.10 settles the DT2.05 row: hosts.set dropped a pin when it changed a
// host's SSH target, so changing the target and back, which any front end
// can do, an agent's included, turned a pinned host into one prompt.hostKey
// offers as new. A session now keeps every pin its draft held, by SSH
// target: any host declared at that target again, by hosts.set or
// spec.import, has the pin back. A pin is never replaced within a session.
func TestPinsComeBackWithTheirTarget(t *testing.T) {
	ctx := context.Background()
	s := newSettingsSession(t, nil)
	primary := protocol.Host{ID: "node-1", SSHTarget: "admin@node-1.example.test", Role: protocol.RoleServer, Primary: true}
	agent := protocol.Host{ID: "node-2", SSHTarget: "admin@node-2.example.test", Role: protocol.RoleAgent}
	set := func(hosts ...protocol.Host) (protocol.HostsListResult, error) {
		t.Helper()
		now, _ := s.HostsList(ctx, protocol.HostsListParams{})
		return s.HostsSet(ctx, protocol.HostsSetParams{Revision: now.Revision, Hosts: hosts})
	}
	pins := func(want ...string) {
		t.Helper()
		got, _ := s.HostsList(ctx, protocol.HostsListParams{})
		if len(got.Hosts) != len(want) {
			t.Fatalf("hosts %+v, want pins %q", got.Hosts, want)
		}
		for i, h := range got.Hosts {
			if h.HostKeySHA256 != want[i] {
				t.Fatalf("host %s has pin %q, want %q", h.ID, h.HostKeySHA256, want[i])
			}
		}
	}
	if _, err := set(primary, agent); err != nil {
		t.Fatal(err)
	}
	trustAll(t, s, []protocol.HostKeyPin{
		{HostID: "node-1", SSHTarget: primary.SSHTarget, FingerprintSHA256: primaryPin},
		{HostID: "node-2", SSHTarget: agent.SSHTarget, FingerprintSHA256: nodePin},
	})
	pins(primaryPin, nodePin)

	// Another target drops the pin; the old target brings it back.
	elsewhere := agent
	elsewhere.SSHTarget = "admin@192.0.2.20"
	if _, err := set(primary, elsewhere); err != nil {
		t.Fatal(err)
	}
	pins(primaryPin, "")
	back, err := set(primary, agent)
	if err != nil {
		t.Fatal(err)
	}
	pins(primaryPin, nodePin)

	// So does removing the host and adding it again, and naming the pin it
	// gets back is accepted; naming another is refused.
	if _, err := set(primary); err != nil {
		t.Fatal(err)
	}
	pins(primaryPin)
	named := agent
	named.HostKeySHA256 = nodePin
	if _, err := set(primary, named); err != nil {
		t.Fatalf("naming the pin the host gets back: %v", err)
	}
	pins(primaryPin, nodePin)
	named.HostKeySHA256 = keyB
	var pe *protocol.Error
	if _, err := set(primary, named); !errors.As(err, &pe) || pe.Code != protocol.CodeInvalidParams {
		t.Fatalf("naming another pin: %v", err)
	}
	// Changing back and forth again changes the revision only with the draft.
	if again, _ := set(primary, agent); again.Revision != back.Revision+2 {
		t.Fatalf("revision %d after %d", again.Revision, back.Revision)
	}

	// A pin is bound to its SSH target, the endpoint whose key it is, not
	// to a host's name or role (review round 1): renamed, or declared as the
	// primary at the same target, the host still has it.
	renamed := agent
	renamed.ID = "node-2b"
	if _, err := set(primary, renamed); err != nil {
		t.Fatal(err)
	}
	pins(primaryPin, nodePin)
	if _, err := set(primary); err != nil {
		t.Fatal(err)
	}
	if _, err := set(protocol.Host{ID: "node-2", SSHTarget: agent.SSHTarget, Role: protocol.RoleServer, Primary: true}); err != nil {
		t.Fatal(err)
	}
	pins(nodePin)
	if _, err := set(primary, agent); err != nil {
		t.Fatal(err)
	}
	pins(primaryPin, nodePin)

	// A file cannot take a pin away: one that declares the hosts at their
	// targets without pins, or with other ones, leaves the draft with the
	// session's pins, and lists the other ones as unconfirmed.
	file := "KUBE_DC_INIT_PRIMARY_NODE=node-1\nKUBE_DC_INIT_SSH_HOST=admin@node-1.example.test\n" +
		"KUBE_DC_INIT_NODE_SSH_HOSTS=node-2=admin@node-2.example.test\n"
	if res := importOK(t, s, file); len(res.UnconfirmedHostKeys) != 0 {
		t.Fatalf("unconfirmed %+v", res.UnconfirmedHostKeys)
	}
	pins(primaryPin, nodePin)
	out := exportOK(t, s).Content
	if !strings.Contains(out, primaryPin) || !strings.Contains(out, nodePin) {
		t.Fatalf("the export does not carry the pins the draft holds:\n%s", out)
	}
	res := importOK(t, s, file+"KUBE_DC_INIT_NODE_SSH_HOST_KEYS=node-2="+keyB+"\n")
	if len(res.UnconfirmedHostKeys) != 1 || res.UnconfirmedHostKeys[0].FingerprintSHA256 != keyB || res.UnconfirmedHostKeys[0].PinnedFingerprintSHA256 != nodePin {
		t.Fatalf("unconfirmed %+v", res.UnconfirmedHostKeys)
	}
	pins(primaryPin, nodePin)
	// Nor can one that swaps the roles or renames the hosts at the same
	// targets: each target keeps its pin.
	swapped := "KUBE_DC_INIT_PRIMARY_NODE=node-2\nKUBE_DC_INIT_SSH_HOST=admin@node-2.example.test\n" +
		"KUBE_DC_INIT_NODE_SSH_HOSTS=node-1=admin@node-1.example.test\n"
	if res := importOK(t, s, swapped); len(res.UnconfirmedHostKeys) != 0 {
		t.Fatalf("unconfirmed %+v", res.UnconfirmedHostKeys)
	}
	pins(nodePin, primaryPin)
	// A file pin for a target the session held a pin for, but the draft no
	// longer does, is the session's pin: applied, not listed.
	if _, err := set(primary); err != nil {
		t.Fatal(err)
	}
	if res := importOK(t, s, file+"KUBE_DC_INIT_NODE_SSH_HOST_KEYS=node-2="+nodePin+"\n"); len(res.UnconfirmedHostKeys) != 0 {
		t.Fatalf("unconfirmed %+v", res.UnconfirmedHostKeys)
	}
	pins(primaryPin, nodePin)

	// A host re-installed at the same target is trusted again on a new
	// connection: there the file's pin is listed and not applied.
	fresh := newSettingsSession(t, nil)
	res = importOK(t, fresh, out)
	if len(res.UnconfirmedHostKeys) != 2 {
		t.Fatalf("unconfirmed %+v", res.UnconfirmedHostKeys)
	}
	hosts, _ := fresh.HostsList(ctx, protocol.HostsListParams{})
	if _, err := fresh.HostsTrust(ctx, protocol.HostsTrustParams{Revision: hosts.Revision, HostID: "node-2", SSHTarget: agent.SSHTarget, FingerprintSHA256: keyB}); err != nil {
		t.Fatalf("trusting the new key on a new connection: %v", err)
	}
}

// Sol round 1 (28 Nov): a pin belongs to the SSH server, so it is bound to
// the endpoint, the target without its login name, and the first pin of an
// endpoint is the one kept: another login at the same address has it, two
// hosts at one target are pinned together, and another key for that
// endpoint is a mismatch.
func TestPinsAreBoundToTheEndpoint(t *testing.T) {
	ctx := context.Background()
	s := newSettingsSession(t, nil)
	set := func(hosts ...protocol.Host) protocol.HostsListResult {
		t.Helper()
		now, _ := s.HostsList(ctx, protocol.HostsListParams{})
		got, err := s.HostsSet(ctx, protocol.HostsSetParams{Revision: now.Revision, Hosts: hosts})
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	trust := func(id, target, key string) error {
		now, _ := s.HostsList(ctx, protocol.HostsListParams{})
		_, err := s.HostsTrust(ctx, protocol.HostsTrustParams{Revision: now.Revision, HostID: id, SSHTarget: target, FingerprintSHA256: key})
		return err
	}
	primary := protocol.Host{ID: "node-1", SSHTarget: "admin@192.0.2.10", Role: protocol.RoleServer, Primary: true}
	set(primary)
	if err := trust("node-1", primary.SSHTarget, primaryPin); err != nil {
		t.Fatal(err)
	}
	root := primary
	root.SSHTarget = "root@192.0.2.10"
	if got := set(root); got.Hosts[0].HostKeySHA256 != primaryPin {
		t.Fatalf("another login at the same address: %+v", got.Hosts)
	}

	// Two hosts at one target: trusting one pins both, in one step.
	shared := protocol.Host{ID: "node-2", SSHTarget: "admin@192.0.2.20", Role: protocol.RoleAgent}
	other := protocol.Host{ID: "node-3", SSHTarget: "admin@192.0.2.20", Role: protocol.RoleAgent}
	set(root, shared, other)
	if err := trust("node-2", shared.SSHTarget, nodePin); err != nil {
		t.Fatal(err)
	}
	got, _ := s.HostsList(ctx, protocol.HostsListParams{})
	for _, h := range got.Hosts[1:] {
		if h.HostKeySHA256 != nodePin {
			t.Fatalf("host %s at the shared target: %+v", h.ID, got.Hosts)
		}
	}
	// A request that changes nothing keeps the revision.
	if st, _ := s.SpecSet(ctx, protocol.SpecSetParams{Revision: got.Revision}); st.Revision != got.Revision {
		t.Fatalf("revision %d after %d", st.Revision, got.Revision)
	}
	// Another key for that endpoint is a mismatch, whichever host names it,
	// and removing and adding the host does not change that.
	var pe *protocol.Error
	if err := trust("node-3", other.SSHTarget, keyB); !errors.As(err, &pe) || pe.Code != protocol.CodeHostKeyMismatch {
		t.Fatalf("another key for a pinned endpoint: %v", err)
	}
	set(root, shared)
	set(root, shared, other)
	if got, _ := s.HostsList(ctx, protocol.HostsListParams{}); got.Hosts[2].HostKeySHA256 != nodePin {
		t.Fatalf("%+v", got.Hosts)
	}
}

// Sol round 2: an IP address is one endpoint however it is written, and a
// starting draft that pins one endpoint with two keys keeps only the first.
func TestEndpointsAreCanonical(t *testing.T) {
	for _, tc := range [][2]string{
		{"admin@2001:db8::1", "root@[2001:0db8:0000:0000:0000:0000:0000:0001]"},
		{"admin@[2001:db8::1]:2222", "root@[2001:0db8:0000:0000:0000:0000:0000:0001]:2222"},
		{"admin@192.0.2.10", "ROOT@192.0.2.10"},
		{"admin@server-1.example.test", "admin@Server-1.Example.Test"},
		{"admin@192.0.2.10:022", "admin@192.0.2.10:22"},
		{"admin@[FE80::1%LAN]:2222", "admin@[fe80:0::1%LAN]:2222"},
	} {
		if endpoint(tc[0]) != endpoint(tc[1]) {
			t.Errorf("%q and %q are different endpoints: %q, %q", tc[0], tc[1], endpoint(tc[0]), endpoint(tc[1]))
		}
	}
	if endpoint("admin@192.0.2.10:2222") == endpoint("admin@192.0.2.10") {
		t.Error("another port is the same endpoint")
	}
	if endpoint("admin@lab:22") == endpoint("admin@lab") {
		t.Error("an explicit port 22 is the endpoint without a port, which an SSH configuration may give another")
	}
	if endpoint("admin@node.example.test.") == endpoint("admin@node.example.test") {
		t.Error("a name with its root dot, which an SSH configuration may make another alias, is the same endpoint")
	}
	if endpoint("admin@[fe80::1%LAN]") == endpoint("admin@[fe80::1%lan]") {
		t.Error("an IPv6 zone of another case is the same endpoint")
	}

	s, _ := Backend{Initial: func() *formspec.State {
		st := formspec.InitialState(&clusterinit.InitOptions{})
		st.HostID, st.SSHHost, st.HostKeySHA256 = "node-1", "admin@192.0.2.10", primaryPin
		st.NodeSSHHosts, st.NodeSSHHostKeys = "node-2=root@192.0.2.10", "node-2="+nodePin
		return st
	}}.Open(context.Background(), nil, protocol.ClientInfo{})
	got, _ := s.(*Session).HostsList(context.Background(), protocol.HostsListParams{})
	for _, h := range got.Hosts {
		if h.HostKeySHA256 != primaryPin {
			t.Fatalf("a starting draft with two keys for one endpoint: %+v", got.Hosts)
		}
	}
}
