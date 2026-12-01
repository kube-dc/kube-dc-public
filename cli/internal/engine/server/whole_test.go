package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/shalb/kube-dc/cli/internal/engine/protocol"
)

// The DT2.07 review, round 9 (1): the approval guard looked at the redactor
// before the prompt was encoded, so a value registered in between, by a
// spec.import on the same connection, could still reach the person as
// "[REDACTED]". The check is now on the encoded line itself. A session that
// skips the early guard stands in for that gap here: the prompt is not sent,
// and the work that asked gets the guard's refusal.
func TestApprovalPromptsAreSentOnlyAsTheyWereMade(t *testing.T) {
	const secret = "secret-from-a-settings-file-0123"
	for _, method := range []string{protocol.PromptConfirm, protocol.PromptHostKey} {
		t.Run(method, func(t *testing.T) {
			backend, mock := newMock()
			runStartAsking(mock, func(ctx context.Context) error {
				if err := mock.front.Redact(secret); err != nil {
					return err
				}
				var err error
				if method == protocol.PromptConfirm {
					_, err = mock.front.PromptConfirm(ctx, protocol.ConfirmPromptParams{PlanHash: "sha256:plan", Title: "Install cluster demo",
						Effects: []protocol.Effect{{Kind: protocol.EffectHostChange, Target: "server-1", Summary: "Packages change for " + secret}}})
				} else {
					_, err = mock.front.PromptHostKey(ctx, protocol.HostKeyPromptParams{HostID: "server-1", SSHTarget: "admin@" + secret,
						Key: protocol.HostKey{Address: "192.0.2.10:22", Algorithm: "ssh-ed25519", FingerprintSHA256: "SHA256:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"}})
				}
				return err
			})
			c := connect(t, backend)
			c.open(true)
			c.call(1, protocol.MethodRunStart, protocol.RunStartParams{PlanHash: "sha256:plan"})
			// The next line is the refusal: no prompt was written.
			e := c.failure(c.next(), 1, protocol.CodeBlocked)
			if e.Data == nil || e.Data.Reason != "redacted-content" {
				t.Fatalf("got %+v", e)
			}
			// A prompt without the value is sent as made.
			mock.runStart = func(ctx context.Context, _ protocol.RunStartParams) (protocol.RunStartResult, error) {
				_, err := mock.front.PromptConfirm(ctx, protocol.ConfirmPromptParams{PlanHash: "sha256:plan", Title: "Install cluster demo", Effects: []protocol.Effect{}})
				return protocol.RunStartResult{RunID: "r-1", SessionID: "s-test"}, err
			}
			c.call(2, protocol.MethodRunStart, protocol.RunStartParams{PlanHash: "sha256:plan"})
			p := c.next()
			if p.Method != protocol.PromptConfirm || strings.Contains(string(p.Params), RedactedMarker) {
				t.Fatalf("want the prompt as made, got %+v", p)
			}
			c.write(`{"jsonrpc":"2.0","id":` + string(p.ID) + `,"result":{"approved":true,"planHash":"sha256:plan"}}`)
			c.result(c.next(), 2, nil)
		})
	}
}

// The same for spec.export, whose answer is a file the front end saves: one
// the redactor would change is replaced by a refusal, whatever the session
// checked before. The value is not named.
func TestExportIsSentOnlyAsItWasMade(t *testing.T) {
	const secret = "secret-from-a-settings-file-0123"
	backend, mock := newMock()
	leak := false
	mock.specExport = func(context.Context, protocol.SpecExportParams) (protocol.SpecExportResult, error) {
		content := "CLUSTER_NAME=demo\n"
		if leak {
			if err := mock.front.Redact(secret); err != nil {
				return protocol.SpecExportResult{}, err
			}
			content += "SMTP_HOST=" + secret + "\n"
		}
		return protocol.SpecExportResult{Format: protocol.FormatEnv, Revision: 1, FileName: "kube-dc-init.draft.env", Content: content, DroppedKeys: []string{}}, nil
	}
	c := connect(t, backend)
	c.open(true)
	c.call(1, protocol.MethodSpecExport, protocol.SpecExportParams{Format: protocol.FormatEnv})
	var r protocol.SpecExportResult
	c.result(c.next(), 1, &r)
	if r.Content != "CLUSTER_NAME=demo\n" {
		t.Fatalf("got %+v", r)
	}
	leak = true
	c.call(2, protocol.MethodSpecExport, protocol.SpecExportParams{Format: protocol.FormatEnv})
	line := c.line()
	if strings.Contains(line, secret) || strings.Contains(line, RedactedMarker+"\\n") {
		t.Fatalf("the file was sent: %s", line)
	}
	e := c.failure(mustDecode(t, line), 2, protocol.CodeBlocked)
	if e.Data == nil || e.Data.Reason != "redacted-content" || !strings.Contains(e.Message, protocol.MethodSpecExport) {
		t.Fatalf("got %+v", e)
	}
}

