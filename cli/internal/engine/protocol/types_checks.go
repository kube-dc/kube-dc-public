package protocol

import "time"

// FindingStatus is the outcome of one check.
type FindingStatus string

const (
	// StatusPass: nothing to do.
	StatusPass FindingStatus = "pass"
	// StatusWarning: the install can go on; a person should read it.
	StatusWarning FindingStatus = "warning"
	// StatusBlocked: the install cannot go on until this is fixed.
	StatusBlocked FindingStatus = "blocked"
	// StatusUnknown: the check could not decide. It blocks like StatusBlocked.
	StatusUnknown FindingStatus = "unknown"
	// StatusNotApplicable: the check does not apply to this draft.
	StatusNotApplicable FindingStatus = "not-applicable"
)

// Finding is one check result with what to do about it.
type Finding struct {
	// ID is stable for the same check on the same resource.
	ID string `json:"id"`
	// Category groups findings for display, for example "hosts" or "dns".
	Category string `json:"category"`
	// Scope says what kind of thing was checked, for example "host".
	Scope string `json:"scope,omitempty"`
	// Resource names the thing checked, for example a host ID.
	Resource string `json:"resource,omitempty"`
	// Status is the outcome.
	Status FindingStatus `json:"status"`
	// Detail is one sentence describing what was found.
	Detail string `json:"detail"`
	// NextAction is the fix, when there is something to fix.
	NextAction string `json:"nextAction,omitempty"`
	// ObservedAt is when the check ran.
	ObservedAt time.Time `json:"observedAt"`
}

// ChecksRunParams runs the readiness checks for the current draft. Checks only
// read. Each finding is also sent as a check.result event as it arrives.
type ChecksRunParams struct {
	// Invocation is a label the caller chooses for this call. The engine
	// repeats it in every check.result event the call produces and in the
	// result, so findings of two calls on the same draft can be told apart.
	Invocation string `json:"invocation,omitempty"`
	// Categories limits the run. Empty means every check.
	Categories []string `json:"categories,omitempty"`
}

// ReadinessState summarises a readiness report.
type ReadinessState string

const (
	// ReadinessReady: nothing blocks.
	ReadinessReady ReadinessState = "ready"
	// ReadinessBlocked: at least one finding blocks.
	ReadinessBlocked ReadinessState = "blocked"
	// ReadinessUnresolved: something could not be checked yet.
	ReadinessUnresolved ReadinessState = "unresolved"
)

// ReadinessReport is the result of the checks for one compiled draft. It is a
// review artifact: on its own it does not authorize a run.
type ReadinessReport struct {
	// Revision is the draft revision that was checked.
	Revision int64 `json:"revision"`
	// Invocation repeats the label of the call that produced the report.
	Invocation string `json:"invocation,omitempty"`
	// State summarises the findings.
	State ReadinessState `json:"state"`
	// Cluster is the cluster's name.
	Cluster string `json:"cluster"`
	// Profile is the install profile the draft was qualified against.
	Profile string `json:"profile,omitempty"`
	// InputHash identifies the draft that was checked.
	InputHash string `json:"inputHash"`
	// PlanHash identifies the plan that was checked.
	PlanHash string `json:"planHash"`
	// BlockedCount counts findings whose status is "blocked". A finding whose
	// status is "unknown" blocks too and is in none of the three counts.
	BlockedCount int `json:"blockedCount"`
	// WarningCount counts findings a person should read.
	WarningCount int `json:"warningCount"`
	// PassedCount counts findings that passed.
	PassedCount int `json:"passedCount"`
	// Findings are in display order.
	Findings []Finding `json:"findings"`
	// Unresolved lists what could not be checked, as stable slugs.
	Unresolved []string `json:"unresolved"`
}
