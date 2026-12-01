//go:build windows

package ssh

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"os"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"
	"unsafe"

	"github.com/Microsoft/go-winio"
	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/agent"
	"golang.org/x/sys/windows"

	"github.com/shalb/kube-dc/cli/internal/bootstrap/ports"
)

func currentUserSID(t *testing.T) string {
	t.Helper()
	u, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		t.Fatal(err)
	}
	return u.User.Sid.String()
}

func testPipeName(t *testing.T) string {
	t.Helper()
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		t.Fatal(err)
	}
	return `\\.\pipe\kube-dc-dt206-test-` + hex.EncodeToString(b[:])
}

// servePipeAgent serves a keyring on a named pipe with the given security
// descriptor. serve=false accepts connections and never answers.
func servePipeAgent(t *testing.T, name, sddl string, serve bool, keys ...ed25519.PrivateKey) error {
	t.Helper()
	l, err := winio.ListenPipe(name, &winio.PipeConfig{SecurityDescriptor: sddl})
	if err != nil {
		return err
	}
	ring := agent.NewKeyring()
	for _, k := range keys {
		if err := ring.Add(agent.AddedKey{PrivateKey: k}); err != nil {
			t.Fatal(err)
		}
	}
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			if !serve {
				t.Cleanup(func() { _ = c.Close() })
				continue
			}
			go func() { _ = agent.ServeAgent(ring, c); _ = c.Close() }()
		}
	}()
	t.Cleanup(func() { _ = l.Close() })
	return nil
}

func TestWindowsPipeOwnedByCurrentUserIsUsed(t *testing.T) {
	k, s := testKey(t)
	name := testPipeName(t)
	sid := currentUserSID(t)
	if err := servePipeAgent(t, name, "O:"+sid+"D:P(A;;GA;;;"+sid+")", true, k); err != nil {
		t.Fatal(err)
	}
	got, notes := collectWindowsSigners(windowsAgentCandidates(name), dialWindowsAgent, nil)
	if len(got) != 1 || ssh.FingerprintSHA256(got[0].PublicKey()) != ssh.FingerprintSHA256(s.PublicKey()) {
		t.Fatalf("got=%v notes=%q", fingerprints(got), notes)
	}
	// The same pipe through the forward-slash spelling.
	fwd := "//./pipe/" + strings.TrimPrefix(name, localPipePrefix)
	if got, notes := collectWindowsSigners(windowsAgentCandidates(fwd), dialWindowsAgent, nil); len(got) != 1 {
		t.Fatalf("forward slashes: got=%v notes=%q", fingerprints(got), notes)
	}
}

// A pipe owned by another principal is refused before a single byte is
// sent. Making a pipe owned by another account needs SeRestorePrivilege;
// an elevated administrator can make one owned by the Administrators
// group, which is not the current user and not SYSTEM, so that stands in.
func TestWindowsPipeOwnedByAnotherPrincipalIsRefused(t *testing.T) {
	k, _ := testKey(t)
	name := testPipeName(t)
	sid := currentUserSID(t)
	if err := servePipeAgent(t, name, "O:BAD:P(A;;GA;;;"+sid+")(A;;GA;;;BA)", true, k); err != nil {
		t.Skipf("cannot create a pipe owned by Administrators (needs an elevated token): %v", err)
	}
	got, notes := collectWindowsSigners(windowsAgentCandidates(name), dialWindowsAgent, nil)
	if len(got) != 0 || len(notes) != 1 || !strings.Contains(notes[0], "refused: the pipe is owned by BUILTIN") || !strings.Contains(notes[0], "S-1-5-32-544") {
		t.Fatalf("got=%v notes=%q", fingerprints(got), notes)
	}
	t.Logf("note: %s", notes[0])
}

// The same with an owner that is another user: with SeRestorePrivilege an
// elevated administrator may set any owner, here a made-up user of this
// machine (the current user's SID with another RID).
func TestWindowsPipeOwnedByAnotherUserIsRefused(t *testing.T) {
	restore, err := enablePrivilege("SeRestorePrivilege")
	if err != nil {
		t.Skipf("cannot enable SeRestorePrivilege (needs an elevated administrator): %v", err)
	}
	t.Cleanup(restore)
	sid := currentUserSID(t)
	other := sid[:strings.LastIndex(sid, "-")] + "-1999"
	k, _ := testKey(t)
	name := testPipeName(t)
	if err := servePipeAgent(t, name, "O:"+other+"D:P(A;;GA;;;"+sid+")", true, k); err != nil {
		t.Skipf("cannot create a pipe owned by %s: %v", other, err)
	}
	got, notes := collectWindowsSigners(windowsAgentCandidates(name), dialWindowsAgent, nil)
	if len(got) != 0 || len(notes) != 1 || !strings.Contains(notes[0], "refused: the pipe is owned by "+other) {
		t.Fatalf("got=%v notes=%q", fingerprints(got), notes)
	}
	t.Logf("note: %s", notes[0])
}

