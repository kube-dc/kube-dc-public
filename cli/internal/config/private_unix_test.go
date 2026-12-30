//go:build !windows

package config

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

// A home that is a symbolic link leading through a link in a folder other
// accounts can write to is refused, although the path as given and the
// resolved path are both made of the account's own folders: the link in the
// middle could be swapped.
func TestStoreRefusesALinkHopThroughAWritableFolder(t *testing.T) {
	root := t.TempDir()
	if err := os.Chmod(root, 0700); err != nil {
		t.Fatal(err)
	}
	private := filepath.Join(root, "private")
	open := filepath.Join(root, "open")
	for _, d := range []string{private, open} {
		if err := os.Mkdir(d, 0700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Chmod(open, 0777); err != nil { // writable by others, not sticky
		t.Fatal(err)
	}
	if err := os.Symlink(private, filepath.Join(open, "hop")); err != nil {
		t.Fatal(err)
	}
	home := filepath.Join(root, "home")
	if err := os.Symlink(filepath.Join(open, "hop"), home); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	m, err := NewCredentialsManager()
	if err != nil {
		t.Fatalf("an ordinary manager checked the store: %v", err)
	}
	err = m.Strict().check()
	var unsafe *UnsafeStoreError
	if !errors.As(err, &unsafe) {
		t.Fatalf("got %v, want an unsafe store", err)
	}

	// The same home reached through a link in a private folder is fine.
	if err := os.Chmod(open, 0700); err != nil {
		t.Fatal(err)
	}
	if err := m.Strict().check(); err != nil {
		t.Fatalf("a private link hop was refused: %v", err)
	}
}

// A strict manager refuses a store whose lock file is not a plain file of its
// own folder: another process could then take a different lock.
func TestStrictRefusesALinkedLock(t *testing.T) {
	m := newTestManager(t)
	creds := sampleCreds("https://kube-api.example.test:6443", "acme")
	if err := m.Save(creds); err != nil {
		t.Fatal(err)
	}
	elsewhere := filepath.Join(t.TempDir(), "lock")
	if err := os.WriteFile(elsewhere, nil, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(elsewhere, m.savePath(creds)+".lock"); err != nil {
		t.Fatal(err)
	}
	var unsafe *UnsafeStoreError
	if _, err := m.Strict().Lock(creds); !errors.As(err, &unsafe) {
		t.Fatalf("got %v, want an unsafe store", err)
	}
	f, err := os.Open(m.savePath(creds) + ".lock")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := checkOpenLock(m.baseDir, f); !errors.As(err, &unsafe) {
		t.Fatalf("the opened lock: got %v, want an unsafe store", err)
	}
	release, err := m.Lock(creds)
	if err != nil {
		t.Fatalf("an ordinary manager: %v", err)
	}
	release()
}

// A pipe in place of the mark counts as shared and never blocks kubectl.
func TestSharedMarkThatIsAPipe(t *testing.T) {
	m := newTestManager(t)
	creds := sampleCreds("https://kube-api.example.test:6443", "acme")
	creds.Generation = NewGeneration()
	if err := syscall.Mkfifo(sharedPath(m.savePath(creds)), 0600); err != nil {
		t.Skip(err)
	}
	if !m.Shared(creds) {
		t.Fatal("a pipe was read as no mark")
	}
	// A pipe in place of an ordinary record does not block a login or a
	// logout that cannot take the lock.
	other := sampleCreds(creds.Server, "other")
	if err := syscall.Mkfifo(m.savePath(other), 0600); err != nil {
		t.Fatal(err)
	}
	if !m.MayProceedUnlocked(other) {
		t.Fatal("an ordinary record counts as shared")
	}
}

// Access for the group alone, or for all others alone, is refused like access
// for both.
func TestStoreRefusesTheGroupOrOthersAlone(t *testing.T) {
	m := newTestManager(t)
	creds := sampleCreds("https://kube-api.example.test:6443", "acme")
	if err := m.Save(creds); err != nil {
		t.Fatal(err)
	}
	for path, modes := range map[string][3]os.FileMode{
		m.savePath(creds):       {0600, 0640, 0604},
		m.baseDir:               {0700, 0750, 0705},
		filepath.Dir(m.baseDir): {0700, 0770, 0707},
	} {
		for _, mode := range modes[1:] {
			if err := os.Chmod(path, mode); err != nil {
				t.Fatal(err)
			}
			var unsafe *UnsafeStoreError
			if err := m.Strict().check(); !errors.As(err, &unsafe) {
				t.Errorf("%s with mode %o: got %v, want an unsafe store", path, mode, err)
			}
		}
		if err := os.Chmod(path, modes[0]); err != nil {
			t.Fatal(err)
		}
	}
	if err := m.Strict().check(); err != nil {
		t.Fatal(err)
	}
}
