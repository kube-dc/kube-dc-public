package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/shalb/kube-dc/cli/internal/engine/protocol"
)

// A front end that stops reading cannot hold the engine. However the
// connection is asked to end, and also when nobody asks, Serve returns, with
// an error that says the front end stopped reading.
//
// The front end in these cases never reads again, and the timer behind the
// write timeout is the test's own, so nothing here depends on how long
// anything takes: only on Serve returning at all.
func TestEngineEndsWithinItsBoundsWhenTheFrontEndStopsReading(t *testing.T) {
	const (
		// One Write that does not return is given up after WriteTimeout.
		writeTimeout = "write timeout"
		// What is left to send when the connection ends is given up after
		// ShutdownGrace, even if no single Write has been stuck for long.
		shutdownGrace = "shutdown grace"
	)
	type end struct {
		name string
		do   func(c *client)
		want error
	}
	shutdown := end{"engine.shutdown", func(c *client) { c.call(9, protocol.MethodShutdown, protocol.ShutdownParams{}) }, ErrOutputStalled}
	inputEnds := end{"the input ends", func(c *client) { c.hangUp() }, ErrOutputStalled}
	// The cancellation is the reason Serve gives; that it returns is the point.
	cancelled := end{"the context is cancelled", func(c *client) { c.cancel() }, context.Canceled}
	cases := map[string][]end{
		shutdownGrace: {shutdown, inputEnds, cancelled},
		writeTimeout: {shutdown, inputEnds, cancelled,
			// Nobody ends the connection. One answer that cannot be
			// delivered is enough.
			{"nothing ends it", func(c *client) { c.call(2, protocol.MethodPlanPreview, protocol.PlanPreviewParams{}) }, ErrOutputStalled},
			// The front end keeps asking and never reads an answer. Its own
			// writes stop being taken once the engine cannot place another
			// answer, and fail when the engine is gone.
			{"more requests arrive", func(c *client) {
				go func() {
					for i := 2; ; i++ {
						m, _ := protocol.NewRequest(i, protocol.MethodPlanPreview, protocol.PlanPreviewParams{})
						raw, _ := json.Marshal(m)
						if _, err := io.WriteString(c.in, string(raw)+"\n"); err != nil {
							return
						}
					}
				}()
			}, ErrOutputStalled},
			{"the session emits on", func(c *client) { c.call(2, protocol.MethodSpecDescribe, protocol.SpecDescribeParams{}) }, ErrOutputStalled},
			{"a prompt is on screen", func(c *client) { c.call(2, protocol.MethodRunStart, protocol.RunStartParams{PlanHash: "sha256:plan"}) }, ErrOutputStalled},
		},
	}
	for bound, ends := range cases {
		for _, end := range ends {
			t.Run(bound+"/"+end.name, func(t *testing.T) {
				backend, mock := newMock()
				entered := make(chan struct{}, 1)
				mock.specGet = blockUntilCancelled(entered)
				mock.specDescribe = func(context.Context, protocol.SpecDescribeParams) (protocol.SpecDescribeResult, error) {
					for {
						if err := mock.front.Emit(protocol.LogLineEvent{Stream: protocol.StreamEngine, Line: "still working"}); err != nil {
							return protocol.SpecDescribeResult{}, err
						}
					}
				}
				mock.runStart = func(ctx context.Context, _ protocol.RunStartParams) (protocol.RunStartResult, error) {
					_, err := mock.front.PromptConfirm(ctx, protocol.ConfirmPromptParams{PlanHash: "sha256:plan"})
					return protocol.RunStartResult{}, err
				}
				timers := &manualTimers{}
				c := connect(t, backend, func(o *Options) {
					o.afterFunc = timers.afterFunc
					o.queuedMessages = 4
					if bound == shutdownGrace {
						o.ShutdownGrace = 20 * time.Millisecond
					}
				})
				c.open(true)
				c.call(1, protocol.MethodSpecGet, protocol.SpecGetParams{})
				wait(t, entered, "the request to start")

				c.stall() // the front end never reads again
				end.do(c)
				if bound == writeTimeout {
					// A Write is stuck. Its time is up when the test says so.
					wait(t, c.gate.held, "a Write to be held up")
					if n := timers.expire(); n != 1 {
						t.Errorf("%d write timers were running, want the one of the stuck Write", n)
					}
				}
				if err := c.served(); !errors.Is(err, end.want) {
					t.Errorf("Serve returned %v, want %v", err, end.want)
				}
				wait(t, mock.closed, "the session to be closed")
				// Whatever was waiting to be sent is refused from now on.
				if err := mock.front.Emit(protocol.StepStartedEvent{ID: "late"}); !errors.Is(err, ErrConnectionClosed) {
					t.Errorf("an event after the connection ended returned %v", err)
				}
			})
		}
	}
}

// The output queue is bounded and nothing is dropped to keep it so: a sender
// waits. The length of the queue is read at the moment each line takes its
// place, under the queue's own lock.
func TestOutputQueueIsBoundedAndLosesNothing(t *testing.T) {
	const limit, senders, each = 3, 8, 25
	sink := &failingWriter{failAt: 1 << 30}
	g := newGate(sink)
	o := newOutput(g, time.Minute, outputLimits{messages: limit, bytes: 1 << 20, answers: 8, answerBytes: 1 << 20}, realAfterFunc)

	g.mu.Lock() // the front end is not reading
	var longest, placed atomic.Int64
	full := make(chan struct{})
	committed := func() {
		// Called with the output locked: the queue cannot change under us.
		if n := int64(len(o.queue)); n > longest.Load() {
			longest.Store(n)
		}
		if placed.Add(1) == limit+1 {
			close(full) // one line is with the writer, and the queue is full
		}
	}
	var wg sync.WaitGroup
	for s := range senders {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range each {
				m, _ := protocol.NewNotification(protocol.EventLogLine, protocol.LogLineEvent{Stream: protocol.StreamEngine, Line: fmt.Sprintf("%d/%d", s, i)})
				if err := o.send(m, committed); err != nil {
					t.Errorf("send: %v", err)
				}
			}
		}()
	}
	wait(t, full, "the queue to fill")
	g.mu.Unlock() // and now it reads again
	wg.Wait()
	if err := o.finish(nil, time.Minute); err != nil {
		t.Fatal(err)
	}
	if got := longest.Load(); got != limit {
		t.Errorf("the queue was at most %d lines long, want exactly the limit of %d", got, limit)
	}
	// Every line arrived, whole, and each sender's lines in its own order.
	sink.mu.Lock()
	defer sink.mu.Unlock()
	if len(sink.lines) != senders*each {
		t.Fatalf("%d of %d lines were written", len(sink.lines), senders*each)
	}
	next := make([]int, senders)
	for _, line := range sink.lines {
		var m protocol.Message
		var e protocol.LogLineEvent
		if json.Unmarshal([]byte(line), &m) != nil || json.Unmarshal(m.Params, &e) != nil {
			t.Fatalf("not a message: %q", line)
		}
		var s, i int
		if _, err := fmt.Sscanf(e.Line, "%d/%d", &s, &i); err != nil || next[s] != i {
			t.Fatalf("sender %d: got line %q, want its line %d", s, e.Line, next[s])
		}
		next[s]++
	}

	// A message larger than the byte limit still goes through when the queue
	// is empty, so no valid message is unsendable.
	o = newOutput(io.Discard, time.Minute, outputLimits{messages: limit, bytes: 16, answers: 8, answerBytes: 1 << 20}, realAfterFunc)
	m, _ := protocol.NewNotification(protocol.EventLogLine, protocol.LogLineEvent{Stream: protocol.StreamEngine, Line: strings.Repeat("a", 200)})
	if err := o.send(m, nil); err != nil {
		t.Errorf("a message over the queue's byte limit: %v", err)
	}
	if err := o.finish(nil, time.Minute); err != nil {
		t.Error(err)
	}
}