// enablePrivilege enables a privilege for the process and returns a func
// that puts the previous state back.
func enablePrivilege(name string) (func(), error) {
	var tok windows.Token
	if err := windows.OpenProcessToken(windows.CurrentProcess(), windows.TOKEN_ADJUST_PRIVILEGES|windows.TOKEN_QUERY, &tok); err != nil {
		return nil, err
	}
	var luid windows.LUID
	n, err := windows.UTF16PtrFromString(name)
	if err != nil {
		_ = tok.Close()
		return nil, err
	}
	if err := windows.LookupPrivilegeValue(nil, n, &luid); err != nil {
		_ = tok.Close()
		return nil, err
	}
	tp := windows.Tokenprivileges{PrivilegeCount: 1}
	tp.Privileges[0] = windows.LUIDAndAttributes{Luid: luid, Attributes: windows.SE_PRIVILEGE_ENABLED}
	var prev windows.Tokenprivileges
	var prevLen uint32
	// Without the privilege this still succeeds (ERROR_NOT_ALL_ASSIGNED is
	// not returned by the wrapper); creating the pipe then fails and the
	// test is skipped.
	if err := windows.AdjustTokenPrivileges(tok, false, &tp, uint32(unsafe.Sizeof(prev)), &prev, &prevLen); err != nil {
		_ = tok.Close()
		return nil, err
	}
	return func() {
		_ = windows.AdjustTokenPrivileges(tok, false, &prev, 0, nil, nil)
		_ = tok.Close()
	}, nil
}

func TestWindowsPipeOwnerPolicy(t *testing.T) {
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		t.Fatal(err)
	}
	sid := func(typ windows.WELL_KNOWN_SID_TYPE) *windows.SID {
		s, err := windows.CreateWellKnownSid(typ)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	running := serviceState{known: true, running: true, pid: 4242}
	stopped := serviceState{known: true}
	unknown := serviceState{}
	cases := []struct {
		name      string
		owner     *windows.SID
		serverPID uint32
		svc       serviceState
		want      bool
	}{
		{"current user", user.User.Sid, 0, stopped, true},
		{"SYSTEM", sid(windows.WinLocalSystemSid), 0, stopped, true},
		{"Administrators, served by the agent service", sid(windows.WinBuiltinAdministratorsSid), 4242, running, true},
		{"Administrators, another server", sid(windows.WinBuiltinAdministratorsSid), 4243, running, false},
		{"Administrators, server unknown", sid(windows.WinBuiltinAdministratorsSid), 0, running, false},
		{"Administrators, service not running", sid(windows.WinBuiltinAdministratorsSid), 4242, stopped, false},
		{"Administrators, service state cannot be read", sid(windows.WinBuiltinAdministratorsSid), 4243, unknown, true},
		{"LocalService", sid(windows.WinLocalServiceSid), 4242, running, false},
		{"NetworkService", sid(windows.WinNetworkServiceSid), 0, unknown, false},
		{"Everyone", sid(windows.WinWorldSid), 0, unknown, false},
		{"Users", sid(windows.WinBuiltinUsersSid), 4242, running, false},
	}
	for _, tc := range cases {
		if got := pipeOwnerAllowed(tc.owner, user.User.Sid, tc.serverPID, tc.svc); got != tc.want {
			t.Errorf("%s: allowed=%v want %v", tc.name, got, tc.want)
		}
	}
}

func TestWindowsMissingPipeIsNotRunning(t *testing.T) {
	_, err := dialWindowsAgent(agentCandidate{network: agentNetPipe, address: testPipeName(t)})
	if err == nil || !strings.Contains(err.Error(), "not running") {
		t.Fatalf("err=%v", err)
	}
}

func TestWindowsRemotePipeIsNotOpened(t *testing.T) {
	if _, err := dialOwnedPipe(`\\localhost\pipe\openssh-ssh-agent`); err == nil || !strings.Contains(err.Error(), "not a named pipe on this machine") {
		t.Fatalf("err=%v", err)
	}
}

