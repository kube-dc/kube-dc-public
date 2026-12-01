package protocol

// Prompts are requests the engine sends to a front end that declared
// ClientInfo.Prompts. The engine waits for the answer.
//
// The protocol does not authenticate a person. It relies on every program that
// speaks it being trusted front-end code: an adapter that serves an agent
// declares Prompts false and exposes no way to answer one, so a plan an agent
// drafted is approved in the desktop app or the terminal, by a person. A
// program that starts its own engine and answers its own prompts is outside
// what the protocol can prevent, exactly as it could run the commands itself.
//
// A prompt belongs to the work that asked it: a request of the front end
// (prompt.confirm during run.start, prompt.hostKey during hosts.discover) or a
// run (prompt.secret, prompt.showOnce). When that work stops before the prompt
// is answered, the engine sends prompt.withdrawn and the front end takes the
// prompt down. An answer that arrives after that is dropped. prompt.showOnce
// is the exception: it is never withdrawn while the connection lasts, because
// the values it shows cannot be shown again.
//
// A prompt still waiting for its answer when the connection drops is sent again
// after session.attach.

// HostKeyPromptParams asks a person to confirm the key of a host seen for the
// first time: the host has no pinned key yet. A key that differs from a
// pinned one is never asked about: the operation fails with
// CodeHostKeyMismatch. The engine asks only a front end that declared
// ClientInfo.Prompts; for any other the host stays untrusted and its host-key
// check unknown.
type HostKeyPromptParams struct {
	// HostID names the host in the draft.
	HostID string `json:"hostId"`
	// SSHTarget is what was dialed. The pin is bound to it: it is saved only
	// while the host still has this target.
	SSHTarget string `json:"sshTarget"`
	// Key is the key the host presented.
	Key HostKey `json:"key"`
	// Via lists the hosts the connection jumps through, each already verified.
	Via []string `json:"via,omitempty"`
}

// HostKeyPromptResult is the person's answer. Trust true with the fingerprint
// that was shown is the only way to trust the key.
type HostKeyPromptResult struct {
	// Trust is true when the person confirmed the fingerprint. The engine then
	// pins it in the draft, which raises the revision and changes the plan
	// hash. False leaves the host untrusted: nothing is pinned, and a run
	// cannot start until a key is.
	Trust bool `json:"trust"`
	// FingerprintSHA256 repeats the fingerprint the person saw, the Key's,
	// whatever the answer: an answer without it cannot be read and is a
	// refusal (reason "prompt-answer-invalid").
	// The engine refuses a trust for any other key (CodeRefused, reason
	// "fingerprint-mismatch") and pins nothing, as it refuses an approval of
	// another plan.
	FingerprintSHA256 string `json:"fingerprintSHA256"`
}

// ConfirmPromptParams asks a person to approve a plan before anything changes.
// The engine sends it during run.start, after the plan hash the caller named
// was found to be the current one, and checks the plan again after the
// answer: if the draft changed meanwhile, run.start fails with CodeStale.
type ConfirmPromptParams struct {
	// PlanHash identifies the plan being approved: plan.preview's PlanHash.
	PlanHash string `json:"planHash"`
	// Title names the action, for example "Install cluster demo".
	Title string `json:"title"`
	// Effects are the changes the person is approving, as plan.preview lists
	// them.
	Effects []Effect `json:"effects"`
	// TypedConfirmation, when present, is text the person must type exactly.
	// It is present when the plan wipes a disk: the stable identities of the
	// devices it wipes (Effect.Subject), in the order of Effects, joined by a
	// comma and a space. It is never a device path.
	TypedConfirmation string `json:"typedConfirmation,omitempty"`
}

