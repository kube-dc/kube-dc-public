//go:build !windows

package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/shalb/kube-dc/cli/internal/atomicfile"
	"github.com/shalb/kube-dc/cli/internal/config"
	"github.com/shalb/kube-dc/cli/internal/kubeconfig"
	"gopkg.in/yaml.v3"
)

// The exit test of DT1.09: a login is stopped with Ctrl+C (SIGINT), SIGTERM and
// SIGKILL at each step of storing what it got, in a separate process that runs
// the real signal handling and the real writes. Afterwards the kubeconfig is
// the previous one or the complete new one, never partial or empty, with its
// mode and every other entry intact; the sign-in is the previous one or the
// new one; and a stop that could be caught is reported by the exit code: 130
// when nothing was stored, 0 when everything was.

const (
	stopHelperEnv = "KUBE_DC_LOGIN_STOP_HELPER"
	stopAtEnv     = "KUBE_DC_LOGIN_STOP_AT"
	stopReadyEnv  = "KUBE_DC_LOGIN_STOP_READY"

	stopServer  = "https://kube-api.example.test:6443"
	stopDomain  = "example.test"
	stopOrg     = "acme"
	stopOldMode = os.FileMode(0640)
)

var stopProjects = []string{"acme-dev", "acme-prod", "acme-test"}

// stopPoints are where a login can be stopped: after the tokens arrived and
// before anything was stored, then at each step of each of the two writes.
var stopPoints = []string{
	"tokens",
	"credentials:created", "credentials:written", "credentials:synced", "credentials:renamed",
	"kubeconfig:created", "kubeconfig:written", "kubeconfig:synced", "kubeconfig:renamed",
}

func TestLoginStopKeepsTheKubeconfigWhole(t *testing.T) {
	if testing.Short() {
		t.Skip("starts 27 processes")
	}
	stops := []struct {
		name   string
		signal syscall.Signal
	}{{"SIGINT", syscall.SIGINT}, {"SIGTERM", syscall.SIGTERM}, {"SIGKILL", syscall.SIGKILL}}
	for _, stop := range stops {
		for _, point := range stopPoints {
			t.Run(stop.name+"/"+point, func(t *testing.T) {
				runStoppedLogin(t, stop.signal, point)
			})
		}
	}
}

