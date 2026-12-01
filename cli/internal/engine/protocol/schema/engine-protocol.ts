// Code generated from cli/internal/engine/protocol by schemagen. DO NOT EDIT.
//
// The Kube-DC engine protocol: JSON-RPC 2.0, one message per line.
// Timestamps are RFC 3339 strings. Readers ignore members they do not know,
// and accept enum values they do not know: the enums list the values known
// at this version.

export const PROTOCOL_VERSION = { major: 1, minor: 0 } as const;

/** Error is the error member of a failed response. */
export interface RpcError {
  /** Code is a JSON-RPC code or one of the engine's codes below. */
  code: ErrorCode;
  /** Message is one sentence a person can read. It never contains secrets. */
  message: string;
  /** Data says what to do about it. */
  data?: ErrorData;
}

/** ErrorCode is the numeric code of an Error. */
export type ErrorCode = number;

/** ErrorData is the optional detail of an Error. */
export interface ErrorData {
  /** Reason is a stable slug for the cause, for example "host-key-mismatch". */
  reason?: string;
  /** NextAction tells the person what to do next. */
  nextAction?: string;
  /** Field names the form field at fault, when there is one. */
  field?: string;
}

/** Hello is the first message on the stream. The engine sends it unasked, before it reads anything, so a front end can refuse an incompatible engine without sending a request. */
export interface Hello {
  /** Protocol is the version the engine speaks. */
  protocol: Version;
  /** Engine identifies the build. */
  engine: EngineInfo;
  /** Capabilities lists the optional parts this engine offers. */
  capabilities: Capability[];
}

/** Version is the protocol version. It is independent of the engine's release version. */
export interface Version {
  /** Major changes when a message stops meaning what it meant, or a required field, method or event is removed. */
  major: number;
  /** Minor changes when methods, events, optional fields or enum values are added. A reader ignores fields and events it does not know. */
  minor: number;
}

/** EngineInfo identifies the engine build. */
export interface EngineInfo {
  /** Version is the kube-dc release, for example "v0.9.25". */
  version: string;
  /** Commit is the source commit of the build. */
  commit?: string;
  /** OS is the engine host's operating system, as GOOS names it. */
  os: string;
  /** Arch is the engine host's architecture, as GOARCH names it. */
  arch: string;
  /** Mode says whether this engine changes real systems. */
  mode: EngineMode;
  /** Scenario names the synthetic scenario of a demo engine. */
  scenario?: string;
}

/**
 * EngineMode says whether the engine works on real systems.
 * - "live": the engine reaches real hosts, Git and clusters.
 * - "demo": the engine serves a synthetic scenario and changes nothing.
 */
export type EngineMode = "live" | "demo";

/**
 * Capability names an optional part of the protocol. An engine lists the ones it offers in Hello; calling a method whose capability is missing fails with CodeUnsupported.
 * - "run.pause": run.pause and run.resume.
 * - "session.attach": session.list and session.attach, with replay of missed events. Provisional: no engine lists it before the minor version that fixes those methods (Method.Provisional).
 */
export type Capability = "run.pause" | "session.attach";

/** InitializeParams opens the conversation. Every other method fails with CodeNotInitialized until this one has succeeded. */
export interface InitializeParams {
  /** Protocol is the version the front end speaks. */
  protocol: Version;
  /** Client identifies the front end. */
  client: ClientInfo;
}

/** ClientInfo identifies the front end. */
export interface ClientInfo {
  /** Name is the front end, for example "kube-dc-desktop". */
  name: string;
  /** Version is the front end's own release. */
  version: string;
  /** Actor names who is driving, for the session journal: a person's front end or an agent. It is a label, not an identity proof. */
  actor?: string;
  /** Prompts is true when this front end puts prompts in front of a person and returns that person's answer. An adapter that serves an agent sets it to false: the engine then never sends it a prompt, and an action that needs one fails with CodeRefused unless a front end with Prompts set is attached to the same session to answer it. */
  prompts: boolean;
}

/** InitializeResult confirms the conversation. */
export interface InitializeResult {
  /** Protocol is the engine's own version, as in engine.hello. Toward a front end of an older minor the engine sends no prompt that minor lacks; events it lacks still come, and a front end reads their sequence number and ignores the rest. */
  protocol: Version;
  /** SessionID names the session this connection works in. A new connection starts in a new draft session of its own; every spec, hosts, checks, plan and run call acts on that session until session.attach moves the connection to another one. A front end hands a draft to a person by giving them this ID. */
  sessionId: string;
  /** Capabilities lists the optional parts available to this front end. */
  capabilities: Capability[];
}

/** ShutdownParams asks the engine to stop reading requests and exit. An active run keeps going when the engine was started to outlive its connection. */
export type ShutdownParams = Record<string, never>;

/** Empty is the result of a method that returns nothing. */
export type Empty = Record<string, never>;

/** CancelParams asks the engine to stop working on a request this front end sent and has not had an answer to. When the work stops because of it, that request is answered with CodeCancelled; a request that finishes anyway is answered as usual. Naming a request that is unknown or already answered succeeds and does nothing. It stops a call, not a run: a run that has started is stopped with run.cancel. */
export interface CancelParams {
  /** RequestID is the id of the request to cancel, as the JSON text it was sent with: 7 for the number 7, "abc" with its quotes for the string abc. */
  requestId: string;
}

/** SpecDescribeParams asks for the form's shape. */
export type SpecDescribeParams = Record<string, never>;

/** SpecDescribeResult is the form's shape. It does not change during a conversation; which fields are visible does, and is part of SpecState. */
export interface SpecDescribeResult {
  /** Sections are in display order. */
  sections: FormSection[];
}

/** FormSection groups fields under one step of the form. */
export interface FormSection {
  /** ID is stable across releases. */
  id: string;
  /** Title is the step's name. */
  title: string;
  /** Fields are in display order. */
  fields: FormField[];
}

