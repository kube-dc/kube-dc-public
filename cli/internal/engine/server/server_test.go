package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"reflect"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/shalb/kube-dc/cli/internal/engine/protocol"
)

// blockUntilCancelled is a spec.get that reports it has started and then
// waits for its context.
func blockUntilCancelled(entered chan<- struct{}) func(context.Context, protocol.SpecGetParams) (protocol.SpecState, error) {
	return func(ctx context.Context, _ protocol.SpecGetParams) (protocol.SpecState, error) {
		entered <- struct{}{}
		<-ctx.Done()
		return protocol.SpecState{}, ctx.Err()
	}
}

func TestHelloComesFirstAndDescribesTheEngine(t *testing.T) {
	backend, _ := newMock()
	c := connect(t, backend, func(o *Options) {
		o.Capabilities = []protocol.Capability{protocol.CapabilityRunPause}
	})
	// Nothing has been sent to the engine yet.
	hello := c.hello()
	want := protocol.Hello{Protocol: protocol.Current,
		Engine:       protocol.EngineInfo{Version: "v0.0.0-test", Commit: "0000000", OS: "linux", Arch: "amd64", Mode: protocol.ModeDemo, Scenario: "success"},
		Capabilities: []protocol.Capability{protocol.CapabilityRunPause}}
	if !reflect.DeepEqual(hello, want) {
		t.Errorf("got %+v, want %+v", hello, want)
	}
	c.hangUp()
	if err := c.ended(); err != nil {
		t.Errorf("an input that ends before engine.initialize is a clean stop, got %v", err)
	}
}

