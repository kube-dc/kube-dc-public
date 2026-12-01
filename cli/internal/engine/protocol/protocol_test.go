package protocol

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"reflect"
	"strings"
	"sync"
	"testing"
)

func TestCompatible(t *testing.T) {
	v := func(major, minor int) Version { return Version{Major: major, Minor: minor} }
	cases := []struct {
		app, engine Version
		ok          bool
	}{
		{v(0, 1), v(0, 1), true},
		{v(0, 2), v(0, 1), false}, // before 1.0 the minors must match
		{v(0, 1), v(0, 2), false},
		{v(1, 3), v(1, 3), true},
		{v(1, 3), v(1, 2), true},  // an engine one minor older keeps working
		{v(1, 3), v(1, 1), false}, // two minors older does not
		{v(1, 3), v(1, 9), true},  // a newer engine only adds
		{v(1, 0), v(2, 0), false},
		{v(2, 0), v(1, 9), false},
		// A 0.x version comes from before 1.0 and meets no 1.x one.
		{v(0, 4), v(1, 0), false},
		{v(1, 0), v(0, 4), false},
		{v(1, 1), v(1, 0), true},
		// Not versions at all.
		{v(1, -1), v(1, 0), false},
		{v(-1, 0), v(1, 0), false},
		{v(1, 0), v(1, -2), false},
	}
	for _, c := range cases {
		err := Compatible(c.app, c.engine)
		if (err == nil) != c.ok {
			t.Errorf("Compatible(app %s, engine %s) = %v, want ok=%v", c.app, c.engine, err, c.ok)
		}
	}
}

func TestMessageKinds(t *testing.T) {
	req, err := NewRequest(7, MethodSpecGet, SpecGetParams{})
	if err != nil {
		t.Fatal(err)
	}
	evt, _ := NewNotification(EventStepStarted, StepStartedEvent{ID: "prepare"})
	res, _ := NewResult(req.ID, nil)
	fail := NewError(req.ID, &Error{Code: CodeStale, Message: "the draft changed"})
	for _, m := range []Message{req, evt, res, fail} {
		if err := m.Validate(); err != nil {
			t.Errorf("%+v: %v", m, err)
		}
	}
	if !req.IsRequest() || req.IsNotification() || req.IsResponse() {
		t.Error("request misclassified")
	}
	if !evt.IsNotification() || evt.IsRequest() {
		t.Error("notification misclassified")
	}
	if !res.IsResponse() || !fail.IsResponse() {
		t.Error("response misclassified")
	}
	if string(res.Result) != "{}" {
		t.Errorf("an empty result is sent as {}, got %s", res.Result)
	}
}

func TestValidateRejectsMalformedEnvelopes(t *testing.T) {
	bad := []string{
		`{"jsonrpc":"1.0","id":1,"method":"spec.get"}`,
		`{"jsonrpc":"2.0"}`,
		`{"jsonrpc":"2.0","id":1}`,
		`{"jsonrpc":"2.0","id":1,"result":{},"error":{"code":1,"message":"x"}}`,
		`{"jsonrpc":"2.0","id":1,"method":"spec.get","result":{}}`,
		`{"jsonrpc":"2.0","id":{"a":1},"method":"spec.get"}`,
		`{"jsonrpc":"2.0","id":true,"result":{}}`,
		`{"jsonrpc":"2.0","id":1,"method":"spec.get","params":42}`,
		`{"jsonrpc":"2.0","id":1,"method":"spec.get","params":[1]}`,
		`{"jsonrpc":"2.0","id":null,"method":"spec.get"}`,
		`{"jsonrpc":"2.0","id":null,"result":{}}`,
		`{"jsonrpc":"2.0","id":1,"result":null,"error":null}`,
		`{"jsonrpc":"2.0","id":1,"error":null}`,
		`{"jsonrpc":"2.0","id":1,"error":{}}`,
		`{"jsonrpc":"2.0","id":1,"error":{"code":1005}}`,
	}
	for _, line := range bad {
		if _, err := NewDecoder(strings.NewReader(line + "\n")).Decode(); err == nil {
			t.Errorf("accepted %s", line)
		}
	}
}

