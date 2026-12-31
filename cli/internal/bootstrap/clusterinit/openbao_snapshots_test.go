package clusterinit

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/shalb/kube-dc/cli/internal/bootstrap/ports"
)

func TestSnapshotRecipients(t *testing.T) {
	if _, err := exec.LookPath("age-keygen"); err != nil {
		t.Skip("requires age-keygen")
	}
	home, fleet := t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	var out bytes.Buffer
	opts := ScaffoldOptions{FleetRepo: fleet, Plan: &Plan{ClusterName: "eu/test"}}
	first, err := snapshotRecipients(context.Background(), opts, &out)
	if err != nil {
		t.Fatal(err)
	}
	keys := strings.Split(first, ",")
	if len(keys) != 2 || keys[0] == keys[1] || strings.Contains(out.String(), "AGE-SECRET-KEY") {
		t.Fatal("wrong recipients or private material in output")
	}
	for i, base := range []string{".local/state/kube-dc-release/openbao-snapshots", ".config/kube-dc/offline-recovery"} {
		files, _ := filepath.Glob(filepath.Join(home, base, "eu-test-*", "snapshot.agekey"))
		if len(files) != 1 {
			t.Fatal("missing identity")
		}
		if info, err := os.Stat(files[0]); err != nil || info.Mode().Perm() != 0600 {
			t.Fatal("insecure key mode")
		}
		key, err := exec.Command("age-keygen", "-y", files[0]).Output()
		if err != nil || strings.TrimSpace(string(key)) != keys[i] {
			t.Fatal("round-trip failed")
		}
	}
	second, err := snapshotRecipients(context.Background(), opts, &out)
	if err != nil || first == second {
		t.Fatal("keys reused across installs")
	}
	opts.FleetRepo = home
	if _, err := snapshotRecipients(context.Background(), opts, &out); err == nil {
		t.Fatal("wrote private keys inside Fleet")
	}
}

func TestSnapshotScaffoldHandoff(t *testing.T) {
	if _, err := exec.LookPath("age-keygen"); err != nil {
		t.Skip("requires age-keygen")
	}
	for _, tc := range []struct {
		name    string
		mode    Mode
		starter string
		optIn   bool
		reject  bool
	}{
		{"fresh", ModeInstall, snapshotCapability, true, false},
		{"fresh default", ModeInstall, snapshotCapability, false, false},
		{"existing", ModeAdopt, snapshotCapability, false, false},
		{"adopt opt-in", ModeAdopt, snapshotCapability, true, true},
		{"legacy default", ModeInstall, "# legacy", false, false},
		{"legacy opt-in", ModeInstall, "# legacy", true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fleet, home := t.TempDir(), t.TempDir()
			t.Setenv("HOME", home)
			if err := os.Mkdir(filepath.Join(fleet, "bootstrap"), 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(fleet, "bootstrap/add-cluster.sh"), []byte(tc.starter+"\n"), 0600); err != nil {
				t.Fatal(err)
			}
			runner := &fakeScriptRunner{runErr: errors.New("stop after capturing env")}
			sets := map[string]string{}
			if tc.optIn {
				sets[openBaoModeKey] = "only"
			}
			err := Scaffold(context.Background(), ScaffoldOptions{
				Plan:      &Plan{Mode: tc.mode, ClusterName: "test", Domain: "example.test", OpenBaoTLSSnapshots: tc.optIn},
				Sets:      sets,
				FleetRepo: fleet, NodeExternalIP: "192.0.2.10", Runner: runner,
			})
			if tc.reject {
				if err == nil || len(runner.calls) != 0 {
					t.Fatalf("unsupported request reached the scaffold script: %v", err)
				}
				if entries, err := os.ReadDir(home); err != nil || len(entries) != 0 {
					t.Fatal("unsupported request created operator files")
				}
				return
			}
			if err == nil || len(runner.calls) != 1 {
				t.Fatalf("expected one script call, got %v", err)
			}
			got, ok := runner.calls[0].Env[snapshotRecipientsEnv]
			if ok != tc.optIn {
				t.Fatal("wrong snapshot key generation mode")
			}
			if ok {
				pair := strings.Split(got, ",")
				if len(pair) != 2 || pair[0] == pair[1] || !snapshotRecipient.MatchString(pair[0]) || !snapshotRecipient.MatchString(pair[1]) {
					t.Fatal("expected only two different public recipients")
				}
			} else if entries, err := os.ReadDir(home); err != nil || len(entries) != 0 {
				t.Fatal("unexpected operator files for adoption or legacy install")
			}
		})
	}
}

