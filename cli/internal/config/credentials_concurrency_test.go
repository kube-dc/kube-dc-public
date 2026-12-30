package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

// A reader must see either the previous credential file or the new one, never
// an empty or half-written one, and concurrent savers must not splice their
// payloads together.
//
// Goroutines are an honest stand-in for processes here: Save holds no
// in-process lock, so each call is an independent sequence of system calls on
// the shared file, exactly as it is between two processes.
func TestSaveIsAtomicForConcurrentReadersAndWriters(t *testing.T) {
	m := newTestManager(t)
	const server = "https://kube-api.example.test:6443"
	const realm = "acme"
	if err := m.Save(sampleCreds(server, realm)); err != nil {
		t.Fatalf("seed: %v", err)
	}

	const writers, savesPerWriter = 4, 150
	var wg sync.WaitGroup
	writeErrs := make(chan error, writers)
	for w := 0; w < writers; w++ {
		wg.Add(1)
		go func(w int) {
			defer wg.Done()
			for i := 0; i < savesPerWriter; i++ {
				c := sampleCreds(server, realm)
				// Payloads of clearly different lengths: an in-place write of a
				// short one over a long one leaves the long one's tail behind.
				c.AccessToken = strings.Repeat("a", 200+((w*savesPerWriter+i)%7)*900)
				if err := m.Save(c); err != nil {
					writeErrs <- err
					return
				}
			}
		}(w)
	}

	done := make(chan struct{})
	readErr := make(chan error, 1)
	reads := 0
	go func() {
		defer close(readErr)
		for {
			select {
			case <-done:
				return
			default:
			}
			if _, err := m.LoadForRealm(server, realm); err != nil {
				readErr <- err
				return
			}
			reads++
		}
	}()

	wg.Wait()
	close(done)
	if err := <-readErr; err != nil {
		t.Fatalf("a reader saw a broken credential file after %d good reads: %v", reads, err)
	}
	close(writeErrs)
	for err := range writeErrs {
		t.Errorf("save failed: %v", err)
	}

	if _, err := m.LoadForRealm(server, realm); err != nil {
		t.Fatalf("credential file is corrupt after concurrent saves: %v", err)
	}
	entries, err := os.ReadDir(m.baseDir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.Name() != filepath.Base(m.realmPath(server, realm)) {
			t.Errorf("unexpected file left in the credentials directory: %s", e.Name())
		}
	}
	if runtime.GOOS != "windows" {
		info, err := os.Stat(m.realmPath(server, realm))
		if err != nil {
			t.Fatal(err)
		}
		if got := info.Mode().Perm(); got != 0600 {
			t.Errorf("credential file mode = %o, want 600", got)
		}
	}
}

