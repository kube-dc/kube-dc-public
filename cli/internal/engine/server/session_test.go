package server

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/shalb/kube-dc/cli/internal/engine/protocol"
)

// TestScriptedSession is the exit test of the engine on stdio: a scripted
// front end takes a session from engine.hello to engine.shutdown against a
// mock backend, and everything the engine wrote is compared with the lines
// the protocol document promises, in order.
//
// The script is: initialize, spec.describe, spec.get, spec.set, checks.run
// (two findings arrive as events before the report), run.start (the engine
// asks prompt.confirm, the front end approves, the run's events follow),
// shutdown.
func TestScriptedSession(t *testing.T) {
	backend, mock := newMock()
	observed := time.Date(2026, 1, 2, 3, 0, 0, 0, time.UTC)
	findings := []protocol.Finding{
		{ID: "host.reachable/server-1", Category: "hosts", Scope: "host", Resource: "server-1", Status: protocol.StatusPass,
			Detail: "server-1.example.test answers on port 22", ObservedAt: observed},
		{ID: "dns.wildcard", Category: "dns", Status: protocol.StatusWarning,
			Detail: "*.apps.example.test does not resolve yet", NextAction: "Create the wildcard record before the install finishes.", ObservedAt: observed},
	}
	mock.specDescribe = func(context.Context, protocol.SpecDescribeParams) (protocol.SpecDescribeResult, error) {
		return protocol.SpecDescribeResult{Sections: []protocol.FormSection{{ID: "cluster", Title: "Cluster", Fields: []protocol.FormField{
			{ID: "cluster-name", Label: "Cluster name", Kind: protocol.FieldText, Required: true, ConfigKey: "CLUSTER_NAME"},
		}}}}, nil
	}
	mock.specGet = func(context.Context, protocol.SpecGetParams) (protocol.SpecState, error) {
		return protocol.SpecState{Revision: 1, Fields: []protocol.FieldState{
			{ID: "cluster-name", Visible: true, Error: "a cluster needs a name"},
		}}, nil
	}
	var set protocol.SpecSetParams
	mock.specSet = func(_ context.Context, p protocol.SpecSetParams) (protocol.SpecState, error) {
		set = p
		return protocol.SpecState{Revision: 2, Valid: true, InputHash: "sha256:input", Fields: []protocol.FieldState{
			{ID: "cluster-name", Value: "demo", Visible: true},
		}}, nil
	}
	mock.checksRun = func(_ context.Context, p protocol.ChecksRunParams) (protocol.ReadinessReport, error) {
		for _, f := range findings {
			if err := mock.front.Emit(protocol.CheckResultEvent{Revision: 2, Source: protocol.MethodChecksRun, Invocation: p.Invocation, Finding: f}); err != nil {
				return protocol.ReadinessReport{}, err
			}
		}
		// Unresolved is left nil: the wire must still say [].
		return protocol.ReadinessReport{Revision: 2, Invocation: p.Invocation, State: protocol.ReadinessReady, Cluster: "demo",
			InputHash: "sha256:input", PlanHash: "sha256:plan", WarningCount: 1, PassedCount: 1, Findings: findings}, nil
	}
	var approval protocol.ConfirmPromptResult
	responseRead := make(chan struct{})
	runOver := make(chan error, 1)
	mock.runStart = func(ctx context.Context, p protocol.RunStartParams) (protocol.RunStartResult, error) {
		answer, err := mock.front.PromptConfirm(ctx, protocol.ConfirmPromptParams{PlanHash: p.PlanHash, Title: "Install cluster demo",
			Effects: []protocol.Effect{{Kind: protocol.EffectHostChange, Target: "server-1", Summary: "Packages and kernel settings change on server-1."}}})
		if err != nil {
			return protocol.RunStartResult{}, err
		}
		approval = answer
		if !answer.Approved || answer.PlanHash != p.PlanHash {
			return protocol.RunStartResult{}, &protocol.Error{Code: protocol.CodeRefused, Message: "the plan was not approved"}
		}
		run := protocol.EventHeader{RunID: "r-1"}
		if err := mock.front.Emit(protocol.StepPlannedEvent{EventHeader: run, Steps: []protocol.Step{{ID: "prepare", Title: "Prepare the host"}}}); err != nil {
			return protocol.RunStartResult{}, err
		}
		// The run outlives the request that started it. It waits until the
		// front end has read the answer to run.start, which fixes the order
		// of the rest without a sleep.
		go func() {
			<-responseRead
			for _, event := range []any{
				protocol.StepStartedEvent{EventHeader: run, ID: "prepare"},
				&protocol.LogLineEvent{EventHeader: run, Stream: protocol.StreamEngine, StepID: "prepare", Line: "preparing server-1"},
				protocol.StepDoneEvent{EventHeader: run, ID: "prepare"},
				protocol.RunFinishedEvent{EventHeader: run, State: protocol.RunSucceeded, Message: "The cluster is installed."},
			} {
				if err := mock.front.Emit(event); err != nil {
					runOver <- err
					return
				}
			}
			runOver <- nil
		}()
		return protocol.RunStartResult{RunID: "r-1", SessionID: "s-test"}, nil
	}

	c := connect(t, backend)

	// The engine speaks first, before the front end has sent anything.
	hello := c.hello()
	if err := protocol.Compatible(protocol.Current, hello.Protocol); err != nil {
		t.Fatal(err)
	}
	c.call(1, protocol.MethodInitialize, protocol.InitializeParams{Protocol: protocol.Current,
		Client: protocol.ClientInfo{Name: "scripted-client", Version: "0.0.1", Actor: "person", Prompts: true}})
	var init protocol.InitializeResult
	c.result(c.next(), 1, &init)
	if mock.client.Name != "scripted-client" || !mock.client.Prompts || mock.front.Client() != mock.client {
		t.Errorf("the backend was not told who connected: %+v", mock.client)
	}

	c.call(2, protocol.MethodSpecDescribe, protocol.SpecDescribeParams{})
	c.result(c.next(), 2, nil)

	// A string id is as good as a number.
	c.call("get-1", protocol.MethodSpecGet, protocol.SpecGetParams{})
	var draft protocol.SpecState
	c.result(c.next(), "get-1", &draft)

	c.call(4, protocol.MethodSpecSet, protocol.SpecSetParams{Revision: draft.Revision, Changes: []protocol.FieldChange{{ID: "cluster-name", Value: "demo"}}})
	c.result(c.next(), 4, &draft)
	if set.Revision != 1 || !slices.Equal(set.Changes, []protocol.FieldChange{{ID: "cluster-name", Value: "demo"}}) {
		t.Errorf("spec.set reached the backend as %+v", set)
	}

	// Both findings are on the wire before the report that contains them.
	c.call(5, protocol.MethodChecksRun, protocol.ChecksRunParams{Invocation: "inv-1"})
	for range findings {
		var e protocol.CheckResultEvent
		c.event(c.next(), protocol.EventCheckResult, &e)
	}
	var report protocol.ReadinessReport
	c.result(c.next(), 5, &report)

	// run.start does not answer until a person has approved the plan.
	c.call(6, protocol.MethodRunStart, protocol.RunStartParams{PlanHash: report.PlanHash})
	prompt := c.next()
	if !prompt.IsRequest() || prompt.Method != protocol.PromptConfirm {
		t.Fatalf("want prompt.confirm, got %+v", prompt)
	}
	var ask protocol.ConfirmPromptParams
	if err := json.Unmarshal(prompt.Params, &ask); err != nil {
		t.Fatal(err)
	}
	answer, _ := protocol.NewResult(prompt.ID, protocol.ConfirmPromptResult{Approved: true, PlanHash: ask.PlanHash})
	raw, _ := json.Marshal(answer)
	c.write(string(raw))

	var planned protocol.StepPlannedEvent
	c.event(c.next(), protocol.EventStepPlanned, &planned)
	var started protocol.RunStartResult
	c.result(c.next(), 6, &started)
	if !approval.Approved || approval.PlanHash != "sha256:plan" {
		t.Errorf("the backend did not get the person's answer: %+v", approval)
	}
	close(responseRead)
	for _, name := range []string{protocol.EventStepStarted, protocol.EventLogLine, protocol.EventStepDone, protocol.EventRunFinished} {
		if m := c.next(); m.Method != name {
			t.Fatalf("want %s, got %+v", name, m)
		}
	}
	if err := wait(t, runOver, "the mock run"); err != nil {
		t.Fatal(err)
	}

	c.call(7, protocol.MethodShutdown, protocol.ShutdownParams{})
	c.result(c.next(), 7, nil)
	if err := c.ended(); err != nil {
		t.Fatalf("Serve after engine.shutdown: %v", err)
	}
	wait(t, mock.closed, "the session to be closed")

	finding1 := `{"id":"host.reachable/server-1","category":"hosts","scope":"host","resource":"server-1","status":"pass","detail":"server-1.example.test answers on port 22","observedAt":"2026-01-02T03:00:00Z"}`
	finding2 := `{"id":"dns.wildcard","category":"dns","status":"warning","detail":"*.apps.example.test does not resolve yet","nextAction":"Create the wildcard record before the install finishes.","observedAt":"2026-01-02T03:00:00Z"}`
	want := []string{
		`{"jsonrpc":"2.0","method":"engine.hello","params":{"protocol":{"major":1,"minor":0},"engine":{"version":"v0.0.0-test","commit":"0000000","os":"linux","arch":"amd64","mode":"demo","scenario":"success"},"capabilities":[]}}`,
		`{"jsonrpc":"2.0","id":1,"result":{"protocol":{"major":1,"minor":0},"sessionId":"s-test","capabilities":[]}}`,
		`{"jsonrpc":"2.0","id":2,"result":{"sections":[{"id":"cluster","title":"Cluster","fields":[{"id":"cluster-name","label":"Cluster name","kind":"text","required":true,"configKey":"CLUSTER_NAME"}]}]}}`,
		`{"jsonrpc":"2.0","id":"get-1","result":{"revision":1,"fields":[{"id":"cluster-name","value":"","visible":true,"error":"a cluster needs a name"}],"valid":false}}`,
		`{"jsonrpc":"2.0","id":4,"result":{"revision":2,"fields":[{"id":"cluster-name","value":"demo","visible":true}],"valid":true,"inputHash":"sha256:input"}}`,
		`{"jsonrpc":"2.0","method":"check.result","params":{"seq":1,"at":"2026-01-02T03:04:06Z","revision":2,"source":"checks.run","invocation":"inv-1","finding":` + finding1 + `}}`,
		`{"jsonrpc":"2.0","method":"check.result","params":{"seq":2,"at":"2026-01-02T03:04:07Z","revision":2,"source":"checks.run","invocation":"inv-1","finding":` + finding2 + `}}`,
		`{"jsonrpc":"2.0","id":5,"result":{"revision":2,"invocation":"inv-1","state":"ready","cluster":"demo","inputHash":"sha256:input","planHash":"sha256:plan","blockedCount":0,"warningCount":1,"passedCount":1,"findings":[` + finding1 + `,` + finding2 + `],"unresolved":[]}}`,
		`{"jsonrpc":"2.0","id":"p1","method":"prompt.confirm","params":{"planHash":"sha256:plan","title":"Install cluster demo","effects":[{"kind":"host-change","target":"server-1","summary":"Packages and kernel settings change on server-1."}]}}`,
		`{"jsonrpc":"2.0","method":"step.planned","params":{"seq":3,"at":"2026-01-02T03:04:08Z","runId":"r-1","steps":[{"id":"prepare","title":"Prepare the host"}]}}`,
		`{"jsonrpc":"2.0","id":6,"result":{"runId":"r-1","sessionId":"s-test"}}`,
		`{"jsonrpc":"2.0","method":"step.started","params":{"seq":4,"at":"2026-01-02T03:04:09Z","runId":"r-1","id":"prepare"}}`,
		`{"jsonrpc":"2.0","method":"log.line","params":{"seq":5,"at":"2026-01-02T03:04:10Z","runId":"r-1","stream":"engine","stepId":"prepare","line":"preparing server-1"}}`,
		`{"jsonrpc":"2.0","method":"step.done","params":{"seq":6,"at":"2026-01-02T03:04:11Z","runId":"r-1","id":"prepare"}}`,
		`{"jsonrpc":"2.0","method":"run.finished","params":{"seq":7,"at":"2026-01-02T03:04:12Z","runId":"r-1","state":"succeeded","message":"The cluster is installed."}}`,
		`{"jsonrpc":"2.0","id":7,"result":{}}`,
	}
	if len(c.transcript) != len(want) {
		t.Errorf("the engine wrote %d lines, want %d", len(c.transcript), len(want))
	}
	for i := range min(len(want), len(c.transcript)) {
		if c.transcript[i] != want[i] {
			t.Errorf("line %d:\n got  %s\n want %s", i+1, c.transcript[i], want[i])
		}
	}

	// The same promises once more, read from what was written and not from
	// the expected lines: sequence numbers 1 to n without a gap, in order,
	// with times in UTC, and run.finished as the last event.
	var seq int64
	lastEvent := ""
	for _, line := range c.transcript[1:] {
		var m protocol.Message
		if err := json.Unmarshal([]byte(line), &m); err != nil {
			t.Fatal(err)
		}
		if !m.IsNotification() {
			continue
		}
		var header protocol.EventHeader
		if err := json.Unmarshal(m.Params, &header); err != nil {
			t.Fatal(err)
		}
		seq++
		if header.Seq != seq {
			t.Errorf("%s has seq %d, want %d", m.Method, header.Seq, seq)
		}
		if !strings.Contains(line, `"at":"`+header.At.Format(time.RFC3339)+`"`) || header.At.Location() != time.UTC {
			t.Errorf("%s is not stamped in UTC: %s", m.Method, line)
		}
		lastEvent = m.Method
	}
	if seq != 7 || lastEvent != protocol.EventRunFinished {
		t.Errorf("want 7 events ending with run.finished, got %d ending with %s", seq, lastEvent)
	}
}
