package draft

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"strings"
	"testing"

	"golang.org/x/crypto/ssh"

	"github.com/shalb/kube-dc/cli/internal/bootstrap/clusterinit"
	"github.com/shalb/kube-dc/cli/internal/engine/protocol"
)

const (
	keyA = "SHA256:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"
	keyB = "SHA256:BBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBA"
)

// hosts.trust pins a key for the primary and for another host, only for the
// SSH target and revision the person saw; a pinned key is never replaced;
// what it pins is what init reads, and the plan's input changes with it.
func TestHostsTrustPinsWhatAPersonConfirmed(t *testing.T) {
	ctx := context.Background()
	b, _ := Backend{}.Open(ctx, nil, protocol.ClientInfo{})
	s := b.(*Session)
	set, err := s.HostsSet(ctx, protocol.HostsSetParams{Revision: 1, Hosts: []protocol.Host{
		{ID: "server-1", SSHTarget: "admin@server-1.example.test", Role: protocol.RoleServer, Primary: true},
		{ID: "agent-1", SSHTarget: "admin@agent-1.example.test", Role: protocol.RoleAgent},
	}})
	if err != nil || set.Revision != 2 {
		t.Fatalf("hosts.set: %+v %v", set, err)
	}
	refusal := func(err error, code protocol.ErrorCode, reason string) {
		t.Helper()
		var pe *protocol.Error
		if !errors.As(err, &pe) || pe.Code != code || pe.Data == nil || pe.Data.Reason != reason {
			t.Fatalf("want %d (%s), got %v", code, reason, err)
		}
	}
	trust := func(rev int64, id, target, key string) (protocol.HostsListResult, error) {
		return s.HostsTrust(ctx, protocol.HostsTrustParams{Revision: rev, HostID: id, SSHTarget: target, FingerprintSHA256: key})
	}

	_, err = trust(1, "server-1", "admin@server-1.example.test", keyA)
	refusal(err, protocol.CodeStale, "stale-revision")
	_, err = trust(2, "server-1", "admin@server-1", keyA)
	refusal(err, protocol.CodeStale, "stale-ssh-target")
	_, err = trust(2, "server-9-holds-a-secret-0123456789", "admin@server-9.example.test", keyA)
	refusal(err, protocol.CodeNotFound, "unknown-host")
	if strings.Contains(err.Error(), "server-9") {
		t.Fatalf("an unknown host ID is repeated: %v", err)
	}
	for _, bad := range []string{"", "SHA256:x", "MD5:aa:bb", "ssh-ed25519 AAAA", "SHA256:BBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBB"} {
		_, err = trust(2, "server-1", "admin@server-1.example.test", bad)
		refusal(err, protocol.CodeInvalidParams, "invalid-fingerprint")
	}
	if got, _ := s.HostsList(ctx, protocol.HostsListParams{}); got.Revision != 2 {
		t.Fatalf("a refused trust changed the draft: %+v", got)
	}

	before, _ := s.SpecGet(ctx, protocol.SpecGetParams{})
	got, err := trust(2, "server-1", "admin@server-1.example.test", keyA)
	if err != nil || got.Revision != 3 || got.Hosts[0].HostKeySHA256 != keyA {
		t.Fatalf("trust the primary: %+v %v", got, err)
	}
	got, err = trust(3, "agent-1", "admin@agent-1.example.test", keyB)
	if err != nil || got.Revision != 4 || got.Hosts[1].HostKeySHA256 != keyB {
		t.Fatalf("trust another host: %+v %v", got, err)
	}
	draft, _ := s.Draft()
	if draft.HostKeySHA256 != keyA || draft.NodeSSHHostKeys != "agent-1="+keyB {
		t.Fatalf("the form holds %q and %q", draft.HostKeySHA256, draft.NodeSSHHostKeys)
	}
	o := &clusterinit.InitOptions{}
	if err := draft.Apply(o); err != nil || o.SSHHostKeySHA256 != keyA || o.NodeSSHHostKeys["agent-1"] != keyB {
		t.Fatalf("init reads %q %v (%v)", o.SSHHostKeySHA256, o.NodeSSHHostKeys, err)
	}
	if after, _ := s.SpecGet(ctx, protocol.SpecGetParams{}); after.Valid && before.Valid && after.InputHash == before.InputHash {
		t.Fatal("the input hash does not cover the pins")
	}

	// The same key again changes nothing; another key is a mismatch.
	if got, err = trust(4, "agent-1", "admin@agent-1.example.test", keyB); err != nil || got.Revision != 4 {
		t.Fatalf("trusting the pinned key again: %+v %v", got, err)
	}
	_, err = trust(4, "agent-1", "admin@agent-1.example.test", keyA)
	refusal(err, protocol.CodeHostKeyMismatch, "host-key-mismatch")
	_, err = trust(4, "server-1", "admin@server-1.example.test", keyB)
	refusal(err, protocol.CodeHostKeyMismatch, "host-key-mismatch")

	// A public-key line pasted from a console.
	pub, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	sshKey, err := ssh.NewPublicKey(pub)
	if err != nil {
		t.Fatal(err)
	}
	set, err = s.HostsSet(ctx, protocol.HostsSetParams{Revision: 4, Hosts: []protocol.Host{
		{ID: "server-1", SSHTarget: "admin@server-1.example.test", Role: protocol.RoleServer, Primary: true},
		{ID: "agent-1", SSHTarget: "admin@agent-1.example.test", Role: protocol.RoleAgent},
		{ID: "agent-2", SSHTarget: "admin@agent-2.example.test", Role: protocol.RoleAgent},
	}})
	if err != nil {
		t.Fatal(err)
	}
	line := strings.TrimSpace(string(ssh.MarshalAuthorizedKey(sshKey))) + " root@agent-2"
	// On the wire the member is a fingerprint only.
	_, err = trust(set.Revision, "agent-2", "admin@agent-2.example.test", line)
	refusal(err, protocol.CodeInvalidParams, "invalid-fingerprint")
	// The form layer takes the line, as the installer's field does.
	form, _ := s.Draft()
	if err := form.PinHostKey("agent-2", "admin@agent-2.example.test", line); err != nil || form.DeclaredHosts()[2].HostKeySHA256 != ssh.FingerprintSHA256(sshKey) {
		t.Fatalf("the form pins a key line as its fingerprint: %v %+v", err, form.DeclaredHosts())
	}
	got, _ = s.HostsList(ctx, protocol.HostsListParams{})

	// Pin binds to the target, not the revision.
	if rev, err := s.Pin("server-1", "admin@server-1.example.test", keyA); err != nil || rev != got.Revision {
		t.Fatalf("Pin of the pinned key: %d %v", rev, err)
	}
	_, err = s.Pin("agent-1", "admin@agent-1", keyB)
	refusal(err, protocol.CodeStale, "stale-ssh-target")
}
