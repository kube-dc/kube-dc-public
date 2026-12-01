package server

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/shalb/kube-dc/cli/internal/engine/protocol"
)

// sparse returns a value of type t in which every pointer is set, every enum
// has its first value, slices at alternate depths have one element and the
// others are nil: the shape a backend produces when it fills in what it has
// and leaves the rest alone.
func sparse(t reflect.Type, depth int) reflect.Value {
	v := reflect.New(t).Elem()
	if t == timeType || depth > 8 {
		return v
	}
	if values, ok := protocol.Enums[t]; ok {
		v.SetString(values[0])
		return v
	}
	switch t.Kind() {
	case reflect.Pointer:
		p := reflect.New(t.Elem())
		p.Elem().Set(sparse(t.Elem(), depth+1))
		v.Set(p)
	case reflect.Struct:
		for _, f := range wireFields(t) {
			v.FieldByIndex(f.index).Set(sparse(f.typ, depth+1))
		}
	case reflect.Slice:
		if depth == 0 || depth%2 == 1 {
			v.Set(reflect.Append(v, sparse(t.Elem(), depth+1)))
		}
	}
	return v
}

// Every value the engine can send, in the shape a backend leaves it when it
// fills in only what it has. None puts a null on the wire, every required
// array is there as an array, and what comes out passes the check the engine
// applies to what comes in.
func TestNoResultEventOrPromptCanPutNullOnTheWire(t *testing.T) {
	checked := 0
	for _, m := range protocol.Methods {
		typ := m.Result
		if m.Kind != protocol.KindRequest {
			typ = m.Params // events and prompts are the engine's to send
		}
		wire, err := outgoing(sparse(typ, 0).Interface())
		if err != nil {
			t.Fatalf("%s: %v", m.Name, err)
		}
		raw, err := json.Marshal(wire)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(raw), "null") {
			t.Errorf("%s: %s is sent with a null: %s", m.Name, typ.Name(), raw)
		}
		if _, err := canonical(raw, typ, typ.Name()); err != nil {
			t.Errorf("%s: %v", m.Name, err)
		}
		checked++
	}
	if checked != len(protocol.Methods) {
		t.Errorf("%d of %d methods were checked", checked, len(protocol.Methods))
	}
	// The check above would pass if nothing had arrays. One by name:
	raw, _ := json.Marshal(protocol.ReadinessReport{})
	if !strings.Contains(string(raw), `"findings":null`) {
		t.Fatalf("encoding/json no longer sends a nil slice as null: %s", raw)
	}
	wire, err := outgoing(protocol.ReadinessReport{State: protocol.ReadinessUnresolved})
	if err != nil {
		t.Fatal(err)
	}
	raw, _ = json.Marshal(wire)
	if !strings.Contains(string(raw), `"findings":[],"unresolved":[]`) {
		t.Errorf("got %s", raw)
	}
}

func TestOutgoingCopiesAndNormalises(t *testing.T) {
	zone := time.FixedZone("east", 2*60*60)
	started := time.Date(2026, 1, 2, 5, 4, 5, 0, zone)
	finished := started.Add(time.Minute)
	original := protocol.RunStatus{RunID: "r-1", SessionID: "s-test", State: protocol.RunSucceeded, PlanHash: "sha256:plan",
		Steps: []protocol.StepState{{ID: "prepare", Title: "Prepare the host", Status: protocol.StepSucceeded}}, StartedAt: started, FinishedAt: &finished, LastSeq: 7}
	wire, err := outgoing(original)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(wire)
	if !strings.Contains(string(raw), `"startedAt":"2026-01-02T03:04:05Z"`) || !strings.Contains(string(raw), `"finishedAt":"2026-01-02T03:05:05Z"`) {
		t.Errorf("times are not in UTC: %s", raw)
	}
	// The copy shares nothing with the backend's value.
	sent := wire.(protocol.RunStatus)
	sent.Steps[0].ID = "changed"
	*sent.FinishedAt = time.Time{}
	if original.Steps[0].ID != "prepare" || !original.FinishedAt.Equal(finished) || original.StartedAt.Location() != zone {
		t.Errorf("the backend's value was changed: %+v", original)
	}

	// An optional array stays absent; an optional pointer stays absent.
	wire, _ = outgoing(protocol.PlanPreview{Stages: []protocol.PlanStage{{ID: "prepare", Title: "Prepare"}}})
	raw, _ = json.Marshal(wire)
	want := `{"revision":0,"cluster":"","inputHash":"","planHash":"","stages":[{"id":"prepare","title":"Prepare","scopes":[],"potentialWrite":false}],"effects":[],"unresolved":[]}`
	if string(raw) != want {
		t.Errorf("got  %s\nwant %s", raw, want)
	}
	wire, _ = outgoing(protocol.ChecksRunParams{})
	if raw, _ = json.Marshal(wire); string(raw) != `{}` {
		t.Errorf("an optional array was added: %s", raw)
	}

	// A value outside its enum is refused; an optional one may be empty.
	if _, err := outgoing(protocol.RunFinishedEvent{State: "done"}); err == nil || !strings.Contains(err.Error(), "state") {
		t.Errorf("an unknown run state was accepted: %v", err)
	}
	if _, err := outgoing(protocol.RunFinishedEvent{}); err == nil {
		t.Error("a missing run state was accepted")
	}
	if _, err := outgoing(protocol.SessionSummary{State: protocol.SessionDraft}); err != nil {
		t.Errorf("a draft session has no run state: %v", err)
	}

	// Integers stay within what a JavaScript number holds exactly.
	if _, err := outgoing(protocol.SpecState{Revision: 1<<53 - 1}); err != nil {
		t.Errorf("2^53-1 is exact: %v", err)
	}
	for _, v := range []any{
		protocol.SpecState{Revision: 1 << 53},
		protocol.SpecState{Revision: -(1 << 53)},
		protocol.HostsDiscoverResult{Hosts: []protocol.HostObservation{{State: protocol.HostObserved, Facts: protocol.HostFacts{MemoryKiB: 1 << 60}}}},
	} {
		if _, err := outgoing(v); err == nil || !strings.Contains(err.Error(), "JavaScript") {
			t.Errorf("%T with an integer over 2^53 was accepted: %v", v, err)
		}
	}
}