// The DT2.07 review, round 9 (4): nothing capped what one connection hands
// the redactor, and every message's redaction costs a pass per distinct
// length. Past MaxRedactedLengths lengths or MaxRedactedForms forms, add
// registers nothing of what it was given and says so.
func TestRedactorIsBounded(t *testing.T) {
	r := &redactor{}
	value := func(n int) string { return strings.Repeat("v", n) }
	for n := MinRedactedBytes; n < MinRedactedBytes+MaxRedactedLengths; n++ {
		if err := r.add(value(n)); err != nil {
			t.Fatalf("length %d: %v", n, err)
		}
	}
	next := value(MinRedactedBytes + MaxRedactedLengths)
	held := strings.Repeat("x", MinRedactedBytes) // a length the redactor holds
	if err := r.add(held, next); !errors.Is(err, ErrTooManySecrets) {
		t.Fatalf("one length too many: %v", err)
	}
	// Nothing of the refused call was registered, not even its first value,
	// whose length the redactor already holds.
	if got := r.text(held); got != held {
		t.Fatalf("a refused value was registered: %q", got)
	}
	// A value it holds already costs nothing and is accepted.
	if err := r.add(value(MinRedactedBytes)); err != nil {
		t.Fatal(err)
	}

	r = &redactor{}
	for i := range MaxRedactedForms {
		if err := r.add(fmt.Sprintf("value-%06d", i)); err != nil {
			t.Fatalf("value %d: %v", i, err)
		}
	}
	if err := r.add("value-x00000"); !errors.Is(err, ErrTooManySecrets) {
		t.Fatalf("one form too many: %v", err)
	}
	if r.text("value-000007") != RedactedMarker || r.text("value-x00000") != "value-x00000" {
		t.Fatal("the bound changed what was registered before it")
	}
}

// A secret the redactor cannot take is not taken: a prompt.secret answer
// past the bound reaches the session as a refusal, and a show-once prompt
// past it is not sent.
func TestSecretsPastTheBoundAreNotUsed(t *testing.T) {
	// The whole bound in use, the prompts' reserve included.
	fill := func(front Frontend) error {
		var values []string
		for n := MinRedactedBytes; n < MinRedactedBytes+MaxRedactedLengths; n++ {
			values = append(values, strings.Repeat("f", n))
		}
		return front.(*conn).out.redact.add(values...)
	}
	t.Run(protocol.PromptSecret, func(t *testing.T) {
		backend, mock := newMock()
		runStartAsking(mock, func(ctx context.Context) error {
			if err := fill(mock.front); err != nil {
				return err
			}
			r, err := mock.front.PromptSecret(ctx, protocol.SecretPromptParams{Purpose: "git-token", Label: "Git token"})
			if err == nil {
				return fmt.Errorf("the secret was taken: %d bytes", len(r.Value))
			}
			return err
		})
		c := connect(t, backend)
		c.open(true)
		c.call(1, protocol.MethodRunStart, protocol.RunStartParams{PlanHash: "sha256:plan"})
		p := c.next()
		answer, _ := json.Marshal(protocol.SecretPromptResult{Provided: true, Value: strings.Repeat("t", 200)})
		c.write(`{"jsonrpc":"2.0","id":` + string(p.ID) + `,"result":` + string(answer) + `}`)
		// The value is not taken, and the connection fails (Sol round 2):
		// the session may hold the same text elsewhere.
		if err := c.ended(); !errors.Is(err, ErrTooManySecrets) {
			t.Fatalf("the connection did not fail: %v", err)
		}
	})
	t.Run(protocol.PromptShowOnce, func(t *testing.T) {
		backend, mock := newMock()
		runStartAsking(mock, func(ctx context.Context) error {
			if err := fill(mock.front); err != nil {
				return err
			}
			_, err := mock.front.PromptShowOnce(ctx, protocol.ShowOncePromptParams{Purpose: "openbao-unseal-shares", Title: "Shares",
				Items: []protocol.ShowOnceItem{{Label: "Share 1", Value: strings.Repeat("s", 200)}}})
			if err == nil {
				return errors.New("the values were shown")
			}
			return err
		})
		c := connect(t, backend)
		c.open(true)
		c.call(1, protocol.MethodRunStart, protocol.RunStartParams{PlanHash: "sha256:plan"})
		// The next line is the failure: the prompt was not sent.
		c.failure(c.next(), 1, protocol.CodeInternal)
	})
}

