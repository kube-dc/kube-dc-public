package protocol

// PlanStage is one operation in the proposed sequence.
type PlanStage struct {
	// ID is the stage's stable slug.
	ID string `json:"id"`
	// Title is what a person reads.
	Title string `json:"title"`
	// Scopes name the places the stage can read or change.
	Scopes []string `json:"scopes"`
	// Target names the host the stage runs on, when it runs on one.
	Target string `json:"target,omitempty"`
	// PotentialWrite is true when the stage can change something.
	PotentialWrite bool `json:"potentialWrite"`
	// Condition says when live discovery will skip the stage.
	Condition string `json:"condition,omitempty"`
}

// EffectKind names a change that cannot be undone.
type EffectKind string

const (
	// EffectDiskWipe: every byte on a device is lost.
	EffectDiskWipe EffectKind = "disk-wipe"
	// EffectHostChange: packages, kernel settings or services change on a host.
	EffectHostChange EffectKind = "host-change"
	// EffectFleetPush: a commit is pushed to the fleet repository.
	EffectFleetPush EffectKind = "fleet-push"
)

// Effect is one change the run will make that a person must have seen.
type Effect struct {
	// Kind names the change.
	Kind EffectKind `json:"kind"`
	// Target names where it happens: a host ID or a repository.
	Target string `json:"target"`
	// Subject names what is changed. For a disk wipe it is the device's
	// stable identity in the installer's form, "wwn:<WWN>" or
	// "path:/dev/disk/by-id/<name>", and never a device path; a wipe with
	// any other subject is not offered for approval.
	Subject string `json:"subject,omitempty"`
	// Summary is one sentence a person reads before approving.
	Summary string `json:"summary"`
}

// FileChange is one file of the fleet commit.
type FileChange struct {
	// Path is relative to the repository root.
	Path string `json:"path"`
	// Encrypted is true when the file is written encrypted. Its content is
	// never sent.
	Encrypted bool `json:"encrypted,omitempty"`
	// AddedLines counts lines added.
	AddedLines int `json:"addedLines,omitempty"`
	// RemovedLines counts lines removed.
	RemovedLines int `json:"removedLines,omitempty"`
}

// FleetCommit describes what the run writes to Git.
type FleetCommit struct {
	// Repository is the remote, without credentials.
	Repository string `json:"repository"`
	// Branch is the branch the commit goes to.
	Branch string `json:"branch"`
	// Files are the files the commit touches.
	Files []FileChange `json:"files"`
}

// PlanPreviewParams asks for the plan of the current draft.
type PlanPreviewParams struct{}

// PlanPreview is what a run of the current draft would do. Approval is bound
// to PlanHash: run.start names it, and prompt.confirm shows it.
type PlanPreview struct {
	// Revision is the draft revision the plan was built from.
	Revision int64 `json:"revision"`
	// Cluster is the cluster's name.
	Cluster string `json:"cluster"`
	// InputHash identifies the draft.
	InputHash string `json:"inputHash"`
	// PlanHash identifies this exact plan, including pinned host keys.
	PlanHash string `json:"planHash"`
	// Stages are in execution order.
	Stages []PlanStage `json:"stages"`
	// Effects are the changes a person must approve.
	Effects []Effect `json:"effects"`
	// FleetCommit is what goes to Git, when the plan pushes.
	FleetCommit *FleetCommit `json:"fleetCommit,omitempty"`
	// Unresolved lists what the plan could not decide yet, as stable slugs. A
	// live engine does not run a plan with unresolved items. A demo engine
	// lists here the production gates it does not close, and runs anyway:
	// its run changes nothing.
	Unresolved []string `json:"unresolved"`
}
