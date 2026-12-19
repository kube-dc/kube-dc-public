//go:build unix

package clusterinit

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

func TestPreparedPrivatePublication(t *testing.T) {
	// Umask is process-wide. Only the dedicated test subprocess changes it.
	if os.Getenv("KDC_TEST_PRIVATE_PUBLICATION") != "1" {
		cmd := exec.Command(os.Args[0], "-test.run=^"+t.Name()+"$")
		cmd.Env = append(os.Environ(), "KDC_TEST_PRIVATE_PUBLICATION=1")
		if output, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, output)
		}
		return
	}
	old := syscall.Umask(0o077)
	defer syscall.Umask(old)
	prepared, fleet := preparedFixtureWithHooks(t, func(root string) {
		// Simulate a checkout made with an earlier, more permissive mask.
		if err := os.Chmod(filepath.Join(root, "addons", "metallb", "kustomization.yaml"), 0o644); err != nil {
			t.Fatal(err)
		}
	}, nil)
	if err := PublishPreparedScaffold(context.Background(), prepared, fleet, func(context.Context) error { return nil }); err != nil {
		t.Fatal(err)
	}
	if err := VerifyPreparedPublication(prepared); err != nil {
		t.Fatal(err)
	}
	name := filepath.Join(fleet, "clusters", "demo", "cluster-config.env")
	info, err := os.Stat(name)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("published manifest mode: %v, %v", info, err)
	}
	if err := os.Chmod(name, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := VerifyPreparedPublication(prepared); err == nil {
		t.Fatal("accepted permission drift")
	}

	syscall.Umask(0o022)
	reviewed, destination := preparedFixture(t)
	syscall.Umask(0o077)
	err = PublishPreparedScaffold(context.Background(), reviewed, destination, func(context.Context) error {
		t.Fatal("permission mismatch reached the write guard")
		return nil
	})
	if err == nil || !strings.Contains(err.Error(), "permissions changed") {
		t.Fatalf("expected changed permission refusal, got %v", err)
	}
	if _, err := os.Lstat(filepath.Join(destination, "clusters", reviewed.Cluster)); !os.IsNotExist(err) {
		t.Fatal("created a partial installation")
	}
}