func TestWindowsHungAgentTimesOut(t *testing.T) {
	old := agentListTimeout
	agentListTimeout = 300 * time.Millisecond
	t.Cleanup(func() { agentListTimeout = old })
	name := testPipeName(t)
	sid := currentUserSID(t)
	if err := servePipeAgent(t, name, "O:"+sid+"D:P(A;;GA;;;"+sid+")", false); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	got, notes := collectWindowsSigners(windowsAgentCandidates(name), dialWindowsAgent, nil)
	if len(got) != 0 || len(notes) != 1 || !strings.Contains(notes[0], "list keys") {
		t.Fatalf("got=%v notes=%q", fingerprints(got), notes)
	}
	if d := time.Since(start); d > 5*time.Second {
		t.Fatalf("a hung agent took %s", d)
	}
}

// slowSigner answers listing at once and signs after a delay.
type slowSigner struct {
	agent.ExtendedAgent
	delay time.Duration
}

func (s slowSigner) Sign(key ssh.PublicKey, data []byte) (*ssh.Signature, error) {
	time.Sleep(s.delay)
	return s.ExtendedAgent.Sign(key, data)
}

func (s slowSigner) SignWithFlags(key ssh.PublicKey, data []byte, flags agent.SignatureFlags) (*ssh.Signature, error) {
	time.Sleep(s.delay)
	return s.ExtendedAgent.SignWithFlags(key, data, flags)
}

// A sign slower than the listing deadline must still succeed: once the
// keys are listed, reads and writes get the longer signing deadline.
func TestWindowsSlowSignOutlivesListDeadline(t *testing.T) {
	oldList, oldIO := agentListTimeout, agentIOTimeout
	agentListTimeout, agentIOTimeout = 300*time.Millisecond, 10*time.Second
	t.Cleanup(func() { agentListTimeout, agentIOTimeout = oldList, oldIO })
	k, _ := testKey(t)
	ring := agent.NewKeyring()
	if err := ring.Add(agent.AddedKey{PrivateKey: k}); err != nil {
		t.Fatal(err)
	}
	name := testPipeName(t)
	sid := currentUserSID(t)
	l, err := winio.ListenPipe(name, &winio.PipeConfig{SecurityDescriptor: "O:" + sid + "D:P(A;;GA;;;" + sid + ")"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go func() { _ = agent.ServeAgent(slowSigner{ring.(agent.ExtendedAgent), time.Second}, c); _ = c.Close() }()
		}
	}()
	got, notes := collectWindowsSigners(windowsAgentCandidates(name), dialWindowsAgent, nil)
	if len(got) != 1 {
		t.Fatalf("got=%v notes=%q", fingerprints(got), notes)
	}
	time.Sleep(time.Second) // the listing deadline has passed
	for i := 0; i < 2; i++ {
		if _, err := got[0].Sign(rand.Reader, []byte("data")); err != nil {
			t.Fatalf("sign %d after the listing deadline: %v", i, err)
		}
	}
}

// Once nothing refers to the signers, the agent connection is closed (the
// agent sees EOF): no connection is left open per SSH dial.
func TestWindowsUnusedAgentConnectionIsClosed(t *testing.T) {
	k, _ := testKey(t)
	ring := agent.NewKeyring()
	if err := ring.Add(agent.AddedKey{PrivateKey: k}); err != nil {
		t.Fatal(err)
	}
	name := testPipeName(t)
	sid := currentUserSID(t)
	l, err := winio.ListenPipe(name, &winio.PipeConfig{SecurityDescriptor: "O:" + sid + "D:P(A;;GA;;;" + sid + ")"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })
	ended := make(chan struct{})
	go func() {
		c, err := l.Accept()
		if err != nil {
			return
		}
		_ = agent.ServeAgent(ring, c)
		close(ended)
	}()
	func() {
		got, notes := collectWindowsSigners(windowsAgentCandidates(name), dialWindowsAgent, nil)
		if len(got) != 1 {
			t.Fatalf("got=%v notes=%q", fingerprints(got), notes)
		}
		if _, err := got[0].Sign(rand.Reader, []byte("data")); err != nil {
			t.Fatal(err)
		}
	}()
	deadline := time.After(10 * time.Second)
	for {
		runtime.GC()
		select {
		case <-ended:
			return
		case <-deadline:
			t.Fatal("the agent connection was not closed after its signers were dropped")
		case <-time.After(100 * time.Millisecond):
		}
	}
}

