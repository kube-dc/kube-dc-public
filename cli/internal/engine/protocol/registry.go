package protocol

import "reflect"

// Kind says who sends a message and whether it is answered.
type Kind string

const (
	// KindRequest: the front end asks, the engine answers.
	KindRequest Kind = "request"
	// KindEvent: the engine reports; there is no answer.
	KindEvent Kind = "event"
	// KindPrompt: the engine asks, the front end answers for a person.
	KindPrompt Kind = "prompt"
)

// Method is one entry of the protocol.
type Method struct {
	// Name is the JSON-RPC method.
	Name string
	// Kind says who sends it.
	Kind Kind
	// Params is the type of the "params" member.
	Params reflect.Type
	// Result is the type of the "result" member. Events have none.
	Result reflect.Type
	// Since is the protocol version that introduced the method.
	Since Version
	// Capability, when set, is the capability an engine must list in Hello to
	// offer the method.
	Capability Capability
	// Summary is one line for the generated reference.
	Summary string
	// Person, for a request, means that only a front end that puts prompts
	// before a person (ClientInfo.Prompts) may call it: the request is itself
	// a person's decision, such as trusting a host key. Any other front end
	// is refused with CodeRefused, reason "no-person-to-ask".
	Person bool
	// Provisional means the method is not part of the stable protocol: no
	// engine has offered its capability, so it has never been on the wire.
	// Its shape may still change in the minor version that first offers
	// the capability, which then becomes its Since and drops this mark.
	// Until then a front end does not call it, and an engine does not list
	// its capability.
	Provisional bool
}

// Sequenced reports whether m is one of a session's numbered events, which
// embed EventHeader and are replayed by session.attach. engine.hello and
// prompt.withdrawn are notifications about the connection instead: they carry
// no sequence number and are never replayed.
func (m Method) Sequenced() bool {
	return m.Kind == KindEvent && m.Name != MethodHello && m.Name != EventPromptWithdrawn
}

func t[T any]() reflect.Type { return reflect.TypeFor[T]() }

// v10 is 1.0, the first stable version. Every method of 1.0 names it, those
// of the 0.x versions included: what came before 1.0 is history, in the
// protocol document.
var v10 = Version{Major: 1, Minor: 0}

// Method names. A front end and the engine both refer to these.
const (
	MethodHello      = "engine.hello"
	MethodInitialize = "engine.initialize"
	MethodShutdown   = "engine.shutdown"
	MethodCancel     = "engine.cancel"

	MethodSpecDescribe = "spec.describe"
	MethodSpecGet      = "spec.get"
	MethodSpecSet      = "spec.set"
	MethodSpecImport   = "spec.import"
	MethodSpecExport   = "spec.export"

	MethodHostsList     = "hosts.list"
	MethodHostsSet      = "hosts.set"
	MethodHostsTrust    = "hosts.trust"
	MethodHostsDiscover = "hosts.discover"

	MethodChecksRun   = "checks.run"
	MethodPlanPreview = "plan.preview"

	MethodRunStart  = "run.start"
	MethodRunStatus = "run.status"
	MethodRunCancel = "run.cancel"
	MethodRunPause  = "run.pause"
	MethodRunResume = "run.resume"

	MethodSessionList   = "session.list"
	MethodSessionAttach = "session.attach"

	EventStepPlanned = "step.planned"
	EventStepStarted = "step.started"
	EventStepDone    = "step.done"
	EventStepSkipped = "step.skipped"
	EventLogLine     = "log.line"
	EventCheckResult = "check.result"
	EventRunFinished = "run.finished"

	EventPromptWithdrawn = "prompt.withdrawn"

	PromptHostKey  = "prompt.hostKey"
	PromptConfirm  = "prompt.confirm"
	PromptSecret   = "prompt.secret"
	PromptShowOnce = "prompt.showOnce"
)

// Namespaces lists the method prefixes the protocol uses. "fleet" and "doctor"
// are reserved for the operator screens and have no methods yet.
var Namespaces = []string{"engine", "spec", "hosts", "checks", "plan", "run", "session", "step", "log", "check", "prompt", "fleet", "doctor"}

