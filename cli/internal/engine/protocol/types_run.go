package protocol

import "time"

// RunState is where a run stands.
type RunState string

const (
	// RunRunning: steps are executing.
	RunRunning RunState = "running"
	// RunPaused: the run waits between two steps.
	RunPaused RunState = "paused"
	// RunSucceeded: every step finished and the cluster was accepted.
	RunSucceeded RunState = "succeeded"
	// RunFailed: a step failed.
	RunFailed RunState = "failed"
	// RunCancelled: a person stopped the run.
	RunCancelled RunState = "cancelled"
	// RunInspectionRequired: the engine cannot tell whether a step took
	// effect. A person must inspect before anything runs again.
	RunInspectionRequired RunState = "inspection-required"
)

// StepStatus is where one step stands.
type StepStatus string

const (
	// StepPending: announced, not started.
	StepPending StepStatus = "pending"
	// StepActive: started, not finished.
	StepActive StepStatus = "active"
	// StepSucceeded: finished without error.
	StepSucceeded StepStatus = "done"
	// StepFailed: finished with an error.
	StepFailed StepStatus = "failed"
	// StepSkipped: not needed for this run.
	StepSkipped StepStatus = "skipped"
)

// Step is one milestone of a run.
type Step struct {
	// ID is the step's stable slug, for example "flux-install".
	ID string `json:"id"`
	// Title is what a person reads.
	Title string `json:"title"`
}

// StepState is a step with its current status.
type StepState struct {
	// ID is the step's stable slug.
	ID string `json:"id"`
	// Title is what a person reads.
	Title string `json:"title"`
	// Status is where the step stands.
	Status StepStatus `json:"status"`
	// Detail is the failure message or the reason for skipping.
	Detail string `json:"detail,omitempty"`
}

// RunStartParams starts a run of the plan a person approved. The engine asks
// for that approval itself with prompt.confirm before it changes anything, and
// fails with CodeRefused when it is declined, when the approval names another
// plan hash, or when no front end of the session asks a person. It checks the
// plan once more after the approval and fails with CodeStale when the draft
// changed meanwhile. The run that starts is the plan that was approved.
type RunStartParams struct {
	// PlanHash is the hash of the plan the caller reviewed. A different
	// current plan fails with CodeStale.
	PlanHash string `json:"planHash"`
}

// RunStartResult identifies the run that started. On the connection that sent
// run.start it is on the wire before the run's first event. Another
// connection of the session (DT4) learns the run from the events themselves,
// whose header names it, and from run.status.
type RunStartResult struct {
	// RunID names the run in events and later calls.
	RunID string `json:"runId"`
	// SessionID names the journal the run writes, for session.attach.
	SessionID string `json:"sessionId"`
}

// RunRef names a run. It is the parameter of run.status, run.cancel, run.pause
// and run.resume.
type RunRef struct {
	// RunID names the run.
	RunID string `json:"runId"`
}

// RunStatus is the state of a run.
type RunStatus struct {
	// RunID names the run.
	RunID string `json:"runId"`
	// SessionID names the run's journal.
	SessionID string `json:"sessionId"`
	// State is where the run stands.
	State RunState `json:"state"`
	// PlanHash identifies the plan being run.
	PlanHash string `json:"planHash"`
	// Steps are in execution order.
	Steps []StepState `json:"steps"`
	// StartedAt is when the run started.
	StartedAt time.Time `json:"startedAt"`
	// FinishedAt is when the run ended. It is absent while the run is active.
	FinishedAt *time.Time `json:"finishedAt,omitempty"`
	// LastSeq is the sequence number of the last event the run emitted.
	LastSeq int64 `json:"lastSeq"`
}

// SessionState is where a session stands. Like every session.* type it is
// provisional (Method.Provisional) until an engine offers session.attach.
type SessionState string

const (
	// SessionDraft: the draft is being edited or reviewed; no run has started.
	SessionDraft SessionState = "draft"
	// SessionRunning: its run is active or paused.
	SessionRunning SessionState = "running"
	// SessionEnded: its run has ended; RunState says how.
	SessionEnded SessionState = "ended"
)

// SessionSummary is one journal on the engine host. Provisional, as
// SessionState.
type SessionSummary struct {
	// ID names the session.
	ID string `json:"id"`
	// Cluster is the cluster the session installs or changes.
	Cluster string `json:"cluster"`
	// State is where the session stands.
	State SessionState `json:"state"`
	// CreatedAt is when the session was opened.
	CreatedAt time.Time `json:"createdAt"`
	// RunID names the run. It is absent while the session is a draft.
	RunID string `json:"runId,omitempty"`
	// RunState is where the run stands. It is absent while the session is a
	// draft.
	RunState RunState `json:"runState,omitempty"`
}

// SessionListParams asks for the journals on the engine host. Provisional,
// as SessionState.
type SessionListParams struct{}

// SessionListResult is the journals on the engine host.
type SessionListResult struct {
	// Sessions are newest first.
	Sessions []SessionSummary `json:"sessions"`
}

// SessionAttachParams joins a session after a dropped connection or a
// restarted front end. The engine first sends again every event after
// AfterSeq, in order and with their original sequence numbers, then answers.
// A prompt that was still waiting for its answer is sent again afterwards, to
// a front end that declared ClientInfo.Prompts. From then on the connection
// works in that session instead of the one engine.initialize gave it.
// Provisional, as SessionState.
type SessionAttachParams struct {
	// SessionID names the session.
	SessionID string `json:"sessionId"`
	// AfterSeq is the last sequence number the caller has seen. Zero replays
	// from the start.
	AfterSeq int64 `json:"afterSeq"`
}

// SessionAttachResult is the state of the session after the replay.
type SessionAttachResult struct {
	// Session is the session's state.
	Session SessionSummary `json:"session"`
	// Status is the run's state. It is absent while the session is a draft,
	// which is how a person's front end joins a draft an agent prepared.
	Status *RunStatus `json:"status,omitempty"`
	// Replayed counts the events that were sent again.
	Replayed int `json:"replayed"`
}