// A request that cannot be parsed has no usable id; JSON-RPC answers it with
// id null, and only an error may carry that.
func TestErrorResponseWithNullID(t *testing.T) {
	m := NewError(nil, &Error{Code: CodeParseError, Message: "malformed message"})
	var buf bytes.Buffer
	if err := NewEncoder(&buf).Encode(m); err != nil {
		t.Fatal(err)
	}
	want := `{"jsonrpc":"2.0","id":null,"error":{"code":-32700,"message":"malformed message"}}` + "\n"
	if buf.String() != want {
		t.Fatalf("got %s", buf.String())
	}
	got, err := NewDecoder(&buf).Decode()
	if err != nil {
		t.Fatal(err)
	}
	if !got.IsResponse() || got.Error == nil || got.Error.Code != CodeParseError {
		t.Errorf("did not survive the round trip: %+v", got)
	}
	ok := `{"jsonrpc":"2.0","id":3,"result":null}` + "\n"
	if _, err := NewDecoder(strings.NewReader(ok)).Decode(); err != nil {
		t.Errorf("a null result is a valid result: %v", err)
	}
}

func TestFramingRoundTrip(t *testing.T) {
	var buf bytes.Buffer
	enc := NewEncoder(&buf)
	// Text that would break line framing if it were not escaped.
	line := "first\nsecond\r\nthird fourth  \"quoted\" <tag>"
	want := []Message{}
	for i, method := range []string{EventLogLine, EventLogLine, EventStepDone} {
		m, err := NewNotification(method, LogLineEvent{Stream: StreamScript, Line: line, EventHeader: EventHeader{Seq: int64(i + 1)}})
		if err != nil {
			t.Fatal(err)
		}
		if err := enc.Encode(m); err != nil {
			t.Fatal(err)
		}
		want = append(want, m)
	}
	if got := strings.Count(buf.String(), "\n"); got != len(want) {
		t.Fatalf("%d messages produced %d lines", len(want), got)
	}
	buf.WriteString("\n   \n") // blank lines between messages are skipped
	dec := NewDecoder(&buf)
	for i := range want {
		got, err := dec.Decode()
		if err != nil {
			t.Fatal(err)
		}
		var e LogLineEvent
		if err := json.Unmarshal(got.Params, &e); err != nil {
			t.Fatal(err)
		}
		if e.Line != line || e.Seq != int64(i+1) {
			t.Errorf("message %d did not survive the round trip: %+v", i, e)
		}
	}
	if _, err := dec.Decode(); !errors.Is(err, io.EOF) {
		t.Errorf("want io.EOF at the end of the stream, got %v", err)
	}
}

func TestDecoderLimitsAndTruncation(t *testing.T) {
	long := `{"jsonrpc":"2.0","method":"log.line","params":{"line":"` + strings.Repeat("a", MaxMessageBytes) + `"}}` + "\n"
	if _, err := NewDecoder(strings.NewReader(long)).Decode(); !errors.Is(err, ErrMessageTooLong) {
		t.Errorf("want ErrMessageTooLong, got %v", err)
	}
	cut := `{"jsonrpc":"2.0","method":"log.line","par`
	if _, err := NewDecoder(strings.NewReader(cut)).Decode(); !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Errorf("a stream that ends inside a message is not a clean EOF, got %v", err)
	}
	big, _ := NewNotification(EventLogLine, LogLineEvent{Line: strings.Repeat("a", MaxMessageBytes)})
	if err := NewEncoder(io.Discard).Encode(big); err == nil {
		t.Error("the encoder sent a message over the limit")
	}
}

func TestEncoderDoesNotInterleaveConcurrentWriters(t *testing.T) {
	var buf bytes.Buffer
	enc := NewEncoder(&buf)
	const writers, each = 8, 200
	var wg sync.WaitGroup
	for range writers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range each {
				m, _ := NewNotification(EventLogLine, LogLineEvent{Line: strings.Repeat("x", 300)})
				if err := enc.Encode(m); err != nil {
					t.Error(err)
				}
			}
		}()
	}
	wg.Wait()
	dec := NewDecoder(&buf)
	n := 0
	for {
		if _, err := dec.Decode(); err != nil {
			if !errors.Is(err, io.EOF) {
				t.Fatal(err)
			}
			break
		}
		n++
	}
	if n != writers*each {
		t.Errorf("decoded %d of %d messages", n, writers*each)
	}
}

