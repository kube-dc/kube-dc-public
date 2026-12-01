package initform

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/shalb/kube-dc/cli/internal/bootstrap/setupdemo"
	"github.com/shalb/kube-dc/cli/internal/engine/demo/demotest"
	"github.com/shalb/kube-dc/cli/internal/engine/protocol"
)

// demoStates is what a person sees of one scenario, in the terminal demo's
// own words. Both front ends are reduced to it: the terminal demo from the
// lines it draws, a protocol client from the messages it got.
type demoStates struct {
	// Host is the discovery of the primary host: fingerprint, machine,
	// system, interfaces and checks.
	Host []string
	// Readiness is the summary line and every finding with its next action.
	Readiness []string
	// CanRun says whether a run may start.
	CanRun bool
	// Review is the plan hash, the stages and the open production gates;
	// empty when the run may not start, as the terminal demo then shows no
	// plan.
	Review []string
	// Result is what the end of a run shows.
	Result []string
}

// tuiDemo walks the terminal demo through one scenario as a person does:
// pick the scenario in Hosts, discover the host, check readiness, review,
// run the simulation. The panel is the one `kube-dc bootstrap setup demo`
// opens: the same settings, host defaults and coordinator.
func tuiDemo(t *testing.T, scenario string) demoStates {
	t.Helper()
	coord, err := setupdemo.NewCoordinator()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { coord.Close() })
	m := NewEmbeddedPanel(setupdemo.InitialOptions(), "", nil)
	m.SetDemoHostDefaults()
	m.ConfigureServices(PanelServices{Context: context.Background(), Discover: coord.Discover, Demo: coord})
	t.Cleanup(m.Close)
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	for i := 0; m.workflow.scenario != scenario; i++ {
		if i == len(setupdemo.Scenarios) {
			t.Fatalf("the Demo scenario action never selects %s", scenario)
		}
		m.activateWorkflow("scenario")
	}

	var out demoStates
	complete(t, m, m.startDiscovery())
	m.openSection("Hosts")
	out.Host = tuiHost(m.workflowText())

	complete(t, m, m.startReadiness())
	m.openSection("Readiness")
	out.Readiness = after(m.workflowText(), "SIMULATED readiness · shared setup compiler")

	m.activateWorkflow("review")
	out.CanRun = m.currentSection() == "Review"
	if !out.CanRun {
		if m.activateWorkflow("run") != nil {
			t.Fatal("the terminal demo ran a scenario whose checks block")
		}
		return out
	}
	out.Review = after(m.workflowText(), "SIMULATION REVIEW · Production apply unavailable")
	complete(t, m, m.activateWorkflow("run"))
	if m.currentSection() != "Install" {
		t.Fatalf("the simulation did not open Install: %s", m.notice)
	}
	out.Result = after(m.workflowText(), "")
	return out
}

// tuiHost is the part of the Hosts text a protocol client can show too. The
// terminal demo also shows the default route of an interface, the disk
// candidates and the selected disk's WWN, holders and signatures, which the
// protocol does not carry, and the time, which each side takes from its own
// clock.
func tuiHost(lines []string) []string {
	var out []string
	keep := false
	for _, l := range lines {
		switch {
		case strings.HasPrefix(l, "Verified SSH fingerprint: "), strings.HasPrefix(l, "Machine: "), strings.HasPrefix(l, "Selected disk: "):
			out = append(out, l)
		case strings.Contains(l, " CPUs · "):
			out = append(out, l)
		case l == "Interfaces (no automatic role assignment)", l == "Checks":
			keep = true
			out = append(out, l)
			continue
		case l == "" || strings.HasPrefix(l, "Disks on "):
			keep = false
		}
		if keep {
			out = append(out, strings.TrimSuffix(l, " · default route"))
		}
	}
	return out
}

// after returns the lines after the first line equal to header, up to the
// end. An empty header skips the leading blank line.
func after(lines []string, header string) []string {
	for i, l := range lines {
		if l == header {
			return slices.Clone(lines[i+1:])
		}
	}
	return nil
}

