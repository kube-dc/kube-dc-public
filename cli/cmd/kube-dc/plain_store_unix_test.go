//go:build !windows

package main

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"syscall"
	"testing"
	"time"

	"github.com/shalb/kube-dc/cli/internal/config"
	"github.com/shalb/kube-dc/cli/internal/kubeconfig"
	"github.com/shalb/kube-dc/cli/pkg/credential"
)

// Login and logout of an ordinary sign-in work on a home folder whose
// filesystem is not supported by kube-dc session and cannot lock, below a
// folder the group can write to. Login restricts the credential folder.
func TestLoginAndLogoutOnAnUnsupportedHome(t *testing.T) {
	s, mgr := newCmdSession(t, time.Hour)
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(home, ".kube-dc", "credentials")
	prevFS, prevLock := config.CheckFilesystem, config.TryLock
	t.Cleanup(func() { config.CheckFilesystem, config.TryLock = prevFS, prevLock })
	config.CheckFilesystem = func(path string) error {
		return &config.UnsafeStoreError{Path: path, Reason: "is on a test filesystem that cannot be used"}
	}
	config.TryLock = func(*os.File) (bool, error) { return false, syscall.ENOLCK }
	if err := os.Chmod(filepath.Dir(dir), 0770); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0755); err != nil {
		t.Fatal(err)
	}

	next, err := mgr.LoadForRealm(cmdSessServer, "acme")
	if err != nil {
		t.Fatal(err)
	}
	next.Generation = config.NewGeneration()
	t.Setenv("KUBECONFIG", filepath.Join(home, "kubeconfig"))
	kubeMgr, err := kubeconfig.NewManager()
	if err != nil {
		t.Fatal(err)
	}
	guard := &loginGuard{exit: func(int) {}, stderr: io.Discard}
	if err := storeLogin(guard, mgr, next, kubeMgr, nil); err != nil {
		t.Fatalf("login: %v", err)
	}
	stored, err := mgr.LoadForRealm(cmdSessServer, "acme")
	if err != nil || stored.Generation != next.Generation {
		t.Fatalf("the login was not stored: %v", err)
	}
	if info, err := os.Stat(dir); err != nil || info.Mode().Perm() != 0700 {
		t.Errorf("the credential folder after a login: %v, %v", info.Mode(), err)
	}

	stdout, _, code := runSession(t, nil, sessionArgs(s, "status")...)
	if code != exitSessionOther || stdout != "" {
		t.Fatalf("session status: exit %d, %q", code, stdout)
	}
	if err := runLogout(cmdSessServer, false, false); err != nil {
		t.Fatalf("logout: %v", err)
	}
	if left, _ := filepath.Glob(filepath.Join(dir, "*.json")); len(left) != 0 {
		t.Fatalf("left after the logout: %v", left)
	}
}

// What Kube-DC Desktop reads to decide whether it can use this kube-dc.
func TestVersionJSON(t *testing.T) {
	var out bytes.Buffer
	cmd := versionCmd()
	cmd.SetOut(&out)
	cmd.SetArgs([]string{"-o", "json"})
	if err := cmd.Execute(); err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal(out.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	apis, _ := got["sessionApiVersions"].([]any)
	if got["version"] != version || len(apis) != 1 || apis[0] != credential.SessionAPIVersion {
		t.Fatalf("got %s", out.String())
	}
	// session login runs on every system this file is built for.
	if got["sessionLogin"] != true {
		t.Fatalf("sessionLogin: got %s", out.String())
	}
	if apis, _ := got["vpnApiVersions"].([]any); len(apis) != 1 || apis[0] != "vpn.kube-dc.com/v1" {
		t.Fatalf("vpnApiVersions: got %s", out.String())
	}
	if got["vpnConnect"] != (runtime.GOOS == "linux") {
		t.Fatalf("vpnConnect: got %s", out.String())
	}
}
