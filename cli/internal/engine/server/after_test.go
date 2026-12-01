package server

import (
	"context"
	"errors"
	"testing"

	"github.com/shalb/kube-dc/cli/internal/engine/protocol"
)

// What a request asks to do after its answer starts once the answer is in
// the output, so its events come after the answer on the wire, in every run.
func TestAfterAnswerSendsBehindTheAnswer(t *testing.T) {
	for i := 0; i < 50; i++ {
		backend, session := newMock()
		answered := make(chan bool, 1)
		session.runStart = func(ctx context.Context, _ protocol.RunStartParams) (protocol.RunStartResult, error) {
			if !AfterAnswer(ctx, func(ok bool) {
				answered <- ok
				_ = session.front.Emit(protocol.StepPlannedEvent{EventHeader: protocol.EventHeader{RunID: "r-1"}, Steps: []protocol.Step{}})
			}) {
				t.Error("AfterAnswer refused the context of a request")
			}
			return protocol.RunStartResult{RunID: "r-1", SessionID: "s-test"}, nil
		}
		c := connect(t, backend)
		c.open(false)
		c.call(1, protocol.MethodRunStart, protocol.RunStartParams{PlanHash: "sha256:x"})
		c.result(c.next(), 1, nil)
		var planned protocol.StepPlannedEvent
		c.event(c.next(), protocol.EventStepPlanned, &planned)
		if !wait(t, answered, "the after-answer call") {
			t.Fatal("the answer was placed, but f was told it was not")
		}
	}
}

// A request that fails, or panics, has nothing to follow: f is told so and
// can clean up.
func TestAfterAnswerOnAFailedRequest(t *testing.T) {
	for _, fail := range []func(){
		func() {},
		func() { panic("the handler broke") },
	} {
		backend, session := newMock()
		answered := make(chan bool, 1)
		session.runStart = func(ctx context.Context, _ protocol.RunStartParams) (protocol.RunStartResult, error) {
			AfterAnswer(ctx, func(ok bool) { answered <- ok })
			fail()
			return protocol.RunStartResult{}, errors.New("no run")
		}
		c := connect(t, backend)
		c.open(false)
		c.call(1, protocol.MethodRunStart, protocol.RunStartParams{PlanHash: "sha256:x"})
		c.failure(c.next(), 1, protocol.CodeInternal)
		if wait(t, answered, "the after-answer call") {
			t.Fatal("f was told a failed request was answered")
		}
	}
}

// Outside a request, AfterAnswer declines and the caller does the work.
func TestAfterAnswerOutsideARequest(t *testing.T) {
	if AfterAnswer(context.Background(), func(bool) { t.Error("called") }) {
		t.Fatal("AfterAnswer accepted a context that belongs to no request")
	}
	a := &afterAnswer{}
	ctx := context.WithValue(context.Background(), afterKey{}, a)
	a.fire(true)
	if AfterAnswer(ctx, func(bool) { t.Error("called") }) {
		t.Fatal("AfterAnswer accepted a request that was answered already")
	}
}

// Given a pointer, Emit writes back the number and time the event was sent
// with, so a session can report the last number of its run.
func TestEmitWritesTheSequenceBack(t *testing.T) {
	backend, session := newMock()
	emitted := make(chan protocol.LogLineEvent, 1)
	session.checksRun = func(context.Context, protocol.ChecksRunParams) (protocol.ReadinessReport, error) {
		first := protocol.LogLineEvent{Stream: protocol.StreamEngine, Line: "one"}
		second := first
		second.Seq = 99 // overwritten
		if err := session.front.Emit(&first); err != nil {
			return protocol.ReadinessReport{}, err
		}
		if err := session.front.Emit(second); err != nil { // a value: nothing to write back
			return protocol.ReadinessReport{}, err
		}
		if second.Seq != 99 {
			t.Error("Emit changed an event passed by value")
		}
		emitted <- first
		return protocol.ReadinessReport{State: protocol.ReadinessReady, Findings: []protocol.Finding{}, Unresolved: []string{}}, nil
	}
	c := connect(t, backend)
	c.open(false)
	c.call(1, protocol.MethodChecksRun, protocol.ChecksRunParams{})
	var one, two protocol.LogLineEvent
	c.event(c.next(), protocol.EventLogLine, &one)
	c.event(c.next(), protocol.EventLogLine, &two)
	c.result(c.next(), 1, nil)
	got := wait(t, emitted, "the event")
	if got.Seq != one.Seq || !got.At.Equal(one.At) || one.Seq != 1 || two.Seq != 2 {
		t.Fatalf("written back %d at %s; sent %d at %s, then %d", got.Seq, got.At, one.Seq, one.At, two.Seq)
	}
}
