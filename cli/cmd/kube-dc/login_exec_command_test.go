package main

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// The path forms of all three systems, whatever system runs the test.
var execCommandForms = []struct {
	goos  string
	path  string
	valid bool
}{
	// Linux
	{"linux", "/home/someone/.config/Kube-DC Desktop/bin/kube-dc", true},
	{"linux", "/opt/kube-dc", true},
	{"linux", "kube-dc", false},
	{"linux", "./bin/kube-dc", false},
	{"linux", "~/bin/kube-dc", false},
	{"linux", `C:\Users\someone\kube-dc.exe`, false},
	{"linux", "", false},
	// macOS
	{"darwin", "/Users/some one/Library/Application Support/Kube-DC Desktop/bin/kube-dc", true},
	{"darwin", "Library/Application Support/Kube-DC Desktop/bin/kube-dc", false},
	// Windows
	{"windows", `C:\Users\some one\AppData\Roaming\Kube-DC Desktop\bin\kube-dc.exe`, true},
	{"windows", `c:/Users/someone/AppData/Roaming/Kube-DC Desktop/bin/kube-dc.exe`, true},
	{"windows", `\\fileserver\profiles\someone\kube-dc.exe`, true},
	{"windows", `\\?\C:\Users\someone\kube-dc.exe`, true},
	{"windows", `\Users\someone\kube-dc.exe`, false},  // rooted on the current drive
	{"windows", `C:Users\someone\kube-dc.exe`, false}, // relative to the drive's folder
	{"windows", `kube-dc.exe`, false},
	// filepath.IsAbs accepts these three on Windows; this rule is stricter.
	{"windows", `\\fileserver`, false},
	{"windows", `\\fileserver\`, false},
	{"windows", `1:\kube-dc.exe`, false},
	{"windows", `\??\C:\kube-dc.exe`, false},
	{"windows", "/home/someone/kube-dc", false},
}

func TestCheckExecCommandFormOnEachSystem(t *testing.T) {
	for _, c := range execCommandForms {
		err := checkExecCommandForm(c.goos, c.path)
		if (err == nil) != c.valid {
			t.Errorf("%s %q: err = %v, want valid=%v", c.goos, c.path, err, c.valid)
		}
	}
	for _, goos := range []string{"linux", "darwin", "windows"} {
		if err := checkExecCommandForm(goos, "/opt/kube-dc\n/evil"); err == nil {
			t.Errorf("%s: a newline was accepted", goos)
		}
		if err := checkExecCommandForm(goos, "/opt/\xff/kube-dc"); err == nil {
			t.Errorf("%s: invalid UTF-8 was accepted", goos)
		}
	}
}

// Checked against the standard library on the system running the test: outside
// Windows the rule is filepath.IsAbs's exactly; on Windows it is stricter, so
// everything it accepts must be absolute for filepath.IsAbs as well. The
// Windows rows run this comparison only on a Windows host.
func TestIsAbsoluteOnAgainstFilepath(t *testing.T) {
	for _, c := range execCommandForms {
		if (c.goos == "windows") != (runtime.GOOS == "windows") {
			continue
		}
		got, std := isAbsoluteOn(runtime.GOOS, c.path), filepath.IsAbs(c.path)
		if runtime.GOOS != "windows" && got != std {
			t.Errorf("%q: isAbsoluteOn = %v, filepath.IsAbs = %v", c.path, got, std)
		}
		if got && !std {
			t.Errorf("%q: accepted here but not absolute for filepath.IsAbs", c.path)
		}
	}
}

func TestResolveExecCommand(t *testing.T) {
	if got, err := resolveExecCommand(""); err != nil || got != "" {
		t.Fatalf("empty: %q, %v", got, err)
	}
	dir := t.TempDir()
	binary := filepath.Join(dir, "with space", "kube-dc")
	if err := os.MkdirAll(filepath.Dir(binary), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(binary, []byte("stand-in"), 0o755); err != nil {
		t.Fatal(err)
	}
	got, err := resolveExecCommand(binary)
	if err != nil || got != binary {
		t.Fatalf("existing binary: %q, %v", got, err)
	}
	// An uncleaned absolute path is written cleaned.
	messy := filepath.Join(dir, "with space") + string(filepath.Separator) + "." + string(filepath.Separator) + "kube-dc"
	if got, err := resolveExecCommand(messy); err != nil || got != binary {
		t.Fatalf("uncleaned path: %q, %v", got, err)
	}

	refused := map[string]string{
		"relative":  "kube-dc",
		"missing":   filepath.Join(dir, "missing"),
		"directory": dir,
	}
	if runtime.GOOS != "windows" {
		plain := filepath.Join(dir, "not-executable")
		if err := os.WriteFile(plain, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
		refused["not executable"] = plain
	}
	for what, value := range refused {
		if got, err := resolveExecCommand(value); err == nil {
			t.Errorf("%s: accepted as %q", what, got)
		} else if !strings.HasPrefix(err.Error(), "--exec-command") {
			t.Errorf("%s: error does not name the flag: %v", what, err)
		}
	}
}

// A wrong value stops the login before any network request: the domain here
// does not resolve, so reaching the network would fail differently.
func TestLoginRefusesABadExecCommandBeforeTheNetwork(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("KUBECONFIG", filepath.Join(t.TempDir(), "config"))
	t.Setenv("KUBE_DC_NO_UPDATE", "1")
	for _, value := range []string{"kube-dc", filepath.Join(t.TempDir(), "missing")} {
		root := newRootCmd()
		root.SetArgs([]string{"login", "--domain", "example.invalid", "--org", "acme", "--exec-command", value})
		root.SetOut(&strings.Builder{})
		root.SetErr(&strings.Builder{})
		err := root.Execute()
		if err == nil || !strings.HasPrefix(err.Error(), "--exec-command") {
			t.Fatalf("%q: err = %v", value, err)
		}
	}
}

func TestLoginExecCommandFlagIsOptional(t *testing.T) {
	flag := loginCmd().Flags().Lookup("exec-command")
	if flag == nil {
		t.Fatal("login has no --exec-command")
	}
	if flag.DefValue != "" {
		t.Fatalf("default = %q, want empty (kube-dc through PATH)", flag.DefValue)
	}
}

// Both logins carry the checked command into the context they write, and
// the default (no flag) stays empty, which the kubeconfig manager writes as
// `kube-dc`.
func TestLoginContextParamsCarryTheExecCommand(t *testing.T) {
	const path = "/opt/Kube-DC Desktop/bin/kube-dc"
	tenant := tenantContextParams("example.com", "acme", "https://kube-api.example.com:6443", "acme-dev", "", false, true, path)
	if tenant.ExecCommand != path {
		t.Fatalf("tenant ExecCommand = %q", tenant.ExecCommand)
	}
	admin := adminContextParams("example.com", "https://kube-api.example.com:6443", "", false, false, path)
	if admin.ExecCommand != path || admin.Realm != "master" || admin.ContextName != "kube-dc/example.com/admin" || !admin.SetCurrent {
		t.Fatalf("admin params = %+v", admin)
	}
	if tenantContextParams("example.com", "acme", "s", "acme-dev", "", false, true, "").ExecCommand != "" ||
		adminContextParams("example.com", "s", "", false, false, "").ExecCommand != "" {
		t.Fatal("the default is not empty")
	}
}
