package server

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"sync"
	"time"

	"github.com/shalb/kube-dc/cli/internal/engine/protocol"
)

// ErrOutputStalled is the failure of a connection whose front end stopped
// reading: a line was not taken within Options.WriteTimeout, or what was
// still queued when the connection ended was not taken within
// Options.ShutdownGrace.
var ErrOutputStalled = errors.New("the front end stopped reading")

// unsendable is the error of a message that cannot be put on the wire as it
// is: it does not validate or it is over the size limit. The connection is
// fine; the message is not.
type unsendable struct{ err error }

func (u *unsendable) Error() string { return u.err.Error() }
func (u *unsendable) Unwrap() error { return u.err }

// outputLimits bounds what waits to be written.
type outputLimits struct {
	// messages and bytes bound the queue of send. A sender waits while it is
	// full.
	messages, bytes int
	// answers and answerBytes bound the list of sendFirst. It never makes a
	// sender wait: one more than it holds fails the output.
	answers, answerBytes int
}

// output is the only way to the protocol stream.
//
// Messages are encoded by the caller's goroutine and queued; one goroutine
// writes them, a whole line per Write. Nobody waits on a Write itself. A
// Write that does not return within the timeout fails the output, and every
// sender, and Serve, go on without it.
//
// There are two ways in, because there are two kinds of sender:
//
//   - send is for the code that does the work: the answers of handlers, the
//     events and prompts of a session. Its queue is bounded and a sender
//     waits while it is full, which is how a front end that reads slowly
//     slows the engine down.
//   - sendFirst is for the goroutine that reads the front end's messages. It
//     must never wait for the front end to read, or a front end that waits
//     for the engine to read would wait for ever, and a cancellation or the
//     answer to a prompt would sit unread behind it. Its list is separate,
//     is written before the queue, and is bounded too: when it is full the
//     front end has sent a great many messages without reading one answer,
//     and the output fails rather than make the reader wait.
type output struct {
	// redact removes the connection's secrets from every message before it
	// is encoded; see redactor.
	redact *redactor

	w         io.Writer
	timeout   time.Duration
	afterFunc func(time.Duration, func()) (stop func() bool)
	limits    outputLimits

	mu         sync.Mutex
	first      []pending // from sendFirst; written before queue
	firstBytes int
	queue      []pending // from send
	bytes      int
	writing    bool
	sealed     bool          // senders are refused; what is queued is still written
	err        error         // the first failure; nothing is written after it
	changed    chan struct{} // closed and replaced whenever the fields above change
	failed     chan struct{} // closed at the first failure
	done       chan struct{} // closed when the writing goroutine has finished
}

// pending is a line waiting to be written, with what it takes to make it
// again: a value registered with the redactor after the line was encoded is
// removed from it before it is written (review, 28 Nov).
type pending struct {
	line []byte
	// size is what the line holds in memory while it waits: the line and
	// the message it is made again from. The queue's byte bound counts it.
	size int
	gen  uint64 // the redactor's generation the line was encoded at
	m    protocol.Message
	fill func([]byte) ([]byte, error)
	// refused, when not nil, is called when the line made again cannot be
	// sent, for a message that must arrive as it was made (intactLine). It
	// returns the message to write instead, made like any other line, or
	// nil to write nothing. Without it, such a line fails the output.
	refused func(error) *protocol.Message
	// withheld, when not nil, says the line must not be written now: it is
	// then replaced as refused says (errWithheld).
	withheld func() bool
	// epoch, with withheld, says whether what withheld reads, or the
	// redactor, moved while the writer looked: it must not repeat a value.
	epoch func() uint64
	// taken, when not nil, is called when the writer takes the line, before
	// it looks at the next one.
	taken func()
}

// errWithheld is the refusal of a line withheld at the moment it would be
// written.
var errWithheld = errors.New("the message is withheld while a secret is being asked for")

// realAfterFunc is time.AfterFunc in the form output takes it.
func realAfterFunc(d time.Duration, f func()) (stop func() bool) { return time.AfterFunc(d, f).Stop }

func newOutput(w io.Writer, timeout time.Duration, limits outputLimits, afterFunc func(time.Duration, func()) (stop func() bool)) *output {
	o := &output{redact: &redactor{}, w: w, timeout: timeout, afterFunc: afterFunc, limits: limits,
		changed: make(chan struct{}), failed: make(chan struct{}), done: make(chan struct{})}
	go o.write()
	return o
}

