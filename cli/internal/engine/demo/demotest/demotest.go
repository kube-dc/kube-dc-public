// Package demotest records and replays the demo engine's golden transcripts.
// It is for tests only: the demo package's own, the terminal demo's parity
// test and the engine command's.
//
// A transcript is the conversation of one scenario, one line per message, in
// the order the front end saw it:
//
//	> {"jsonrpc":"2.0","id":1,...}     a line the front end sent
//	< {"jsonrpc":"2.0","id":1,...}     a line the engine sent
//
// The first two bytes say who sent the line; the rest is the line exactly as
// it was on the wire, without its line ending. A transcript is replayed by
// sending each "> " line only after every "< " line before it has been read,
// and comparing each line read with its "< " line byte for byte.
package demotest

import (
	"bufio"
	"bytes"
	"context"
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

	"github.com/shalb/kube-dc/cli/internal/engine/demo"
	"github.com/shalb/kube-dc/cli/internal/engine/protocol"
	"github.com/shalb/kube-dc/cli/internal/engine/server"
)

// patience bounds every wait. It guards against a hang; nothing is ordered by
// it.
const patience = 30 * time.Second

// Engine is the engine.hello identity the golden transcripts are recorded
// with. The command's own hello names its build and system instead.
var Engine = protocol.EngineInfo{Version: "v0.0.0-demo", OS: "linux", Arch: "amd64", Mode: protocol.ModeDemo}

// Client is how the scripted front end introduces itself.
var Client = protocol.ClientInfo{Name: "kube-dc-demo-client", Version: "0.0.0", Prompts: true}

// Line is one message of a transcript.
type Line struct {
	// FromClient is true for a line the front end sent.
	FromClient bool
	// Text is the line as it was on the wire, without its line ending.
	Text []byte
}

// Transcript is a conversation in the order the front end saw it.
type Transcript []Line

// Format writes t in the transcript format.
func (t Transcript) Format() []byte {
	var b bytes.Buffer
	for _, l := range t {
		if l.FromClient {
			b.WriteString("> ")
		} else {
			b.WriteString("< ")
		}
		b.Write(l.Text)
		b.WriteByte('\n')
	}
	return b.Bytes()
}

// Parse reads a transcript. Every line must start with "> " or "< ".
func Parse(data []byte) (Transcript, error) {
	var t Transcript
	for i, raw := range bytes.SplitAfter(data, []byte("\n")) {
		if len(raw) == 0 {
			continue
		}
		if raw[len(raw)-1] != '\n' {
			return nil, fmt.Errorf("line %d does not end with a line break", i+1)
		}
		raw = raw[:len(raw)-1]
		switch {
		case bytes.HasPrefix(raw, []byte("> ")):
			t = append(t, Line{FromClient: true, Text: raw[2:]})
		case bytes.HasPrefix(raw, []byte("< ")):
			t = append(t, Line{Text: raw[2:]})
		default:
			return nil, fmt.Errorf("line %d starts with neither %q nor %q", i+1, "> ", "< ")
		}
	}
	return t, nil
}

// Dir is the directory of the golden transcripts.
func Dir() string {
	_, file, _, _ := runtime.Caller(0)
	return filepath.Join(filepath.Dir(file), "..", "testdata", "transcripts")
}

// Path is the golden transcript with name: a scenario's, or a recording's.
func Path(name string) string { return filepath.Join(Dir(), name+".transcript") }

// Golden reads the golden transcript with name.
func Golden(t testing.TB, name string) Transcript {
	t.Helper()
	data, err := os.ReadFile(Path(name))
	if err != nil {
		t.Fatalf("read the golden transcript: %v (record it with go test ./internal/engine/demo -run TestGoldenTranscripts -update)", err)
	}
	tr, err := Parse(data)
	if err != nil {
		t.Fatalf("%s: %v", Path(name), err)
	}
	return tr
}

// SkipWhereHashesDiffer skips a test on Windows: the demo's fleet path is a
// Windows path there, and the plan hash with it.
func SkipWhereHashesDiffer(t testing.TB) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the golden transcripts carry the plan hash of a Unix fleet path")
	}
}

// Conn is a front end connected to an engine.
type Conn struct {
	t     testing.TB
	w     io.WriteCloser
	lines chan []byte
	errs  chan error
	log   Transcript
	// Answers, when set, answers every prompt Call, Until and Prompt read on
	// the way, as the person in front of this front end. A nil Conn.Answers
	// leaves prompts among the messages they return.
	Answers *Answers
}

// Answers decides what the person answers to each kind of prompt.
type Answers struct {
	HostKey  func(protocol.HostKeyPromptParams) protocol.HostKeyPromptResult
	Confirm  func(protocol.ConfirmPromptParams) protocol.ConfirmPromptResult
	Secret   func(protocol.SecretPromptParams) protocol.SecretPromptResult
	ShowOnce func(protocol.ShowOncePromptParams) protocol.ShowOncePromptResult
}

// Token is the Git token the scripted person gives. It is synthetic.
const Token = "demo-git-token-0001-not-a-real-secret"

