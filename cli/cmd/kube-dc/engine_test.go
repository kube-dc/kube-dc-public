package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/shalb/kube-dc/cli/internal/bootstrap/setupdemo"
	"github.com/shalb/kube-dc/cli/internal/engine/demo/demotest"
	"github.com/shalb/kube-dc/cli/internal/engine/protocol"
	"github.com/spf13/pflag"
)

// engineUnderTest runs `kube-dc engine` through the real command tree, with
// pipes where a front end would be.
type engineUnderTest struct {
	t    *testing.T
	in   *io.PipeWriter
	out  *io.PipeReader
	enc  *protocol.Encoder
	dec  *protocol.Decoder
	done chan error
	diag *bytes.Buffer // read only after the command has returned
}

func startEngine(t *testing.T, flags ...string) *engineUnderTest {
	t.Helper()
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	e := &engineUnderTest{t: t, in: inW, out: outR, enc: protocol.NewEncoder(inW), dec: protocol.NewDecoder(outR), done: make(chan error, 1), diag: &bytes.Buffer{}}
	root := newRootCmd()
	root.SetArgs(append([]string{"engine"}, flags...))
	root.SetIn(inR)
	root.SetOut(outW)
	root.SetErr(e.diag)
	go func() {
		err := root.Execute()
		outW.Close()
		e.done <- err
	}()
	t.Cleanup(func() {
		inW.Close()
		outR.Close()
	})
	return e
}

func (e *engineUnderTest) call(id int, method string, params any) {
	e.t.Helper()
	m, err := protocol.NewRequest(id, method, params)
	if err != nil {
		e.t.Fatal(err)
	}
	if err := e.enc.Encode(m); err != nil {
		e.t.Fatal(err)
	}
}

// next returns the engine's next message. The decoder refuses anything on the
// stream that is not a protocol message.
func (e *engineUnderTest) next() protocol.Message {
	e.t.Helper()
	m, err := e.dec.Decode()
	if err != nil {
		e.t.Fatalf("reading from the engine: %v", err)
	}
	return m
}

// exit waits for the engine's output to end and returns the command's error.
func (e *engineUnderTest) exit() error {
	e.t.Helper()
	if m, err := e.dec.Decode(); !errors.Is(err, io.EOF) {
		e.t.Fatalf("want the end of the engine's output, got %+v, %v", m, err)
	}
	select {
	case err := <-e.done:
		return err
	case <-time.After(20 * time.Second):
		e.t.Fatal("the engine command did not return")
	}
	return nil
}

func TestEngineCommandCompletesASessionOnItsStreams(t *testing.T) {
	e := startEngine(t)

	hello := e.next()
	if hello.Method != protocol.MethodHello || !hello.IsNotification() {
		t.Fatalf("the first message is not engine.hello: %+v", hello)
	}
	var h protocol.Hello
	if err := json.Unmarshal(hello.Params, &h); err != nil {
		t.Fatal(err)
	}
	want := protocol.Hello{Protocol: protocol.Current, Capabilities: []protocol.Capability{},
		Engine: protocol.EngineInfo{Version: version, Commit: commit, OS: runtime.GOOS, Arch: runtime.GOARCH, Mode: protocol.ModeLive}}
	if fmt.Sprintf("%+v", h) != fmt.Sprintf("%+v", want) {
		t.Errorf("hello is %+v, want %+v", h, want)
	}

	e.call(1, protocol.MethodInitialize, protocol.InitializeParams{Protocol: h.Protocol,
		Client: protocol.ClientInfo{Name: "engine-command-test", Version: "0.0.1"}})
	init := e.next()
	var session protocol.InitializeResult
	if init.Error != nil || string(init.ID) != "1" || json.Unmarshal(init.Result, &session) != nil || !strings.HasPrefix(session.SessionID, "s-") {
		t.Fatalf("engine.initialize: %+v", init)
	}

	// The draft is served by the form's service layer.
	e.call(2, protocol.MethodSpecGet, protocol.SpecGetParams{})
	draft := e.next()
	var st protocol.SpecState
	if string(draft.ID) != "2" || draft.Error != nil || json.Unmarshal(draft.Result, &st) != nil || st.Revision != 1 || len(st.Fields) == 0 {
		t.Errorf("spec.get: %+v", draft)
	}
	// A method no service offers yet is refused, and the refusal says which
	// work package brings it.
	e.call(5, protocol.MethodChecksRun, protocol.ChecksRunParams{})
	refused := e.next()
	if string(refused.ID) != "5" || refused.Error == nil || refused.Error.Code != protocol.CodeUnsupported || !strings.Contains(refused.Error.Message, "DT5") {
		t.Errorf("checks.run: %+v", refused)
	}

	e.call(3, protocol.MethodCancel, protocol.CancelParams{RequestID: "2"})
	if m := e.next(); string(m.ID) != "3" || m.Error != nil {
		t.Errorf("engine.cancel: %+v", m)
	}

	e.call(4, protocol.MethodShutdown, protocol.ShutdownParams{})
	if m := e.next(); string(m.ID) != "4" || m.Error != nil || string(m.Result) != "{}" {
		t.Errorf("engine.shutdown: %+v", m)
	}
	if err := e.exit(); err != nil {
		t.Errorf("the command failed after engine.shutdown: %v", err)
	}
	if e.diag.Len() != 0 {
		t.Errorf("a clean session wrote diagnostics: %q", e.diag.String())
	}
}

