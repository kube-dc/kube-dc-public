//go:build !windows

package testaccess

import (
	"io/fs"
	"os"
	"testing"
)

// Private leaves path to this account alone.
func Private(t testing.TB, path string) {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	mode := fs.FileMode(0600)
	if info.IsDir() {
		mode = 0700
	}
	if err := os.Chmod(path, mode); err != nil {
		t.Fatal(err)
	}
}

// OthersRead lets every other account read path.
func OthersRead(t testing.TB, path string) { add(t, path, 0o055) }

// OthersReplace lets every other account change folder path: rename or delete
// what is in it.
func OthersReplace(t testing.TB, path string) { add(t, path, 0o077) }

func add(t testing.TB, path string, bits fs.FileMode) {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if !info.IsDir() {
		bits &^= 0o011
	}
	if err := os.Chmod(path, info.Mode().Perm()|bits); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(path, info.Mode().Perm()) })
}

// RefuseNewFiles makes folder dir refuse new files, and what replaces or
// removes one, until allow is called. It skips a test run by root, whom modes
// do not stop.
func RefuseNewFiles(t testing.TB, dir string) (refuse, allow func()) {
	t.Helper()
	if os.Geteuid() == 0 {
		t.Skip("root writes into a read-only folder")
	}
	allow = func() { _ = os.Chmod(dir, 0700) }
	t.Cleanup(allow)
	return func() { _ = os.Chmod(dir, 0500) }, allow
}
