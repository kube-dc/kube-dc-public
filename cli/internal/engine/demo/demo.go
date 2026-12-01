// Package demo is the demo engine: the `kube-dc bootstrap setup demo`
// scenarios served over the engine protocol, with no servers. A front end
// built against it sees what the terminal demo shows: the same draft, the
// same findings, the same plan and the same outcome of a run.
//
// The draft is the install form's service layer (internal/engine/draft),
// started from the terminal demo's settings. Checks, the plan and the run
// come from the terminal demo's own coordinator (internal/bootstrap/setupdemo).
// Nothing here reaches a host, Git or a cluster.
//
// Everything a demo engine sends is decided by the requests it reads: session
// and run IDs are counters, and its clock is a Clock that moves only when a
// simulated step takes time. The same requests, each sent after the answer
// and events before it have arrived, give the same lines, byte for byte. The
// golden transcripts in testdata/transcripts hold this to account.
package demo

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/shalb/kube-dc/cli/internal/bootstrap/clusterinit"
	"github.com/shalb/kube-dc/cli/internal/bootstrap/formspec"
	"github.com/shalb/kube-dc/cli/internal/bootstrap/setup"
	"github.com/shalb/kube-dc/cli/internal/bootstrap/setupdemo"
	"github.com/shalb/kube-dc/cli/internal/engine/draft"
	"github.com/shalb/kube-dc/cli/internal/engine/protocol"
	"github.com/shalb/kube-dc/cli/internal/engine/server"
)

// Epoch is where a demo engine's clock starts.
var Epoch = time.Date(2026, 1, 5, 9, 0, 0, 0, time.UTC)

// StepTime is how far the clock moves while one simulated step runs.
const StepTime = 30 * time.Second

// Home is the home directory a demo draft takes the engine host to have, so
// that a draft whose fleet path is empty gets the same default path, and the
// same input hash, on every machine. It is never read.
const Home = "/home/demo"

// host is what a demo draft reads from the engine host instead of the real
// one: no environment, and Home.
var host = draft.Host{Getenv: func(string) string { return "" }, Home: func() (string, error) { return Home, nil }}

// Banner is the log line a demo run starts with. The terminal demo shows the
// same sentence over its result.
const Banner = "SIMULATED · No host or cluster was changed."

// Clock is the demo engine's time. It starts at Epoch and moves only when
// Advance is called, so what it stamps does not depend on how fast the
// engine or its front end is.
type Clock struct {
	mu sync.Mutex
	t  time.Time
}

// NewClock returns a clock at start.
func NewClock(start time.Time) *Clock { return &Clock{t: start.UTC()} }