/** FormField describes one setting of the install form. The description is the engine's own, so every front end shows the same fields, in the same order, with the same help. */
export interface FormField {
  /** ID is stable across releases and is what spec.set and errors refer to. */
  id: string;
  /** Label is the field's name. */
  label: string;
  /** Description is one line of help. */
  description?: string;
  /** Kind says how the field is edited. */
  kind: FieldKind;
  /** Options lists the allowed values of a select or radio field. */
  options?: FieldOption[];
  /** Required means an empty value is an error. */
  required?: boolean;
  /** Advanced means the field has a safe default and can stay folded away. */
  advanced?: boolean;
  /** ConfigKey is the cluster-config.env key this field writes, when it writes exactly one. */
  configKey?: string;
}

/**
 * FieldKind says how a form field is edited.
 * - "text": free text.
 * - "select": one of Options, shown as a list.
 * - "radio": one of Options, shown side by side with their descriptions.
 * - "toggle": "true" or "false".
 */
export type FieldKind = "text" | "select" | "radio" | "toggle";

/** FieldOption is one allowed value of a select or radio field. */
export interface FieldOption {
  /** Value is what spec.set takes. */
  value: string;
  /** Label is what a person reads. Empty means show Value. */
  label?: string;
  /** Description explains the choice. */
  description?: string;
}

/** SpecGetParams asks for the draft. */
export type SpecGetParams = Record<string, never>;

/** SpecState is the whole draft. */
export interface SpecState {
  /** Revision increases with every accepted change. spec.set must name the revision it edits. */
  revision: number;
  /** Fields holds every field, visible or not, in form order. */
  fields: FieldState[];
  /** Valid is true when no visible field has an error. */
  valid: boolean;
  /** InputHash identifies the compiled input. It is empty while the draft is not valid. */
  inputHash?: string;
}

/** FieldState is the current state of one field. */
export interface FieldState {
  /** ID names the field. */
  id: string;
  /** Value is the current value. Toggles are "true" or "false". */
  value: string;
  /** Visible is false when other choices make the field irrelevant. */
  visible: boolean;
  /** Error says why the value is not acceptable. Empty means it is. */
  error?: string;
}

/** SpecSetParams edits the draft. All changes apply or none does. A value that fails validation is still stored, with its error, so a person can keep typing; an unknown field or option is refused with CodeInvalidParams. */
export interface SpecSetParams {
  /** Revision is the revision the caller last saw. A different current revision fails with CodeStale. */
  revision: number;
  /** Changes are applied in order. */
  changes: FieldChange[];
}

/** FieldChange sets one field. */
export interface FieldChange {
  /** ID names the field. */
  id: string;
  /** Value is the new value. */
  value: string;
}

/** SpecImportParams replaces the draft with the content of a settings file, read as `bootstrap init --config` reads it. The content travels in the message because the engine may run on another host. Settings files hold no secrets. A file with a value for a credential key (a password, a token, a secret key) is refused whole, the message naming the key and never the value, and the engine removes the value from everything it sends on the connection from then on. */
export interface SpecImportParams {
  /** Revision is the revision the caller last saw. A different current revision fails with CodeStale and changes nothing. */
  revision: number;
  /** Format names the content's format. */
  format: SpecFormat;
  /** Content is the file's text, at most 1 MiB. Lines may end with LF or CRLF; a carriage return anywhere else is refused. */
  content: string;
}

/**
 * SpecFormat names a file format the draft can be read from or written to.
 * - "env": FormatEnv is the installer's settings file, cluster-config.env and the spec `bootstrap init --config` reads: KEY=VALUE lines with Unix line endings.
 */
export type SpecFormat = "env";

/** SpecImportResult reports what the import did. */
export interface SpecImportResult {
  /** State is the draft after the import. */
  state: SpecState;
  /** PreservedKeys lists the file's keys the form has no field or host for, in the file's order. They are kept as written and written back unchanged on export. */
  preservedKeys: string[];
  /** IgnoredKeys lists the file's keys the install does not read from it, sorted: release pins and values init derives for a new cluster, which a file without KUBE_DC_INIT_SPEC_VERSION (a clone source, such as a sibling's cluster-config.env) does not hand on, and empty credential keys. `bootstrap init --config` reports the same keys as ignored. They are kept and written back unchanged on export. */
  ignoredKeys: string[];
  /** Notes say, in the installer's words, what the import read differently from how the file writes it, such as a legacy key read as its current form. */
  notes: string[];
  /** UnconfirmedHostKeys are the file's host-key pins the import did not apply. A file is not a person: a pin is applied only when the session already held it, for the same SSH target. Every other pin is listed here, and the draft holds no pin for that host, unless it holds the one a person confirmed (see PinnedFingerprintSHA256). A person's front end may show each one and apply it with hosts.trust, a person's request; discovery also offers the key the host presents with prompt.hostKey. Export writes only the pins the draft holds. */
  unconfirmedHostKeys: HostKeyPin[];
}

/** HostKeyPin is a host-key pin a settings file carries. */
export interface HostKeyPin {
  /** HostID names the host in the draft. Empty for a primary whose node name the file does not give. */
  hostId: string;
  /** SSHTarget is the host's SSH target in the draft, which the pin would be bound to. Empty when the file gives the host none: the pin cannot be trusted until it has one. */
  sshTarget: string;
  /** FingerprintSHA256 is the pin as the file writes it. */
  fingerprintSHA256: string;
  /** PinnedFingerprintSHA256 is set when the session already held another pin, confirmed by a person, for the same SSH target. The draft keeps that pin, so hosts.trust of the file's key fails with CodeHostKeyMismatch; a front end shows the conflict, not an offer. */
  pinnedFingerprintSHA256?: string;
}

