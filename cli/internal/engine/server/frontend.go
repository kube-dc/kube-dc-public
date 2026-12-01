package server

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strconv"

	"github.com/shalb/kube-dc/cli/internal/engine/protocol"
)

var _ Frontend = (*conn)(nil)

// Client implements Frontend.
func (c *conn) Client() protocol.ClientInfo {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.client
}

// countSecret changes the count of secrets being asked for by d, 1 or -1,
// and moves the epoch beside it, in one atomic step.
func (c *conn) countSecret(d int) {
	if d > 0 {
		c.secrets.Add(1<<32 + 1)
	} else {
		c.secrets.Add(1<<32 - 1)
	}
}

// secretsWaiting reports whether a secret is being asked for.
func (c *conn) secretsWaiting() bool { return uint32(c.secrets.Load()) != 0 }

// secretEpochNow moves whenever the count of secrets being asked for
// changes or a value is registered: both only go up, so their sum does.
func (c *conn) secretEpochNow() uint64 { return c.secrets.Load()>>32 + c.out.redact.generation() }

// ClientProtocol implements Frontend.
func (c *conn) ClientProtocol() protocol.Version {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.clientProtocol
}

// ready reports an error until engine.initialize has succeeded: before that
// the front end expects nothing but the answer to it.
func (c *conn) ready() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.session == nil {
		return errors.New("engine: the front end cannot be reached before " + protocol.MethodInitialize + " has succeeded")
	}
	return nil
}

// notify sends a notification without a sequence number: engine.hello.
func (c *conn) notify(method string, params any) error {
	wire, err := outgoing(params)
	if err != nil {
		return err
	}
	m, err := protocol.NewNotification(method, wire)
	if err != nil {
		return err
	}
	return c.post(m)
}

// post queues one of the engine's own messages: hello, an event or a prompt.
// It returns ErrConnectionClosed when the connection has ended or its output
// has failed, and another error when the message itself cannot be sent.
func (c *conn) post(m protocol.Message) error { return c.postFilled(m, nil) }

// postFilled is post with a fill for output.encode.
func (c *conn) postFilled(m protocol.Message, fill func([]byte) ([]byte, error)) error {
	return c.postRefusable(m, fill, nil)
}

// postRefusable is postFilled with what the writer does when the line, made
// again before it is written, is refused (pending.refused).
func (c *conn) postRefusable(m protocol.Message, fill func([]byte) ([]byte, error), refused func(error) *protocol.Message) error {
	err := c.out.sendRefusable(m, nil, fill, refused)
	var unfit *unsendable
	if err == nil || errors.As(err, &unfit) {
		return err
	}
	return ErrConnectionClosed
}

// Emit implements Frontend.
func (c *conn) Emit(event any) error {
	v := reflect.ValueOf(event)
	var caller *protocol.EventHeader // the caller's own header, for a pointer
	if v.IsValid() && v.Kind() == reflect.Pointer {
		v = v.Elem() // the zero Value for a nil pointer
		if v.IsValid() {
			if h := v.FieldByName("EventHeader"); h.IsValid() && h.CanAddr() {
				caller, _ = h.Addr().Interface().(*protocol.EventHeader)
			}
		}
	}
	if !v.IsValid() {
		return errors.New("engine: no event to emit")
	}
	name, ok := eventNames[v.Type()]
	if !ok {
		return fmt.Errorf("engine: %s is not an event of the protocol", v.Type())
	}
	if err := c.ready(); err != nil {
		return err
	}
	wire, err := wireCopy(v, true, name)
	if err != nil {
		return fmt.Errorf("engine: %w", err)
	}
	// The header is stamped in a copy that is certainly addressable.
	stamped := reflect.New(wire.Type()).Elem()
	stamped.Set(wire)
	header := stamped.FieldByName("EventHeader").Addr().Interface().(*protocol.EventHeader)

	c.events.Lock()
	defer c.events.Unlock()
	header.Seq = c.seq + 1
	header.At = c.srv.now().UTC()
	m, err := protocol.NewNotification(name, stamped.Interface())
	if err != nil {
		return err
	}
	if err := c.post(m); err != nil {
		return err
	}
	// A number is used only once its event has its place in the output, so
	// the sequence a front end sees has no gaps.
	c.seq++
	if caller != nil {
		// A caller that passed a pointer learns the number and time its
		// event was sent with, for example for RunStatus.LastSeq.
		caller.Seq, caller.At = header.Seq, header.At
	}
	return nil
}

