package kubeconfig

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/shalb/kube-dc/cli/internal/atomicfile"
)

// othersConfig is a kubeconfig with entries that are not Kube-DC's, which a
// login must keep.
func othersConfig() *Config {
	return &Config{
		APIVersion:     "v1",
		Kind:           "Config",
		CurrentContext: "other",
		Clusters:       []NamedCluster{{Name: "other", Cluster: Cluster{Server: "https://other.example:6443"}}},
		Users:          []NamedUser{{Name: "other", User: User{Extra: map[string]any{"token": "other-token"}}}},
		Contexts:       []NamedContext{{Name: "other", Context: Context{Cluster: "other", User: "other"}}},
	}
}

func projectParams(projects ...string) []AddContextParams {
	var out []AddContextParams
	for i, p := range projects {
		out = append(out, AddContextParams{
			Server:      "https://kube-api.example.test:6443",
			ClusterName: "kube-dc-example.test-acme",
			UserName:    "kube-dc@example.test/acme",
			ContextName: "kube-dc/example.test/acme/" + p,
			Namespace:   "acme-" + p,
			SetCurrent:  i == 0,
			Realm:       "acme",
		})
	}
	return out
}

// countRenames counts the kubeconfig replacements made while the test runs.
func countRenames(t *testing.T) *int {
	n := new(int)
	atomicfile.AtStep = func(_ string, step atomicfile.Step) {
		if step == atomicfile.StepRenamed {
			*n++
		}
	}
	t.Cleanup(func() { atomicfile.AtStep = nil })
	return n
}

// A login writes all of its contexts in one save and keeps everything else.
func TestAddKubeDCContextsWritesOnceAndKeepsOtherEntries(t *testing.T) {
	m, path := newTestManager(t)
	writeConfig(t, path, othersConfig())
	renames := countRenames(t)

	if err := m.AddKubeDCContexts(projectParams("dev", "prod", "test")); err != nil {
		t.Fatal(err)
	}
	if *renames != 1 {
		t.Errorf("%d saves, want 1 for all contexts", *renames)
	}
	got, err := m.Load()
	if err != nil {
		t.Fatal(err)
	}
	if got.CurrentContext != "kube-dc/example.test/acme/dev" {
		t.Errorf("current-context %q", got.CurrentContext)
	}
	names := map[string]bool{}
	for _, c := range got.Contexts {
		names[c.Name] = true
	}
	for _, want := range []string{"other", "kube-dc/example.test/acme/dev", "kube-dc/example.test/acme/prod", "kube-dc/example.test/acme/test"} {
		if !names[want] {
			t.Errorf("context %q missing; have %v", want, names)
		}
	}
	if len(got.Clusters) != 2 || len(got.Users) != 2 {
		t.Errorf("clusters %d users %d, want 2 and 2", len(got.Clusters), len(got.Users))
	}
	if got.Users[0].User.Extra["token"] != "other-token" {
		t.Errorf("other user's entry changed: %+v", got.Users[0])
	}
}

// One context in the list that cannot be written stops the whole save.
func TestAddKubeDCContextsRefusesBeforeWriting(t *testing.T) {
	m, path := newTestManager(t)
	writeConfig(t, path, othersConfig())
	before := readBytes(t, path)
	params := projectParams("dev", "prod")
	params[1].UseSystemCA = true
	params[1].CACert = "pem"
	if err := m.AddKubeDCContexts(params); err == nil {
		t.Fatal("conflicting trust settings accepted")
	}
	if string(readBytes(t, path)) != string(before) {
		t.Error("kubeconfig changed")
	}
}

func TestAddKubeDCContextsWithNoneWritesNothing(t *testing.T) {
	m, path := newTestManager(t)
	if err := m.AddKubeDCContexts(nil); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("kubeconfig created for no contexts: %v", err)
	}
}

func TestSaveKeepsTheFileMode(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no permission bits on Windows")
	}
	for _, mode := range []os.FileMode{0600, 0640, 0644} {
		m, path := newTestManager(t)
		writeConfig(t, path, othersConfig())
		if err := os.Chmod(path, mode); err != nil {
			t.Fatal(err)
		}
		if err := m.AddKubeDCContexts(projectParams("dev")); err != nil {
			t.Fatal(err)
		}
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm() != mode {
			t.Errorf("mode %o after save, want %o", info.Mode().Perm(), mode)
		}
	}
}

func TestSaveCreatesANewFile0600(t *testing.T) {
	m, path := newTestManager(t)
	if err := m.AddKubeDCContexts(projectParams("dev")); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0600 {
		t.Errorf("new kubeconfig mode %o, want 600", info.Mode().Perm())
	}
}

