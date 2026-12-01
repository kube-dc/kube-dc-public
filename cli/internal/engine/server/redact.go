package server

import (
	"bytes"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"sync"
	"sync/atomic"

	bootlog "github.com/shalb/kube-dc/cli/internal/bootstrap/log"
	"github.com/shalb/kube-dc/cli/internal/engine/protocol"
)

// RedactedMarker replaces a secret wherever the engine finds one in what it
// sends. It is the marker the installer's own log redaction writes.
const RedactedMarker = bootlog.RedactedMarker

// MinRedactedBytes is the shortest value the engine looks for in its own
// output. A shorter value is too common to tell apart from other text:
// replacing it would rewrite unrelated words and could break a message. The
// rule that no code puts a secret into what the engine sends holds whatever
// the length; this is the second line of defence.
const MinRedactedBytes = 8

// redactor removes the secrets of one connection from everything the engine
// sends on it and from its diagnostics: the values a person gave in
// prompt.secret and the values the engine showed in prompt.showOnce.
//
// It holds no value in plain text. For each value it keeps the length, a
// rolling hash and an HMAC-SHA256, both keyed by random material of this
// connection, so that
// forgetting a show-once value, as the protocol promises once the person has
// saved it, does not end its redaction. A window of text with the same length
// and rolling hash is a candidate; only one whose HMAC matches is replaced.
type redactor struct {
	mu   sync.RWMutex
	key  []byte
	base uint64
	lens map[int]*digests // by the value's length in bytes
	// forms counts the registered forms of values, every length together.
	forms int
	// outsideLens and outsideForms are what the values registered from
	// outside a prompt (Frontend.Redact) use of the bound: their distinct
	// lengths, and their forms.
	outsideLens  map[int]bool
	outsideForms int
	// gen goes up whenever a value is registered: a line encoded at an
	// older generation is made again before it is written.
	gen atomic.Uint64
	// closed is set, in the same step as the refusal, when values that the
	// connection must keep out of everything do not fit: from then on the
	// writer writes nothing (Sol round 4).
	closed atomic.Bool
}

// generation is the number of registrations that changed the redactor.
func (r *redactor) generation() uint64 { return r.gen.Load() }

type digests struct {
	pow   uint64              // base^(length-1), to roll the hash
	macs  map[uint64][][]byte // by rolling hash
	count int
}

// MaxRedactedLengths and MaxRedactedForms bound what one connection's
// redactor holds: the distinct lengths of its values, which is what each
// message's redaction costs, and the values themselves, each counted in every
// form it is looked for in (as given, JSON-escaped with and without the
// escaping of <, > and &). A person's secrets and the values a run shows once
// are a few; the bound is for a front end that feeds the redactor on purpose,
// for example with settings files full of credentials.
const (
	MaxRedactedLengths = 64
	MaxRedactedForms   = 1024
)

// ReservedRedactedLengths and ReservedRedactedForms of the bound are kept for
// the values a person gives with prompt.secret and the engine shows with
// prompt.showOnce: values registered from elsewhere (Frontend.Redact, a
// refused settings file's credentials) cannot use them, so they never stop
// a run from asking for a token or showing unseal shares.
const (
	ReservedRedactedLengths = 16
	ReservedRedactedForms   = 256
)

// ErrTooManySecrets is the failure to register a value with a redactor that
// already holds as much as it may. Nothing of the values passed is
// registered then, and the engine must not send them: a session that cannot
// register a secret does not use it.
var ErrTooManySecrets = errors.New("this connection already keeps as many secret values out of what it sends as it can")

// add registers values, each also trimmed of surrounding white space, and
// the JSON-escaped forms of both when they differ, so that a copy inside a
// JSON document carried in a string, such as command output in a log line,
// is found too. A value shorter than MinRedactedBytes is not registered.
// Either every form of every value is registered, or, past the bounds above,
// none is and the error is ErrTooManySecrets.
func (r *redactor) add(values ...string) error { return r.register(false, false, values...) }

// addOutside is add for values from outside a prompt: together they may use
// only the part of the bound not reserved for prompts, whatever prompts use.
// Values that do not fit close the redactor.
func (r *redactor) addOutside(values ...string) error { return r.register(true, true, values...) }

