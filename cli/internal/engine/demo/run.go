package demo

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/shalb/kube-dc/cli/internal/engine/protocol"
	"github.com/shalb/kube-dc/cli/internal/engine/server"
)

// How each scenario's run ends, beyond the message the coordinator gives:
//
//	success  every stage is done; the run succeeded.
//	failed   the first verification stage fails; the run failed.
//	stopped  the run ends before the first verification stage starts. The
//	         setup coordinator calls a run "stopped" when it ends because
//	         its context did, which over the protocol is a cancelled run.
//	blocked  the checks block, so run.start is refused.
//
// The terminal demo shows only the outcome; the stages here are the plan's.

// cancelledMessage ends a run that run.cancel stopped.
const cancelledMessage = "Cancelled — the simulated run was stopped before it finished; no host or cluster was changed."

// The prompts of a run, as a live install has them: a Git token before the
// stages that write the fleet repository, asked with prompt.secret, and the
// OpenBao unseal shares and root token after the stage that initializes
// OpenBao, shown with prompt.showOnce. Declining either stops the run.
const (
	// openBaoStage is the stage after which the shares are shown.
	openBaoStage = "openbao-init"
	// tokenDeclinedMessage ends a run whose token the person did not give.
	tokenDeclinedMessage = "Cancelled — no GitHub token was given, so the simulated run stopped before the stages that write the fleet repository; no host or cluster was changed."
	// sharesUnsavedMessage ends a run whose shares the person did not confirm
	// as saved.
	sharesUnsavedMessage = "Cancelled — the unseal shares were not confirmed as saved, so the simulated run stopped after OpenBao was initialized; no host or cluster was changed."
	// tokenUnaskedMessage and sharesUnshownMessage end a run whose prompt
	// could not be put to the person at all.
	tokenUnaskedMessage  = "Cancelled — the engine could not ask for a GitHub token, so the simulated run stopped before the stages that write the fleet repository; no host or cluster was changed."
	sharesUnshownMessage = "Cancelled — the engine could not show the unseal shares, so the simulated run stopped after OpenBao was initialized; no host or cluster was changed."
	// sharesSavedLine is logged once the person has saved the shares.
	sharesSavedLine = "Simulated: the unseal shares and root token were shown once and confirmed as saved; the engine has forgotten them."
	// tokenLine is logged once the person has given the token.
	tokenLine = "Simulated: a GitHub token was given; the engine keeps it in memory for this run only."
)

// tokenStages write the fleet repository and need the Git token.
var tokenStages = map[string]bool{"create-repo": true, "configure-remote": true, "commit-push": true}

// tokenPrompt asks for the Git token. The demo uses it for nothing.
var tokenPrompt = protocol.SecretPromptParams{Purpose: "git-token", Label: "GitHub token",
	Description: "Creates the fleet repository and pushes the first commit, so it needs permission to create a repository and write its contents. " +
		"Simulated: the demo uses it for nothing and keeps it in memory for this run only."}

// shares are the run's synthetic unseal shares and root token. They are
// derived from the run's ID, so a transcript is the same in every run, and
// are plainly not real.
func shares(runID string) protocol.ShowOncePromptParams {
	value := func(kind string, n int) string {
		sum := sha256.Sum256([]byte(fmt.Sprintf("kube-dc demo %s %s %d", kind, runID, n)))
		return fmt.Sprintf("SIMULATED-%s-%s-%d-%x", strings.ToUpper(kind), runID, n, sum[:8])
	}
	p := protocol.ShowOncePromptParams{Purpose: "openbao-unseal-shares", Title: "OpenBao unseal shares and root token",
		Description: "Simulated values. In a real install these are the only way to unseal OpenBao and to sign in to it as root: " +
			"give each share to a different person and keep the root token in a password manager. The engine shows them once and then forgets them."}
	for i := 1; i <= 5; i++ {
		p.Items = append(p.Items, protocol.ShowOnceItem{Label: fmt.Sprintf("Unseal share %d of 5", i), Value: value("share", i)})
	}
	p.Items = append(p.Items, protocol.ShowOnceItem{Label: "Root token", Value: value("root-token", 1)})
	return p
}