// The same rules, seen from the wire: a result, an event and a prompt whose
// arrays the backend left nil, a time in a local zone, and a result that
// cannot be sent at all.
func TestResultsEventsAndPromptsGoOutInWireForm(t *testing.T) {
	backend, mock := newMock()
	zone := time.FixedZone("west", -5*60*60)
	mock.runStatus = func(context.Context, protocol.RunRef) (protocol.RunStatus, error) {
		return protocol.RunStatus{RunID: "r-1", SessionID: "s-test", State: protocol.RunRunning, PlanHash: "sha256:plan",
			StartedAt: time.Date(2026, 1, 1, 22, 4, 5, 0, zone)}, nil
	}
	mock.runStart = func(ctx context.Context, _ protocol.RunStartParams) (protocol.RunStartResult, error) {
		if err := mock.front.Emit(protocol.StepPlannedEvent{}); err != nil {
			return protocol.RunStartResult{}, err
		}
		_, err := mock.front.PromptConfirm(ctx, protocol.ConfirmPromptParams{PlanHash: "sha256:plan", Title: "Install cluster demo"})
		return protocol.RunStartResult{RunID: "r-1", SessionID: "s-test"}, err
	}
	mock.specGet = func(context.Context, protocol.SpecGetParams) (protocol.SpecState, error) {
		return protocol.SpecState{Revision: 1 << 53}, nil
	}
	c := connect(t, backend)
	c.open(true)

	c.call(1, protocol.MethodRunStatus, protocol.RunRef{RunID: "r-1"})
	if got, want := c.line(), `{"jsonrpc":"2.0","id":1,"result":{"runId":"r-1","sessionId":"s-test","state":"running","planHash":"sha256:plan","steps":[],"startedAt":"2026-01-02T03:04:05Z","lastSeq":0}}`; got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}

	c.call(2, protocol.MethodRunStart, protocol.RunStartParams{PlanHash: "sha256:plan"})
	if got, want := c.line(), `{"jsonrpc":"2.0","method":"step.planned","params":{"seq":1,"at":"2026-01-02T03:04:06Z","steps":[]}}`; got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
	if got, want := c.line(), `{"jsonrpc":"2.0","id":"p1","method":"prompt.confirm","params":{"planHash":"sha256:plan","title":"Install cluster demo","effects":[]}}`; got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
	c.write(`{"jsonrpc":"2.0","id":"p1","result":{"approved":false,"planHash":"sha256:plan"}}`)
	c.result(c.next(), 2, nil)

	c.call(3, protocol.MethodSpecGet, protocol.SpecGetParams{})
	if e := c.failure(c.next(), 3, protocol.CodeInternal); e.Message != "the result of spec.get is not fit to send; the engine's diagnostics say why" {
		t.Errorf("got %q", e.Message)
	}
	if diag := c.diag.String(); !strings.Contains(diag, "the result of spec.get is not fit to send: revision is beyond 2^53") {
		t.Errorf("diagnostics: %q", diag)
	}
}

