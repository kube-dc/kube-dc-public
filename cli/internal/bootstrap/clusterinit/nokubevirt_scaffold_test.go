package clusterinit

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// --no-kubevirt reaches add-cluster.sh only through SCAFFOLD_NO_KUBEVIRT, and
// only a starter that declares it can read it gets it. A starter that would
// still select the managed SSH journal is refused before the script runs.
func TestScaffoldHandsNoKubeVirtToTheStarter(t *testing.T) {
	for _, tc := range []struct {
		name       string
		script     string
		noKubeVirt bool
		wantEnv    string // "" = not set
		wantErr    string
		wantNote   bool
	}{
		{name: "VM installation", script: noKubeVirtCapability + "\n    - ./" + vmSSHJournalComponent + "\n"},
		{name: "no VMs, capable starter", script: noKubeVirtCapability + "\n    - ./" + vmSSHJournalComponent + "\n", noKubeVirt: true, wantEnv: "true"},
		{name: "no VMs, starter selects the journal without the capability", script: "    - ./" + vmSSHJournalComponent + "\n", noKubeVirt: true, wantErr: "no-kubevirt-v1"},
		{name: "no VMs, starter predates the journal", script: "# add-cluster.sh\n", noKubeVirt: true, wantNote: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fleet := t.TempDir()
			if err := os.MkdirAll(filepath.Join(fleet, "bootstrap"), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(fleet, "bootstrap/add-cluster.sh"), []byte(tc.script), 0o644); err != nil {
				t.Fatal(err)
			}
			runner := &fakeScriptRunner{runErr: errors.New("stop after env capture")}
			var out bytes.Buffer
			err := Scaffold(context.Background(), ScaffoldOptions{
				Plan:      &Plan{ClusterName: "demo", Domain: "example.test", NoKubeVirt: tc.noKubeVirt},
				FleetRepo: fleet, NodeExternalIP: "192.0.2.10", Runner: runner, Out: &out,
			})
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) || len(runner.calls) != 0 {
					t.Fatalf("want refusal before the script, got %v and %d calls", err, len(runner.calls))
				}
				return
			}
			if len(runner.calls) != 1 {
				t.Fatalf("script not invoked: %v", err)
			}
			got, set := runner.calls[0].Env[ScaffoldNoKubeVirtEnv]
			if got != tc.wantEnv || set != (tc.wantEnv != "") {
				t.Errorf("%s = %q (set %v), want %q", ScaffoldNoKubeVirtEnv, got, set, tc.wantEnv)
			}
			if note := strings.Contains(out.String(), "does not select platform/components/no-kubevirt"); note != tc.wantNote {
				t.Errorf("note printed %v, want %v: %q", note, tc.wantNote, out.String())
			}
		})
	}
}

// The reviewed plan carries --no-kubevirt to the scaffold, and a plan with
// VMs serializes exactly as before (its hash is unchanged).
func TestPlanCarriesNoKubeVirtToTheScaffold(t *testing.T) {
	o := east1Opts()
	withVMs, err := BuildPlan(o, east1Fleet())
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := json.Marshal(withVMs)
	if err != nil {
		t.Fatal(err)
	}
	if withVMs.NoKubeVirt || strings.Contains(string(encoded), "noKubeVirt") {
		t.Fatalf("a plan with VMs records noKubeVirt: %s", encoded)
	}
	o.NoKubeVirt = true
	withoutVMs, err := BuildPlan(o, east1Fleet())
	if err != nil {
		t.Fatal(err)
	}
	if !withoutVMs.NoKubeVirt || withoutVMs.PlanHash == withVMs.PlanHash {
		t.Fatalf("--no-kubevirt not on the reviewed plan: %+v", withoutVMs)
	}
}

// A plan saved by a CLI that did not record --no-kubevirt has the same input
// hash, so applying it with the flag must be refused, not scaffolded with VMs.
func TestApplyPlanRefusesAPlanThatDidNotReviewNoKubeVirt(t *testing.T) {
	o := east1Opts()
	o.NoKubeVirt = true
	plan, err := BuildPlan(o, east1Fleet())
	if err != nil {
		t.Fatal(err)
	}
	if err := VerifyApplyPlanInput(plan, o); err != nil {
		t.Fatalf("the reviewed plan was refused: %v", err)
	}
	plan.NoKubeVirt = false // as an older CLI saved it
	if err := VerifyApplyPlanInput(plan, o); !errors.Is(err, ErrPlanInputDrift) || !strings.Contains(err.Error(), "no-kubevirt") {
		t.Fatalf("an older plan applied with --no-kubevirt: %v", err)
	}
}