func runStoppedLogin(t *testing.T, sig syscall.Signal, point string) {
	home := t.TempDir()
	kubeDir := filepath.Join(home, ".kube")
	if err := os.MkdirAll(kubeDir, 0700); err != nil {
		t.Fatal(err)
	}
	kubePath := filepath.Join(kubeDir, "config")
	// The test's own environment, so the store below is the helper's.
	t.Setenv("HOME", home)
	t.Setenv("KUBECONFIG", kubePath)

	// The previous state: a sign-in of the same Organization, and a kubeconfig
	// with another user's cluster, user and context and an older Kube-DC
	// context, with a mode a write must not change.
	credMgr, err := config.NewCredentialsManager()
	if err != nil {
		t.Fatal(err)
	}
	if err := credMgr.Save(stopCredentials("old")); err != nil {
		t.Fatal(err)
	}
	oldCreds := readCredentialFiles(t, home)
	oldKube := stopOldKubeconfig(t)
	if err := os.WriteFile(kubePath, oldKube, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(kubePath, stopOldMode); err != nil {
		t.Fatal(err)
	}

	ready := filepath.Join(home, "ready")
	cmd := exec.Command(os.Args[0], "-test.run=^TestLoginStopHelperProcess$", "-test.count=1")
	cmd.Env = append(os.Environ(),
		stopHelperEnv+"=1", stopAtEnv+"="+point, stopReadyEnv+"="+ready,
		"HOME="+home, "KUBECONFIG="+kubePath)
	var stderr bytes.Buffer
	cmd.Stdout = &stderr
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	exited := make(chan error, 1)
	go func() { exited <- cmd.Wait() }()

	deadline := time.After(30 * time.Second)
	for waiting := true; waiting; {
		select {
		case err := <-exited:
			t.Fatalf("helper ended before reaching %s: %v\n%s", point, err, stderr.String())
		case <-deadline:
			_ = cmd.Process.Kill()
			t.Fatalf("helper did not reach %s\n%s", point, stderr.String())
		case <-time.After(2 * time.Millisecond):
			if _, err := os.Stat(ready); err == nil {
				waiting = false
			}
		}
	}
	if err := cmd.Process.Signal(sig); err != nil {
		t.Fatal(err)
	}
	var waitErr error
	select {
	case waitErr = <-exited:
	case <-time.After(30 * time.Second):
		_ = cmd.Process.Kill()
		t.Fatalf("helper did not end after %v at %s\n%s", sig, point, stderr.String())
	}
	code, killed := exitStatus(t, waitErr)

	// What the files must hold. A caught stop before the save stores nothing;
	// during the save it stores everything. SIGKILL ends the process where it
	// stands: each file is the old one up to its rename, the new one after.
	caught := sig != syscall.SIGKILL
	wantCredsNew := point != "tokens" && (caught || !strings.HasPrefix(point, "credentials:") || point == "credentials:renamed")
	wantKubeNew := point != "tokens" && (caught || point == "kubeconfig:renamed")

	switch {
	case !caught:
		if !killed {
			t.Errorf("SIGKILL: process exited with %d, want killed", code)
		}
	case point == "tokens":
		if killed || code != exitLoginStopped {
			t.Errorf("%v before the save: exit %d (killed %v), want %d\n%s", sig, code, killed, exitLoginStopped, stderr.String())
		}
		if !strings.Contains(stderr.String(), "nothing was stored") {
			t.Errorf("no stop message:\n%s", stderr.String())
		}
	default:
		if killed || code != 0 {
			t.Errorf("%v during the save: exit %d (killed %v), want 0\n%s", sig, code, killed, stderr.String())
		}
		if !strings.Contains(stderr.String(), "its contexts were stored") {
			t.Errorf("no stop message:\n%s", stderr.String())
		}
	}

	// The sign-in.
	creds := readCredentialFiles(t, home)
	if wantCredsNew {
		if creds[stopCredentialName(t, home)] != "new" {
			t.Errorf("sign-in %v, want the new one", creds)
		}
	} else if fmt.Sprint(creds) != fmt.Sprint(oldCreds) {
		t.Errorf("sign-in %v, want the old one %v", creds, oldCreds)
	}

	// The kubeconfig: exactly the old bytes, or the complete new file.
	got, err := os.ReadFile(kubePath)
	if err != nil {
		t.Fatal(err)
	}
	info, err := os.Lstat(kubePath)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != stopOldMode || !info.Mode().IsRegular() {
		t.Errorf("kubeconfig mode %v, want %v", info.Mode(), stopOldMode)
	}
	if wantKubeNew {
		assertCompleteNewKubeconfig(t, got)
	} else if !bytes.Equal(got, oldKube) {
		t.Errorf("kubeconfig changed, want the old one:\n%s", got)
	}

	// Only SIGKILL may leave a temporary file, and only before its rename.
	temps, _ := filepath.Glob(filepath.Join(kubeDir, "*.tmp"))
	credTemps, _ := filepath.Glob(filepath.Join(home, ".kube-dc", "credentials", "*.tmp"))
	if caught && len(temps)+len(credTemps) != 0 {
		t.Errorf("temporary files left after %v: %v %v", sig, temps, credTemps)
	}
}

// TestLoginStopHelperProcess is the stopped login, run by the test above in a
// process of its own. It does nothing in an ordinary test run.
func TestLoginStopHelperProcess(t *testing.T) {
	if os.Getenv(stopHelperEnv) != "1" {
		t.Skip("helper process for TestLoginStopKeepsTheKubeconfigWhole")
	}
	point, ready := os.Getenv(stopAtEnv), os.Getenv(stopReadyEnv)

	guard := startLoginGuard()
	// Stops at point: says so, then waits until the guard has the stop that
	// the parent sends. A stop the guard acts on at once (before the save) and
	// SIGKILL end the process while it waits; one held back during the save
	// lets the save carry on.
	pause := func() {
		if err := os.WriteFile(ready, nil, 0600); err != nil {
			os.Exit(5)
		}
		for deadline := time.Now().Add(20 * time.Second); time.Now().Before(deadline); time.Sleep(time.Millisecond) {
			guard.mu.Lock()
			asked := guard.stopAsked
			guard.mu.Unlock()
			if asked {
				return
			}
		}
		os.Exit(3)
	}
	atomicfile.AtStep = func(path string, step atomicfile.Step) {
		kind := "kubeconfig"
		if strings.HasSuffix(path, ".json") {
			kind = "credentials"
		}
		if kind+":"+string(step) == point {
			pause()
		}
	}

	credMgr, err := config.NewCredentialsManager()
	if err != nil {
		os.Exit(6)
	}
	kubeMgr, err := kubeconfig.NewManager()
	if err != nil {
		os.Exit(6)
	}
	var contexts []kubeconfig.AddContextParams
	for i, ns := range stopProjects {
		contexts = append(contexts, tenantContextParams(stopDomain, stopOrg, stopServer, ns, "", false, i == 0, ""))
	}
	// The tokens have arrived.
	if point == "tokens" {
		pause()
	}
	if err := storeLogin(guard, credMgr, stopCredentials("new"), kubeMgr, contexts); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(4)
	}
}