// failedStepError is the error of the stage the failed scenario fails.
const failedStepError = "simulated verification failed"

// run is one run of a session. Its fields are guarded by Session.runMu.
type run struct {
	status protocol.RunStatus
	cancel context.CancelFunc
	// cancelAsked is set by run.cancel before it answers. The run's context
	// is cancelled only once that answer is on its way; a run that waits for
	// the person to save its shares, which run.cancel does not interrupt,
	// reads this instead, so that it stops however soon the answer follows.
	cancelAsked bool
}

func (r *run) active() bool {
	return r.status.State == protocol.RunRunning || r.status.State == protocol.RunPaused
}

// RunStart starts a simulated run of the plan the caller reviewed. The run's
// events follow the answer: step.planned, a log line, the steps, and
// run.finished last.
//
// A demo run changes nothing, but it is approved as a live one is: after the
// plan hash and the checks, the engine asks the person with prompt.confirm,
// bound to the plan hash (server.ConfirmPlan), and checks the plan again
// after the answer. The run is the plan that was approved. A front end that
// asks no person cannot start one.
func (s *Session) RunStart(ctx context.Context, p protocol.RunStartParams) (protocol.RunStartResult, error) {
	approved, err := s.runnable(ctx, p.PlanHash, "the plan changed since it was reviewed")
	if err != nil {
		return protocol.RunStartResult{}, err
	}
	plan := preview(approved)
	if err := server.ConfirmPlan(ctx, s.front, "Simulated install of cluster "+plan.Cluster, plan); err != nil {
		return protocol.RunStartResult{}, err
	}
	// The draft may have changed while the person read the plan: what runs
	// must be what they approved. The run is made from the evaluation that
	// was shown, the draft snapshot and its plan, never from a later read of
	// the draft.
	if _, err := s.runnable(ctx, plan.PlanHash, "the plan changed while it was being approved"); err != nil {
		return protocol.RunStartResult{}, err
	}

	s.runMu.Lock()
	if s.closed {
		s.runMu.Unlock()
		return protocol.RunStartResult{}, server.ErrConnectionClosed
	}
	if busy := s.busyLocked(); busy != nil {
		s.runMu.Unlock()
		return protocol.RunStartResult{}, busy
	}
	steps := make([]protocol.StepState, 0, len(plan.Stages))
	for _, st := range plan.Stages {
		steps = append(steps, protocol.StepState{ID: st.ID, Title: st.Title, Status: protocol.StepPending})
	}
	runCtx, cancel := context.WithCancel(s.done)
	r := &run{cancel: cancel, status: protocol.RunStatus{RunID: "r-" + strconv.Itoa(len(s.byID)+1), SessionID: s.ID(),
		State: protocol.RunRunning, PlanHash: plan.PlanHash, Steps: steps, StartedAt: s.b.clock.Now()}}
	s.current, s.byID[r.status.RunID] = r, r
	s.running.Add(1)
	s.runMu.Unlock()

	begin := func(answered bool) {
		defer s.running.Done()
		defer cancel()
		if !answered {
			// Nobody learnt of the run: it never starts.
			s.runMu.Lock()
			s.end(r, protocol.RunCancelled)
			s.runMu.Unlock()
			return
		}
		s.execute(runCtx, r)
	}
	if !server.AfterAnswer(ctx, begin) {
		go begin(true)
	}
	return protocol.RunStartResult{RunID: r.status.RunID, SessionID: s.ID()}, nil
}

