package demo_test

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/shalb/kube-dc/cli/internal/engine/demo"
	"github.com/shalb/kube-dc/cli/internal/engine/demo/demotest"
	"github.com/shalb/kube-dc/cli/internal/engine/protocol"
)

// slow keeps a run waiting before its next step for longer than any test.
const slow = time.Hour

// opened is a demo engine for scenario after engine.initialize. A front end
// with prompts has a person who agrees to every one.
func opened(t *testing.T, o demo.Options, prompts bool) (*demotest.Conn, func() error) {
	t.Helper()
	c, wait := demotest.StartWith(t, o)
	c.Read() // engine.hello
	client := demotest.Client
	client.Prompts = prompts
	init, _ := c.Call(1, protocol.MethodInitialize, protocol.InitializeParams{Protocol: protocol.Current, Client: client})
	demotest.Result[protocol.InitializeResult](t, init)
	if prompts {
		c.Answers = demotest.Accept()
	}
	return c, wait
}

func code(t *testing.T, m protocol.Message, want protocol.ErrorCode, reason string) {
	t.Helper()
	if m.Error == nil || m.Error.Code != want || (reason != "" && (m.Error.Data == nil || m.Error.Data.Reason != reason)) {
		t.Fatalf("want error %d (%s), got %+v", want, reason, m)
	}
}

func planOf(t *testing.T, c *demotest.Conn, id int) protocol.PlanPreview {
	t.Helper()
	m, _ := c.Call(id, protocol.MethodPlanPreview, protocol.PlanPreviewParams{})
	return demotest.Result[protocol.PlanPreview](t, m)
}

func shutdown(t *testing.T, c *demotest.Conn, wait func() error) {
	t.Helper()
	c.Call(99, protocol.MethodShutdown, protocol.ShutdownParams{})
	c.Ended()
	if err := wait(); err != nil {
		t.Fatalf("the engine did not end cleanly: %v", err)
	}
}

func TestNewRefusesAnUnknownScenario(t *testing.T) {
	if _, err := demo.New(demo.Options{Scenario: "unknown"}); err == nil || !strings.Contains(err.Error(), "success, blocked, failed, stopped") {
		t.Fatalf("got %v", err)
	}
}

// A run starts only for the plan the caller reviewed, and one at a time; a
// cancelled run ends with run.finished and frees the session for the next.
func TestRunStartAndCancel(t *testing.T) {
	c, wait := opened(t, demo.Options{Scenario: "success", Pace: slow}, true)
	plan := planOf(t, c, 2)

	m, _ := c.Call(3, protocol.MethodRunStart, protocol.RunStartParams{PlanHash: "sha256:0000"})
	code(t, m, protocol.CodeStale, "stale-plan")

	m, _ = c.Call(4, protocol.MethodRunStart, protocol.RunStartParams{PlanHash: plan.PlanHash})
	run := demotest.Result[protocol.RunStartResult](t, m)
	if run.RunID != "r-1" || run.SessionID != "s-1" {
		t.Fatalf("run.start: %+v", run)
	}
	// The run waits before its first step; it has announced its steps.
	c.Until(protocol.EventLogLine)
	m, _ = c.Call(5, protocol.MethodRunStart, protocol.RunStartParams{PlanHash: plan.PlanHash})
	code(t, m, protocol.CodeBusy, "run-active")

	m, _ = c.Call(6, protocol.MethodRunCancel, protocol.RunRef{RunID: run.RunID})
	if st := demotest.Result[protocol.RunStatus](t, m); st.RunID != "r-1" {
		t.Fatalf("run.cancel: %+v", st)
	}
	finished, _ := c.Until(protocol.EventRunFinished)
	var f protocol.RunFinishedEvent
	if err := jsonInto(finished.Params, &f); err != nil || f.State != protocol.RunCancelled || !strings.HasPrefix(f.Message, "Cancelled — ") {
		t.Fatalf("run.finished: %+v %v", f, err)
	}
	m, _ = c.Call(7, protocol.MethodRunStatus, protocol.RunRef{RunID: run.RunID})
	st := demotest.Result[protocol.RunStatus](t, m)
	if st.State != protocol.RunCancelled || st.LastSeq != f.Seq || st.FinishedAt == nil || st.Steps[0].Status != protocol.StepPending {
		t.Fatalf("run.status after cancel: %+v", st)
	}

	m, _ = c.Call(8, protocol.MethodRunStatus, protocol.RunRef{RunID: "r-9"})
	code(t, m, protocol.CodeNotFound, "unknown-run")
	m, _ = c.Call(9, protocol.MethodRunStart, protocol.RunStartParams{PlanHash: plan.PlanHash})
	if next := demotest.Result[protocol.RunStartResult](t, m); next.RunID != "r-2" {
		t.Fatalf("the next run: %+v", next)
	}
	c.Until(protocol.EventLogLine)
	shutdown(t, c, wait)
}