func stopCredentials(token string) *config.Credentials {
	return &config.Credentials{
		Server:            stopServer,
		KeycloakURL:       "https://login." + stopDomain,
		Realm:             stopOrg,
		ClientID:          "kube-dc",
		AccessToken:       token,
		RefreshToken:      token,
		AccessTokenExpiry: time.Now().Add(time.Hour),
		User:              config.UserInfo{Org: stopOrg, Namespaces: stopProjects},
	}
}

// readCredentialFiles maps each credential file to the access token it holds.
// A file that does not parse fails the test: the store must never be partial.
func readCredentialFiles(t *testing.T, home string) map[string]string {
	t.Helper()
	files, _ := filepath.Glob(filepath.Join(home, ".kube-dc", "credentials", "*.json"))
	out := map[string]string{}
	for _, f := range files {
		data, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		var c config.Credentials
		if err := json.Unmarshal(data, &c); err != nil {
			t.Fatalf("credential file %s is damaged: %v\n%s", f, err, data)
		}
		out[filepath.Base(f)] = c.AccessToken
	}
	return out
}

func stopCredentialName(t *testing.T, home string) string {
	t.Helper()
	files, _ := filepath.Glob(filepath.Join(home, ".kube-dc", "credentials", "*-"+stopOrg+".json"))
	if len(files) != 1 {
		t.Fatalf("credential files %v, want one for %s", files, stopOrg)
	}
	return filepath.Base(files[0])
}