/** SpecExportParams asks for the draft as a settings file. */
export interface SpecExportParams {
  /** Format names the format wanted. */
  format: SpecFormat;
}

/** SpecExportResult is the draft as a settings file, one that spec.import, and the form `bootstrap init --config` opens, read back as the same draft. One difference is allowed: a draft without a fleet path is written without one, and reads back with the default path the plan uses. After spec.import, the export is the imported file with the lines of the settings the draft changed rewritten in place: comments, blank lines, the order and every other line are kept as they were read. A setting the file did not have is added at the end. Without an import it is the file the terminal installer saves for the draft (its 'S' key, `--save-config`). */
export interface SpecExportResult {
  /** Format names the content's format. */
  format: SpecFormat;
  /** Revision is the revision of the draft the file was written from. */
  revision: number;
  /** FileName is the conventional name for the file. */
  fileName: string;
  /** Content is the file's text, with Unix line endings on every system. It is the person's install input: a front end saves it readable by its owner only, as the terminal installer does (mode 0600). */
  content: string;
  /** DroppedKeys lists keys of the imported file the export leaves out although the draft did not remove what they hold, in the file's order. Storage slots (CEPH_NODE_<n>), which the export may renumber, are not listed. It fills when a credential file path the draft dropped, because it names no file on the engine host, is one the selected TLS mode does not use; and when the export had to become a saved spec (see SavedSpec), which leaves out every key the draft does not hold, because a saved spec would read them: the keys a clone source ignores, such as a sibling's release pins, and its empty values. */
  droppedKeys: string[];
  /** SavedSpec is true when the imported file was a clone source and the export is a saved spec (KUBE_DC_INIT_SPEC_VERSION), because a clone source could not hold the draft. A front end tells the person: the file now restores every setting it holds. */
  savedSpec?: boolean;
}

/** HostsListParams asks for the declared hosts. */
export type HostsListParams = Record<string, never>;

/** HostsListResult is the declared hosts. */
export interface HostsListResult {
  /** Revision is the draft revision the list belongs to. */
  revision: number;
  /** Hosts are in declaration order. */
  hosts: Host[];
}

/** Host is one target server as the draft declares it. */
export interface Host {
  /** ID names the host in this draft. */
  id: string;
  /** SSHTarget is user@host or an alias from the SSH configuration of the machine that opens the connection. */
  sshTarget: string;
  /** Role is the host's part in the cluster. */
  role: HostRole;
  /** Primary marks the first server, which the others join. */
  primary?: boolean;
  /** ManagementAddress is the address the other nodes reach this one at. */
  managementAddress?: string;
  /** NIC is the interface that carries tenant traffic. */
  nic?: string;
  /** Disk is the raw device given to storage, when there is one. */
  disk?: string;
  /** Ingress marks a host that receives traffic from outside. */
  ingress?: boolean;
  /** HostKeySHA256 is the pinned host-key fingerprint. Empty means not yet trusted. */
  hostKeySHA256?: string;
}

/**
 * HostRole is a server's part in the cluster.
 * - "server": a control-plane node.
 * - "agent": a worker node.
 */
export type HostRole = "server" | "agent";

/** HostsSetParams replaces the declared hosts. A pin is kept for a host whose ID and SSHTarget are unchanged, and given back to a host declared at an SSHTarget the session held a pin for; no other pin can be named. */
export interface HostsSetParams {
  /** Revision is the revision the caller last saw. */
  revision: number;
  /** Hosts is the new list. */
  hosts: Host[];
}

/** HostsTrustParams pins a host key that a person has confirmed. The engine asks with prompt.hostKey when it meets an unknown key itself; this method is for a front end that showed the fingerprint first, for example one the person read from the server's console. Only a front end that declared ClientInfo.Prompts may call it. A host that already has a pinned key keeps it: trusting another fails with CodeHostKeyMismatch, and trusting the same one changes nothing. */
export interface HostsTrustParams {
  /** Revision is the draft revision the person was looking at. A different current revision fails with CodeStale. */
  revision: number;
  /** HostID names the host. */
  hostId: string;
  /** SSHTarget is the target the fingerprint was shown for. The pin is refused with CodeStale when the host now has another target. */
  sshTarget: string;
  /** FingerprintSHA256 is the fingerprint the person confirmed, in OpenSSH form ("SHA256:" and 43 characters of unpadded base64), and nothing else. A front end that lets a person paste the server's public-key line, as the installer's host-key field does, turns it into its fingerprint first. */
  fingerprintSHA256: string;
}

/** HostsDiscoverParams inspects hosts with read-only commands. Nothing on a host changes. Each finding is also sent as a check.result event as it arrives. */
export interface HostsDiscoverParams {
  /** Invocation is a label the caller chooses for this call. The engine repeats it in every check.result event the call produces and in the result. */
  invocation?: string;
  /** HostIDs limits the inspection. Empty means every declared host. */
  hostIds?: string[];
}

/** HostsDiscoverResult is the inspection of the requested hosts. */
export interface HostsDiscoverResult {
  /** Revision is the draft revision that was inspected. */
  revision: number;
  /** Invocation repeats the label of the call that produced the result. */
  invocation?: string;
  /** Hosts are in declaration order. */
  hosts: HostObservation[];
}

/** HostObservation is the result of inspecting one host. */
export interface HostObservation {
  /** ID names the host. */
  id: string;
  /** State summarises the checks. */
  state: HostState;
  /** ObservedAt is when the host was inspected. */
  observedAt: string;
  /** Facts are what was read. */
  facts: HostFacts;
  /** Checks are the findings for this host. */
  checks: Finding[];
}

/**
 * HostState summarises what is known about a host.
 * - "unknown": not inspected yet, or not reachable.
 * - "observed": inspected, nothing blocks.
 * - "blocked": inspected, and at least one check blocks.
 */
export type HostState = "unknown" | "observed" | "blocked";