// smallLimits is room enough for a test that is not about the limits.
var smallLimits = outputLimits{messages: 8, bytes: 1 << 20, answers: 8, answerBytes: 1 << 20}

func TestOutputRefusesSendersOnceSealedOrFailed(t *testing.T) {
	msg, _ := protocol.NewNotification(protocol.EventStepStarted, protocol.StepStartedEvent{ID: "prepare"})
	w := &failingWriter{failAt: 100}
	o := newOutput(w, time.Minute, smallLimits, realAfterFunc)
	if err := o.send(msg, nil); err != nil || o.dead() {
		t.Fatalf("send: %v", err)
	}
	last, _ := protocol.NewResult(json.RawMessage("9"), protocol.Empty{})
	if err := o.finish(&last, time.Minute); err != nil {
		t.Fatal(err)
	}
	if err := o.send(msg, nil); !errors.Is(err, ErrConnectionClosed) || !o.dead() {
		t.Errorf("a finished output accepted a message: %v", err)
	}
	if len(w.lines) != 2 || !strings.Contains(w.lines[1], `"id":9`) {
		t.Errorf("want the message and then the last one, got %q", w.lines)
	}

	// After a failed write nothing more is written: a line may be on the wire
	// in part.
	w = &failingWriter{failAt: 1}
	o = newOutput(w, time.Minute, smallLimits, realAfterFunc)
	if err := o.send(msg, nil); err != nil {
		t.Fatal(err)
	}
	wait(t, o.failed, "the output to fail")
	if err := o.send(msg, nil); !errors.Is(err, io.ErrClosedPipe) {
		t.Errorf("want the write error, got %v", err)
	}
	if err := o.finish(&last, time.Minute); !errors.Is(err, io.ErrClosedPipe) || w.writes != 1 {
		t.Errorf("finish: %v after %d writes", err, w.writes)
	}

	// A message that is not fit for the wire is the message's fault, not the
	// output's.
	big, _ := protocol.NewNotification(protocol.EventLogLine, protocol.LogLineEvent{Line: strings.Repeat("a", protocol.MaxMessageBytes)})
	o = newOutput(io.Discard, time.Minute, smallLimits, realAfterFunc)
	var unfit *unsendable
	if err := o.send(big, nil); !errors.As(err, &unfit) || o.dead() {
		t.Errorf("want an unsendable message and a working output, got %v", err)
	}
	_ = o.finish(nil, time.Minute)
}

func TestRequestsInFlightAreLimited(t *testing.T) {
	backend, mock := newMock()
	entered := make(chan struct{}, 8)
	mock.specGet = blockUntilCancelled(entered)
	c := connect(t, backend, func(o *Options) { o.MaxInFlight = 2 })
	c.open(false)
	c.call(1, protocol.MethodSpecGet, protocol.SpecGetParams{})
	c.call(2, protocol.MethodSpecGet, protocol.SpecGetParams{})
	wait(t, entered, "the first request to start")
	wait(t, entered, "the second request to start")

	// One more is refused, and never reaches the backend.
	c.call(3, protocol.MethodSpecGet, protocol.SpecGetParams{})
	e := c.failure(c.next(), 3, protocol.CodeBusy)
	if e.Data == nil || e.Data.Reason != "too-many-requests" || !strings.Contains(e.Message, "2 requests") {
		t.Errorf("got %+v", e)
	}
	// What the engine answers itself is not counted, so a front end at the
	// limit can still cancel.
	c.call(4, protocol.MethodCancel, protocol.CancelParams{RequestID: "1"})
	seen := map[string]protocol.Message{}
	for range 2 {
		m := c.next()
		seen[string(m.ID)] = m
	}
	c.result(seen["4"], 4, nil)
	c.failure(seen["1"], 1, protocol.CodeCancelled)
	// The answer to request 1 has been read, so its place is free.
	c.call(5, protocol.MethodSpecGet, protocol.SpecGetParams{})
	wait(t, entered, "the request that took the freed place")
	c.call(6, protocol.MethodSpecGet, protocol.SpecGetParams{})
	c.failure(c.next(), 6, protocol.CodeBusy)
	select {
	case <-entered:
		t.Error("a request over the limit reached the backend")
	default:
	}
}

func TestDefaultLimitsAreTheDocumentedOnes(t *testing.T) {
	backend, _ := newMock()
	srv, err := New(Options{Engine: protocol.EngineInfo{Version: "v0.0.0-test", Mode: protocol.ModeDemo}, Backend: backend})
	if err != nil {
		t.Fatal(err)
	}
	got := fmt.Sprint(srv.maxInFlight, MaxPendingPrompts, srv.limits.messages, srv.limits.bytes, srv.limits.answers, srv.limits.answerBytes,
		srv.writeTimeout, srv.grace, protocol.MaxIDBytes)
	// docs/internal/desktop-engine-protocol.md, "Limits", says these numbers.
	if want := "64 16 1024 16777216 1024 1048576 30s 10s 128"; got != want {
		t.Errorf("limits are %s, the protocol document says %s", got, want)
	}
}

func TestPromptsWaitingForAnAnswerAreLimited(t *testing.T) {
	backend, mock := newMock()
	allSent := make(chan struct{})
	overLimit := make(chan error, 1)
	runStartAsking(mock, func(ctx context.Context) error {
		var wg sync.WaitGroup
		for range MaxPendingPrompts {
			wg.Add(1)
			go func() {
				defer wg.Done()
				_, _ = mock.front.PromptHostKey(ctx, protocol.HostKeyPromptParams{HostID: "server-1", SSHTarget: "root@server-1.example.test"})
			}()
		}
		<-allSent
		_, err := mock.front.PromptHostKey(ctx, protocol.HostKeyPromptParams{HostID: "server-2", SSHTarget: "root@server-2.example.test"})
		overLimit <- err
		wg.Wait()
		return nil
	})
	c := connect(t, backend)
	c.open(true)
	c.call(1, protocol.MethodRunStart, protocol.RunStartParams{PlanHash: "sha256:plan"})
	var prompts []protocol.Message
	for range MaxPendingPrompts {
		m := c.next()
		if m.Method != protocol.PromptHostKey {
			t.Fatalf("want a prompt, got %+v", m)
		}
		prompts = append(prompts, m)
	}
	close(allSent)
	var pe *protocol.Error
	if err := wait(t, overLimit, "the prompt over the limit"); !errors.As(err, &pe) || pe.Code != protocol.CodeBusy || pe.Data.Reason != "too-many-prompts" {
		t.Errorf("the prompt over the limit returned %v", err)
	}
	// It was not sent: the next thing on the wire is the answer to run.start,
	// after the sixteen that were asked have been answered.
	for _, p := range prompts {
		c.write(`{"jsonrpc":"2.0","id":` + string(p.ID) + `,"result":{"trust":false,"fingerprintSHA256":"SHA256:x"}}`)
	}
	c.result(c.next(), 1, nil)
}