// DT2.10: an answer to prompt.hostKey repeats the fingerprint it trusts, as
// an answer to prompt.confirm repeats the plan hash. A trust for another key
// pins nothing.
func TestHostKeyTrustNamesTheKeyShown(t *testing.T) {
	presented := protocol.HostKey{Address: "192.0.2.10:22", Algorithm: "ssh-ed25519", FingerprintSHA256: "SHA256:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"}
	for _, tc := range []struct {
		name   string
		answer protocol.HostKeyPromptResult
		trust  bool
		reason string
	}{
		{"the key shown", protocol.HostKeyPromptResult{Trust: true, FingerprintSHA256: presented.FingerprintSHA256}, true, ""},
		{"another key", protocol.HostKeyPromptResult{Trust: true, FingerprintSHA256: "SHA256:BBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBA"}, false, "fingerprint-mismatch"},
		{"no key", protocol.HostKeyPromptResult{Trust: true}, false, "fingerprint-mismatch"},
		{"declined, another key", protocol.HostKeyPromptResult{Trust: false, FingerprintSHA256: "SHA256:x"}, false, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			front := &fakeFront{prompts: true, hostKey: tc.answer}
			trusted, prompted, err := HostKeyTrusted(context.Background(), front, "server-1", "root@server-1.example.test", "", presented)
			if !prompted || trusted != tc.trust {
				t.Fatalf("trusted %v, prompted %v, err %v", trusted, prompted, err)
			}
			var pe *protocol.Error
			switch {
			case tc.reason == "" && err != nil:
				t.Fatal(err)
			case tc.reason != "" && (!errors.As(err, &pe) || pe.Code != protocol.CodeRefused || pe.Data.Reason != tc.reason):
				t.Fatalf("got %v", err)
			case tc.reason != "" && strings.Contains(pe.Message, tc.answer.FingerprintSHA256+" ") && tc.answer.FingerprintSHA256 != "":
				t.Fatalf("the refusal repeats the answer: %s", pe.Message)
			}
		})
	}
}

// Values registered from outside a prompt, a refused settings file's
// credentials, cannot use the part of the bound kept for prompts (review,
// 28 Nov: refused files must not stop a run from showing unseal shares), and
// when they do not fit the connection ends: the session may hold the same
// text elsewhere and would echo it.
func TestFileValuesLeaveRoomForPrompts(t *testing.T) {
	share := func() []string {
		var values []string
		for n := MinRedactedBytes; n < MinRedactedBytes+MaxRedactedLengths-ReservedRedactedLengths; n++ {
			values = append(values, strings.Repeat("f", n))
		}
		return values
	}
	t.Run("prompts still fit", func(t *testing.T) {
		backend, mock := newMock()
		runStartAsking(mock, func(ctx context.Context) error {
			if err := mock.front.Redact(share()...); err != nil {
				return err
			}
			_, err := mock.front.PromptShowOnce(ctx, protocol.ShowOncePromptParams{Purpose: "openbao-unseal-shares", Title: "Shares",
				Items: []protocol.ShowOnceItem{{Label: "Share 1", Value: strings.Repeat("s", 200)}}})
			return err
		})
		c := connect(t, backend)
		c.open(true)
		c.call(1, protocol.MethodRunStart, protocol.RunStartParams{PlanHash: "sha256:plan"})
		p := c.next()
		if p.Method != protocol.PromptShowOnce {
			t.Fatalf("want the show-once prompt, got %+v", p)
		}
		c.write(`{"jsonrpc":"2.0","id":` + string(p.ID) + `,"result":{"saved":true}}`)
		c.result(c.next(), 1, nil)
	})
	t.Run("one more ends the connection", func(t *testing.T) {
		backend, mock := newMock()
		refused := make(chan error, 1)
		runStartAsking(mock, func(context.Context) error {
			if err := mock.front.Redact(share()...); err != nil {
				return err
			}
			refused <- mock.front.Redact(strings.Repeat("g", 300))
			return nil
		})
		c := connect(t, backend)
		c.open(true)
		c.call(1, protocol.MethodRunStart, protocol.RunStartParams{PlanHash: "sha256:plan"})
		if err := wait(t, refused, "the registration"); !errors.Is(err, ErrTooManySecrets) {
			t.Fatalf("got %v", err)
		}
		if err := c.ended(); err == nil || !errors.Is(err, ErrTooManySecrets) {
			t.Fatalf("the connection did not fail: %v", err)
		}
	})
}