// The dispatch table and the registry say the same thing: every request has a
// handler with the registry's types, and nothing else has one.
func TestEveryRequestHasAHandlerWithTheRegistrysTypes(t *testing.T) {
	own := map[string]bool{protocol.MethodInitialize: true, protocol.MethodShutdown: true, protocol.MethodCancel: true}
	requests := 0
	for _, m := range protocol.Methods {
		h, ok := handlers[m.Name]
		switch {
		case m.Kind != protocol.KindRequest:
			if ok {
				t.Errorf("%s is not a request and has a handler", m.Name)
			}
		case own[m.Name]:
			if ok {
				t.Errorf("%s is the server's own and must not reach a session", m.Name)
			}
		case !ok:
			t.Errorf("%s has no handler: add it to Session and to handlers", m.Name)
		default:
			requests++
			if h.params != m.Params || h.result != m.Result {
				t.Errorf("%s: the handler takes %s and returns %s, the registry says %s and %s", m.Name, h.params, h.result, m.Params, m.Result)
			}
		}
	}
	if requests != len(handlers) {
		t.Errorf("%d handlers for %d requests", len(handlers), requests)
	}
	// Every event the registry lists can be emitted, and only those.
	for _, m := range protocol.Methods {
		_, ok := eventNames[m.Params]
		if want := m.Sequenced(); ok != want && m.Kind == protocol.KindEvent {
			t.Errorf("%s: emittable=%v, want %v", m.Name, ok, want)
		}
		if ok {
			if _, has := m.Params.FieldByName("EventHeader"); !has {
				t.Errorf("%s has no EventHeader to stamp", m.Name)
			}
		}
	}
}

// The built-in backend refuses every request the same way and says which work
// package brings the method.
func TestUnsupportedBackendRefusesEveryRequestAndNamesItsWorkPackage(t *testing.T) {
	session, err := Unsupported{}.Open(context.Background(), nil, protocol.ClientInfo{})
	if err != nil {
		t.Fatal(err)
	}
	other, _ := Unsupported{}.Open(context.Background(), nil, protocol.ClientInfo{})
	if id := session.ID(); !strings.HasPrefix(id, "s-") || len(id) != 18 || id == other.ID() {
		t.Errorf("session ids must be random: %q, %q", id, other.ID())
	}
	for name, h := range handlers {
		_, err := h.call(context.Background(), session, json.RawMessage(sparseJSON(t, h.params)))
		pe, ok := err.(*protocol.Error)
		if !ok || pe.Code != protocol.CodeUnsupported {
			t.Errorf("%s: want unsupported, got %v", name, err)
			continue
		}
		if !strings.HasPrefix(pe.Message, name+" is not available") || !strings.Contains(pe.Message, "work package DT") {
			t.Errorf("%s: the message does not name the method and its work package: %q", name, pe.Message)
		}
	}
	session.Close()
}

// sparseJSON returns params that pass the shape check for type t.
func sparseJSON(t *testing.T, typ reflect.Type) string {
	t.Helper()
	wire, err := outgoing(sparse(typ, 0).Interface())
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(wire)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

// The protocol has no map today, but its generator allows one with string
// keys, so the wire rules cover it.
func TestWireRulesCoverMaps(t *testing.T) {
	type labelled struct {
		Labels   map[string][]string          `json:"labels"`
		Optional map[string]string            `json:"optional,omitempty"`
		Modes    map[string]protocol.HostRole `json:"modes"`
	}
	wire, err := outgoing(labelled{Modes: map[string]protocol.HostRole{"server-1": protocol.RoleServer}})
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(wire)
	if want := `{"labels":{},"modes":{"server-1":"server"}}`; string(raw) != want {
		t.Errorf("got  %s\nwant %s", raw, want)
	}
	original := labelled{Labels: map[string][]string{"zone": nil}, Modes: map[string]protocol.HostRole{}}
	wire, _ = outgoing(original)
	raw, _ = json.Marshal(wire)
	if want := `{"labels":{"zone":[]},"modes":{}}`; string(raw) != want || original.Labels["zone"] != nil {
		t.Errorf("got  %s\nwant %s", raw, want)
	}
	if _, err := outgoing(labelled{Modes: map[string]protocol.HostRole{"server-1": "master"}}); err == nil || !strings.Contains(err.Error(), "modes.server-1") {
		t.Errorf("a value outside its enum inside a map was accepted: %v", err)
	}

	typ := reflect.TypeFor[labelled]()
	for raw, want := range map[string]string{
		`{"labels":{"zone":["a"]},"modes":{"server-1":"agent"}}`: "",
		`{"labels":{"zone":"a"},"modes":{}}`:                     "params.labels.zone must be an array",
		`{"labels":[],"modes":{}}`:                               "params.labels must be an object",
		`{"labels":{},"modes":{"server-1":"master"}}`:            "params.modes.server-1 must be one of server, agent",
		`{"labels":{}}`: "params.modes is required",
	} {
		_, err := canonical(json.RawMessage(raw), typ, "params")
		if (err == nil) != (want == "") || (err != nil && err.Error() != want) {
			t.Errorf("%s: got %v, want %q", raw, err, want)
		}
	}
}