// Accept is a person who agrees to everything: trusts the key shown,
// approves the plan shown with its hash and the text asked for, gives Token
// and saves what is shown once.
func Accept() *Answers {
	return &Answers{
		HostKey: func(p protocol.HostKeyPromptParams) protocol.HostKeyPromptResult {
			return protocol.HostKeyPromptResult{Trust: true, FingerprintSHA256: p.Key.FingerprintSHA256}
		},
		Confirm: func(p protocol.ConfirmPromptParams) protocol.ConfirmPromptResult {
			return protocol.ConfirmPromptResult{Approved: true, PlanHash: p.PlanHash, Typed: p.TypedConfirmation}
		},
		Secret: func(protocol.SecretPromptParams) protocol.SecretPromptResult {
			return protocol.SecretPromptResult{Provided: true, Value: Token}
		},
		ShowOnce: func(protocol.ShowOncePromptParams) protocol.ShowOncePromptResult {
			return protocol.ShowOncePromptResult{Saved: true}
		},
	}
}

// Answer answers m, a prompt, with the person's answer. It reports false
// when m is not a prompt or there is no one to answer.
func (c *Conn) Answer(m protocol.Message) bool {
	c.t.Helper()
	if c.Answers == nil || !m.IsRequest() {
		return false
	}
	var result any
	switch m.Method {
	case protocol.PromptHostKey:
		result = c.Answers.HostKey(params[protocol.HostKeyPromptParams](c.t, m))
	case protocol.PromptConfirm:
		result = c.Answers.Confirm(params[protocol.ConfirmPromptParams](c.t, m))
	case protocol.PromptSecret:
		result = c.Answers.Secret(params[protocol.SecretPromptParams](c.t, m))
	case protocol.PromptShowOnce:
		result = c.Answers.ShowOnce(params[protocol.ShowOncePromptParams](c.t, m))
	default:
		return false
	}
	c.Reply(m, result)
	return true
}

func params[T any](t testing.TB, m protocol.Message) T {
	t.Helper()
	var p T
	if err := json.Unmarshal(m.Params, &p); err != nil {
		t.Fatalf("prompt %s: %v", m.Method, err)
	}
	return p
}

// Reply sends result as the answer to the prompt m.
func (c *Conn) Reply(m protocol.Message, result any) {
	c.t.Helper()
	raw, err := json.Marshal(result)
	if err != nil {
		c.t.Fatal(err)
	}
	line, err := json.Marshal(protocol.Message{JSONRPC: protocol.JSONRPCVersion, ID: m.ID, Result: raw})
	if err != nil {
		c.t.Fatal(err)
	}
	c.Send(line)
}

// Prompt reads until a prompt of method arrives and returns it unanswered,
// with the messages before it. Other prompts on the way are answered.
func (c *Conn) Prompt(method string) (protocol.Message, []protocol.Message) {
	c.t.Helper()
	var before []protocol.Message
	for {
		got := c.decode(c.Read())
		if got.IsRequest() && got.Method == method {
			return got, before
		}
		if !c.Answer(got) {
			before = append(before, got)
		}
	}
}

// Connect reads the engine's output from r and writes to its input through w.
func Connect(t testing.TB, w io.WriteCloser, r io.Reader) *Conn {
	c := &Conn{t: t, w: w, lines: make(chan []byte, 4096), errs: make(chan error, 1)}
	go func() {
		s := bufio.NewScanner(r)
		s.Buffer(make([]byte, 0, 1<<16), protocol.MaxMessageBytes+1)
		for s.Scan() {
			c.lines <- append([]byte(nil), s.Bytes()...)
		}
		c.errs <- s.Err()
		close(c.lines)
	}()
	return c
}

// Start starts a demo engine for scenario in this process, with the
// identity the golden transcripts are recorded with, and connects to it.
// The returned function waits for the engine to end and returns what Serve
// returned.
func Start(t testing.TB, scenario string) (*Conn, func() error) {
	t.Helper()
	return StartWith(t, demo.Options{Scenario: scenario})
}

// StartWith is Start with the backend's options, for a paced run.
func StartWith(t testing.TB, o demo.Options) (*Conn, func() error) {
	t.Helper()
	return StartLogging(t, o, io.Discard)
}

// StartLogging is StartWith with the engine's diagnostics written to log.
func StartLogging(t testing.TB, o demo.Options, log io.Writer) (*Conn, func() error) {
	t.Helper()
	b, err := demo.New(o)
	if err != nil {
		t.Fatal(err)
	}
	info := Engine
	info.Scenario = b.Scenario()
	srv, err := server.New(server.Options{Engine: info, Backend: b, Now: b.Now, Log: log})
	if err != nil {
		t.Fatal(err)
	}
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	served := make(chan error, 1)
	go func() {
		err := srv.Serve(context.Background(), inR, outW)
		outW.Close()
		served <- err
	}()
	t.Cleanup(func() {
		inW.Close()
		outR.Close()
		b.Close()
	})
	c := Connect(t, inW, outR)
	return c, func() error {
		select {
		case err := <-served:
			return err
		case <-time.After(patience):
			t.Fatal("the engine did not end")
			return nil
		}
	}
}