// Lock is the cross-process lock around a refresh. Each call opens the lock
// file afresh, so two calls in one process exclude each other the same way two
// processes do.
func TestLockExcludesASecondHolderUntilRelease(t *testing.T) {
	m := newTestManager(t)
	creds := sampleCreds("https://kube-api.example.test:6443", "acme")

	release, err := m.Lock(creds)
	if err != nil {
		t.Fatalf("first lock: %v", err)
	}

	acquired := make(chan func(), 1)
	go func() {
		second, err := m.Lock(creds)
		if err != nil {
			t.Errorf("second lock: %v", err)
			close(acquired)
			return
		}
		acquired <- second
	}()

	select {
	case <-acquired:
		t.Fatal("a second holder got the lock while the first still held it")
	case <-time.After(200 * time.Millisecond):
	}

	release()
	select {
	case second := <-acquired:
		if second != nil {
			second()
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the lock was not handed over after release")
	}

	// A different identity on the same server is a different file and must
	// not wait for this one.
	other, err := m.Lock(sampleCreds("https://kube-api.example.test:6443", "master"))
	if err != nil {
		t.Fatalf("lock for another realm: %v", err)
	}
	other()
}

// A holder that never lets go must not block a credential request for ever:
// Lock reports ErrLockBusy after the wait; the caller then leaves the refresh
// to the holder.
func TestLockGivesUpAfterLockWait(t *testing.T) {
	m := newTestManager(t)
	creds := sampleCreds("https://kube-api.example.test:6443", "acme")

	old := lockWait
	lockWait = 150 * time.Millisecond
	t.Cleanup(func() { lockWait = old })

	release, err := m.Lock(creds)
	if err != nil {
		t.Fatalf("first lock: %v", err)
	}
	defer release()

	start := time.Now()
	second, err := m.Lock(creds)
	if err == nil {
		second()
		t.Fatal("a second holder got the lock while the first still held it")
	}
	if !errors.Is(err, ErrLockBusy) {
		t.Errorf("a timeout must be reported as ErrLockBusy, got %v", err)
	}
	if waited := time.Since(start); waited < lockWait || waited > 5*time.Second {
		t.Errorf("gave up after %s, want about %s", waited, lockWait)
	}
}

// A logout or a login that arrives while a refresh is in flight waits for it.
// Otherwise the refresh would finish afterwards and write the previous
// identity back: undoing the logout, or replacing the account just logged in.
func TestLogoutAndLoginWaitForARefreshInFlight(t *testing.T) {
	const server = "https://kube-api.example.test:6443"
	for _, tc := range []struct {
		name  string
		act   func(m *CredentialsManager) error
		check func(t *testing.T, m *CredentialsManager)
	}{
		{
			name: "logout of one realm",
			act:  func(m *CredentialsManager) error { _, _, err := m.SignOutRealm(server, "acme", nil); return err },
			check: func(t *testing.T, m *CredentialsManager) {
				if _, err := m.LoadForRealm(server, "acme"); err == nil {
					t.Error("the refresh brought back credentials the logout removed")
				}
			},
		},
		{
			name: "logout of every realm",
			act:  func(m *CredentialsManager) error { return m.Delete(server) },
			check: func(t *testing.T, m *CredentialsManager) {
				if _, err := m.LoadForRealm(server, "acme"); err == nil {
					t.Error("the refresh brought back credentials the logout removed")
				}
			},
		},
		{
			name: "login as another user",
			act: func(m *CredentialsManager) error {
				other := sampleCreds(server, "acme")
				other.User.Email = "second@example.test"
				return m.Store(other)
			},
			check: func(t *testing.T, m *CredentialsManager) {
				got, err := m.LoadForRealm(server, "acme")
				if err != nil {
					t.Fatal(err)
				}
				if got.User.Email != "second@example.test" {
					t.Errorf("the refresh replaced the new login with %q", got.User.Email)
				}
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := newTestManager(t)
			first := sampleCreds(server, "acme")
			first.User.Email = "first@example.test"
			if err := m.Save(first); err != nil {
				t.Fatal(err)
			}
			// The refresh: it holds the lock from before its token request
			// until after its save.
			release, err := m.Lock(first)
			if err != nil {
				t.Fatal(err)
			}
			done := make(chan error, 1)
			go func() { done <- tc.act(m) }()
			select {
			case err := <-done:
				release()
				t.Fatalf("did not wait for the refresh (err=%v)", err)
			case <-time.After(200 * time.Millisecond):
			}
			if err := m.Save(first); err != nil {
				t.Fatal(err)
			}
			release()
			if err := <-done; err != nil {
				t.Fatal(err)
			}
			tc.check(t, m)
		})
	}
}

// A save that died between writing and renaming leaves a temporary file full
// of tokens that no command looks at. A save must not remove one, because it
// cannot tell an abandoned file from one another process is about to rename. A
// logout removes them, including those of a realm that never got as far as a
// credential file.
func TestLogoutRemovesAbandonedTemporaryFiles(t *testing.T) {
	const server = "https://kube-api.example.test:6443"
	m := newTestManager(t)
	creds := sampleCreds(server, "acme")
	if err := m.Save(creds); err != nil {
		t.Fatal(err)
	}
	beside := m.savePath(creds) + ".111.tmp"
	tempOnly := m.realmPath(server, "other") + ".222.tmp"
	otherServer := m.realmPath("https://kube-api.other.example.test:6443", "acme") + ".333.tmp"
	old := time.Now().Add(-24 * time.Hour)
	for _, p := range []string{beside, tempOnly, otherServer} {
		if err := os.WriteFile(p, []byte("{}"), 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(p, old, old); err != nil {
			t.Fatal(err)
		}
	}
	if err := m.Save(creds); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(beside); err != nil {
		t.Error("a save removed a temporary file it does not own")
	}
	if err := m.Delete(server); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{beside, tempOnly} {
		if _, err := os.Stat(p); !os.IsNotExist(err) {
			t.Errorf("logout left %s behind", filepath.Base(p))
		}
	}
	if _, err := os.Stat(otherServer); err != nil {
		t.Error("logout of one server removed another server's file")
	}
	// A login holds the lock from before it creates its temporary file until
	// after the rename. A logout of every server must not remove that file
	// from under it.
	other := sampleCreds("https://kube-api.other.example.test:6443", "acme")
	release, err := m.Lock(other)
	if err != nil {
		t.Fatal(err)
	}
	purged := make(chan struct{})
	go func() { m.PurgeTemps(); close(purged) }()
	select {
	case <-purged:
		release()
		t.Fatal("PurgeTemps did not wait for the holder of the credential's lock")
	case <-time.After(200 * time.Millisecond):
	}
	if _, err := os.Stat(otherServer); err != nil {
		t.Error("PurgeTemps removed a temporary file while its credential was locked")
	}
	release()
	<-purged
	if left, _ := filepath.Glob(filepath.Join(m.baseDir, "*.tmp")); len(left) != 0 {
		t.Errorf("PurgeTemps left %v", left)
	}

	// A holder that outlasts the wait keeps its file: the cleanup skips it.
	if err := os.WriteFile(otherServer, []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	release, err = m.Lock(other)
	if err != nil {
		t.Fatal(err)
	}
	m.LockWait = 100 * time.Millisecond
	m.PurgeTemps()
	release()
	if _, err := os.Stat(otherServer); err != nil {
		t.Error("PurgeTemps removed the temporary file of a credential that was still locked after the wait")
	}
	if _, err := os.Stat(m.savePath(creds) + ".lock"); err != nil {
		t.Error("the lock file must survive: removing it would let two processes hold different locks")
	}
}

// A refresh stores its result only if the store still holds what it started
// from. This is what keeps a refresh that could not be made to wait (a login
// or logout that gave up on a stalled one, a logout of a legacy file) from
// writing an old identity back.
func TestSaveRefreshedYieldsToALoginOrLogout(t *testing.T) {
	const server = "https://kube-api.example.test:6443"
	refreshed := func(realm string) *Credentials {
		c := sampleCreds(server, realm)
		c.AccessToken, c.RefreshToken = "at-new", "rt-new"
		return c
	}
	t.Run("nothing changed", func(t *testing.T) {
		m := newTestManager(t)
		start := sampleCreds(server, "acme")
		if err := m.Save(start); err != nil {
			t.Fatal(err)
		}
		current, saved, err := m.SaveRefreshed(refreshed("acme"), start.RefreshToken, nil)
		if err != nil || !saved || current.RefreshToken != "rt-new" {
			t.Fatalf("saved=%v err=%v current=%+v", saved, err, current)
		}
		if got, _ := m.LoadForRealm(server, "acme"); got == nil || got.RefreshToken != "rt-new" {
			t.Error("the refreshed credentials were not stored")
		}
	})
	t.Run("another login stored different credentials", func(t *testing.T) {
		m := newTestManager(t)
		start := sampleCreds(server, "acme")
		if err := m.Save(start); err != nil {
			t.Fatal(err)
		}
		login := sampleCreds(server, "acme")
		login.RefreshToken = "rt-login"
		if err := m.Save(login); err != nil {
			t.Fatal(err)
		}
		current, saved, err := m.SaveRefreshed(refreshed("acme"), start.RefreshToken, nil)
		if err != nil || saved || current == nil || current.RefreshToken != "rt-login" {
			t.Fatalf("saved=%v err=%v current=%+v", saved, err, current)
		}
		if got, _ := m.LoadForRealm(server, "acme"); got == nil || got.RefreshToken != "rt-login" {
			t.Error("the refresh overwrote the login")
		}
	})
	t.Run("logged out", func(t *testing.T) {
		m := newTestManager(t)
		start := sampleCreds(server, "acme")
		if err := m.Save(start); err != nil {
			t.Fatal(err)
		}
		if err := m.Delete(server); err != nil {
			t.Fatal(err)
		}
		current, saved, err := m.SaveRefreshed(refreshed("acme"), start.RefreshToken, nil)
		if err != nil || saved || current != nil {
			t.Fatalf("saved=%v err=%v current=%+v", saved, err, current)
		}
		if _, err := m.LoadForRealm(server, "acme"); err == nil {
			t.Error("the refresh brought back credentials the logout removed")
		}
	})
	t.Run("logged out of a legacy file that names its realm", func(t *testing.T) {
		m := newTestManager(t)
		// A legacy file: stored under the server alone, with the realm inside.
		legacy := sampleCreds(server, "acme")
		data, err := json.Marshal(legacy)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(m.legacyPath(server), data, 0600); err != nil {
			t.Fatal(err)
		}
		if got, err := m.LoadForRealm(server, "acme"); err != nil || got.RefreshToken != legacy.RefreshToken {
			t.Fatalf("legacy file not served: %v", err)
		}
		// The refresh holds the lock of the realm file it will write. The
		// logout of the legacy file takes that lock too, so it waits; without
		// it the logout could land between the refresh's look at the store
		// and its save, and the save would bring the session back.
		release, err := m.Lock(legacy)
		if err != nil {
			t.Fatal(err)
		}
		done := make(chan error, 1)
		go func() { done <- m.Delete(server) }()
		select {
		case err := <-done:
			release()
			t.Fatalf("the logout did not wait for the refresh (err=%v)", err)
		case <-time.After(200 * time.Millisecond):
		}
		if _, saved, err := m.SaveRefreshed(refreshed("acme"), legacy.RefreshToken, nil); err != nil || !saved {
			t.Fatalf("the refresh could not save while it held the lock: saved=%v err=%v", saved, err)
		}
		release()
		if err := <-done; err != nil {
			t.Fatal(err)
		}
		if left, _ := filepath.Glob(filepath.Join(m.baseDir, "*.json")); len(left) != 0 {
			t.Errorf("credentials remain after the logout: %v", left)
		}
	})
}

// share marks the stored record of creds as desktop-shared.
func share(t *testing.T, m *CredentialsManager, creds *Credentials) {
	t.Helper()
	snap, err := m.RealmSnapshot(creds.Server, creds.Realm)
	if err != nil {
		t.Fatal(err)
	}
	if err := m.MarkShared(snap); err != nil {
		t.Fatal(err)
	}
	if !m.Shared(snap.Creds) {
		t.Fatal("not shared after MarkShared")
	}
}

// A lock that is busy after the wait, or that the filesystem cannot give, does
// not stop a login or a logout of an ordinary sign-in, and stops both for a
// desktop-shared one (DT1.32).
func TestLoginAndLogoutWithoutTheLock(t *testing.T) {
	prev := TryLock
	t.Cleanup(func() { TryLock = prev })
	for name, noLock := range map[string]func(*os.File) (bool, error){
		"busy":        func(*os.File) (bool, error) { return false, nil },
		"ENOLCK":      func(*os.File) (bool, error) { return false, syscall.ENOLCK },
		"unsupported": func(*os.File) (bool, error) { return false, syscall.ENOSYS },
	} {
		for _, shared := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s, shared=%v", name, shared), func(t *testing.T) {
				TryLock = prev
				m := newTestManager(t)
				m.LockWait = 50 * time.Millisecond
				creds := sampleCreds("https://kube-api.example.test:6443", "acme")
				creds.Generation = NewGeneration()
				if err := m.Save(creds); err != nil {
					t.Fatal(err)
				}
				if shared {
					share(t, m, creds)
				}
				TryLock = noLock
				next := *creds
				next.Generation, next.AccessToken = NewGeneration(), "changed"
				if err := m.Store(&next); (err != nil) != shared {
					t.Fatalf("login: %v", err)
				}
				if got, err := m.LoadForRealm(creds.Server, "acme"); err != nil || (got.AccessToken == "changed") == shared {
					t.Fatalf("after the login: %v", err)
				}
				if err := m.Delete(creds.Server); (err != nil) != shared {
					t.Fatalf("logout: %v", err)
				}
				if _, err := os.Stat(m.savePath(creds)); os.IsNotExist(err) == shared {
					t.Fatalf("after the logout: %v", err)
				}
			})
		}
	}
}
