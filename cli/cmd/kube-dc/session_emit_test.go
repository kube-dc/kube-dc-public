package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"sync/atomic"
	"testing"
	"time"

	"github.com/shalb/kube-dc/cli/internal/auth"
	"github.com/shalb/kube-dc/cli/internal/config"
	"github.com/shalb/kube-dc/cli/pkg/credential"
)

const emitHelperEnv = "KUBE_DC_TEST_EMIT_HELPER"

// fillPipe writes to f, a pipe nobody reads, until a write has not come back
// for half a second. That write stays blocked, and so does every later one.
func fillPipe(f *os.File) {
	var writes atomic.Int64
	go func() {
		for junk := bytes.Repeat([]byte("x"), 4096); ; writes.Add(1) {
			if _, err := f.Write(junk); err != nil {
				os.Exit(24)
			}
		}
	}()
	for seen := int64(-1); seen != writes.Load(); time.Sleep(500 * time.Millisecond) {
		seen = writes.Load()
	}
}

// TestEmitHelper is the body of the subprocess below: it holds the credential
// lock, fills its standard output and standard error (nobody reads them),
// then writes a result with a deadline 300 ms away.
func TestEmitHelper(t *testing.T) {
	if os.Getenv(emitHelperEnv) == "" {
		t.Skip("helper process only")
	}
	mgr, err := config.NewCredentialsManager()
	if err != nil {
		os.Exit(20)
	}
	snap, err := mgr.RealmSnapshot(cmdSessServer, "acme")
	if err != nil {
		os.Exit(21)
	}
	if _, err := mgr.LockSnapshot(snap, time.Time{}); err != nil {
		os.Exit(22)
	}
	fillPipe(os.Stdout)
	fillPipe(os.Stderr)
	_ = emitBounded(os.Stdout, &credential.Session{}, time.Now().Add(300*time.Millisecond))
	os.Exit(30) // not reached: emitBounded ends the process
}

// With standard output and standard error both blocked, a result that misses
// its deadline ends the process with exit 1, which releases the lock.
func TestEmitBoundedWithBlockedStreams(t *testing.T) {
	_, mgr := newCmdSession(t, time.Hour)
	outR, outW, _ := os.Pipe()
	errR, errW, _ := os.Pipe()
	defer outR.Close()
	defer errR.Close()
	cmd := exec.Command(os.Args[0], "-test.run=^TestEmitHelper$")
	cmd.Env = append(os.Environ(), emitHelperEnv+"=1")
	cmd.Stdout, cmd.Stderr = outW, errW
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	outW.Close()
	errW.Close()
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		var exit *exec.ExitError
		if !errors.As(err, &exit) || exit.ExitCode() != exitSessionOther {
			t.Fatalf("helper ended with %v, want exit %d", err, exitSessionOther)
		}
	case <-time.After(10 * time.Second):
		_ = cmd.Process.Kill()
		t.Fatal("the blocked write was not ended")
	}
	snap, _ := mgr.RealmSnapshot(cmdSessServer, "acme")
	mgr.LockWait = time.Second
	release, err := mgr.LockSnapshot(snap, time.Time{})
	if err != nil {
		t.Fatalf("the lock was not released: %v", err)
	}
	release()
}

const commandHelperEnv = "KUBE_DC_TEST_SESSION_COMMAND_HELPER"

// TestSessionCommandHelper runs the real command with its standard error
// full (nobody reads it) and a --not-after already passed, then ends as
// main would.
func TestSessionCommandHelper(t *testing.T) {
	if os.Getenv(commandHelperEnv) == "" {
		t.Skip("helper process only")
	}
	fillPipe(os.Stderr)
	// The parent's stub provider, under its real host name.
	stub := os.Getenv(commandHelperStubEnv)
	auth.DialContext = func(ctx context.Context, network, a string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, network, stub)
	}
	notAfter := time.Now().Add(-time.Second)
	args := []string{"session", "token", "--server", cmdSessServer, "--realm", "acme", "-o", "json",
		"--ca-cert-sha256", os.Getenv(commandHelperEnv)}
	switch os.Getenv(commandHelperCaseEnv) {
	case "gate": // the gate is never answered before --not-after
		notAfter = time.Now().Add(time.Second)
		args = append(args, "--renewal-gate", "stdin")
	case "request": // the provider does not answer before --not-after
		notAfter = time.Now().Add(time.Second)
	}
	args = append(args, "--not-after", notAfter.UTC().Format(time.RFC3339Nano))
	root := newRootCmd()
	root.SilenceErrors = true
	root.SetArgs(args)
	err := root.Execute()
	code, msg := classifyExecuteErr(err)
	if msg != "" {
		fmt.Fprintln(os.Stderr, msg) // as main does: blocks on the full pipe
	}
	os.Exit(code)
}

const (
	commandHelperStubEnv = "KUBE_DC_TEST_SESSION_COMMAND_STUB"
	commandHelperCaseEnv = "KUBE_DC_TEST_SESSION_COMMAND_CASE"
)

// A deadline outcome through the real command exits 1 although standard
// error is blocked: --not-after already passed, passing while the gate waits,
// and passing while the provider request is in flight.
func TestSessionCommandDeadlineWithBlockedStderr(t *testing.T) {
	for _, c := range []string{"passed", "gate", "request"} {
		t.Run(c, func(t *testing.T) { runDeadlineHelper(t, c) })
	}
}

func runDeadlineHelper(t *testing.T, which string) {
	s, _ := newCmdSession(t, -time.Minute)
	release := make(chan struct{})
	defer close(release)
	s.mu.Lock() // the server is running, and its caller is another process
	s.answer = func(w http.ResponseWriter, r *http.Request) {
		select { // the provider never answers in time
		case <-release:
		case <-time.After(10 * time.Second):
		}
	}
	s.mu.Unlock()
	errR, errW, _ := os.Pipe()
	defer errR.Close()
	inR, inW, _ := os.Pipe() // the gate's standard input: never answered
	defer inW.Close()
	var stdout bytes.Buffer
	cmd := exec.Command(os.Args[0], "-test.run=^TestSessionCommandHelper$")
	cmd.Env = append(os.Environ(), commandHelperEnv+"="+s.ca.SHA256,
		commandHelperStubEnv+"="+s.srv.Listener.Addr().String(), commandHelperCaseEnv+"="+which)
	cmd.Stderr = errW
	cmd.Stdin = inR
	cmd.Stdout = &stdout
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	errW.Close()
	inR.Close()
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		var exit *exec.ExitError
		if !errors.As(err, &exit) || exit.ExitCode() != exitSessionOther {
			t.Fatalf("%s: command ended with %v, want exit %d", which, err, exitSessionOther)
		}
		// The phase each case is about was reached: the gate case never
		// asked the provider, the request case did, once; nothing was
		// written to standard output.
		want := map[string]int{"passed": 0, "gate": 0, "request": 1}[which]
		if n := s.count(); n != want {
			t.Fatalf("%s: %d provider requests, want %d", which, n, want)
		}
		if stdout.Len() != 0 {
			t.Fatalf("%s: standard output %q", which, stdout.String())
		}
	case <-time.After(8 * time.Second):
		_ = cmd.Process.Kill()
		t.Fatalf("%s: the command hung on its blocked standard error", which)
	}
}
