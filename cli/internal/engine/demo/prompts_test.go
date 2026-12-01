package demo_test

import (
	"bytes"
	"encoding/json"
	"strings"
	"sync"
	"testing"

	"github.com/shalb/kube-dc/cli/internal/bootstrap/clusterinit"
	"github.com/shalb/kube-dc/cli/internal/engine/demo"
	"github.com/shalb/kube-dc/cli/internal/engine/demo/demotest"
	"github.com/shalb/kube-dc/cli/internal/engine/protocol"
	"github.com/shalb/kube-dc/cli/internal/engine/server"
)

// The exit test of DT2.05, second half: a value shown once never appears in a
// log.line event, or in any other event, answer or prompt, or in the engine's
// diagnostics. Only the prompt.showOnce line that carries it has it. The same
// holds for the secret the person typed, which only their own answer has,
// and (DT2.07) for a credential in a settings file the front end imports,
// which only its own spec.import request has.
//
// There is no session journal before session.attach (DT4); what a journal
// holds is the session's events, and every event is checked here. Each golden
// transcript is replayed against an engine whose diagnostics are kept, so the
// recorded lines are also what the engine wrote this time.
func TestShownOnceAndTypedSecretsReachNoOtherLine(t *testing.T) {
	demotest.SkipWhereHashesDiffer(t)
	for _, rec := range demotest.Recordings {
		t.Run(rec.Name, func(t *testing.T) {
			diag := &lockedBuffer{}
			c, wait := demotest.StartLogging(t, demo.Options{Scenario: rec.Scenario}, diag)
			golden := demotest.Golden(t, rec.Name)
			demotest.Replay(t, c, golden, nil)
			if err := wait(); err != nil {
				t.Fatalf("the engine did not end cleanly: %v", err)
			}

			conv := read(t, golden)
			// For each secret, the transcript lines allowed to hold it.
			secrets := map[string]map[int]bool{}
			allow := func(value string, line int) {
				if secrets[value] == nil {
					secrets[value] = map[int]bool{}
				}
				secrets[value][line] = true
			}
			shown, imported := 0, 0
			for i, l := range golden {
				var m protocol.Message
				if err := json.Unmarshal(l.Text, &m); err != nil {
					t.Fatal(err)
				}
				switch {
				case !l.FromClient && m.Method == protocol.PromptShowOnce:
					var p protocol.ShowOncePromptParams
					decode(t, m.Params, &p)
					for _, it := range p.Items {
						if len(it.Value) < server.MinRedactedBytes {
							t.Fatalf("value %q is too short to be redacted; the demo must show values the engine can find", it.Label)
						}
						allow(it.Value, i)
					}
					shown++
				case l.FromClient && m.Method == protocol.MethodSpecImport:
					// A credential in a settings file is the front end's own
					// request; the engine refuses it and never repeats it.
					var p protocol.SpecImportParams
					decode(t, m.Params, &p)
					for _, line := range strings.Split(strings.ReplaceAll(p.Content, "\r\n", "\n"), "\n") {
						if k, v, ok := strings.Cut(line, "="); ok && v != "" && clusterinit.IsSecretConfigKey(k) {
							allow(v, i)
							imported++
						}
					}
				case l.FromClient && m.IsResponse() && conv.promptMethod(string(m.ID)) == protocol.PromptSecret:
					var r protocol.SecretPromptResult
					decode(t, m.Result, &r)
					if r.Provided {
						allow(r.Value, i)
					}
				}
			}
			wantShown := map[string]int{"success": 1, "failed": 1, "stopped": 1, "blocked": 0,
				"prompt-host-key": 0, "prompt-confirm": 1, "prompt-secret": 1, "prompt-show-once": 2, "spec-import": 0, "spec-export": 0}[rec.Name]
			if shown != wantShown {
				t.Fatalf("%d show-once prompts, want %d", shown, wantShown)
			}
			if wantImported := map[string]int{"spec-import": 1}[rec.Name]; imported != wantImported {
				t.Fatalf("%d credentials in imported settings files, want %d", imported, wantImported)
			}
			for value, carriers := range secrets {
				escaped, _ := json.Marshal(value)
				escaped = escaped[1 : len(escaped)-1]
				for i, l := range golden {
					if carriers[i] {
						continue
					}
					if bytes.Contains(l.Text, []byte(value)) || bytes.Contains(l.Text, escaped) {
						t.Errorf("line %d holds a secret that belongs only on the line that carried it:\n%s", i+1, l.Text)
					}
				}
				if strings.Contains(diag.String(), value) {
					t.Errorf("the diagnostics hold a secret:\n%s", diag.String())
				}
			}
			// Nothing had to be removed: the demo itself never put a secret
			// where it does not belong. The server's redaction is tested on
			// its own, with a session that does.
			for i, l := range golden {
				if bytes.Contains(l.Text, []byte(server.RedactedMarker)) {
					t.Errorf("line %d was redacted: %s", i+1, l.Text)
				}
			}
		})
	}
}