func stopOldKubeconfig(t *testing.T) []byte {
	t.Helper()
	old := &kubeconfig.Config{
		APIVersion:     "v1",
		Kind:           "Config",
		CurrentContext: "other",
		Clusters: []kubeconfig.NamedCluster{
			{Name: "other", Cluster: kubeconfig.Cluster{Server: "https://other.example:6443"}},
			{Name: "kube-dc-example.test-acme", Cluster: kubeconfig.Cluster{Server: stopServer}},
		},
		Users: []kubeconfig.NamedUser{
			{Name: "other", User: kubeconfig.User{Extra: map[string]any{"token": "other-token"}}},
			{Name: "kube-dc@example.test/acme", User: kubeconfig.User{Exec: &kubeconfig.ExecConfig{
				APIVersion: "client.authentication.k8s.io/v1", Command: "kube-dc",
				Args: []string{"credential", "--server", stopServer},
			}}},
		},
		Contexts: []kubeconfig.NamedContext{
			{Name: "other", Context: kubeconfig.Context{Cluster: "other", User: "other", Namespace: "default"}},
			{Name: "kube-dc/example.test/acme/dev", Context: kubeconfig.Context{Cluster: "kube-dc-example.test-acme", User: "kube-dc@example.test/acme", Namespace: "acme-dev"}},
		},
	}
	data, err := yaml.Marshal(old)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// assertCompleteNewKubeconfig checks that data holds every context of the
// login and every entry that was there before.
func assertCompleteNewKubeconfig(t *testing.T, data []byte) {
	t.Helper()
	var got kubeconfig.Config
	if err := yaml.Unmarshal(data, &got); err != nil {
		t.Fatalf("kubeconfig is damaged: %v\n%s", err, data)
	}
	if got.CurrentContext != "kube-dc/example.test/acme/dev" {
		t.Errorf("current-context %q, want the login's first Project", got.CurrentContext)
	}
	contexts := map[string]string{}
	for _, c := range got.Contexts {
		contexts[c.Name] = c.Context.Namespace
	}
	want := map[string]string{
		"other":                          "default",
		"kube-dc/example.test/acme/dev":  "acme-dev",
		"kube-dc/example.test/acme/prod": "acme-prod",
		"kube-dc/example.test/acme/test": "acme-test",
	}
	if fmt.Sprint(contexts) != fmt.Sprint(want) {
		t.Errorf("contexts %v, want %v", contexts, want)
	}
	users := map[string]kubeconfig.User{}
	for _, u := range got.Users {
		users[u.Name] = u.User
	}
	if len(users) != 2 || users["other"].Extra["token"] != "other-token" {
		t.Errorf("users %v: the other user's entry must survive unchanged", users)
	}
	if u := users["kube-dc@example.test/acme"]; u.Exec == nil || !strings.Contains(strings.Join(u.Exec.Args, " "), "--realm acme") {
		t.Errorf("Kube-DC user not updated: %+v", u.Exec)
	}
	if len(got.Clusters) != 2 || got.Clusters[0].Name != "other" || got.Clusters[0].Cluster.Server != "https://other.example:6443" {
		t.Errorf("clusters %+v: the other cluster must survive unchanged", got.Clusters)
	}
}

// exitStatus returns the exit code of a process that exited, or killed when a
// signal ended it.
func exitStatus(t *testing.T, err error) (code int, killed bool) {
	t.Helper()
	if err == nil {
		return 0, false
	}
	var ee *exec.ExitError
	if !errors.As(err, &ee) {
		t.Fatalf("wait: %v", err)
	}
	if ws, ok := ee.Sys().(syscall.WaitStatus); ok && ws.Signaled() {
		return -1, true
	}
	return ee.ExitCode(), false
}

// A login started under nohup keeps ignoring SIGHUP, as it did before the
// guard existed.
//
// signal.Reset does not clear the runtime's record that SIGHUP was ignored, so
// signal.Ignored(SIGHUP) stays true for the rest of this test binary. No other
// test of this package calls loginStopSignals in process (the stop test runs
// it in a helper process); a new one that does must not rely on the order.
// signal.Ignore also sets SIG_IGN in the system, which a child inherits, so a
// helper process started after this test starts with SIGHUP ignored. The
// helper is never sent SIGHUP; a stop point that sends it must run first.
func TestLoginGuardKeepsAnIgnoredSIGHUPIgnored(t *testing.T) {
	signal.Ignore(syscall.SIGHUP)
	t.Cleanup(func() { signal.Reset(syscall.SIGHUP) })
	for _, sig := range loginStopSignals() {
		if sig == syscall.SIGHUP {
			t.Fatal("an ignored SIGHUP is taken over")
		}
	}
	if len(loginStopSignals()) != 2 {
		t.Errorf("signals %v, want SIGINT and SIGTERM", loginStopSignals())
	}
}