// A front end that goes away during a run ends the engine cleanly: the run
// stops with its connection.
func TestRunStopsWithItsConnection(t *testing.T) {
	c, wait := opened(t, demo.Options{Scenario: "failed", Pace: slow}, true)
	plan := planOf(t, c, 2)
	m, _ := c.Call(3, protocol.MethodRunStart, protocol.RunStartParams{PlanHash: plan.PlanHash})
	demotest.Result[protocol.RunStartResult](t, m)
	c.Until(protocol.EventLogLine)
	c.Close()
	c.Ended()
	if err := wait(); err != nil {
		t.Fatalf("a front end that closes its side is a clean end: %v", err)
	}
}

// The checks and the plan follow the draft: a draft whose host has no pin
// cannot be run and has another plan, and a draft with errors is not checked.
func TestChecksFollowTheDraft(t *testing.T) {
	c, wait := opened(t, demo.Options{Scenario: "success"}, false)
	before := planOf(t, c, 2)

	m, _ := c.Call(3, protocol.MethodHostsList, protocol.HostsListParams{})
	hosts := demotest.Result[protocol.HostsListResult](t, m)
	// A pin is kept only while the host's SSH target is unchanged.
	hosts.Hosts[0].SSHTarget, hosts.Hosts[0].HostKeySHA256 = "admin@server-1.example.test", ""
	m, _ = c.Call(4, protocol.MethodHostsSet, protocol.HostsSetParams{Revision: hosts.Revision, Hosts: hosts.Hosts})
	if set := demotest.Result[protocol.HostsListResult](t, m); set.Revision != 2 || set.Hosts[0].HostKeySHA256 != "" {
		t.Fatalf("hosts.set: %+v", set)
	}
	m, events := c.Call(5, protocol.MethodChecksRun, protocol.ChecksRunParams{Categories: []string{"host"}})
	report := demotest.Result[protocol.ReadinessReport](t, m)
	if report.Revision != 2 || report.State != protocol.ReadinessUnresolved || len(report.Findings) != 1 || len(events) != 1 {
		t.Fatalf("checks.run on a draft without a pin: %+v (%d events)", report, len(events))
	}
	if f := report.Findings[0]; f.ID != "host.server-1.host-key" || f.Status != protocol.StatusUnknown || f.NextAction == "" {
		t.Fatalf("the finding: %+v", f)
	}
	after := planOf(t, c, 6)
	if after.PlanHash == before.PlanHash || after.Revision != 2 {
		t.Fatal("the plan hash does not cover the host's pin")
	}
	m, _ = c.Call(7, protocol.MethodRunStart, protocol.RunStartParams{PlanHash: before.PlanHash})
	code(t, m, protocol.CodeStale, "stale-plan")
	m, _ = c.Call(8, protocol.MethodRunStart, protocol.RunStartParams{PlanHash: after.PlanHash})
	code(t, m, protocol.CodeBlocked, "checks-blocked")

	m, _ = c.Call(9, protocol.MethodSpecSet, protocol.SpecSetParams{Revision: 2, Changes: []protocol.FieldChange{{ID: "basics.domain", Value: ""}}})
	if st := demotest.Result[protocol.SpecState](t, m); st.Valid {
		t.Fatal("a draft without a domain is valid")
	}
	m, _ = c.Call(10, protocol.MethodChecksRun, protocol.ChecksRunParams{})
	code(t, m, protocol.CodeBlocked, "draft-invalid")
	m, _ = c.Call(11, protocol.MethodPlanPreview, protocol.PlanPreviewParams{})
	code(t, m, protocol.CodeBlocked, "draft-invalid")

	m, _ = c.Call(12, protocol.MethodHostsDiscover, protocol.HostsDiscoverParams{HostIDs: []string{"server-9"}})
	code(t, m, protocol.CodeNotFound, "unknown-host")
	shutdown(t, c, wait)
}