// What each prompt transcript says happened, checked on the recorded lines so
// that recording again cannot quietly change it: each prompt is refused and
// accepted, with the consequence the protocol gives each answer.
func TestPromptTranscriptsRefuseAndAccept(t *testing.T) {
	t.Run("prompt-host-key", func(t *testing.T) {
		conv := read(t, demotest.Golden(t, "prompt-host-key"))
		prompts := conv.prompts(protocol.PromptHostKey)
		if len(prompts) != 3 {
			t.Fatalf("%d host-key prompts, want a refused, a trusted and a wrongly trusted one", len(prompts))
		}
		refused := result[protocol.HostsDiscoverResult](t, conv, protocol.MethodHostsDiscover)
		if refused.Invocation != "discover-refused" || refused.Revision != 2 || refused.Hosts[0].Checks[0].Status != protocol.StatusUnknown {
			t.Fatalf("a refused key leaves the host untrusted: %+v", refused)
		}
		untrusted := conv.answersTo(protocol.MethodChecksRun)
		var before, after protocol.ReadinessReport
		decode(t, untrusted[0].Result, &before)
		decode(t, untrusted[1].Result, &after)
		if before.State != protocol.ReadinessUnresolved || after.State != protocol.ReadinessReady {
			t.Fatalf("the checks before and after trust: %s, %s", before.State, after.State)
		}
		var trusted protocol.HostsDiscoverResult
		decode(t, conv.answersTo(protocol.MethodHostsDiscover)[1].Result, &trusted)
		var key protocol.HostKeyPromptParams
		decode(t, prompts[1].Params, &key)
		if trusted.Revision != 3 || trusted.Hosts[0].State != protocol.HostObserved || trusted.Hosts[0].Facts.HostKey.FingerprintSHA256 != key.Key.FingerprintSHA256 {
			t.Fatalf("a trusted key is pinned and the host inspected with it: %+v", trusted)
		}
		trusts := conv.answersTo(protocol.MethodHostsTrust)
		wantCodes := []protocol.ErrorCode{protocol.CodeHostKeyMismatch, 0, protocol.CodeStale, protocol.CodeStale, 0}
		if len(trusts) != len(wantCodes) {
			t.Fatalf("%d hosts.trust answers", len(trusts))
		}
		for i, want := range wantCodes {
			if got := errorCode(trusts[i]); got != want {
				t.Errorf("hosts.trust %d: code %d, want %d", i+1, got, want)
			}
		}
		discoveries := conv.answersTo(protocol.MethodHostsDiscover)
		if len(discoveries) != 5 {
			t.Fatalf("%d discoveries", len(discoveries))
		}
		if errorCode(discoveries[2]) != protocol.CodeHostKeyMismatch {
			t.Fatalf("discovery of a host whose pin is another key: %+v", discoveries[2])
		}
		// Declared at its first pinned target again, the host has that pin
		// back: discovery trusts it without asking.
		var restored protocol.HostsDiscoverResult
		decode(t, discoveries[3].Result, &restored)
		if restored.Invocation != "discover-restored" || restored.Hosts[0].State != protocol.HostObserved ||
			restored.Hosts[0].Checks[0].Status != protocol.StatusPass {
			t.Fatalf("the restored pin: %+v", restored)
		}
		// A trust that names another fingerprint is refused and pins nothing.
		if discoveries[4].Error == nil || discoveries[4].Error.Code != protocol.CodeRefused || discoveries[4].Error.Data.Reason != "fingerprint-mismatch" {
			t.Fatalf("a trust of another fingerprint: %+v", discoveries[4])
		}
		lists := conv.answersTo(protocol.MethodHostsList)
		var last protocol.HostsListResult
		decode(t, lists[len(lists)-1].Result, &last)
		if last.Hosts[0].HostKeySHA256 != "" {
			t.Fatalf("a trust of another fingerprint pinned: %+v", last)
		}
	})

	t.Run("prompt-confirm", func(t *testing.T) {
		conv := read(t, demotest.Golden(t, "prompt-confirm"))
		starts := conv.answersTo(protocol.MethodRunStart)
		reasons := []string{"stale-plan", "declined", "plan-hash-mismatch", "", "stale-plan", ""}
		codes := []protocol.ErrorCode{protocol.CodeStale, protocol.CodeRefused, protocol.CodeRefused, protocol.CodeCancelled, protocol.CodeStale, 0}
		if len(starts) != len(codes) {
			t.Fatalf("%d run.start answers", len(starts))
		}
		for i := range codes {
			if errorCode(starts[i]) != codes[i] || (reasons[i] != "" && starts[i].Error.Data.Reason != reasons[i]) {
				t.Errorf("run.start %d: %+v, want %d %s", i+1, starts[i].Error, codes[i], reasons[i])
			}
		}
		confirms := conv.prompts(protocol.PromptConfirm)
		if len(confirms) != 5 {
			t.Fatalf("%d confirm prompts: the stale plan must be refused before any is sent", len(confirms))
		}
		var withdrawn protocol.PromptWithdrawnEvent
		w := conv.events(protocol.EventPromptWithdrawn, "")
		if len(w) != 1 {
			t.Fatalf("%d prompts withdrawn", len(w))
		}
		decode(t, w[0].Params, &withdrawn)
		if `"`+withdrawn.PromptID+`"` != string(confirms[2].ID) {
			t.Fatalf("withdrew %s, the cancelled run.start's prompt is %s", withdrawn.PromptID, confirms[2].ID)
		}
		// The approved plan is the one that runs, and only it.
		var approved protocol.ConfirmPromptParams
		decode(t, confirms[4].Params, &approved)
		run := result[protocol.RunStatus](t, conv, protocol.MethodRunStatus)
		if run.PlanHash != approved.PlanHash || run.State != protocol.RunSucceeded || len(conv.events(protocol.EventRunFinished, "")) != 1 {
			t.Fatalf("the run: %+v, approved %s", run, approved.PlanHash)
		}
	})

	t.Run("prompt-secret", func(t *testing.T) {
		conv := read(t, demotest.Golden(t, "prompt-secret"))
		finished := conv.finished(t)
		if len(finished) != 3 || finished[0].State != protocol.RunCancelled || finished[1].State != protocol.RunCancelled || finished[2].State != protocol.RunSucceeded {
			t.Fatalf("runs: %+v", finished)
		}
		if !strings.Contains(finished[0].Message, "no GitHub token") {
			t.Errorf("a declined token: %q", finished[0].Message)
		}
		status := conv.answersTo(protocol.MethodRunStatus)
		var declined protocol.RunStatus
		decode(t, status[0].Result, &declined)
		for _, st := range declined.Steps {
			if st.ID == "create-repo" && st.Status != protocol.StepPending {
				t.Fatalf("a run without the token started %s", st.ID)
			}
		}
		secrets := conv.prompts(protocol.PromptSecret)
		w := conv.events(protocol.EventPromptWithdrawn, "")
		var withdrawn protocol.PromptWithdrawnEvent
		if len(secrets) != 3 || len(w) != 1 {
			t.Fatalf("%d secret prompts, %d withdrawn", len(secrets), len(w))
		}
		decode(t, w[0].Params, &withdrawn)
		if `"`+withdrawn.PromptID+`"` != string(secrets[1].ID) || conv.index(protocol.EventPromptWithdrawn) > conv.indexOf(protocol.EventRunFinished, 1) {
			t.Fatal("run.cancel withdraws the prompt of the run it stops, before run.finished")
		}
	})

	t.Run("prompt-show-once", func(t *testing.T) {
		conv := read(t, demotest.Golden(t, "prompt-show-once"))
		finished := conv.finished(t)
		if len(finished) != 2 || finished[0].State != protocol.RunCancelled || !strings.Contains(finished[0].Message, "not confirmed as saved") ||
			finished[1].State != protocol.RunCancelled {
			t.Fatalf("runs: %+v", finished)
		}
		if len(conv.events(protocol.EventPromptWithdrawn, "")) != 0 {
			t.Fatal("a show-once prompt was withdrawn")
		}
		// The cancelled run waited for the person to save the shares.
		shown := conv.prompts(protocol.PromptShowOnce)
		if len(shown) != 2 || conv.sentAt[string(shown[1].ID)] > conv.indexOf(protocol.EventRunFinished, 1) {
			t.Fatal("the second run ended before its shares were saved")
		}
	})
}

