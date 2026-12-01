package kubeconfig

import (
	"os"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

func userExec(t *testing.T, m *Manager, name string) *ExecConfig {
	t.Helper()
	cfg, err := m.Load()
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	for _, u := range cfg.Users {
		if u.Name == name {
			return u.User.Exec
		}
	}
	t.Fatalf("user %q not written", name)
	return nil
}

// Without ExecCommand the plugin is `kube-dc`, found through PATH: the
// behaviour every existing CLI user has.
func TestAddKubeDCContext_ExecCommandDefaultsToKubeDCOnPath(t *testing.T) {
	m, path := newTestManager(t)
	if err := m.AddKubeDCContext(AddContextParams{
		Server: "https://kube-api.example.com:6443", ClusterName: "c", UserName: "u", ContextName: "kube-dc/example.com/acme/dev", Realm: "acme",
	}); err != nil {
		t.Fatal(err)
	}
	exec := userExec(t, m, "u")
	if exec.Command != "kube-dc" || DefaultExecCommand != "kube-dc" {
		t.Fatalf("command = %q, want kube-dc", exec.Command)
	}
	if got := strings.Join(exec.Args, " "); got != "credential --server https://kube-api.example.com:6443 --realm acme" {
		t.Fatalf("args = %q", got)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), "command: kube-dc\n") {
		t.Fatalf("file does not name the plain command:\n%s", raw)
	}
}

// The path is written as given, for a new user entry and over an existing
// one, and reads back unchanged in the forms of all three systems: spaces,
// backslashes, a drive letter and a UNC share survive the YAML round trip.
func TestAddKubeDCContext_ExecCommandIsWrittenVerbatim(t *testing.T) {
	paths := []string{
		"/home/someone/.config/Kube-DC Desktop/bin/kube-dc",
		"/Users/some one/Library/Application Support/Kube-DC Desktop/bin/kube-dc",
		`C:\Users\some one\AppData\Roaming\Kube-DC Desktop\bin\kube-dc.exe`,
		`\\fileserver\profiles\someone\Kube-DC Desktop\bin\kube-dc.exe`,
		"/opt/kube-dc: test/'quoted' \"name\" #1/kube-dc",
	}
	for _, p := range paths {
		m, path := newTestManager(t)
		params := AddContextParams{
			Server: "https://kube-api.example.com:6443", ClusterName: "c", UserName: "u", ContextName: "ctx", ExecCommand: p,
		}
		if err := m.AddKubeDCContext(params); err != nil {
			t.Fatalf("%s: %v", p, err)
		}
		if got := userExec(t, m, "u").Command; got != p {
			t.Fatalf("new user: command = %q, want %q", got, p)
		}
		// The file itself, read by a plain YAML decoder as kubectl would.
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		var generic map[string]any
		if err := yaml.Unmarshal(raw, &generic); err != nil {
			t.Fatalf("%s: %v", p, err)
		}
		users := generic["users"].([]any)
		cmd := users[0].(map[string]any)["user"].(map[string]any)["exec"].(map[string]any)["command"]
		if cmd != p {
			t.Fatalf("decoded command = %#v, want %q", cmd, p)
		}

		// A second login without the option goes back to the default ...
		params.ExecCommand = ""
		if err := m.AddKubeDCContext(params); err != nil {
			t.Fatal(err)
		}
		if got := userExec(t, m, "u").Command; got != "kube-dc" {
			t.Fatalf("existing user without ExecCommand: command = %q", got)
		}
		// ... and one with it replaces the existing entry's command.
		params.ExecCommand = p
		if err := m.AddKubeDCContext(params); err != nil {
			t.Fatal(err)
		}
		if got := userExec(t, m, "u").Command; got != p {
			t.Fatalf("existing user: command = %q, want %q", got, p)
		}
	}
}

// Only the user entries this login writes change: another identity's
// plugin command is left as it was.
func TestAddKubeDCContext_ExecCommandLeavesOtherUsersAlone(t *testing.T) {
	m, path := newTestManager(t)
	writeConfig(t, path, &Config{
		APIVersion: "v1", Kind: "Config",
		Users: []NamedUser{{Name: "kube-dc@other.example/org", User: User{Exec: &ExecConfig{APIVersion: "client.authentication.k8s.io/v1", Command: "kube-dc", Args: []string{"credential"}}}}},
	})
	if err := m.AddKubeDCContext(AddContextParams{
		Server: "https://kube-api.example.com:6443", ClusterName: "c", UserName: "u", ContextName: "ctx", ExecCommand: "/opt/app/bin/kube-dc",
	}); err != nil {
		t.Fatal(err)
	}
	if got := userExec(t, m, "kube-dc@other.example/org").Command; got != "kube-dc" {
		t.Fatalf("other user's command = %q", got)
	}
	if got := userExec(t, m, "u").Command; got != "/opt/app/bin/kube-dc" {
		t.Fatalf("command = %q", got)
	}
}

func TestIsKubeDCExecCommand(t *testing.T) {
	ours := []string{
		"kube-dc",
		"/usr/local/bin/kube-dc",
		"/Users/some one/Library/Application Support/Kube-DC Desktop/bin/kube-dc",
		`C:\Users\a b\AppData\Roaming\Kube-DC Desktop\bin\kube-dc.exe`,
		`C:\tools\KUBE-DC.EXE`,
		"kube-dc.exe",
	}
	for _, c := range ours {
		if !IsKubeDCExecCommand(c) {
			t.Errorf("%q: not recognised", c)
		}
	}
	for _, c := range []string{"", "aws", "/usr/bin/kube-dc-other", "/opt/kube-dc/bin/kubectl", `C:\kube-dc\other.exe`, "kube-dc.sh", "/opt/kube-dc/"} {
		if IsKubeDCExecCommand(c) {
			t.Errorf("%q: recognised as kube-dc", c)
		}
	}
}