// addOrClose is add that closes the redactor when the values do not fit: for
// a value the session may already hold elsewhere, such as a person's secret.
func (r *redactor) addOrClose(values ...string) error { return r.register(false, true, values...) }

func (r *redactor) register(outside, closeWhenFull bool, values ...string) error {
	var forms []string
	for _, v := range values {
		for _, w := range []string{v, strings.TrimSpace(v)} {
			if len(w) < MinRedactedBytes {
				continue
			}
			forms = append(forms, w)
			// Go's encoder escapes <, > and &; other encoders, such as
			// jq's, do not. Both forms are looked for.
			for _, html := range []bool{true, false} {
				var b bytes.Buffer
				enc := json.NewEncoder(&b)
				enc.SetEscapeHTML(html)
				if enc.Encode(w) == nil {
					quoted := bytes.TrimSuffix(b.Bytes(), []byte("\n"))
					if escaped := string(quoted[1 : len(quoted)-1]); escaped != w {
						forms = append(forms, escaped)
					}
				}
			}
		}
	}
	slices.Sort(forms)
	forms = slices.Compact(forms)
	if len(forms) == 0 {
		return nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.init()
	var fresh []string
	for _, f := range forms {
		if !r.holdsLocked(f) {
			fresh = append(fresh, f)
		}
	}
	// A value held already costs nothing, from whichever side.
	if len(fresh) == 0 {
		return nil
	}
	lengths, outsideLens := len(r.lens), len(r.outsideLens)
	seen, seenOutside := map[int]bool{}, map[int]bool{}
	for _, f := range fresh {
		if r.lens[len(f)] == nil && !seen[len(f)] {
			seen[len(f)] = true
			lengths++
		}
		if outside && !r.outsideLens[len(f)] && !seenOutside[len(f)] {
			seenOutside[len(f)] = true
			outsideLens++
		}
	}
	if lengths > MaxRedactedLengths || r.forms+len(fresh) > MaxRedactedForms ||
		outside && (outsideLens > MaxRedactedLengths-ReservedRedactedLengths || r.outsideForms+len(fresh) > MaxRedactedForms-ReservedRedactedForms) {
		if closeWhenFull {
			r.closed.Store(true)
		}
		return ErrTooManySecrets
	}
	for _, f := range fresh {
		r.addLocked(f)
		if outside {
			r.outsideLens[len(f)] = true
			r.outsideForms++
		}
	}
	r.gen.Add(1)
	return nil
}

// init makes the connection's key and the redactor's tables. It is called
// with r.mu held.
func (r *redactor) init() {
	if r.lens != nil {
		return
	}
	var seed [40]byte
	if _, err := rand.Read(seed[:]); err != nil {
		// crypto/rand does not fail on the systems the engine runs on; a
		// fixed key still redacts, it only makes the digests predictable.
		copy(seed[:], "kube-dc engine redaction without entropy")
	}
	r.key = append([]byte(nil), seed[:32]...)
	r.base = binary.LittleEndian.Uint64(seed[32:]) | 1
	r.lens = map[int]*digests{}
	r.outsideLens = map[int]bool{}
}

// holdsLocked reports whether v is registered. It is called with r.mu held.
func (r *redactor) holdsLocked(v string) bool {
	d := r.lens[len(v)]
	if d == nil {
		return false
	}
	mac := r.mac(v)
	for _, m := range d.macs[r.roll(v)] {
		if hmac.Equal(m, mac) {
			return true
		}
	}
	return false
}

// addLocked registers one form of a value. It is called with r.mu held.
func (r *redactor) addLocked(v string) {
	if r.holdsLocked(v) {
		return
	}
	d := r.lens[len(v)]
	if d == nil {
		d = &digests{pow: 1, macs: map[uint64][][]byte{}}
		for range len(v) - 1 {
			d.pow *= r.base
		}
		r.lens[len(v)] = d
	}
	h := r.roll(v)
	d.macs[h] = append(d.macs[h], r.mac(v))
	d.count++
	r.forms++
}

func (r *redactor) roll(s string) uint64 {
	var h uint64
	for i := 0; i < len(s); i++ {
		h = h*r.base + uint64(s[i])
	}
	return h
}

func (r *redactor) mac(s string) []byte {
	m := hmac.New(sha256.New, r.key)
	m.Write([]byte(s))
	return m.Sum(nil)
}

// active reports whether any value is registered.
func (r *redactor) active() bool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return len(r.lens) != 0
}