func TestRegistry(t *testing.T) {
	namespaces := map[string]bool{}
	for _, n := range Namespaces {
		namespaces[n] = true
	}
	seen := map[string]bool{}
	for _, m := range Methods {
		if seen[m.Name] {
			t.Errorf("%s is listed twice", m.Name)
		}
		seen[m.Name] = true
		ns, rest, ok := strings.Cut(m.Name, ".")
		if !ok || rest == "" || !namespaces[ns] {
			t.Errorf("%s is not in a known namespace", m.Name)
		}
		if m.Params == nil || m.Params.Kind() != reflect.Struct {
			t.Errorf("%s: params must be a struct", m.Name)
		}
		switch m.Kind {
		case KindEvent:
			if m.Result != nil {
				t.Errorf("%s: an event has no result", m.Name)
			}
			if _, ok := m.Params.FieldByName("EventHeader"); ok != m.Sequenced() {
				t.Errorf("%s: a numbered event, and only one, embeds EventHeader", m.Name)
			}
			if m.Person {
				t.Errorf("%s: only a request can need a person", m.Name)
			}
		case KindRequest, KindPrompt:
			if m.Result == nil || m.Result.Kind() != reflect.Struct {
				t.Errorf("%s: result must be a struct", m.Name)
			}
			if (m.Kind == KindPrompt) != (ns == "prompt") {
				t.Errorf("%s: prompts, and only prompts, live in the prompt namespace", m.Name)
			}
			if m.Person && m.Kind != KindRequest {
				t.Errorf("%s: only a request can need a person", m.Name)
			}
		default:
			t.Errorf("%s: unknown kind %q", m.Name, m.Kind)
		}
		if m.Since.Major > Current.Major || (m.Since.Major == Current.Major && m.Since.Minor > Current.Minor) {
			t.Errorf("%s: introduced in %s, after the current version %s", m.Name, m.Since, Current)
		}
		if m.Summary == "" {
			t.Errorf("%s: no summary", m.Name)
		}
		// Only a method no engine offers yet can still change: one behind
		// a capability.
		if m.Provisional && (m.Capability == "" || m.Kind != KindRequest) {
			t.Errorf("%s: provisional, but not a request behind a capability", m.Name)
		}
		if got, ok := Lookup(m.Name); !ok || got.Name != m.Name {
			t.Errorf("Lookup(%s) failed", m.Name)
		}
	}
	if Methods[0].Name != MethodHello {
		t.Error("engine.hello is the first message and stays first in the registry")
	}
	codes, names := map[ErrorCode]bool{}, map[string]bool{}
	for _, c := range ErrorCodes {
		if codes[c.Code] || names[c.Name] {
			t.Errorf("error code %s (%d) is listed twice", c.Name, c.Code)
		}
		codes[c.Code], names[c.Name] = true, true
	}
}

// A required array is sent as [], never as null: a front end written in
// TypeScript reads the generated types, which say it is always an array.
func TestHelloEncodesAsDocumented(t *testing.T) {
	m, err := NewNotification(MethodHello, Hello{Protocol: Current,
		Engine:       EngineInfo{Version: "v0.0.0-test", OS: "linux", Arch: "amd64", Mode: ModeDemo, Scenario: "success"},
		Capabilities: []Capability{}})
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err := NewEncoder(&buf).Encode(m); err != nil {
		t.Fatal(err)
	}
	want := `{"jsonrpc":"2.0","method":"engine.hello","params":{"protocol":{"major":1,"minor":0},"engine":{"version":"v0.0.0-test","os":"linux","arch":"amd64","mode":"demo","scenario":"success"},"capabilities":[]}}` + "\n"
	if buf.String() != want {
		t.Errorf("got  %swant %s", buf.String(), want)
	}
}