// Read returns the engine's next line and adds it to the transcript.
func (c *Conn) Read() []byte {
	c.t.Helper()
	select {
	case line, ok := <-c.lines:
		if !ok {
			c.t.Fatalf("the engine's output ended: %v", <-c.errs)
		}
		c.log = append(c.log, Line{Text: line})
		return line
	case <-time.After(patience):
		c.t.Fatal("the engine sent nothing")
		return nil
	}
}

// Send writes a line to the engine and adds it to the transcript.
func (c *Conn) Send(line []byte) {
	c.t.Helper()
	c.log = append(c.log, Line{FromClient: true, Text: line})
	if _, err := c.w.Write(append(append([]byte(nil), line...), '\n')); err != nil {
		c.t.Fatalf("write to the engine: %v", err)
	}
}

// Ended waits for the engine's output to end and fails if there is more.
func (c *Conn) Ended() {
	c.t.Helper()
	select {
	case line, ok := <-c.lines:
		if ok {
			c.t.Fatalf("the engine sent a line after the last one of the transcript: %s", line)
		}
		if err := <-c.errs; err != nil {
			c.t.Fatalf("reading the engine: %v", err)
		}
	case <-time.After(patience):
		c.t.Fatal("the engine's output did not end")
	}
}

// Close closes the engine's input, as a front end that goes away does.
func (c *Conn) Close() { c.w.Close() }

// Transcript is what was sent and read so far.
func (c *Conn) Transcript() Transcript { return c.log }

// Call sends a request and reads up to its answer, returning the messages
// read. A request is sent only after everything before it was read, which
// is what makes a transcript replayable.
func (c *Conn) Call(id int, method string, params any) (answer protocol.Message, events []protocol.Message) {
	c.t.Helper()
	c.Request(id, method, params)
	return c.AnswerTo(id)
}

// AnswerTo reads up to the answer to the request with id, which was sent
// earlier, and returns it with the messages before it.
func (c *Conn) AnswerTo(id int) (answer protocol.Message, events []protocol.Message) {
	c.t.Helper()
	for {
		got := c.decode(c.Read())
		if got.IsResponse() && string(got.ID) == fmt.Sprint(id) {
			return got, events
		}
		if !c.Answer(got) {
			events = append(events, got)
		}
	}
}

// Request sends a request without waiting for its answer.
func (c *Conn) Request(id int, method string, params any) {
	c.t.Helper()
	m, err := protocol.NewRequest(id, method, params)
	if err != nil {
		c.t.Fatal(err)
	}
	line, err := json.Marshal(m)
	if err != nil {
		c.t.Fatal(err)
	}
	c.Send(line)
}

// Until reads until an event with method arrives and returns it with the
// messages before it.
func (c *Conn) Until(method string) (protocol.Message, []protocol.Message) {
	c.t.Helper()
	var before []protocol.Message
	for {
		got := c.decode(c.Read())
		if got.Method == method && got.IsNotification() {
			return got, before
		}
		if !c.Answer(got) {
			before = append(before, got)
		}
	}
}

func (c *Conn) decode(line []byte) protocol.Message {
	c.t.Helper()
	var m protocol.Message
	if err := json.Unmarshal(line, &m); err != nil {
		c.t.Fatalf("the engine sent a line that is not a message: %s", line)
	}
	return m
}

// Result decodes the result of an answer, failing on an error answer.
func Result[T any](t testing.TB, m protocol.Message) T {
	t.Helper()
	var out T
	if m.Error != nil {
		t.Fatalf("answer %s is an error: %+v", m.ID, m.Error)
	}
	if err := json.Unmarshal(m.Result, &out); err != nil {
		t.Fatalf("answer %s: %v", m.ID, err)
	}
	return out
}

// Script is the scripted front end of the golden transcripts of the four
// scenarios: the session a desktop app has with the demo engine for one
// scenario, with a person who agrees to every prompt. It reads the hello,
// opens the session, reads the form and the hosts, inspects the hosts, runs
// the checks, previews the plan and starts a run of it, approving it when
// prompt.confirm asks, follows the run to its end, giving the Git token and
// saving the unseal shares when asked, reads its status, and shuts the
// engine down. In the blocked scenario run.start is refused before any
// prompt and there is no run.
func Script(c *Conn) {
	c.t.Helper()
	c.Answers = Accept()
	open(c)
	c.Call(2, protocol.MethodSpecDescribe, protocol.SpecDescribeParams{})
	c.Call(3, protocol.MethodSpecGet, protocol.SpecGetParams{})
	c.Call(4, protocol.MethodHostsList, protocol.HostsListParams{})
	c.Call(5, protocol.MethodHostsDiscover, protocol.HostsDiscoverParams{Invocation: "discover-1"})
	c.Call(6, protocol.MethodChecksRun, protocol.ChecksRunParams{Invocation: "checks-1"})
	plan := c.plan(7)
	started, _ := c.Call(8, protocol.MethodRunStart, protocol.RunStartParams{PlanHash: plan.PlanHash})
	if started.Error == nil {
		run := Result[protocol.RunStartResult](c.t, started)
		c.Until(protocol.EventRunFinished)
		c.Call(9, protocol.MethodRunStatus, protocol.RunRef{RunID: run.RunID})
	}
	c.shutdown(10)
}

