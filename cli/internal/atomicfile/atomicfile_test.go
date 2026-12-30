package atomicfile

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestWriteCreatesTheFileWithItsMode(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config")
	if err := Write(path, []byte("new"), 0600); err != nil {
		t.Fatal(err)
	}
	assertFile(t, path, "new")
	if runtime.GOOS != "windows" {
		if mode := mustStat(t, path).Mode().Perm(); mode != 0600 {
			t.Errorf("mode %o, want 600", mode)
		}
	}
	assertNoTemps(t, filepath.Dir(path))
}

func TestReplaceKeepsTheMode(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows has no permission bits beyond read-only")
	}
	path := filepath.Join(t.TempDir(), "config")
	if err := os.WriteFile(path, []byte("old"), 0600); err != nil {
		t.Fatal(err)
	}
	// Set after creation: the umask does not narrow it.
	if err := os.Chmod(path, 0644); err != nil {
		t.Fatal(err)
	}
	if err := Replace(path, []byte("new"), mustStat(t, path)); err != nil {
		t.Fatal(err)
	}
	assertFile(t, path, "new")
	if mode := mustStat(t, path).Mode().Perm(); mode != 0644 {
		t.Errorf("mode %o, want 644 as before", mode)
	}
	assertNoTemps(t, filepath.Dir(path))
}

// The steps tests stop a process at come in this order, the destination is
// still the previous file until the rename, and the new one after it.
func TestStepsInOrder(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config")
	if err := os.WriteFile(path, []byte("old"), 0600); err != nil {
		t.Fatal(err)
	}
	var steps []Step
	AtStep = func(p string, step Step) {
		if p != path {
			t.Errorf("step %s for %s, want %s", step, p, path)
		}
		steps = append(steps, step)
		want := "old"
		if step == StepRenamed {
			want = "new"
		}
		assertFile(t, path, want)
	}
	t.Cleanup(func() { AtStep = nil })
	if err := Write(path, []byte("new"), 0600); err != nil {
		t.Fatal(err)
	}
	want := []Step{StepCreated, StepWritten, StepSynced, StepRenamed}
	if len(steps) != len(want) {
		t.Fatalf("steps %v, want %v", steps, want)
	}
	for i := range want {
		if steps[i] != want[i] {
			t.Fatalf("steps %v, want %v", steps, want)
		}
	}
}

// A write that cannot be published leaves the previous file and no temporary
// file behind.
func TestFailedWriteLeavesThePreviousFile(t *testing.T) {
	dir := t.TempDir()
	// A directory where the file should be: the rename over it fails.
	path := filepath.Join(dir, "config")
	if err := os.Mkdir(path, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(path, "inside"), []byte("x"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := Write(path, []byte("new"), 0600); err == nil {
		t.Fatal("replacing a non-empty directory succeeded")
	}
	if !mustStat(t, path).IsDir() {
		t.Error("the directory was replaced")
	}
	assertNoTemps(t, dir)
}

func mustStat(t *testing.T, path string) os.FileInfo {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	return info
}

func assertFile(t *testing.T, path, want string) {
	t.Helper()
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, []byte(want)) {
		t.Errorf("%s holds %q, want %q", path, got, want)
	}
}

func assertNoTemps(t *testing.T, dir string) {
	t.Helper()
	if left, _ := filepath.Glob(filepath.Join(dir, "*.tmp")); len(left) != 0 {
		t.Errorf("temporary files left: %v", left)
	}
}

func TestRemove(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state")
	if err := os.WriteFile(path, []byte("x"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := Remove(path); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("not removed")
	}
	if err := Remove(path); err != nil {
		t.Fatalf("removing a missing file: %v", err)
	}
}
