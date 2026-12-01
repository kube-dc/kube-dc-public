package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"runtime"
	"runtime/debug"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/shalb/kube-dc/cli/internal/engine/protocol"
)

// The limits of one connection. They are generous for a front end that a
// person drives and small enough that a front end which misbehaves, or stops
// reading, cannot make the engine hold memory or goroutines without bound.
const (
	// DefaultShutdownGrace is how long Serve waits for cancelled requests,
	// and then for the output to be written, when Options.ShutdownGrace is
	// zero.
	DefaultShutdownGrace = 10 * time.Second
	// DefaultMaxInFlight is how many requests a connection may have
	// unanswered at once when Options.MaxInFlight is zero. One more is
	// answered with CodeBusy.
	DefaultMaxInFlight = 64
	// DefaultWriteTimeout is how long the front end may take to accept one
	// message when Options.WriteTimeout is zero.
	DefaultWriteTimeout = 30 * time.Second
	// MaxPendingPrompts is how many prompts may wait for an answer at once.
	MaxPendingPrompts = 16
	// MaxQueuedMessages and MaxQueuedBytes bound what the engine's work has
	// produced and the front end has not read yet: answers of handlers,
	// events and prompts. A sender waits while the queue is full.
	MaxQueuedMessages = 1024
	MaxQueuedBytes    = 2 * protocol.MaxMessageBytes
	// MaxReaderAnswers and MaxReaderAnswerBytes bound the answers the engine
	// gives while it reads, without doing work: errors, refusals and the
	// acknowledgements of the engine's own methods. They never wait for the
	// front end, so that the engine can always go on reading. A front end
	// that leaves this many unread and still sends has stopped reading: the
	// connection fails with ErrOutputStalled.
	MaxReaderAnswers     = 1024
	MaxReaderAnswerBytes = 1 << 20
	// maxReaderMessage is how long the message of an error the engine gives
	// while it reads may be. Longer text is cut.
	maxReaderMessage = 2048
)

// ErrRequestsUnanswered is the failure of a connection that ended with
// requests the engine had read and did not answer: they were cancelled and
// did not return, or their answers found no room in the output, before
// Options.ShutdownGrace had passed.
var ErrRequestsUnanswered = errors.New("requests were left without an answer")

// Options configures a Server.
type Options struct {
	// Engine identifies the build in engine.hello. Version and Mode are
	// required; OS and Arch default to the running system's.
	Engine protocol.EngineInfo
	// Capabilities are the optional parts of the protocol this engine offers.
	// A method whose capability is not listed is answered with
	// CodeUnsupported before the Backend sees it.
	Capabilities []protocol.Capability
	// Backend does the work. Required.
	Backend Backend
	// Log receives diagnostics, one line each. It must not be the stream the
	// protocol is written to. Nil discards them.
	Log io.Writer
	// Now is the clock that stamps events. Nil means time.Now.
	Now func() time.Time
	// ShutdownGrace is how long Serve waits, once a connection ends, for
	// requests that were cancelled and have not returned, and then once more
	// for what is queued to be written. After the first wait their answers
	// are dropped; after the second Serve returns an error. Zero means
	// DefaultShutdownGrace.
	ShutdownGrace time.Duration
	// MaxInFlight is how many requests may be unanswered at once. Zero means
	// DefaultMaxInFlight.
	MaxInFlight int
	// WriteTimeout is how long one message may take to be accepted by the
	// output. A front end that takes longer has stopped reading: the
	// connection fails with ErrOutputStalled. Zero means DefaultWriteTimeout.
	WriteTimeout time.Duration

	// queuedMessages, queuedBytes and readerAnswers replace
	// MaxQueuedMessages, MaxQueuedBytes and MaxReaderAnswers in tests, and
	// afterFunc replaces the timer that enforces WriteTimeout, so that a test
	// decides when that time has passed.
	queuedMessages, queuedBytes, readerAnswers int
	afterFunc                                  func(time.Duration, func()) (stop func() bool)
}