/** HostFacts are read-only observations of a host. */
export interface HostFacts {
  /** MachineID identifies the installed system. */
  machineId?: string;
  /** HostKey is the key the host presented. */
  hostKey?: HostKey;
  /** OSID is the distribution, as os-release names it. */
  osId?: string;
  /** OSVersion is the distribution version. */
  osVersion?: string;
  /** Kernel is the running kernel release. */
  kernel?: string;
  /** Architecture is the machine architecture. */
  architecture?: string;
  /** CPUs is the number of logical processors. */
  cpus?: number;
  /** MemoryKiB is the installed memory. */
  memoryKiB?: number;
  /** FreeBytes is the free space on the root filesystem. */
  freeBytes?: number;
  /** Virtualization is true when /dev/kvm is usable, so the host can run virtual machines. */
  virtualization?: boolean;
  /** NICs are the host's network interfaces. */
  nics?: NIC[];
  /** SelectedDisk is the device the draft gives to storage. */
  selectedDisk?: Disk;
}

/** HostKey is the key a host presented. */
export interface HostKey {
  /** Address is the host and port that was dialed. */
  address: string;
  /** Algorithm is the key type, for example "ssh-ed25519". */
  algorithm: string;
  /** FingerprintSHA256 is the key's fingerprint in OpenSSH form. */
  fingerprintSHA256: string;
}

/** NIC is one network interface of a host. */
export interface NIC {
  /** Name is the interface name. */
  name: string;
  /** MAC is the hardware address. */
  mac?: string;
  /** MTU is the interface's MTU. */
  mtu?: number;
  /** Addresses are the addresses bound to it. */
  addresses?: string[];
  /** Prefixes are the networks it is in. */
  prefixes?: string[];
}

/** Disk is the device a host would give to storage. */
export interface Disk {
  /** SelectedPath is the path the draft names. */
  selectedPath: string;
  /** ResolvedPath is the device the path resolves to now. */
  resolvedPath?: string;
  /** StableID identifies the device across reboots and renames. A wipe is confirmed against this, never against a path. */
  stableId?: string;
  /** Serial is the device's serial number. */
  serial?: string;
  /** SizeBytes is the device's size. */
  sizeBytes?: number;
  /** InUse is true when the device has mounts, holders, partitions, a filesystem or other signatures. */
  inUse?: boolean;
}

/** Finding is one check result with what to do about it. */
export interface Finding {
  /** ID is stable for the same check on the same resource. */
  id: string;
  /** Category groups findings for display, for example "hosts" or "dns". */
  category: string;
  /** Scope says what kind of thing was checked, for example "host". */
  scope?: string;
  /** Resource names the thing checked, for example a host ID. */
  resource?: string;
  /** Status is the outcome. */
  status: FindingStatus;
  /** Detail is one sentence describing what was found. */
  detail: string;
  /** NextAction is the fix, when there is something to fix. */
  nextAction?: string;
  /** ObservedAt is when the check ran. */
  observedAt: string;
}

/**
 * FindingStatus is the outcome of one check.
 * - "pass": nothing to do.
 * - "warning": the install can go on; a person should read it.
 * - "blocked": the install cannot go on until this is fixed.
 * - "unknown": the check could not decide. It blocks like StatusBlocked.
 * - "not-applicable": the check does not apply to this draft.
 */
export type FindingStatus = "pass" | "warning" | "blocked" | "unknown" | "not-applicable";

/** ChecksRunParams runs the readiness checks for the current draft. Checks only read. Each finding is also sent as a check.result event as it arrives. */
export interface ChecksRunParams {
  /** Invocation is a label the caller chooses for this call. The engine repeats it in every check.result event the call produces and in the result, so findings of two calls on the same draft can be told apart. */
  invocation?: string;
  /** Categories limits the run. Empty means every check. */
  categories?: string[];
}

/** ReadinessReport is the result of the checks for one compiled draft. It is a review artifact: on its own it does not authorize a run. */
export interface ReadinessReport {
  /** Revision is the draft revision that was checked. */
  revision: number;
  /** Invocation repeats the label of the call that produced the report. */
  invocation?: string;
  /** State summarises the findings. */
  state: ReadinessState;
  /** Cluster is the cluster's name. */
  cluster: string;
  /** Profile is the install profile the draft was qualified against. */
  profile?: string;
  /** InputHash identifies the draft that was checked. */
  inputHash: string;
  /** PlanHash identifies the plan that was checked. */
  planHash: string;
  /** BlockedCount counts findings whose status is "blocked". A finding whose status is "unknown" blocks too and is in none of the three counts. */
  blockedCount: number;
  /** WarningCount counts findings a person should read. */
  warningCount: number;
  /** PassedCount counts findings that passed. */
  passedCount: number;
  /** Findings are in display order. */
  findings: Finding[];
  /** Unresolved lists what could not be checked, as stable slugs. */
  unresolved: string[];
}

/**
 * ReadinessState summarises a readiness report.
 * - "ready": nothing blocks.
 * - "blocked": at least one finding blocks.
 * - "unresolved": something could not be checked yet.
 */
export type ReadinessState = "ready" | "blocked" | "unresolved";

/** PlanPreviewParams asks for the plan of the current draft. */
export type PlanPreviewParams = Record<string, never>;

/** PlanPreview is what a run of the current draft would do. Approval is bound to PlanHash: run.start names it, and prompt.confirm shows it. */
export interface PlanPreview {
  /** Revision is the draft revision the plan was built from. */
  revision: number;
  /** Cluster is the cluster's name. */
  cluster: string;
  /** InputHash identifies the draft. */
  inputHash: string;
  /** PlanHash identifies this exact plan, including pinned host keys. */
  planHash: string;
  /** Stages are in execution order. */
  stages: PlanStage[];
  /** Effects are the changes a person must approve. */
  effects: Effect[];
  /** FleetCommit is what goes to Git, when the plan pushes. */
  fleetCommit?: FleetCommit;
  /** Unresolved lists what the plan could not decide yet, as stable slugs. A live engine does not run a plan with unresolved items. A demo engine lists here the production gates it does not close, and runs anyway: its run changes nothing. */
  unresolved: string[];
}