// Methods is the whole protocol, in the order the reference lists it.
var Methods = []Method{
	{Name: MethodHello, Kind: KindEvent, Params: t[Hello](), Since: v10,
		Summary: "First message on the stream: the engine's protocol version, build and capabilities."},
	{Name: MethodInitialize, Kind: KindRequest, Params: t[InitializeParams](), Result: t[InitializeResult](), Since: v10,
		Summary: "Open the conversation. Fails with versionMismatch when the two sides cannot work together."},
	{Name: MethodShutdown, Kind: KindRequest, Params: t[ShutdownParams](), Result: t[Empty](), Since: v10,
		Summary: "Stop reading requests and exit. The answer is the last message the engine sends."},
	{Name: MethodCancel, Kind: KindRequest, Params: t[CancelParams](), Result: t[Empty](), Since: v10,
		Summary: "Stop working on a request that has not been answered yet. It is answered with cancelled when it stops because of that."},

	{Name: MethodSpecDescribe, Kind: KindRequest, Params: t[SpecDescribeParams](), Result: t[SpecDescribeResult](), Since: v10,
		Summary: "The install form's sections and fields."},
	{Name: MethodSpecGet, Kind: KindRequest, Params: t[SpecGetParams](), Result: t[SpecState](), Since: v10,
		Summary: "The current draft: every field's value, visibility and error."},
	{Name: MethodSpecSet, Kind: KindRequest, Params: t[SpecSetParams](), Result: t[SpecState](), Since: v10,
		Summary: "Change fields of the draft."},
	{Name: MethodSpecImport, Kind: KindRequest, Params: t[SpecImportParams](), Result: t[SpecImportResult](), Since: v10,
		Summary: "Replace the draft with the content of a settings file."},
	{Name: MethodSpecExport, Kind: KindRequest, Params: t[SpecExportParams](), Result: t[SpecExportResult](), Since: v10,
		Summary: "The draft as a settings file."},

	{Name: MethodHostsList, Kind: KindRequest, Params: t[HostsListParams](), Result: t[HostsListResult](), Since: v10,
		Summary: "The servers the draft declares."},
	{Name: MethodHostsSet, Kind: KindRequest, Params: t[HostsSetParams](), Result: t[HostsListResult](), Since: v10,
		Summary: "Replace the declared servers."},
	{Name: MethodHostsTrust, Kind: KindRequest, Params: t[HostsTrustParams](), Result: t[HostsListResult](), Since: v10, Person: true,
		Summary: "Pin a host key a person has confirmed."},
	{Name: MethodHostsDiscover, Kind: KindRequest, Params: t[HostsDiscoverParams](), Result: t[HostsDiscoverResult](), Since: v10,
		Summary: "Inspect servers with read-only commands."},

	{Name: MethodChecksRun, Kind: KindRequest, Params: t[ChecksRunParams](), Result: t[ReadinessReport](), Since: v10,
		Summary: "Run the readiness checks for the draft."},
	{Name: MethodPlanPreview, Kind: KindRequest, Params: t[PlanPreviewParams](), Result: t[PlanPreview](), Since: v10,
		Summary: "What a run of the draft would do, with the hash approval is bound to."},

	{Name: MethodRunStart, Kind: KindRequest, Params: t[RunStartParams](), Result: t[RunStartResult](), Since: v10,
		Summary: "Start a run of the reviewed plan. Returns once the run has started; run.finished ends it."},
	{Name: MethodRunStatus, Kind: KindRequest, Params: t[RunRef](), Result: t[RunStatus](), Since: v10,
		Summary: "The state of a run and its steps."},
	{Name: MethodRunCancel, Kind: KindRequest, Params: t[RunRef](), Result: t[RunStatus](), Since: v10,
		Summary: "Stop a run at the next safe point."},
	{Name: MethodRunPause, Kind: KindRequest, Params: t[RunRef](), Result: t[RunStatus](), Since: v10, Capability: CapabilityRunPause,
		Summary: "Hold a run before its next step."},
	{Name: MethodRunResume, Kind: KindRequest, Params: t[RunRef](), Result: t[RunStatus](), Since: v10, Capability: CapabilityRunPause,
		Summary: "Continue a paused run."},

	{Name: MethodSessionList, Kind: KindRequest, Params: t[SessionListParams](), Result: t[SessionListResult](), Since: v10, Capability: CapabilitySessionAttach, Provisional: true,
		Summary: "The journals on the engine host."},
	{Name: MethodSessionAttach, Kind: KindRequest, Params: t[SessionAttachParams](), Result: t[SessionAttachResult](), Since: v10, Capability: CapabilitySessionAttach, Provisional: true,
		Summary: "Join a session and replay the events missed since a sequence number."},

	{Name: EventStepPlanned, Kind: KindEvent, Params: t[StepPlannedEvent](), Since: v10,
		Summary: "Every step of a run, once, before any starts."},
	{Name: EventStepStarted, Kind: KindEvent, Params: t[StepStartedEvent](), Since: v10,
		Summary: "A step began."},
	{Name: EventStepDone, Kind: KindEvent, Params: t[StepDoneEvent](), Since: v10,
		Summary: "A step finished, with its error when it failed."},
	{Name: EventStepSkipped, Kind: KindEvent, Params: t[StepSkippedEvent](), Since: v10,
		Summary: "A step was not needed."},
	{Name: EventLogLine, Kind: KindEvent, Params: t[LogLineEvent](), Since: v10,
		Summary: "One redacted line of detail log."},
	{Name: EventCheckResult, Kind: KindEvent, Params: t[CheckResultEvent](), Since: v10,
		Summary: "One finding, as soon as it is known."},
	{Name: EventRunFinished, Kind: KindEvent, Params: t[RunFinishedEvent](), Since: v10,
		Summary: "The last event of a run."},
	{Name: EventPromptWithdrawn, Kind: KindEvent, Params: t[PromptWithdrawnEvent](), Since: v10,
		Summary: "The engine no longer waits for the answer to a prompt it sent. It has no sequence number and is never replayed."},

	{Name: PromptHostKey, Kind: KindPrompt, Params: t[HostKeyPromptParams](), Result: t[HostKeyPromptResult](), Since: v10,
		Summary: "Confirm the key of a host seen for the first time."},
	{Name: PromptConfirm, Kind: KindPrompt, Params: t[ConfirmPromptParams](), Result: t[ConfirmPromptResult](), Since: v10,
		Summary: "Approve a plan, by its hash, before anything changes."},
	{Name: PromptSecret, Kind: KindPrompt, Params: t[SecretPromptParams](), Result: t[SecretPromptResult](), Since: v10,
		Summary: "Give the engine a secret it needs once."},
	{Name: PromptShowOnce, Kind: KindPrompt, Params: t[ShowOncePromptParams](), Result: t[ShowOncePromptResult](), Since: v10,
		Summary: "Show a person secrets the engine cannot show again."},
}