// PromptHostKey implements Frontend.
//
// The prompt is sent only as it was made: when the connection would redact
// any of it, it is not sent and the error is the refusal ConfirmPlan and
// HostKeyTrusted give (CodeBlocked, reason "redacted-content").
func (c *conn) PromptHostKey(ctx context.Context, p protocol.HostKeyPromptParams) (protocol.HostKeyPromptResult, error) {
	return ask[protocol.HostKeyPromptResult](ctx, c, protocol.PromptHostKey, p, nil, true)
}

// PromptConfirm implements Frontend. Like PromptHostKey, it is sent only as
// it was made.
func (c *conn) PromptConfirm(ctx context.Context, p protocol.ConfirmPromptParams) (protocol.ConfirmPromptResult, error) {
	return ask[protocol.ConfirmPromptResult](ctx, c, protocol.PromptConfirm, p, nil, true)
}

// PromptSecret implements Frontend. The secret is registered with the
// connection's redactor before it is returned, so nothing the engine sends on
// this connection afterwards, and none of its diagnostics, can carry it.
func (c *conn) PromptSecret(ctx context.Context, p protocol.SecretPromptParams) (protocol.SecretPromptResult, error) {
	r, err := ask[protocol.SecretPromptResult](ctx, c, protocol.PromptSecret, p, nil, false)
	if err != nil {
		return protocol.SecretPromptResult{}, err
	}
	if !r.Provided {
		// A value sent with a refusal is not the person's secret to give.
		return protocol.SecretPromptResult{}, nil
	}
	// deliver registered it already; a value it could not register never
	// gets here.
	if err := c.out.redact.add(r.Value); err != nil {
		return protocol.SecretPromptResult{}, tooManySecrets()
	}
	return r, nil
}

// tooManySecrets is the error of work that needed a value registered with a
// redactor that holds as much as it may (ErrTooManySecrets).
func tooManySecrets() *protocol.Error {
	return &protocol.Error{Code: protocol.CodeBlocked,
		Message: "this connection already keeps as many secret values out of what it sends as it can, so it cannot take another one; nothing was done with it",
		Data: &protocol.ErrorData{Reason: "too-many-secrets",
			NextAction: "Continue on a new connection."}}
}

// Redact implements Frontend. Each value is registered as it is and trimmed,
// as an answer to prompt.secret is, within the part of the bound that is not
// reserved for prompts (ReservedRedactedLengths, ReservedRedactedForms).
//
// When the values do not fit, the connection fails: the session may hold the
// same text elsewhere, a draft's comment from an earlier file for one, and
// would echo it in a later answer. Nothing more is written on the
// connection, so nothing can carry a value that should have been registered.
func (c *conn) Redact(values ...string) error {
	err := c.out.redact.addOutside(values...)
	if err != nil {
		// Failed first, then logged: a diagnostic that waits must not let a
		// queued line through meanwhile.
		c.out.fail(fmt.Errorf("engine: %w", err))
		c.logf("the connection ends: values to keep out of what it sends do not fit in its redactor (%d lengths, %d forms, %d and %d of them kept for prompts)",
			MaxRedactedLengths, MaxRedactedForms, ReservedRedactedLengths, ReservedRedactedForms)
	}
	return err
}

// Redacts implements Frontend.
func (c *conn) Redacts(text string) bool {
	return c.out.redact.active() && c.out.redact.text(text) != text
}