func TestSnapshotRefusesBothFleetTreesBeforeWriting(t *testing.T) {
	for _, target := range []string{"work", "destination", "symlink"} {
		t.Run(target, func(t *testing.T) {
			work, fleet, home := t.TempDir(), t.TempDir(), t.TempDir()
			switch target {
			case "work":
				home = work
			case "destination":
				home = fleet
			case "symlink":
				if err := os.Symlink(fleet, filepath.Join(home, ".config")); err != nil {
					t.Fatal(err)
				}
			}
			t.Setenv("HOME", home)
			opts := ScaffoldOptions{FleetRepo: work, FleetDestination: fleet, Plan: &Plan{ClusterName: "site"}}
			if _, err := snapshotRecipients(t.Context(), opts, io.Discard); err == nil || !strings.Contains(err.Error(), "inside Fleet") {
				t.Fatalf("expected refusal before key generation, got %v", err)
			}
			for _, dir := range []string{work, fleet} {
				if files, err := os.ReadDir(dir); err != nil || len(files) != 0 {
					t.Fatalf("wrote inside Fleet: %v", err)
				}
			}
			if _, err := os.Stat(filepath.Join(home, ".local")); !os.IsNotExist(err) {
				t.Fatal("generated primary identity before checking recovery path")
			}
		})
	}
}

func TestSnapshotSettingsArePerInstallation(t *testing.T) {
	source := map[string]string{
		openBaoModeKey: "only", "OPENBAO_TLS_ISSUER": "other-issuer", "OPENBAO_MANUAL_UNSEAL": "true",
		"OPENBAO_SNAPSHOT_AGE_RECIPIENTS": "other-site", "OPENBAO_SNAPSHOT_AGE_IMAGE": "other-image",
	}
	var clone InitOptions
	ImportMap(&clone, source, noFlagsChanged)
	if len(clone.Sets) != 0 {
		t.Fatalf("clone imported OpenBao settings: %v", clone.Sets)
	}
	pins := InheritFromSiblings([]SiblingCluster{{Name: "source", Env: source}}).Defaults
	if len(pins) != 0 {
		t.Fatalf("sibling overwrote installer-owned OpenBao settings: %v", pins)
	}
	var restored InitOptions
	ImportMap(&restored, map[string]string{KeySpecVersion: InputSpecVersion, openBaoModeKey: "only"}, noFlagsChanged)
	if restored.Sets[openBaoModeKey] != "only" {
		t.Fatal("lost explicit opt-in in a saved installation spec")
	}
}