// protocolDemo is what a protocol client shows of the same scenario: the
// scripted front end of the golden transcripts, run against a demo engine,
// with its messages drawn in the terminal demo's words.
func protocolDemo(t *testing.T, scenario string) demoStates {
	t.Helper()
	var discovered protocol.HostsDiscoverResult
	var report protocol.ReadinessReport
	var plan protocol.PlanPreview
	var started protocol.Message
	var banner, message string
	requests := map[string]string{}
	for _, l := range demotest.Record(t, scenario) {
		var m protocol.Message
		if err := json.Unmarshal(l.Text, &m); err != nil {
			t.Fatal(err)
		}
		if l.FromClient {
			requests[string(m.ID)] = m.Method
			continue
		}
		into := map[string]any{protocol.MethodHostsDiscover: &discovered, protocol.MethodChecksRun: &report, protocol.MethodPlanPreview: &plan}
		switch {
		case m.IsResponse() && requests[string(m.ID)] == protocol.MethodRunStart:
			started = m
		case m.IsResponse() && into[requests[string(m.ID)]] != nil:
			if err := json.Unmarshal(m.Result, into[requests[string(m.ID)]]); err != nil {
				t.Fatal(err)
			}
		case m.Method == protocol.EventLogLine && banner == "":
			var e protocol.LogLineEvent
			if err := json.Unmarshal(m.Params, &e); err != nil {
				t.Fatal(err)
			}
			banner = e.Line
		case m.Method == protocol.EventRunFinished:
			var e protocol.RunFinishedEvent
			if err := json.Unmarshal(m.Params, &e); err != nil {
				t.Fatal(err)
			}
			message = e.Message
		}
	}

	var out demoStates
	h := discovered.Hosts[0]
	f := h.Facts
	out.Host = append(out.Host, "Verified SSH fingerprint: "+f.HostKey.FingerprintSHA256, "Machine: "+f.MachineID,
		fmt.Sprintf("%s %s · %s · %d CPUs · %.1f GiB RAM · %.1f GiB free", f.OSID, f.OSVersion, f.Architecture, f.CPUs, float64(f.MemoryKiB)/(1<<20), float64(f.FreeBytes)/(1<<30)),
		"Interfaces (no automatic role assignment)")
	for _, n := range f.NICs {
		out.Host = append(out.Host, fmt.Sprintf("%s · MTU %d · %s · %s", n.Name, n.MTU, n.MAC, strings.Join(n.Addresses, ", ")))
	}
	if d := f.SelectedDisk; d != nil {
		out.Host = append(out.Host, "Selected disk: "+d.SelectedPath+" → "+d.ResolvedPath)
	}
	out.Host = append(out.Host, "Checks")
	out.Host = append(out.Host, findingLines(h.Checks, "host."+h.ID+".")...)

	unknown := len(report.Findings) - report.BlockedCount - report.PassedCount
	out.Readiness = append([]string{fmt.Sprintf("%d blocked · %d unknown · %d passed", report.BlockedCount, unknown, report.PassedCount)},
		findingLines(report.Findings, "")...)
	out.CanRun = report.State == protocol.ReadinessReady && started.Error == nil
	if !out.CanRun {
		if started.Error == nil || started.Error.Code != protocol.CodeBlocked {
			t.Fatalf("checks that block, but run.start was not refused as blocked: %+v", started)
		}
		return out
	}
	out.Review = append(out.Review, "Plan: "+strings.TrimPrefix(plan.PlanHash, "sha256:"))
	for i, s := range plan.Stages {
		out.Review = append(out.Review, fmt.Sprintf("%02d  %s", i+1, s.Title))
	}
	out.Review = append(out.Review, "Open production gates: "+strings.Join(report.Unresolved, ", "))
	out.Result = []string{banner, message}
	return out
}

// findingLines draws findings as the terminal demo does.
func findingLines(fs []protocol.Finding, trim string) []string {
	var out []string
	for _, c := range fs {
		out = append(out, strings.ToUpper(string(c.Status))+" · "+strings.TrimPrefix(c.ID, trim)+": "+c.Detail)
		if c.NextAction != "" && (c.Status == protocol.StatusBlocked || c.Status == protocol.StatusUnknown) {
			out = append(out, "Next: "+c.NextAction)
		}
	}
	return out
}

// The exit test of DT2.04, second half: for every scenario, the terminal
// demo and a protocol client show the same states.
func TestTerminalDemoAndProtocolClientShowTheSameStates(t *testing.T) {
	demotest.SkipWhereHashesDiffer(t)
	for _, scenario := range setupdemo.Scenarios {
		t.Run(scenario, func(t *testing.T) {
			tui, engine := tuiDemo(t, scenario), protocolDemo(t, scenario)
			if len(tui.Host) < 5 || len(tui.Readiness) < 2 || (scenario != "blocked") != tui.CanRun {
				t.Fatalf("the terminal demo did not get far enough to compare: %+v", tui)
			}
			if scenario != "blocked" && (len(tui.Review) < 3 || len(tui.Result) != 2) {
				t.Fatalf("the terminal demo did not get far enough to compare: %+v", tui)
			}
			a, _ := json.MarshalIndent(tui, "", "  ")
			b, _ := json.MarshalIndent(engine, "", "  ")
			t.Logf("both show:\n%s", a)
			if string(a) != string(b) {
				t.Fatalf("the terminal demo shows\n%s\nand a protocol client shows\n%s", a, b)
			}
		})
	}
}