// A long run of one byte, against values of many lengths of it, matches at
// nearly every position for every length; redaction keeps one entry per
// byte, not one per match (review, 28 Nov).
func TestRedactionOfDenseMatchesIsLinearInMemory(t *testing.T) {
	r := &redactor{}
	for n := MinRedactedBytes; n < MinRedactedBytes+MaxRedactedLengths; n++ {
		if err := r.add(strings.Repeat("a", n)); err != nil {
			t.Fatal(err)
		}
	}
	got := r.text("x" + strings.Repeat("a", 1<<16) + "y")
	if got != "x"+RedactedMarker+"y" {
		t.Fatalf("got %d bytes: %.40q", len(got), got)
	}
}

// The wire: an answer to prompt.hostKey without the fingerprint cannot be
// read, and is a refusal, whatever trust says.
func TestHostKeyAnswerWithoutTheFingerprintIsRefused(t *testing.T) {
	for _, answer := range []string{`{"trust":true}`, `{"trust":false}`} {
		backend, mock := newMock()
		runStartAsking(mock, func(ctx context.Context) error {
			_, err := mock.front.PromptHostKey(ctx, protocol.HostKeyPromptParams{HostID: "server-1", SSHTarget: "admin@server-1.example.test",
				Key: protocol.HostKey{Address: "192.0.2.10:22", Algorithm: "ssh-ed25519", FingerprintSHA256: "SHA256:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"}})
			return err
		})
		c := connect(t, backend)
		c.open(true)
		c.call(1, protocol.MethodRunStart, protocol.RunStartParams{PlanHash: "sha256:plan"})
		p := c.next()
		c.write(`{"jsonrpc":"2.0","id":` + string(p.ID) + `,"result":` + answer + `}`)
		e := c.failure(c.next(), 1, protocol.CodeRefused)
		if e.Data == nil || e.Data.Reason != "prompt-answer-invalid" {
			t.Fatalf("%s: got %+v", answer, e)
		}
	}
}

