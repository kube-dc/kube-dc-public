package clusterinit

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestOpenBaoPlanSelection(t *testing.T) {
	o := validBase()
	o.InstallationKind, o.ManagedServicesMode = "kube-dc", "on"
	o.RookMode, o.CephStorageClass = RookCephPVC, "ceph-block"
	o.TrustedCAFingerprint = strings.Repeat("a", 64)
	legacy, err := BuildPlan(&o, FleetState{})
	if err != nil || legacy.OpenBaoTLSSnapshots || !strings.Contains(strings.Join(legacy.Warnings, " "), "publication stays off") {
		t.Fatalf("unexpected default selection: %v", err)
	}
	o.Sets = map[string]string{openBaoModeKey: "only"}
	p, err := BuildPlan(&o, FleetState{})
	if err != nil {
		t.Fatal(err)
	}
	text := strings.Join(p.Warnings, " ")
	if !p.OpenBaoTLSSnapshots || p.InputHash == legacy.InputHash || strings.Contains(text, "publication stays off") ||
		!strings.Contains(text, "https://bao."+o.Domain) || !strings.Contains(text, "Move the recovery identity") {
		t.Fatalf("wrong plan: %s", text)
	}
	var trust, patch bool
	for _, f := range p.FilesToWrite {
		if strings.HasSuffix(f.Path, "/trusted-ca.yaml") && strings.Contains(f.Description, "services-openbao-ca") {
			trust = true
		}
		if strings.HasSuffix(f.Path, "/services.yaml") && strings.Contains(f.Description, "OpenBao publisher") {
			patch = true
		}
	}
	if !trust || !patch {
		t.Fatal("missing services private CA changes in plan")
	}
	p.OpenBaoTLSSnapshots = false
	if err := VerifyApplyPlanInput(p, &o); !errors.Is(err, ErrPlanInputDrift) {
		t.Fatalf("unreviewed OpenBao option accepted: %v", err)
	}
	for _, key := range []string{openBaoModeKey, "OPENBAO_MANUAL_UNSEAL", "OPENBAO_SNAPSHOT_AGE_IMAGE", "OPENBAO_SNAPSHOT_AGE_RECIPIENTS"} {
		o.Sets = map[string]string{key: "invalid"}
		if _, err := BuildPlan(&o, FleetState{}); err == nil || !strings.Contains(err.Error(), key) {
			t.Errorf("%s unexpected validation: %v", key, err)
		}
	}
}

func TestOpenBaoInstallRetryRejectsLegacyOverlay(t *testing.T) {
	fleet := t.TempDir()
	dir := filepath.Join(fleet, "clusters", "test")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "cluster-config.env"), []byte("DOMAIN=example.test\n"), 0600); err != nil {
		t.Fatal(err)
	}
	opts := ScaffoldOptions{
		Plan:      &Plan{Mode: ModeInstall, OpenBaoTLSSnapshots: true, ClusterName: "test", Domain: "example.test"},
		FleetRepo: fleet, Sets: map[string]string{openBaoModeKey: "only"}, NodeExternalIP: "192.0.2.10", Runner: &fakeScriptRunner{},
	}
	if err := Scaffold(context.Background(), opts); err == nil || errors.Is(err, ErrScaffoldTargetExists) || !strings.Contains(err.Error(), "existing overlay") {
		t.Fatalf("expected a blocking overlay mismatch, got %v", err)
	}
}