// runnable is the evaluation of the current draft, its snapshot and plan,
// when its plan hash is hash, its checks let it run, no run is going and the
// session is open; otherwise the refusal, with stale as the message when the
// hash differs.
func (s *Session) runnable(ctx context.Context, hash, stale string) (evaluation, error) {
	s.runMu.Lock()
	busy, closed := s.busyLocked(), s.closed
	s.runMu.Unlock()
	switch {
	case closed:
		return evaluation{}, server.ErrConnectionClosed
	case busy != nil:
		return evaluation{}, busy
	}
	ev, err := s.evaluate(ctx)
	if err != nil {
		return evaluation{}, err
	}
	if hash != preview(ev).PlanHash {
		return evaluation{}, &protocol.Error{Code: protocol.CodeStale, Message: stale,
			Data: &protocol.ErrorData{Reason: "stale-plan", NextAction: "Preview the plan again and review it."}}
	}
	if !ev.review.CanRun {
		return evaluation{}, &protocol.Error{Code: protocol.CodeBlocked,
			Message: "readiness checks block this run",
			Data:    &protocol.ErrorData{Reason: "checks-blocked", NextAction: "Run checks.run for the findings and resolve them."}}
	}
	return ev, nil
}

// busyLocked is the refusal of a run.start while a run is going, or nil. The
// caller holds runMu, so the answer is about the run it saw.
func (s *Session) busyLocked() *protocol.Error {
	if s.current != nil && s.current.active() {
		return &protocol.Error{Code: protocol.CodeBusy, Message: fmt.Sprintf("run %s is still going", s.current.status.RunID),
			Data: &protocol.ErrorData{Reason: "run-active", NextAction: "Wait for run.finished, or stop the run with run.cancel."}}
	}
	return nil
}

// execute plays the scenario. Every event is sent with runMu held, and the
// run's status records it before the lock is released.
func (s *Session) execute(ctx context.Context, r *run) {
	runID := r.status.RunID
	header := protocol.EventHeader{RunID: runID}

	s.runMu.Lock()
	planned := protocol.StepPlannedEvent{EventHeader: header, Steps: []protocol.Step{}}
	for _, st := range r.status.Steps {
		planned.Steps = append(planned.Steps, protocol.Step{ID: st.ID, Title: st.Title})
	}
	ok := s.emit(r, &planned) &&
		s.emit(r, &protocol.LogLineEvent{EventHeader: header, Stream: protocol.StreamEngine, Line: Banner})
	s.runMu.Unlock()
	if !ok {
		return
	}

	stop := s.stopAt(r)
	lastTokenStage := -1
	for i, st := range r.status.Steps {
		if tokenStages[st.ID] {
			lastTokenStage = i
		}
	}
	// token is the Git token while the run needs it. It is never sent, and
	// is dropped after the last stage that uses it.
	var token string
	for i := range r.status.Steps {
		if s.b.scenario == "stopped" && i == stop {
			s.complete(ctx, r)
			return
		}
		if !s.wait(ctx) {
			s.cancelled(r)
			return
		}
		id := r.status.Steps[i].ID // set when the run was made; never written again
		if tokenStages[id] && token == "" {
			var ok bool
			if token, ok = s.askToken(ctx, r); !ok {
				return
			}
		}
		s.runMu.Lock()
		if ctx.Err() != nil {
			s.runMu.Unlock()
			s.cancelled(r)
			return
		}
		step := &r.status.Steps[i]
		step.Status = protocol.StepActive
		failed := s.b.scenario == "failed" && i == stop
		ok := s.emit(r, &protocol.StepStartedEvent{EventHeader: header, ID: step.ID}) &&
			s.emit(r, &protocol.LogLineEvent{EventHeader: header, Stream: protocol.StreamEngine, StepID: step.ID, Line: "Simulated: " + step.Title})
		if ok {
			s.b.clock.Advance(StepTime)
			done := protocol.StepDoneEvent{EventHeader: header, ID: step.ID}
			step.Status = protocol.StepSucceeded
			if failed {
				done.Error = failedStepError
				step.Status, step.Detail = protocol.StepFailed, failedStepError
			}
			ok = s.emit(r, &done)
		}
		s.runMu.Unlock()
		if !ok {
			return
		}
		if i == lastTokenStage {
			token = ""
		}
		if failed {
			s.complete(ctx, r)
			return
		}
		if id == openBaoStage && !s.showShares(r) {
			return
		}
	}
	s.complete(ctx, r)
}