// ConfirmPromptResult is the person's answer. Anything but approved true,
// the same plan hash and, when asked for, the exact typed text is a refusal:
// run.start then fails with CodeRefused and nothing changes.
type ConfirmPromptResult struct {
	// Approved is true when the person approved.
	Approved bool `json:"approved"`
	// PlanHash repeats the hash the person saw. The engine refuses an approval
	// for any other plan (reason "plan-hash-mismatch").
	PlanHash string `json:"planHash"`
	// Typed is what the person typed, when TypedConfirmation was set. It must
	// equal TypedConfirmation byte for byte (reason
	// "typed-confirmation-mismatch" otherwise).
	Typed string `json:"typed,omitempty"`
}

// SecretPromptParams asks a person for a secret the engine needs once, such as
// a Git token or a DNS API token. This is the only way a secret a person types
// reaches the engine.
type SecretPromptParams struct {
	// Purpose is a stable slug for what the secret is, for example
	// "git-token".
	Purpose string `json:"purpose"`
	// Label is what a person reads.
	Label string `json:"label"`
	// Description says what the secret is used for and what access it needs.
	Description string `json:"description,omitempty"`
}

// SecretPromptResult carries the secret to the engine. The engine keeps it in
// memory only, for as long as the work that asked needs it. It never writes
// it to disk, a log, an event, an answer or an error, and it removes a value
// of at least 8 bytes from anything it sends on the connection that carried
// it.
type SecretPromptResult struct {
	// Provided is false when the person declined. A Value sent with Provided
	// false is dropped.
	Provided bool `json:"provided"`
	// Value is the secret.
	Value string `json:"value,omitempty" secret:"true"`
}

// ShowOnceItem is one secret value shown to a person.
type ShowOnceItem struct {
	// Label names the value, for example "Unseal share 2 of 5".
	Label string `json:"label"`
	// Value is the secret.
	Value string `json:"value" secret:"true"`
}

// ShowOncePromptParams hands a person secrets the engine cannot show again, such as
// unseal shares. These values travel in this prompt only: never in an event,
// an answer, an error or a log line, and the engine removes them from anything
// else it sends on the connection. The front end shows them, never stores or
// logs them, and answers only after the person says they are saved. Until that
// answer the engine keeps the values in memory, never in the journal, and
// sends the prompt again after a dropped connection. Once Saved is
// acknowledged it forgets them and cannot send them again.
//
// It is never withdrawn while the connection lasts: run.cancel takes effect
// once it is answered.
type ShowOncePromptParams struct {
	// Purpose is a stable slug for what the values are, for example
	// "openbao-unseal-shares".
	Purpose string `json:"purpose"`
	// Title is what a person reads.
	Title string `json:"title"`
	// Description says what the values are for and what losing them means.
	Description string `json:"description,omitempty"`
	// Items are the values.
	Items []ShowOnceItem `json:"items"`
}

// ShowOncePromptResult is the person's answer.
type ShowOncePromptResult struct {
	// Saved is true when the person confirmed they stored the values. False
	// is not a confirmation: the engine does not go on as if the values were
	// saved, and what the work that showed them does next is the engine's
	// to say in its events (the demo engine stops its run, state cancelled).
	Saved bool `json:"saved"`
}

// PromptWithdrawnEvent says the engine no longer waits for the answer to a
// prompt it sent on this connection. The front end takes the prompt down; an
// answer it still sends is dropped and approves nothing. It says nothing more
// about the work that asked: in 1.0 the cause is always that the request or
// run that asked was cancelled, and then it comes before the answer of that
// request or the run.finished of that run; a later minor may add other causes
// (DT4: the prompt was answered on another connection of the session), with
// a member that names them, and a front end does not infer from the event
// alone that the work stopped. It is sent only for a prompt the engine has
// not received an answer to on this connection, and never for
// prompt.showOnce while the connection lasts. Like engine.hello it is a
// notification about the connection: it has no sequence number and is never
// replayed.
type PromptWithdrawnEvent struct {
	// PromptID is the id of the prompt, as the engine sent it ("p3").
	PromptID string `json:"promptId"`
}
