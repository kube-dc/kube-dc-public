package server

import (
	"context"
	"runtime/debug"
	"sync"
)

// afterKey is the context key of a request's afterAnswer.
type afterKey struct{}

// afterAnswer holds what a request asked to run once its answer is placed.
type afterAnswer struct {
	mu    sync.Mutex
	fired bool
	fs    []func(answered bool)
	// logf writes a diagnostic; a panic of the work is reported through it.
	logf func(format string, args ...any)
}

// AfterAnswer arranges for f to be called once the request that ctx belongs
// to has been answered. It is how run.start starts a run whose events follow
// the answer that names the run.
//
// f is called exactly once, on a goroutine of its own. A panic in f is
// recovered and reported as a handler's is, without its value; f's own
// goroutines must recover theirs. answered is true when
// the request succeeded and its answer has its place in the output, so that
// anything f sends follows that answer on the wire. It is false when the
// method returned an error or panicked, or the connection ended before the
// answer had its place; f then cleans up and sends nothing.
//
// ctx itself is cancelled when the request ends, which is before f is
// called, so f must not use it.
//
// AfterAnswer returns false, and does nothing, when ctx does not belong to a
// request this server is handling, or that request has been answered
// already; the caller then decides when to do the work itself.
func AfterAnswer(ctx context.Context, f func(answered bool)) bool {
	a, ok := ctx.Value(afterKey{}).(*afterAnswer)
	if !ok || f == nil {
		return false
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.fired {
		return false
	}
	a.fs = append(a.fs, f)
	return true
}

// fire calls what was registered, once.
func (a *afterAnswer) fire(answered bool) {
	a.mu.Lock()
	fs := a.fs
	a.fired, a.fs = true, nil
	a.mu.Unlock()
	for _, f := range fs {
		go func() {
			// As for a request: the work may hold a secret a prompt gave it,
			// so the value of a panic is never printed, only its type and
			// the stack. The work ends; the engine goes on.
			defer func() {
				if r := recover(); r != nil && a.logf != nil {
					a.logf("panic in work that followed an answer: a value of type %T, not printed because it may hold a secret\n%s", r, debug.Stack())
				}
			}()
			f(answered)
		}()
	}
}