// What a prompt returned may be a secret, and code that holds one can panic
// with it in the value. No recovered value is ever printed or sent.
func TestPanicValueIsNeverPrintedOrSent(t *testing.T) {
	const secret = "hunter2-example-value"
	answerWith := func(c *client) {
		prompt := c.next()
		if prompt.Method != protocol.PromptSecret {
			c.t.Fatalf("want prompt.secret, got %+v", prompt)
		}
		c.write(`{"jsonrpc":"2.0","id":` + string(prompt.ID) + `,"result":{"provided":true,"value":"` + secret + `"}}`)
	}
	askSecret := func(ctx context.Context, front Frontend) string {
		r, err := front.PromptSecret(ctx, protocol.SecretPromptParams{Purpose: "git-token", Label: "Git token"})
		if err != nil || r.Value != secret {
			panic("the test's own prompt failed")
		}
		return r.Value
	}

	backend, mock := newMock()
	var held string
	mock.runStart = func(ctx context.Context, _ protocol.RunStartParams) (protocol.RunStartResult, error) {
		held = askSecret(ctx, mock.front)
		panic(fmt.Errorf("push to https://token:%s@git.example.test failed", held))
	}
	mock.planPreview = func(context.Context, protocol.PlanPreviewParams) (protocol.PlanPreview, error) {
		return protocol.PlanPreview{}, textPanics(held)
	}
	closing := &closePanics{mockSession: mock, value: &held}
	backend.open = func(_ context.Context, front Frontend, _ protocol.ClientInfo) (Session, error) {
		mock.front = front
		return closing, nil
	}
	c := connect(t, backend)
	c.open(true)

	// A panic in a handler.
	c.call(1, protocol.MethodRunStart, protocol.RunStartParams{PlanHash: "sha256:plan"})
	answerWith(c)
	c.failure(c.next(), 1, protocol.CodeInternal)
	// An error whose text panics when it is read.
	c.call(2, protocol.MethodPlanPreview, protocol.PlanPreviewParams{})
	c.failure(c.next(), 2, protocol.CodeInternal)
	// A panic while the session is closed.
	c.call(3, protocol.MethodShutdown, protocol.ShutdownParams{})
	c.result(c.next(), 3, nil)
	if err := c.ended(); err != nil {
		t.Fatal(err)
	}

	diag := c.diag.String()
	for _, want := range []string{
		"panic while handling run.start: a value of type *errors.errorString",
		"plan.preview returned an error whose text cannot be read: reading it panicked with a value of type string",
		"panic while closing the session: a value of type string",
		"limits_test.go", // the stack says where
	} {
		if !strings.Contains(diag, want) {
			t.Errorf("diagnostics lack %q", want)
		}
	}
	if strings.Contains(diag, secret) {
		t.Errorf("the diagnostics hold the secret:\n%s", diag)
	}
	for _, line := range c.transcript {
		if strings.Contains(line, secret) {
			t.Errorf("the engine sent the secret: %s", line)
		}
	}
}

// textPanics is an error whose Error method panics with its own value.
type textPanics string

func (e textPanics) Error() string { panic("cannot format " + string(e)) }

// closePanics is a session whose Close panics with a value it holds.
type closePanics struct {
	*mockSession
	value *string
}

func (s *closePanics) Close() { panic("closing with " + *s.value) }

// The answer to engine.shutdown is the last line the engine writes, whatever
// else is still running: here a session that emits events from goroutines of
// its own for as long as it is allowed to.
func TestShutdownAnswerIsTheLastLineWhateverElseIsRunning(t *testing.T) {
	backend, mock := newMock()
	var emitters sync.WaitGroup
	mock.specGet = func(context.Context, protocol.SpecGetParams) (protocol.SpecState, error) {
		for g := range 4 {
			emitters.Add(1)
			go func() {
				defer emitters.Done()
				for {
					if err := mock.front.Emit(protocol.LogLineEvent{Stream: protocol.StreamScript, Line: fmt.Sprintf("emitter %d", g)}); err != nil {
						return
					}
				}
			}()
		}
		return protocol.SpecState{}, nil
	}
	c := connect(t, backend)
	c.open(false)
	c.call(1, protocol.MethodSpecGet, protocol.SpecGetParams{})
	c.call("bye", protocol.MethodShutdown, protocol.ShutdownParams{})
	lines := c.rest()
	if err := c.served(); err != nil {
		t.Fatalf("Serve: %v", err)
	}
	emitters.Wait() // every emitter was told the connection is over

	if len(lines) == 0 {
		t.Fatal("the engine wrote nothing")
	}
	if last := lines[len(lines)-1]; last != `{"jsonrpc":"2.0","id":"bye","result":{}}` {
		t.Errorf("the last line is not the answer to engine.shutdown: %s", last)
	}
	// Nothing was lost or reordered on the way: the events that were written
	// are numbered without a gap.
	var seq int64
	for _, line := range lines {
		var m protocol.Message
		if err := json.Unmarshal([]byte(line), &m); err != nil {
			t.Fatal(err)
		}
		if m.Method != protocol.EventLogLine {
			continue
		}
		var e protocol.LogLineEvent
		if err := json.Unmarshal(m.Params, &e); err != nil {
			t.Fatal(err)
		}
		seq++
		if e.Seq != seq {
			t.Fatalf("event %d has seq %d", seq, e.Seq)
		}
	}
}

// The same, at the one moment that is hardest: while the answer to
// engine.shutdown is being written, a session that is still running sends an
// event. It is refused; had it been accepted, it would follow the answer.
func TestNothingCanBeSentOnceTheShutdownAnswerIsOnItsWay(t *testing.T) {
	backend, mock := newMock()
	c := connect(t, backend)
	c.open(false)
	late := make(chan error, 1)
	c.gate.watch(func(line []byte) {
		if strings.Contains(string(line), `"id":"bye"`) {
			late <- mock.front.Emit(protocol.StepStartedEvent{ID: "late"})
		}
	})
	c.call("bye", protocol.MethodShutdown, protocol.ShutdownParams{})
	lines := c.rest()
	if err := wait(t, late, "the late event"); !errors.Is(err, ErrConnectionClosed) {
		t.Errorf("an event sent while the shutdown answer was being written returned %v, want ErrConnectionClosed", err)
	}
	if len(lines) != 1 || lines[0] != `{"jsonrpc":"2.0","id":"bye","result":{}}` {
		t.Errorf("want the answer to engine.shutdown and nothing else, got %q", lines)
	}
	if err := c.served(); err != nil {
		t.Errorf("Serve: %v", err)
	}
}