// askToken asks for the Git token on the run's context: run.cancel withdraws
// the prompt. It reports false when the run has ended instead: the token was
// declined, the prompt failed, or the run was stopped.
func (s *Session) askToken(ctx context.Context, r *run) (string, bool) {
	answer, err := s.front.PromptSecret(ctx, tokenPrompt)
	switch {
	case ctx.Err() != nil, errors.Is(err, server.ErrConnectionClosed):
		// Stopped, not declined: nobody refused anything.
		s.cancelled(r)
		return "", false
	case err != nil && !reachedThePerson(err):
		// The engine could not ask: nobody declined.
		s.finished(r, protocol.RunCancelled, tokenUnaskedMessage)
		return "", false
	case err != nil || !answer.Provided || answer.Value == "":
		s.finished(r, protocol.RunCancelled, tokenDeclinedMessage)
		return "", false
	}
	s.runMu.Lock()
	ok := s.emit(r, &protocol.LogLineEvent{EventHeader: protocol.EventHeader{RunID: r.status.RunID}, Stream: protocol.StreamEngine, Line: tokenLine})
	s.runMu.Unlock()
	return answer.Value, ok
}

// reachedThePerson reports whether a prompt that failed with err was put
// before the person: the front end answered it, with an error or with an
// answer that could not be read. Any other failure (too many prompts, no
// person to ask, a prompt that could not be sent) means it never was.
func reachedThePerson(err error) bool {
	var pe *protocol.Error
	if !errors.As(err, &pe) {
		return false
	}
	reason := ""
	if pe.Data != nil {
		reason = pe.Data.Reason
	}
	return reason != "too-many-prompts" && reason != "no-person-to-ask"
}

// showShares shows the run's unseal shares once. The prompt waits for its
// answer however the run ends (see server.Frontend): run.cancel does not
// withdraw it and takes effect once it is answered. It reports false when
// the run has ended instead. The values are dropped when it returns,
// whatever the answer.
func (s *Session) showShares(r *run) bool {
	answer, err := s.front.PromptShowOnce(s.done, shares(r.status.RunID))
	switch {
	case s.done.Err() != nil, errors.Is(err, server.ErrConnectionClosed):
		// The connection ended: nobody refused anything.
		s.cancelled(r)
		return false
	case err != nil && !reachedThePerson(err):
		// The engine could not show them: nobody declined.
		s.finished(r, protocol.RunCancelled, sharesUnshownMessage)
		return false
	case err != nil || !answer.Saved:
		// Shown, and not confirmed: an answer that could not be read, or an
		// error the front end answered with, is no confirmation.
		s.finished(r, protocol.RunCancelled, sharesUnsavedMessage)
		return false
	}
	s.runMu.Lock()
	ok := s.emit(r, &protocol.LogLineEvent{EventHeader: protocol.EventHeader{RunID: r.status.RunID}, Stream: protocol.StreamEngine, Line: sharesSavedLine})
	stop := r.cancelAsked
	s.runMu.Unlock()
	if ok && stop {
		s.cancelled(r)
		return false
	}
	return ok
}

// stopAt is the stage where the failed scenario fails and the stopped one
// stops: the first verification stage, or the last stage of a plan without
// one.
func (s *Session) stopAt(r *run) int {
	for i, st := range r.status.Steps {
		if strings.HasPrefix(st.ID, "verify-") {
			return i
		}
	}
	return len(r.status.Steps) - 1
}

// wait is the pace between two steps. It reports false when the run was
// stopped meanwhile.
func (s *Session) wait(ctx context.Context) bool {
	if s.b.pace <= 0 {
		return ctx.Err() == nil
	}
	t := time.NewTimer(s.b.pace)
	defer t.Stop()
	select {
	case <-t.C:
		return true
	case <-ctx.Done():
		return false
	}
}

// complete ends the run as the scenario does, with the coordinator's message:
// the sentence the terminal demo shows for the same scenario.
func (s *Session) complete(ctx context.Context, r *run) {
	message, err := s.b.coord.Run(ctx, s.b.scenario)
	if err != nil {
		s.cancelled(r)
		return
	}
	state := protocol.RunSucceeded
	switch s.b.scenario {
	case "failed":
		state = protocol.RunFailed
	case "stopped":
		state = protocol.RunCancelled
	}
	s.finished(r, state, message)
}