// Server speaks the engine protocol. It holds no connection state: every
// Serve call is a connection of its own.
type Server struct {
	engine  protocol.EngineInfo
	caps    []protocol.Capability
	backend Backend
	log     *logger
	now     func() time.Time
	grace   time.Duration

	maxInFlight  int
	writeTimeout time.Duration
	limits       outputLimits
	afterFunc    func(time.Duration, func()) (stop func() bool)
}

// provisional reports whether every method behind capability c is
// provisional (protocol.Method.Provisional).
func provisional(c protocol.Capability) bool {
	found := false
	for _, m := range protocol.Methods {
		if m.Capability == c {
			if !m.Provisional {
				return false
			}
			found = true
		}
	}
	return found
}

// New checks the options and returns a Server.
func New(o Options) (*Server, error) {
	if o.Backend == nil {
		return nil, errors.New("engine: a server needs a backend")
	}
	if o.Engine.Version == "" {
		return nil, errors.New("engine: a server needs the engine's version")
	}
	if o.Engine.Mode != protocol.ModeLive && o.Engine.Mode != protocol.ModeDemo {
		return nil, fmt.Errorf("engine: mode %q is not one the protocol knows", o.Engine.Mode)
	}
	for _, c := range o.Capabilities {
		if provisional(c) {
			// Its methods are not part of the stable protocol yet: the minor
			// version that first offers it fixes them.
			return nil, fmt.Errorf("engine: capability %q is provisional in protocol %s and cannot be offered", c, protocol.Current)
		}
	}
	s := &Server{
		engine:  o.Engine,
		caps:    append([]protocol.Capability{}, o.Capabilities...),
		backend: o.Backend,
		log:     &logger{w: o.Log},
		now:     o.Now,
		grace:   o.ShutdownGrace,

		maxInFlight:  o.MaxInFlight,
		writeTimeout: o.WriteTimeout,
		limits: outputLimits{messages: o.queuedMessages, bytes: o.queuedBytes,
			answers: o.readerAnswers, answerBytes: MaxReaderAnswerBytes},
		afterFunc: o.afterFunc,
	}
	if s.engine.OS == "" {
		s.engine.OS = runtime.GOOS
	}
	if s.engine.Arch == "" {
		s.engine.Arch = runtime.GOARCH
	}
	if s.log.w == nil {
		s.log.w = io.Discard
	}
	if s.now == nil {
		s.now = time.Now
	}
	if s.grace <= 0 {
		s.grace = DefaultShutdownGrace
	}
	if s.maxInFlight <= 0 {
		s.maxInFlight = DefaultMaxInFlight
	}
	if s.writeTimeout <= 0 {
		s.writeTimeout = DefaultWriteTimeout
	}
	if s.limits.messages <= 0 {
		s.limits.messages = MaxQueuedMessages
	}
	if s.limits.bytes <= 0 {
		s.limits.bytes = MaxQueuedBytes
	}
	if s.limits.answers <= 0 {
		s.limits.answers = MaxReaderAnswers
	}
	if s.afterFunc == nil {
		s.afterFunc = realAfterFunc
	}
	return s, nil
}

