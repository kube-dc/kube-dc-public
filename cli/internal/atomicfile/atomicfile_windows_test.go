//go:build windows

package atomicfile

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

// holdOpen opens path the way a Go reader such as kubectl does, without
// FILE_SHARE_DELETE, until the test ends.
func holdOpen(t *testing.T, path string) {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = f.Close() })
}

func oldFile(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config")
	if err := os.WriteFile(path, []byte("old"), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

// A reader that lets go 1.2 s after the first rename attempt is waited for:
// the retry really lasts 2 s. The loop before DT1.12 made its last attempt
// about 1 s after its first and failed here. The reader's 1.2 s start at
// StepSynced, just before the first attempt, so a slow write of the
// temporary file does not use them up.
func TestReplaceWaitsForAReaderToTheEndOfTheWindow(t *testing.T) {
	path := oldFile(t)
	f, err := os.Open(path) // as kubectl opens it
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = f.Close() })
	var renaming time.Time
	AtStep = func(_ string, step Step) {
		if step == StepSynced {
			renaming = time.Now()
			time.AfterFunc(1200*time.Millisecond, func() { _ = f.Close() })
		}
	}
	t.Cleanup(func() { AtStep = nil })
	if err := Replace(path, []byte("new"), mustStat(t, path)); err != nil {
		t.Fatalf("%s after the first attempt: %v", time.Since(renaming), err)
	}
	if took := time.Since(renaming); took < 1100*time.Millisecond {
		t.Errorf("replaced %s after the first attempt while the reader still had the file open", took)
	}
	assertFile(t, path, "new")
	assertNoTemps(t, filepath.Dir(path))
}

// A reader that keeps the file open for the whole window makes the replace
// give up with ErrInUse after 2 s, naming the file and saying it was left as
// it was; it was, and no temporary file is left.
func TestReplaceGivesUpWithAClearErrorAndKeepsTheFile(t *testing.T) {
	path := oldFile(t)
	holdOpen(t, path)
	start := time.Now()
	err := Replace(path, []byte("new"), mustStat(t, path))
	took := time.Since(start)
	if !errors.Is(err, ErrInUse) || !sharingError(err) {
		t.Fatalf("err %v, want ErrInUse with a sharing error", err)
	}
	// No upper bound: on a slow disk one attempt can take many seconds (V12
	// W3); the fake-clock tests pin the schedule.
	if took < sharingWindow {
		t.Errorf("gave up after %s, before the %s window", took, sharingWindow)
	}
	for _, want := range []string{path, "is in use by another program", "the file was left as it was"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("message %q does not contain %q", err, want)
		}
	}
	if strings.Contains(err.Error(), ".tmp") {
		t.Errorf("message %q names the temporary file", err)
	}
	assertFile(t, path, "old")
	assertNoTemps(t, filepath.Dir(path))
}

// A file the system refuses to replace is not reported as in use: a read-only
// file, and a folder in the file's place. The error names the file, not the
// temporary one, and no temporary file is left.
func TestRefusedReplaceIsNotInUse(t *testing.T) {
	path := oldFile(t)
	if err := os.Chmod(path, 0400); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(path, 0600) })
	assertRefused(t, path, Replace(path, []byte("new"), mustStat(t, path)))
	assertFile(t, path, "old")
	assertNoTemps(t, filepath.Dir(path))

	dir := filepath.Join(t.TempDir(), "config")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	assertRefused(t, dir, Write(dir, []byte("new"), 0600))
	assertNoTemps(t, filepath.Dir(dir))
}

func assertRefused(t *testing.T, path string, err error) {
	t.Helper()
	var pe *os.PathError
	var gu *GaveUpError
	if !errors.As(err, &pe) || pe.Op != "replace" || pe.Path != path || errors.Is(err, ErrInUse) || errors.As(err, &gu) {
		t.Errorf("err %#v, want *os.PathError{Op: replace, Path: %s}", err, path)
	}
}

// A reader that shares deletion still makes MoveFileEx refuse (the DT1.12
// probe), yet the file can be opened for deletion: that cannot be told from a
// refusal, so the replace gives up with the neutral GaveUpError, which names
// the file and says it was left as it was.
func TestReplaceThatCannotBeClassifiedGivesUpNeutrally(t *testing.T) {
	path := oldFile(t)
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		t.Fatal(err)
	}
	h, err := windows.CreateFile(p, windows.GENERIC_READ,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE, nil, windows.OPEN_EXISTING, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = windows.CloseHandle(h) })
	err = Replace(path, []byte("new"), mustStat(t, path))
	var gu *GaveUpError
	if !errors.As(err, &gu) || errors.Is(err, ErrInUse) || !errors.Is(err, windows.ERROR_ACCESS_DENIED) {
		t.Fatalf("err %v, want a GaveUpError with ERROR_ACCESS_DENIED that does not match ErrInUse", err)
	}
	// The case this test is about: the file can be opened for deletion.
	d, derr := windows.CreateFile(p, windows.DELETE,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE, nil, windows.OPEN_EXISTING, 0, 0)
	if derr != nil {
		t.Fatalf("opening for deletion: %v", derr)
	}
	_ = windows.CloseHandle(d)
	for _, want := range []string{path, "the file was left as it was"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("message %q does not contain %q", err, want)
		}
	}
	assertFile(t, path, "old")
	assertNoTemps(t, filepath.Dir(path))
}

// A program that opened the file without sharing it for reading makes a read
// give up with ErrInUse after the window.
func TestReadFileGivesUpWithAClearError(t *testing.T) {
	path := oldFile(t)
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		t.Fatal(err)
	}
	h, err := windows.CreateFile(p, windows.GENERIC_WRITE, 0, nil, windows.OPEN_EXISTING, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = windows.CloseHandle(h) })
	_, err = ReadFile(path)
	if !errors.Is(err, ErrInUse) || !strings.Contains(err.Error(), "could not be read") {
		t.Fatalf("err %v, want ErrInUse for a read", err)
	}
}

// The deletion probe reaches a long path as Go's file functions do.
func TestLongPath(t *testing.T) {
	if got := longPath(`C:\x\config`); got != `C:\x\config` {
		t.Errorf("short path changed to %q", got)
	}
	long := strings.Repeat("d", 120) + `\` + strings.Repeat("e", 120) + `\config`
	for _, p := range []string{`\\?\C:\x\config`, `\\?\C:\` + long, `\\.\C:\` + long, `//./C:/` + long, `\??\C:\` + long} {
		if got := longPath(p); got != p {
			t.Errorf("device or extended path %q changed to %q", p, got)
		}
	}
	if got, want := longPath(`C:\`+long), `\\?\C:\`+long; got != want {
		t.Errorf("long path %q, want %q", got, want)
	}
	if got, want := longPath(`//server/share/`+strings.ReplaceAll(long, `\`, "/")), `\\?\UNC\server\share\`+long; got != want {
		t.Errorf("long share path %q, want %q", got, want)
	}
	cwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	want := `\\?\` + filepath.Join(cwd, long)
	if abs := filepath.Join(cwd, long); strings.HasPrefix(abs, `\\`) {
		want = `\\?\UNC\` + abs[2:] // the test runs from a share
	}
	if got := longPath(long); got != want {
		t.Errorf("long relative path %q, want %q", got, want)
	}
	if got := longPath(`/??/C:/` + long); got == `/??/C:/`+long {
		t.Errorf("/??/ is not the extended prefix, but %q was kept as one", got)
	}
}