// ~/.kube/config is often a link into a dotfiles folder. The rename must
// replace the file the link names, not the link.
func TestSaveFollowsSymbolicLinks(t *testing.T) {
	dir := t.TempDir()
	real := filepath.Join(dir, "dotfiles", "kubeconfig")
	if err := os.MkdirAll(filepath.Dir(real), 0700); err != nil {
		t.Fatal(err)
	}
	writeConfig(t, real, othersConfig())
	link := filepath.Join(dir, "config")
	if err := os.Symlink(filepath.Join("dotfiles", "kubeconfig"), link); err != nil {
		t.Skipf("cannot create a symbolic link here: %v", err)
	}
	m := &Manager{path: link}
	if err := m.AddKubeDCContexts(projectParams("dev")); err != nil {
		t.Fatal(err)
	}
	info, err := os.Lstat(link)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode()&os.ModeSymlink == 0 {
		t.Fatal("the link was replaced by a file")
	}
	got, err := (&Manager{path: real}).Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Contexts) != 2 {
		t.Errorf("the linked file has %d contexts, want 2", len(got.Contexts))
	}
	if left, _ := filepath.Glob(filepath.Join(dir, "*.tmp")); len(left) != 0 {
		t.Errorf("temporary files beside the link: %v", left)
	}
}

// A link whose file does not exist yet gets the file, as a write through the
// link would create it.
func TestSaveThroughADanglingLinkCreatesItsFile(t *testing.T) {
	dir := t.TempDir()
	real := filepath.Join(dir, "kubeconfig")
	link := filepath.Join(dir, "config")
	if err := os.Symlink(real, link); err != nil {
		t.Skipf("cannot create a symbolic link here: %v", err)
	}
	if err := (&Manager{path: link}).AddKubeDCContexts(projectParams("dev")); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Lstat(link); err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("link not kept: %v", err)
	}
	if _, err := os.Stat(real); err != nil {
		t.Fatalf("linked file not created: %v", err)
	}
}

// A read-only kubeconfig was refused by the write in place; the rename alone
// would replace it, so Save checks first.
func TestSaveRefusesAReadOnlyKubeconfig(t *testing.T) {
	if runtime.GOOS != "windows" && os.Getuid() == 0 {
		t.Skip("root may write any file")
	}
	m, path := newTestManager(t)
	writeConfig(t, path, othersConfig())
	before := readBytes(t, path)
	if err := os.Chmod(path, 0400); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(path, 0600) })
	if err := m.AddKubeDCContexts(projectParams("dev")); err == nil {
		t.Fatal("a read-only kubeconfig was replaced")
	}
	if string(readBytes(t, path)) != string(before) {
		t.Error("kubeconfig changed")
	}
}

func readBytes(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// A relative link whose folder is itself reached through a link resolves as
// the system resolves it: "../" goes up from the real folder, not the link.
func TestSaveFollowsRelativeLinksThroughLinkedFolders(t *testing.T) {
	for _, exists := range []bool{true, false} {
		dir := t.TempDir()
		realDir := filepath.Join(dir, "real", "kube")
		dotfiles := filepath.Join(dir, "real", "dotfiles")
		for _, d := range []string{realDir, dotfiles} {
			if err := os.MkdirAll(d, 0700); err != nil {
				t.Fatal(err)
			}
		}
		target := filepath.Join(dotfiles, "kubeconfig")
		if exists {
			writeConfig(t, target, othersConfig())
		}
		linkDir := filepath.Join(dir, "kube")
		if err := os.Symlink(realDir, linkDir); err != nil {
			t.Skipf("cannot create a symbolic link here: %v", err)
		}
		if err := os.Symlink(filepath.Join("..", "dotfiles", "kubeconfig"), filepath.Join(realDir, "config")); err != nil {
			t.Fatal(err)
		}
		m := &Manager{path: filepath.Join(linkDir, "config")}
		if err := m.AddKubeDCContexts(projectParams("dev")); err != nil {
			t.Fatalf("exists=%v: %v", exists, err)
		}
		got, err := (&Manager{path: target}).Load()
		if err != nil {
			t.Fatal(err)
		}
		want := 1
		if exists {
			want = 2
		}
		if len(got.Contexts) != want {
			t.Errorf("exists=%v: the linked file has %d contexts, want %d", exists, len(got.Contexts), want)
		}
		if _, err := os.Stat(filepath.Join(dir, "dotfiles")); !os.IsNotExist(err) {
			t.Errorf("exists=%v: wrote beside the link folder instead of the real one", exists)
		}
	}
}

// KUBECONFIG=/dev/null keeps no kubeconfig: the login writes into it as
// before, and the device is not replaced.
func TestSaveWritesADeviceInPlace(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no /dev/null")
	}
	before, err := os.Lstat(os.DevNull)
	if err != nil {
		t.Skip(err)
	}
	if err := (&Manager{path: os.DevNull}).AddKubeDCContexts(projectParams("dev")); err != nil {
		t.Fatalf("writing to %s: %v", os.DevNull, err)
	}
	after, err := os.Lstat(os.DevNull)
	if err != nil {
		t.Fatal(err)
	}
	if after.Mode() != before.Mode() || !os.SameFile(before, after) {
		t.Errorf("%s changed: %v -> %v", os.DevNull, before.Mode(), after.Mode())
	}
}