// encode returns m as its line on the wire. The protocol's encoder does the
// work, so there is one definition of a valid line.
//
// Every line the engine writes is made here, so this is where the
// connection's secrets are removed: the strings of m's params, result and
// error are redacted before m is encoded. fill, when not nil, then edits the
// encoded line; it is how prompt.showOnce puts back the values it shows,
// which are the only secrets that may reach the wire and only in that
// prompt.
//
// The line records the redactor's generation it was made at, so the writer
// can tell whether a value was registered since (see write).
func (o *output) encode(m protocol.Message, fill func([]byte) ([]byte, error)) ([]byte, error) {
	p, err := o.prepare(m, fill, nil)
	return p.line, err
}

// prepare encodes m into a pending line.
func (o *output) prepare(m protocol.Message, fill func([]byte) ([]byte, error), refused func(error) *protocol.Message) (pending, error) {
	gen := o.redact.generation()
	line, err := o.encodeLine(m, fill)
	size := len(line) + len(m.Params) + len(m.Result)
	if m.Error != nil {
		size += len(m.Error.Message)
		if m.Error.Data != nil {
			size += len(m.Error.Data.Reason) + len(m.Error.Data.NextAction) + len(m.Error.Data.Field)
		}
	}
	return pending{line: line, size: size, gen: gen, m: m, fill: fill, refused: refused}, err
}

func (o *output) encodeLine(m protocol.Message, fill func([]byte) ([]byte, error)) ([]byte, error) {
	var line bytes.Buffer
	if err := protocol.NewEncoder(&line).Encode(o.redact.message(m)); err != nil {
		return nil, &unsendable{err}
	}
	if fill == nil {
		return line.Bytes(), nil
	}
	filled, err := fill(line.Bytes())
	if err != nil {
		return nil, &unsendable{err}
	}
	if len(filled) > protocol.MaxMessageBytes+1 {
		return nil, &unsendable{fmt.Errorf("message of %d bytes exceeds the %d byte limit", len(filled)-1, protocol.MaxMessageBytes)}
	}
	return filled, nil
}

// errRedactedLine is the failure of a message that must reach the front end
// as it was made, when the connection's redactor would change it.
var errRedactedLine = errors.New("the message holds a value this connection keeps secret, and would arrive with it replaced")

// intactLine is a fill for encode that refuses, with errRedactedLine, a line
// the redactor changed: it compares the line with m encoded as it is. It is
// for the messages a person approves or a front end saves, which must not
// arrive with "[REDACTED]" in them. It checks the line that is sent, so a
// value registered while m was being made is caught too.
func intactLine(m protocol.Message) func([]byte) ([]byte, error) {
	return func(line []byte) ([]byte, error) {
		var plain bytes.Buffer
		if err := protocol.NewEncoder(&plain).Encode(m); err != nil {
			return nil, err
		}
		if !bytes.Equal(plain.Bytes(), line) {
			return nil, errRedactedLine
		}
		return line, nil
	}
}

// notifyLocked wakes everyone who waits for the state to change.
func (o *output) notifyLocked() {
	close(o.changed)
	o.changed = make(chan struct{})
}

// send queues m. It waits while the queue is full, and returns an *unsendable
// error when m cannot go on the wire, ErrConnectionClosed once the output is
// sealed, and the output's failure once it has failed.
//
// committed, when not nil, is called at the moment m takes its place in the
// queue, before the line can be written and so before the front end can react
// to it. It is called with the output locked and must not send.
func (o *output) send(m protocol.Message, committed func()) error {
	return o.sendFilled(m, committed, nil)
}

// sendFilled is send with a fill for encode.
func (o *output) sendFilled(m protocol.Message, committed func(), fill func([]byte) ([]byte, error)) error {
	return o.sendRefusable(m, committed, fill, nil)
}

// sendRefusable is sendFilled with what to write instead when the line,
// made again before it is written, is refused by its fill (pending.refused).
func (o *output) sendRefusable(m protocol.Message, committed func(), fill func([]byte) ([]byte, error), refused func(error) *protocol.Message) error {
	return o.sendWithheld(m, committed, fill, refused, nil, nil)
}

