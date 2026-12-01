package protocol

// EngineMode says whether the engine works on real systems.
type EngineMode string

const (
	// ModeLive: the engine reaches real hosts, Git and clusters.
	ModeLive EngineMode = "live"
	// ModeDemo: the engine serves a synthetic scenario and changes nothing.
	ModeDemo EngineMode = "demo"
)

// Capability names an optional part of the protocol. An engine lists the ones
// it offers in Hello; calling a method whose capability is missing fails with
// CodeUnsupported.
type Capability string

const (
	// CapabilityRunPause: run.pause and run.resume.
	CapabilityRunPause Capability = "run.pause"
	// CapabilitySessionAttach: session.list and session.attach, with replay of
	// missed events. Provisional: no engine lists it before the minor version
	// that fixes those methods (Method.Provisional).
	CapabilitySessionAttach Capability = "session.attach"
)

// EngineInfo identifies the engine build.
type EngineInfo struct {
	// Version is the kube-dc release, for example "v0.9.25".
	Version string `json:"version"`
	// Commit is the source commit of the build.
	Commit string `json:"commit,omitempty"`
	// OS is the engine host's operating system, as GOOS names it.
	OS string `json:"os"`
	// Arch is the engine host's architecture, as GOARCH names it.
	Arch string `json:"arch"`
	// Mode says whether this engine changes real systems.
	Mode EngineMode `json:"mode"`
	// Scenario names the synthetic scenario of a demo engine.
	Scenario string `json:"scenario,omitempty"`
}

// ClientInfo identifies the front end.
type ClientInfo struct {
	// Name is the front end, for example "kube-dc-desktop".
	Name string `json:"name"`
	// Version is the front end's own release.
	Version string `json:"version"`
	// Actor names who is driving, for the session journal: a person's front
	// end or an agent. It is a label, not an identity proof.
	Actor string `json:"actor,omitempty"`
	// Prompts is true when this front end puts prompts in front of a person
	// and returns that person's answer. An adapter that serves an agent sets
	// it to false: the engine then never sends it a prompt, and an action
	// that needs one fails with CodeRefused unless a front end with Prompts
	// set is attached to the same session to answer it.
	Prompts bool `json:"prompts"`
}

// Hello is the first message on the stream. The engine sends it unasked, before
// it reads anything, so a front end can refuse an incompatible engine without
// sending a request.
type Hello struct {
	// Protocol is the version the engine speaks.
	Protocol Version `json:"protocol"`
	// Engine identifies the build.
	Engine EngineInfo `json:"engine"`
	// Capabilities lists the optional parts this engine offers.
	Capabilities []Capability `json:"capabilities"`
}

// InitializeParams opens the conversation. Every other method fails with
// CodeNotInitialized until this one has succeeded.
type InitializeParams struct {
	// Protocol is the version the front end speaks.
	Protocol Version `json:"protocol"`
	// Client identifies the front end.
	Client ClientInfo `json:"client"`
}

// InitializeResult confirms the conversation.
type InitializeResult struct {
	// Protocol is the engine's own version, as in engine.hello. Toward a
	// front end of an older minor the engine sends no prompt that minor
	// lacks; events it lacks still come, and a front end reads their
	// sequence number and ignores the rest.
	Protocol Version `json:"protocol"`
	// SessionID names the session this connection works in. A new connection
	// starts in a new draft session of its own; every spec, hosts, checks,
	// plan and run call acts on that session until session.attach moves the
	// connection to another one. A front end hands a draft to a person by
	// giving them this ID.
	SessionID string `json:"sessionId"`
	// Capabilities lists the optional parts available to this front end.
	Capabilities []Capability `json:"capabilities"`
}

// ShutdownParams asks the engine to stop reading requests and exit. An active
// run keeps going when the engine was started to outlive its connection.
type ShutdownParams struct{}

// CancelParams asks the engine to stop working on a request this front end
// sent and has not had an answer to. When the work stops because of it, that
// request is answered with CodeCancelled; a request that finishes anyway is
// answered as usual. Naming a request that is unknown or already answered
// succeeds and does nothing.
//
// It stops a call, not a run: a run that has started is stopped with
// run.cancel.
type CancelParams struct {
	// RequestID is the id of the request to cancel, as the JSON text it was
	// sent with: 7 for the number 7, "abc" with its quotes for the string
	// abc.
	RequestID string `json:"requestId"`
}

// Empty is the result of a method that returns nothing.
type Empty struct{}
