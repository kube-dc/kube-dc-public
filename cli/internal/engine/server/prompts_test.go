package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/shalb/kube-dc/cli/internal/engine/protocol"
)

// A session that breaks the rule and puts the person's secret and the values
// it shows once into everything it can still reach: a log line, a finding,
// another prompt's title, its own show-once title, a result and an error. The
// prompt that asks for an approval is not sent at all: a person never
// approves a "[REDACTED]" (DT2.10, the check on the encoded line). And
// a front end that repeats a shown value in a method name, which the engine
// mentions in its diagnostics. None of it reaches the wire or the
// diagnostics: only the show-once prompt's own items carry the values.
func TestSecretsReachOnlyTheirOwnPrompt(t *testing.T) {
	const typed = "typed-secret-\"<value>\"-0123456789"
	shown := []string{"shown-share-one-0123456789", "shown-share-two-é-ü-0123456789"}
	backend, mock := newMock()
	results := make(chan protocol.ShowOncePromptResult, 1)
	mock.runStart = func(ctx context.Context, _ protocol.RunStartParams) (protocol.RunStartResult, error) {
		r, err := mock.front.PromptSecret(ctx, protocol.SecretPromptParams{Purpose: "git-token", Label: "Git token"})
		if err != nil || r.Value != typed {
			return protocol.RunStartResult{}, fmt.Errorf("the secret did not arrive: %v", err)
		}
		saved, err := mock.front.PromptShowOnce(ctx, protocol.ShowOncePromptParams{Purpose: "openbao-unseal-shares",
			Title: "Shares, the first is " + shown[0], Items: []protocol.ShowOnceItem{{Label: "Share 1", Value: shown[0]}, {Label: "Share 2", Value: shown[1]}}})
		if err != nil {
			return protocol.RunStartResult{}, err
		}
		results <- saved
		header := protocol.EventHeader{RunID: "r-1"}
		_ = mock.front.Emit(protocol.LogLineEvent{EventHeader: header, Stream: protocol.StreamScript, Line: "token=" + typed + " share=" + shown[1]})
		_ = mock.front.Emit(protocol.CheckResultEvent{EventHeader: header, Source: protocol.MethodChecksRun,
			Finding: protocol.Finding{ID: "leak", Category: "host", Status: protocol.StatusPass, Detail: shown[0]}})
		var pe *protocol.Error
		if _, err := mock.front.PromptConfirm(ctx, protocol.ConfirmPromptParams{PlanHash: "sha256:plan", Title: "Install with " + typed}); !errors.As(err, &pe) ||
			pe.Code != protocol.CodeBlocked || pe.Data.Reason != "redacted-content" {
			return protocol.RunStartResult{}, fmt.Errorf("a prompt.confirm the redactor changes was not refused: %v", err)
		}
		return protocol.RunStartResult{RunID: "r-" + shown[0]}, nil
	}
	mock.runStatus = func(context.Context, protocol.RunRef) (protocol.RunStatus, error) {
		return protocol.RunStatus{}, &protocol.Error{Code: protocol.CodeNotFound, Message: "no run " + typed,
			Data: &protocol.ErrorData{Reason: "unknown-run", NextAction: "not " + shown[1]}}
	}
	c := connect(t, backend)
	c.open(true)
	c.call(1, protocol.MethodRunStart, protocol.RunStartParams{PlanHash: "sha256:plan"})
	secret := c.next()
	answer, _ := json.Marshal(protocol.SecretPromptResult{Provided: true, Value: typed})
	c.write(`{"jsonrpc":"2.0","id":` + string(secret.ID) + `,"result":` + string(answer) + `}`)
	showOnce := c.next()
	if showOnce.Method != protocol.PromptShowOnce {
		t.Fatalf("want the show-once prompt, got %+v", showOnce)
	}
	var p protocol.ShowOncePromptParams
	if err := json.Unmarshal(showOnce.Params, &p); err != nil {
		t.Fatal(err)
	}
	if len(p.Items) != 2 || p.Items[0].Value != shown[0] || p.Items[1].Value != shown[1] {
		t.Fatalf("the prompt does not carry the values it shows: %+v", p.Items)
	}
	if p.Title != "Shares, the first is "+RedactedMarker {
		t.Errorf("a value outside its own item: %q", p.Title)
	}
	// A notification naming a value the engine shows is ignored, with a
	// diagnostic that names the method.
	c.write(`{"jsonrpc":"2.0","method":"` + shown[0] + `"}`)
	// So is one naming the typed secret, whose quotes the diagnostic escapes.
	quotedTyped, _ := json.Marshal(typed)
	c.write(`{"jsonrpc":"2.0","method":` + string(quotedTyped) + `}`)
	c.write(`{"jsonrpc":"2.0","id":` + string(showOnce.ID) + `,"result":{"saved":true}}`)
	if r := wait(t, results, "the show-once answer"); !r.Saved {
		t.Fatal("the answer was not delivered")
	}
	rest := []string{c.line(), c.line(), c.line()} // log.line, check.result, the answer to run.start
	c.call(2, protocol.MethodRunStatus, protocol.RunRef{RunID: "r-1"})
	rest = append(rest, c.line())
	for _, line := range rest {
		for _, v := range append([]string{typed}, shown...) {
			quoted, _ := json.Marshal(v)
			if strings.Contains(line, v) || strings.Contains(line, string(quoted[1:len(quoted)-1])) {
				t.Errorf("a secret on the wire: %s", line)
			}
		}
		if !strings.Contains(line, RedactedMarker) {
			t.Errorf("nothing was redacted in %s", line)
		}
	}
	// Every member keeps its name and the message its shape.
	var status protocol.Message
	if err := json.Unmarshal([]byte(rest[3]), &status); err != nil || status.Error == nil || status.Error.Code != protocol.CodeNotFound ||
		status.Error.Data.Reason != "unknown-run" || status.Error.Message != "no run "+RedactedMarker {
		t.Errorf("the redacted error: %+v (%v)", status.Error, err)
	}
	var started protocol.RunStartResult
	c.result(mustDecode(t, rest[2]), 1, &started)
	if started.RunID != "r-"+RedactedMarker {
		t.Errorf("the redacted result: %+v", started)
	}
	c.hangUp()
	c.rest()
	diag := c.diag.String()
	if !strings.Contains(diag, "ignored notification") {
		t.Fatalf("no diagnostic for the notification: %q", diag)
	}
	for _, v := range append([]string{typed}, shown...) {
		if q := strconv.Quote(v); strings.Contains(diag, v) || strings.Contains(diag, q[1:len(q)-1]) {
			t.Errorf("a secret in the diagnostics: %q", diag)
		}
	}
}