// PromptShowOnce implements Frontend.
//
// It waits for the answer however ctx ends: the engine cannot show the
// values again, so the prompt is never withdrawn and the person's answer is always taken.
// Only the end of the connection stops it. A caller that is cancelled
// meanwhile acts on that once this returns.
//
// It fails without sending anything for a value shorter than
// MinRedactedBytes, and for a prompt whose values it cannot place.
//
// The values reach the wire in this prompt and in no other message. They are
// registered with the connection's redactor before the prompt is sent, so
// every other line, and the diagnostics, have them removed. The prompt itself
// is encoded with a random placeholder in place of each value, redacted like
// any other message, and only then are the placeholders replaced: a value can
// appear in its own item's value and in no other member, even of this prompt.
func (c *conn) PromptShowOnce(ctx context.Context, p protocol.ShowOncePromptParams) (protocol.ShowOncePromptResult, error) {
	items := make([]protocol.ShowOnceItem, len(p.Items))
	values := map[string]string{} // quoted placeholder to quoted value
	shown := make([]string, 0, len(p.Items))
	for i, it := range p.Items {
		// A value the redactor could not find elsewhere must not be shown:
		// the engine makes these values, so a short one is its own bug.
		if len(it.Value) < MinRedactedBytes {
			return protocol.ShowOncePromptResult{}, fmt.Errorf("engine: a value to show once is shorter than %d bytes, so it could not be kept out of everything else", MinRedactedBytes)
		}
		placeholder, err := newPlaceholder()
		if err != nil {
			return protocol.ShowOncePromptResult{}, errors.New("engine: no randomness to prepare the values that are shown once")
		}
		quotedP, _ := json.Marshal(placeholder)
		quotedV, err := json.Marshal(it.Value)
		if err != nil {
			return protocol.ShowOncePromptResult{}, errors.New("engine: a value to show once cannot be encoded")
		}
		values[string(quotedP)] = string(quotedV)
		items[i] = protocol.ShowOnceItem{Label: it.Label, Value: placeholder}
		shown = append(shown, it.Value)
	}
	// Every value is registered before the prompt is sent, or none is and
	// nothing is sent.
	if err := c.out.redact.add(shown...); err != nil {
		return protocol.ShowOncePromptResult{}, errors.New("engine: the values to show once cannot be kept out of everything else: " + err.Error())
	}
	p.Items = items
	// Each placeholder must still be there, once: a registered secret that
	// happened to occur in one would have been redacted, and the person
	// would be shown, and asked to save, the marker instead of the value.
	fill := func(line []byte) ([]byte, error) {
		for placeholder, value := range values {
			if bytes.Count(line, []byte(placeholder)) != 1 {
				return nil, errors.New("a value to show once could not be placed in its prompt")
			}
			line = bytes.Replace(line, []byte(placeholder), []byte(value), 1)
		}
		return line, nil
	}
	return ask[protocol.ShowOncePromptResult](context.WithoutCancel(ctx), c, protocol.PromptShowOnce, p, fill, false)
}

// newPlaceholder returns a random token that stands for a value shown once
// until the prompt has been redacted. Tests replace it.
var newPlaceholder = func() (string, error) {
	var nonce [16]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(nonce[:]), nil
}

// ask sends a prompt and decodes its answer. fill and whole are passed to
// prompt.
func ask[R any](ctx context.Context, c *conn, method string, params any, fill func([]byte) ([]byte, error), whole bool) (R, error) {
	var result R
	raw, err := c.prompt(ctx, method, params, fill, whole)
	if err != nil {
		return result, err
	}
	if err := decodeInto(raw, &result, "result"); err != nil {
		// Neither the answer nor what is wrong with it is logged or repeated:
		// an answer can carry a secret.
		c.logf("the answer to %s does not have the shape of its result and counts as a refusal", method)
		var none R
		return none, &protocol.Error{
			Code:    protocol.CodeRefused,
			Message: fmt.Sprintf("the front end's answer to %s could not be read, so nothing was approved", method),
			Data:    &protocol.ErrorData{Reason: "prompt-answer-invalid"},
		}
	}
	return result, nil
}