// sendTaken is send with a call when the writer takes the line
// (pending.taken). When the line is not queued, taken is called at once.
func (o *output) sendTaken(m protocol.Message, taken func()) error {
	p, err := o.prepare(m, nil, nil)
	if err != nil {
		if taken != nil {
			taken()
		}
		return err
	}
	p.taken = taken
	if err := o.enqueue(p, nil); err != nil {
		if taken != nil {
			taken()
		}
		return err
	}
	return nil
}

// sendWithheld is sendRefusable with a test the writer makes just before it
// writes the line (pending.withheld).
func (o *output) sendWithheld(m protocol.Message, committed func(), fill func([]byte) ([]byte, error), refused func(error) *protocol.Message, withheld func() bool, epoch func() uint64) error {
	p, err := o.prepare(m, fill, refused)
	p.withheld, p.epoch = withheld, epoch
	if err != nil {
		return err
	}
	return o.enqueue(p, committed)
}

// enqueue puts p in the queue; see send.
func (o *output) enqueue(p pending, committed func()) error {
	o.mu.Lock()
	defer o.mu.Unlock()
	for {
		switch {
		case o.err != nil:
			return o.err
		case o.sealed:
			return ErrConnectionClosed
		}
		// A line always fits into an empty queue, whatever its size.
		if len(o.queue) == 0 || (len(o.queue) < o.limits.messages && o.bytes+p.size <= o.limits.bytes) {
			break
		}
		changed := o.changed
		o.mu.Unlock()
		<-changed
		o.mu.Lock()
	}
	o.queue = append(o.queue, p)
	o.bytes += p.size
	if committed != nil {
		committed()
	}
	o.notifyLocked()
	return nil
}

