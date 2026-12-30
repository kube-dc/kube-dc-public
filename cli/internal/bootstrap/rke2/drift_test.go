package rke2

import (
	"os/exec"
	"strings"
	"testing"
)

func TestEmbeddedInstallerRequiresInstallationDomain(t *testing.T) {
	// Execute only configuration resolution, before root checks or host changes.
	// It starts after the staged-installer check, which has its own test
	// (TestEmbeddedScriptsRunOnlyAStagedInstaller).
	_, resolution, staged := strings.Cut(string(installServerScript), "\n# Colors for output\n")
	prefix, _, ok := strings.Cut(resolution, "\nPOD_CIDR=")
	if !staged || !ok {
		t.Fatal("configuration boundary missing")
	}
	prefix = "set -euo pipefail\n" + prefix
	for _, tc := range []struct {
		name string
		env  []string
		want string
	}{
		{"missing", nil, ""},
		{"explicit", []string{"DOMAIN=tenant.example.test"}, "tenant.example.test kube-api.tenant.example.test"},
		{"legacy", []string{"CLUSTER_DOMAIN=kube-api.tenant.example.test"}, "tenant.example.test kube-api.tenant.example.test"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cmd := exec.Command("bash", "-c", prefix+"\nprintf '%s %s' \"$DOMAIN\" \"$API_HOSTNAME\"")
			cmd.Env = append([]string{"PATH=/usr/bin:/bin", "NODE_NAME=test", "NODE_IP=192.0.2.10"}, tc.env...)
			out, err := cmd.CombinedOutput()
			if tc.want == "" {
				if err == nil || !strings.Contains(string(out), "Set DOMAIN") {
					t.Fatalf("missing domain must refuse before host mutation: %s, %v", out, err)
				}
			} else if err != nil || string(out) != tc.want {
				t.Fatalf("got %q, %v; want %q", out, err, tc.want)
			}
		})
	}
}

// The embedded install-server.sh is a sanitized copy of the fleet's
// kube-dc-fleet/bootstrap/rke2/install-server.sh. This guard pins the
// invariants the Go engine depends on, so a bad re-sync fails the build.
// A re-sync must not bring back a download of the RKE2 installer or the
// resolver rewrite: TestEmbeddedScriptsRunOnlyAStagedInstaller fails on both.
//
// Real-infra token scanning is NOT duplicated here — the embedded script
// lives under cli/ on the public-mirror surface, so internal/lint's
// TestNoRealInfraReferences already scans it in the same `go test`
// gate. (Re-scanning here would also force the banned tokens to appear
// as literals in this file, which that very lint would then flag.)

func TestEmbeddedInstaller_EnvContractAndInvariants(t *testing.T) {
	s := string(installServerScript)
	if len(s) == 0 {
		t.Fatal("install-server.sh did not embed")
	}
	// Env-var interface the Go engine feeds (buildInstallEnv).
	for _, key := range []string{"RKE2_VERSION", "NODE_NAME", "NODE_IP", "EXTERNAL_IP", "DOMAIN", "POD_CIDR", "SERVICE_CIDR", "CLUSTER_DNS", "EMBEDDED_REGISTRY", "registries_has_mirror", "--embedded-registry=false"} {
		if !strings.Contains(s, key) {
			t.Errorf("installer no longer references env var %q — Go engine would pass an ignored value", key)
		}
	}
	// Config invariants the whole install depends on (findings 12/13).
	for _, inv := range []string{"cni: none", "advertise-address", "max-pods", "cluster-cidr", "service-cidr", "tls-san"} {
		if !strings.Contains(s, inv) {
			t.Errorf("installer missing required invariant %q", inv)
		}
	}
}

// TestEmbeddedInstaller_RKE2VersionMatchesConst guards the RKE2 version pin,
// which lives in THREE places that must agree: the Go const defaultRKE2Version
// and the RKE2_VERSION default in each embedded shell script. A bump that
// touches one but not the others silently installs a mixed/wrong RKE2 version —
// exactly the drift that made the v1.35→v1.36 bump an 8-file hand edit.
func TestEmbeddedInstaller_RKE2VersionMatchesConst(t *testing.T) {
	// Match an ACTIVE assignment line, anchored at line start after trimming
	// indentation — not strings.Contains, which a commented-out `# RKE2_VERSION=…`
	// or a secondary reference would satisfy while the real default drifted.
	want := `RKE2_VERSION="${RKE2_VERSION:-` + defaultRKE2Version + `}"`
	for name, script := range map[string][]byte{
		"install-server.sh": installServerScript,
		"install-agent.sh":  installAgentScript,
	} {
		found := false
		for _, line := range strings.Split(string(script), "\n") {
			if strings.HasPrefix(strings.TrimSpace(line), want) {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("%s has no active RKE2_VERSION default matching defaultRKE2Version %q — bump the const AND both embedded scripts together", name, defaultRKE2Version)
		}
	}
}

// All install paths need the same per-Pod kernel task budget. Checking both
// server branches catches a join path silently retaining the unlimited default.
func TestEmbeddedInstaller_PodProcessBudget(t *testing.T) {
	for name, scenario := range map[string]struct {
		script []byte
		blocks int
	}{
		"server": {installServerScript, 2},
		"agent":  {installAgentScript, 1},
	} {
		if got := strings.Count(string(scenario.script), "  - pod-max-pids=4096\n"); got != scenario.blocks {
			t.Errorf("%s installer protects %d of %d kubelet configuration blocks", name, got, scenario.blocks)
		}
	}
}