// An id belongs to one request until it is answered. That is decided in one
// place for every method, the engine's own included: a second request with an
// id in use is refused and has no effect at all.
func TestAnIDInUseIsRefusedForEveryMethod(t *testing.T) {
	backend, mock := newMock()
	entered := make(chan struct{}, 1)
	release := make(chan struct{})
	described := 0
	mock.specGet = func(ctx context.Context, _ protocol.SpecGetParams) (protocol.SpecState, error) {
		entered <- struct{}{}
		select {
		case <-release:
			return protocol.SpecState{Revision: 4}, nil
		case <-ctx.Done():
			return protocol.SpecState{}, ctx.Err()
		}
	}
	mock.specDescribe = func(context.Context, protocol.SpecDescribeParams) (protocol.SpecDescribeResult, error) {
		described++
		return protocol.SpecDescribeResult{}, nil
	}
	c := connect(t, backend)
	c.open(false)
	c.call(7, protocol.MethodSpecGet, protocol.SpecGetParams{})
	wait(t, entered, "request 7 to start")

	for _, again := range []struct {
		method string
		params any
	}{
		{protocol.MethodCancel, protocol.CancelParams{RequestID: "7"}}, // would cancel request 7
		{protocol.MethodShutdown, protocol.ShutdownParams{}},           // would end the connection
		{protocol.MethodInitialize, protocol.InitializeParams{Protocol: protocol.Current, Client: protocol.ClientInfo{Name: "again"}}},
		{protocol.MethodSpecDescribe, protocol.SpecDescribeParams{}},
		{"spec.nope", struct{}{}},
	} {
		c.call(7, again.method, again.params)
		e := c.failure(c.next(), 7, protocol.CodeInvalidRequest)
		if e.Data == nil || e.Data.Reason != "duplicate-id" {
			t.Errorf("%s with an id in use: %+v", again.method, e)
		}
	}
	if described != 0 {
		t.Error("a request with an id in use reached the backend")
	}

	// Request 7 was neither cancelled nor cut off by a shutdown: it finishes
	// with its result.
	close(release)
	var s protocol.SpecState
	c.result(c.next(), 7, &s)
	if s.Revision != 4 {
		t.Errorf("got %+v", s)
	}
	// And now the id is free, for any method.
	c.call(7, protocol.MethodShutdown, protocol.ShutdownParams{})
	c.result(c.next(), 7, nil)
	if err := c.ended(); err != nil {
		t.Error(err)
	}
}

// An id stays taken until the answer to its request has its place in the
// output, not merely until the handler has returned. Here the handler has
// returned and its answer, a large one, waits for room in the queue, because
// the front end is not reading; a second request with the same id is refused.
func TestAnIDStaysTakenUntilItsAnswerIsOnItsWay(t *testing.T) {
	backend, mock := newMock()
	var calls atomic.Int32
	returning := make(chan struct{}, 2)
	mock.specGet = func(context.Context, protocol.SpecGetParams) (protocol.SpecState, error) {
		calls.Add(1)
		returning <- struct{}{}
		return protocol.SpecState{Revision: 1, Valid: true, InputHash: strings.Repeat("h", 4096)}, nil
	}
	queued := make(chan struct{})
	mock.specDescribe = func(context.Context, protocol.SpecDescribeParams) (protocol.SpecDescribeResult, error) {
		for _, line := range []string{"one", "two"} {
			if err := mock.front.Emit(protocol.LogLineEvent{Stream: protocol.StreamEngine, Line: line}); err != nil {
				return protocol.SpecDescribeResult{}, err
			}
		}
		close(queued)
		return protocol.SpecDescribeResult{}, nil
	}
	// The queue takes small messages while one is waiting, and a 4 KiB one
	// only when it is empty.
	c := connect(t, backend, func(o *Options) { o.queuedBytes = 2048 })
	c.open(false)

	c.stall()
	// Two events: the writer has the first and cannot write it, the second
	// is in the queue and stays there.
	c.call(1, protocol.MethodSpecDescribe, protocol.SpecDescribeParams{})
	wait(t, queued, "the two events to be queued")
	c.call(7, protocol.MethodSpecGet, protocol.SpecGetParams{})
	wait(t, returning, "the handler of request 7 to return")
	// Its answer has no room, so the id is still taken.
	c.call(7, protocol.MethodSpecGet, protocol.SpecGetParams{})
	// The engine reads this line only when it has dealt with the one before:
	// when this call returns, the second request 7 has been judged.
	c.call(3, "spec.nope", struct{}{})
	c.resume()

	// Everything arrives; the order between the engine's own answers and the
	// rest is not what this test is about.
	var results, refusals, events int
	for range 6 {
		m := c.next()
		switch {
		case m.IsNotification():
			events++
		case string(m.ID) == "1":
			c.result(m, 1, nil)
		case string(m.ID) == "3":
			c.failure(m, 3, protocol.CodeMethodNotFound)
		case string(m.ID) == "7" && m.Error == nil:
			var s protocol.SpecState
			c.result(m, 7, &s)
			if len(s.InputHash) != 4096 {
				t.Errorf("the answer is not whole: %d bytes", len(s.InputHash))
			}
			results++
		default:
			if e := c.failure(m, 7, protocol.CodeInvalidRequest); e.Data == nil || e.Data.Reason != "duplicate-id" {
				t.Errorf("got %+v", e)
			}
			refusals++
		}
	}
	if results != 1 || refusals != 1 || events != 2 || calls.Load() != 1 {
		t.Errorf("want one result and one refusal from one call, got %d and %d from %d calls (%d events)", results, refusals, calls.Load(), events)
	}

	// Once the answer has been read the id can be used again.
	c.call(7, protocol.MethodSpecGet, protocol.SpecGetParams{})
	c.result(c.next(), 7, nil)
	if calls.Load() != 2 {
		t.Errorf("the id was not free after its answer: %d calls", calls.Load())
	}
}