/** PlanStage is one operation in the proposed sequence. */
export interface PlanStage {
  /** ID is the stage's stable slug. */
  id: string;
  /** Title is what a person reads. */
  title: string;
  /** Scopes name the places the stage can read or change. */
  scopes: string[];
  /** Target names the host the stage runs on, when it runs on one. */
  target?: string;
  /** PotentialWrite is true when the stage can change something. */
  potentialWrite: boolean;
  /** Condition says when live discovery will skip the stage. */
  condition?: string;
}

/** Effect is one change the run will make that a person must have seen. */
export interface Effect {
  /** Kind names the change. */
  kind: EffectKind;
  /** Target names where it happens: a host ID or a repository. */
  target: string;
  /** Subject names what is changed. For a disk wipe it is the device's stable identity in the installer's form, "wwn:<WWN>" or "path:/dev/disk/by-id/<name>", and never a device path; a wipe with any other subject is not offered for approval. */
  subject?: string;
  /** Summary is one sentence a person reads before approving. */
  summary: string;
}

/**
 * EffectKind names a change that cannot be undone.
 * - "disk-wipe": every byte on a device is lost.
 * - "host-change": packages, kernel settings or services change on a host.
 * - "fleet-push": a commit is pushed to the fleet repository.
 */
export type EffectKind = "disk-wipe" | "host-change" | "fleet-push";

/** FleetCommit describes what the run writes to Git. */
export interface FleetCommit {
  /** Repository is the remote, without credentials. */
  repository: string;
  /** Branch is the branch the commit goes to. */
  branch: string;
  /** Files are the files the commit touches. */
  files: FileChange[];
}

/** FileChange is one file of the fleet commit. */
export interface FileChange {
  /** Path is relative to the repository root. */
  path: string;
  /** Encrypted is true when the file is written encrypted. Its content is never sent. */
  encrypted?: boolean;
  /** AddedLines counts lines added. */
  addedLines?: number;
  /** RemovedLines counts lines removed. */
  removedLines?: number;
}

/** RunStartParams starts a run of the plan a person approved. The engine asks for that approval itself with prompt.confirm before it changes anything, and fails with CodeRefused when it is declined, when the approval names another plan hash, or when no front end of the session asks a person. It checks the plan once more after the approval and fails with CodeStale when the draft changed meanwhile. The run that starts is the plan that was approved. */
export interface RunStartParams {
  /** PlanHash is the hash of the plan the caller reviewed. A different current plan fails with CodeStale. */
  planHash: string;
}

/** RunStartResult identifies the run that started. On the connection that sent run.start it is on the wire before the run's first event. Another connection of the session (DT4) learns the run from the events themselves, whose header names it, and from run.status. */
export interface RunStartResult {
  /** RunID names the run in events and later calls. */
  runId: string;
  /** SessionID names the journal the run writes, for session.attach. */
  sessionId: string;
}

/** RunRef names a run. It is the parameter of run.status, run.cancel, run.pause and run.resume. */
export interface RunRef {
  /** RunID names the run. */
  runId: string;
}

/** RunStatus is the state of a run. */
export interface RunStatus {
  /** RunID names the run. */
  runId: string;
  /** SessionID names the run's journal. */
  sessionId: string;
  /** State is where the run stands. */
  state: RunState;
  /** PlanHash identifies the plan being run. */
  planHash: string;
  /** Steps are in execution order. */
  steps: StepState[];
  /** StartedAt is when the run started. */
  startedAt: string;
  /** FinishedAt is when the run ended. It is absent while the run is active. */
  finishedAt?: string;
  /** LastSeq is the sequence number of the last event the run emitted. */
  lastSeq: number;
}

/**
 * RunState is where a run stands.
 * - "running": steps are executing.
 * - "paused": the run waits between two steps.
 * - "succeeded": every step finished and the cluster was accepted.
 * - "failed": a step failed.
 * - "cancelled": a person stopped the run.
 * - "inspection-required": the engine cannot tell whether a step took effect. A person must inspect before anything runs again.
 */
export type RunState = "running" | "paused" | "succeeded" | "failed" | "cancelled" | "inspection-required";

/** StepState is a step with its current status. */
export interface StepState {
  /** ID is the step's stable slug. */
  id: string;
  /** Title is what a person reads. */
  title: string;
  /** Status is where the step stands. */
  status: StepStatus;
  /** Detail is the failure message or the reason for skipping. */
  detail?: string;
}

/**
 * StepStatus is where one step stands.
 * - "pending": announced, not started.
 * - "active": started, not finished.
 * - "done": finished without error.
 * - "failed": finished with an error.
 * - "skipped": not needed for this run.
 */
export type StepStatus = "pending" | "active" | "done" | "failed" | "skipped";

/** SessionListParams asks for the journals on the engine host. Provisional, as SessionState. */
export type SessionListParams = Record<string, never>;

/** SessionListResult is the journals on the engine host. */
export interface SessionListResult {
  /** Sessions are newest first. */
  sessions: SessionSummary[];
}

/** SessionSummary is one journal on the engine host. Provisional, as SessionState. */
export interface SessionSummary {
  /** ID names the session. */
  id: string;
  /** Cluster is the cluster the session installs or changes. */
  cluster: string;
  /** State is where the session stands. */
  state: SessionState;
  /** CreatedAt is when the session was opened. */
  createdAt: string;
  /** RunID names the run. It is absent while the session is a draft. */
  runId?: string;
  /** RunState is where the run stands. It is absent while the session is a draft. */
  runState?: RunState;
}

