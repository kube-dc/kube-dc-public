package server

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/shalb/kube-dc/cli/internal/engine/protocol"
)

// patience bounds every wait in these tests. It is a guard against a hang, not
// a way to order anything: no test passes or fails by how long something took.
const patience = 20 * time.Second

// testClock returns one second more on every call, starting at a fixed time.
type testClock struct{ ticks atomic.Int64 }

func (c *testClock) now() time.Time {
	return time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC).Add(time.Duration(c.ticks.Add(1)) * time.Second)
}

// safeBuffer collects diagnostics from any goroutine.
type safeBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *safeBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *safeBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

// gate is the front end's reading end as the engine sees it: while it is
// shut, a Write of the engine does not return, as with a front end that has
// stopped reading.
type gate struct {
	mu sync.Mutex
	w  io.Writer
	// held gets a value when a Write finds the gate shut.
	held chan struct{}
	// onWrite, when set, sees each line just before it is written. It runs
	// on the engine's writing goroutine.
	onWrite func(line []byte)
}

func newGate(w io.Writer) *gate { return &gate{w: w, held: make(chan struct{}, 1)} }

func (g *gate) Write(p []byte) (int, error) {
	if !g.mu.TryLock() {
		select {
		case g.held <- struct{}{}:
		default:
		}
		g.mu.Lock()
	}
	defer g.mu.Unlock()
	if g.onWrite != nil {
		g.onWrite(p)
	}
	return g.w.Write(p)
}

// watch sets onWrite.
func (g *gate) watch(f func(line []byte)) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.onWrite = f
}

// manualTimers stands in for the timer behind Options.WriteTimeout: its
// timers never fire by themselves, only when a test says their time is up.
type manualTimers struct {
	mu      sync.Mutex
	next    int
	running map[int]func()
}

func (m *manualTimers) afterFunc(_ time.Duration, f func()) (stop func() bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.running == nil {
		m.running = map[int]func(){}
	}
	id := m.next
	m.next++
	m.running[id] = f
	return func() bool {
		m.mu.Lock()
		defer m.mu.Unlock()
		_, was := m.running[id]
		delete(m.running, id)
		return was
	}
}

// expire fires every timer that is running and reports how many there were.
func (m *manualTimers) expire() int {
	m.mu.Lock()
	fire := m.running
	m.running = nil
	m.mu.Unlock()
	for _, f := range fire {
		f()
	}
	return len(fire)
}

// client is a scripted front end connected to a Server by two pipes.
type client struct {
	t       *testing.T
	in      *io.PipeWriter
	lines   chan string
	done    chan error
	diag    *safeBuffer
	cancel  context.CancelFunc // cancels the context Serve runs in
	gate    *gate
	stalled bool
	// transcript is every line the engine wrote that the test has read.
	transcript []string
}

// connect starts a Server on a pair of pipes. Every line the engine writes is
// checked to be exactly one valid protocol message.
func connect(t *testing.T, backend Backend, edit ...func(*Options)) *client {
	t.Helper()
	diag := &safeBuffer{}
	opts := Options{
		Engine:  protocol.EngineInfo{Version: "v0.0.0-test", Commit: "0000000", OS: "linux", Arch: "amd64", Mode: protocol.ModeDemo, Scenario: "success"},
		Backend: backend,
		Log:     diag,
		Now:     (&testClock{}).now,
	}
	for _, f := range edit {
		f(&opts)
	}
	srv, err := New(opts)
	if err != nil {
		t.Fatal(err)
	}
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	ctx, cancel := context.WithCancel(context.Background())
	c := &client{t: t, in: inW, lines: make(chan string, 4096), done: make(chan error, 1), diag: diag, cancel: cancel, gate: newGate(outW)}
	go func() {
		err := srv.Serve(ctx, inR, c.gate)
		// Whatever the engine did not read is refused, and the front end sees
		// the end of the engine's output.
		inR.Close()
		outW.Close()
		c.done <- err
	}()
	go func() {
		defer close(c.lines)
		r := bufio.NewReader(outR)
		for {
			line, err := r.ReadString('\n')
			if line != "" {
				c.lines <- line
			}
			if err != nil {
				return
			}
		}
	}()
	t.Cleanup(func() {
		cancel()
		inW.Close()
		outR.Close()
		c.resume()
	})
	return c
}

