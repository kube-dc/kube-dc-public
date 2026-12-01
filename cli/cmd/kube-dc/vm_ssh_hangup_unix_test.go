//go:build unix

package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/shalb/kube-dc/cli/internal/backend"
)

func TestVMSSHHangupRemovesCredentials(t *testing.T) {
	const helper = "KUBE_DC_TEST_VM_SSH_HANGUP"
	if readyFile := os.Getenv(helper); readyFile != "" {
		ctx, stop := vmSSHContext(context.Background())
		defer stop()
		var tempDir string
		err := openVMSSH(ctx, testVMSSHUID, false, func(_ context.Context, public string) (*backend.VMSSHCertificate, error) {
			key, ok := parseSingleVMSSHPublicKey(public)
			if !ok {
				t.Fatal("unexpected public key")
			}
			issued := testVMSSHCertificate(t, key, time.Now(), nil)
			return &issued, nil
		}, func(dir string, _ *backend.VMSSHCertificate) error {
			tempDir = dir
			if err := os.WriteFile(readyFile, []byte(dir), 0600); err != nil {
				return err
			}
			<-ctx.Done()
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(tempDir); !os.IsNotExist(err) {
			t.Fatalf("credentials survived SIGHUP: %v", err)
		}
		return
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	readyFile := filepath.Join(t.TempDir(), "ready")
	child := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestVMSSHHangupRemovesCredentials$")
	child.Env = append(os.Environ(), helper+"="+readyFile)
	output := make(chan error, 1)
	if err := child.Start(); err != nil {
		t.Fatal(err)
	}
	go func() { output <- child.Wait() }()
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	for {
		dir, err := os.ReadFile(readyFile)
		if err == nil && len(dir) > 0 {
			t.Cleanup(func() { _ = os.RemoveAll(string(dir)) })
			break
		}
		select {
		case err := <-output:
			t.Fatalf("SSH command stopped before creating credentials: %v", err)
		case <-ticker.C:
		case <-ctx.Done():
			t.Fatal("timed out waiting for managed SSH credentials")
		}
	}
	if err := child.Process.Signal(syscall.SIGHUP); err != nil {
		t.Fatal(err)
	}
	if err := <-output; err != nil {
		t.Fatalf("SSH command did not cleanly handle SIGHUP: %v", err)
	}
}