func TestPreparedSnapshotRejectsHomeInDestination(t *testing.T) {
	fleet := t.TempDir()
	t.Setenv("HOME", fleet)
	if err := os.Mkdir(filepath.Join(fleet, "bootstrap"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(fleet, "bootstrap/add-cluster.sh"), []byte(snapshotCapability+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	opts := ScaffoldOptions{
		Plan: &Plan{Mode: ModeInstall, ClusterName: "demo", Domain: "example.test", OpenBaoTLSSnapshots: true},
		Sets: map[string]string{openBaoModeKey: "only"}, FleetRepo: fleet, NodeExternalIP: "192.0.2.10",
	}
	runner := &fakeScriptRunner{runErr: errors.New("script reached")}
	_, err := PrepareScaffold(t.Context(), opts, filepath.Join(t.TempDir(), "prepared"),
		func(string) ports.ScriptRunner { return runner }, func(string) error { return nil })
	if err == nil || !strings.Contains(err.Error(), "inside Fleet") || len(runner.calls) != 0 {
		t.Fatalf("checked only the temporary directory: %v", err)
	}
	if entries, err := os.ReadDir(fleet); err != nil || len(entries) != 1 {
		t.Fatal("preparation wrote into the selected checkout")
	}
}

func TestPreparedSnapshotCustody(t *testing.T) {
	if _, err := exec.LookPath("age-keygen"); err != nil {
		t.Skip("requires age-keygen")
	}
	t.Setenv("HOME", t.TempDir())
	p, fleet := preparedFixtureWithHooks(t, func(fleet string) {
		if err := os.Mkdir(filepath.Join(fleet, "bootstrap"), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(fleet, "bootstrap/add-cluster.sh"), []byte(snapshotCapability+"\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}, func(root string, env map[string]string) error {
		platform := `apiVersion: kustomize.toolkit.fluxcd.io/v1
kind: Kustomization
metadata:
  name: platform
spec:
  path: ./platform
  components:
    - ./openbao/components/tls
    - ./openbao/components/tls-clients
    - ./openbao/components/snapshot-encryption
`
		if err := os.WriteFile(filepath.Join(root, "clusters/demo/platform.yaml"), []byte(platform), 0600); err != nil {
			return err
		}
		body := `CLUSTER_NAME=demo
DOMAIN=example.test
OPENBAO_TLS_MODE=only
OPENBAO_MANUAL_UNSEAL=true
OPENBAO_SNAPSHOT_AGE_IMAGE=docker.io/shalb/openbao-snapshot-age:1.4.0@sha256:27b317bf2e22a91ab350c09b901e61417411e2d8ce310aa20ff7902514eec9cf
OPENBAO_SNAPSHOT_AGE_RECIPIENTS=` + env[snapshotRecipientsEnv] + "\n"
		return os.WriteFile(filepath.Join(root, "clusters/demo/cluster-config.env"), []byte(body), 0600)
	}, func(opts *ScaffoldOptions) {
		opts.Plan.Mode = ModeInstall
		opts.Plan.OpenBaoTLSSnapshots = true
		opts.Sets[openBaoModeKey] = "only"
	})
	if p.SnapshotCustody == nil {
		t.Fatal("prepared review lost both identity paths")
	}
	record, err := json.Marshal(p)
	if err != nil || bytes.Contains(record, []byte("AGE-SECRET-KEY")) {
		t.Fatal("invalid review or private material in review")
	}
	var saved PreparedScaffold
	if err := json.Unmarshal(record, &saved); err != nil {
		t.Fatal(err)
	}
	if err := VerifyPreparedScaffold(saved); err != nil {
		t.Fatal(err)
	}
	missing := saved
	missing.SnapshotCustody = nil
	missing.Hash = preparedHash(missing)
	if err := VerifyPreparedScaffold(missing); err == nil {
		t.Fatal("review with recipients and missing custody record accepted")
	}
	var out bytes.Buffer
	saved.SnapshotCustody.WriteInstructions(&out)
	for _, want := range []string{p.SnapshotCustody.PrimaryPath, p.SnapshotCustody.RecoveryPath, "offline storage"} {
		if !strings.Contains(out.String(), want) {
			t.Fatal("review did not report both identity paths and offline storage instructions")
		}
	}
	primary, recovery := saved.SnapshotCustody.PrimaryPath, saved.SnapshotCustody.RecoveryPath
	if err := os.Chmod(primary, 0644); err != nil {
		t.Fatal(err)
	}
	if err := VerifyPreparedScaffold(saved); err == nil {
		t.Fatal("insecure key mode accepted")
	}
	if err := os.Chmod(primary, 0600); err != nil {
		t.Fatal(err)
	}
	guard := func(context.Context) error { return os.Remove(recovery) }
	if err := PublishPreparedScaffold(t.Context(), saved, fleet, guard); err == nil || !strings.Contains(err.Error(), "snapshot identity") {
		t.Fatalf("lost recovery key should block publication, got %v", err)
	}
	if _, err := os.Stat(filepath.Join(fleet, "clusters")); !os.IsNotExist(err) {
		t.Fatal("published despite missing key")
	}
	if err := exec.CommandContext(t.Context(), "age-keygen", "-o", recovery).Run(); err != nil {
		t.Fatal(err)
	}
	if err := VerifyPreparedScaffold(saved); err == nil || !strings.Contains(err.Error(), "recipients differ") {
		t.Fatalf("replaced recovery key accepted: %v", err)
	}
}