// Serve runs one connection: it writes engine.hello to out, then answers the
// requests it reads from in until the front end sends engine.shutdown, in
// ends, or ctx is cancelled.
//
// A nil return is a promise: every request Serve read was answered, and every
// answer, event and prompt it had accepted for sending was written to out,
// the answer to engine.shutdown included. Serve returns nil only after
// engine.shutdown or when in ends between two messages, and only if that
// holds. Whenever it does not hold, Serve returns an error, whichever way the
// connection ended:
//
//   - in fails or ends inside a message, a line exceeds
//     protocol.MaxMessageBytes, or ctx is cancelled;
//   - out fails or stalls (ErrOutputStalled), at any time, the end of the
//     connection included;
//   - a request is left without an answer (ErrRequestsUnanswered).
//
// More than one can apply, and the error then wraps each of them.
//
// When a connection ends, the requests still in flight are cancelled, and are
// answered with CodeCancelled when they stop because of it. The answer to
// engine.shutdown is queued behind them, in the same step that refuses every
// later message, and so is the last line on out. It is written even when
// requests were left behind; the return is an error all the same.
//
// Ending is bounded whatever the front end does: at most ShutdownGrace for
// the requests in flight and ShutdownGrace again for the output. Serve waits
// neither for a Read of in nor for a Write to out that does not return: when
// it gives up on one, that call is left behind, and a Write that was already
// in progress is the only thing that can still reach out afterwards.
func (s *Server) Serve(ctx context.Context, in io.Reader, out io.Writer) error {
	c := s.newConn(ctx, out)
	defer c.cancel()

	// The hello is on the wire before anything is read.
	hello := protocol.Hello{Protocol: protocol.Current, Engine: s.engine, Capabilities: s.caps}
	err := c.notify(protocol.MethodHello, hello)
	if err == nil {
		err = c.out.flush()
	}
	if err != nil {
		_ = c.out.finish(nil, s.grace)
		return fmt.Errorf("engine: write %s: %w", protocol.MethodHello, err)
	}

	read := make(chan readEnd, 1)
	go func() { read <- c.read(in) }()
	var end readEnd
	select {
	case end = <-read:
	case <-c.out.failed:
	case <-ctx.Done():
		end.err = context.Cause(ctx)
	}

	c.stop()
	var last *protocol.Message
	if end.shutdown != nil {
		if m, err := protocol.NewResult(end.shutdown, protocol.Empty{}); err == nil {
			last = &m
		}
	}
	failure := c.out.finish(last, s.grace)
	// The output takes nothing more, so the count is final: the requests
	// that ended without an answer, and those that have not ended at all.
	c.mu.Lock()
	session := c.session
	unanswered := c.unanswered + len(c.inflight)
	c.mu.Unlock()
	if session != nil {
		c.closeSession(session)
	}
	errs := []error{end.err}
	if failure != nil {
		// Something the front end was owed did not reach it.
		errs = append(errs, fmt.Errorf("engine: write: %w", failure))
	}
	if unanswered != 0 {
		c.logf("%d request(s) were left without an answer", unanswered)
		errs = append(errs, fmt.Errorf("engine: %w: %d of them, %s after the connection was asked to end", ErrRequestsUnanswered, unanswered, s.grace))
	}
	return errors.Join(errs...)
}

func (s *Server) newConn(ctx context.Context, out io.Writer) *conn {
	c := &conn{
		srv:         s,
		out:         newOutput(out, s.writeTimeout, s.limits, s.afterFunc),
		gone:        make(chan struct{}),
		inflight:    map[string]*flight{},
		prompts:     map[string]waiting{},
		lateSecrets: map[string]bool{},
	}
	c.ctx, c.cancel = context.WithCancel(ctx)
	return c
}

// flight is one request that is being worked on. The table of requests in
// flight is keyed by id and an id is used again and again, so the table holds
// the request itself: only the request that put an entry there may take it
// out.
type flight struct {
	cancel context.CancelFunc
}

// How a request leaves the table.
const (
	// answered: its answer has its place in the output queue.
	answered = true
	// gaveUp: its goroutine has ended. If the request is still in the table
	// then, it was never answered.
	gaveUp = false
)

// conn is the state of one connection. It is the Frontend its session sees.
type conn struct {
	srv *Server
	out *output
	// secrets holds, in one word so that one read sees both, the count of
	// prompt.secret prompts whose answer has not been registered yet (low
	// 32 bits) and an epoch that every change of the count moves (high 32
	// bits). While the count is not zero, an answer sent whole is not
	// written: the person may be about to give a value it holds (Sol
	// rounds 6 to 14).
	secrets atomic.Uint64
	// lateSecrets are the prompt.secret prompts withdrawn while waiting,
	// whose late answer is registered with the redactor and never used.
	lateSecrets map[string]bool
	lateOrder   []string // lateSecrets' keys, oldest first

	// ctx is the parent of every request's context. gone is closed when the
	// connection ends, before ctx is cancelled, so that code woken by either
	// can tell a cancelled request from a connection that is over.
	ctx    context.Context
	cancel context.CancelFunc
	gone   chan struct{}

	mu      sync.Mutex
	stopped bool
	session Session // nil until engine.initialize has succeeded
	client  protocol.ClientInfo
	// clientProtocol is the version the front end named in engine.initialize.
	clientProtocol protocol.Version
	inflight       map[string]*flight // by the request id's JSON text
	prompts        map[string]waiting // by the prompt id's JSON text
	promptN        int64
	handlers       sync.WaitGroup
	// unanswered counts the requests that left the table without an answer.
	unanswered int

	// events is held while the session's own messages, events and prompts,
	// are written. It keeps sequence numbers in the order of the lines that
	// carry them, and keeps those messages behind the answer to
	// engine.initialize.
	events sync.Mutex
	seq    int64
}

