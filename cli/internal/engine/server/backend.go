package server

import (
	"context"
	"errors"

	"github.com/shalb/kube-dc/cli/internal/engine/protocol"
)

// ErrConnectionClosed is returned by Frontend methods once the connection has
// ended: the input closed, the front end asked for shutdown, or the output
// failed.
var ErrConnectionClosed = errors.New("engine: the connection has ended")

// Backend does the engine's work. The server calls Open once per connection,
// when engine.initialize has passed the version check.
type Backend interface {
	// Open starts the draft session of a new connection. front reaches the
	// front end for as long as the connection lasts and is meant to be kept
	// by the session, for example for a run that outlives the request that
	// started it. It cannot be used before Open has returned: until then Emit
	// and the Prompt methods fail, and nothing the session sends afterwards
	// is written before the answer to engine.initialize.
	//
	// Open runs on the goroutine that reads requests and should return
	// promptly: no other message is read while it works. An error fails
	// engine.initialize; the front end may try again.
	Open(ctx context.Context, front Frontend, client protocol.ClientInfo) (Session, error)
}

// Session is the work one connection can ask for: one method per request of
// the protocol, with the protocol's own types.
//
// Methods are called concurrently. Each gets a context that is cancelled when
// the front end cancels the request with engine.cancel, asks for shutdown, or
// goes away.
//
// Errors: return a *protocol.Error (wrapped or not) to choose the code, the
// message and its data. A context.Canceled error is answered with
// CodeCancelled. Any other error is answered with CodeInternal and err.Error()
// as the message, and nothing else of it: no type, no stack.
//
// Secrets: an error's text goes to the front end as it is, and a front end
// shows and logs error messages. The server cannot tell a secret from other
// text, so the rule is the session's to keep: an error must never contain
// secret material, whether a value a prompt returned, a value shown once, or
// anything derived from one. That holds for every error a method returns, and
// for errors of the libraries it calls with a secret: wrap those in a message
// of your own instead of passing their text on. The server does its part
// where it can: the value of a panic is never printed or sent, and a prompt
// answer that cannot be read is never repeated.
type Session interface {
	// ID names the session. It is the SessionID of the engine.initialize
	// result and must not be empty.
	ID() string

	SpecDescribe(ctx context.Context, p protocol.SpecDescribeParams) (protocol.SpecDescribeResult, error)
	SpecGet(ctx context.Context, p protocol.SpecGetParams) (protocol.SpecState, error)
	SpecSet(ctx context.Context, p protocol.SpecSetParams) (protocol.SpecState, error)
	SpecImport(ctx context.Context, p protocol.SpecImportParams) (protocol.SpecImportResult, error)
	SpecExport(ctx context.Context, p protocol.SpecExportParams) (protocol.SpecExportResult, error)

	HostsList(ctx context.Context, p protocol.HostsListParams) (protocol.HostsListResult, error)
	HostsSet(ctx context.Context, p protocol.HostsSetParams) (protocol.HostsListResult, error)
	HostsTrust(ctx context.Context, p protocol.HostsTrustParams) (protocol.HostsListResult, error)
	HostsDiscover(ctx context.Context, p protocol.HostsDiscoverParams) (protocol.HostsDiscoverResult, error)

	ChecksRun(ctx context.Context, p protocol.ChecksRunParams) (protocol.ReadinessReport, error)
	PlanPreview(ctx context.Context, p protocol.PlanPreviewParams) (protocol.PlanPreview, error)

	RunStart(ctx context.Context, p protocol.RunStartParams) (protocol.RunStartResult, error)
	RunStatus(ctx context.Context, p protocol.RunRef) (protocol.RunStatus, error)
	RunCancel(ctx context.Context, p protocol.RunRef) (protocol.RunStatus, error)
	RunPause(ctx context.Context, p protocol.RunRef) (protocol.RunStatus, error)
	RunResume(ctx context.Context, p protocol.RunRef) (protocol.RunStatus, error)

	SessionList(ctx context.Context, p protocol.SessionListParams) (protocol.SessionListResult, error)
	SessionAttach(ctx context.Context, p protocol.SessionAttachParams) (protocol.SessionAttachResult, error)

	// Close tells the session that its connection has ended. It is called
	// once, after the requests in flight have returned or have ignored their
	// cancelled context for longer than Options.ShutdownGrace. The Frontend
	// given to Open returns ErrConnectionClosed from then on.
	Close()
}

// Frontend is the front end as a session sees it.
type Frontend interface {
	// Client is what the front end said about itself in engine.initialize.
	Client() protocol.ClientInfo
	// ClientProtocol is the protocol version the front end named in
	// engine.initialize. A session sends what a later 1.x minor adds, such as
	// a new prompt, only to a front end of that minor or newer; see the
	// compatibility rule in docs/internal/desktop-engine-protocol.md.
	ClientProtocol() protocol.Version

	// Emit sends an event: a value of, or a pointer to, one of the protocol's
	// event types, such as protocol.StepStartedEvent. The server fills in the
	// Seq and At of its EventHeader; whatever the caller put there is
	// overwritten. Given a pointer, it also writes the Seq and At the event
	// was sent with into the caller's event once the event has its place.
	// Emit returns when the event has its place in the output, so the events
	// of one goroutine arrive in the order it emitted them. It waits while
	// the output queue is full: a front end that reads slowly slows down the
	// code that emits.
	Emit(event any) error

	// Redact registers secrets the session received outside a prompt, such
	// as a credential found in an imported settings file, with the
	// connection's redactor: from then on they are removed from everything
	// the connection sends and from its diagnostics, as a prompt.secret
	// answer is. A value shorter than MinRedactedBytes is not looked for.
	// It does not take the place of the rule in Session: the session still
	// never puts such a value into its output. It registers all of the
	// values or, when they do not fit in the part of the bound not reserved
	// for prompts, none: it returns ErrTooManySecrets and the connection
	// fails, so nothing more is sent on it.
	Redact(values ...string) error

	// Redacts reports whether the connection's redactor would change text:
	// whether it holds a value registered on this connection. A session
	// that returns a document the front end will save, such as an exported
	// settings file, refuses rather than send one with a value replaced.
	Redacts(text string) bool

	// The Prompt methods ask the person in front of the front end and wait
	// for the answer, until ctx is cancelled or the connection ends.
	//
	// They fail with a *protocol.Error of CodeRefused, without sending
	// anything, when the front end did not declare ClientInfo.Prompts, and
	// when its answer does not have the shape of the result: an answer that
	// cannot be read is never an approval. An error the front end answered
	// with is returned as that *protocol.Error. At most MaxPendingPrompts
	// wait for an answer at once; one more fails with CodeBusy.
	//
	// PromptShowOnce is the exception to ctx: it waits for the answer however
	// ctx ends, because the engine cannot show its values again, and returns
	// early only when the connection ends. It fails without sending anything
	// for a value shorter than MinRedactedBytes, which the redactor could not
	// keep out of other messages. Every other prompt is withdrawn
	// with prompt.withdrawn when ctx ends before its answer.
	//
	// What a prompt returns may be a secret. It must never be put into an
	// error, a panic or a log line; see Session.
	PromptHostKey(ctx context.Context, p protocol.HostKeyPromptParams) (protocol.HostKeyPromptResult, error)
	PromptConfirm(ctx context.Context, p protocol.ConfirmPromptParams) (protocol.ConfirmPromptResult, error)
	PromptSecret(ctx context.Context, p protocol.SecretPromptParams) (protocol.SecretPromptResult, error)
	PromptShowOnce(ctx context.Context, p protocol.ShowOncePromptParams) (protocol.ShowOncePromptResult, error)
}