// lockedBuffer collects diagnostics from any goroutine.
type lockedBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *lockedBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *lockedBuffer) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

func errorCode(m protocol.Message) protocol.ErrorCode {
	if m.Error == nil {
		return 0
	}
	return m.Error.Code
}

// prompts are the engine's prompts of method, in order.
func (c *conversation) prompts(method string) []protocol.Message {
	var out []protocol.Message
	for _, m := range c.lines {
		if m.IsRequest() && m.Method == method {
			out = append(out, m)
		}
	}
	return out
}

// promptMethod is the method of the engine's prompt with id.
func (c *conversation) promptMethod(id string) string {
	for _, m := range c.lines {
		if m.IsRequest() && string(m.ID) == id {
			return m.Method
		}
	}
	return ""
}

// answersTo are the engine's answers to every request of method, in order.
func (c *conversation) answersTo(method string) []protocol.Message {
	var out []protocol.Message
	for _, m := range c.lines {
		if m.IsResponse() && c.requests[string(m.ID)] == method {
			out = append(out, m)
		}
	}
	return out
}

// indexOf is the transcript index of the n-th (from 0) event of method.
func (c *conversation) indexOf(method string, n int) int {
	for i, m := range c.lines {
		if m.Method == method && m.IsNotification() {
			if n == 0 {
				return c.order[i]
			}
			n--
		}
	}
	return -1
}

func (c *conversation) finished(t *testing.T) []protocol.RunFinishedEvent {
	t.Helper()
	var out []protocol.RunFinishedEvent
	for _, m := range c.events(protocol.EventRunFinished, "") {
		var f protocol.RunFinishedEvent
		decode(t, m.Params, &f)
		out = append(out, f)
	}
	return out
}