// readEnd says why reading stopped: a shutdown request to answer, an error,
// or neither when the input simply ended.
type readEnd struct {
	shutdown json.RawMessage
	err      error
}

// read is the reading goroutine. It never waits for the front end to read:
// everything it sends itself goes through reply, which does not wait, and
// the work it starts answers from goroutines of its own. A front end can
// therefore always get a cancellation, the answer to a prompt or a shutdown
// through, however far behind it is with reading.
func (c *conn) read(in io.Reader) readEnd {
	dec := protocol.NewDecoder(in)
	for {
		m, err := dec.Decode()
		if c.isStopped() {
			return readEnd{}
		}
		if err != nil {
			var bad *protocol.DecodeError
			switch {
			case errors.As(err, &bad):
				// The line's own content is not logged: it may be a prompt
				// answer that carries a secret.
				c.logf("answered an unreadable line with error %d", bad.Code)
				c.sendError(bad.ID, &protocol.Error{Code: bad.Code, Message: "the engine could not read a message: " + bad.Err.Error()})
				continue
			case errors.Is(err, io.EOF):
				return readEnd{}
			case errors.Is(err, protocol.ErrMessageTooLong):
				c.sendError(nil, &protocol.Error{Code: protocol.CodeInvalidRequest,
					Message: fmt.Sprintf("a message is longer than %d bytes; the engine ends the connection", protocol.MaxMessageBytes)})
			}
			return readEnd{err: fmt.Errorf("engine: read: %w", err)}
		}
		// The decoder has checked that the id is no longer than
		// protocol.MaxIDBytes, so an id is always small enough to answer by.
		switch {
		case m.IsResponse():
			c.deliver(m)
		case m.IsNotification():
			c.logf("ignored notification %q: a front end sends requests and answers only", c.clip(m.Method))
		default:
			if c.request(m) {
				return readEnd{shutdown: m.ID}
			}
		}
	}
}

// request handles one request on the reading goroutine: it answers the ones
// that need no work and starts a goroutine for the rest. It reports whether
// the request was engine.shutdown, which the caller answers last.
func (c *conn) request(m protocol.Message) (shutdown bool) {
	// An id belongs to one request until that request is answered. This is
	// the one place that decides it, before the method is even looked at, so
	// it holds for the engine's own methods as for a session's.
	c.mu.Lock()
	_, taken := c.inflight[string(m.ID)]
	c.mu.Unlock()
	if taken {
		c.fail(m.ID, protocol.CodeInvalidRequest, fmt.Sprintf("request id %s is already used by a request that has not been answered", c.clip(string(m.ID))), "duplicate-id")
		return false
	}
	method, ok := protocol.Lookup(m.Method)
	if !ok || method.Kind != protocol.KindRequest {
		c.fail(m.ID, protocol.CodeMethodNotFound, fmt.Sprintf("%q is not a method a front end can call", c.clip(m.Method)), "")
		return false
	}
	if m.Method == protocol.MethodInitialize {
		c.initialize(m)
		return false
	}
	c.mu.Lock()
	session := c.session
	c.mu.Unlock()
	if session == nil {
		c.fail(m.ID, protocol.CodeNotInitialized, fmt.Sprintf("%s was called before %s succeeded", m.Method, protocol.MethodInitialize), "")
		return false
	}
	if method.Capability != "" && !slices.Contains(c.srv.caps, method.Capability) {
		c.fail(m.ID, protocol.CodeUnsupported, fmt.Sprintf("%s needs capability %q, which this engine does not offer", m.Method, method.Capability), "capability-missing")
		return false
	}
	if method.Person && !c.Client().Prompts {
		c.sendError(m.ID, &protocol.Error{Code: protocol.CodeRefused,
			Message: fmt.Sprintf("%s is a person's decision and this front end does not ask one", m.Method),
			Data: &protocol.ErrorData{Reason: "no-person-to-ask",
				NextAction: "Open the session in a front end that a person uses and decide there."}})
		return false
	}
	switch m.Method {
	case protocol.MethodShutdown:
		var p protocol.ShutdownParams
		if err := decodeInto(m.Params, &p, "params"); err != nil {
			c.fail(m.ID, protocol.CodeInvalidParams, err.Error(), "")
			return false
		}
		return true
	case protocol.MethodCancel:
		c.cancelRequest(m)
		return false
	}
	h, ok := handlers[m.Method]
	if !ok {
		c.fail(m.ID, protocol.CodeInternal, fmt.Sprintf("the engine has no handler for %s", m.Method), "")
		return false
	}
	c.start(m, session, h)
	return false
}

