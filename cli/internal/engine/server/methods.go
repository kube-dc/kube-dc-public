package server

import (
	"context"
	"encoding/json"
	"reflect"

	"github.com/shalb/kube-dc/cli/internal/engine/protocol"
)

// handler runs one request against a session.
type handler struct {
	// params and result are the Go types the handler decodes and returns. A
	// test compares them with protocol.Methods, so the table cannot drift
	// from the registry.
	params, result reflect.Type
	call           func(ctx context.Context, s Session, raw json.RawMessage) (any, error)
	// whole means the answer is sent only as it was made. A success the
	// connection's redactor would change is replaced by a refusal
	// (CodeBlocked, reason "redacted-content"): it is a document the front
	// end saves, which must not arrive with "[REDACTED]" in place of a value.
	whole bool
}

// sentWhole marks h's answers as sent only as they were made.
func sentWhole(h handler) handler {
	h.whole = true
	return h
}

func bind[P, R any](method func(Session, context.Context, P) (R, error)) handler {
	return handler{
		params: reflect.TypeFor[P](),
		result: reflect.TypeFor[R](),
		call: func(ctx context.Context, s Session, raw json.RawMessage) (any, error) {
			var p P
			if err := decodeInto(raw, &p, "params"); err != nil {
				return nil, &protocol.Error{Code: protocol.CodeInvalidParams, Message: err.Error()}
			}
			r, err := method(s, ctx, p)
			if err != nil {
				return nil, err
			}
			return r, nil
		},
	}
}

// handlers maps every request a Session answers to its method. The engine
// namespace is not here: the server answers it itself.
var handlers = map[string]handler{
	protocol.MethodSpecDescribe: bind(Session.SpecDescribe),
	protocol.MethodSpecGet:      bind(Session.SpecGet),
	protocol.MethodSpecSet:      bind(Session.SpecSet),
	protocol.MethodSpecImport:   bind(Session.SpecImport),
	protocol.MethodSpecExport:   sentWhole(bind(Session.SpecExport)),

	protocol.MethodHostsList:     bind(Session.HostsList),
	protocol.MethodHostsSet:      bind(Session.HostsSet),
	protocol.MethodHostsTrust:    bind(Session.HostsTrust),
	protocol.MethodHostsDiscover: bind(Session.HostsDiscover),

	protocol.MethodChecksRun:   bind(Session.ChecksRun),
	protocol.MethodPlanPreview: bind(Session.PlanPreview),

	protocol.MethodRunStart:  bind(Session.RunStart),
	protocol.MethodRunStatus: bind(Session.RunStatus),
	protocol.MethodRunCancel: bind(Session.RunCancel),
	protocol.MethodRunPause:  bind(Session.RunPause),
	protocol.MethodRunResume: bind(Session.RunResume),

	protocol.MethodSessionList:   bind(Session.SessionList),
	protocol.MethodSessionAttach: bind(Session.SessionAttach),
}

// eventNames maps each event type a session can emit to its method name: the
// numbered events. engine.hello and prompt.withdrawn are the server's own and
// are not in it.
var eventNames = func() map[reflect.Type]string {
	names := map[reflect.Type]string{}
	for _, m := range protocol.Methods {
		if m.Sequenced() {
			names[m.Params] = m.Name
		}
	}
	return names
}()