/**
 * SessionState is where a session stands. Like every session.* type it is provisional (Method.Provisional) until an engine offers session.attach.
 * - "draft": the draft is being edited or reviewed; no run has started.
 * - "running": its run is active or paused.
 * - "ended": its run has ended; RunState says how.
 */
export type SessionState = "draft" | "running" | "ended";

/** SessionAttachParams joins a session after a dropped connection or a restarted front end. The engine first sends again every event after AfterSeq, in order and with their original sequence numbers, then answers. A prompt that was still waiting for its answer is sent again afterwards, to a front end that declared ClientInfo.Prompts. From then on the connection works in that session instead of the one engine.initialize gave it. Provisional, as SessionState. */
export interface SessionAttachParams {
  /** SessionID names the session. */
  sessionId: string;
  /** AfterSeq is the last sequence number the caller has seen. Zero replays from the start. */
  afterSeq: number;
}

/** SessionAttachResult is the state of the session after the replay. */
export interface SessionAttachResult {
  /** Session is the session's state. */
  session: SessionSummary;
  /** Status is the run's state. It is absent while the session is a draft, which is how a person's front end joins a draft an agent prepared. */
  status?: RunStatus;
  /** Replayed counts the events that were sent again. */
  replayed: number;
}

/** StepPlannedEvent announces every step of a run, once, before any step starts, so a front end can draw the whole list. */
export interface StepPlannedEvent {
  /** Seq orders the events of one session. It starts at 1, increases by one and survives reconnects, so a front end can drop what it already has. */
  seq: number;
  /** At is when the engine produced the event. */
  at: string;
  /** RunID names the run the event belongs to. It is absent for events outside a run, such as findings from checks.run. */
  runId?: string;
  /** Steps are in execution order. */
  steps: Step[];
}

/** Step is one milestone of a run. */
export interface Step {
  /** ID is the step's stable slug, for example "flux-install". */
  id: string;
  /** Title is what a person reads. */
  title: string;
}

/** StepStartedEvent says a step began. Exactly one step.done or step.skipped for the same step follows. */
export interface StepStartedEvent {
  /** Seq orders the events of one session. It starts at 1, increases by one and survives reconnects, so a front end can drop what it already has. */
  seq: number;
  /** At is when the engine produced the event. */
  at: string;
  /** RunID names the run the event belongs to. It is absent for events outside a run, such as findings from checks.run. */
  runId?: string;
  /** ID is the step's slug. */
  id: string;
}

/** StepDoneEvent says a step finished. */
export interface StepDoneEvent {
  /** Seq orders the events of one session. It starts at 1, increases by one and survives reconnects, so a front end can drop what it already has. */
  seq: number;
  /** At is when the engine produced the event. */
  at: string;
  /** RunID names the run the event belongs to. It is absent for events outside a run, such as findings from checks.run. */
  runId?: string;
  /** ID is the step's slug. */
  id: string;
  /** Error is the failure message. It is absent when the step succeeded. */
  error?: string;
}

/** StepSkippedEvent says a step was not needed. A step can be skipped without having started. */
export interface StepSkippedEvent {
  /** Seq orders the events of one session. It starts at 1, increases by one and survives reconnects, so a front end can drop what it already has. */
  seq: number;
  /** At is when the engine produced the event. */
  at: string;
  /** RunID names the run the event belongs to. It is absent for events outside a run, such as findings from checks.run. */
  runId?: string;
  /** ID is the step's slug. */
  id: string;
  /** Reason says why. */
  reason: string;
}

/** LogLineEvent carries one line of detail log. Only redacted lines are sent: the engine removes secrets before a line reaches the protocol. */
export interface LogLineEvent {
  /** Seq orders the events of one session. It starts at 1, increases by one and survives reconnects, so a front end can drop what it already has. */
  seq: number;
  /** At is when the engine produced the event. */
  at: string;
  /** RunID names the run the event belongs to. It is absent for events outside a run, such as findings from checks.run. */
  runId?: string;
  /** Stream says where the line came from. */
  stream: LogStream;
  /** StepID names the step that was active, when one was. */
  stepId?: string;
  /** Line is the text, without its line ending. */
  line: string;
}

/**
 * LogStream says where a log line came from.
 * - "engine": the engine's own narration.
 * - "script": output of a fleet script, after redaction.
 * - "remote": output of a command on a target host, after redaction.
 */
export type LogStream = "engine" | "script" | "remote";

/** CheckResultEvent carries one finding as soon as it is known, while checks.run or hosts.discover is still working. */
export interface CheckResultEvent {
  /** Seq orders the events of one session. It starts at 1, increases by one and survives reconnects, so a front end can drop what it already has. */
  seq: number;
  /** At is when the engine produced the event. */
  at: string;
  /** RunID names the run the event belongs to. It is absent for events outside a run, such as findings from checks.run. */
  runId?: string;
  /** Revision is the draft revision the finding was made for. A front end drops a finding for a revision older than the one it shows. */
  revision: number;
  /** Source is the method whose work produced the finding: "checks.run" or "hosts.discover". */
  source: string;
  /** Invocation repeats the label of the call that produced the finding. A front end keeps only the findings of the call it is waiting for. */
  invocation?: string;
  /** Finding is the result. */
  finding: Finding;
}

/** RunFinishedEvent is the last event of a run. */
export interface RunFinishedEvent {
  /** Seq orders the events of one session. It starts at 1, increases by one and survives reconnects, so a front end can drop what it already has. */
  seq: number;
  /** At is when the engine produced the event. */
  at: string;
  /** RunID names the run the event belongs to. It is absent for events outside a run, such as findings from checks.run. */
  runId?: string;
  /** State is how the run ended. It is never "running" or "paused". */
  state: RunState;
  /** Message is one sentence for a person. */
  message: string;
}