// versionNextAction says which side to update when a front end of protocol
// app cannot talk to an engine of protocol engine.
func versionNextAction(app, engine protocol.Version) string {
	switch {
	case app.Major < 0 || app.Minor < 0:
		return fmt.Sprintf("Name the front end's protocol version as two numbers of zero or more; this engine speaks %s.", engine)
	case app.Major < engine.Major:
		return fmt.Sprintf("Update the front end to one that speaks protocol %d.x: this engine speaks %s.", engine.Major, engine)
	case app.Major > engine.Major:
		return fmt.Sprintf("Use an engine that speaks protocol %d.x: this one speaks %s.", app.Major, engine)
	}
	return fmt.Sprintf("Update the engine: a front end of protocol %s needs an engine of protocol %d.%d or newer, and this one speaks %s.", app, app.Major, app.Minor-1, engine)
}

func (c *conn) initialize(m protocol.Message) {
	c.mu.Lock()
	initialized := c.session != nil
	c.mu.Unlock()
	if initialized {
		c.fail(m.ID, protocol.CodeInvalidRequest, protocol.MethodInitialize+" has already succeeded on this connection", "")
		return
	}
	var p protocol.InitializeParams
	if err := decodeInto(m.Params, &p, "params"); err != nil {
		c.fail(m.ID, protocol.CodeInvalidParams, err.Error(), "")
		return
	}
	if err := protocol.Compatible(p.Protocol, protocol.Current); err != nil {
		c.sendError(m.ID, &protocol.Error{Code: protocol.CodeVersionMismatch, Message: err.Error(), Data: &protocol.ErrorData{
			Reason:     "protocol-version",
			NextAction: versionNextAction(p.Protocol, protocol.Current),
		}})
		return
	}
	var session Session
	var id string
	_, err := c.invoke(m.Method, func() (any, error) {
		opened, err := c.srv.backend.Open(c.ctx, c, p.Client)
		if err != nil {
			return nil, err
		}
		if opened == nil {
			return nil, errors.New("the engine opened no session")
		}
		session, id = opened, opened.ID()
		return nil, nil
	})
	if err == nil && id == "" {
		err = errors.New("the engine opened a session without an id")
		c.closeSession(session)
	}
	if err != nil {
		c.reply(c.response(m.ID, m.Method, nil, err), m.Method)
		return
	}
	// The session can reach the front end from the moment it is recorded.
	// Whatever it sends waits for this lock, so the answer to
	// engine.initialize is on the wire first.
	c.events.Lock()
	defer c.events.Unlock()
	c.mu.Lock()
	if c.stopped {
		c.mu.Unlock()
		c.closeSession(session)
		return
	}
	c.session, c.client, c.clientProtocol = session, p.Client, p.Protocol
	c.mu.Unlock()
	c.reply(c.response(m.ID, m.Method, protocol.InitializeResult{Protocol: protocol.Current, SessionID: id, Capabilities: c.srv.caps}, nil), m.Method)
}

