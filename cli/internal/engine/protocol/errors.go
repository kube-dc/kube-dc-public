package protocol

import "fmt"

// Error is the error member of a failed response.
type Error struct {
	// Code is a JSON-RPC code or one of the engine's codes below.
	Code ErrorCode `json:"code"`
	// Message is one sentence a person can read. It never contains secrets.
	Message string `json:"message"`
	// Data says what to do about it.
	Data *ErrorData `json:"data,omitempty"`
}

// ErrorData is the optional detail of an Error.
type ErrorData struct {
	// Reason is a stable slug for the cause, for example "host-key-mismatch".
	Reason string `json:"reason,omitempty"`
	// NextAction tells the person what to do next.
	NextAction string `json:"nextAction,omitempty"`
	// Field names the form field at fault, when there is one.
	Field string `json:"field,omitempty"`
}

func (e *Error) Error() string { return fmt.Sprintf("%s (%d)", e.Message, e.Code) }

// ErrorCode is the numeric code of an Error.
type ErrorCode int

// Codes defined by JSON-RPC 2.0.
const (
	CodeParseError     ErrorCode = -32700
	CodeInvalidRequest ErrorCode = -32600
	CodeMethodNotFound ErrorCode = -32601
	CodeInvalidParams  ErrorCode = -32602
	CodeInternal       ErrorCode = -32603
)

// Codes defined by the engine.
const (
	// CodeNotInitialized: a method was called before engine.initialize
	// succeeded.
	CodeNotInitialized ErrorCode = 1001
	// CodeVersionMismatch: the two sides cannot work together; see Compatible.
	CodeVersionMismatch ErrorCode = 1002
	// CodeBusy: a run is active and the method would change what it runs on,
	// or the engine is already working on as many requests as it takes at
	// once.
	CodeBusy ErrorCode = 1003
	// CodeBlocked: checks block the action. Run checks.run for the findings.
	CodeBlocked ErrorCode = 1004
	// CodeStale: the caller's revision or plan hash is not the current one.
	CodeStale ErrorCode = 1005
	// CodeHostKeyMismatch: a host presented a key other than the pinned one.
	// This is never offered as a prompt.
	CodeHostKeyMismatch ErrorCode = 1006
	// CodeCancelled: the request was cancelled before it finished.
	CodeCancelled ErrorCode = 1007
	// CodeNotFound: the run, session, host or field does not exist.
	CodeNotFound ErrorCode = 1008
	// CodeRefused: the person declined a prompt the action needed.
	CodeRefused ErrorCode = 1009
	// CodeUnsupported: this engine does not offer the capability.
	CodeUnsupported ErrorCode = 1010
)

// ErrorCodes names every code, for the generated schema and TypeScript.
var ErrorCodes = []NamedCode{
	{"parseError", CodeParseError},
	{"invalidRequest", CodeInvalidRequest},
	{"methodNotFound", CodeMethodNotFound},
	{"invalidParams", CodeInvalidParams},
	{"internal", CodeInternal},
	{"notInitialized", CodeNotInitialized},
	{"versionMismatch", CodeVersionMismatch},
	{"busy", CodeBusy},
	{"blocked", CodeBlocked},
	{"stale", CodeStale},
	{"hostKeyMismatch", CodeHostKeyMismatch},
	{"cancelled", CodeCancelled},
	{"notFound", CodeNotFound},
	{"refused", CodeRefused},
	{"unsupported", CodeUnsupported},
}

// NamedCode pairs an error code with its name in generated code.
type NamedCode struct {
	Name string
	Code ErrorCode
}