// prompt sends a request to the front end and waits for the response with the
// same id. The engine's ids are strings, "p1", "p2" and so on: they come from
// a counter of the connection's own and are matched only against prompts this
// connection sent, never against the front end's request ids.
//
// When ctx ends first while the connection lasts, the request or run that
// asked was cancelled: the prompt is withdrawn with prompt.withdrawn, unless
// its answer had already arrived, and the late answer is dropped.
// prompt.showOnce is never withdrawn: PromptShowOnce passes a context that
// is never cancelled, so only the end of the connection stops its wait.
//
// fill is passed to output.encode. whole, for a prompt that asks a person to
// approve what it shows, sends the prompt only as it was made: when the
// redactor would change any of it, nothing is sent and the error is
// redactedApproval. It is checked on the encoded line itself, so a value
// registered while the prompt was being made is caught too.
func (c *conn) prompt(ctx context.Context, method string, params any, fill func([]byte) ([]byte, error), whole bool) (json.RawMessage, error) {
	if err := c.ready(); err != nil {
		return nil, err
	}
	wire, err := outgoing(params)
	if err != nil {
		return nil, fmt.Errorf("engine: %s: %w", method, err)
	}

	c.mu.Lock()
	switch {
	case c.stopped:
		c.mu.Unlock()
		return nil, ErrConnectionClosed
	case !c.client.Prompts:
		c.mu.Unlock()
		return nil, &protocol.Error{
			Code:    protocol.CodeRefused,
			Message: fmt.Sprintf("%s needs a person's answer and this front end does not ask one", method),
			Data: &protocol.ErrorData{
				Reason:     "no-person-to-ask",
				NextAction: "Open the session in a front end that a person uses and answer there.",
			},
		}
	}
	if len(c.prompts) >= MaxPendingPrompts {
		c.mu.Unlock()
		return nil, &protocol.Error{
			Code:    protocol.CodeBusy,
			Message: fmt.Sprintf("%d prompts are waiting for an answer; %s is not asked until one of them is answered", MaxPendingPrompts, method),
			Data:    &protocol.ErrorData{Reason: "too-many-prompts"},
		}
	}
	c.promptN++
	id := "p" + strconv.FormatInt(c.promptN, 10)
	key := strconv.Quote(id)
	answer := make(chan protocol.Message, 1)
	c.prompts[key] = waiting{answer: answer, method: method}
	if method == protocol.PromptSecret {
		c.countSecret(1)
	}
	c.mu.Unlock()
	// forget stops waiting. It reports whether the prompt was still waiting,
	// which is false once its answer has been taken.
	forget := func() bool {
		c.mu.Lock()
		defer c.mu.Unlock()
		_, waiting := c.prompts[key]
		delete(c.prompts, key)
		return waiting
	}
	// release ends the count of a prompt.secret that forget took back: once
	// nothing more can arrive for it that the redactor does not know.
	release := func() {
		if method == protocol.PromptSecret {
			c.countSecret(-1)
		}
	}

	m, err := protocol.NewRequest(id, method, wire)
	if err == nil {
		var refused func(error) *protocol.Message
		if whole {
			fill = intactLine(m)
			// A value registered while the prompt waited to be written
			// would change it: it is not written, and the work that asked
			// gets the refusal it would have got before sending.
			refused = func(error) *protocol.Message {
				if forget() {
					release()
					answer <- protocol.NewError(json.RawMessage(key), redactedApproval())
				}
				return nil
			}
		}
		c.events.Lock()
		err = c.postRefusable(m, fill, refused)
		c.events.Unlock()
	}
	if err != nil {
		if forget() {
			release()
		}
		if errors.Is(err, ErrConnectionClosed) {
			return nil, err
		}
		if errors.Is(err, errRedactedLine) {
			return nil, redactedApproval()
		}
		return nil, fmt.Errorf("engine: %s could not be sent: %w", method, err)
	}

	select {
	case m := <-answer:
		if m.Error != nil {
			refused := *m.Error
			return nil, &refused
		}
		return m.Result, nil
	case <-c.gone:
		if forget() {
			release()
		}
		return nil, ErrConnectionClosed
	case <-ctx.Done():
		var waiting bool
		c.mu.Lock()
		_, waiting = c.prompts[key]
		delete(c.prompts, key)
		if waiting && method == protocol.PromptSecret {
			// In the same step as taking it back (Sol round 8): the person
			// may still send the value before they see the withdrawal, and
			// a late answer is registered, never used. Beyond
			// maxLateSecrets entries, the oldest makes room.
			if len(c.lateOrder) >= maxLateSecrets {
				delete(c.lateSecrets, c.lateOrder[0])
				c.lateOrder = c.lateOrder[1:]
			}
			c.lateSecrets[key] = true
			c.lateOrder = append(c.lateOrder, key)
		}
		c.mu.Unlock()
		select {
		case <-c.gone:
			if waiting {
				release()
			}
			return nil, ErrConnectionClosed
		default:
		}
		if c.ctx.Err() != nil {
			// The connection's own context: the connection is ending, for
			// example on a signal, and there is no one to withdraw it from.
			if waiting {
				release()
			}
			return nil, ErrConnectionClosed
		}
		if waiting {
			// The count ends when the writer takes the withdrawal, so an
			// answer sent whole and queued before it is still withheld
			// (Sol round 7).
			c.withdraw(id, release)
		}
		return nil, ctx.Err()
	}
}