// open reads the hello and opens the session as request 1.
func open(c *Conn) {
	c.t.Helper()
	var hello protocol.Hello
	if err := json.Unmarshal(c.decode(c.Read()).Params, &hello); err != nil {
		c.t.Fatal(err)
	}
	init, _ := c.Call(1, protocol.MethodInitialize, protocol.InitializeParams{Protocol: hello.Protocol, Client: Client})
	Result[protocol.InitializeResult](c.t, init)
}

func (c *Conn) plan(id int) protocol.PlanPreview {
	c.t.Helper()
	m, _ := c.Call(id, protocol.MethodPlanPreview, protocol.PlanPreviewParams{})
	return Result[protocol.PlanPreview](c.t, m)
}

func (c *Conn) shutdown(id int) {
	c.t.Helper()
	c.Call(id, protocol.MethodShutdown, protocol.ShutdownParams{})
	c.Ended()
}

// refused checks that m is an error answer with code and reason.
func (c *Conn) refused(m protocol.Message, code protocol.ErrorCode, reason string) {
	c.t.Helper()
	if m.Error == nil || m.Error.Code != code || m.Error.Data == nil || m.Error.Data.Reason != reason {
		c.t.Fatalf("want error %d (%s), got %+v", code, reason, m)
	}
}

// A Recording is one golden transcript: the scenario the engine serves and
// the front end's side of the conversation.
type Recording struct {
	// Name is the transcript's file name without ".transcript".
	Name string
	// Scenario is the demo scenario the engine serves.
	Scenario string
	// Script is the front end.
	Script func(*Conn)
}

// Recordings are every golden transcript: one per scenario, in which the
// person agrees to every prompt, then one per prompt, in which the person
// refuses it and accepts it, with what else the protocol says about it.
var Recordings = []Recording{
	{Name: "success", Scenario: "success", Script: Script},
	{Name: "blocked", Scenario: "blocked", Script: Script},
	{Name: "failed", Scenario: "failed", Script: Script},
	{Name: "stopped", Scenario: "stopped", Script: Script},
	{Name: "prompt-host-key", Scenario: "success", Script: HostKeyScript},
	{Name: "prompt-confirm", Scenario: "success", Script: ConfirmScript},
	{Name: "prompt-secret", Scenario: "success", Script: SecretScript},
	{Name: "prompt-show-once", Scenario: "success", Script: ShowOnceScript},
	{Name: "spec-import", Scenario: "success", Script: ImportScript},
	{Name: "spec-export", Scenario: "success", Script: ExportScript},
}

// OtherKey is a well-formed SHA256 host-key fingerprint that no demo host
// presents.
const OtherKey = "SHA256:BBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBA"

