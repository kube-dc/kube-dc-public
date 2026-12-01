package protocol

import "time"

// EventHeader starts the parameters of every event.
type EventHeader struct {
	// Seq orders the events of one session. It starts at 1, increases by one
	// and survives reconnects, so a front end can drop what it already has.
	Seq int64 `json:"seq"`
	// At is when the engine produced the event.
	At time.Time `json:"at"`
	// RunID names the run the event belongs to. It is absent for events
	// outside a run, such as findings from checks.run.
	RunID string `json:"runId,omitempty"`
}

// StepPlannedEvent announces every step of a run, once, before any step
// starts, so a front end can draw the whole list.
type StepPlannedEvent struct {
	EventHeader
	// Steps are in execution order.
	Steps []Step `json:"steps"`
}

// StepStartedEvent says a step began. Exactly one step.done or step.skipped
// for the same step follows.
type StepStartedEvent struct {
	EventHeader
	// ID is the step's slug.
	ID string `json:"id"`
}

// StepDoneEvent says a step finished.
type StepDoneEvent struct {
	EventHeader
	// ID is the step's slug.
	ID string `json:"id"`
	// Error is the failure message. It is absent when the step succeeded.
	Error string `json:"error,omitempty"`
}

// StepSkippedEvent says a step was not needed. A step can be skipped without
// having started.
type StepSkippedEvent struct {
	EventHeader
	// ID is the step's slug.
	ID string `json:"id"`
	// Reason says why.
	Reason string `json:"reason"`
}

// LogStream says where a log line came from.
type LogStream string

const (
	// StreamEngine: the engine's own narration.
	StreamEngine LogStream = "engine"
	// StreamScript: output of a fleet script, after redaction.
	StreamScript LogStream = "script"
	// StreamRemote: output of a command on a target host, after redaction.
	StreamRemote LogStream = "remote"
)

// LogLineEvent carries one line of detail log. Only redacted lines are sent:
// the engine removes secrets before a line reaches the protocol.
type LogLineEvent struct {
	EventHeader
	// Stream says where the line came from.
	Stream LogStream `json:"stream"`
	// StepID names the step that was active, when one was.
	StepID string `json:"stepId,omitempty"`
	// Line is the text, without its line ending.
	Line string `json:"line"`
}

// CheckResultEvent carries one finding as soon as it is known, while
// checks.run or hosts.discover is still working.
type CheckResultEvent struct {
	EventHeader
	// Revision is the draft revision the finding was made for. A front end
	// drops a finding for a revision older than the one it shows.
	Revision int64 `json:"revision"`
	// Source is the method whose work produced the finding: "checks.run" or
	// "hosts.discover".
	Source string `json:"source"`
	// Invocation repeats the label of the call that produced the finding. A
	// front end keeps only the findings of the call it is waiting for.
	Invocation string `json:"invocation,omitempty"`
	// Finding is the result.
	Finding Finding `json:"finding"`
}

// RunFinishedEvent is the last event of a run.
type RunFinishedEvent struct {
	EventHeader
	// State is how the run ended. It is never "running" or "paused".
	State RunState `json:"state"`
	// Message is one sentence for a person.
	Message string `json:"message"`
}