func (c *conn) cancelRequest(m protocol.Message) {
	var p protocol.CancelParams
	if err := decodeInto(m.Params, &p, "params"); err != nil {
		c.fail(m.ID, protocol.CodeInvalidParams, err.Error(), "")
		return
	}
	key := strings.TrimSpace(p.RequestID)
	if !json.Valid([]byte(key)) || (key[0] != '"' && key[0] != '-' && (key[0] < '0' || key[0] > '9')) {
		// The likely mistake is a string id sent without its quotes, which
		// would otherwise match nothing and look like success.
		c.fail(m.ID, protocol.CodeInvalidParams, `params.requestId must be the request's id as JSON text: 7 for a number, "\"abc\"" for a string`, "")
		return
	}
	c.mu.Lock()
	target := c.inflight[key]
	c.mu.Unlock()
	// The answer is queued before the request is stopped, so it is on the
	// wire before anything the cancellation causes: a prompt.withdrawn, the
	// cancelled answer.
	c.reply(c.response(m.ID, m.Method, protocol.Empty{}, nil), m.Method)
	if target != nil {
		target.cancel()
	}
}

// start runs a request in its own goroutine. The caller has checked that the
// id is free.
func (c *conn) start(m protocol.Message, session Session, h handler) {
	key := string(m.ID)
	c.mu.Lock()
	if c.stopped {
		// Read while the connection was already ending: it gets no answer.
		c.unanswered++
		c.mu.Unlock()
		return
	}
	if len(c.inflight) >= c.srv.maxInFlight {
		c.mu.Unlock()
		c.fail(m.ID, protocol.CodeBusy, fmt.Sprintf("the engine is already working on %d requests for this front end and takes no more until one is answered", c.srv.maxInFlight), "too-many-requests")
		return
	}
	ctx, cancel := context.WithCancel(c.ctx)
	after := &afterAnswer{logf: c.logf}
	ctx = context.WithValue(ctx, afterKey{}, after)
	this := &flight{cancel: cancel}
	c.inflight[key] = this
	c.handlers.Add(1)
	c.mu.Unlock()

	go func() {
		defer c.handlers.Done()
		defer cancel()
		// If the answer never got its place, the connection is ending and
		// the request goes unanswered.
		defer c.land(key, this, gaveUp)
		result, err := c.invoke(m.Method, func() (any, error) { return h.call(ctx, session, m.Params) })
		// The id stays taken until the answer has its place in the output
		// queue: from then on nothing sent for a later request with the same
		// id can overtake it, and the front end cannot have seen it yet.
		answer := c.response(m.ID, m.Method, result, err)
		placed := c.respond(answer, m.Method, h.whole, func() { c.land(key, this, answered) })
		// What the request asked to do after its answer starts only now
		// that the answer is in the queue, and only after a success.
		after.fire(placed && answer.Error == nil)
	}()
}

// land takes a request out of the table of requests in flight, which frees
// its id and its place under the limit. It does so only while the entry is
// still this request's own. A request lands when its answer is queued and
// once more when its goroutine ends; by the second time the front end may
// have read the answer and started another request with the same id, and
// that one's entry is not this one's to remove.
//
// A request that is still in the table when its goroutine ends was not
// answered, and is counted: Serve does not return nil with one of those.
func (c *conn) land(key string, this *flight, how bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.inflight[key] != this {
		return
	}
	delete(c.inflight, key)
	if how == gaveUp {
		c.unanswered++
	}
}

// invoke calls backend code and turns a panic into an internal error.
//
// The value of a panic is never printed, anywhere: the code that panicked may
// have held a secret a prompt gave it, and the value may contain it. The
// diagnostics get the method, the Go type of the value and the stack, which
// shows where it happened and holds no values. The front end gets the method.
func (c *conn) invoke(method string, f func() (any, error)) (result any, err error) {
	defer func() {
		if r := recover(); r != nil {
			c.logf("panic while handling %s: a value of type %T, not printed because it may hold a secret\n%s", method, r, debug.Stack())
			result, err = nil, &protocol.Error{Code: protocol.CodeInternal,
				Message: fmt.Sprintf("the engine failed while handling %s; its diagnostics say why", method)}
		}
	}()
	return f()
}

func (c *conn) closeSession(s Session) {
	defer func() {
		if r := recover(); r != nil {
			c.logf("panic while closing the session: a value of type %T, not printed because it may hold a secret\n%s", r, debug.Stack())
		}
	}()
	s.Close()
}