// cancelled ends a run that run.cancel or the end of the connection stopped.
func (s *Session) cancelled(r *run) { s.finished(r, protocol.RunCancelled, cancelledMessage) }

// finished records how the run ended and sends run.finished, its last event.
func (s *Session) finished(r *run, state protocol.RunState, message string) {
	s.runMu.Lock()
	defer s.runMu.Unlock()
	if !r.active() {
		return
	}
	s.end(r, state)
	event := protocol.RunFinishedEvent{EventHeader: protocol.EventHeader{RunID: r.status.RunID}, State: state, Message: message}
	if err := s.front.Emit(&event); err == nil && event.Seq > r.status.LastSeq {
		r.status.LastSeq = event.Seq
	}
}

// end records how the run ended. The caller holds runMu.
func (s *Session) end(r *run, state protocol.RunState) {
	now := s.b.clock.Now()
	r.status.State, r.status.FinishedAt = state, &now
}

// emit sends one event of the run, a pointer, with runMu held, and records
// the number the server sent it with. It reports false when the event could
// not be sent: the connection is over, and so is the run.
func (s *Session) emit(r *run, event any) bool {
	if err := s.front.Emit(event); err != nil {
		if r.active() {
			s.end(r, protocol.RunCancelled)
		}
		return false
	}
	if seq := seqOf(event); seq > r.status.LastSeq {
		r.status.LastSeq = seq
	}
	return true
}

// seqOf is the sequence number the server wrote into an event it was given a
// pointer to.
func seqOf(event any) int64 {
	switch e := event.(type) {
	case *protocol.StepPlannedEvent:
		return e.Seq
	case *protocol.StepStartedEvent:
		return e.Seq
	case *protocol.StepDoneEvent:
		return e.Seq
	case *protocol.StepSkippedEvent:
		return e.Seq
	case *protocol.LogLineEvent:
		return e.Seq
	case *protocol.RunFinishedEvent:
		return e.Seq
	}
	return 0
}

// RunStatus returns the run's state.
func (s *Session) RunStatus(_ context.Context, p protocol.RunRef) (protocol.RunStatus, error) {
	s.runMu.Lock()
	defer s.runMu.Unlock()
	r, err := s.find(p.RunID)
	if err != nil {
		return protocol.RunStatus{}, err
	}
	return snapshot(r.status), nil
}

// RunCancel stops the run before its next step and returns its state as it
// was asked. The run is stopped once this answer has its place, so the answer
// comes before the run's run.finished, state cancelled. A run that has ended
// is returned as it is.
func (s *Session) RunCancel(ctx context.Context, p protocol.RunRef) (protocol.RunStatus, error) {
	s.runMu.Lock()
	defer s.runMu.Unlock()
	r, err := s.find(p.RunID)
	if err != nil {
		return protocol.RunStatus{}, err
	}
	if r.active() {
		r.cancelAsked = true
	}
	if !server.AfterAnswer(ctx, func(bool) { r.cancel() }) {
		r.cancel()
	}
	return snapshot(r.status), nil
}

// find is the session's run with id, the latest or an earlier one. The
// caller holds runMu.
func (s *Session) find(id string) (*run, error) {
	r, ok := s.byID[id]
	if !ok {
		return nil, &protocol.Error{Code: protocol.CodeNotFound, Message: fmt.Sprintf("this session has no run %q", id),
			Data: &protocol.ErrorData{Reason: "unknown-run"}}
	}
	return r, nil
}

// snapshot is a copy of a status that shares nothing with the run.
func snapshot(st protocol.RunStatus) protocol.RunStatus {
	out := st
	out.Steps = append([]protocol.StepState{}, st.Steps...)
	if st.FinishedAt != nil {
		t := *st.FinishedAt
		out.FinishedAt = &t
	}
	return out
}