// An agent's front end, which asks no person, can read, inspect and check
// without asking anyone, but it cannot approve: discovery of a host without a
// pin offers nothing and leaves the host untrusted, hosts.trust is refused,
// and so is run.start, before anything runs.
func TestAFrontEndWithoutPromptsCannotApprove(t *testing.T) {
	c, wait := opened(t, demo.Options{Scenario: "success"}, false)
	plan := planOf(t, c, 2)
	m, events := c.Call(3, protocol.MethodRunStart, protocol.RunStartParams{PlanHash: plan.PlanHash})
	code(t, m, protocol.CodeRefused, "no-person-to-ask")
	if len(events) != 0 {
		t.Fatalf("a refused run.start sent %+v", events)
	}

	m, _ = c.Call(4, protocol.MethodHostsList, protocol.HostsListParams{})
	hosts := demotest.Result[protocol.HostsListResult](t, m)
	hosts.Hosts[0].SSHTarget, hosts.Hosts[0].HostKeySHA256 = "admin@server-1.example.test", ""
	m, _ = c.Call(5, protocol.MethodHostsSet, protocol.HostsSetParams{Revision: hosts.Revision, Hosts: hosts.Hosts})
	demotest.Result[protocol.HostsListResult](t, m)
	m, events = c.Call(6, protocol.MethodHostsDiscover, protocol.HostsDiscoverParams{})
	found := demotest.Result[protocol.HostsDiscoverResult](t, m)
	for _, e := range events {
		if e.IsRequest() {
			t.Fatalf("discovery asked a front end without prompts: %+v", e)
		}
	}
	if found.Revision != 2 || found.Hosts[0].Checks[0].Status != protocol.StatusUnknown {
		t.Fatalf("an untrusted host after discovery: %+v", found)
	}
	m, _ = c.Call(7, protocol.MethodHostsTrust, protocol.HostsTrustParams{Revision: 2, HostID: "server-1", SSHTarget: "admin@server-1.example.test",
		FingerprintSHA256: found.Hosts[0].Facts.HostKey.FingerprintSHA256})
	code(t, m, protocol.CodeRefused, "no-person-to-ask")
	m, _ = c.Call(8, protocol.MethodHostsList, protocol.HostsListParams{})
	if after := demotest.Result[protocol.HostsListResult](t, m); after.Revision != 2 || after.Hosts[0].HostKeySHA256 != "" {
		t.Fatalf("a key was pinned without a person: %+v", after)
	}
	shutdown(t, c, wait)
}

func jsonInto(raw []byte, into any) error { return json.Unmarshal(raw, into) }

// Two run.start requests sent together: one starts the run, the other is
// refused as busy or starts the next run once the first has ended. Neither is
// ever answered with a run that does not exist.
func TestConcurrentRunStartsNeverAnswerAnEmptyRun(t *testing.T) {
	c, wait := opened(t, demo.Options{Scenario: "success"}, true)
	plan := planOf(t, c, 2)
	id := 10
	for round := 0; round < 40; round++ {
		a, b := id, id+1
		id += 2
		for _, n := range []int{a, b} {
			line, err := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": n, "method": protocol.MethodRunStart, "params": protocol.RunStartParams{PlanHash: plan.PlanHash}})
			if err != nil {
				t.Fatal(err)
			}
			c.Send(line)
		}
		answers, finished, started := 0, 0, 0
		for answers < 2 || finished < started {
			var m protocol.Message
			if err := json.Unmarshal(c.Read(), &m); err != nil {
				t.Fatal(err)
			}
			switch {
			case c.Answer(m):
				// A prompt of either request or of a run.
			case m.IsResponse():
				answers++
				if m.Error != nil {
					code(t, m, protocol.CodeBusy, "run-active")
					continue
				}
				if r := demotest.Result[protocol.RunStartResult](t, m); r.RunID == "" || r.SessionID != "s-1" {
					t.Fatalf("round %d: run.start answered %+v", round, r)
				}
				started++
			case m.Method == protocol.EventRunFinished:
				finished++
			}
		}
	}
	shutdown(t, c, wait)
}