// stop ends the connection for its handlers: prompts stop waiting, request
// contexts are cancelled, and the handlers get the grace period to return
// and to place their answers. What is still in flight after it is left
// behind; Serve counts it once the output is sealed and reports it.
func (c *conn) stop() {
	c.mu.Lock()
	c.stopped = true
	close(c.gone)
	c.mu.Unlock()
	c.cancel()

	done := make(chan struct{})
	go func() {
		c.handlers.Wait()
		close(done)
	}()
	timer := time.NewTimer(c.srv.grace)
	defer timer.Stop()
	select {
	case <-done:
	case <-timer.C:
		c.mu.Lock()
		n := len(c.inflight)
		c.mu.Unlock()
		c.logf("%d request(s) did not finish within %s of being cancelled and are left behind; they get no answer", n, c.srv.grace)
	}
}

func (c *conn) isStopped() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.stopped
}

// response builds the response to a request: the error when there is one,
// the result in wire form otherwise.
func (c *conn) response(id json.RawMessage, method string, result any, err error) protocol.Message {
	if err != nil {
		return protocol.NewError(id, c.protocolError(method, err))
	}
	wire, err := outgoing(result)
	var m protocol.Message
	if err == nil {
		m, err = protocol.NewResult(id, wire)
	}
	if err != nil {
		// The result breaks a rule of the wire. The error names the member
		// at fault and not its value.
		c.logf("the result of %s is not fit to send: %v", method, err)
		m = protocol.NewError(id, &protocol.Error{Code: protocol.CodeInternal,
			Message: fmt.Sprintf("the result of %s is not fit to send; the engine's diagnostics say why", method)})
	}
	return m
}

// Every request is owed a response. There are two ways to send one, for the
// two kinds of sender output knows; they treat a response that cannot go on
// the wire, because it is over the size limit, in the same way: it is
// replaced by a short internal error for the same id, and if not even that
// can be sent the connection ends with an error instead of leaving the
// request unanswered.

// respond sends the response of a handler. It waits while the output queue
// is full. committed is called when the response has its place in the queue;
// see output.send. It reports whether m itself has its place, rather than a
// short error that replaced it or nothing at all.
//
// whole sends a successful m only as it was made: when the redactor would
// change it, a refusal for the same id is sent instead (see handler.whole).
func (c *conn) respond(m protocol.Message, method string, whole bool, committed func()) bool {
	refused := false
	refusal := protocol.NewError(m.ID, &protocol.Error{Code: protocol.CodeBlocked,
		Message: fmt.Sprintf("the answer to %s holds a value this connection keeps secret, so it would arrive changed; it was not sent", method),
		Data: &protocol.ErrorData{Reason: "redacted-content",
			NextAction: "Change the setting that holds that value, or repeat the request on a new connection."}})
	sent := c.deliverResponse(m, method, func(m protocol.Message) error {
		if !whole || m.Error != nil {
			return c.out.send(m, committed)
		}
		// A value registered while the answer waits to be written is
		// caught by the writer, which then writes the refusal instead.
		// While the person is asked for a secret, the answer is not written
		// at all: they may be about to give a value it holds, which the
		// redactor cannot know yet.
		withheld := protocol.NewError(m.ID, &protocol.Error{Code: protocol.CodeBlocked,
			Message: fmt.Sprintf("the answer to %s is not sent while a secret is being asked for on this connection", method),
			Data: &protocol.ErrorData{Reason: "secret-pending",
				NextAction: "Answer or decline the secret prompt, then repeat the request."}})
		err := c.out.sendWithheld(m, committed, intactLine(m), func(err error) *protocol.Message {
			if errors.Is(err, errWithheld) {
				return &withheld
			}
			return &refusal
		}, c.secretsWaiting, c.secretEpochNow)
		if !errors.Is(err, errRedactedLine) {
			return err
		}
		refused = true
		return c.out.send(refusal, committed)
	})
	return sent && !refused
}