// HostKeyScript is prompt.hostKey and hosts.trust. The primary gets a new
// SSH target, which drops its pin. Discovery offers its key, the person
// refuses it, and the checks cannot pass; discovery offers it again, the
// person trusts it, and it is pinned and the checks pass. A pinned host
// keeps its key: hosts.trust with another key is refused as a mismatch, and
// with the same one changes nothing. With yet another target, hosts.trust is
// refused for a stale revision and a stale target; a person then trusts
// OtherKey, and discovery fails with hostKeyMismatch without offering
// anything. Declared at the first new target again, the host has its pin
// back, and discovery trusts it without asking. At a target never pinned,
// the key is offered, and a trust that names another fingerprint is refused
// and pins nothing.
func HostKeyScript(c *Conn) {
	c.t.Helper()
	c.Answers = Accept()
	open(c)
	m, _ := c.Call(2, protocol.MethodHostsList, protocol.HostsListParams{})
	hosts := Result[protocol.HostsListResult](c.t, m)
	moved := "admin@server-1.example.test"
	hosts.Hosts[0].SSHTarget, hosts.Hosts[0].HostKeySHA256 = moved, ""
	c.Call(3, protocol.MethodHostsSet, protocol.HostsSetParams{Revision: hosts.Revision, Hosts: hosts.Hosts})

	c.Answers.HostKey = func(p protocol.HostKeyPromptParams) protocol.HostKeyPromptResult {
		return protocol.HostKeyPromptResult{Trust: false, FingerprintSHA256: p.Key.FingerprintSHA256}
	}
	c.Call(4, protocol.MethodHostsDiscover, protocol.HostsDiscoverParams{Invocation: "discover-refused"})
	c.Call(5, protocol.MethodChecksRun, protocol.ChecksRunParams{Invocation: "checks-untrusted", Categories: []string{"host"}})
	c.Answers.HostKey = Accept().HostKey
	c.Call(6, protocol.MethodHostsDiscover, protocol.HostsDiscoverParams{Invocation: "discover-trusted"})
	c.Call(7, protocol.MethodChecksRun, protocol.ChecksRunParams{Invocation: "checks-trusted", Categories: []string{"host"}})
	m, _ = c.Call(8, protocol.MethodHostsList, protocol.HostsListParams{})
	pinned := Result[protocol.HostsListResult](c.t, m)
	key := pinned.Hosts[0].HostKeySHA256

	m, _ = c.Call(9, protocol.MethodHostsTrust, protocol.HostsTrustParams{Revision: pinned.Revision, HostID: "server-1", SSHTarget: moved, FingerprintSHA256: OtherKey})
	c.refused(m, protocol.CodeHostKeyMismatch, "host-key-mismatch")
	c.Call(10, protocol.MethodHostsTrust, protocol.HostsTrustParams{Revision: pinned.Revision, HostID: "server-1", SSHTarget: moved, FingerprintSHA256: key})

	again := "admin@192.0.2.10"
	pinned.Hosts[0].SSHTarget, pinned.Hosts[0].HostKeySHA256 = again, ""
	m, _ = c.Call(11, protocol.MethodHostsSet, protocol.HostsSetParams{Revision: pinned.Revision, Hosts: pinned.Hosts})
	unpinned := Result[protocol.HostsListResult](c.t, m)
	m, _ = c.Call(12, protocol.MethodHostsTrust, protocol.HostsTrustParams{Revision: pinned.Revision, HostID: "server-1", SSHTarget: again, FingerprintSHA256: key})
	c.refused(m, protocol.CodeStale, "stale-revision")
	m, _ = c.Call(13, protocol.MethodHostsTrust, protocol.HostsTrustParams{Revision: unpinned.Revision, HostID: "server-1", SSHTarget: moved, FingerprintSHA256: key})
	c.refused(m, protocol.CodeStale, "stale-ssh-target")
	c.Call(14, protocol.MethodHostsTrust, protocol.HostsTrustParams{Revision: unpinned.Revision, HostID: "server-1", SSHTarget: again, FingerprintSHA256: OtherKey})
	m, _ = c.Call(15, protocol.MethodHostsDiscover, protocol.HostsDiscoverParams{Invocation: "discover-mismatch"})
	c.refused(m, protocol.CodeHostKeyMismatch, "host-key-mismatch")

	m, _ = c.Call(16, protocol.MethodHostsList, protocol.HostsListParams{})
	other := Result[protocol.HostsListResult](c.t, m)
	other.Hosts[0].SSHTarget, other.Hosts[0].HostKeySHA256 = moved, ""
	m, _ = c.Call(17, protocol.MethodHostsSet, protocol.HostsSetParams{Revision: other.Revision, Hosts: other.Hosts})
	back := Result[protocol.HostsListResult](c.t, m)
	if back.Hosts[0].HostKeySHA256 != key {
		c.t.Fatalf("the host declared at its pinned target again does not have its pin back: %+v", back)
	}
	c.Call(18, protocol.MethodHostsDiscover, protocol.HostsDiscoverParams{Invocation: "discover-restored"})

	fresh := "admin@192.0.2.11"
	back.Hosts[0].SSHTarget, back.Hosts[0].HostKeySHA256 = fresh, ""
	c.Call(19, protocol.MethodHostsSet, protocol.HostsSetParams{Revision: back.Revision, Hosts: back.Hosts})
	c.Answers.HostKey = func(protocol.HostKeyPromptParams) protocol.HostKeyPromptResult {
		return protocol.HostKeyPromptResult{Trust: true, FingerprintSHA256: OtherKey}
	}
	m, _ = c.Call(20, protocol.MethodHostsDiscover, protocol.HostsDiscoverParams{Invocation: "discover-wrong-fingerprint"})
	c.refused(m, protocol.CodeRefused, "fingerprint-mismatch")
	c.Call(21, protocol.MethodHostsList, protocol.HostsListParams{})
	c.shutdown(22)
}