// sendFirst queues m ahead of everything send has queued, and never waits. It
// returns an *unsendable error when m cannot go on the wire,
// ErrConnectionClosed once the output is sealed, and the output's failure
// once it has failed. Running out of room is such a failure, and sendFirst is
// what declares it.
func (o *output) sendFirst(m protocol.Message) error {
	p, err := o.prepare(m, nil, nil)
	if err != nil {
		return err
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	switch {
	case o.err != nil:
		return o.err
	case o.sealed:
		return ErrConnectionClosed
	}
	if len(o.first) >= o.limits.answers || o.firstBytes+p.size > o.limits.answerBytes {
		o.failLocked(fmt.Errorf("%w and keeps sending: %d answers to its messages are waiting to be read", ErrOutputStalled, len(o.first)))
		return o.err
	}
	o.first = append(o.first, p)
	o.firstBytes += p.size
	o.notifyLocked()
	return nil
}

// nextLocked takes the line to write next: the reader's answers before the rest.
func (o *output) nextLocked() pending {
	if len(o.first) != 0 {
		p := o.first[0]
		o.first[0] = pending{}
		o.first = o.first[1:]
		o.firstBytes -= p.size
		return p
	}
	p := o.queue[0]
	o.queue[0] = pending{}
	o.queue = o.queue[1:]
	o.bytes -= p.size
	return p
}

// current returns the line to write for p: as it was encoded, or, when a
// value was registered with the redactor since, made again, so that the
// value is removed from it too. A line that must arrive as it was made and
// would now change is replaced as p.refused says; nil means nothing is
// written.
func (o *output) current(p pending) ([]byte, error) {
	if p.taken != nil {
		defer p.taken()
	}
	line, gen := p.line, p.gen
	for try := 0; ; try++ {
		if try == 8 {
			return nil, errors.New("values keep being registered while a queued message is made again")
		}
		// Withheld, it is replaced; the replacement is made below, like
		// any line, and is never withheld itself.
		if p.withheld != nil && p.refused != nil && p.withheld() {
			instead := p.refused(errWithheld)
			if instead == nil {
				return nil, nil
			}
			p = pending{m: *instead}
			gen = o.redact.generation() - 1
		}
		if gen == o.redact.generation() {
			// The last check (Sol rounds 10 to 13): between two reads of the
			// epoch, which every change of the count and every registration
			// moves, the line is not withheld and no value was registered
			// since it was made. Anything that moves in between sends the
			// line round again.
			if p.withheld != nil {
				before := p.epoch()
				if p.withheld() || gen != o.redact.generation() || p.epoch() != before {
					continue
				}
			}
			return line, nil
		}
		// Made again, so the line written reflects every registration that
		// finished before the last check (Sol round 3).
		gen = o.redact.generation()
		var err error
		if line, err = o.encodeLine(p.m, p.fill); err != nil {
			if p.refused == nil {
				return nil, fmt.Errorf("a message queued before a secret was registered cannot be made again without it: %w", err)
			}
			instead := p.refused(err)
			if instead == nil {
				return nil, nil
			}
			p = pending{m: *instead}
			gen = o.redact.generation() - 1
		}
	}
}

// write is the writing goroutine.
func (o *output) write() {
	defer close(o.done)
	for {
		o.mu.Lock()
		for len(o.first)+len(o.queue) == 0 && !o.sealed && o.err == nil {
			changed := o.changed
			o.mu.Unlock()
			<-changed
			o.mu.Lock()
		}
		if o.err != nil || len(o.first)+len(o.queue) == 0 {
			o.mu.Unlock()
			return
		}
		p := o.nextLocked()
		o.writing = true
		o.notifyLocked()
		o.mu.Unlock()

		// A value registered after the line was encoded is still removed
		// from it, up to this point; registration and this Write are not
		// one step, so a value registered while the Write runs is not.
		line, err := o.current(p)
		if err != nil {
			o.fail(err)
		}
		if o.failure() != nil || o.redact.closed.Load() {
			// Failed meanwhile, or a value could not be registered: nothing
			// more is written.
			line = nil
		}
		if line == nil {
			o.mu.Lock()
			o.writing = false
			o.notifyLocked()
			o.mu.Unlock()
			continue
		}

		// The Write cannot be interrupted, so it is not waited for: when it
		// takes too long the output fails and this goroutine is left behind
		// until the Write returns.
		stop := o.afterFunc(o.timeout, func() {
			o.fail(fmt.Errorf("%w: a message was not taken for %s", ErrOutputStalled, o.timeout))
		})
		n, err := o.w.Write(line)
		stop()
		if err == nil && n < len(line) {
			err = io.ErrShortWrite
		}
		if err != nil {
			// A partly written line cannot be completed or taken back.
			o.fail(err)
		}
		o.mu.Lock()
		o.writing = false
		o.notifyLocked()
		o.mu.Unlock()
	}
}

// fail records the first failure, drops what is queued and wakes everyone.
func (o *output) fail(err error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.failLocked(err)
}

func (o *output) failLocked(err error) {
	if o.err != nil {
		return
	}
	o.err = err
	o.first, o.firstBytes = nil, 0
	o.queue, o.bytes = nil, 0
	close(o.failed)
	o.notifyLocked()
}

// flush waits until everything queued so far is written, or the output has
// failed.
func (o *output) flush() error {
	o.mu.Lock()
	defer o.mu.Unlock()
	for o.err == nil && (len(o.first)+len(o.queue) != 0 || o.writing) {
		changed := o.changed
		o.mu.Unlock()
		<-changed
		o.mu.Lock()
	}
	return o.err
}

// finish ends the output. In one step it refuses every further sender, of
// either kind, and queues last, when there is one, behind everything that is
// already waiting; so last is the final line whatever else is still running. It then waits for the queue
// to be written, for at most limit, and returns the output's failure if there
// is one. A queue that is not written in time is such a failure.
func (o *output) finish(last *protocol.Message, limit time.Duration) error {
	var p pending
	if last != nil {
		var err error
		if p, err = o.prepare(*last, nil, nil); err != nil {
			o.fail(err)
		}
	}
	o.mu.Lock()
	o.sealed = true
	if p.line != nil && o.err == nil {
		o.queue = append(o.queue, p)
		o.bytes += p.size
	}
	o.notifyLocked()
	o.mu.Unlock()

	timer := time.NewTimer(limit)
	defer timer.Stop()
	select {
	case <-o.done:
	case <-o.failed:
	case <-timer.C:
		o.fail(fmt.Errorf("%w: what was left to send was not taken for %s", ErrOutputStalled, limit))
	}
	return o.failure()
}

// dead reports whether nothing more can be sent.
func (o *output) dead() bool {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.sealed || o.err != nil
}

func (o *output) failure() error {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.err
}