// An earlier run of the session can still be read after the next one has
// started.
func TestEarlierRunsStayReadable(t *testing.T) {
	c, wait := opened(t, demo.Options{Scenario: "failed"}, true)
	plan := planOf(t, c, 2)
	for i, want := range []string{"r-1", "r-2"} {
		m, _ := c.Call(3+i, protocol.MethodRunStart, protocol.RunStartParams{PlanHash: plan.PlanHash})
		if r := demotest.Result[protocol.RunStartResult](t, m); r.RunID != want {
			t.Fatalf("run %d is %s", i+1, r.RunID)
		}
		c.Until(protocol.EventRunFinished)
	}
	m, _ := c.Call(5, protocol.MethodRunStatus, protocol.RunRef{RunID: "r-1"})
	if st := demotest.Result[protocol.RunStatus](t, m); st.RunID != "r-1" || st.State != protocol.RunFailed {
		t.Fatalf("run.status r-1: %+v", st)
	}
	shutdown(t, c, wait)
}

// The demo draft does not read the engine host's home directory: with the
// fleet path cleared, the default path and the input hash are the same
// whatever HOME is.
func TestDemoDraftIgnoresTheHostsHome(t *testing.T) {
	hash := func(home string) string {
		t.Setenv("HOME", home)
		t.Setenv("USERPROFILE", home)
		c, wait := opened(t, demo.Options{Scenario: "success"}, false)
		m, _ := c.Call(2, protocol.MethodSpecSet, protocol.SpecSetParams{Revision: 1, Changes: []protocol.FieldChange{{ID: "fleet.repo", Value: ""}}})
		st := demotest.Result[protocol.SpecState](t, m)
		if !st.Valid || st.InputHash == "" {
			t.Fatalf("a demo draft with no fleet path: %+v", st)
		}
		shutdown(t, c, wait)
		return st.InputHash
	}
	if a, b := hash(t.TempDir()), hash(t.TempDir()); a != b {
		t.Fatalf("the input hash follows HOME: %s, %s", a, b)
	}
}

// Discovery reads each host's pin as it is when it reaches that host. A key
// trusted for the second host while the first host's prompt waits counts:
// the second host's other key is a mismatch, never offered.
func TestDiscoveryReadsEachHostsPinWhenItGetsThere(t *testing.T) {
	c, wait := opened(t, demo.Options{Scenario: "success"}, true)
	m, _ := c.Call(2, protocol.MethodHostsList, protocol.HostsListParams{})
	hosts := demotest.Result[protocol.HostsListResult](t, m)
	hosts.Hosts[0].SSHTarget, hosts.Hosts[0].HostKeySHA256 = "admin@server-1.example.test", ""
	hosts.Hosts = append(hosts.Hosts, protocol.Host{ID: "agent-1", SSHTarget: "admin@agent-1.example.test", Role: protocol.RoleAgent})
	m, _ = c.Call(3, protocol.MethodHostsSet, protocol.HostsSetParams{Revision: hosts.Revision, Hosts: hosts.Hosts})
	set := demotest.Result[protocol.HostsListResult](t, m)

	c.Request(4, protocol.MethodHostsDiscover, protocol.HostsDiscoverParams{})
	first, _ := c.Prompt(protocol.PromptHostKey)
	var p protocol.HostKeyPromptParams
	if err := json.Unmarshal(first.Params, &p); err != nil || p.HostID != "server-1" {
		t.Fatalf("the first prompt: %+v %v", p, err)
	}
	m, _ = c.Call(5, protocol.MethodHostsTrust, protocol.HostsTrustParams{Revision: set.Revision, HostID: "agent-1",
		SSHTarget: "admin@agent-1.example.test", FingerprintSHA256: demotest.OtherKey})
	demotest.Result[protocol.HostsListResult](t, m)
	c.Answers.HostKey = func(p protocol.HostKeyPromptParams) protocol.HostKeyPromptResult {
		t.Errorf("%s's key was offered although it has another pin", p.HostID)
		return protocol.HostKeyPromptResult{Trust: false, FingerprintSHA256: p.Key.FingerprintSHA256}
	}
	c.Reply(first, protocol.HostKeyPromptResult{Trust: false, FingerprintSHA256: p.Key.FingerprintSHA256})
	m, events := c.AnswerTo(4)
	for _, e := range events {
		if e.IsRequest() {
			t.Fatalf("agent-1's other key was offered: %+v", e)
		}
	}
	if m.Error == nil || m.Error.Code != protocol.CodeHostKeyMismatch || !strings.Contains(m.Error.Message, "presented host key") {
		t.Fatalf("want discovery's mismatch for agent-1, got %+v", m)
	}
	shutdown(t, c, wait)
}
