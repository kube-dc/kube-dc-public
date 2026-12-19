package main

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBootstrapVMGoldensMoveGuards(t *testing.T) {
	fleet := t.TempDir()
	write := func(rel, body string) string {
		t.Helper()
		path := filepath.Join(fleet, rel)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	previous := write("before.env", "DOMAIN=example.test\n")
	write("clusters/test/cluster-config.env", `VM_PREPARED_STORAGE_CLASS=fast-block
VM_PREPARED_SNAPSHOT_CLASS=fast-retain
VM_PREPARED_CSI_DRIVER=fast.test
VM_PREPARED_FLUX_DEPENDENCY=fast
`)
	insecure := write("insecure.yaml", `apiVersion: v1
kind: Config
clusters:
- name: test
  cluster: {server: "https://127.0.0.1:1", insecure-skip-tls-verify: true}
contexts:
- name: test
  context: {cluster: test, user: test}
current-context: test
users:
- name: test
  user: {}
`)
	t.Setenv("KUBE_DC_FLEET", fleet)
	missing := filepath.Join(fleet, "absent")
	change := []string{"switch-class", "test", "--from-config", previous, "--kubeconfig", insecure, "--cluster-uid", "fixture"}
	for _, tc := range []struct {
		name, repo string
		args       []string
		want       string
	}{
		{"required flags", fleet, []string{"switch-class", "test"}, "required flag"},
		{"verified TLS", fleet, change, "verified TLS"},
		{"refuse fallback on switch", missing, change, missing},
		{"refuse fallback on move", missing, []string{"test", "--move-from-config", previous}, missing},
		{"empty previous", fleet, []string{"test", "--move-from-config", ""}, "requires a saved"},
		{"no partial move", fleet, []string{"test", "--move-from-config", previous, "--family", "debian-13"}, "none of the others"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cmd := bootstrapVMGoldensCmd(&tc.repo)
			cmd.SetOut(io.Discard)
			cmd.SetErr(io.Discard)
			cmd.SetArgs(tc.args)
			if err := cmd.Execute(); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("want %q, got %v", tc.want, err)
			}
		})
	}
}
