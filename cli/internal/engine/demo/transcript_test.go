package demo_test

import (
	"bytes"
	"encoding/json"
	"flag"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/shalb/kube-dc/cli/internal/bootstrap/setupdemo"
	"github.com/shalb/kube-dc/cli/internal/engine/demo"
	"github.com/shalb/kube-dc/cli/internal/engine/demo/demotest"
	"github.com/shalb/kube-dc/cli/internal/engine/protocol"
)

var update = flag.Bool("update", false, "record the golden transcripts again from the scripted front end")

// The exit test of DT2.04: each scenario replays from its golden transcript
// byte for byte. The front end sends each recorded request only after every
// line before it has arrived, and every line the engine sends must be the
// recorded one, in the recorded order. The engine must then end cleanly.
//
// DT2.05 adds the prompts: the four scenarios now approve the plan, give the
// Git token and save the unseal shares, and one recording per prompt refuses
// it and accepts it (demotest.Recordings).
func TestGoldenTranscripts(t *testing.T) {
	demotest.SkipWhereHashesDiffer(t)
	for _, rec := range demotest.Recordings {
		t.Run(rec.Name, func(t *testing.T) {
			if *update {
				if err := os.MkdirAll(demotest.Dir(), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(demotest.Path(rec.Name), demotest.RecordOf(t, rec).Format(), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			golden := demotest.Golden(t, rec.Name)
			c, wait := demotest.Start(t, rec.Scenario)
			demotest.Replay(t, c, golden, nil)
			if err := wait(); err != nil {
				t.Fatalf("the engine did not end cleanly: %v", err)
			}
		})
	}
}

// The golden transcripts are what the scripted front end produces today, so
// a change to the script cannot leave a stale transcript in place.
func TestGoldenTranscriptsAreTheScriptsConversation(t *testing.T) {
	demotest.SkipWhereHashesDiffer(t)
	for _, rec := range demotest.Recordings {
		t.Run(rec.Name, func(t *testing.T) {
			want, err := os.ReadFile(demotest.Path(rec.Name))
			if err != nil {
				t.Fatal(err)
			}
			for run := 0; run < 2; run++ {
				if got := demotest.RecordOf(t, rec).Format(); !bytes.Equal(got, want) {
					t.Fatalf("run %d of the script differs from %s; record it again with -update and review the difference", run+1, demotest.Path(rec.Name))
				}
			}
		})
	}
}

// What each golden transcript says happened. Recording again cannot quietly
// change a scenario's outcome: these facts are checked on the recorded
// lines, not taken from the code that wrote them.
func TestGoldenTranscriptsTellEachScenario(t *testing.T) {
	for _, scenario := range setupdemo.Scenarios {
		t.Run(scenario, func(t *testing.T) {
			conv := read(t, demotest.Golden(t, scenario))

			var hello protocol.Hello
			decode(t, conv.lines[0].Params, &hello)
			if hello.Engine.Mode != protocol.ModeDemo || hello.Engine.Scenario != scenario || hello.Protocol != protocol.Current {
				t.Fatalf("hello: %+v", hello)
			}
			spec := result[protocol.SpecState](t, conv, protocol.MethodSpecGet)
			if !spec.Valid || spec.Revision != 1 || !strings.HasPrefix(spec.InputHash, "sha256:") {
				t.Fatalf("the demo draft must start valid at revision 1: %+v", spec)
			}
			report := result[protocol.ReadinessReport](t, conv, protocol.MethodChecksRun)
			if report.Revision != 1 || report.Invocation != "checks-1" || report.InputHash != spec.InputHash {
				t.Fatalf("readiness report: %+v", report)
			}
			if got := conv.events(protocol.EventCheckResult, "checks.run"); len(got) != len(report.Findings) {
				t.Fatalf("%d check.result events for %d findings", len(got), len(report.Findings))
			}
			plan := result[protocol.PlanPreview](t, conv, protocol.MethodPlanPreview)
			if plan.PlanHash != report.PlanHash || plan.InputHash != spec.InputHash || len(plan.Stages) == 0 {
				t.Fatalf("the plan is not the one that was checked: %+v", plan)
			}

			start := conv.answer(protocol.MethodRunStart)
			if scenario == "blocked" {
				if report.State != protocol.ReadinessBlocked || report.BlockedCount == 0 {
					t.Fatalf("blocked scenario: the checks do not block: %+v", report)
				}
				if start.Error == nil || start.Error.Code != protocol.CodeBlocked {
					t.Fatalf("blocked scenario: run.start was not refused as blocked: %+v", start)
				}
				if len(conv.events(protocol.EventStepPlanned, "")) != 0 {
					t.Fatal("blocked scenario: a run started")
				}
				return
			}
			if report.State != protocol.ReadinessReady || report.BlockedCount != 0 {
				t.Fatalf("%s: the checks must pass: %+v", scenario, report)
			}
			run := result[protocol.RunStartResult](t, conv, protocol.MethodRunStart)
			// The answer to run.start is on the wire before the run's events.
			if conv.index(protocol.EventStepPlanned) < conv.answerIndex(protocol.MethodRunStart) {
				t.Fatal("a run event came before the answer that names the run")
			}
			var finished protocol.RunFinishedEvent
			decode(t, conv.events(protocol.EventRunFinished, "")[0].Params, &finished)
			status := result[protocol.RunStatus](t, conv, protocol.MethodRunStatus)
			if finished.RunID != run.RunID || status.LastSeq != finished.Seq || status.State != finished.State || status.FinishedAt == nil {
				t.Fatalf("run.status %+v does not end where run.finished %+v does", status, finished)
			}
			verify := -1
			for i, st := range status.Steps {
				if strings.HasPrefix(st.ID, "verify-") && verify < 0 {
					verify = i
				}
			}
			if verify < 0 {
				t.Fatal("the plan has no verification stage")
			}
			for i, st := range status.Steps {
				want := protocol.StepSucceeded
				switch {
				case scenario == "failed" && i == verify:
					want = protocol.StepFailed
				case (scenario == "failed" || scenario == "stopped") && i > verify, scenario == "stopped" && i == verify:
					want = protocol.StepPending
				}
				if st.Status != want {
					t.Fatalf("%s: step %s is %s, want %s", scenario, st.ID, st.Status, want)
				}
			}
			wantState, wantMessage := map[string]protocol.RunState{"success": protocol.RunSucceeded, "failed": protocol.RunFailed, "stopped": protocol.RunCancelled}[scenario], map[string]string{
				"success": "Ready", "failed": "Failed", "stopped": "Stopped"}[scenario]
			if finished.State != wantState || !strings.HasPrefix(finished.Message, wantMessage+" — ") {
				t.Fatalf("%s: run.finished %+v", scenario, finished)
			}
		})
	}
}

// Every event of a golden transcript is numbered from 1 without a gap, in
// the order of the lines, and its time never goes back.
func TestGoldenTranscriptsNumberAndStampEvents(t *testing.T) {
	for _, rec := range demotest.Recordings {
		t.Run(rec.Name, func(t *testing.T) {
			conv := read(t, demotest.Golden(t, rec.Name))
			var seq int64
			last := demo.Epoch
			for _, m := range conv.lines {
				if method, _ := protocol.Lookup(m.Method); !m.IsNotification() || !method.Sequenced() {
					continue
				}
				var h protocol.EventHeader
				decode(t, m.Params, &h)
				if h.Seq != seq+1 {
					t.Fatalf("event %s has seq %d after %d", m.Method, h.Seq, seq)
				}
				if h.At.Before(last) || h.At.Location() != time.UTC {
					t.Fatalf("event %d is stamped %s after %s", h.Seq, h.At, last)
				}
				seq, last = h.Seq, h.At
			}
		})
	}
}

// conversation is a transcript decoded, with the requests the front end sent.
type conversation struct {
	lines    []protocol.Message // the engine's lines, in order
	requests map[string]string  // request id to method
	order    []int              // for each engine line, its index in the transcript
	sentAt   map[string]int     // request id to its index in the transcript
}

func read(t *testing.T, tr demotest.Transcript) *conversation {
	t.Helper()
	conv := &conversation{requests: map[string]string{}, sentAt: map[string]int{}}
	for i, l := range tr {
		var m protocol.Message
		if err := json.Unmarshal(l.Text, &m); err != nil {
			t.Fatalf("line %d is not a message: %s", i+1, l.Text)
		}
		if l.FromClient {
			conv.requests[string(m.ID)] = m.Method
			conv.sentAt[string(m.ID)] = i
			continue
		}
		conv.lines = append(conv.lines, m)
		conv.order = append(conv.order, i)
	}
	return conv
}

func (c *conversation) answer(method string) protocol.Message {
	for _, m := range c.lines {
		if m.IsResponse() && c.requests[string(m.ID)] == method {
			return m
		}
	}
	return protocol.Message{}
}

func (c *conversation) answerIndex(method string) int {
	for i, m := range c.lines {
		if m.IsResponse() && c.requests[string(m.ID)] == method {
			return c.order[i]
		}
	}
	return -1
}

func (c *conversation) index(method string) int {
	for i, m := range c.lines {
		if m.Method == method {
			return c.order[i]
		}
	}
	return -1
}

// events are the engine's events of method, of one source for check.result.
func (c *conversation) events(method, source string) []protocol.Message {
	var out []protocol.Message
	for _, m := range c.lines {
		if m.Method != method || !m.IsNotification() {
			continue
		}
		if source != "" {
			var e protocol.CheckResultEvent
			if json.Unmarshal(m.Params, &e) != nil || e.Source != source {
				continue
			}
		}
		out = append(out, m)
	}
	return out
}

func result[T any](t *testing.T, c *conversation, method string) T {
	t.Helper()
	m := c.answer(method)
	if m.ID == nil {
		t.Fatalf("no answer to %s", method)
	}
	return demotest.Result[T](t, m)
}

func decode(t *testing.T, raw json.RawMessage, into any) {
	t.Helper()
	if err := json.Unmarshal(raw, into); err != nil {
		t.Fatal(err)
	}
}
