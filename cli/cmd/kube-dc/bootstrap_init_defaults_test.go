package main

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/shalb/kube-dc/cli/internal/bootstrap/clusterinit"
	"github.com/spf13/pflag"
)

// init's flag defaults are clusterinit.InitDefaults, which the engine's
// draft starts from: every flag of `bootstrap init` with a default other
// than empty, false or zero has its value there, and a new one fails this
// test until it is added.
func TestInitFlagDefaultsAreInitDefaults(t *testing.T) {
	repo := ""
	cmd := bootstrapInitCmd(&repo)
	d := clusterinit.InitDefaults()
	want := map[string]string{
		"managed-services":       d.ManagedServicesMode,
		"image-acceleration":     fmt.Sprint(d.ImageAcceleration),
		"tls-mode":               d.TLSMode,
		"vm-storage-mode":        string(d.VMStorageMode),
		"managed-ssh-images":     d.ManagedSSHImages,
		"gpu-platform":           string(d.GPUPlatform),
		"gpu-driver-source":      string(d.GPUDriverSource),
		"gpu-operator-version":   d.GPUOperatorVersion,
		"nvidia-driver-version":  d.NVIDIADriverVersion,
		"nvidia-toolkit-version": d.NVIDIAToolkitVersion,
		"gpu-shared-allocator":   string(d.GPUSharedAllocator),
		"hami-version":           d.HAMiVersion,
		"hami-scheduler-version": d.HAMiSchedulerVersion,
	}
	seen := map[string]bool{}
	cmd.Flags().VisitAll(func(f *pflag.Flag) {
		switch f.DefValue {
		case "", "false", "0", "[]", "0s":
			return
		}
		seen[f.Name] = true
		if v, ok := want[f.Name]; !ok {
			t.Errorf("--%s defaults to %q, which clusterinit.InitDefaults does not carry", f.Name, f.DefValue)
		} else if v != f.DefValue {
			t.Errorf("--%s defaults to %q, InitDefaults to %q", f.Name, f.DefValue, v)
		}
	})
	for name := range want {
		if !seen[name] {
			t.Errorf("InitDefaults carries --%s, which has no such default", name)
		}
	}
}

// Review round 3: init's preflight reads the CA bundle with the shared
// bound and refuses one over it before anything is planned or written.
func TestBootstrapInit_RefusesAnOversizedCABundle(t *testing.T) {
	big := filepath.Join(t.TempDir(), "ca.pem")
	if err := os.WriteFile(big, bytes.Repeat([]byte("\n"), clusterinit.MaxTrustedCABundleBytes+1), 0o600); err != nil {
		t.Fatal(err)
	}
	out, err := runInitCmd(t, append(validEast1Args(), "--dry-run", "--trusted-ca-bundle="+big))
	var tooLarge *clusterinit.FileTooLargeError
	if !errors.As(err, &tooLarge) || !strings.Contains(err.Error(), "4 MiB") {
		t.Fatalf("an oversized CA bundle: %v\n%s", err, out)
	}
	if strings.Contains(out, "=== kube-dc bootstrap init — DRY RUN ===") {
		t.Fatal("a plan was shown for a refused CA bundle")
	}
}
