package credential

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/shalb/kube-dc/cli/internal/auth"
)

const (
	// sessionHelperEnv selects the helper's entry point: "session" runs what
	// kube-dc session token does, "credential" what kube-dc credential does.
	sessionHelperEnv     = "KUBE_DC_TEST_SESSION_HELPER"
	sessionHelperAddrEnv = "KUBE_DC_TEST_SESSION_STUB"
	sessionHelperCAEnv   = "KUBE_DC_TEST_SESSION_CA"
)

// runSessionHelper is a helper process for the cross-process tests: it holds
// at the point where a renewal has seen the expired token and has not taken
// the lock yet, says "ready", waits for "go", then finishes and reports.
func runSessionHelper() int {
	addr := os.Getenv(sessionHelperAddrEnv)
	auth.DialContext = func(ctx context.Context, network, a string) (net.Conn, error) {
		if a != sessHost {
			return nil, fmt.Errorf("helper refuses %s", a)
		}
		return (&net.Dialer{}).DialContext(ctx, network, addr)
	}
	held := false
	hold := func() {
		held = true
		fmt.Println("ready")
		if _, err := bufio.NewReader(os.Stdin).ReadString('\n'); err != nil {
			os.Exit(2)
		}
	}
	var res helperResult
	provider, err := NewProvider()
	if err == nil {
		switch os.Getenv(sessionHelperEnv) {
		case "session":
			beforeSessionLockHook = hold
			var s *Session
			s, err = provider.SessionToken(context.Background(), SessionOptions{
				Server: sessServer, Realm: sessRealm, MinValid: DefaultMinValid,
				ApprovedCA: []string{os.Getenv(sessionHelperCAEnv)},
			})
			if err == nil {
				res.Token = s.AccessToken
			}
		default:
			expiredLoadedHook = hold
			var cred *ExecCredential
			if cred, err = provider.GetCredentialForRealm(sessServer, sessRealm); err == nil {
				res.Token = cred.Status.Token
			}
		}
	}
	if !held {
		hold()
		if err == nil {
			err = fmt.Errorf("helper found a live token before the parent released it")
		}
	}
	if err != nil {
		res.Error = err.Error()
	}
	line, _ := json.Marshal(res)
	fmt.Println("result " + string(line))
	return 0
}

// With an expired token, six processes, three kube-dc session token and
// three kube-dc credential, released together, make one token request and
// all get the same new token (the V3 harness, with the session command).
func TestSessionAndCredentialProcessesShareOneRefresh(t *testing.T) {
	f := newSessionFixture(t, -time.Minute)
	f.idp.rotate = true
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	type helper struct {
		cmd    *exec.Cmd
		stdin  io.WriteCloser
		out    *bufio.Reader
		stderr strings.Builder
	}
	modes := []string{"session", "credential", "session", "credential", "session", "credential"}
	helpers := make([]*helper, len(modes))
	for i, mode := range modes {
		h := &helper{cmd: exec.CommandContext(ctx, os.Args[0], "-test.run=^$")}
		h.cmd.Env = append(os.Environ(),
			sessionHelperEnv+"="+mode,
			sessionHelperAddrEnv+"="+f.idp.srv.Listener.Addr().String(),
			sessionHelperCAEnv+"="+f.idp.ca.SHA256,
			"HOME="+f.home, "USERPROFILE="+f.home, "REFRESH_TOKEN=", "SERVER_ENDPOINT=")
		h.cmd.Stderr = &h.stderr
		stdin, err := h.cmd.StdinPipe()
		if err != nil {
			t.Fatal(err)
		}
		stdout, err := h.cmd.StdoutPipe()
		if err != nil {
			t.Fatal(err)
		}
		if err := h.cmd.Start(); err != nil {
			t.Fatal(err)
		}
		h.stdin, h.out = stdin, bufio.NewReader(stdout)
		helpers[i] = h
	}
	for i, h := range helpers {
		if line, err := h.out.ReadString('\n'); err != nil || strings.TrimSpace(line) != "ready" {
			t.Fatalf("helper %d (%s) not ready: %q %v %s", i, modes[i], line, err, h.stderr.String())
		}
	}
	for _, h := range helpers {
		_, _ = io.WriteString(h.stdin, "go\n")
	}
	tokens := map[string]bool{}
	for i, h := range helpers {
		var res helperResult
		for {
			line, err := h.out.ReadString('\n')
			if rest, ok := strings.CutPrefix(strings.TrimSpace(line), "result "); ok {
				_ = json.Unmarshal([]byte(rest), &res)
			}
			if err != nil {
				break
			}
		}
		_ = h.cmd.Wait()
		if res.Error != "" || res.Token == "" {
			t.Errorf("helper %d (%s): %q %s", i, modes[i], res.Error, h.stderr.String())
		}
		assertNoSecrets(t, "helper output", res.Token, res.Error, h.stderr.String())
		tokens[res.Token] = true
	}
	if n := f.idp.count(); n != 1 {
		t.Errorf("%d token requests, want 1", n)
	}
	if len(tokens) != 1 {
		t.Errorf("the processes returned %d different tokens", len(tokens))
	}
}