// What the engine decodes is exactly what it checked. encoding/json matches
// member names without regard to case and lets the later member win, so a
// second spelling of a member must not get past the check on the first.
func TestDecodingUsesExactlyTheCheckedMembers(t *testing.T) {
	var export protocol.SpecExportParams
	if err := decodeInto(json.RawMessage(`{"format":"env","Format":"invalid","FORMAT":"other"}`), &export, "params"); err != nil || export.Format != protocol.FormatEnv {
		t.Errorf("format arrived as %q (%v), want the checked value", export.Format, err)
	}
	var init protocol.InitializeParams
	raw := `{"protocol":{"major":0,"minor":2,"Minor":9},"client":{"name":"scripted-client","Name":"other","version":"0.0.1","prompts":false,"Prompts":true},"Client":{"prompts":true}}`
	if err := decodeInto(json.RawMessage(raw), &init, "params"); err != nil {
		t.Fatal(err)
	}
	if want := (protocol.InitializeParams{Protocol: protocol.Version{Minor: 2}, Client: protocol.ClientInfo{Name: "scripted-client", Version: "0.0.1"}}); init != want {
		t.Errorf("got %+v, want %+v", init, want)
	}
	// Nested, inside an array.
	var hosts protocol.HostsSetParams
	raw = `{"revision":1,"Revision":2,"hosts":[{"id":"server-1","sshTarget":"root@server-1.example.test","role":"agent","Role":"master","ID":"other"}]}`
	if err := decodeInto(json.RawMessage(raw), &hosts, "params"); err != nil {
		t.Fatal(err)
	}
	if hosts.Revision != 1 || len(hosts.Hosts) != 1 || hosts.Hosts[0].Role != protocol.RoleAgent || hosts.Hosts[0].ID != "server-1" {
		t.Errorf("got %+v", hosts)
	}
	// A member under another spelling only is not the member.
	if err := decodeInto(json.RawMessage(`{"Revision":1,"changes":[]}`), &protocol.SpecSetParams{}, "params"); err == nil || err.Error() != "params.revision is required" {
		t.Errorf("got %v", err)
	}
	// The same member twice: the last one is the one checked and decoded.
	if err := decodeInto(json.RawMessage(`{"format":"env","format":"yaml"}`), &export, "params"); err == nil {
		t.Error("the later of two members was not checked")
	}
	// An optional member that is null stays absent.
	var run protocol.ChecksRunParams
	if err := decodeInto(json.RawMessage(`{"invocation":null,"categories":null}`), &run, "params"); err != nil || run.Invocation != "" || run.Categories != nil {
		t.Errorf("got %+v, %v", run, err)
	}

	// And on the wire, where it matters most: who answers prompts, and what
	// a person approved.
	backend, mock := newMock()
	approvals := make(chan protocol.ConfirmPromptResult, 1)
	runStartAsking(mock, func(ctx context.Context) error {
		r, err := mock.front.PromptConfirm(ctx, protocol.ConfirmPromptParams{PlanHash: "sha256:plan", Title: "Install cluster demo"})
		approvals <- r
		return err
	})
	c := connect(t, backend)
	c.hello()
	c.write(`{"jsonrpc":"2.0","id":0,"method":"engine.initialize","params":{"protocol":{"major":1,"minor":0},"client":{"name":"agent-adapter","version":"0.0.1","prompts":false,"Prompts":true}}}`)
	c.result(c.next(), 0, nil)
	if mock.client.Prompts {
		t.Fatal("a front end that said it asks no one was taken for one that does")
	}
	c.call(1, protocol.MethodRunStart, protocol.RunStartParams{PlanHash: "sha256:plan"})
	c.failure(c.next(), 1, protocol.CodeRefused) // no prompt was sent
	<-approvals

	backend, mock = newMock()
	runStartAsking(mock, func(ctx context.Context) error {
		r, err := mock.front.PromptConfirm(ctx, protocol.ConfirmPromptParams{PlanHash: "sha256:plan", Title: "Install cluster demo"})
		approvals <- r
		return err
	})
	c = connect(t, backend)
	c.open(true)
	c.call(1, protocol.MethodRunStart, protocol.RunStartParams{PlanHash: "sha256:plan"})
	prompt := c.next()
	c.write(`{"jsonrpc":"2.0","id":` + string(prompt.ID) + `,"result":{"approved":false,"planHash":"sha256:plan","Approved":true,"PlanHash":"sha256:other"}}`)
	c.result(c.next(), 1, nil)
	if got := <-approvals; got.Approved || got.PlanHash != "sha256:plan" {
		t.Errorf("the handler was told %+v; the person declined", got)
	}
}

// An output that fails while the connection ends is an error of Serve: what
// the front end was owed did not reach it.
func TestOutputFailureWhileEndingIsReturned(t *testing.T) {
	init, _ := protocol.NewRequest(1, protocol.MethodInitialize, protocol.InitializeParams{Protocol: protocol.Current, Client: protocol.ClientInfo{Name: "scripted-client"}})
	get, _ := protocol.NewRequest(2, protocol.MethodSpecGet, protocol.SpecGetParams{})
	bye, _ := protocol.NewRequest(3, protocol.MethodShutdown, protocol.ShutdownParams{})
	lines := func(ms ...protocol.Message) string {
		var b strings.Builder
		for _, m := range ms {
			raw, _ := json.Marshal(m)
			b.Write(raw)
			b.WriteByte('\n')
		}
		return b.String()
	}
	newServer := func(mock *mockBackend) *Server {
		srv, err := New(Options{Engine: protocol.EngineInfo{Version: "v0.0.0-test", Mode: protocol.ModeDemo}, Backend: mock})
		if err != nil {
			t.Fatal(err)
		}
		return srv
	}

	t.Run("the answer to engine.shutdown", func(t *testing.T) {
		backend, mock := newMock()
		out := &failingWriter{failAt: 3} // hello, the initialize result, and then no more
		err := newServer(backend).Serve(context.Background(), strings.NewReader(lines(init, bye)), out)
		if !errors.Is(err, io.ErrClosedPipe) {
			t.Errorf("Serve returned %v, want the write error", err)
		}
		wait(t, mock.closed, "the session to be closed")
	})

	t.Run("the answer to a request cancelled because the input ended", func(t *testing.T) {
		backend, mock := newMock()
		entered := make(chan struct{}, 1)
		mock.specGet = blockUntilCancelled(entered)
		inR, inW := io.Pipe()
		out := &failingWriter{failAt: 3}
		done := make(chan error, 1)
		go func() { done <- newServer(backend).Serve(context.Background(), inR, out) }()
		if _, err := io.WriteString(inW, lines(init, get)); err != nil {
			t.Fatal(err)
		}
		wait(t, entered, "the request to start")
		inW.Close()
		if err := wait(t, done, "Serve to return"); !errors.Is(err, io.ErrClosedPipe) {
			t.Errorf("Serve returned %v, want the write error", err)
		}
		wait(t, mock.closed, "the session to be closed")
	})

	t.Run("nothing was owed", func(t *testing.T) {
		backend, _ := newMock()
		// The output would fail at the next write, but there is none.
		out := &failingWriter{failAt: 3}
		if err := newServer(backend).Serve(context.Background(), strings.NewReader(lines(init)), out); err != nil {
			t.Errorf("Serve returned %v for a clean end", err)
		}
	})
}

func TestOversizedIDIsRefusedWithoutBeingRepeated(t *testing.T) {
	backend, mock := newMock()
	calls := 0
	mock.specGet = func(context.Context, protocol.SpecGetParams) (protocol.SpecState, error) {
		calls++
		return protocol.SpecState{}, nil
	}
	c := connect(t, backend)
	c.open(true)
	longest := strings.Repeat("a", protocol.MaxIDBytes-2) // 128 bytes with its quotes
	for _, id := range []string{
		`"` + longest + `a"`,
		`"` + strings.Repeat("a", 1<<20) + `"`,
		`1` + strings.Repeat("0", protocol.MaxIDBytes),
	} {
		c.write(`{"jsonrpc":"2.0","id":` + id + `,"method":"spec.get","params":{}}`)
		line := c.line()
		if len(line) > 300 || !strings.Contains(line, `"id":null`) || !strings.Contains(line, `"code":-32600`) {
			t.Errorf("want a short invalidRequest with a null id, got %d bytes: %.200s", len(line), line)
		}
		// The same for a response, which is how a prompt would be answered.
		c.write(`{"jsonrpc":"2.0","id":` + id + `,"result":{}}`)
		c.failure(c.next(), nil, protocol.CodeInvalidRequest)
	}
	if calls != 0 {
		t.Error("a request with an oversized id reached the backend")
	}
	c.call(longest, protocol.MethodSpecGet, protocol.SpecGetParams{})
	c.result(c.next(), longest, nil)
	if calls != 1 {
		t.Error("an id of exactly the limit was refused")
	}
}