/** PromptWithdrawnEvent says the engine no longer waits for the answer to a prompt it sent on this connection. The front end takes the prompt down; an answer it still sends is dropped and approves nothing. It says nothing more about the work that asked: in 1.0 the cause is always that the request or run that asked was cancelled, and then it comes before the answer of that request or the run.finished of that run; a later minor may add other causes (DT4: the prompt was answered on another connection of the session), with a member that names them, and a front end does not infer from the event alone that the work stopped. It is sent only for a prompt the engine has not received an answer to on this connection, and never for prompt.showOnce while the connection lasts. Like engine.hello it is a notification about the connection: it has no sequence number and is never replayed. */
export interface PromptWithdrawnEvent {
  /** PromptID is the id of the prompt, as the engine sent it ("p3"). */
  promptId: string;
}

/** HostKeyPromptParams asks a person to confirm the key of a host seen for the first time: the host has no pinned key yet. A key that differs from a pinned one is never asked about: the operation fails with CodeHostKeyMismatch. The engine asks only a front end that declared ClientInfo.Prompts; for any other the host stays untrusted and its host-key check unknown. */
export interface HostKeyPromptParams {
  /** HostID names the host in the draft. */
  hostId: string;
  /** SSHTarget is what was dialed. The pin is bound to it: it is saved only while the host still has this target. */
  sshTarget: string;
  /** Key is the key the host presented. */
  key: HostKey;
  /** Via lists the hosts the connection jumps through, each already verified. */
  via?: string[];
}

/** HostKeyPromptResult is the person's answer. Trust true with the fingerprint that was shown is the only way to trust the key. */
export interface HostKeyPromptResult {
  /** Trust is true when the person confirmed the fingerprint. The engine then pins it in the draft, which raises the revision and changes the plan hash. False leaves the host untrusted: nothing is pinned, and a run cannot start until a key is. */
  trust: boolean;
  /** FingerprintSHA256 repeats the fingerprint the person saw, the Key's, whatever the answer: an answer without it cannot be read and is a refusal (reason "prompt-answer-invalid"). The engine refuses a trust for any other key (CodeRefused, reason "fingerprint-mismatch") and pins nothing, as it refuses an approval of another plan. */
  fingerprintSHA256: string;
}

/** ConfirmPromptParams asks a person to approve a plan before anything changes. The engine sends it during run.start, after the plan hash the caller named was found to be the current one, and checks the plan again after the answer: if the draft changed meanwhile, run.start fails with CodeStale. */
export interface ConfirmPromptParams {
  /** PlanHash identifies the plan being approved: plan.preview's PlanHash. */
  planHash: string;
  /** Title names the action, for example "Install cluster demo". */
  title: string;
  /** Effects are the changes the person is approving, as plan.preview lists them. */
  effects: Effect[];
  /** TypedConfirmation, when present, is text the person must type exactly. It is present when the plan wipes a disk: the stable identities of the devices it wipes (Effect.Subject), in the order of Effects, joined by a comma and a space. It is never a device path. */
  typedConfirmation?: string;
}

/** ConfirmPromptResult is the person's answer. Anything but approved true, the same plan hash and, when asked for, the exact typed text is a refusal: run.start then fails with CodeRefused and nothing changes. */
export interface ConfirmPromptResult {
  /** Approved is true when the person approved. */
  approved: boolean;
  /** PlanHash repeats the hash the person saw. The engine refuses an approval for any other plan (reason "plan-hash-mismatch"). */
  planHash: string;
  /** Typed is what the person typed, when TypedConfirmation was set. It must equal TypedConfirmation byte for byte (reason "typed-confirmation-mismatch" otherwise). */
  typed?: string;
}

/** SecretPromptParams asks a person for a secret the engine needs once, such as a Git token or a DNS API token. This is the only way a secret a person types reaches the engine. */
export interface SecretPromptParams {
  /** Purpose is a stable slug for what the secret is, for example "git-token". */
  purpose: string;
  /** Label is what a person reads. */
  label: string;
  /** Description says what the secret is used for and what access it needs. */
  description?: string;
}

/** SecretPromptResult carries the secret to the engine. The engine keeps it in memory only, for as long as the work that asked needs it. It never writes it to disk, a log, an event, an answer or an error, and it removes a value of at least 8 bytes from anything it sends on the connection that carried it. */
export interface SecretPromptResult {
  /** Provided is false when the person declined. A Value sent with Provided false is dropped. */
  provided: boolean;
  /** Value is the secret. Secret: never log or store it. */
  value?: string;
}

/** ShowOncePromptParams hands a person secrets the engine cannot show again, such as unseal shares. These values travel in this prompt only: never in an event, an answer, an error or a log line, and the engine removes them from anything else it sends on the connection. The front end shows them, never stores or logs them, and answers only after the person says they are saved. Until that answer the engine keeps the values in memory, never in the journal, and sends the prompt again after a dropped connection. Once Saved is acknowledged it forgets them and cannot send them again. It is never withdrawn while the connection lasts: run.cancel takes effect once it is answered. */
export interface ShowOncePromptParams {
  /** Purpose is a stable slug for what the values are, for example "openbao-unseal-shares". */
  purpose: string;
  /** Title is what a person reads. */
  title: string;
  /** Description says what the values are for and what losing them means. */
  description?: string;
  /** Items are the values. */
  items: ShowOnceItem[];
}

/** ShowOnceItem is one secret value shown to a person. */
export interface ShowOnceItem {
  /** Label names the value, for example "Unseal share 2 of 5". */
  label: string;
  /** Value is the secret. Secret: never log or store it. */
  value: string;
}

/** ShowOncePromptResult is the person's answer. */
export interface ShowOncePromptResult {
  /** Saved is true when the person confirmed they stored the values. False is not a confirmation: the engine does not go on as if the values were saved, and what the work that showed them does next is the engine's to say in its events (the demo engine stops its run, state cancelled). */
  saved: boolean;
}