// stall makes the front end stop reading: once it returns, no Write of the
// engine completes until resume.
func (c *client) stall() {
	c.gate.mu.Lock()
	c.stalled = true
}

// resume lets the engine's writes through again.
func (c *client) resume() {
	if c.stalled {
		c.stalled = false
		c.gate.mu.Unlock()
	}
}

// rest returns every line the engine still writes, until its output ends.
func (c *client) rest() []string {
	c.t.Helper()
	var lines []string
	for {
		select {
		case line, ok := <-c.lines:
			if !ok {
				return lines
			}
			if _, err := protocol.NewDecoder(strings.NewReader(line)).Decode(); err != nil {
				c.t.Fatalf("the engine wrote a line that is not a protocol message: %v\n%s", err, line)
			}
			lines = append(lines, strings.TrimSuffix(line, "\n"))
		case <-time.After(patience):
			c.t.Fatal("timed out waiting for the engine's output to end")
		}
	}
}

// served waits for Serve to return and gives its error.
func (c *client) served() error {
	c.t.Helper()
	return wait(c.t, c.done, "Serve to return")
}

// line returns the next line the engine wrote, without its line ending.
func (c *client) line() string {
	c.t.Helper()
	select {
	case line, ok := <-c.lines:
		if !ok {
			c.t.Fatal("the engine's output ended; a message was expected")
		}
		if !strings.HasSuffix(line, "\n") || strings.Count(line, "\n") != 1 {
			c.t.Fatalf("not one whole line: %q", line)
		}
		if _, err := protocol.NewDecoder(strings.NewReader(line)).Decode(); err != nil {
			c.t.Fatalf("the engine wrote a line that is not a protocol message: %v\n%s", err, line)
		}
		line = strings.TrimSuffix(line, "\n")
		c.transcript = append(c.transcript, line)
		return line
	case <-time.After(patience):
		c.t.Fatal("timed out waiting for a message from the engine")
	}
	return ""
}

// next returns the next message the engine wrote.
func (c *client) next() protocol.Message {
	c.t.Helper()
	var m protocol.Message
	if err := json.Unmarshal([]byte(c.line()), &m); err != nil {
		c.t.Fatal(err)
	}
	return m
}

// write sends one raw line to the engine and returns when the engine has
// read it. An engine that has stopped reading fails the test.
func (c *client) write(line string) {
	c.t.Helper()
	written := make(chan error, 1)
	go func() {
		_, err := io.WriteString(c.in, line+"\n")
		written <- err
	}()
	select {
	case err := <-written:
		if err != nil {
			c.t.Fatalf("write to the engine: %v", err)
		}
	case <-time.After(patience):
		c.t.Fatalf("the engine is not reading: it did not take %.80s", line)
	}
}

// call sends a request.
func (c *client) call(id any, method string, params any) {
	c.t.Helper()
	m, err := protocol.NewRequest(id, method, params)
	if err != nil {
		c.t.Fatal(err)
	}
	raw, err := json.Marshal(m)
	if err != nil {
		c.t.Fatal(err)
	}
	c.write(string(raw))
}

// hello reads engine.hello.
func (c *client) hello() protocol.Hello {
	c.t.Helper()
	m := c.next()
	if m.Method != protocol.MethodHello || !m.IsNotification() {
		c.t.Fatalf("the first message is not engine.hello: %+v", m)
	}
	var h protocol.Hello
	if err := json.Unmarshal(m.Params, &h); err != nil {
		c.t.Fatal(err)
	}
	return h
}