func TestNewRefusesIncompleteOptions(t *testing.T) {
	backend, _ := newMock()
	good := Options{Engine: protocol.EngineInfo{Version: "v0.0.0-test", Mode: protocol.ModeLive}, Backend: backend}
	srv, err := New(good)
	if err != nil {
		t.Fatal(err)
	}
	if srv.engine.OS == "" || srv.engine.Arch == "" {
		t.Error("OS and Arch default to the running system's")
	}
	for name, edit := range map[string]func(*Options){
		"no backend": func(o *Options) { o.Backend = nil },
		"no version": func(o *Options) { o.Engine.Version = "" },
		"no mode":    func(o *Options) { o.Engine.Mode = "" },
	} {
		o := good
		edit(&o)
		if _, err := New(o); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestVersionMismatchIsRefusedAndCanBeRetried(t *testing.T) {
	backend, mock := newMock()
	opened := 0
	backend.open = func(_ context.Context, front Frontend, _ protocol.ClientInfo) (Session, error) {
		opened++
		mock.front = front
		return mock, nil
	}
	c := connect(t, backend)
	c.hello()
	// The front end of the last development version before 1.0.
	older := protocol.Version{Major: 0, Minor: 4}
	client := protocol.ClientInfo{Name: "scripted-client", Version: "0.0.1"}
	c.call(1, protocol.MethodInitialize, protocol.InitializeParams{Protocol: older, Client: client})
	e := c.failure(c.next(), 1, protocol.CodeVersionMismatch)
	if e.Data == nil || e.Data.Reason != "protocol-version" || !strings.Contains(e.Message, "front end protocol 0.4") ||
		!strings.Contains(e.Message, "engine protocol 1.0") || !strings.Contains(e.Message, "before the stable protocol 1.0") ||
		!strings.Contains(e.Data.NextAction, "Update the front end") {
		t.Errorf("the refusal does not say what to do: %+v %+v", e, e.Data)
	}
	if opened != 0 {
		t.Error("a session was opened for a front end that cannot talk to this engine")
	}
	// The conversation has not started, so nothing else works...
	c.call(2, protocol.MethodSpecGet, protocol.SpecGetParams{})
	c.failure(c.next(), 2, protocol.CodeNotInitialized)
	// ...until the front end comes back with the right version.
	c.call(3, protocol.MethodInitialize, protocol.InitializeParams{Protocol: protocol.Current, Client: client})
	var r protocol.InitializeResult
	c.result(c.next(), 3, &r)
	if r.SessionID != "s-test" || r.Protocol != protocol.Current || r.Capabilities == nil {
		t.Errorf("got %+v", r)
	}
}

func TestEveryMethodBeforeInitializeIsRefused(t *testing.T) {
	backend, _ := newMock()
	c := connect(t, backend, func(o *Options) {
		o.Capabilities = []protocol.Capability{protocol.CapabilityRunPause}
	})
	c.hello()
	id := 0
	for _, m := range protocol.Methods {
		if m.Kind != protocol.KindRequest || m.Name == protocol.MethodInitialize {
			continue
		}
		id++
		c.call(id, m.Name, struct{}{})
		c.failure(c.next(), id, protocol.CodeNotInitialized)
	}
	if id < 20 {
		t.Fatalf("only %d methods were tried", id)
	}
	// engine.shutdown was among them and was refused too: the engine is
	// still serving.
	c.initialize(false)
}

func TestSecondInitializeIsAnError(t *testing.T) {
	backend, _ := newMock()
	opened := 0
	backend.open = func(context.Context, Frontend, protocol.ClientInfo) (Session, error) {
		opened++
		return backend.session, nil
	}
	c := connect(t, backend)
	c.open(false)
	c.call(1, protocol.MethodInitialize, protocol.InitializeParams{Protocol: protocol.Current, Client: protocol.ClientInfo{Name: "again"}})
	c.failure(c.next(), 1, protocol.CodeInvalidRequest)
	if opened != 1 {
		t.Errorf("the backend opened %d sessions for one connection", opened)
	}
}

func TestInitializeFailsWhenTheBackendCannotOpenASession(t *testing.T) {
	backend, mock := newMock()
	attempt := 0
	backend.open = func(context.Context, Frontend, protocol.ClientInfo) (Session, error) {
		attempt++
		switch attempt {
		case 1:
			return nil, errors.New("the session store is not writable")
		case 2:
			return nil, &protocol.Error{Code: protocol.CodeBusy, Message: "another session holds the lock"}
		case 3:
			panic("boom")
		case 4:
			return nil, nil
		case 5:
			return UnsupportedSession{}, nil // no id
		}
		return mock, nil
	}
	c := connect(t, backend)
	c.hello()
	params := protocol.InitializeParams{Protocol: protocol.Current, Client: protocol.ClientInfo{Name: "scripted-client", Version: "0.0.1"}}
	c.call(1, protocol.MethodInitialize, params)
	if e := c.failure(c.next(), 1, protocol.CodeInternal); e.Message != "the session store is not writable" {
		t.Errorf("got %q", e.Message)
	}
	c.call(2, protocol.MethodInitialize, params)
	c.failure(c.next(), 2, protocol.CodeBusy)
	for id := 3; id <= 5; id++ {
		c.call(id, protocol.MethodInitialize, params)
		c.failure(c.next(), id, protocol.CodeInternal)
	}
	c.call(6, protocol.MethodInitialize, params)
	c.result(c.next(), 6, nil)
}

func TestUnknownMethodIsNotFound(t *testing.T) {
	backend, _ := newMock()
	c := connect(t, backend)
	c.hello()
	// Also before engine.initialize: there is nothing to initialize for.
	c.call(1, "spec.nope", struct{}{})
	c.failure(c.next(), 1, protocol.CodeMethodNotFound)
	c.initialize(true)
	// Events and prompts are the engine's to send, not a front end's to call.
	for i, name := range []string{"spec.nope", "fleet.status", protocol.MethodHello, protocol.EventStepStarted, protocol.PromptConfirm, strings.Repeat("x", 500)} {
		c.call(i+2, name, struct{}{})
		e := c.failure(c.next(), i+2, protocol.CodeMethodNotFound)
		if len(e.Message) > 200 {
			t.Errorf("the answer repeats %d bytes of what the front end sent", len(e.Message))
		}
	}
}

func TestInvalidParamsNeverReachTheBackend(t *testing.T) {
	backend, mock := newMock()
	called := 0
	mock.specSet = func(context.Context, protocol.SpecSetParams) (protocol.SpecState, error) {
		called++
		return protocol.SpecState{}, nil
	}
	c := connect(t, backend)
	c.hello()
	c.write(`{"jsonrpc":"2.0","id":"i1","method":"engine.initialize","params":{"protocol":{"major":1,"minor":0},"client":{"name":"scripted-client","version":"0.0.1"}}}`)
	if e := c.failure(c.next(), "i1", protocol.CodeInvalidParams); !strings.Contains(e.Message, "params.client.prompts is required") {
		t.Errorf("a front end must say whether it asks prompts: %q", e.Message)
	}
	c.initialize(false)
	cases := []struct{ method, params, want string }{
		{"spec.set", `{"revision":"one","changes":[]}`, "revision"},
		{"spec.set", `{"changes":[]}`, "params.revision is required"},
		{"spec.set", `{"revision":1}`, "params.changes is required"},
		{"spec.set", `{"revision":1,"changes":null}`, "params.changes must not be null"},
		{"spec.set", `{"revision":1,"changes":{}}`, "params.changes must be an array"},
		{"spec.set", `{"revision":1,"changes":[{"id":"cluster-name"}]}`, "params.changes[0].value is required"},
		{"spec.set", `{"revision":1,"changes":[null]}`, "params.changes[0] must not be null"},
		{"spec.set", ``, "params.revision is required"},
		{"spec.export", `{"format":"yaml"}`, "params.format must be one of env"},
		{"hosts.set", `{"revision":1,"hosts":[{"id":"server-1","sshTarget":"root@server-1.example.test","role":"master"}]}`, "params.hosts[0].role must be one of server, agent"},
		{"engine.cancel", `{}`, "params.requestId is required"},
		{"engine.cancel", `{"requestId":"abc"}`, "JSON text"},
		{"engine.cancel", `{"requestId":""}`, "JSON text"},
		{"engine.cancel", `{"requestId":"{}"}`, "JSON text"},
	}
	for i, tc := range cases {
		line := fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,"method":%q`, i+1, tc.method)
		if tc.params != "" {
			line += `,"params":` + tc.params
		}
		c.write(line + "}")
		if e := c.failure(c.next(), i+1, protocol.CodeInvalidParams); !strings.Contains(e.Message, tc.want) {
			t.Errorf("%s %s: message %q does not name the problem (%s)", tc.method, tc.params, e.Message, tc.want)
		}
	}
	if called != 0 {
		t.Errorf("the backend saw %d requests with invalid params", called)
	}
	// Members the engine does not know are ignored, as the protocol says.
	c.write(`{"jsonrpc":"2.0","id":99,"method":"spec.set","params":{"revision":1,"changes":[],"future":true}}`)
	c.result(c.next(), 99, nil)
	if called != 1 {
		t.Error("a request with an unknown member did not reach the backend")
	}
}

func TestMalformedLineIsAnsweredAndTheConnectionGoesOn(t *testing.T) {
	backend, mock := newMock()
	mock.specGet = func(context.Context, protocol.SpecGetParams) (protocol.SpecState, error) {
		return protocol.SpecState{Revision: 1}, nil
	}
	c := connect(t, backend)
	c.open(false)

	c.write(`{"jsonrpc":"2.0","id":1,"method":"spec.get"`)
	c.failure(c.next(), nil, protocol.CodeParseError)
	c.write(`this is not JSON`)
	c.failure(c.next(), nil, protocol.CodeParseError)
	// JSON, but not a message. The id is repeated when the line is
	// recognisably a request...
	c.write(`{"jsonrpc":"1.0","id":2,"method":"spec.get"}`)
	c.failure(c.next(), 2, protocol.CodeInvalidRequest)
	c.write(`{"jsonrpc":"2.0","id":"three","method":"spec.get","params":[]}`)
	c.failure(c.next(), "three", protocol.CodeInvalidRequest)
	// ...and null when it is not.
	c.write(`[{"jsonrpc":"2.0","id":4,"method":"spec.get"}]`)
	c.failure(c.next(), nil, protocol.CodeInvalidRequest)
	c.write(`{"jsonrpc":"2.0","id":5}`)
	c.failure(c.next(), nil, protocol.CodeInvalidRequest)
	c.write(`{"jsonrpc":"2.0","id":null,"method":"spec.get"}`)
	c.failure(c.next(), nil, protocol.CodeInvalidRequest)
	// Blank lines are not messages and are not answered.
	c.write("")
	c.write("   ")

	c.call(6, protocol.MethodSpecGet, protocol.SpecGetParams{})
	var s protocol.SpecState
	c.result(c.next(), 6, &s)
	if s.Revision != 1 {
		t.Errorf("got %+v", s)
	}
}

func TestOverLongLineEndsTheConnectionWithAnError(t *testing.T) {
	backend, mock := newMock()
	c := connect(t, backend)
	c.open(false)
	go func() {
		// The engine stops reading part way through, so this write fails.
		_, _ = io.WriteString(c.in, `{"jsonrpc":"2.0","id":1,"method":"spec.get","params":{"pad":"`+strings.Repeat("a", protocol.MaxMessageBytes)+`"}}`+"\n")
	}()
	c.failure(c.next(), nil, protocol.CodeInvalidRequest)
	if err := c.ended(); !errors.Is(err, protocol.ErrMessageTooLong) {
		t.Errorf("want ErrMessageTooLong, got %v", err)
	}
	wait(t, mock.closed, "the session to be closed")
}

func TestInputThatEndsInsideAMessageIsAnError(t *testing.T) {
	backend, _ := newMock()
	c := connect(t, backend)
	c.open(false)
	if _, err := io.WriteString(c.in, `{"jsonrpc":"2.0","id":1,"meth`); err != nil {
		t.Fatal(err)
	}
	c.hangUp()
	if err := c.ended(); !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Errorf("want io.ErrUnexpectedEOF, got %v", err)
	}
}

func TestMethodWithoutItsCapabilityIsUnsupported(t *testing.T) {
	paused := 0
	newBackend := func() *mockBackend {
		backend, mock := newMock()
		mock.runPause = func(_ context.Context, p protocol.RunRef) (protocol.RunStatus, error) {
			paused++
			return protocol.RunStatus{RunID: p.RunID, State: protocol.RunPaused}, nil
		}
		return backend
	}

	c := connect(t, newBackend())
	if r := c.open(false); len(r.Capabilities) != 0 {
		t.Fatalf("no capability was configured, got %v", r.Capabilities)
	}
	for i, m := range []string{protocol.MethodRunPause, protocol.MethodRunResume, protocol.MethodSessionList, protocol.MethodSessionAttach} {
		c.call(i+1, m, struct{}{})
		if e := c.failure(c.next(), i+1, protocol.CodeUnsupported); e.Data == nil || e.Data.Reason != "capability-missing" {
			t.Errorf("%s: %+v", m, e)
		}
	}
	if paused != 0 {
		t.Error("a gated method reached the backend")
	}

	// With the capability the same call goes through; the other one is still
	// refused.
	c = connect(t, newBackend(), func(o *Options) { o.Capabilities = []protocol.Capability{protocol.CapabilityRunPause} })
	if r := c.open(false); len(r.Capabilities) != 1 || r.Capabilities[0] != protocol.CapabilityRunPause {
		t.Fatalf("got %v", r.Capabilities)
	}
	c.call(1, protocol.MethodRunPause, protocol.RunRef{RunID: "r-1"})
	var status protocol.RunStatus
	c.result(c.next(), 1, &status)
	if paused != 1 || status.State != protocol.RunPaused {
		t.Errorf("run.pause did not reach the backend: %+v", status)
	}
	c.call(2, protocol.MethodSessionList, protocol.SessionListParams{})
	c.failure(c.next(), 2, protocol.CodeUnsupported)
}

// runStartAsking is a run.start that asks one prompt and reports what came of
// it.
func runStartAsking(mock *mockSession, ask func(ctx context.Context) error) {
	mock.runStart = func(ctx context.Context, _ protocol.RunStartParams) (protocol.RunStartResult, error) {
		if err := ask(ctx); err != nil {
			return protocol.RunStartResult{}, err
		}
		return protocol.RunStartResult{RunID: "r-1", SessionID: "s-test"}, nil
	}
}

func TestPromptIsRefusedWithoutSendingWhenTheFrontEndAsksNoOne(t *testing.T) {
	backend, mock := newMock()
	runStartAsking(mock, func(ctx context.Context) error {
		_, err := mock.front.PromptConfirm(ctx, protocol.ConfirmPromptParams{PlanHash: "sha256:plan", Title: "Install cluster demo"})
		return err
	})
	c := connect(t, backend)
	c.open(false) // an adapter that serves an agent
	c.call(1, protocol.MethodRunStart, protocol.RunStartParams{PlanHash: "sha256:plan"})
	// The next message is the refusal itself: no prompt was written.
	e := c.failure(c.next(), 1, protocol.CodeRefused)
	if e.Data == nil || e.Data.Reason != "no-person-to-ask" || e.Data.NextAction == "" {
		t.Errorf("the refusal does not say why: %+v", e)
	}
}

func TestPromptAnsweredWithAnErrorReachesTheHandler(t *testing.T) {
	backend, mock := newMock()
	got := make(chan error, 1)
	runStartAsking(mock, func(ctx context.Context) error {
		_, err := mock.front.PromptHostKey(ctx, protocol.HostKeyPromptParams{HostID: "server-1", SSHTarget: "root@server-1.example.test",
			Key: protocol.HostKey{Address: "server-1.example.test:22", Algorithm: "ssh-ed25519", FingerprintSHA256: "SHA256:example"}})
		got <- err
		return err
	})
	c := connect(t, backend)
	c.open(true)
	c.call(1, protocol.MethodRunStart, protocol.RunStartParams{PlanHash: "sha256:plan"})
	prompt := c.next()
	if prompt.Method != protocol.PromptHostKey || !prompt.IsRequest() {
		t.Fatalf("want prompt.hostKey, got %+v", prompt)
	}
	c.write(`{"jsonrpc":"2.0","id":` + string(prompt.ID) + `,"error":{"code":1009,"message":"the person closed the window","data":{"reason":"dismissed"}}}`)
	var pe *protocol.Error
	if err := wait(t, got, "the prompt to return"); !errors.As(err, &pe) || pe.Code != protocol.CodeRefused || pe.Message != "the person closed the window" || pe.Data.Reason != "dismissed" {
		t.Errorf("the handler got %v", err)
	}
	// The handler returned the error as it was, so the request fails with it.
	if e := c.failure(c.next(), 1, protocol.CodeRefused); e.Message != "the person closed the window" {
		t.Errorf("got %+v", e)
	}
}

func TestPromptAnswerThatCannotBeReadIsNeverAnApproval(t *testing.T) {
	const secret = "hunter2-example-value"
	for name, answer := range map[string]string{
		"a required member is missing": `{"value":"` + secret + `"}`,
		"a member has the wrong type":  `{"provided":"yes","value":"` + secret + `"}`,
		"the result is null":           `null`,
		"the result is not an object":  `"` + secret + `"`,
	} {
		t.Run(name, func(t *testing.T) {
			backend, mock := newMock()
			got := make(chan protocol.SecretPromptResult, 1)
			runStartAsking(mock, func(ctx context.Context) error {
				r, err := mock.front.PromptSecret(ctx, protocol.SecretPromptParams{Purpose: "git-token", Label: "Git token"})
				got <- r
				return err
			})
			c := connect(t, backend)
			c.open(true)
			c.call(1, protocol.MethodRunStart, protocol.RunStartParams{PlanHash: "sha256:plan"})
			prompt := c.next()
			c.write(`{"jsonrpc":"2.0","id":` + string(prompt.ID) + `,"result":` + answer + `}`)
			e := c.failure(c.next(), 1, protocol.CodeRefused)
			if e.Data == nil || e.Data.Reason != "prompt-answer-invalid" {
				t.Errorf("got %+v", e)
			}
			if r := <-got; r != (protocol.SecretPromptResult{}) {
				t.Errorf("the handler was given part of an answer that could not be read: %+v", r)
			}
			// Neither the answer to the request nor the diagnostics repeat
			// what the front end sent.
			if strings.Contains(c.transcript[len(c.transcript)-1], secret) || strings.Contains(c.diag.String(), secret) {
				t.Error("the unreadable answer was repeated")
			}
		})
	}
}

func TestPendingPromptUnblocksWhenTheConnectionDrops(t *testing.T) {
	backend, mock := newMock()
	got := make(chan error, 1)
	runStartAsking(mock, func(context.Context) error {
		// A context of its own: only the end of the connection can end the
		// wait, as for a run that outlives the request that started it.
		_, err := mock.front.PromptShowOnce(context.Background(), protocol.ShowOncePromptParams{Purpose: "openbao-unseal-shares", Title: "Unseal shares",
			Items: []protocol.ShowOnceItem{{Label: "Unseal share 1 of 1", Value: "example-share"}}})
		got <- err
		return err
	})
	c := connect(t, backend)
	c.open(true)
	c.call(1, protocol.MethodRunStart, protocol.RunStartParams{PlanHash: "sha256:plan"})
	if m := c.next(); m.Method != protocol.PromptShowOnce {
		t.Fatalf("want prompt.showOnce, got %+v", m)
	}
	c.hangUp()
	if err := wait(t, got, "the prompt to return"); !errors.Is(err, ErrConnectionClosed) {
		t.Errorf("the handler got %v, want ErrConnectionClosed", err)
	}
	// The request is still answered, for a front end that only closed its
	// side and keeps reading.
	c.failure(c.next(), 1, protocol.CodeCancelled)
	if err := c.ended(); err != nil {
		t.Errorf("Serve: %v", err)
	}
	// From now on the front end cannot be reached at all.
	if _, err := mock.front.PromptConfirm(context.Background(), protocol.ConfirmPromptParams{}); !errors.Is(err, ErrConnectionClosed) {
		t.Errorf("a prompt after the connection ended returned %v", err)
	}
	if err := mock.front.Emit(protocol.StepStartedEvent{ID: "prepare"}); !errors.Is(err, ErrConnectionClosed) {
		t.Errorf("an event after the connection ended returned %v", err)
	}
}

func TestCancelStopsAnInFlightRequest(t *testing.T) {
	backend, mock := newMock()
	entered := make(chan struct{}, 4)
	mock.specGet = blockUntilCancelled(entered)
	c := connect(t, backend)
	c.open(false)

	for _, id := range []any{7, "abc"} {
		c.call(id, protocol.MethodSpecGet, protocol.SpecGetParams{})
		wait(t, entered, "the request to start")
		text, _ := json.Marshal(id)
		c.call("cancel", protocol.MethodCancel, protocol.CancelParams{RequestID: string(text)})
		// Two answers, in either order: the cancel's own, and "cancelled" for
		// the request it stopped.
		seen := map[string]protocol.Message{}
		for range 2 {
			m := c.next()
			seen[string(m.ID)] = m
		}
		c.result(seen[`"cancel"`], "cancel", nil)
		c.failure(seen[string(text)], id, protocol.CodeCancelled)
	}

	// Cancelling a request that was answered, or one that never existed,
	// succeeds and does nothing.
	for i, target := range []string{`7`, `"abc"`, `12345`, `"never-sent"`} {
		c.call(100+i, protocol.MethodCancel, protocol.CancelParams{RequestID: target})
		c.result(c.next(), 100+i, nil)
	}
	// A cancelled id is free to be used again.
	c.call(7, protocol.MethodSpecDescribe, protocol.SpecDescribeParams{})
	c.failure(c.next(), 7, protocol.CodeUnsupported)
}

func TestCancelStopsARequestThatWaitsForAPrompt(t *testing.T) {
	backend, mock := newMock()
	runStartAsking(mock, func(ctx context.Context) error {
		_, err := mock.front.PromptConfirm(ctx, protocol.ConfirmPromptParams{PlanHash: "sha256:plan", Title: "Install cluster demo"})
		return err
	})
	c := connect(t, backend)
	c.open(true)
	c.call(1, protocol.MethodRunStart, protocol.RunStartParams{PlanHash: "sha256:plan"})
	prompt := c.next()
	c.call(2, protocol.MethodCancel, protocol.CancelParams{RequestID: "1"})
	// In this order: the cancel's own answer, queued before the request is
	// stopped; the prompt withdrawn; the request's cancelled answer.
	c.result(c.next(), 2, nil)
	var withdrawn protocol.PromptWithdrawnEvent
	c.event(c.next(), protocol.EventPromptWithdrawn, &withdrawn)
	if withdrawn.PromptID != "p1" || string(prompt.ID) != `"p1"` {
		t.Fatalf("withdrew %+v, the prompt was %s", withdrawn, prompt.ID)
	}
	c.failure(c.next(), 1, protocol.CodeCancelled)

	// The person answers a prompt nobody waits for any more. The answer is
	// dropped with a diagnostic and approves nothing.
	c.write(`{"jsonrpc":"2.0","id":` + string(prompt.ID) + `,"result":{"approved":true,"planHash":"sha256:plan"}}`)
	// So is a response the engine never asked for.
	c.write(`{"jsonrpc":"2.0","id":41,"result":{}}`)
	c.call(3, protocol.MethodSpecGet, protocol.SpecGetParams{})
	c.failure(c.next(), 3, protocol.CodeUnsupported)
	// Lines are handled in order, so both diagnostics are written by now.
	diag := c.diag.String()
	if !strings.Contains(diag, `ignored a response with id "p1"`) || !strings.Contains(diag, "ignored a response with id 41") {
		t.Errorf("diagnostics: %q", diag)
	}
}

func TestSlowRequestDoesNotBlockAFastOne(t *testing.T) {
	backend, mock := newMock()
	entered := make(chan struct{}, 1)
	release := make(chan struct{})
	mock.specGet = func(context.Context, protocol.SpecGetParams) (protocol.SpecState, error) {
		entered <- struct{}{}
		<-release
		return protocol.SpecState{Revision: 3}, nil
	}
	mock.specDescribe = func(context.Context, protocol.SpecDescribeParams) (protocol.SpecDescribeResult, error) {
		return protocol.SpecDescribeResult{}, nil
	}
	c := connect(t, backend)
	c.open(false)
	c.call("slow", protocol.MethodSpecGet, protocol.SpecGetParams{})
	wait(t, entered, "the slow request to start")
	// The slow request holds its goroutine. These are answered regardless.
	c.call("fast-1", protocol.MethodSpecDescribe, protocol.SpecDescribeParams{})
	c.result(c.next(), "fast-1", nil)
	c.call("fast-2", protocol.MethodSpecDescribe, protocol.SpecDescribeParams{})
	c.result(c.next(), "fast-2", nil)

	// An id cannot be used twice at once: which request would engine.cancel
	// mean, and which answer would be whose?
	c.call("slow", protocol.MethodSpecDescribe, protocol.SpecDescribeParams{})
	c.failure(c.next(), "slow", protocol.CodeInvalidRequest)

	close(release)
	var s protocol.SpecState
	c.result(c.next(), "slow", &s)
	if s.Revision != 3 {
		t.Errorf("got %+v", s)
	}
}

func TestHandlerPanicIsAnInternalErrorAndTheEngineKeepsServing(t *testing.T) {
	backend, mock := newMock()
	mock.specGet = func(context.Context, protocol.SpecGetParams) (protocol.SpecState, error) {
		var fields []protocol.FieldState
		_ = fields[3] // index out of range
		return protocol.SpecState{}, nil
	}
	mock.specDescribe = func(context.Context, protocol.SpecDescribeParams) (protocol.SpecDescribeResult, error) {
		panic("the form is on fire")
	}
	c := connect(t, backend)
	c.open(false)
	c.call(1, protocol.MethodSpecGet, protocol.SpecGetParams{})
	e := c.failure(c.next(), 1, protocol.CodeInternal)
	if strings.Contains(e.Message, "index out of range") || strings.Contains(e.Message, "goroutine") {
		t.Errorf("the panic leaked to the front end: %q", e.Message)
	}
	c.call(2, protocol.MethodSpecDescribe, protocol.SpecDescribeParams{})
	if e := c.failure(c.next(), 2, protocol.CodeInternal); strings.Contains(e.Message, "on fire") {
		t.Errorf("the panic leaked to the front end: %q", e.Message)
	}
	// The diagnostics say where it happened, with a stack, and what kind of
	// value was thrown, but never the value: it may hold a secret.
	diag := c.diag.String()
	for _, want := range []string{"panic while handling spec.get: a value of type runtime.boundsError", "panic while handling spec.describe: a value of type string", "server_test.go"} {
		if !strings.Contains(diag, want) {
			t.Errorf("diagnostics lack %q", want)
		}
	}
	for _, never := range []string{"index out of range", "on fire"} {
		if strings.Contains(diag, never) {
			t.Errorf("diagnostics repeat the value of a panic: %q", never)
		}
	}
	// And the engine is still there.
	c.call(3, protocol.MethodPlanPreview, protocol.PlanPreviewParams{})
	c.failure(c.next(), 3, protocol.CodeUnsupported)
}

func TestBackendErrorsBecomeProtocolErrors(t *testing.T) {
	backend, mock := newMock()
	var next error
	mock.specGet = func(context.Context, protocol.SpecGetParams) (protocol.SpecState, error) {
		return protocol.SpecState{}, next
	}
	c := connect(t, backend)
	c.open(false)

	stale := &protocol.Error{Code: protocol.CodeStale, Message: "the draft changed", Data: &protocol.ErrorData{Reason: "revision", Field: "cluster-name"}}
	var nilError *protocol.Error
	cases := []struct {
		name    string
		err     error
		code    protocol.ErrorCode
		message string
	}{
		{"a protocol error goes out as it is", stale, protocol.CodeStale, "the draft changed"},
		{"also when it is wrapped", fmt.Errorf("spec: %w", stale), protocol.CodeStale, "the draft changed"},
		{"any other error is internal, with its text and nothing more", fmt.Errorf("read draft: %w", io.ErrUnexpectedEOF), protocol.CodeInternal, "read draft: unexpected EOF"},
		{"a cancelled context is cancelled, whoever cancelled it", fmt.Errorf("wait: %w", context.Canceled), protocol.CodeCancelled, "spec.get was cancelled"},
		{"a deadline of the backend's own is its own failure", context.DeadlineExceeded, protocol.CodeInternal, "context deadline exceeded"},
		{"an error without a code is internal", &protocol.Error{Message: "something"}, protocol.CodeInternal, "something"},
		{"an error without a message gets one", &protocol.Error{Code: protocol.CodeBusy}, protocol.CodeBusy, "spec.get failed"},
		{"an error with no text gets one", errors.New(""), protocol.CodeInternal, "spec.get failed"},
		{"a nil *protocol.Error returned as an error does not take the engine down", nilError, protocol.CodeInternal, "the engine failed while handling spec.get"},
	}
	for i, tc := range cases {
		next = tc.err
		c.call(i+1, protocol.MethodSpecGet, protocol.SpecGetParams{})
		e := c.failure(c.next(), i+1, tc.code)
		if e.Message != tc.message {
			t.Errorf("%s: message %q, want %q", tc.name, e.Message, tc.message)
		}
		if tc.err == stale && (e.Data == nil || *e.Data != *stale.Data) {
			t.Errorf("%s: the error's data was lost: %+v", tc.name, e.Data)
		}
	}
}

func TestInputClosedMidSessionCancelsInFlightWorkAndReturnsNil(t *testing.T) {
	backend, mock := newMock()
	entered := make(chan struct{}, 2)
	var returned atomic.Int32
	mock.specGet = func(ctx context.Context, p protocol.SpecGetParams) (protocol.SpecState, error) {
		defer returned.Add(1)
		return blockUntilCancelled(entered)(ctx, p)
	}
	c := connect(t, backend)
	c.open(false)
	c.call(1, protocol.MethodSpecGet, protocol.SpecGetParams{})
	c.call(2, protocol.MethodSpecGet, protocol.SpecGetParams{})
	wait(t, entered, "the first request to start")
	wait(t, entered, "the second request to start")

	c.hangUp()
	// The requests are answered, for a front end that still reads.
	for range 2 {
		m := c.next()
		if m.Error == nil || m.Error.Code != protocol.CodeCancelled {
			t.Errorf("want cancelled, got %+v", m)
		}
	}
	if err := c.ended(); err != nil {
		t.Errorf("a closed input is a clean stop, got %v", err)
	}
	// The session is closed after its handlers have returned, not before.
	wait(t, mock.closed, "the session to be closed")
	if returned.Load() != 2 {
		t.Errorf("%d of 2 handlers had returned when Serve did", returned.Load())
	}
}

func TestShutdownAnswersLastAfterCancellingWhatIsInFlight(t *testing.T) {
	backend, mock := newMock()
	entered := make(chan struct{}, 1)
	mock.specGet = blockUntilCancelled(entered)
	c := connect(t, backend)
	c.open(false)
	c.call(1, protocol.MethodSpecGet, protocol.SpecGetParams{})
	wait(t, entered, "the request to start")
	c.call(2, protocol.MethodShutdown, protocol.ShutdownParams{})
	// Lines after engine.shutdown are not read.
	go func() { _, _ = io.WriteString(c.in, `{"jsonrpc":"2.0","id":3,"method":"spec.get"}`+"\n") }()

	c.failure(c.next(), 1, protocol.CodeCancelled)
	c.result(c.next(), 2, nil)
	if err := c.ended(); err != nil {
		t.Errorf("Serve after engine.shutdown: %v", err)
	}
	wait(t, mock.closed, "the session to be closed")
}

func TestRequestThatIgnoresCancellationDoesNotHoldTheEngine(t *testing.T) {
	backend, mock := newMock()
	entered := make(chan struct{}, 1)
	release := make(chan struct{})
	defer close(release)
	mock.specGet = func(context.Context, protocol.SpecGetParams) (protocol.SpecState, error) {
		entered <- struct{}{}
		<-release // never looks at its context
		return protocol.SpecState{}, nil
	}
	c := connect(t, backend, func(o *Options) { o.ShutdownGrace = 10 * time.Millisecond })
	c.open(false)
	c.call(1, protocol.MethodSpecGet, protocol.SpecGetParams{})
	wait(t, entered, "the request to start")
	c.call(2, protocol.MethodShutdown, protocol.ShutdownParams{})
	// The engine ends, and says goodbye, but not cleanly: request 1 never
	// got its answer.
	c.result(c.next(), 2, nil)
	if err := c.ended(); !errors.Is(err, ErrRequestsUnanswered) || !strings.Contains(err.Error(), "requests were left without an answer: 1 of them") {
		t.Errorf("Serve returned %v, want ErrRequestsUnanswered for one request", err)
	}
	if !strings.Contains(c.diag.String(), "1 request(s) did not finish within 10ms of being cancelled") {
		t.Errorf("diagnostics: %q", c.diag.String())
	}
}

func TestNotificationFromTheFrontEndIsIgnored(t *testing.T) {
	backend, _ := newMock()
	c := connect(t, backend)
	c.open(false)
	c.write(`{"jsonrpc":"2.0","method":"step.started","params":{"id":"prepare"}}`)
	c.call(1, protocol.MethodSpecGet, protocol.SpecGetParams{})
	c.failure(c.next(), 1, protocol.CodeUnsupported)
	if !strings.Contains(c.diag.String(), `ignored notification "step.started"`) {
		t.Errorf("diagnostics: %q", c.diag.String())
	}
}

func TestOnlyProtocolEventsCanBeEmittedAndNumbersHaveNoGaps(t *testing.T) {
	backend, mock := newMock()
	problems := make(chan string, 8)
	mock.specGet = func(context.Context, protocol.SpecGetParams) (protocol.SpecState, error) {
		emit := mock.front.Emit
		if err := emit(protocol.StepStartedEvent{EventHeader: protocol.EventHeader{Seq: 99, At: time.Unix(1, 0)}, ID: "one"}); err != nil {
			problems <- err.Error()
		}
		// None of these is an event; none uses up a number.
		var none *protocol.StepDoneEvent
		for _, bad := range []any{nil, none, protocol.SpecState{}, protocol.Hello{}, "step.started", protocol.EventHeader{}} {
			if err := emit(bad); err == nil {
				problems <- fmt.Sprintf("%T was emitted", bad)
			}
		}
		// A log line too long to send is refused and uses up no number
		// either.
		if err := emit(protocol.LogLineEvent{Stream: protocol.StreamEngine, Line: strings.Repeat("a", protocol.MaxMessageBytes)}); err == nil {
			problems <- "an event over the size limit was emitted"
		}
		if err := emit(&protocol.StepDoneEvent{ID: "one"}); err != nil {
			problems <- err.Error()
		}
		return protocol.SpecState{}, nil
	}
	c := connect(t, backend)
	c.open(false)
	c.call(1, protocol.MethodSpecGet, protocol.SpecGetParams{})
	var first protocol.StepStartedEvent
	c.event(c.next(), protocol.EventStepStarted, &first)
	if first.Seq != 1 || first.At.Unix() == 1 {
		t.Errorf("the server stamps seq and at itself, got %+v", first.EventHeader)
	}
	var second protocol.StepDoneEvent
	c.event(c.next(), protocol.EventStepDone, &second)
	if second.Seq != 2 {
		t.Errorf("want seq 2, got %d", second.Seq)
	}
	c.result(c.next(), 1, nil)
	close(problems)
	for p := range problems {
		t.Error(p)
	}
}

func TestEventsFromManyGoroutinesAreNumberedInTheOrderTheyAreWritten(t *testing.T) {
	backend, mock := newMock()
	const emitters, each = 8, 40
	mock.specGet = func(context.Context, protocol.SpecGetParams) (protocol.SpecState, error) {
		var wg sync.WaitGroup
		for g := range emitters {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for i := range each {
					_ = mock.front.Emit(protocol.LogLineEvent{Stream: protocol.StreamScript, Line: fmt.Sprintf("writer %d line %d", g, i)})
				}
			}()
		}
		wg.Wait()
		return protocol.SpecState{}, nil
	}
	mock.specDescribe = func(context.Context, protocol.SpecDescribeParams) (protocol.SpecDescribeResult, error) {
		return protocol.SpecDescribeResult{}, nil
	}
	c := connect(t, backend)
	c.open(false)
	c.call("events", protocol.MethodSpecGet, protocol.SpecGetParams{})
	// Answers to other requests are written while the events flow.
	const others = 20
	for i := range others {
		c.call(i, protocol.MethodSpecDescribe, protocol.SpecDescribeParams{})
	}
	var seq int64
	responses := 0
	for responses < others+1 {
		m := c.next() // every line is checked to be one whole message
		if m.IsResponse() {
			responses++
			if string(m.ID) == `"events"` && seq != emitters*each {
				t.Errorf("the answer came after %d of %d events", seq, emitters*each)
			}
			continue
		}
		var e protocol.LogLineEvent
		c.event(m, protocol.EventLogLine, &e)
		seq++
		if e.Seq != seq {
			t.Fatalf("event %d on the wire has seq %d", seq, e.Seq)
		}
	}
}

func TestOnlyProtocolMessagesReachTheOutput(t *testing.T) {
	backend, mock := newMock()
	var log io.Writer
	mock.specGet = func(context.Context, protocol.SpecGetParams) (protocol.SpecState, error) {
		// A backend narrates on the diagnostics stream, with text that would
		// break the protocol's framing if it went to the output.
		fmt.Fprintln(log, "backend: reading the draft\n{\"jsonrpc\":\"2.0\",\"id\":1,\"result\":{}}")
		_ = mock.front.Emit(protocol.LogLineEvent{Stream: protocol.StreamScript, Line: "two\nlines and a   separator"})
		panic("and then it fails")
	}
	c := connect(t, backend, func(o *Options) { log = o.Log })
	c.open(true)
	c.write(`not a message`)                         // a diagnostic about an unreadable line
	c.write(`{"jsonrpc":"2.0","id":8,"result":{}}`)  // a diagnostic about a stray response
	c.write(`{"jsonrpc":"2.0","method":"log.line"}`) // a diagnostic about a notification
	c.call(1, protocol.MethodSpecGet, protocol.SpecGetParams{})
	c.call(2, protocol.MethodShutdown, protocol.ShutdownParams{})
	// client.line checks every line: exactly one valid message, nothing else.
	c.failure(c.next(), nil, protocol.CodeParseError)
	var e protocol.LogLineEvent
	c.event(c.next(), protocol.EventLogLine, &e)
	if e.Line != "two\nlines and a   separator" {
		t.Errorf("the log line did not survive: %q", e.Line)
	}
	c.failure(c.next(), 1, protocol.CodeInternal)
	c.result(c.next(), 2, nil)
	if err := c.ended(); err != nil {
		t.Fatal(err)
	}
	diag := c.diag.String()
	for _, want := range []string{"backend: reading the draft", "unreadable line", "ignored a response", "ignored notification", "panic while handling spec.get"} {
		if !strings.Contains(diag, want) {
			t.Errorf("diagnostics lack %q", want)
		}
	}
	for _, line := range strings.Split(strings.TrimSuffix(diag, "\n"), "\n") {
		if strings.HasPrefix(line, "engine: ") && strings.Contains(line, "jsonrpc") {
			t.Errorf("a diagnostic repeats a message: %s", line)
		}
	}
}

// failingWriter accepts a number of writes and then fails.
type failingWriter struct {
	mu     sync.Mutex
	writes int
	failAt int
	lines  []string
}

func (w *failingWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.writes++
	if w.writes >= w.failAt {
		return 0, io.ErrClosedPipe
	}
	w.lines = append(w.lines, string(p))
	return len(p), nil
}

func TestFailedOutputEndsTheConnection(t *testing.T) {
	backend, mock := newMock()
	srv, err := New(Options{Engine: protocol.EngineInfo{Version: "v0.0.0-test", Mode: protocol.ModeDemo}, Backend: backend, Log: io.Discard})
	if err != nil {
		t.Fatal(err)
	}

	// The hello cannot be written: there is no connection to serve.
	if err := srv.Serve(context.Background(), strings.NewReader(""), &failingWriter{failAt: 1}); !errors.Is(err, io.ErrClosedPipe) {
		t.Errorf("want the write error, got %v", err)
	}

	// The output fails later, while the input stays open and silent. Serve
	// returns all the same.
	inR, inW := io.Pipe()
	defer inW.Close()
	out := &failingWriter{failAt: 3}
	done := make(chan error, 1)
	go func() { done <- srv.Serve(context.Background(), inR, out) }()
	init, _ := protocol.NewRequest(1, protocol.MethodInitialize, protocol.InitializeParams{Protocol: protocol.Current, Client: protocol.ClientInfo{Name: "scripted-client"}})
	get, _ := protocol.NewRequest(2, protocol.MethodSpecGet, protocol.SpecGetParams{})
	enc := protocol.NewEncoder(inW)
	if err := enc.Encode(init); err != nil {
		t.Fatal(err)
	}
	if err := enc.Encode(get); err != nil {
		t.Fatal(err)
	}
	if err := wait(t, done, "Serve to return"); !errors.Is(err, io.ErrClosedPipe) {
		t.Errorf("want the write error, got %v", err)
	}
	wait(t, mock.closed, "the session to be closed")
	if len(out.lines) != 2 {
		t.Errorf("want hello and the initialize result, got %q", out.lines)
	}
}

func TestCancelledContextEndsTheConnection(t *testing.T) {
	backend, mock := newMock()
	entered := make(chan struct{}, 1)
	mock.specGet = blockUntilCancelled(entered)
	srv, err := New(Options{Engine: protocol.EngineInfo{Version: "v0.0.0-test", Mode: protocol.ModeDemo}, Backend: backend})
	if err != nil {
		t.Fatal(err)
	}
	inR, inW := io.Pipe()
	defer inW.Close()
	out := &failingWriter{failAt: 100}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- srv.Serve(ctx, inR, out) }()
	init, _ := protocol.NewRequest(1, protocol.MethodInitialize, protocol.InitializeParams{Protocol: protocol.Current, Client: protocol.ClientInfo{Name: "scripted-client"}})
	get, _ := protocol.NewRequest(2, protocol.MethodSpecGet, protocol.SpecGetParams{})
	enc := protocol.NewEncoder(inW)
	if err := enc.Encode(init); err != nil {
		t.Fatal(err)
	}
	if err := enc.Encode(get); err != nil {
		t.Fatal(err)
	}
	wait(t, entered, "the request to start")
	cancel() // what a signal does in the command
	if err := wait(t, done, "Serve to return"); !errors.Is(err, context.Canceled) {
		t.Errorf("want context.Canceled, got %v", err)
	}
	wait(t, mock.closed, "the session to be closed")
	out.mu.Lock()
	defer out.mu.Unlock()
	if n := len(out.lines); n != 3 || !strings.Contains(out.lines[2], `"code":1007`) {
		t.Errorf("want hello, the initialize result and a cancelled answer, got %q", out.lines)
	}
}

func TestNothingFromTheSessionPrecedesTheInitializeAnswer(t *testing.T) {
	backend, mock := newMock()
	early := make(chan error, 2)
	sent := make(chan struct{})
	backend.open = func(ctx context.Context, front Frontend, _ protocol.ClientInfo) (Session, error) {
		// Inside Open the front end cannot be reached yet.
		early <- front.Emit(protocol.StepStartedEvent{ID: "too-early"})
		_, err := front.PromptConfirm(ctx, protocol.ConfirmPromptParams{PlanHash: "sha256:plan"})
		early <- err
		// A session that starts talking the moment it can.
		go func() {
			defer close(sent)
			for front.Emit(protocol.StepStartedEvent{ID: "eager"}) != nil {
				if ctx.Err() != nil {
					return
				}
				runtime.Gosched()
			}
		}()
		return mock, nil
	}
	c := connect(t, backend)
	c.hello()
	c.call(1, protocol.MethodInitialize, protocol.InitializeParams{Protocol: protocol.Current, Client: protocol.ClientInfo{Name: "scripted-client", Prompts: true}})
	c.result(c.next(), 1, nil)
	var e protocol.StepStartedEvent
	c.event(c.next(), protocol.EventStepStarted, &e)
	if e.ID != "eager" || e.Seq != 1 {
		t.Errorf("got %+v", e)
	}
	wait(t, sent, "the eager session")
	for range 2 {
		if err := <-early; err == nil || errors.Is(err, ErrConnectionClosed) {
			t.Errorf("the front end was reachable from Open: %v", err)
		}
	}
}

// DT2.10: the handshake follows the compatibility rule of 1.0. The majors
// must match, and the engine may be at most one minor older than the front
// end; a 0.x front end, from before 1.0, is refused and told what to update.
func TestHandshakeFollowsTheCompatibilityRule(t *testing.T) {
	if protocol.Current != (protocol.Version{Major: 1, Minor: 0}) {
		t.Fatalf("the cases below are for 1.0; the engine speaks %s", protocol.Current)
	}
	for _, tc := range []struct {
		front protocol.Version
		ok    bool
		next  string
	}{
		{protocol.Version{Major: 0, Minor: 4}, false, "Update the front end to one that speaks protocol 1.x"},
		{protocol.Version{Major: 0, Minor: 1}, false, "Update the front end to one that speaks protocol 1.x"},
		{protocol.Version{Major: 1, Minor: 0}, true, ""},
		{protocol.Version{Major: 1, Minor: 1}, true, ""}, // the engine is one minor older
		{protocol.Version{Major: 1, Minor: 2}, false, "needs an engine of protocol 1.1 or newer"},
		{protocol.Version{Major: 2, Minor: 0}, false, "Use an engine that speaks protocol 2.x"},
		{protocol.Version{Major: 1, Minor: -1}, false, "two numbers of zero or more"},
	} {
		t.Run(tc.front.String(), func(t *testing.T) {
			backend, mock := newMock()
			c := connect(t, backend)
			c.hello()
			c.call(1, protocol.MethodInitialize, protocol.InitializeParams{Protocol: tc.front, Client: protocol.ClientInfo{Name: "scripted-client"}})
			m := c.next()
			if tc.ok {
				var r protocol.InitializeResult
				c.result(m, 1, &r)
				if r.Protocol != protocol.Current {
					t.Fatalf("the engine answered with protocol %s", r.Protocol)
				}
				// The session knows the front end's minor, to send it
				// nothing a later minor added (review round 1).
				if got := mock.front.ClientProtocol(); got != tc.front {
					t.Fatalf("the session sees front end protocol %s, want %s", got, tc.front)
				}
				return
			}
			e := c.failure(m, 1, protocol.CodeVersionMismatch)
			if e.Data == nil || !strings.Contains(e.Data.NextAction, tc.next) {
				t.Fatalf("next action %+v, want it to say %q", e.Data, tc.next)
			}
		})
	}
}

// DT2.10: session.list and session.attach are provisional in 1.0; no engine
// offers their capability until the minor version that fixes them.
func TestProvisionalCapabilityIsNotOffered(t *testing.T) {
	backend, _ := newMock()
	_, err := New(Options{Engine: protocol.EngineInfo{Version: "v0.0.0-test", Mode: protocol.ModeDemo}, Backend: backend,
		Capabilities: []protocol.Capability{protocol.CapabilitySessionAttach}})
	if err == nil || !strings.Contains(err.Error(), "provisional") {
		t.Fatalf("got %v", err)
	}
	if _, err := New(Options{Engine: protocol.EngineInfo{Version: "v0.0.0-test", Mode: protocol.ModeDemo}, Backend: backend,
		Capabilities: []protocol.Capability{protocol.CapabilityRunPause}}); err != nil {
		t.Fatal(err)
	}
}