// Every request is owed an answer. One whose answer is too large for the wire
// gets a short error instead, under its own id.
func TestAnswerTooLargeToSendIsReplacedByAShortError(t *testing.T) {
	backend, mock := newMock()
	huge := strings.Repeat("a", protocol.MaxMessageBytes)
	mock.specGet = func(context.Context, protocol.SpecGetParams) (protocol.SpecState, error) {
		return protocol.SpecState{}, errors.New(huge) // an error over the limit
	}
	mock.planPreview = func(context.Context, protocol.PlanPreviewParams) (protocol.PlanPreview, error) {
		return protocol.PlanPreview{Cluster: huge}, nil // a result over the limit
	}
	c := connect(t, backend)
	c.open(false)
	for i, method := range []string{protocol.MethodSpecGet, protocol.MethodPlanPreview} {
		c.call(i+1, method, struct{}{})
		e := c.failure(c.next(), i+1, protocol.CodeInternal)
		if e.Message != "the engine's answer could not be sent; its diagnostics say why" {
			t.Errorf("%s: got %.100q", method, e.Message)
		}
		if want := "the answer to " + method + " cannot be sent: message of"; !strings.Contains(c.diag.String(), want) {
			t.Errorf("diagnostics lack %q", want)
		}
	}
	if strings.Contains(c.diag.String(), "aaaa") {
		t.Error("the diagnostics repeat the answer that was too large")
	}
	// The connection goes on.
	c.call(3, protocol.MethodSpecDescribe, protocol.SpecDescribeParams{})
	c.failure(c.next(), 3, protocol.CodeUnsupported)
}

// If not even the short error can be sent, the connection ends with an error:
// a request must not stay unanswered while the front end waits for it. An id
// cannot be that long any more, so this is reached only from inside.
func TestAnswerThatCannotBeSentAtAllEndsTheConnection(t *testing.T) {
	backend, _ := newMock()
	diag := &safeBuffer{}
	srv, err := New(Options{Engine: protocol.EngineInfo{Version: "v0.0.0-test", Mode: protocol.ModeDemo}, Backend: backend, Log: diag})
	if err != nil {
		t.Fatal(err)
	}
	w := &failingWriter{failAt: 100}
	c := &conn{srv: srv, out: newOutput(w, time.Minute, smallLimits, realAfterFunc)}
	defer func() { _ = c.out.finish(nil, time.Minute) }()
	id := json.RawMessage(`"` + strings.Repeat("a", protocol.MaxIDBytes) + `"`)
	released := 0
	c.respond(protocol.NewError(id, &protocol.Error{Code: protocol.CodeInternal, Message: "something failed"}), protocol.MethodSpecGet, false, func() { released++ })
	wait(t, c.out.failed, "the output to fail")
	if err := c.out.failure(); err == nil || !strings.Contains(err.Error(), "a request cannot be answered") {
		t.Errorf("got %v", err)
	}
	if released != 0 || w.writes != 0 {
		t.Errorf("nothing was sent, so nothing is committed: %d, %d writes", released, w.writes)
	}
	if !strings.Contains(diag.String(), "the answer to spec.get cannot be sent") {
		t.Errorf("diagnostics: %q", diag.String())
	}
}

// A request lands twice: when its answer is queued, and when its goroutine
// ends. Between the two the front end may have read the answer and started
// another request with the same id. The second landing must leave that one
// alone, or the table of requests in flight loses a request that is running:
// a duplicate of it is admitted, the limit counts one too few, and
// engine.cancel cannot find it.
//
// The late second landing cannot be arranged from outside, so this test works
// on the connection itself and makes the call the first request's goroutine
// makes, at the moment that matters.
func TestLandedRequestCannotTakeItsSuccessorOutOfTheTable(t *testing.T) {
	backend, mock := newMock()
	entered := make(chan struct{}, 4)
	release := make(chan struct{}, 4)
	cancelled := make(chan struct{}, 4)
	mock.specGet = func(ctx context.Context, _ protocol.SpecGetParams) (protocol.SpecState, error) {
		entered <- struct{}{}
		select {
		case <-release:
			return protocol.SpecState{Revision: 1}, nil
		case <-ctx.Done():
			cancelled <- struct{}{}
			return protocol.SpecState{}, ctx.Err()
		}
	}
	srv, err := New(Options{Engine: protocol.EngineInfo{Version: "v0.0.0-test", Mode: protocol.ModeDemo}, Backend: backend, MaxInFlight: 1})
	if err != nil {
		t.Fatal(err)
	}
	sink := &failingWriter{failAt: 1 << 30}
	c := srv.newConn(context.Background(), sink)
	defer c.cancel()
	c.session = mock // as engine.initialize leaves it
	request := func(id int, method string, params any) {
		m, err := protocol.NewRequest(id, method, params)
		if err != nil {
			t.Fatal(err)
		}
		c.request(m)
	}
	owner := func(id string) *flight {
		c.mu.Lock()
		defer c.mu.Unlock()
		return c.inflight[id]
	}
	// answers returns what has been written for an id so far.
	answers := func(id int) []protocol.Message {
		if err := c.out.flush(); err != nil {
			t.Fatal(err)
		}
		sink.mu.Lock()
		defer sink.mu.Unlock()
		var found []protocol.Message
		for _, line := range sink.lines {
			var m protocol.Message
			if err := json.Unmarshal([]byte(line), &m); err != nil {
				t.Fatal(err)
			}
			if string(m.ID) == fmt.Sprint(id) {
				found = append(found, m)
			}
		}
		return found
	}

	// The first request with id 7 runs, is answered, and its goroutine ends.
	request(7, protocol.MethodSpecGet, protocol.SpecGetParams{})
	wait(t, entered, "the first request to start")
	first := owner("7")
	release <- struct{}{}
	c.handlers.Wait()
	if got := answers(7); len(got) != 1 || got[0].Error != nil || owner("7") != nil {
		t.Fatalf("the first request did not finish cleanly: %+v", got)
	}

	// The front end has its answer and uses the id again.
	request(7, protocol.MethodSpecGet, protocol.SpecGetParams{})
	wait(t, entered, "the second request to start")
	second := owner("7")
	if second == nil || second == first {
		t.Fatal("the second request is not in the table as itself")
	}

	// Only now does the first request land for the second time.
	c.land("7", first, gaveUp)

	if owner("7") != second {
		t.Fatal("the first request took the second one out of the table")
	}
	// The id is in use: a third request with it is refused.
	request(7, protocol.MethodSpecGet, protocol.SpecGetParams{})
	if got := answers(7); len(got) != 2 || got[1].Error == nil || got[1].Error.Code != protocol.CodeInvalidRequest || got[1].Error.Data.Reason != "duplicate-id" {
		t.Errorf("a request with an id in use was not refused: %+v", got)
	}
	// The limit of one counts it: another request is one too many.
	request(8, protocol.MethodSpecGet, protocol.SpecGetParams{})
	if got := answers(8); len(got) != 1 || got[0].Error == nil || got[0].Error.Code != protocol.CodeBusy {
		t.Errorf("the request in flight was not counted: %+v", got)
	}
	// engine.cancel finds it by its id.
	request(9, protocol.MethodCancel, protocol.CancelParams{RequestID: "7"})
	wait(t, cancelled, "the second request to be cancelled")
	c.handlers.Wait()
	if got := answers(7); len(got) != 3 || got[2].Error == nil || got[2].Error.Code != protocol.CodeCancelled {
		t.Errorf("the second request was not answered as cancelled: %+v", got)
	}
	select {
	case <-entered:
		t.Error("a request that should have been refused reached the backend")
	default:
	}
	if err := c.out.finish(nil, time.Minute); err != nil {
		t.Error(err)
	}
}