// open reads engine.hello and completes engine.initialize.
func (c *client) open(prompts bool) protocol.InitializeResult {
	c.t.Helper()
	c.hello()
	return c.initialize(prompts)
}

// initialize completes engine.initialize with request id 0.
func (c *client) initialize(prompts bool) protocol.InitializeResult {
	c.t.Helper()
	c.call(0, protocol.MethodInitialize, protocol.InitializeParams{Protocol: protocol.Current,
		Client: protocol.ClientInfo{Name: "scripted-client", Version: "0.0.1", Prompts: prompts}})
	var r protocol.InitializeResult
	c.result(c.next(), 0, &r)
	return r
}

// result checks that m is the successful response to the request with the
// given id and decodes it.
func (c *client) result(m protocol.Message, id any, into any) {
	c.t.Helper()
	c.responseTo(m, id)
	if m.Error != nil {
		c.t.Fatalf("request %v failed: %+v", id, m.Error)
	}
	if into != nil {
		if err := json.Unmarshal(m.Result, into); err != nil {
			c.t.Fatal(err)
		}
	}
}

// failure checks that m is the failed response to the request with the given
// id and code. A nil id means the null id.
func (c *client) failure(m protocol.Message, id any, code protocol.ErrorCode) *protocol.Error {
	c.t.Helper()
	c.responseTo(m, id)
	if m.Error == nil {
		c.t.Fatalf("request %v succeeded with %s, want error %d", id, m.Result, code)
	}
	if m.Error.Code != code {
		c.t.Fatalf("request %v failed with %d (%s), want %d", id, m.Error.Code, m.Error.Message, code)
	}
	return m.Error
}

func (c *client) responseTo(m protocol.Message, id any) {
	c.t.Helper()
	want, err := json.Marshal(id)
	if err != nil {
		c.t.Fatal(err)
	}
	if !m.IsResponse() || string(m.ID) != string(want) {
		c.t.Fatalf("want the response to request %s, got %+v", want, m)
	}
}

// event checks that m is the named event and decodes it.
func (c *client) event(m protocol.Message, method string, into any) {
	c.t.Helper()
	if !m.IsNotification() || m.Method != method {
		c.t.Fatalf("want event %s, got %+v", method, m)
	}
	if err := json.Unmarshal(m.Params, into); err != nil {
		c.t.Fatal(err)
	}
}

// hangUp closes the engine's input, as a front end that goes away does.
func (c *client) hangUp() { c.in.Close() }

// ended waits for the engine's output to end and returns what Serve returned.
// Any message still unread fails the test.
func (c *client) ended() error {
	c.t.Helper()
	select {
	case line, ok := <-c.lines:
		if ok {
			c.t.Fatalf("the engine wrote a message that was not expected: %s", line)
		}
	case <-time.After(patience):
		c.t.Fatal("timed out waiting for the engine's output to end")
	}
	select {
	case err := <-c.done:
		return err
	case <-time.After(patience):
		c.t.Fatal("timed out waiting for Serve to return")
	}
	return nil
}

// wait blocks until ch is closed or receives.
func wait[T any](t *testing.T, ch <-chan T, what string) T {
	t.Helper()
	select {
	case v := <-ch:
		return v
	case <-time.After(patience):
		t.Fatalf("timed out waiting for %s", what)
	}
	var zero T
	return zero
}

// mockBackend opens the session it was given.
type mockBackend struct {
	session *mockSession
	open    func(ctx context.Context, front Frontend, client protocol.ClientInfo) (Session, error)
}

func (b *mockBackend) Open(ctx context.Context, front Frontend, client protocol.ClientInfo) (Session, error) {
	if b.open != nil {
		return b.open(ctx, front, client)
	}
	b.session.front = front
	b.session.client = client
	return b.session, nil
}