// reply sends a response from the reading goroutine. It never waits: see
// output.sendFirst. An error's message is cut to a length that keeps the
// reader's answers small whatever the front end, or a backend, put in it.
func (c *conn) reply(m protocol.Message, method string) {
	if m.Error != nil {
		// Redacted before it is cut, so a cut cannot leave part of a
		// secret where the redactor would no longer find it.
		cut := *m.Error
		cut.Message = c.out.redact.text(cut.Message)
		if len(cut.Message) > maxReaderMessage {
			cut.Message = strings.ToValidUTF8(cut.Message[:maxReaderMessage], "") + "..."
		}
		m.Error = &cut
	}
	c.deliverResponse(m, method, c.out.sendFirst)
}

func (c *conn) deliverResponse(m protocol.Message, method string, send func(protocol.Message) error) (sent bool) {
	err := send(m)
	var unfit *unsendable
	if !errors.As(err, &unfit) {
		return err == nil // sent, or the connection is over
	}
	c.logf("the answer to %s cannot be sent: %v", what(method), err)
	short := protocol.NewError(m.ID, &protocol.Error{Code: protocol.CodeInternal,
		Message: "the engine's answer could not be sent; its diagnostics say why"})
	if err := send(short); errors.As(err, &unfit) {
		c.out.fail(fmt.Errorf("a request cannot be answered: %w", err))
	}
	return false
}

func what(method string) string {
	if method == "" {
		return "a message that could not be read"
	}
	return method
}

// fail and sendError answer from the reading goroutine.
func (c *conn) fail(id json.RawMessage, code protocol.ErrorCode, message, reason string) {
	e := &protocol.Error{Code: code, Message: message}
	if reason != "" {
		e.Data = &protocol.ErrorData{Reason: reason}
	}
	c.sendError(id, e)
}

func (c *conn) sendError(id json.RawMessage, e *protocol.Error) {
	c.reply(protocol.NewError(id, e), "")
}

// protocolError chooses the error a front end sees for what a Session method
// returned. See Session for the rule.
func (c *conn) protocolError(method string, err error) (out *protocol.Error) {
	defer func() {
		// An error whose Error method panics, such as a nil *protocol.Error
		// returned as an error, must not take the connection down.
		if r := recover(); r != nil {
			c.logf("%s returned an error whose text cannot be read: reading it panicked with a value of type %T", method, r)
			out = &protocol.Error{Code: protocol.CodeInternal, Message: fmt.Sprintf("the engine failed while handling %s", method)}
		}
	}()
	var pe *protocol.Error
	if errors.As(err, &pe) && pe != nil {
		e := *pe
		if e.Code == 0 {
			e.Code = protocol.CodeInternal
		}
		if e.Message == "" {
			e.Message = fmt.Sprintf("%s failed", method)
		}
		return &e
	}
	if errors.Is(err, context.Canceled) {
		return &protocol.Error{Code: protocol.CodeCancelled, Message: fmt.Sprintf("%s was cancelled", method)}
	}
	if errors.Is(err, ErrConnectionClosed) {
		return &protocol.Error{Code: protocol.CodeCancelled, Message: fmt.Sprintf("%s stopped because the connection ended", method)}
	}
	message := err.Error()
	if message == "" {
		message = fmt.Sprintf("%s failed", method)
	}
	return &protocol.Error{Code: protocol.CodeInternal, Message: message}
}

// logf writes a diagnostic. The connection's secrets are removed from it, as
// from everything the engine sends.
func (c *conn) logf(format string, args ...any) {
	c.srv.log.print(c.out.redact.text(fmt.Sprintf(format, args...)))
}

// clip shortens text that came from the front end before it is repeated in a
// message or a diagnostic. The connection's secrets are removed first: once
// the text is quoted or cut, the redaction of the line it goes into could no
// longer find them.
func (c *conn) clip(s string) string { return clip(c.out.redact.text(s)) }

// clip shortens text before it is repeated in a message or a diagnostic.
func clip(s string) string {
	const limit = 80
	if len(s) <= limit {
		return s
	}
	return strings.ToValidUTF8(s[:limit], "") + "..."
}

// logger writes diagnostics, one Write per line, from any goroutine.
type logger struct {
	mu sync.Mutex
	w  io.Writer
}

func (l *logger) print(line string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	fmt.Fprintf(l.w, "engine: %s\n", line)
}
