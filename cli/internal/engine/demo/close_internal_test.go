package demo

import (
	"context"
	"errors"
	"testing"

	"github.com/shalb/kube-dc/cli/internal/engine/protocol"
	"github.com/shalb/kube-dc/cli/internal/engine/server"
)

// A run.start that is still being handled when its session closes, as one the
// server leaves behind after its grace period, starts no run: nothing would
// stop it and Close would not wait for it.
func TestNoRunStartsAfterClose(t *testing.T) {
	b, err := New(Options{Scenario: "success"})
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	s := newSession(b, nil, "s-1")
	plan, err := s.PlanPreview(context.Background(), protocol.PlanPreviewParams{})
	if err != nil {
		t.Fatal(err)
	}
	s.Close()
	if _, err := s.RunStart(context.Background(), protocol.RunStartParams{PlanHash: plan.PlanHash}); !errors.Is(err, server.ErrConnectionClosed) {
		t.Fatalf("run.start after Close: %v", err)
	}
	if s.current != nil || len(s.byID) != 0 {
		t.Fatal("a run was recorded after Close")
	}
}

// closedFront is a front end whose connection has ended: every prompt says
// so, and the events the run still sends are kept.
type closedFront struct {
	server.Frontend
	err    error // what every prompt fails with
	events []any
}

func (f *closedFront) Client() protocol.ClientInfo { return protocol.ClientInfo{Prompts: true} }
func (f *closedFront) Emit(e any) error            { f.events = append(f.events, e); return nil }
func (f *closedFront) PromptSecret(context.Context, protocol.SecretPromptParams) (protocol.SecretPromptResult, error) {
	return protocol.SecretPromptResult{}, f.err
}
func (f *closedFront) PromptShowOnce(context.Context, protocol.ShowOncePromptParams) (protocol.ShowOncePromptResult, error) {
	return protocol.ShowOncePromptResult{}, f.err
}
func (f *closedFront) Redact(...string) error { return nil }
func (f *closedFront) Redacts(string) bool    { return false }

// A connection that ends while the token is asked for or the shares are
// shown refused nothing: the run ends as stopped, never as declined, even
// before the session's own context is cancelled. A prompt the engine could
// not put to the person is not a decline either.
func TestAPromptThatFailedIsNoRefusal(t *testing.T) {
	b, err := New(Options{Scenario: "success"})
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	busy := &protocol.Error{Code: protocol.CodeBusy, Message: "16 prompts are waiting", Data: &protocol.ErrorData{Reason: "too-many-prompts"}}
	unreadable := &protocol.Error{Code: protocol.CodeRefused, Message: "could not be read", Data: &protocol.ErrorData{Reason: "prompt-answer-invalid"}}
	for _, tc := range []struct {
		name string
		ask  func(*Session, *run) bool
		err  error
		want string
	}{
		{"token, connection ended", func(s *Session, r *run) bool { _, ok := s.askToken(context.Background(), r); return ok }, server.ErrConnectionClosed, cancelledMessage},
		{"shares, connection ended", func(s *Session, r *run) bool { return s.showShares(r) }, server.ErrConnectionClosed, cancelledMessage},
		{"token, not asked", func(s *Session, r *run) bool { _, ok := s.askToken(context.Background(), r); return ok }, busy, tokenUnaskedMessage},
		{"shares, not shown", func(s *Session, r *run) bool { return s.showShares(r) }, busy, sharesUnshownMessage},
		{"shares, answer unreadable", func(s *Session, r *run) bool { return s.showShares(r) }, unreadable, sharesUnsavedMessage},
		{"token, answer unreadable", func(s *Session, r *run) bool { _, ok := s.askToken(context.Background(), r); return ok }, unreadable, tokenDeclinedMessage},
	} {
		name, ask := tc.name, tc.ask
		t.Run(name, func(t *testing.T) {
			front := &closedFront{err: tc.err}
			s := newSession(b, front, "s-1")
			r := &run{cancel: func() {}, status: protocol.RunStatus{RunID: "r-1", State: protocol.RunRunning}}
			if ask(s, r) {
				t.Fatal("the run went on")
			}
			if len(front.events) != 1 {
				t.Fatalf("events: %+v", front.events)
			}
			f, ok := front.events[0].(*protocol.RunFinishedEvent)
			if !ok || f.State != protocol.RunCancelled || f.Message != tc.want {
				t.Fatalf("run.finished: %+v", front.events[0])
			}
		})
	}
}