// The engine goes on reading whatever the state of its output. Here the
// output queue is full, because the front end is not reading, and the limit
// of requests in flight is reached, so the next request is answered by the
// reading goroutine itself. That answer must not wait for room: behind it are
// the answer to a prompt and a cancellation, and the engine reads both.
func TestReaderGoesOnReadingWhenTheOutputIsFull(t *testing.T) {
	backend, mock := newMock()
	answered := make(chan protocol.ConfirmPromptResult, 1)
	runCancelled := make(chan struct{})
	mock.runStart = func(ctx context.Context, _ protocol.RunStartParams) (protocol.RunStartResult, error) {
		r, err := mock.front.PromptConfirm(ctx, protocol.ConfirmPromptParams{PlanHash: "sha256:plan", Title: "Install cluster demo"})
		if err != nil {
			return protocol.RunStartResult{}, err
		}
		answered <- r
		<-ctx.Done()
		close(runCancelled)
		return protocol.RunStartResult{}, ctx.Err()
	}
	const queue = 2
	full := make(chan struct{})
	mock.specDescribe = func(ctx context.Context, _ protocol.SpecDescribeParams) (protocol.SpecDescribeResult, error) {
		for i := 1; ctx.Err() == nil; i++ {
			if err := mock.front.Emit(protocol.LogLineEvent{Stream: protocol.StreamScript, Line: "output of a script"}); err != nil {
				return protocol.SpecDescribeResult{}, err
			}
			if i == queue+1 {
				close(full) // one event is with the writer, the queue holds the rest
			}
		}
		return protocol.SpecDescribeResult{}, ctx.Err()
	}
	timers := &manualTimers{} // no Write is ever given up in this test
	c := connect(t, backend, func(o *Options) {
		o.MaxInFlight = 2
		o.queuedMessages = queue
		o.afterFunc = timers.afterFunc
	})
	c.open(true)
	c.call(1, protocol.MethodRunStart, protocol.RunStartParams{PlanHash: "sha256:plan"})
	prompt := c.next()
	if prompt.Method != protocol.PromptConfirm {
		t.Fatalf("want prompt.confirm, got %+v", prompt)
	}

	c.stall() // the front end stops reading, and keeps writing
	c.call(2, protocol.MethodSpecDescribe, protocol.SpecDescribeParams{})
	wait(t, full, "the output queue to fill")
	// Two requests are in flight, which is the limit: this one is refused by
	// the reading goroutine, while there is no room in the queue.
	c.call(3, protocol.MethodSpecGet, protocol.SpecGetParams{})
	// The engine reads on. The person's answer reaches the code that asked...
	c.write(`{"jsonrpc":"2.0","id":` + string(prompt.ID) + `,"result":{"approved":true,"planHash":"sha256:plan"}}`)
	if r := wait(t, answered, "the answer to the prompt to be read"); !r.Approved {
		t.Errorf("got %+v", r)
	}
	// ...and so does a cancellation.
	c.call(4, protocol.MethodCancel, protocol.CancelParams{RequestID: "1"})
	wait(t, runCancelled, "the cancellation to be read")
	c.call(5, protocol.MethodCancel, protocol.CancelParams{RequestID: "2"})
	c.call(6, "spec.nope", struct{}{})

	// When the front end reads again, nothing is missing.
	c.resume()
	want := map[string]protocol.ErrorCode{"1": protocol.CodeCancelled, "2": protocol.CodeCancelled, "3": protocol.CodeBusy, "4": 0, "5": 0, "6": protocol.CodeMethodNotFound}
	for len(want) != 0 {
		m := c.next()
		if m.IsNotification() {
			continue
		}
		code, expected := want[string(m.ID)]
		if !expected {
			t.Fatalf("an answer nobody is waiting for: %+v", m)
		}
		delete(want, string(m.ID))
		var got protocol.ErrorCode
		if m.Error != nil {
			got = m.Error.Code
		}
		if got != code {
			t.Errorf("request %s was answered with code %d, want %d", m.ID, got, code)
		}
	}
}

// The reader's answers have room of their own, and it is bounded. A front end
// that fills it has sent a great many messages without reading one answer:
// the connection fails, with an error that says so, and nothing waits.
func TestConnectionFailsWhenTheFrontEndOnlySendsAndNeverReads(t *testing.T) {
	backend, mock := newMock()
	timers := &manualTimers{} // nothing but the missing room ends this connection
	c := connect(t, backend, func(o *Options) {
		o.readerAnswers = 4
		o.afterFunc = timers.afterFunc
	})
	c.open(false)
	c.stall()
	sent := make(chan int, 1)
	go func() {
		n := 0
		for ; ; n++ {
			if _, err := io.WriteString(c.in, `{"jsonrpc":"2.0","id":1,"method":"spec.nope"}`+"\n"); err != nil {
				break
			}
		}
		sent <- n
	}()
	err := c.served()
	if !errors.Is(err, ErrOutputStalled) || !strings.Contains(err.Error(), "keeps sending: 4 answers to its messages are waiting") {
		t.Errorf("Serve returned %v", err)
	}
	wait(t, mock.closed, "the session to be closed")
	// Four answers have room and perhaps a fifth is with the writer; the
	// next one ends the connection.
	if n := wait(t, sent, "the front end to notice"); n < 5 {
		t.Errorf("the connection failed after %d messages, sooner than its room allows", n)
	}
}