// A line that is read whole but is not a message says how to answer it: with
// which code, and with which id. Only a line that is recognisably a request is
// answered by its own id.
func TestDecodeErrorSaysHowToAnswer(t *testing.T) {
	cases := []struct {
		line string
		code ErrorCode
		id   string
	}{
		{`{"jsonrpc":"2.0","id":4,"method":"spec.get"`, CodeParseError, ""},
		{`not json`, CodeParseError, ""},
		{`[{"jsonrpc":"2.0","id":4,"method":"spec.get"}]`, CodeInvalidRequest, ""},
		{`{"jsonrpc":"1.0","id":4,"method":"spec.get"}`, CodeInvalidRequest, `4`},
		{`{"jsonrpc":"2.0","id":"a-1","method":"spec.get","params":[1]}`, CodeInvalidRequest, `"a-1"`},
		{`{"jsonrpc":"2.0","id":4,"method":7}`, CodeInvalidRequest, ""},
		{`{"jsonrpc":"2.0","id":{"a":1},"method":"spec.get"}`, CodeInvalidRequest, ""},
		{`{"jsonrpc":"2.0","id":null,"method":"spec.get"}`, CodeInvalidRequest, ""},
		// No method: the id would name one of the reader's own requests.
		{`{"jsonrpc":"2.0","id":4,"result":{},"error":{"code":1,"message":"x"}}`, CodeInvalidRequest, ""},
		{`{"jsonrpc":"2.0","id":4}`, CodeInvalidRequest, ""},
	}
	for _, c := range cases {
		dec := NewDecoder(strings.NewReader(c.line + "\n" + `{"jsonrpc":"2.0","id":5,"method":"spec.get"}` + "\n"))
		_, err := dec.Decode()
		var de *DecodeError
		if !errors.As(err, &de) {
			t.Errorf("%s: want a DecodeError, got %v", c.line, err)
			continue
		}
		if de.Code != c.code || string(de.ID) != c.id {
			t.Errorf("%s: got code %d id %q, want code %d id %q", c.line, de.Code, de.ID, c.code, c.id)
		}
		if !strings.HasPrefix(de.Error(), "protocol: ") {
			t.Errorf("%s: error text %q lost its prefix", c.line, de.Error())
		}
		next, err := dec.Decode()
		if err != nil || string(next.ID) != "5" {
			t.Errorf("%s: the stream did not stay in step: %+v, %v", c.line, next, err)
		}
	}
}

func TestCancelIsARequestOfItsOwn(t *testing.T) {
	m, ok := Lookup(MethodCancel)
	if !ok || m.Kind != KindRequest || m.Capability != "" {
		t.Fatalf("engine.cancel is a plain request every engine offers: %+v", m)
	}
	req, err := NewRequest(9, MethodCancel, CancelParams{RequestID: `"abc"`})
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err := NewEncoder(&buf).Encode(req); err != nil {
		t.Fatal(err)
	}
	want := `{"jsonrpc":"2.0","id":9,"method":"engine.cancel","params":{"requestId":"\"abc\""}}` + "\n"
	if buf.String() != want {
		t.Errorf("got  %swant %s", buf.String(), want)
	}
}

// An id is repeated in every answer and remembered while its request runs, so
// it is bounded. The line of a request with a longer one is not answered by
// that id.
func TestIDLengthIsBounded(t *testing.T) {
	longest := `"` + strings.Repeat("a", MaxIDBytes-2) + `"`
	tooLong := `"` + strings.Repeat("a", MaxIDBytes-1) + `"`
	if len(longest) != MaxIDBytes {
		t.Fatal("the fixture is wrong")
	}
	if _, err := NewDecoder(strings.NewReader(`{"jsonrpc":"2.0","id":` + longest + `,"method":"spec.get"}` + "\n")).Decode(); err != nil {
		t.Errorf("an id of %d bytes is allowed: %v", MaxIDBytes, err)
	}
	for _, line := range []string{
		`{"jsonrpc":"2.0","id":` + tooLong + `,"method":"spec.get"}`,
		`{"jsonrpc":"2.0","id":` + tooLong + `,"result":{}}`,
		`{"jsonrpc":"2.0","id":1` + strings.Repeat("0", MaxIDBytes) + `,"method":"spec.get"}`,
		`{"jsonrpc":"1.0","id":` + tooLong + `,"method":"spec.get"}`,
	} {
		_, err := NewDecoder(strings.NewReader(line + "\n")).Decode()
		var de *DecodeError
		if !errors.As(err, &de) || de.Code != CodeInvalidRequest || de.ID != nil {
			t.Errorf("want invalidRequest with no id to answer by, got %v (%+v)", err, de)
		}
	}
	m, _ := NewRequest(strings.Repeat("a", MaxIDBytes), MethodSpecGet, SpecGetParams{})
	if err := NewEncoder(io.Discard).Encode(m); err == nil {
		t.Error("the encoder sent an id over the limit")
	}
}