// text returns s with every registered value replaced by RedactedMarker.
func (r *redactor) text(s string) string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	if len(r.lens) == 0 {
		return s
	}
	// ends[i] is the end of the longest match that starts at i, or 0. One
	// entry per byte, whatever the number of matches: text of the same byte
	// repeated, against values of many lengths of it, matches at nearly
	// every position for every length (review, 28 Nov).
	var ends []int32
	// Confirming a candidate costs an HMAC over its length. Text that
	// matches at nearly every position, a long run of one byte against a
	// long value of it, would cost the product of the two; past this budget
	// a candidate is taken as a match without confirming it. That can only
	// replace more: the rolling hash is keyed by the connection's random
	// base, so text cannot be made to collide with it on purpose (review,
	// 28 Nov).
	budget := 8*len(s) + 1<<16
	for n, d := range r.lens {
		if n > len(s) {
			continue
		}
		h := r.roll(s[:n])
		for i := 0; ; i++ {
			if macs, ok := d.macs[h]; ok {
				matched := budget <= 0
				if !matched {
					budget -= n
					mac := r.mac(s[i : i+n])
					for _, m := range macs {
						if hmac.Equal(m, mac) {
							matched = true
							break
						}
					}
				}
				if matched {
					if ends == nil {
						ends = make([]int32, len(s))
					}
					ends[i] = max(ends[i], int32(i+n))
				}
			}
			if i+n >= len(s) {
				break
			}
			h = (h-uint64(s[i])*d.pow)*r.base + uint64(s[i+n])
		}
	}
	if ends == nil {
		return s
	}
	var b strings.Builder
	at := 0
	for i, e := range ends {
		end := int(e)
		switch {
		case end == 0 || end <= at:
			// No match starts here, or it is inside a value already
			// replaced.
		case i < at:
			// Overlaps one: the marker covers both.
			at = end
		default:
			b.WriteString(s[at:i])
			b.WriteString(RedactedMarker)
			at = end
		}
	}
	b.WriteString(s[at:])
	return b.String()
}

// message returns m with every registered value removed from the strings of
// its params, result and error. Member names, the id and the envelope are
// left as they are, so the message keeps its shape.
func (r *redactor) message(m protocol.Message) protocol.Message {
	if !r.active() {
		return m
	}
	m.Params = r.json(m.Params)
	m.Result = r.json(m.Result)
	if m.Error != nil {
		e := *m.Error
		e.Message = r.text(e.Message)
		if e.Data != nil {
			d := *e.Data
			d.Reason, d.NextAction, d.Field = r.text(d.Reason), r.text(d.NextAction), r.text(d.Field)
			e.Data = &d
		}
		m.Error = &e
	}
	return m
}

// json rewrites the string values of a JSON text: each one that holds a
// registered value is decoded, redacted and encoded again. Object member
// names are not touched. A text that is not valid JSON is returned as it is:
// the encoder refuses it anyway.
func (r *redactor) json(raw json.RawMessage) json.RawMessage {
	if len(raw) == 0 || !json.Valid(raw) {
		return raw
	}
	var out bytes.Buffer
	changed := false
	for i := 0; i < len(raw); {
		if raw[i] != '"' {
			out.WriteByte(raw[i])
			i++
			continue
		}
		end := i + 1
		for end < len(raw) && raw[end] != '"' {
			if raw[end] == '\\' {
				end++
			}
			end++
		}
		token := raw[i : end+1]
		next := end + 1
		for next < len(raw) && (raw[next] == ' ' || raw[next] == '\t' || raw[next] == '\n' || raw[next] == '\r') {
			next++
		}
		if next < len(raw) && raw[next] == ':' {
			out.Write(token) // a member name
			i = end + 1
			continue
		}
		var s string
		if err := json.Unmarshal(token, &s); err == nil {
			if red := r.text(s); red != s {
				if enc, err := json.Marshal(red); err == nil {
					out.Write(enc)
					changed = true
					i = end + 1
					continue
				}
			}
		}
		out.Write(token)
		i = end + 1
	}
	if !changed {
		return raw
	}
	return out.Bytes()
}