// The two ways into the output: what the reader sends never waits and is
// written first; what the work sends waits for room; and the last line is
// last whichever way the others came.
func TestReaderAnswersNeverWaitAndAreWrittenFirst(t *testing.T) {
	line := func(text string) protocol.Message {
		m, _ := protocol.NewNotification(protocol.EventLogLine, protocol.LogLineEvent{Stream: protocol.StreamEngine, Line: text})
		return m
	}
	sink := &failingWriter{failAt: 1 << 30}
	g := newGate(sink)
	o := newOutput(g, time.Minute, outputLimits{messages: 2, bytes: 1 << 20, answers: 3, answerBytes: 1 << 20}, realAfterFunc)

	g.mu.Lock() // the front end is not reading
	if err := o.send(line("work 1"), nil); err != nil {
		t.Fatal(err)
	}
	wait(t, g.held, "the writer to be held up with the first line")
	for _, text := range []string{"work 2", "work 3"} {
		if err := o.send(line(text), nil); err != nil {
			t.Fatal(err)
		}
	}
	// The queue is full: a fourth line of work waits.
	waiting := make(chan error, 1)
	go func() { waiting <- o.send(line("work 4"), nil) }()
	// The reader's answers do not. These calls return while nothing can be
	// written and the queue has no room.
	for _, text := range []string{"reader 1", "reader 2", "reader 3"} {
		if err := o.sendFirst(line(text)); err != nil {
			t.Fatal(err)
		}
	}
	g.mu.Unlock()
	if err := wait(t, waiting, "the waiting sender"); err != nil {
		t.Fatal(err)
	}
	last := line("last")
	if err := o.finish(&last, time.Minute); err != nil {
		t.Fatal(err)
	}
	if err := o.sendFirst(line("too late")); !errors.Is(err, ErrConnectionClosed) {
		t.Errorf("a finished output took a reader's answer: %v", err)
	}
	var got []string
	for _, written := range sink.lines {
		var m protocol.Message
		var e protocol.LogLineEvent
		if json.Unmarshal([]byte(written), &m) != nil || json.Unmarshal(m.Params, &e) != nil {
			t.Fatalf("not a message: %q", written)
		}
		got = append(got, e.Line)
	}
	want := "work 1, reader 1, reader 2, reader 3, work 2, work 3, work 4, last"
	if strings.Join(got, ", ") != want {
		t.Errorf("written: %s\n   want: %s", strings.Join(got, ", "), want)
	}

	// No room left for the reader is the end of the output, at once.
	g = newGate(&failingWriter{failAt: 1 << 30})
	o = newOutput(g, time.Minute, outputLimits{messages: 2, bytes: 1 << 20, answers: 2, answerBytes: 1 << 20}, realAfterFunc)
	g.mu.Lock()
	defer g.mu.Unlock()
	if err := o.sendFirst(line("reader 1")); err != nil {
		t.Fatal(err)
	}
	wait(t, g.held, "the writer to be held up")
	for _, text := range []string{"reader 2", "reader 3"} {
		if err := o.sendFirst(line(text)); err != nil {
			t.Fatal(err)
		}
	}
	if err := o.sendFirst(line("reader 4")); !errors.Is(err, ErrOutputStalled) {
		t.Errorf("want ErrOutputStalled, got %v", err)
	}
	wait(t, o.failed, "the output to fail")
	if err := o.send(line("work"), nil); !errors.Is(err, ErrOutputStalled) {
		t.Errorf("a failed output took a message: %v", err)
	}
	// The same when it is the bytes that run out.
	o = newOutput(g, time.Minute, outputLimits{messages: 2, bytes: 1 << 20, answers: 100, answerBytes: 300}, realAfterFunc)
	var err error
	for i := 0; i < 100 && err == nil; i++ {
		err = o.sendFirst(line("reader"))
	}
	if !errors.Is(err, ErrOutputStalled) {
		t.Errorf("want ErrOutputStalled, got %v", err)
	}
}

// What the reader answers stays small, whatever text a front end or a backend
// puts into an error.
func TestReaderAnswersAreCutToSize(t *testing.T) {
	backend, mock := newMock()
	opened := false
	backend.open = func(context.Context, Frontend, protocol.ClientInfo) (Session, error) {
		if !opened {
			opened = true
			return nil, errors.New(strings.Repeat("é", 100_000))
		}
		return mock, nil
	}
	c := connect(t, backend)
	c.hello()
	c.call(1, protocol.MethodInitialize, protocol.InitializeParams{Protocol: protocol.Current, Client: protocol.ClientInfo{Name: "scripted-client"}})
	e := c.failure(c.next(), 1, protocol.CodeInternal)
	if len(e.Message) > maxReaderMessage+3 || !strings.HasSuffix(e.Message, "é...") {
		t.Errorf("the message is %d bytes long and ends %q", len(e.Message), e.Message[len(e.Message)-8:])
	}
	c.initialize(false)
}

// A nil return from Serve means that every request it read was answered. Here
// two are not, and the end of the connection is an error whichever way it
// came.
//
// The front end has stopped reading and the output queue is full. Request 1
// is cancelled when the connection ends and returns at once, but its answer
// has no room. Request 2 is in the middle of sending an event, which has no
// room either. The grace for requests runs out with both still there, the
// output is closed to them, and only then does the front end read again: in
// time for everything that was queued, and for the answer to
// engine.shutdown, to be written. The output is whole, and still two
// requests never got their answer.
func TestRequestLeftUnansweredMakesTheEndAnError(t *testing.T) {
	ends := map[string]func(c *client){
		"engine.shutdown":          func(c *client) { c.call("bye", protocol.MethodShutdown, protocol.ShutdownParams{}) },
		"the input ends":           func(c *client) { c.hangUp() },
		"the context is cancelled": func(c *client) { c.cancel() },
	}
	for name, end := range ends {
		t.Run(name, func(t *testing.T) {
			backend, mock := newMock()
			entered := make(chan struct{}, 1)
			mock.specGet = blockUntilCancelled(entered)
			const queue = 2
			full := make(chan struct{})
			shutOut := make(chan struct{})
			mock.specDescribe = func(context.Context, protocol.SpecDescribeParams) (protocol.SpecDescribeResult, error) {
				for i := 1; ; i++ {
					if err := mock.front.Emit(protocol.LogLineEvent{Stream: protocol.StreamScript, Line: "output of a script"}); err != nil {
						// The output takes nothing more: the grace has run
						// out and the connection is closing.
						close(shutOut)
						return protocol.SpecDescribeResult{}, err
					}
					if i == queue+1 {
						close(full) // one event is with the writer, the queue holds the rest
					}
				}
			}
			timers := &manualTimers{} // no Write is given up in this test
			c := connect(t, backend, func(o *Options) {
				o.queuedMessages = queue
				o.ShutdownGrace = 100 * time.Millisecond // the grace under test
				o.afterFunc = timers.afterFunc
			})
			c.open(false)
			c.call(1, protocol.MethodSpecGet, protocol.SpecGetParams{})
			wait(t, entered, "request 1 to start")
			c.stall()
			c.call(2, protocol.MethodSpecDescribe, protocol.SpecDescribeParams{})
			wait(t, full, "the output queue to fill")

			end(c)
			wait(t, shutOut, "the grace for requests to run out")
			c.resume() // the front end reads again

			lines := c.rest()
			err := c.served()
			if !errors.Is(err, ErrRequestsUnanswered) || !strings.Contains(err.Error(), "requests were left without an answer: 2 of them") {
				t.Errorf("Serve returned %v, want ErrRequestsUnanswered for two requests", err)
			}
			if !strings.Contains(c.diag.String(), "2 request(s) were left without an answer") {
				t.Errorf("diagnostics: %q", c.diag.String())
			}
			// What was accepted for sending was written, and nothing else:
			// the three events, and the answer to engine.shutdown as the
			// last line. Requests 1 and 2 have no answer on the wire.
			events := 0
			for i, line := range lines {
				var m protocol.Message
				if err := json.Unmarshal([]byte(line), &m); err != nil {
					t.Fatal(err)
				}
				switch {
				case m.Method == protocol.EventLogLine:
					events++
				case name == "engine.shutdown" && i == len(lines)-1 && string(m.ID) == `"bye"` && m.Error == nil:
				default:
					t.Errorf("line %d was not expected: %s", i+1, line)
				}
			}
			wantLines := queue + 1
			if name == "engine.shutdown" {
				wantLines++
			}
			// The scripted front end reads again as soon as it can, which is
			// within the grace unless this machine stood still for that long.
			// Then the output is cut short and Serve says that too; what it
			// says about the requests, checked above, holds either way.
			if errors.Is(err, ErrOutputStalled) {
				t.Logf("the front end did not get to read within the grace: %v", err)
			} else if events != queue+1 || len(lines) != wantLines {
				t.Errorf("want %d events in %d lines, got %d in %d", queue+1, wantLines, events, len(lines))
			}
			wait(t, mock.closed, "the session to be closed")
		})
	}
}