// queuedAtLeast waits until the output of front holds n queued lines behind
// the one being written.
func queuedAtLeast(t *testing.T, front Frontend, n int) {
	t.Helper()
	out := front.(*conn).out
	deadline := time.Now().Add(patience)
	for time.Now().Before(deadline) {
		out.mu.Lock()
		got := len(out.queue)
		out.mu.Unlock()
		if got >= n {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatalf("fewer than %d lines were queued", n)
}

// Sol round 1, finding 1: a value registered after a line was encoded but
// before it was written still reached the wire. The writer now makes such a
// line again: an event arrives redacted, an approval prompt is not sent and
// its work gets the refusal, and a whole answer is replaced by its refusal.
func TestValuesRegisteredWhileALineWaitsAreRemoved(t *testing.T) {
	const secret = "registered-while-queued-0123456789"
	t.Run("event and prompt", func(t *testing.T) {
		backend, mock := newMock()
		confirmed := make(chan error, 1)
		registered := make(chan struct{})
		mock.runStart = func(ctx context.Context, _ protocol.RunStartParams) (protocol.RunStartResult, error) {
			header := protocol.EventHeader{RunID: "r-1"}
			_ = mock.front.Emit(protocol.LogLineEvent{EventHeader: header, Stream: protocol.StreamEngine, Line: "first"})
			_ = mock.front.Emit(protocol.LogLineEvent{EventHeader: header, Stream: protocol.StreamEngine, Line: "token " + secret})
			go func() {
				_, err := mock.front.PromptConfirm(ctx, protocol.ConfirmPromptParams{PlanHash: "sha256:plan", Title: "Install with " + secret, Effects: []protocol.Effect{}})
				confirmed <- err
			}()
			queuedAtLeast(t, mock.front, 2)
			if err := mock.front.Redact(secret); err != nil {
				return protocol.RunStartResult{}, err
			}
			close(registered)
			var pe *protocol.Error
			if err := <-confirmed; !errors.As(err, &pe) || pe.Data == nil || pe.Data.Reason != "redacted-content" {
				return protocol.RunStartResult{}, fmt.Errorf("the queued prompt.confirm was not refused: %v", err)
			}
			return protocol.RunStartResult{RunID: "r-1", SessionID: "s-test"}, nil
		}
		c := connect(t, backend)
		c.open(true)
		c.stall()
		c.call(1, protocol.MethodRunStart, protocol.RunStartParams{PlanHash: "sha256:plan"})
		wait(t, c.gate.held, "the writer to block")
		select {
		case <-registered:
		case <-time.After(patience):
			t.Fatal("the session did not register the value")
		}
		c.resume()
		first, second := c.line(), c.line()
		if !strings.Contains(first, `"first"`) {
			t.Fatalf("first: %s", first)
		}
		if strings.Contains(second, secret) || !strings.Contains(second, RedactedMarker) {
			t.Fatalf("the queued event kept the value: %s", second)
		}
		c.result(c.next(), 1, nil) // no prompt in between
	})
	t.Run("whole answer", func(t *testing.T) {
		backend, mock := newMock()
		release := make(chan struct{})
		mock.runStart = func(context.Context, protocol.RunStartParams) (protocol.RunStartResult, error) {
			_ = mock.front.Emit(protocol.LogLineEvent{EventHeader: protocol.EventHeader{RunID: "r-1"}, Stream: protocol.StreamEngine, Line: "first"})
			<-release
			return protocol.RunStartResult{RunID: "r-1", SessionID: "s-test"}, nil
		}
		mock.specExport = func(context.Context, protocol.SpecExportParams) (protocol.SpecExportResult, error) {
			return protocol.SpecExportResult{Format: protocol.FormatEnv, Revision: 1, FileName: "kube-dc-init.draft.env",
				Content: "# " + secret + "\nCLUSTER_NAME=demo\n", DroppedKeys: []string{}}, nil
		}
		mock.runStatus = func(context.Context, protocol.RunRef) (protocol.RunStatus, error) {
			if err := mock.front.Redact(secret); err != nil {
				return protocol.RunStatus{}, err
			}
			return protocol.RunStatus{}, &protocol.Error{Code: protocol.CodeNotFound, Message: "no run"}
		}
		c := connect(t, backend)
		c.open(true)
		c.stall()
		c.call(1, protocol.MethodRunStart, protocol.RunStartParams{PlanHash: "sha256:plan"})
		wait(t, c.gate.held, "the writer to block")
		c.call(2, protocol.MethodSpecExport, protocol.SpecExportParams{Format: protocol.FormatEnv})
		queuedAtLeast(t, mock.front, 1)
		c.call(3, protocol.MethodRunStatus, protocol.RunRef{RunID: "r-1"})
		queuedAtLeast(t, mock.front, 2)
		c.resume()
		if first := c.line(); !strings.Contains(first, `"first"`) {
			t.Fatalf("first: %s", first)
		}
		line := c.line()
		if strings.Contains(line, secret) {
			t.Fatalf("the queued export kept the value: %s", line)
		}
		e := c.failure(mustDecode(t, line), 2, protocol.CodeBlocked)
		if e.Data == nil || e.Data.Reason != "redacted-content" {
			t.Fatalf("got %+v", e)
		}
		c.failure(c.next(), 3, protocol.CodeNotFound)
		close(release)
		c.result(c.next(), 1, nil)
	})
}

// Sol round 2: a registration that adds nothing never fails, and values from
// outside prompts are counted on their own against their part of the bound,
// so prompt values cannot use it up for them.
func TestOutsideValuesHaveTheirOwnShare(t *testing.T) {
	r := &redactor{}
	var file []string
	for n := MinRedactedBytes; n < MinRedactedBytes+MaxRedactedLengths-ReservedRedactedLengths; n++ {
		file = append(file, strings.Repeat("f", n))
	}
	if err := r.addOutside(file...); err != nil {
		t.Fatal(err)
	}
	if err := r.add(strings.Repeat("p", 300)); err != nil {
		t.Fatalf("a prompt value: %v", err)
	}
	if err := r.addOutside(file...); err != nil {
		t.Fatalf("the same file values again: %v", err)
	}
	if err := r.addOutside(strings.Repeat("g", 301)); !errors.Is(err, ErrTooManySecrets) {
		t.Fatalf("one more outside length: %v", err)
	}
	// A prompt value of a length an outside value uses does not count
	// against the outside share.
	if err := r.add(strings.Repeat("q", MinRedactedBytes)); err != nil {
		t.Fatal(err)
	}
}

// Sol round 2: confirming dense matches is bounded work. A long run of one
// byte against long values of it is redacted, and quickly.
func TestDenseMatchesCostBoundedWork(t *testing.T) {
	r := &redactor{}
	for n := 4096; n < 4096+MaxRedactedLengths; n++ {
		if err := r.add(strings.Repeat("a", n)); err != nil {
			t.Fatal(err)
		}
	}
	start := time.Now()
	got := r.text("x" + strings.Repeat("a", 1<<15) + "y")
	if got != "x"+RedactedMarker+"y" {
		t.Fatalf("got %d bytes", len(got))
	}
	if d := time.Since(start); d > 5*time.Second {
		t.Fatalf("redaction took %s", d)
	}
}

// Sol round 6: while the person is asked for a secret, an answer sent whole
// is not written: the person may be about to give a value it holds.
func TestWholeAnswerIsWithheldWhileASecretIsAsked(t *testing.T) {
	backend, mock := newMock()
	asked := make(chan struct{})
	mock.runStart = func(ctx context.Context, _ protocol.RunStartParams) (protocol.RunStartResult, error) {
		close(asked)
		_, err := mock.front.PromptSecret(ctx, protocol.SecretPromptParams{Purpose: "git-token", Label: "Git token"})
		return protocol.RunStartResult{RunID: "r-1", SessionID: "s-test"}, err
	}
	mock.specExport = func(context.Context, protocol.SpecExportParams) (protocol.SpecExportResult, error) {
		return protocol.SpecExportResult{Format: protocol.FormatEnv, Revision: 1, FileName: "kube-dc-init.draft.env", Content: "CLUSTER_NAME=demo\n", DroppedKeys: []string{}}, nil
	}
	c := connect(t, backend)
	c.open(true)
	c.call(1, protocol.MethodRunStart, protocol.RunStartParams{PlanHash: "sha256:plan"})
	p := c.next()
	if p.Method != protocol.PromptSecret {
		t.Fatalf("want the secret prompt, got %+v", p)
	}
	c.call(2, protocol.MethodSpecExport, protocol.SpecExportParams{Format: protocol.FormatEnv})
	e := c.failure(c.next(), 2, protocol.CodeBlocked)
	if e.Data == nil || e.Data.Reason != "secret-pending" {
		t.Fatalf("got %+v", e)
	}
	answer, _ := json.Marshal(protocol.SecretPromptResult{Provided: true, Value: "a-git-token-0123456789"})
	c.write(`{"jsonrpc":"2.0","id":` + string(p.ID) + `,"result":` + string(answer) + `}`)
	c.result(c.next(), 1, nil)
	c.call(3, protocol.MethodSpecExport, protocol.SpecExportParams{Format: protocol.FormatEnv})
	c.result(c.next(), 3, nil)
}

// Sol round 7: the count of secrets being asked for ends only when the
// writer takes the withdrawal, and an answer that arrives after the
// withdrawal is registered, though never used.
func TestWithdrawnSecretPromptStillProtects(t *testing.T) {
	const late = "late-token-0123456789-abcdef"
	backend, mock := newMock()
	mock.runStart = func(ctx context.Context, _ protocol.RunStartParams) (protocol.RunStartResult, error) {
		_, err := mock.front.PromptSecret(ctx, protocol.SecretPromptParams{Purpose: "git-token", Label: "Git token"})
		return protocol.RunStartResult{}, err
	}
	mock.specExport = func(context.Context, protocol.SpecExportParams) (protocol.SpecExportResult, error) {
		return protocol.SpecExportResult{Format: protocol.FormatEnv, Revision: 1, FileName: "kube-dc-init.draft.env",
			Content: "# " + late + "\nCLUSTER_NAME=demo\n", DroppedKeys: []string{}}, nil
	}
	c := connect(t, backend)
	c.open(true)
	c.call(1, protocol.MethodRunStart, protocol.RunStartParams{PlanHash: "sha256:plan"})
	p := c.next()
	if p.Method != protocol.PromptSecret {
		t.Fatalf("want the secret prompt, got %+v", p)
	}
	c.call(2, protocol.MethodCancel, protocol.CancelParams{RequestID: "1"})
	c.result(c.next(), 2, nil)
	if w := c.next(); w.Method != protocol.EventPromptWithdrawn {
		t.Fatalf("want the withdrawal, got %+v", w)
	}
	c.failure(c.next(), 1, protocol.CodeCancelled)
	// The person sends the token anyway: it is not used, and the export
	// that holds it is refused rather than sent.
	answer, _ := json.Marshal(protocol.SecretPromptResult{Provided: true, Value: late})
	c.write(`{"jsonrpc":"2.0","id":` + string(p.ID) + `,"result":` + string(answer) + `}`)
	c.call(3, protocol.MethodSpecExport, protocol.SpecExportParams{Format: protocol.FormatEnv})
	line := c.line()
	if strings.Contains(line, late) {
		t.Fatalf("the late token went out: %s", line)
	}
	e := c.failure(mustDecode(t, line), 3, protocol.CodeBlocked)
	if e.Data == nil || e.Data.Reason != "redacted-content" {
		t.Fatalf("got %+v", e)
	}
}

// Sol round 15: a value sent with a refusal of prompt.secret is not used,
// but it is registered: nothing the engine sends afterwards carries it.
func TestValueSentWithARefusalIsRegistered(t *testing.T) {
	const typed = "declined-but-typed-0123456789"
	backend, mock := newMock()
	mock.runStart = func(ctx context.Context, _ protocol.RunStartParams) (protocol.RunStartResult, error) {
		r, err := mock.front.PromptSecret(ctx, protocol.SecretPromptParams{Purpose: "git-token", Label: "Git token"})
		if err != nil || r.Provided || r.Value != "" {
			return protocol.RunStartResult{}, fmt.Errorf("the refusal: %+v %v", r, err)
		}
		return protocol.RunStartResult{RunID: "r-1", SessionID: "s-test"}, nil
	}
	mock.specExport = func(context.Context, protocol.SpecExportParams) (protocol.SpecExportResult, error) {
		return protocol.SpecExportResult{Format: protocol.FormatEnv, Revision: 1, FileName: "kube-dc-init.draft.env",
			Content: "# " + typed + "\nCLUSTER_NAME=demo\n", DroppedKeys: []string{}}, nil
	}
	c := connect(t, backend)
	c.open(true)
	c.call(1, protocol.MethodRunStart, protocol.RunStartParams{PlanHash: "sha256:plan"})
	p := c.next()
	answer, _ := json.Marshal(protocol.SecretPromptResult{Provided: false, Value: typed})
	c.write(`{"jsonrpc":"2.0","id":` + string(p.ID) + `,"result":` + string(answer) + `}`)
	c.result(c.next(), 1, nil)
	c.call(2, protocol.MethodSpecExport, protocol.SpecExportParams{Format: protocol.FormatEnv})
	line := c.line()
	if strings.Contains(line, typed) {
		t.Fatalf("the declined value went out: %s", line)
	}
	if e := c.failure(mustDecode(t, line), 2, protocol.CodeBlocked); e.Data == nil || e.Data.Reason != "redacted-content" {
		t.Fatalf("got %+v", e)
	}
}

// Sol round 16: a value in an answer that is not a valid result, such as a
// decline whose "provided" a serializer left out, is registered too.
func TestValueInAnInvalidAnswerIsRegistered(t *testing.T) {
	const typed = "malformed-decline-0123456789"
	m := protocol.Message{Result: json.RawMessage(`{"value":"` + typed + `"}`)}
	if got := secretValueOf(m); got != typed {
		t.Fatalf("got %q", got)
	}
	for _, raw := range []string{``, `null`, `[]`, `{"value":7}`, `"x"`} {
		if got := secretValueOf(protocol.Message{Result: json.RawMessage(raw)}); got != "" {
			t.Fatalf("%s: got %q", raw, got)
		}
	}
}