// Now returns the clock's time.
func (c *Clock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

// Advance moves the clock on by d.
func (c *Clock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(d)
}

// Options configures a Backend.
type Options struct {
	// Scenario is one of setupdemo.Scenarios.
	Scenario string
	// Pace is how long a run waits, in real time, before each step, so that
	// a person can watch it. It does not change what is sent: the clock
	// moves by StepTime per step whatever the pace. Zero runs at once.
	Pace time.Duration
}

// Backend opens demo sessions. One Backend is one engine process: its
// sessions share the scenario, the clock and the coordinator.
type Backend struct {
	scenario string
	pace     time.Duration
	clock    *Clock
	coord    *setupdemo.Coordinator

	mu     sync.Mutex
	opened int
}

// New returns a Backend for o.Scenario. Close it when the engine ends: the
// coordinator keeps its fixture files in a temporary directory.
func New(o Options) (*Backend, error) {
	if !setupdemo.ValidScenario(o.Scenario) {
		return nil, fmt.Errorf("demo scenario %q is not one of %s", o.Scenario, strings.Join(setupdemo.Scenarios, ", "))
	}
	clock := NewClock(Epoch)
	coord, err := setupdemo.NewCoordinatorWithClock(clock.Now)
	if err != nil {
		return nil, err
	}
	return &Backend{scenario: o.Scenario, pace: o.Pace, clock: clock, coord: coord}, nil
}

// Close removes the coordinator's fixture files.
func (b *Backend) Close() error { return b.coord.Close() }

// Scenario is the scenario this backend serves, for engine.hello.
func (b *Backend) Scenario() string { return b.scenario }

// Now is the backend's clock, for server.Options.Now.
func (b *Backend) Now() time.Time { return b.clock.Now() }

// InitialState is the draft a demo session starts from: the terminal demo's
// form as `kube-dc bootstrap setup demo` opens it.
func InitialState() *formspec.State {
	st := formspec.InitialState(setupdemo.InitialOptions())
	setupdemo.SeedHosts(st)
	return st
}

// Open starts a session. Sessions are named s-1, s-2 and so on, in the order
// they are opened.
func (b *Backend) Open(_ context.Context, front server.Frontend, _ protocol.ClientInfo) (server.Session, error) {
	b.mu.Lock()
	b.opened++
	id := "s-" + strconv.Itoa(b.opened)
	b.mu.Unlock()
	return newSession(b, front, id), nil
}

// Session is one demo draft and its runs.
type Session struct {
	*draft.Session
	b     *Backend
	front server.Frontend

	// done ends the session's runs when its connection ends.
	done    context.Context
	finish  context.CancelFunc
	running sync.WaitGroup

	// runMu guards the runs. A run holds it while it sends an event and
	// records the event's number, so that run.status never shows a run
	// behind an event the front end has already read.
	runMu   sync.Mutex
	current *run            // the latest run
	byID    map[string]*run // every run of the session
	closed  bool            // no run starts once Close has begun
}

func newSession(b *Backend, front server.Frontend, id string) *Session {
	done, finish := context.WithCancel(context.Background())
	return &Session{Session: draft.NewSessionOn(id, InitialState(), host).UseFrontend(front), b: b, front: front, done: done, finish: finish, byID: map[string]*run{}}
}

// Close ends the session's run, if one is going, and waits for it to stop.
// A run.start still being handled, which the server leaves behind when it
// ignores its cancellation for too long, starts no run after this.
func (s *Session) Close() {
	s.runMu.Lock()
	s.closed = true
	s.runMu.Unlock()
	s.finish()
	s.running.Wait()
}

// evaluation is the current draft as the demo's coordinator checks it.
type evaluation struct {
	spec   protocol.SpecState
	review setupdemo.Review
	at     time.Time
}

// evaluate checks the current draft for the session's scenario. A draft that
// is not valid is not checked: the terminal demo asks for the settings to be
// corrected first, and so does the engine.
func (s *Session) evaluate(ctx context.Context) (evaluation, error) {
	spec, err := s.SpecGet(ctx, protocol.SpecGetParams{})
	if err != nil {
		return evaluation{}, err
	}
	st, revision := s.Draft()
	if revision != spec.Revision {
		return evaluation{}, &protocol.Error{Code: protocol.CodeStale,
			Message: fmt.Sprintf("the draft changed from revision %d to %d while it was checked", spec.Revision, revision),
			Data:    &protocol.ErrorData{Reason: "stale-revision", NextAction: "Run the request again."}}
	}
	if !spec.Valid {
		return evaluation{}, &protocol.Error{Code: protocol.CodeBlocked,
			Message: "the draft has errors, so it cannot be checked or planned",
			Data:    &protocol.ErrorData{Reason: "draft-invalid", NextAction: "Correct the fields spec.get shows with an error."}}
	}
	o := &clusterinit.InitOptions{}
	if err := st.Apply(o); err != nil {
		return evaluation{}, &protocol.Error{Code: protocol.CodeBlocked, Message: err.Error(),
			Data: &protocol.ErrorData{Reason: "draft-invalid", NextAction: "Correct the settings and try again."}}
	}
	at := s.b.clock.Now()
	review, err := s.b.coord.Check(ctx, o, setupHost(st.HostTarget(st.HostID)), s.b.scenario)
	if err != nil {
		if ctx.Err() != nil {
			return evaluation{}, ctx.Err()
		}
		return evaluation{}, &protocol.Error{Code: protocol.CodeBlocked, Message: err.Error(),
			Data: &protocol.ErrorData{Reason: "setup-refused", NextAction: "Change the settings the message names and try again."}}
	}
	return evaluation{spec: spec, review: review, at: at}, nil
}

// setupHost is a host of the form as the coordinator takes it, the same
// conversion the terminal demo makes.
func setupHost(t formspec.HostTarget) setup.Host {
	return setup.Host{ID: t.ID, SSHAlias: t.SSHAlias, Role: t.Role, Primary: t.Primary, HostKeySHA256: t.HostKeySHA256,
		ManagementAddress: t.ManagementAddress, NIC: t.NIC, Disk: t.Disk}
}

// planHash is the coordinator's plan hash as the protocol writes a hash.
func planHash(hex string) string { return "sha256:" + hex }

// ChecksRun runs the scenario's readiness checks on the current draft. Each
// finding is sent as a check.result event before the report is answered.
func (s *Session) ChecksRun(ctx context.Context, p protocol.ChecksRunParams) (protocol.ReadinessReport, error) {
	ev, err := s.evaluate(ctx)
	if err != nil {
		return protocol.ReadinessReport{}, err
	}
	r := ev.review.Readiness
	out := protocol.ReadinessReport{Revision: ev.spec.Revision, Invocation: p.Invocation, Cluster: r.Cluster, Profile: r.Profile,
		InputHash: ev.spec.InputHash, PlanHash: planHash(r.PlanHash), Findings: []protocol.Finding{}, Unresolved: r.Unresolved}
	pending := 0
	for _, f := range r.Findings {
		if len(p.Categories) != 0 && !contains(p.Categories, f.Category) {
			continue
		}
		pf := finding(f, ev.at)
		event := protocol.CheckResultEvent{Revision: ev.spec.Revision, Source: protocol.MethodChecksRun, Invocation: p.Invocation, Finding: pf}
		if err := s.front.Emit(&event); err != nil {
			return protocol.ReadinessReport{}, err
		}
		out.Findings = append(out.Findings, pf)
		switch pf.Status {
		case protocol.StatusBlocked:
			out.BlockedCount++
		case protocol.StatusWarning:
			out.WarningCount++
		case protocol.StatusPass, protocol.StatusNotApplicable:
			out.PassedCount++
		}
		if f.Status != "blocked" && f.Status != "pass" && f.Status != "not-applicable" {
			pending++
		}
	}
	// The terminal demo lets a run go ahead when nothing is blocked and
	// nothing is pending, whatever production gates remain open; the state
	// says the same.
	switch {
	case out.BlockedCount != 0:
		out.State = protocol.ReadinessBlocked
	case pending != 0:
		out.State = protocol.ReadinessUnresolved
	default:
		out.State = protocol.ReadinessReady
	}
	return out, nil
}

func contains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

// finding is a setup finding as the protocol sends it. A check that carries
// no time of its own ran when the checks ran.
func finding(f setup.ReadinessFinding, at time.Time) protocol.Finding {
	observed := f.ObservedAt
	if observed.IsZero() {
		observed = at
	}
	return protocol.Finding{ID: f.ID, Category: f.Category, Scope: f.Scope, Resource: f.Resource, Status: status(f.Status),
		Detail: f.Detail, NextAction: f.NextAction, ObservedAt: observed.UTC()}
}

// status is a setup status as the protocol names it. Anything the setup
// layer counts as pending, which blocks a run, is unknown.
func status(s string) protocol.FindingStatus {
	switch s {
	case "pass":
		return protocol.StatusPass
	case "blocked":
		return protocol.StatusBlocked
	case "warning":
		return protocol.StatusWarning
	case "not-applicable":
		return protocol.StatusNotApplicable
	default:
		return protocol.StatusUnknown
	}
}

// PlanPreview returns the plan of the current draft, whether or not its
// checks pass; run.start refuses a plan whose checks block.
func (s *Session) PlanPreview(ctx context.Context, _ protocol.PlanPreviewParams) (protocol.PlanPreview, error) {
	ev, err := s.evaluate(ctx)
	if err != nil {
		return protocol.PlanPreview{}, err
	}
	return preview(ev), nil
}

func preview(ev evaluation) protocol.PlanPreview {
	plan := ev.review.Plan
	out := protocol.PlanPreview{Revision: ev.spec.Revision, Cluster: plan.Cluster, InputHash: ev.spec.InputHash,
		PlanHash: planHash(plan.PlanHash), Stages: []protocol.PlanStage{}, Effects: []protocol.Effect{}, Unresolved: plan.Unresolved}
	for _, st := range plan.Stages {
		out.Stages = append(out.Stages, protocol.PlanStage{ID: st.ID, Title: st.Title, Scopes: st.Scopes, Target: st.Target,
			PotentialWrite: st.PotentialWrite, Condition: st.Condition})
	}
	return out
}

// HostsDiscover inspects the declared hosts with the coordinator's synthetic
// facts. Each check is sent as a check.result event before the answer.
//
// The key a host presents is handled as the terminal installer and the SSH
// adapter handle it (server.HostKeyTrusted): a host whose pin is another key
// fails the whole request with hostKeyMismatch and is never offered; a host
// without a pin is offered with prompt.hostKey, and a key the person trusts
// is pinned in the draft and the host inspected again with it. A host whose
// key is not trusted keeps its host-key check unknown. The events and the
// result carry the revision the draft is at when each host is done.
func (s *Session) HostsDiscover(ctx context.Context, p protocol.HostsDiscoverParams) (protocol.HostsDiscoverResult, error) {
	st, revision := s.Draft()
	declared := st.DeclaredHosts()
	for _, id := range p.HostIDs {
		found := false
		for _, h := range declared {
			found = found || h.ID == id
		}
		if !found {
			return protocol.HostsDiscoverResult{}, &protocol.Error{Code: protocol.CodeNotFound,
				Message: "the draft declares no host by one of the names in hostIds", Data: &protocol.ErrorData{Reason: "unknown-host", Field: "hostIds"}}
		}
	}
	out := protocol.HostsDiscoverResult{Revision: revision, Invocation: p.Invocation, Hosts: []protocol.HostObservation{}}
	for _, h := range declared {
		if len(p.HostIDs) != 0 && !contains(p.HostIDs, h.ID) {
			continue
		}
		// The draft as it is now, for each host: a pin trusted while an
		// earlier host's prompt waited counts for this one.
		st, revision = s.Draft()
		obs, err := s.discover(ctx, st, h.ID)
		if err != nil {
			return protocol.HostsDiscoverResult{}, err
		}
		if key := obs.Facts.HostKey; key != nil {
			t := st.HostTarget(h.ID)
			trusted, prompted, err := server.HostKeyTrusted(ctx, s.front, h.ID, t.SSHAlias, t.HostKeySHA256, *key)
			if err != nil {
				return protocol.HostsDiscoverResult{}, err
			}
			if trusted && prompted {
				if _, err := s.Pin(h.ID, t.SSHAlias, key.FingerprintSHA256); err != nil {
					return protocol.HostsDiscoverResult{}, err
				}
				st, revision = s.Draft()
				if obs, err = s.discover(ctx, st, h.ID); err != nil {
					return protocol.HostsDiscoverResult{}, err
				}
			}
		}
		out.Revision = revision
		for _, f := range obs.Checks {
			event := protocol.CheckResultEvent{Revision: revision, Source: protocol.MethodHostsDiscover, Invocation: p.Invocation, Finding: f}
			if err := s.front.Emit(&event); err != nil {
				return protocol.HostsDiscoverResult{}, err
			}
		}
		out.Hosts = append(out.Hosts, obs)
	}
	return out, nil
}

// discover reads one host as the terminal demo's Discover action does.
func (s *Session) discover(ctx context.Context, st *formspec.State, id string) (protocol.HostObservation, error) {
	t := st.HostTarget(id)
	at := s.b.clock.Now()
	if t.SSHAlias == "" {
		return protocol.HostObservation{ID: id, State: protocol.HostUnknown, ObservedAt: at, Checks: []protocol.Finding{{
			ID: "host." + id + ".ssh-target", Category: "host", Scope: "host", Resource: id, Status: protocol.StatusUnknown,
			Detail: "the host has no SSH target, so it was not inspected", NextAction: "Give the host an SSH target with hosts.set.", ObservedAt: at}}}, nil
	}
	req := setup.ResourceRequest{Host: setupHost(t), Intent: clusterinit.Mode(st.Mode), KVMRequired: st.KVMRequired(), PlatformInit: true}
	res, err := s.b.coord.Discover(ctx, req)
	if err != nil {
		return protocol.HostObservation{}, err
	}
	return observation(res.Host), nil
}

// observation is a host observation as the protocol sends it. The host is
// blocked when any check blocks or cannot decide, as the terminal demo's
// Hosts badge shows it.
func observation(h setup.HostObservation) protocol.HostObservation {
	f := h.Facts
	out := protocol.HostObservation{ID: h.ID, State: protocol.HostObserved, ObservedAt: h.ObservedAt.UTC(), Checks: []protocol.Finding{},
		Facts: protocol.HostFacts{MachineID: f.MachineID, OSID: f.OSID, OSVersion: f.OSVersion, Architecture: f.Architecture,
			CPUs: f.CPUs, MemoryKiB: f.MemoryKiB, FreeBytes: f.FreeBytes}}
	if k := f.HostKey; k != nil {
		out.Facts.HostKey = &protocol.HostKey{Address: k.Address, Algorithm: k.Algorithm, FingerprintSHA256: k.FingerprintSHA256}
	}
	for _, n := range f.NICs {
		out.Facts.NICs = append(out.Facts.NICs, protocol.NIC{Name: n.Name, MAC: n.MAC, MTU: n.MTU, Addresses: n.Addresses, Prefixes: n.Prefixes})
	}
	if d := f.SelectedDisk; d != nil {
		out.Facts.SelectedDisk = &protocol.Disk{SelectedPath: d.SelectedPath, ResolvedPath: d.ResolvedPath, StableID: d.StableID,
			Serial: d.Serial, SizeBytes: d.SizeBytes,
			InUse: d.HolderCount != 0 || d.SignatureCount != 0 || d.HasChildren || d.HasMounts || d.HasFilesystem || d.HasPartitionTable}
	}
	for _, c := range h.Checks {
		observed := c.ObservedAt
		if observed.IsZero() {
			observed = h.ObservedAt
		}
		pf := protocol.Finding{ID: "host." + h.ID + "." + c.ID, Category: "host", Scope: "host", Resource: h.ID, Status: status(c.Status),
			Detail: c.Detail, NextAction: c.NextAction, ObservedAt: observed.UTC()}
		if pf.Status == protocol.StatusBlocked || pf.Status == protocol.StatusUnknown {
			out.State = protocol.HostBlocked
		}
		out.Checks = append(out.Checks, pf)
	}
	return out
}