/** Requests a front end sends and the engine answers. */
export interface EngineRequests {
  /** Open the conversation. Fails with versionMismatch when the two sides cannot work together. */
  "engine.initialize": { params: InitializeParams; result: InitializeResult };
  /** Stop reading requests and exit. The answer is the last message the engine sends. */
  "engine.shutdown": { params: ShutdownParams; result: Empty };
  /** Stop working on a request that has not been answered yet. It is answered with cancelled when it stops because of that. */
  "engine.cancel": { params: CancelParams; result: Empty };
  /** The install form's sections and fields. */
  "spec.describe": { params: SpecDescribeParams; result: SpecDescribeResult };
  /** The current draft: every field's value, visibility and error. */
  "spec.get": { params: SpecGetParams; result: SpecState };
  /** Change fields of the draft. */
  "spec.set": { params: SpecSetParams; result: SpecState };
  /** Replace the draft with the content of a settings file. */
  "spec.import": { params: SpecImportParams; result: SpecImportResult };
  /** The draft as a settings file. */
  "spec.export": { params: SpecExportParams; result: SpecExportResult };
  /** The servers the draft declares. */
  "hosts.list": { params: HostsListParams; result: HostsListResult };
  /** Replace the declared servers. */
  "hosts.set": { params: HostsSetParams; result: HostsListResult };
  /** Pin a host key a person has confirmed. Only a front end that puts prompts before a person may call it. */
  "hosts.trust": { params: HostsTrustParams; result: HostsListResult };
  /** Inspect servers with read-only commands. */
  "hosts.discover": { params: HostsDiscoverParams; result: HostsDiscoverResult };
  /** Run the readiness checks for the draft. */
  "checks.run": { params: ChecksRunParams; result: ReadinessReport };
  /** What a run of the draft would do, with the hash approval is bound to. */
  "plan.preview": { params: PlanPreviewParams; result: PlanPreview };
  /** Start a run of the reviewed plan. Returns once the run has started; run.finished ends it. */
  "run.start": { params: RunStartParams; result: RunStartResult };
  /** The state of a run and its steps. */
  "run.status": { params: RunRef; result: RunStatus };
  /** Stop a run at the next safe point. */
  "run.cancel": { params: RunRef; result: RunStatus };
  /** Hold a run before its next step. Needs capability "run.pause". */
  "run.pause": { params: RunRef; result: RunStatus };
  /** Continue a paused run. Needs capability "run.pause". */
  "run.resume": { params: RunRef; result: RunStatus };
  /** The journals on the engine host. Needs capability "session.attach". Provisional: not part of the stable protocol until an engine offers its capability; do not call it. */
  "session.list": { params: SessionListParams; result: SessionListResult };
  /** Join a session and replay the events missed since a sequence number. Needs capability "session.attach". Provisional: not part of the stable protocol until an engine offers its capability; do not call it. */
  "session.attach": { params: SessionAttachParams; result: SessionAttachResult };
}

/** Events the engine sends. They take no answer. */
export interface EngineEvents {
  /** First message on the stream: the engine's protocol version, build and capabilities. */
  "engine.hello": Hello;
  /** Every step of a run, once, before any starts. */
  "step.planned": StepPlannedEvent;
  /** A step began. */
  "step.started": StepStartedEvent;
  /** A step finished, with its error when it failed. */
  "step.done": StepDoneEvent;
  /** A step was not needed. */
  "step.skipped": StepSkippedEvent;
  /** One redacted line of detail log. */
  "log.line": LogLineEvent;
  /** One finding, as soon as it is known. */
  "check.result": CheckResultEvent;
  /** The last event of a run. */
  "run.finished": RunFinishedEvent;
  /** The engine no longer waits for the answer to a prompt it sent. It has no sequence number and is never replayed. */
  "prompt.withdrawn": PromptWithdrawnEvent;
}

/** Requests the engine sends and the front end answers for a person. */
export interface EnginePrompts {
  /** Confirm the key of a host seen for the first time. */
  "prompt.hostKey": { params: HostKeyPromptParams; result: HostKeyPromptResult };
  /** Approve a plan, by its hash, before anything changes. */
  "prompt.confirm": { params: ConfirmPromptParams; result: ConfirmPromptResult };
  /** Give the engine a secret it needs once. */
  "prompt.secret": { params: SecretPromptParams; result: SecretPromptResult };
  /** Show a person secrets the engine cannot show again. */
  "prompt.showOnce": { params: ShowOncePromptParams; result: ShowOncePromptResult };
}

/** The capability an engine must list in engine.hello to offer a method. */
export const METHOD_CAPABILITIES = {
  "run.pause": "run.pause",
  "run.resume": "run.pause",
  "session.list": "session.attach",
  "session.attach": "session.attach",
} as const satisfies Partial<Record<keyof EngineRequests, Capability>>;

/** The requests only a front end that puts prompts before a person may call. */
export const PERSON_REQUESTS = ["hosts.trust"] as const satisfies readonly (keyof EngineRequests)[];

/** The requests that are not part of the stable protocol yet: no engine offers their capability, and their shapes may still change in the minor version that first does. */
export const PROVISIONAL_REQUESTS = ["session.list", "session.attach"] as const satisfies readonly (keyof EngineRequests)[];

/** Error codes: JSON-RPC's own, then the engine's. */
export const ERROR_CODES = {
  parseError: -32700,
  invalidRequest: -32600,
  methodNotFound: -32601,
  invalidParams: -32602,
  internal: -32603,
  notInitialized: 1001,
  versionMismatch: 1002,
  busy: 1003,
  blocked: 1004,
  stale: 1005,
  hostKeyMismatch: 1006,
  cancelled: 1007,
  notFound: 1008,
  refused: 1009,
  unsupported: 1010,
} as const;