// ConfirmScript is prompt.confirm, bound to the plan hash. A run.start for a
// plan that is not the current one is refused before anything is asked. The
// person declines; approves with another plan's hash; is still looking when
// run.start is cancelled, so the prompt is withdrawn and the late answer
// approves nothing; approves while the draft is changed under the prompt, so
// the plan is no longer the one approved; and approves the new plan, which
// runs.
func ConfirmScript(c *Conn) {
	c.t.Helper()
	c.Answers = Accept()
	open(c)
	plan := c.plan(2)
	m, _ := c.Call(3, protocol.MethodRunStart, protocol.RunStartParams{PlanHash: "sha256:" + strings.Repeat("0", 64)})
	c.refused(m, protocol.CodeStale, "stale-plan")

	c.Answers.Confirm = func(p protocol.ConfirmPromptParams) protocol.ConfirmPromptResult {
		return protocol.ConfirmPromptResult{Approved: false, PlanHash: p.PlanHash}
	}
	m, _ = c.Call(4, protocol.MethodRunStart, protocol.RunStartParams{PlanHash: plan.PlanHash})
	c.refused(m, protocol.CodeRefused, "declined")
	c.Answers.Confirm = func(protocol.ConfirmPromptParams) protocol.ConfirmPromptResult {
		return protocol.ConfirmPromptResult{Approved: true, PlanHash: "sha256:" + strings.Repeat("f", 64)}
	}
	m, _ = c.Call(5, protocol.MethodRunStart, protocol.RunStartParams{PlanHash: plan.PlanHash})
	c.refused(m, protocol.CodeRefused, "plan-hash-mismatch")
	c.Answers.Confirm = Accept().Confirm

	c.Request(6, protocol.MethodRunStart, protocol.RunStartParams{PlanHash: plan.PlanHash})
	prompt, _ := c.Prompt(protocol.PromptConfirm)
	c.Call(7, protocol.MethodCancel, protocol.CancelParams{RequestID: "6"})
	if m, _ = c.AnswerTo(6); m.Error == nil || m.Error.Code != protocol.CodeCancelled {
		c.t.Fatalf("the cancelled run.start: %+v", m)
	}
	c.Reply(prompt, Accept().Confirm(params[protocol.ConfirmPromptParams](c.t, prompt)))

	c.Request(8, protocol.MethodRunStart, protocol.RunStartParams{PlanHash: plan.PlanHash})
	prompt, _ = c.Prompt(protocol.PromptConfirm)
	m, _ = c.Call(9, protocol.MethodSpecSet, protocol.SpecSetParams{Revision: plan.Revision, Changes: []protocol.FieldChange{{ID: "basics.email", Value: "admin@example.test"}}})
	Result[protocol.SpecState](c.t, m)
	c.Reply(prompt, Accept().Confirm(params[protocol.ConfirmPromptParams](c.t, prompt)))
	m, _ = c.AnswerTo(8)
	c.refused(m, protocol.CodeStale, "stale-plan")

	plan = c.plan(10)
	m, _ = c.Call(11, protocol.MethodRunStart, protocol.RunStartParams{PlanHash: plan.PlanHash})
	run := Result[protocol.RunStartResult](c.t, m)
	c.Until(protocol.EventRunFinished)
	c.Call(12, protocol.MethodRunStatus, protocol.RunRef{RunID: run.RunID})
	c.shutdown(13)
}

// SecretScript is prompt.secret. The person declines the Git token and the
// run stops before the stages that need it; the next run is cancelled while
// the token is asked for, so the prompt is withdrawn; the person gives the
// token in the third, which runs to its end.
func SecretScript(c *Conn) {
	c.t.Helper()
	c.Answers = Accept()
	open(c)
	plan := c.plan(2)
	c.Answers.Secret = func(protocol.SecretPromptParams) protocol.SecretPromptResult {
		return protocol.SecretPromptResult{Provided: false}
	}
	m, _ := c.Call(3, protocol.MethodRunStart, protocol.RunStartParams{PlanHash: plan.PlanHash})
	run := Result[protocol.RunStartResult](c.t, m)
	c.Until(protocol.EventRunFinished)
	c.Call(4, protocol.MethodRunStatus, protocol.RunRef{RunID: run.RunID})
	c.Answers.Secret = Accept().Secret

	m, _ = c.Call(5, protocol.MethodRunStart, protocol.RunStartParams{PlanHash: plan.PlanHash})
	run = Result[protocol.RunStartResult](c.t, m)
	c.Prompt(protocol.PromptSecret)
	c.Call(6, protocol.MethodRunCancel, protocol.RunRef{RunID: run.RunID})
	c.Until(protocol.EventRunFinished)

	m, _ = c.Call(7, protocol.MethodRunStart, protocol.RunStartParams{PlanHash: plan.PlanHash})
	run = Result[protocol.RunStartResult](c.t, m)
	c.Until(protocol.EventRunFinished)
	c.Call(8, protocol.MethodRunStatus, protocol.RunRef{RunID: run.RunID})
	c.shutdown(9)
}

// ShowOnceScript is prompt.showOnce. The person does not confirm the shares
// as saved and the run stops after OpenBao is initialized. In the next run,
// run.cancel arrives while the shares are shown: the prompt is not withdrawn,
// the person saves them, and only then does the run stop.
func ShowOnceScript(c *Conn) {
	c.t.Helper()
	c.Answers = Accept()
	open(c)
	plan := c.plan(2)
	c.Answers.ShowOnce = func(protocol.ShowOncePromptParams) protocol.ShowOncePromptResult {
		return protocol.ShowOncePromptResult{Saved: false}
	}
	m, _ := c.Call(3, protocol.MethodRunStart, protocol.RunStartParams{PlanHash: plan.PlanHash})
	run := Result[protocol.RunStartResult](c.t, m)
	c.Until(protocol.EventRunFinished)
	c.Call(4, protocol.MethodRunStatus, protocol.RunRef{RunID: run.RunID})
	c.Answers.ShowOnce = Accept().ShowOnce

	m, _ = c.Call(5, protocol.MethodRunStart, protocol.RunStartParams{PlanHash: plan.PlanHash})
	run = Result[protocol.RunStartResult](c.t, m)
	prompt, _ := c.Prompt(protocol.PromptShowOnce)
	c.Call(6, protocol.MethodRunCancel, protocol.RunRef{RunID: run.RunID})
	c.Reply(prompt, protocol.ShowOncePromptResult{Saved: true})
	c.Until(protocol.EventRunFinished)
	c.Call(7, protocol.MethodRunStatus, protocol.RunRef{RunID: run.RunID})
	c.shutdown(8)
}