func TestWindowsPageantPipeNameShape(t *testing.T) {
	a, err := currentPageantPipeName()
	if err != nil {
		t.Fatal(err)
	}
	b, err := currentPageantPipeName()
	if err != nil {
		t.Fatal(err)
	}
	if a != b {
		t.Fatalf("name not stable: %s %s", a, b)
	}
	if !regexp.MustCompile(`^\\\\\.\\pipe\\pageant\.[^.\\]+\.[0-9a-f]{64}$`).MatchString(a) {
		t.Fatalf("name=%s", a)
	}
	t.Logf("Pageant pipe for this user: %s", a)
}

// TestLiveWindowsAgent is the DT2.06 exit test, run on a Windows machine
// with the agents set up by its verification scripts. It is skipped unless
// KUBE_DC_DT206_LIVE is set:
//
//	ok      the adapter connects to KUBE_DC_DT206_HOST and runs whoami; the
//	        signer with fingerprint KUBE_DC_DT206_WANT must be offered
//	noauth  no agent and no identity file: the adapter's error must say so
//	squat   a pipe named \\.\pipe\openssh-ssh-agent owned by the
//	        Administrators group must be refused (run with the agent
//	        service stopped)
//
// USERPROFILE should name an empty folder so no identity file is found,
// and SSH_KNOWN_HOSTS a scratch known_hosts file.
func TestLiveWindowsAgent(t *testing.T) {
	mode := os.Getenv("KUBE_DC_DT206_LIVE")
	if mode == "" {
		t.Skip("set KUBE_DC_DT206_LIVE to run against a live sshd")
	}
	host := ports.SSHHost{Hostname: envOr("KUBE_DC_DT206_HOST", "localhost"), User: envOr("KUBE_DC_DT206_USER", os.Getenv("USERNAME"))}
	if p := os.Getenv("KUBE_DC_DT206_PORT"); p != "" {
		host.Port, _ = strconv.Atoi(p)
	}
	t.Logf("SSH_AUTH_SOCK=%q USERPROFILE=%q", os.Getenv("SSH_AUTH_SOCK"), os.Getenv("USERPROFILE"))
	if name, err := currentPageantPipeName(); err == nil {
		t.Logf("Pageant pipe for this user: %s", name)
	}
	signers, notes := windowsSigners("")
	for _, n := range notes {
		t.Logf("agent: %s", n)
	}
	for _, s := range signers {
		t.Logf("signer: %s %s", s.PublicKey().Type(), ssh.FingerprintSHA256(s.PublicKey()))
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	c := New(WithAcceptNewHostKeys())
	switch mode {
	case "ok":
		want := os.Getenv("KUBE_DC_DT206_WANT")
		found := false
		for _, s := range signers {
			found = found || ssh.FingerprintSHA256(s.PublicKey()) == want
		}
		if !found {
			t.Fatalf("signer %s not offered", want)
		}
		out, key, err := c.RunCappedWithHostKey(ctx, host, "whoami", 4096)
		if err != nil {
			t.Fatalf("run: %v (output %q)", err, out)
		}
		t.Logf("whoami: %s", strings.TrimSpace(string(out)))
		t.Logf("host key: %s %s", key.Algorithm, key.FingerprintSHA256)
	case "noauth":
		_, err := c.Run(ctx, host, "whoami")
		if err == nil || !errors.Is(err, errNoWindowsAuth) {
			t.Fatalf("want the no-auth error, got %v", err)
		}
		t.Logf("error: %v", err)
	case "squat":
		k, _ := testKey(t)
		sid := currentUserSID(t)
		if err := servePipeAgent(t, openSSHAgentPipe, "O:BAD:P(A;;GA;;;"+sid+")(A;;GA;;;BA)", true, k); err != nil {
			t.Fatalf("create the squatting pipe: %v", err)
		}
		got, notes := windowsSigners("")
		for _, n := range notes {
			t.Logf("agent: %s", n)
		}
		if len(got) != 0 || len(notes) == 0 || !strings.Contains(notes[0], "refused: the pipe is owned by") {
			t.Fatalf("the squatting pipe was not refused: got=%v notes=%q", fingerprints(got), notes)
		}
		_, err := c.Run(ctx, host, "whoami")
		if err == nil || !errors.Is(err, errNoWindowsAuth) {
			t.Fatalf("want the no-auth error, got %v", err)
		}
		t.Logf("error: %v", err)
	default:
		t.Fatalf("unknown KUBE_DC_DT206_LIVE %q", mode)
	}
}

func envOr(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}