// mockSession answers the methods a test gives it and refuses the rest.
type mockSession struct {
	UnsupportedSession
	front  Frontend
	client protocol.ClientInfo
	closed chan struct{}

	specDescribe func(context.Context, protocol.SpecDescribeParams) (protocol.SpecDescribeResult, error)
	specGet      func(context.Context, protocol.SpecGetParams) (protocol.SpecState, error)
	specSet      func(context.Context, protocol.SpecSetParams) (protocol.SpecState, error)
	checksRun    func(context.Context, protocol.ChecksRunParams) (protocol.ReadinessReport, error)
	planPreview  func(context.Context, protocol.PlanPreviewParams) (protocol.PlanPreview, error)
	runStart     func(context.Context, protocol.RunStartParams) (protocol.RunStartResult, error)
	runStatus    func(context.Context, protocol.RunRef) (protocol.RunStatus, error)
	runPause     func(context.Context, protocol.RunRef) (protocol.RunStatus, error)
	specExport   func(context.Context, protocol.SpecExportParams) (protocol.SpecExportResult, error)
}

func newMock() (*mockBackend, *mockSession) {
	s := &mockSession{UnsupportedSession: UnsupportedSession{SessionID: "s-test"}, closed: make(chan struct{})}
	return &mockBackend{session: s}, s
}

func (s *mockSession) Close() { close(s.closed) }

func (s *mockSession) SpecDescribe(ctx context.Context, p protocol.SpecDescribeParams) (protocol.SpecDescribeResult, error) {
	if s.specDescribe == nil {
		return s.UnsupportedSession.SpecDescribe(ctx, p)
	}
	return s.specDescribe(ctx, p)
}

func (s *mockSession) SpecGet(ctx context.Context, p protocol.SpecGetParams) (protocol.SpecState, error) {
	if s.specGet == nil {
		return s.UnsupportedSession.SpecGet(ctx, p)
	}
	return s.specGet(ctx, p)
}

func (s *mockSession) SpecSet(ctx context.Context, p protocol.SpecSetParams) (protocol.SpecState, error) {
	if s.specSet == nil {
		return s.UnsupportedSession.SpecSet(ctx, p)
	}
	return s.specSet(ctx, p)
}

func (s *mockSession) ChecksRun(ctx context.Context, p protocol.ChecksRunParams) (protocol.ReadinessReport, error) {
	if s.checksRun == nil {
		return s.UnsupportedSession.ChecksRun(ctx, p)
	}
	return s.checksRun(ctx, p)
}

func (s *mockSession) PlanPreview(ctx context.Context, p protocol.PlanPreviewParams) (protocol.PlanPreview, error) {
	if s.planPreview == nil {
		return s.UnsupportedSession.PlanPreview(ctx, p)
	}
	return s.planPreview(ctx, p)
}

func (s *mockSession) RunStart(ctx context.Context, p protocol.RunStartParams) (protocol.RunStartResult, error) {
	if s.runStart == nil {
		return s.UnsupportedSession.RunStart(ctx, p)
	}
	return s.runStart(ctx, p)
}

func (s *mockSession) RunStatus(ctx context.Context, p protocol.RunRef) (protocol.RunStatus, error) {
	if s.runStatus == nil {
		return s.UnsupportedSession.RunStatus(ctx, p)
	}
	return s.runStatus(ctx, p)
}

func (s *mockSession) SpecExport(ctx context.Context, p protocol.SpecExportParams) (protocol.SpecExportResult, error) {
	if s.specExport == nil {
		return s.UnsupportedSession.SpecExport(ctx, p)
	}
	return s.specExport(ctx, p)
}

func (s *mockSession) RunPause(ctx context.Context, p protocol.RunRef) (protocol.RunStatus, error) {
	if s.runPause == nil {
		return s.UnsupportedSession.RunPause(ctx, p)
	}
	return s.runPause(ctx, p)
}