// ImportedCredential is the credential ImportScript's refused file holds. It
// is long enough for the redactor to look for.
const ImportedCredential = "smtp-password-of-example-test"

// SettingsFile is the settings file ImportScript reads, as a person saved it
// on Windows: CRLF line endings, comments, keys the form has no field for,
// a release pin a clone source does not hand on, an empty credential key,
// and host-key pins for the primary and a second host. ImportedSettings is
// the same file as export writes it back: LF.
const ImportedSettings = "# cloud-2, cloned from cloud-1\n" +
	"\n" +
	"CLUSTER_NAME=cloud-2\n" +
	"DOMAIN=cloud-2.example.test\n" +
	"EMAIL=ops@example.test\n" +
	"NODE_EXTERNAL_IP=192.0.2.10\n" +
	"# the sibling's release, not handed on\n" +
	"KUBE_DC_VERSION=v9.9.9\n" +
	"SMTP_HOST=smtp.example.test\n" +
	"SMTP_PASSWORD=\n" +
	"SOME_FUTURE_FEATURE=\"on\"\n" +
	"KUBE_DC_INIT_PRIMARY_NODE=server-1\n" +
	"KUBE_DC_INIT_SSH_HOST=admin@server-1.example.test\n" +
	"KUBE_DC_INIT_SSH_HOST_KEY_SHA256=" + PrimaryKey + "\n" +
	"KUBE_DC_INIT_NODE_SSH_HOSTS=server-2=admin@server-2.example.test\n" +
	"KUBE_DC_INIT_NODE_SSH_HOST_KEYS=server-2=" + OtherKey + "\n"

// PrimaryKey is the pin SettingsFile gives the primary.
const PrimaryKey = "SHA256:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"

// ImportScript is spec.import and spec.export over a settings file. An import
// for an old revision is stale. A file with a credential is refused whole,
// naming the key and not the value. The file is read: its keys the form has
// no field for are kept, the release pin is ignored, and the two host-key
// pins are not applied, because a file cannot trust a host; they are listed.
// Exported now, the file has no pins. A person trusts both with hosts.trust,
// and the export is the file as it was read, with LF line endings.
func ImportScript(c *Conn) {
	c.t.Helper()
	c.Answers = Accept()
	open(c)
	m, _ := c.Call(2, protocol.MethodSpecGet, protocol.SpecGetParams{})
	st := Result[protocol.SpecState](c.t, m)
	crlf := strings.ReplaceAll(ImportedSettings, "\n", "\r\n")
	m, _ = c.Call(3, protocol.MethodSpecImport, protocol.SpecImportParams{Revision: st.Revision + 1, Format: protocol.FormatEnv, Content: crlf})
	c.refused(m, protocol.CodeStale, "stale-revision")
	m, _ = c.Call(4, protocol.MethodSpecImport, protocol.SpecImportParams{Revision: st.Revision, Format: protocol.FormatEnv,
		Content: "CLUSTER_NAME=cloud-2\r\nSMTP_PASSWORD=" + ImportedCredential + "\r\n"})
	c.refused(m, protocol.CodeInvalidParams, "credential-material")
	m, _ = c.Call(5, protocol.MethodSpecImport, protocol.SpecImportParams{Revision: st.Revision, Format: protocol.FormatEnv, Content: crlf})
	imported := Result[protocol.SpecImportResult](c.t, m)
	if len(imported.UnconfirmedHostKeys) != 2 {
		c.t.Fatalf("unconfirmed pins: %+v", imported.UnconfirmedHostKeys)
	}
	c.Call(6, protocol.MethodHostsList, protocol.HostsListParams{})
	m, _ = c.Call(7, protocol.MethodSpecExport, protocol.SpecExportParams{Format: protocol.FormatEnv})
	if out := Result[protocol.SpecExportResult](c.t, m); strings.Contains(out.Content, PrimaryKey) || strings.Contains(out.Content, OtherKey) {
		c.t.Fatalf("the export carries pins no one trusted:\n%s", out.Content)
	}
	revision := imported.State.Revision
	for i, pin := range imported.UnconfirmedHostKeys {
		m, _ = c.Call(8+i, protocol.MethodHostsTrust, protocol.HostsTrustParams{Revision: revision, HostID: pin.HostID, SSHTarget: pin.SSHTarget, FingerprintSHA256: pin.FingerprintSHA256})
		revision = Result[protocol.HostsListResult](c.t, m).Revision
	}
	m, _ = c.Call(10, protocol.MethodSpecExport, protocol.SpecExportParams{Format: protocol.FormatEnv})
	if out := Result[protocol.SpecExportResult](c.t, m); out.Content != ImportedSettings {
		c.t.Fatalf("the export is not the file as read:\n%s", out.Content)
	}
	c.shutdown(11)
}