// secretValueOf is the value member of an answer to prompt.secret, read
// leniently: any answer whose result is an object with a string "value",
// valid or not, provided or not, an error answer included when it carries
// one in its result. It is for registering the value, never for using it.
func secretValueOf(m protocol.Message) string {
	var members map[string]json.RawMessage
	if json.Unmarshal(m.Result, &members) != nil {
		return ""
	}
	var v string
	if json.Unmarshal(members["value"], &v) != nil {
		return ""
	}
	return v
}

// maxLateSecrets bounds the withdrawn prompt.secret prompts whose late answer
// the connection still registers.
const maxLateSecrets = 4 * MaxPendingPrompts

// withdraw tells the front end that the prompt with id is no longer waited
// for. It is a notification about the connection, like engine.hello, so it
// takes no sequence number; it is sent under the events lock all the same,
// so that it follows the prompt it withdraws.
//
// taken, when not nil, is called when the writer takes the withdrawal, or at
// once if it cannot be sent.
func (c *conn) withdraw(id string, taken func()) {
	m, err := protocol.NewNotification(protocol.EventPromptWithdrawn, protocol.PromptWithdrawnEvent{PromptID: id})
	if err != nil {
		if taken != nil {
			taken()
		}
		return
	}
	c.events.Lock()
	defer c.events.Unlock()
	if err := c.out.sendTaken(m, taken); err != nil {
		c.logf("prompt %s was not withdrawn: %v", id, err)
	}
}

// waiting is a prompt that waits for its answer.
type waiting struct {
	answer chan protocol.Message
	method string
}

// deliver hands a response from the front end to the prompt that waits for
// it. A response nothing waits for is dropped: the prompt was answered
// already, was given up when its request was cancelled, or never existed.
//
// The secret in an answer to prompt.secret is registered with the redactor
// here, on the reading goroutine, before the next line is read: nothing the
// engine answers to the front end's next messages can repeat it.
func (c *conn) deliver(m protocol.Message) {
	key := string(m.ID)
	c.mu.Lock()
	w, ok := c.prompts[key]
	delete(c.prompts, key)
	c.mu.Unlock()
	if !ok {
		c.mu.Lock()
		late := c.lateSecrets[key]
		delete(c.lateSecrets, key)
		if late {
			// Answers sent whole stay withheld while this one is being
			// registered (Sol round 9).
			c.countSecret(1)
		}
		c.mu.Unlock()
		if late {
			// A secret given after its prompt was withdrawn is not used,
			// but it is the person's secret: nothing the engine sends may
			// carry it.
			if v := secretValueOf(m); v != "" && c.out.redact.addOrClose(v) != nil {
				c.out.fail(fmt.Errorf("engine: %w", ErrTooManySecrets))
			}
			c.countSecret(-1)
		}
		c.logf("ignored a response with id %s: no prompt is waiting for it", c.clip(key))
		return
	}
	if w.method == protocol.PromptSecret && m.Error == nil {
		// A pasted value often carries a line break or spaces, which the
		// code that uses it trims: add registers the trimmed value too. A
		// value sent with a refusal, or in an answer that is not a valid
		// result, is registered as well, though never used: it is still
		// the person's text (Sol rounds 15 and 16).
		if v := secretValueOf(m); v != "" && c.out.redact.addOrClose(v) != nil {
			// A value that cannot be kept out of what the engine sends is
			// not taken: the prompt gets an error instead. And the
			// connection fails, as for a settings file's values that do not
			// fit: the session may hold the same text elsewhere, a comment
			// of an earlier file, and would echo it.
			m = protocol.NewError(m.ID, tooManySecrets())
			c.out.fail(fmt.Errorf("engine: %w", ErrTooManySecrets))
			c.logf("the connection ends: a secret the person gave does not fit in its redactor")
		}
	}
	if w.method == protocol.PromptSecret {
		// Only now that its value is registered.
		c.countSecret(-1)
	}
	w.answer <- m
}