func TestEngineCommandStopsCleanlyWhenItsInputEnds(t *testing.T) {
	e := startEngine(t)
	if m := e.next(); m.Method != protocol.MethodHello {
		t.Fatalf("got %+v", m)
	}
	// A line that is not a message is answered on the protocol stream and
	// noted on the diagnostics stream; neither stream gets the other's text.
	if _, err := io.WriteString(e.in, "hello?\n"); err != nil {
		t.Fatal(err)
	}
	if m := e.next(); m.Error == nil || m.Error.Code != protocol.CodeParseError || string(m.ID) != "null" {
		t.Errorf("got %+v", m)
	}
	e.in.Close()
	if err := e.exit(); err != nil {
		t.Errorf("an input that ends is a clean stop, got %v", err)
	}
	if got := e.diag.String(); !strings.HasPrefix(got, "engine: ") || strings.Contains(got, "jsonrpc") {
		t.Errorf("diagnostics: %q", got)
	}
}

func TestEngineCommandIsHiddenAndTakesNoArguments(t *testing.T) {
	root := newRootCmd()
	var help bytes.Buffer
	root.SetOut(&help)
	root.SetErr(&help)
	root.SetArgs([]string{"--help"})
	if err := root.Execute(); err != nil {
		t.Fatal(err)
	}
	for _, line := range strings.Split(help.String(), "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "engine ") {
			t.Errorf("the engine command is listed in the help: %q", line)
		}
	}
	cmd, _, err := root.Find([]string{"engine"})
	if err != nil || cmd.Name() != "engine" || !cmd.Hidden {
		t.Fatalf("kube-dc engine must exist and be hidden: %v", err)
	}
	if !strings.Contains(cmd.Long, "machine interface") {
		t.Error("the long description must say that this is the machine interface for front ends")
	}
	// It has no flag that could open a listener, and no argument at all:
	// its only flags choose a demo scenario and its pace.
	var names []string
	cmd.Flags().VisitAll(func(f *pflag.Flag) { names = append(names, f.Name) })
	if strings.Join(names, ",") != "demo,demo-pace" || cmd.PersistentFlags().HasFlags() {
		t.Errorf("the engine takes only --demo and --demo-pace:\n%s", cmd.Flags().FlagUsages())
	}
	root = newRootCmd()
	root.SetOut(io.Discard)
	root.SetErr(io.Discard)
	root.SetIn(strings.NewReader(""))
	root.SetArgs([]string{"engine", "tcp://127.0.0.1:0"})
	if err := root.Execute(); err == nil {
		t.Error("an argument was accepted")
	}
}

// `kube-dc engine --demo <scenario>` serves the golden transcript of the
// scenario: every line byte for byte, except that its engine.hello names
// this build and system rather than the recording's.
func TestEngineCommandServesTheDemoTranscripts(t *testing.T) {
	demotest.SkipWhereHashesDiffer(t)
	for _, scenario := range setupdemo.Scenarios {
		t.Run(scenario, func(t *testing.T) {
			e := startEngine(t, "--demo", scenario)
			golden := demotest.Golden(t, scenario)
			want := protocol.EngineInfo{Version: version, Commit: commit, OS: runtime.GOOS, Arch: runtime.GOARCH, Mode: protocol.ModeDemo, Scenario: scenario}
			demotest.Replay(t, demotest.Connect(t, e.in, e.out), golden, demotest.HelloOf(golden[0].Text, want))
			select {
			case err := <-e.done:
				if err != nil {
					t.Fatalf("the command failed: %v", err)
				}
			case <-time.After(20 * time.Second):
				t.Fatal("the engine command did not return")
			}
			if e.diag.Len() != 0 {
				t.Errorf("a clean demo session wrote diagnostics: %q", e.diag.String())
			}
		})
	}
}

func TestEngineCommandRefusesABadDemo(t *testing.T) {
	for _, flags := range [][]string{{"--demo", "unknown"}, {"--demo-pace", "1s"}, {"--demo", "success", "--demo-pace", "-1s"}} {
		root := newRootCmd()
		root.SetOut(io.Discard)
		root.SetErr(io.Discard)
		root.SetIn(strings.NewReader(""))
		root.SetArgs(append([]string{"engine"}, flags...))
		if err := root.Execute(); err == nil {
			t.Errorf("engine %v was accepted", flags)
		}
	}
}

// The process's standard output belongs to the protocol. While the engine
// runs, a print anywhere else in the program goes to standard error.
func TestEngineReservesStandardOutputForTheProtocol(t *testing.T) {
	dir := t.TempDir()
	stdout, err := os.Create(filepath.Join(dir, "stdout"))
	if err != nil {
		t.Fatal(err)
	}
	defer stdout.Close()
	stderr, err := os.Create(filepath.Join(dir, "stderr"))
	if err != nil {
		t.Fatal(err)
	}
	defer stderr.Close()
	realOut, realErr := os.Stdout, os.Stderr
	os.Stdout, os.Stderr = stdout, stderr
	defer func() { os.Stdout, os.Stderr = realOut, realErr }()

	protocolOut, release := reserveStdout()
	fmt.Println("a stray print")
	fmt.Fprintln(protocolOut, `{"jsonrpc":"2.0","id":1,"result":{}}`)
	release()
	if os.Stdout != stdout {
		t.Error("standard output was not given back")
	}

	gotOut, _ := os.ReadFile(stdout.Name())
	gotErr, _ := os.ReadFile(stderr.Name())
	if string(gotOut) != `{"jsonrpc":"2.0","id":1,"result":{}}`+"\n" {
		t.Errorf("the protocol stream holds %q", gotOut)
	}
	if string(gotErr) != "a stray print\n" {
		t.Errorf("standard error holds %q", gotErr)
	}
}