// ExportScript is spec.export of a draft that was never imported: the file
// the terminal installer saves for the demo's draft. One change rewrites one
// line. Read back with spec.import, the file keeps the pins the draft already
// held, for the same hosts and targets, and exports the same.
func ExportScript(c *Conn) {
	c.t.Helper()
	c.Answers = Accept()
	open(c)
	c.Call(2, protocol.MethodSpecExport, protocol.SpecExportParams{Format: protocol.FormatEnv})
	m, _ := c.Call(3, protocol.MethodSpecGet, protocol.SpecGetParams{})
	st := Result[protocol.SpecState](c.t, m)
	m, _ = c.Call(4, protocol.MethodSpecSet, protocol.SpecSetParams{Revision: st.Revision, Changes: []protocol.FieldChange{{ID: "basics.email", Value: "admin@example.test"}}})
	st = Result[protocol.SpecState](c.t, m)
	m, _ = c.Call(5, protocol.MethodSpecExport, protocol.SpecExportParams{Format: protocol.FormatEnv})
	saved := Result[protocol.SpecExportResult](c.t, m)
	m, _ = c.Call(6, protocol.MethodSpecImport, protocol.SpecImportParams{Revision: st.Revision, Format: protocol.FormatEnv, Content: saved.Content})
	if imported := Result[protocol.SpecImportResult](c.t, m); len(imported.UnconfirmedHostKeys) != 0 {
		c.t.Fatalf("pins the draft held were not kept: %+v", imported.UnconfirmedHostKeys)
	}
	m, _ = c.Call(7, protocol.MethodSpecExport, protocol.SpecExportParams{Format: protocol.FormatEnv})
	if again := Result[protocol.SpecExportResult](c.t, m); again.Content != saved.Content {
		c.t.Fatalf("the export read back exports differently:\n%s\n%s", saved.Content, again.Content)
	}
	c.shutdown(8)
}

// Lookup returns the recording with name.
func Lookup(name string) (Recording, bool) {
	for _, r := range Recordings {
		if r.Name == name {
			return r, true
		}
	}
	return Recording{}, false
}

// Record runs the script of scenario's own transcript against a fresh demo
// engine and returns the transcript.
func Record(t testing.TB, scenario string) Transcript {
	t.Helper()
	return RecordOf(t, Recording{Name: scenario, Scenario: scenario, Script: Script})
}

// RecordOf runs rec against a fresh demo engine for its scenario and returns
// the transcript.
func RecordOf(t testing.TB, rec Recording) Transcript {
	t.Helper()
	c, wait := Start(t, rec.Scenario)
	rec.Script(c)
	if err := wait(); err != nil {
		t.Fatalf("the engine did not end cleanly: %v", err)
	}
	return c.Transcript()
}

// Replay plays a transcript against an engine: each "> " line is sent once
// every line before it has been read, and each "< " line must be what the
// engine sends next, byte for byte. hello, when not nil, checks the first
// line instead, for an engine whose identity differs from the recording's.
func Replay(t testing.TB, c *Conn, tr Transcript, hello func(line []byte) error) {
	t.Helper()
	for i, l := range tr {
		if l.FromClient {
			c.Send(l.Text)
			continue
		}
		got := c.Read()
		if i == 0 && hello != nil {
			if err := hello(got); err != nil {
				t.Fatalf("line 1: %v", err)
			}
			continue
		}
		if !bytes.Equal(got, l.Text) {
			t.Fatalf("line %d differs from the golden transcript\n got: %s\nwant: %s", i+1, got, l.Text)
		}
	}
	c.Ended()
}

// HelloOf checks that line is an engine.hello that differs from the golden
// one only in the identity of the build and system, and that this identity
// is want.
func HelloOf(golden []byte, want protocol.EngineInfo) func(line []byte) error {
	return func(line []byte) error {
		var got, rec protocol.Message
		if err := json.Unmarshal(line, &got); err != nil {
			return err
		}
		if err := json.Unmarshal(golden, &rec); err != nil {
			return err
		}
		var gh, rh protocol.Hello
		if json.Unmarshal(got.Params, &gh) != nil || json.Unmarshal(rec.Params, &rh) != nil {
			return errors.New("not an engine.hello")
		}
		if gh.Engine != want {
			return fmt.Errorf("the engine says it is %+v, want %+v", gh.Engine, want)
		}
		rh.Engine, gh.Engine = protocol.EngineInfo{}, protocol.EngineInfo{}
		a, _ := json.Marshal(gh)
		b, _ := json.Marshal(rh)
		if got.Method != rec.Method || !bytes.Equal(a, b) || !strings.HasPrefix(string(line), `{"jsonrpc":"2.0","method":"engine.hello",`) {
			return fmt.Errorf("hello %s does not match the golden %s", line, golden)
		}
		return nil
	}
}