// Enums lists the allowed values of every string type the protocol restricts.
// A type missing here would be generated as a plain string; a test refuses
// that.
var Enums = map[reflect.Type][]string{
	t[EngineMode]():     {string(ModeLive), string(ModeDemo)},
	t[Capability]():     {string(CapabilityRunPause), string(CapabilitySessionAttach)},
	t[FieldKind]():      {string(FieldText), string(FieldSelect), string(FieldRadio), string(FieldToggle)},
	t[SpecFormat]():     {string(FormatEnv)},
	t[HostRole]():       {string(RoleServer), string(RoleAgent)},
	t[HostState]():      {string(HostUnknown), string(HostObserved), string(HostBlocked)},
	t[FindingStatus]():  {string(StatusPass), string(StatusWarning), string(StatusBlocked), string(StatusUnknown), string(StatusNotApplicable)},
	t[ReadinessState](): {string(ReadinessReady), string(ReadinessBlocked), string(ReadinessUnresolved)},
	t[EffectKind]():     {string(EffectDiskWipe), string(EffectHostChange), string(EffectFleetPush)},
	t[SessionState]():   {string(SessionDraft), string(SessionRunning), string(SessionEnded)},
	t[RunState]():       {string(RunRunning), string(RunPaused), string(RunSucceeded), string(RunFailed), string(RunCancelled), string(RunInspectionRequired)},
	t[StepStatus]():     {string(StepPending), string(StepActive), string(StepSucceeded), string(StepFailed), string(StepSkipped)},
	t[LogStream]():      {string(StreamEngine), string(StreamScript), string(StreamRemote)},
}

// Lookup returns the method with the given name.
func Lookup(name string) (Method, bool) {
	for _, m := range Methods {
		if m.Name == name {
			return m, true
		}
	}
	return Method{}, false
}