func mustDecode(t *testing.T, line string) protocol.Message {
	t.Helper()
	var m protocol.Message
	if err := json.Unmarshal([]byte(line), &m); err != nil {
		t.Fatal(err)
	}
	return m
}

// A value given with a refusal is not the person's secret to give: the
// session never sees it.
func TestASecretSentWithARefusalIsDropped(t *testing.T) {
	backend, mock := newMock()
	got := make(chan protocol.SecretPromptResult, 1)
	runStartAsking(mock, func(ctx context.Context) error {
		r, err := mock.front.PromptSecret(ctx, protocol.SecretPromptParams{Purpose: "git-token", Label: "Git token"})
		got <- r
		return err
	})
	c := connect(t, backend)
	c.open(true)
	c.call(1, protocol.MethodRunStart, protocol.RunStartParams{PlanHash: "sha256:plan"})
	prompt := c.next()
	c.write(`{"jsonrpc":"2.0","id":` + string(prompt.ID) + `,"result":{"provided":false,"value":"given-anyway-0123456789"}}`)
	if r := wait(t, got, "the answer"); r.Provided || r.Value != "" {
		t.Fatalf("the session saw %+v", r)
	}
	c.result(c.next(), 1, nil)
}

// prompt.showOnce is never withdrawn: the request that asked was cancelled,
// but the engine cannot show the values again, so the server goes on waiting for the
// person's answer whatever context the session passed. The other prompts are
// withdrawn.
func TestOnlyPromptsThatCanBeAskedAgainAreWithdrawn(t *testing.T) {
	for _, method := range []string{protocol.PromptHostKey, protocol.PromptConfirm, protocol.PromptSecret, protocol.PromptShowOnce} {
		t.Run(method, func(t *testing.T) {
			backend, mock := newMock()
			runStartAsking(mock, func(ctx context.Context) error {
				var err error
				switch method {
				case protocol.PromptHostKey:
					_, err = mock.front.PromptHostKey(ctx, protocol.HostKeyPromptParams{HostID: "server-1", SSHTarget: "root@server-1.example.test"})
				case protocol.PromptConfirm:
					_, err = mock.front.PromptConfirm(ctx, protocol.ConfirmPromptParams{PlanHash: "sha256:plan", Title: "Install"})
				case protocol.PromptSecret:
					_, err = mock.front.PromptSecret(ctx, protocol.SecretPromptParams{Purpose: "git-token", Label: "Git token"})
				case protocol.PromptShowOnce:
					_, err = mock.front.PromptShowOnce(ctx, protocol.ShowOncePromptParams{Purpose: "openbao-unseal-shares", Title: "Shares",
						Items: []protocol.ShowOnceItem{{Label: "Share 1", Value: "shown-share-0123456789"}}})
				}
				return err
			})
			c := connect(t, backend)
			c.open(true)
			c.call(1, protocol.MethodRunStart, protocol.RunStartParams{PlanHash: "sha256:plan"})
			prompt := c.next()
			if prompt.Method != method {
				t.Fatalf("want %s, got %+v", method, prompt)
			}
			c.call(2, protocol.MethodCancel, protocol.CancelParams{RequestID: "1"})
			c.result(c.next(), 2, nil)
			if method == protocol.PromptShowOnce {
				// Still waiting: the person's answer is taken, and the
				// request ends only then.
				c.write(`{"jsonrpc":"2.0","id":` + string(prompt.ID) + `,"result":{"saved":true}}`)
				c.result(c.next(), 1, nil)
				if strings.Contains(c.diag.String(), "no prompt is waiting") {
					t.Fatalf("the answer to the shown values was dropped: %s", c.diag.String())
				}
				if err := c.shutdown(3); err != nil {
					t.Fatal(err)
				}
				return
			}
			var w protocol.PromptWithdrawnEvent
			c.event(c.next(), protocol.EventPromptWithdrawn, &w)
			if `"`+w.PromptID+`"` != string(prompt.ID) {
				t.Fatalf("withdrew %s, not %s", w.PromptID, prompt.ID)
			}
			c.failure(c.next(), 1, protocol.CodeCancelled)
			if err := c.shutdown(3); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func (c *client) shutdown(id any) error {
	c.t.Helper()
	c.call(id, protocol.MethodShutdown, protocol.ShutdownParams{})
	c.result(c.next(), id, nil)
	return c.ended()
}

// A prompt answered before its request was cancelled is not withdrawn: the
// front end has already taken it down.
func TestAnAnsweredPromptIsNotWithdrawn(t *testing.T) {
	backend, mock := newMock()
	answered := make(chan struct{})
	release := make(chan struct{})
	runStartAsking(mock, func(ctx context.Context) error {
		if _, err := mock.front.PromptConfirm(ctx, protocol.ConfirmPromptParams{PlanHash: "sha256:plan", Title: "Install"}); err != nil {
			return err
		}
		close(answered)
		<-ctx.Done()
		<-release
		return ctx.Err()
	})
	c := connect(t, backend)
	c.open(true)
	c.call(1, protocol.MethodRunStart, protocol.RunStartParams{PlanHash: "sha256:plan"})
	prompt := c.next()
	c.write(`{"jsonrpc":"2.0","id":` + string(prompt.ID) + `,"result":{"approved":true,"planHash":"sha256:plan"}}`)
	wait(t, answered, "the answer to arrive")
	c.call(2, protocol.MethodCancel, protocol.CancelParams{RequestID: "1"})
	c.result(c.next(), 2, nil)
	close(release)
	c.failure(c.next(), 1, protocol.CodeCancelled)
	if err := c.shutdown(3); err != nil {
		t.Fatal(err)
	}
}

// A request that is a person's decision is refused for a front end that asks
// no one, before the session sees it, and reaches the session otherwise.
func TestPersonRequestsNeedAFrontEndThatAsksAPerson(t *testing.T) {
	for _, prompts := range []bool{false, true} {
		backend, _ := newMock()
		c := connect(t, backend)
		c.open(prompts)
		c.call(1, protocol.MethodHostsTrust, protocol.HostsTrustParams{Revision: 1, HostID: "server-1", SSHTarget: "root@server-1.example.test",
			FingerprintSHA256: "SHA256:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"})
		if !prompts {
			if e := c.failure(c.next(), 1, protocol.CodeRefused); e.Data == nil || e.Data.Reason != "no-person-to-ask" {
				t.Errorf("refusal: %+v", e)
			}
			continue
		}
		// The mock session does not offer it: the request reached it.
		c.failure(c.next(), 1, protocol.CodeUnsupported)
	}
	for _, m := range protocol.Methods {
		if m.Person != (m.Name == protocol.MethodHostsTrust) {
			t.Errorf("%s: person %v", m.Name, m.Person)
		}
	}
}

// fakeFront is a Frontend that answers prompts from fields and records them.
type fakeFront struct {
	prompts  bool
	confirm  protocol.ConfirmPromptResult
	hostKey  protocol.HostKeyPromptResult
	asked    []any
	emitted  []any
	failWith error
}

func (f *fakeFront) Client() protocol.ClientInfo { return protocol.ClientInfo{Prompts: f.prompts} }
func (f *fakeFront) Emit(e any) error            { f.emitted = append(f.emitted, e); return nil }
func (f *fakeFront) PromptHostKey(_ context.Context, p protocol.HostKeyPromptParams) (protocol.HostKeyPromptResult, error) {
	f.asked = append(f.asked, p)
	return f.hostKey, f.failWith
}
func (f *fakeFront) PromptConfirm(_ context.Context, p protocol.ConfirmPromptParams) (protocol.ConfirmPromptResult, error) {
	f.asked = append(f.asked, p)
	return f.confirm, f.failWith
}
func (f *fakeFront) PromptSecret(context.Context, protocol.SecretPromptParams) (protocol.SecretPromptResult, error) {
	return protocol.SecretPromptResult{}, errors.New("not asked")
}
func (f *fakeFront) PromptShowOnce(context.Context, protocol.ShowOncePromptParams) (protocol.ShowOncePromptResult, error) {
	return protocol.ShowOncePromptResult{}, errors.New("not asked")
}
func (f *fakeFront) Redact(...string) error           { return nil }
func (f *fakeFront) ClientProtocol() protocol.Version { return protocol.Current }
func (f *fakeFront) Redacts(string) bool              { return false }

func TestConfirmPlanApprovesOnlyThePlanShown(t *testing.T) {
	wipe := []protocol.Effect{
		{Kind: protocol.EffectHostChange, Target: "server-1", Summary: "Packages change"},
		{Kind: protocol.EffectDiskWipe, Target: "server-1", Subject: "wwn:0x5000c500a1b2c3d4", Summary: "sdb is wiped"},
		{Kind: protocol.EffectDiskWipe, Target: "server-2", Subject: "wwn:0x5000c500a1b2c3d5", Summary: "sdc is wiped"},
	}
	plan := protocol.PlanPreview{PlanHash: "sha256:plan", Effects: wipe}
	typed := "wwn:0x5000c500a1b2c3d4, wwn:0x5000c500a1b2c3d5"
	cases := []struct {
		name   string
		answer protocol.ConfirmPromptResult
		reason string
	}{
		{"approved", protocol.ConfirmPromptResult{Approved: true, PlanHash: "sha256:plan", Typed: typed}, ""},
		{"declined", protocol.ConfirmPromptResult{Approved: false, PlanHash: "sha256:plan", Typed: typed}, "declined"},
		{"another plan", protocol.ConfirmPromptResult{Approved: true, PlanHash: "sha256:other-plan", Typed: typed}, "plan-hash-mismatch"},
		{"no hash", protocol.ConfirmPromptResult{Approved: true, Typed: typed}, "plan-hash-mismatch"},
		{"a path typed", protocol.ConfirmPromptResult{Approved: true, PlanHash: "sha256:plan", Typed: "/dev/sdb, /dev/sdc"}, "typed-confirmation-mismatch"},
		{"one of two", protocol.ConfirmPromptResult{Approved: true, PlanHash: "sha256:plan", Typed: "wwn:0x5000c500a1b2c3d4"}, "typed-confirmation-mismatch"},
		{"nothing typed", protocol.ConfirmPromptResult{Approved: true, PlanHash: "sha256:plan"}, "typed-confirmation-mismatch"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			front := &fakeFront{prompts: true, confirm: tc.answer}
			err := ConfirmPlan(context.Background(), front, "Install cluster demo", plan)
			if len(front.asked) != 1 {
				t.Fatalf("asked %d times", len(front.asked))
			}
			if p := front.asked[0].(protocol.ConfirmPromptParams); p.PlanHash != "sha256:plan" || p.TypedConfirmation != typed || len(p.Effects) != 3 || p.Title != "Install cluster demo" {
				t.Fatalf("the prompt: %+v", p)
			}
			var pe *protocol.Error
			switch {
			case tc.reason == "" && err != nil:
				t.Fatalf("refused: %v", err)
			case tc.reason == "":
			case !errors.As(err, &pe) || pe.Code != protocol.CodeRefused || pe.Data.Reason != tc.reason:
				t.Fatalf("got %v, want refused (%s)", err, tc.reason)
			case strings.Contains(pe.Message, "other-plan") || strings.Contains(pe.Message, "/dev/sdb"):
				t.Fatalf("the refusal repeats the answer: %q", pe.Message)
			}
		})
	}

	// A subject is typed as it reads, without surrounding space.
	if typedText, err := TypedConfirmation([]protocol.Effect{{Kind: protocol.EffectDiskWipe, Target: "server-1", Subject: " wwn:0x1 "}}); err != nil || typedText != "wwn:0x1" {
		t.Fatalf("typed confirmation of a padded subject: %q %v", typedText, err)
	}

	// Without a disk wipe nothing is typed.
	front := &fakeFront{prompts: true, confirm: protocol.ConfirmPromptResult{Approved: true, PlanHash: "sha256:plan"}}
	if err := ConfirmPlan(context.Background(), front, "Install", protocol.PlanPreview{PlanHash: "sha256:plan", Effects: wipe[:1]}); err != nil {
		t.Fatal(err)
	}
	if p := front.asked[0].(protocol.ConfirmPromptParams); p.TypedConfirmation != "" {
		t.Fatalf("typed confirmation without a wipe: %q", p.TypedConfirmation)
	}
	// A device path is not a stable identity.
	front = &fakeFront{prompts: true}
	err0 := ConfirmPlan(context.Background(), front, "Install", protocol.PlanPreview{PlanHash: "sha256:plan",
		Effects: []protocol.Effect{{Kind: protocol.EffectDiskWipe, Target: "server-1", Subject: "/dev/sdb", Summary: "sdb is wiped"}}})
	var pe0 *protocol.Error
	if !errors.As(err0, &pe0) || pe0.Data.Reason != "disk-identity-missing" || len(front.asked) != 0 {
		t.Fatalf("a wipe named by its path: %v, asked %d", err0, len(front.asked))
	}
	if typedText, err := TypedConfirmation([]protocol.Effect{{Kind: protocol.EffectDiskWipe, Subject: "path:/dev/disk/by-id/wwn-0x5000c500a1b2c3d4"}}); err != nil || typedText != "path:/dev/disk/by-id/wwn-0x5000c500a1b2c3d4" {
		t.Fatalf("a by-id path: %q %v", typedText, err)
	}
	for _, bare := range []string{"wwn:", "path:/dev/disk/by-id/", "0x5000c500a1b2c3d4", "/dev/disk/by-id/wwn-0x5"} {
		if _, err := TypedConfirmation([]protocol.Effect{{Kind: protocol.EffectDiskWipe, Subject: bare}}); err == nil {
			t.Errorf("%q was taken for a stable identity", bare)
		}
	}
	// A wipe that does not name its device's stable identity is not offered.
	front = &fakeFront{prompts: true}
	err := ConfirmPlan(context.Background(), front, "Install", protocol.PlanPreview{PlanHash: "sha256:plan",
		Effects: []protocol.Effect{{Kind: protocol.EffectDiskWipe, Target: "server-1", Summary: "sdb is wiped"}}})
	var pe *protocol.Error
	if !errors.As(err, &pe) || pe.Code != protocol.CodeBlocked || len(front.asked) != 0 {
		t.Fatalf("a wipe without an identity: %v, asked %d", err, len(front.asked))
	}
	// An error of the prompt is the answer.
	front = &fakeFront{prompts: true, failWith: &protocol.Error{Code: protocol.CodeRefused, Message: "no one", Data: &protocol.ErrorData{Reason: "no-person-to-ask"}}}
	if err := ConfirmPlan(context.Background(), front, "Install", plan); !errors.As(err, &pe) || pe.Data.Reason != "no-person-to-ask" {
		t.Fatalf("the prompt's error: %v", err)
	}
}

func TestHostKeyTrustedFollowsTheInstallersRule(t *testing.T) {
	const key, other = "SHA256:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA", "SHA256:BBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBA"
	presented := protocol.HostKey{Address: "192.0.2.10:22", Algorithm: "ssh-ed25519", FingerprintSHA256: key}
	cases := []struct {
		name              string
		pinned            string
		prompts, answer   bool
		trusted, prompted bool
		code              protocol.ErrorCode
	}{
		{"pinned, same key", key, true, false, true, false, 0},
		{"pinned, another key", other, true, true, false, false, protocol.CodeHostKeyMismatch},
		{"no pin, trusted", "", true, true, true, true, 0},
		{"no pin, refused", "", true, false, false, true, 0},
		{"no pin, no person", "", false, true, false, false, 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			front := &fakeFront{prompts: tc.prompts, hostKey: protocol.HostKeyPromptResult{Trust: tc.answer, FingerprintSHA256: presented.FingerprintSHA256}}
			trusted, prompted, err := HostKeyTrusted(context.Background(), front, "server-1", "root@server-1.example.test", tc.pinned, presented)
			var pe *protocol.Error
			if tc.code != 0 {
				if !errors.As(err, &pe) || pe.Code != tc.code || pe.Data.Reason != "host-key-mismatch" {
					t.Fatalf("got %v", err)
				}
			} else if err != nil {
				t.Fatal(err)
			}
			if trusted != tc.trusted || prompted != tc.prompted || len(front.asked) != map[bool]int{false: 0, true: 1}[tc.prompted] {
				t.Fatalf("trusted %v, prompted %v, asked %d", trusted, prompted, len(front.asked))
			}
			if tc.prompted {
				if p := front.asked[0].(protocol.HostKeyPromptParams); p.Key != presented || p.SSHTarget != "root@server-1.example.test" {
					t.Fatalf("the prompt: %+v", p)
				}
			}
		})
	}
	front := &fakeFront{prompts: true, hostKey: protocol.HostKeyPromptResult{Trust: true}}
	if _, _, err := HostKeyTrusted(context.Background(), front, "server-1", "root@server-1.example.test", "", protocol.HostKey{FingerprintSHA256: "MD5:aa:bb"}); err == nil || len(front.asked) != 0 {
		t.Fatalf("a key without a SHA256 fingerprint was offered: %v", err)
	}
}

func TestRedactorFindsEveryCopyAndKeepsTheShape(t *testing.T) {
	r := &redactor{}
	if r.add("short") != nil || r.active() {
		t.Fatal("a value shorter than MinRedactedBytes was registered")
	}
	secret, longer := "abcdefgh12", "abcdefgh12345678" // longer starts with secret
	r.add(secret)
	r.add(longer)
	r.add(secret) // twice is once
	for in, want := range map[string]string{
		"":                                   "",
		"nothing here":                       "nothing here",
		secret:                               RedactedMarker,
		"x" + secret + "y" + secret:          "x" + RedactedMarker + "y" + RedactedMarker,
		"pre " + longer + " post":            "pre " + RedactedMarker + " post",
		"abcdefgh1":                          "abcdefgh1",
		"abcdefgh12abcdefgh12":               RedactedMarker + RedactedMarker,
		"é" + secret + "ü":                   "é" + RedactedMarker + "ü",
		strings.Repeat("a", 50) + secret[:9]: strings.Repeat("a", 50) + secret[:9],
	} {
		if got := r.text(in); got != want {
			t.Errorf("text(%q) = %q, want %q", in, got, want)
		}
	}
	tricky := `quote"<&>` + "\n" + `-0123`
	r.add(tricky)
	raw, _ := json.Marshal(map[string]any{secret: "a " + secret, "list": []string{tricky, "keep"}, "n": 7})
	got := string(r.json(raw))
	want := `{"abcdefgh12":"a [REDACTED]","list":["[REDACTED]","keep"],"n":7}`
	if got != want {
		t.Errorf("json:\n got %s\nwant %s", got, want)
	}
	// A copy inside a JSON document carried in a string keeps its escapes.
	inner, _ := json.Marshal(map[string]string{"token": tricky})
	if got := r.text("output: " + string(inner)); strings.Contains(got, "quote") || !strings.Contains(got, RedactedMarker) {
		t.Errorf("a JSON-escaped copy was missed: %s", got)
	}
	// So is one from an encoder that does not escape <, > and &, as jq's.
	var plain bytes.Buffer
	enc := json.NewEncoder(&plain)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(map[string]string{"token": tricky})
	if got := r.text("output: " + plain.String()); strings.Contains(got, "quote") || !strings.Contains(got, RedactedMarker) {
		t.Errorf("a minimally escaped copy was missed: %s", got)
	}
	if r.json(json.RawMessage(`{"a":"b"}`)) == nil || string(r.json(json.RawMessage(`not json`))) != "not json" {
		t.Error("text without a secret must come back as it is")
	}
}

// Work started with AfterAnswer that panics is recovered like a handler: the
// value is never printed, and the engine goes on serving.
func TestAPanicAfterTheAnswerIsNotPrinted(t *testing.T) {
	const secret = "panic-secret-0123456789"
	backend, mock := newMock()
	done := make(chan struct{})
	mock.runStart = func(ctx context.Context, _ protocol.RunStartParams) (protocol.RunStartResult, error) {
		AfterAnswer(ctx, func(bool) {
			defer close(done)
			panic(errors.New("token " + secret))
		})
		return protocol.RunStartResult{RunID: "r-1", SessionID: "s-test"}, nil
	}
	c := connect(t, backend)
	c.open(true)
	c.call(1, protocol.MethodRunStart, protocol.RunStartParams{PlanHash: "sha256:plan"})
	c.result(c.next(), 1, nil)
	wait(t, done, "the work to panic")
	// The panic is reported once the work has unwound, after done closes.
	deadline := time.Now().Add(patience)
	for !strings.Contains(c.diag.String(), "panic in work that followed an answer") && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if err := c.shutdown(2); err != nil {
		t.Fatal(err)
	}
	if diag := c.diag.String(); strings.Contains(diag, secret) || !strings.Contains(diag, "panic in work that followed an answer") {
		t.Fatalf("diagnostics: %q", diag)
	}
}

// A reused request id is repeated in the refusal without a secret in it,
// however the id is escaped.
func TestADuplicateIDIsRepeatedWithoutASecret(t *testing.T) {
	const typed = `tok"en-0123456789`
	backend, mock := newMock()
	release := make(chan struct{})
	mock.runStart = func(ctx context.Context, _ protocol.RunStartParams) (protocol.RunStartResult, error) {
		if _, err := mock.front.PromptSecret(ctx, protocol.SecretPromptParams{Purpose: "git-token", Label: "Git token"}); err != nil {
			return protocol.RunStartResult{}, err
		}
		<-release
		return protocol.RunStartResult{RunID: "r-1", SessionID: "s-test"}, nil
	}
	c := connect(t, backend)
	c.open(true)
	id, _ := json.Marshal(typed)
	c.write(`{"jsonrpc":"2.0","id":` + string(id) + `,"method":"run.start","params":{"planHash":"sha256:plan"}}`)
	prompt := c.next()
	answer, _ := json.Marshal(protocol.SecretPromptResult{Provided: true, Value: typed})
	c.write(`{"jsonrpc":"2.0","id":` + string(prompt.ID) + `,"result":` + string(answer) + `}`)
	c.write(`{"jsonrpc":"2.0","id":` + string(id) + `,"method":"run.start","params":{"planHash":"sha256:plan"}}`)
	// The answer's id is the front end's own, which JSON-RPC repeats; the
	// message must not repeat it with the secret in it.
	refusal := mustDecode(t, c.line())
	if refusal.Error == nil || refusal.Error.Data.Reason != "duplicate-id" || strings.Contains(refusal.Error.Message, "en-0123456789") {
		t.Fatalf("the refusal: %+v", refusal.Error)
	}
	close(release)
	c.line()
}

// A value to show once is never shown wrong. A placeholder that a registered
// secret happens to contain would be redacted before it is filled: the
// prompt is not sent rather than show the marker for the value. And a value
// too short for the redactor to find elsewhere is not shown at all.
func TestShowOnceNeverShowsTheWrongValue(t *testing.T) {
	const typed = "collides-0123456789"
	restore := newPlaceholder
	t.Cleanup(func() { newPlaceholder = restore })
	newPlaceholder = func() (string, error) { return "x-" + typed + "-x", nil }
	for _, tc := range []struct {
		name, value string
		ask         bool
	}{{"placeholder redacted", "long-enough-share-0123456789", true}, {"value too short", "short", false}} {
		t.Run(tc.name, func(t *testing.T) {
			backend, mock := newMock()
			got := make(chan error, 1)
			runStartAsking(mock, func(ctx context.Context) error {
				if tc.ask {
					if _, err := mock.front.PromptSecret(ctx, protocol.SecretPromptParams{Purpose: "git-token", Label: "Git token"}); err != nil {
						return err
					}
				}
				_, err := mock.front.PromptShowOnce(ctx, protocol.ShowOncePromptParams{Purpose: "openbao-unseal-shares", Title: "Shares",
					Items: []protocol.ShowOnceItem{{Label: "Share 1", Value: tc.value}}})
				got <- err
				return nil
			})
			c := connect(t, backend)
			c.open(true)
			c.call(1, protocol.MethodRunStart, protocol.RunStartParams{PlanHash: "sha256:plan"})
			if tc.ask {
				prompt := c.next()
				answer, _ := json.Marshal(protocol.SecretPromptResult{Provided: true, Value: typed})
				c.write(`{"jsonrpc":"2.0","id":` + string(prompt.ID) + `,"result":` + string(answer) + `}`)
			}
			if err := wait(t, got, "the show-once prompt"); err == nil {
				t.Fatal("the prompt was shown")
			}
			// The next line is the answer to run.start: no prompt went out.
			c.result(c.next(), 1, nil)
		})
	}
}

// A connection that ends on its context, as on a signal, withdraws nothing:
// there is no one to tell.
func TestAConnectionEndedBySignalWithdrawsNothing(t *testing.T) {
	backend, mock := newMock()
	runStartAsking(mock, func(ctx context.Context) error {
		_, err := mock.front.PromptConfirm(ctx, protocol.ConfirmPromptParams{PlanHash: "sha256:plan", Title: "Install"})
		return err
	})
	c := connect(t, backend)
	c.open(true)
	c.call(1, protocol.MethodRunStart, protocol.RunStartParams{PlanHash: "sha256:plan"})
	c.next() // the prompt
	c.cancel()
	for _, line := range c.rest() {
		if strings.Contains(line, protocol.EventPromptWithdrawn) {
			t.Fatalf("withdrawn on a signal: %s", line)
		}
	}
}
