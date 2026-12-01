package ssh

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net"
	"strings"
	"testing"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/agent"
)

func TestClassifyAgentAddress(t *testing.T) {
	cases := []struct {
		in      string
		network agentNetwork
		address string
		wantErr bool
	}{
		{in: `\\.\pipe\openssh-ssh-agent`, network: agentNetPipe, address: `\\.\pipe\openssh-ssh-agent`},
		{in: `//./pipe/openssh-ssh-agent`, network: agentNetPipe, address: `\\.\pipe\openssh-ssh-agent`},
		{in: `\\.\PIPE\pageant.alice.abc`, network: agentNetPipe, address: `\\.\pipe\pageant.alice.abc`},
		{in: `\\.\pipe\a\b`, network: agentNetPipe, address: `\\.\pipe\a\b`},
		{in: `\\server\pipe\openssh-ssh-agent`, wantErr: true},
		{in: `//server/pipe/openssh-ssh-agent`, wantErr: true},
		{in: `\\.\pipe\`, wantErr: true},
		{in: `\\?\pipe\x`, wantErr: true},
		{in: `\\.\mailslot\x`, wantErr: true},
		{in: `\\.\pipe\..\C:\Users\alice\file`, wantErr: true},
		{in: `//./pipe/../GLOBALROOT/Device/x`, wantErr: true},
		{in: `\\.\pipe\a\.\b`, wantErr: true},
		{in: `\\.\pipe\..\UNC\host\pipe\openssh-ssh-agent`, wantErr: true},
		{in: `//./pipe/../UNC/host/pipe/openssh-ssh-agent`, wantErr: true},
		{in: `\\.\pipe\a\..\..\C:\x`, wantErr: true},
		{in: `\\.\pipe\a\\b`, wantErr: true},
		{in: `\\.\pipe\a\`, wantErr: true},
		{in: `\\.\pipe\a..b`, network: agentNetPipe, address: `\\.\pipe\a..b`},
		{in: `/tmp/ssh-XXXX/agent.42`, network: agentNetUnix, address: `/tmp/ssh-XXXX/agent.42`},
		{in: `C:\Users\alice\agent.sock`, network: agentNetUnix, address: `C:\Users\alice\agent.sock`},
	}
	for _, tc := range cases {
		network, address, err := classifyAgentAddress(tc.in)
		if tc.wantErr {
			if err == nil {
				t.Errorf("%q: want an error, got %s %q", tc.in, network, address)
			}
			continue
		}
		if err != nil || network != tc.network || address != tc.address {
			t.Errorf("%q: got %s %q %v, want %s %q", tc.in, network, address, err, tc.network, tc.address)
		}
	}
}

func TestWindowsAgentCandidatesOrder(t *testing.T) {
	got := windowsAgentCandidates("")
	if len(got) != 2 {
		t.Fatalf("candidates=%+v", got)
	}
	if got[0].network != agentNetPipe || got[0].address != openSSHAgentPipe || got[0].pageant {
		t.Fatalf("first candidate must be the OpenSSH pipe: %+v", got[0])
	}
	if got[1].network != agentNetPipe || !got[1].pageant {
		t.Fatalf("second candidate must be Pageant: %+v", got[1])
	}

	// SSH_AUTH_SOCK names the only agent, as with OpenSSH.
	got = windowsAgentCandidates(`\\.\pipe\pageant.alice.0123`)
	if len(got) != 1 || got[0].address != `\\.\pipe\pageant.alice.0123` || got[0].network != agentNetPipe || got[0].err != nil {
		t.Fatalf("SSH_AUTH_SOCK pipe: %+v", got)
	}
	got = windowsAgentCandidates(`\\evil\pipe\openssh-ssh-agent`)
	if len(got) != 1 || got[0].err == nil {
		t.Fatalf("a remote pipe must be an unusable candidate: %+v", got)
	}
}

func TestPageantObfuscationInput(t *testing.T) {
	got := pageantObfuscationInput("Pageant")
	if len(got) != 16 || string(got[:7]) != "Pageant" {
		t.Fatalf("got %q", got)
	}
	for _, b := range got[7:] {
		if b != 0 {
			t.Fatalf("padding must be zero: %q", got)
		}
	}
	if n := len(pageantObfuscationInput(strings.Repeat("a", 15))); n != 16 {
		t.Fatalf("15 chars + NUL = 16, got %d", n)
	}
	if n := len(pageantObfuscationInput(strings.Repeat("a", 16))); n != 32 {
		t.Fatalf("16 chars + NUL = 32, got %d", n)
	}
}

func TestPageantPipeNameFraming(t *testing.T) {
	protected := []byte("0123456789abcdef")
	// PuTTY hashes put_string(): a big-endian uint32 length, then the bytes.
	sum := sha256.Sum256(append([]byte{0, 0, 0, 16}, protected...))
	want := `\\.\pipe\pageant.alice.` + hex.EncodeToString(sum[:])
	if got := pageantPipeName("alice", protected); got != want {
		t.Fatalf("got %s want %s", got, want)
	}
}

func TestPageantUserPart(t *testing.T) {
	if got := pageantUserPart("alice@corp.example", "ALICE"); got != "alice" {
		t.Fatalf("principal: %q", got)
	}
	if got := pageantUserPart("", "kube-dc"); got != "kube-dc" {
		t.Fatalf("account fallback: %q", got)
	}
}

// testAgent serves a keyring on one end of an in-memory pipe.
func testAgent(t *testing.T, keys ...ed25519.PrivateKey) io.ReadWriteCloser {
	t.Helper()
	ring := agent.NewKeyring()
	for _, k := range keys {
		if err := ring.Add(agent.AddedKey{PrivateKey: k}); err != nil {
			t.Fatal(err)
		}
	}
	client, server := net.Pipe()
	go func() { _ = agent.ServeAgent(ring, server) }()
	t.Cleanup(func() { _ = client.Close(); _ = server.Close() })
	return client
}

func testKey(t *testing.T) (ed25519.PrivateKey, ssh.Signer) {
	t.Helper()
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	s, err := ssh.NewSignerFromKey(priv)
	if err != nil {
		t.Fatal(err)
	}
	return priv, s
}

func fingerprints(signers []ssh.Signer) []string {
	var out []string
	for _, s := range signers {
		out = append(out, ssh.FingerprintSHA256(s.PublicKey()))
	}
	return out
}

func TestCollectWindowsSignersOrderAndDedupe(t *testing.T) {
	kA, sA := testKey(t)
	kB, sB := testKey(t)
	_, sC := testKey(t)
	dialed := map[string]int{}
	dial := func(c agentCandidate) (io.ReadWriteCloser, error) {
		dialed[c.label]++
		if c.pageant {
			return testAgent(t, kB, kA), nil // kA is in both agents
		}
		return testAgent(t, kA), nil
	}
	files := []ssh.Signer{sC, sB} // sB repeats Pageant's key
	got, notes := collectWindowsSigners(windowsAgentCandidates(""), dial, files)
	want := fingerprints([]ssh.Signer{sA, sB, sC})
	if g := fingerprints(got); strings.Join(g, ",") != strings.Join(want, ",") {
		t.Fatalf("signers=%v want %v", g, want)
	}
	if len(dialed) != 2 {
		t.Fatalf("both agents must be dialed: %v", dialed)
	}
	if len(notes) != 2 || !strings.Contains(notes[0], "OpenSSH agent") || !strings.Contains(notes[0], "1 key") ||
		!strings.Contains(notes[1], "Pageant: 2 key") {
		t.Fatalf("notes=%q", notes)
	}
}

func TestCollectWindowsSignersEmptyAndFailingAgents(t *testing.T) {
	kB, sB := testKey(t)
	dial := func(c agentCandidate) (io.ReadWriteCloser, error) {
		if c.pageant {
			return testAgent(t, kB), nil
		}
		return testAgent(t), nil // a running agent service with no keys
	}
	got, notes := collectWindowsSigners(windowsAgentCandidates(""), dial, nil)
	if g := fingerprints(got); len(g) != 1 || g[0] != ssh.FingerprintSHA256(sB.PublicKey()) {
		t.Fatalf("an empty OpenSSH agent must not hide Pageant's key: %v", g)
	}
	if !strings.Contains(notes[0], "no keys") {
		t.Fatalf("notes=%q", notes)
	}

	failing := func(agentCandidate) (io.ReadWriteCloser, error) { return nil, errors.New("not running (no pipe)") }
	got, notes = collectWindowsSigners(windowsAgentCandidates(""), failing, nil)
	if len(got) != 0 || len(notes) != 2 {
		t.Fatalf("got=%v notes=%q", got, notes)
	}
	err := noWindowsAuthError(notes, false)
	if !errors.Is(err, errNoWindowsAuth) {
		t.Fatalf("error must wrap errNoWindowsAuth: %v", err)
	}
	for _, want := range []string{"OpenSSH agent (" + openSSHAgentPipe + "): not running", "Pageant: not running", "OpenSSH Authentication Agent", "Pageant", "SSH_AUTH_SOCK", "IdentityFile"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error lacks %q: %v", want, err)
		}
	}
	// With SSH_AUTH_SOCK set the default agents were not looked for; say so.
	err = noWindowsAuthError([]string{"SSH_AUTH_SOCK (/tmp/x): connection refused"}, true)
	if !strings.Contains(err.Error(), "unset SSH_AUTH_SOCK") || !strings.Contains(err.Error(), "SSH_AUTH_SOCK (/tmp/x)") {
		t.Errorf("SSH_AUTH_SOCK remedy missing: %v", err)
	}
}

func TestCollectWindowsSignersUnusableSocketIsNotDialed(t *testing.T) {
	dial := func(c agentCandidate) (io.ReadWriteCloser, error) {
		t.Fatalf("dialed %+v", c)
		return nil, nil
	}
	_, sC := testKey(t)
	got, notes := collectWindowsSigners(windowsAgentCandidates(`\\evil\pipe\openssh-ssh-agent`), dial, []ssh.Signer{sC})
	if len(got) != 1 || len(notes) != 1 || !strings.Contains(notes[0], "not a named pipe on this machine") {
		t.Fatalf("got=%v notes=%q", got, notes)
	}
}
