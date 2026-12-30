package config

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/shalb/kube-dc/cli/internal/atomicfile"
)

const soServer = "https://kube-api.example.test:6443"

func noLocks(t *testing.T) {
	t.Helper()
	prev := TryLock
	t.Cleanup(func() { TryLock = prev })
	TryLock = func(*os.File) (bool, error) { return false, syscall.ENOLCK }
}

func writeRecord(t *testing.T, path string, c *Credentials) {
	t.Helper()
	data, err := json.Marshal(c)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
}

// names lists the store without its lock files.
func names(t *testing.T, m *CredentialsManager) map[string]bool {
	t.Helper()
	entries, err := os.ReadDir(m.baseDir)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]bool{}
	for _, e := range entries {
		if !strings.HasSuffix(e.Name(), ".lock") {
			out[e.Name()] = true
		}
	}
	return out
}

// Without locks, a logout wins against a refresh at every point of its save:
// nothing of the sign-in is left, and the refresh reports the logout.
func TestLogoutWinsOverARefreshWithoutLocks(t *testing.T) {
	logouts := map[string]func(*CredentialsManager) error{
		"server": func(m *CredentialsManager) error { return m.Delete(soServer) },
		"realm": func(m *CredentialsManager) error {
			_, left, err := m.SignOutRealm(soServer, "acme", nil)
			if len(left) != 0 {
				return errors.New(strings.Join(left, "; "))
			}
			return err
		},
	}
	for logoutName, logout := range logouts {
		for _, legacy := range []bool{false, true} {
			setup := func(t *testing.T) (m *CredentialsManager, started, renewed *Credentials) {
				noLocks(t)
				m = newTestManager(t)
				started = sampleCreds(soServer, "acme")
				if !legacy { // a legacy record may have no creation time
					started.CreatedAt = time.Now()
				}
				path := m.realmPath(soServer, "acme")
				if legacy {
					path = m.legacyPath(soServer)
				}
				writeRecord(t, path, started)
				next := *started
				next.AccessToken, next.RefreshToken = "at-new", "rt-new"
				return m, started, &next
			}
			name := logoutName
			if legacy {
				name += ", legacy record"
			}
			for _, step := range []atomicfile.Step{atomicfile.StepCreated, atomicfile.StepWritten, atomicfile.StepSynced} {
				t.Run(name+", at "+string(step), func(t *testing.T) {
					m, started, renewed := setup(t)
					t.Cleanup(func() { atomicfile.AtStep = nil })
					atomicfile.AtStep = func(_ string, at atomicfile.Step) {
						if at == step {
							if err := logout(m); err != nil && runtime.GOOS != "windows" {
								t.Errorf("logout: %v", err)
							}
						}
					}
					current, saved, err := m.SaveRefreshed(renewed, started.RefreshToken, nil)
					if current != nil || saved || err != nil {
						t.Fatalf("the refresh got %v, %v, %v", current, saved, err)
					}
					if left := names(t, m); len(left) != 0 {
						t.Fatalf("left: %v", left)
					}
				})
			}
			t.Run(name+", after the check", func(t *testing.T) {
				m, started, renewed := setup(t)
				_, err := m.SaveGuarded(renewed, nil, func() error {
					if _, same, err := m.refreshBase(renewed, started.RefreshToken); !same || err != nil {
						t.Fatal("the check must still find the record")
					}
					return logout(m)
				})
				if err == nil {
					t.Error("the refresh stored its result after the logout")
				}
				if left := names(t, m); len(left) != 0 {
					t.Fatalf("left: %v", left)
				}
			})
			t.Run(name+", renamed during the logout", func(t *testing.T) {
				m, _, renewed := setup(t)
				t.Cleanup(func() { recordsRemovedHook = func() {} })
				recordsRemovedHook = func() {
					recordsRemovedHook = func() {}
					// The refresh checked before the deletion and renames now.
					if err := m.Save(renewed); err != nil {
						t.Error(err)
					}
				}
				if err := logout(m); err != nil {
					t.Fatal(err)
				}
				if left := names(t, m); len(left) != 0 {
					t.Fatalf("left: %v", left)
				}
			})
		}
	}
}

// The same with real concurrency, for the points nobody thought of.
func TestLogoutAndRefreshRaceWithoutLocks(t *testing.T) {
	noLocks(t)
	m := newTestManager(t)
	for i := 0; i < 300; i++ {
		started := sampleCreds(soServer, "acme")
		started.CreatedAt = time.Now()
		if err := m.Save(started); err != nil {
			t.Fatal(err)
		}
		var wg sync.WaitGroup
		for r := 0; r < 3; r++ {
			next := *started // the provider keeps the refresh token
			next.AccessToken = "at-new"
			wg.Add(1)
			go func() {
				defer wg.Done()
				_, _, _ = m.SaveRefreshed(&next, started.RefreshToken, nil)
			}()
		}
		time.Sleep(time.Duration(i%30) * 100 * time.Microsecond)
		err := m.Delete(soServer)
		wg.Wait()
		// On Windows a file another process has open cannot be deleted; the
		// logout says so.
		if left := names(t, m); err == nil && len(left) != 0 || err != nil && runtime.GOOS != "windows" {
			t.Fatalf("round %d: %v, left %v", i, err, left)
		}
	}
}

// A sign-in that another login stores during a logout stays, and the realm
// logout says so.
func TestLoginDuringALogoutStays(t *testing.T) {
	for _, realmOnly := range []bool{false, true} {
		noLocks(t)
		m := newTestManager(t)
		old := sampleCreds(soServer, "acme")
		old.Generation = NewGeneration()
		if err := m.Save(old); err != nil {
			t.Fatal(err)
		}
		login := sampleCreds(soServer, "acme")
		login.Generation = NewGeneration()
		t.Cleanup(func() { recordsRemovedHook = func() {} })
		recordsRemovedHook = func() {
			if _, err := m.LoadForRealm(soServer, "acme"); err == nil {
				return // the server's legacy record, which comes first
			}
			recordsRemovedHook = func() {}
			if err := m.SaveLogin(login, false); err != nil {
				t.Error(err)
			}
		}
		if realmOnly {
			called := false
			if _, _, err := m.SignOutRealm(soServer, "acme", func() { called = true }); !errors.Is(err, ErrReplaced) || called {
				t.Fatalf("got %v, contexts removed: %v", err, called)
			}
		} else if err := m.Delete(soServer); err != nil {
			t.Fatal(err)
		}
		if got, err := m.LoadForRealm(soServer, "acme"); err != nil || got.Generation != login.Generation {
			t.Fatalf("realmOnly=%v: the new sign-in is gone: %v", realmOnly, err)
		}
	}
}

// A realm's sign-out removes everything that is attributable to it, and only
// that.
func TestSignOutRealmRemovesOnlyThatRealm(t *testing.T) {
	const otherServer = "https://kube-api.other.example.test:6443"
	m := newTestManager(t)
	legacy, legacyTemp := m.legacyPath(soServer), m.legacyPath(soServer)+".5.tmp"
	acme, other := m.realmPath(soServer, "acme"), m.realmPath(soServer, "acme-2")
	seed := func(t *testing.T, legacyRealm string) {
		t.Helper()
		for _, p := range []string{acme, other, m.realmPath(otherServer, "acme")} {
			realm := "acme"
			if p == other {
				realm = "acme-2"
			}
			writeRecord(t, p, sampleCreds(soServer, realm))
			for _, side := range []string{p + ".1.tmp", statePath(p), statePath(p) + ".2.tmp", sharedPath(p), sharedPath(p) + ".3.tmp"} {
				// Torn: a save that died half way.
				if err := os.WriteFile(side, []byte(`{"refresh_token":"OFFLINE-SENT`), 0600); err != nil {
					t.Fatal(err)
				}
			}
		}
		writeRecord(t, legacy, sampleCreds(soServer, legacyRealm))
		writeRecord(t, legacyTemp, sampleCreds(soServer, legacyRealm))
	}
	base := strings.TrimSuffix(filepath.Base(acme), ".json") + "."

	for _, tc := range []struct {
		legacyRealm string
		legacyStays bool
		left        int
	}{{"acme", false, 0}, {"acme-2", true, 0}, {"", true, 2}} {
		t.Run("legacy record of "+tc.legacyRealm, func(t *testing.T) {
			seed(t, tc.legacyRealm)
			before := names(t, m)
			called := false
			removed, left, err := m.SignOutRealm(soServer, "acme", func() { called = true })
			if err != nil || !removed || len(left) != tc.left || !called {
				t.Fatalf("removed=%v left=%v err=%v called=%v", removed, left, err, called)
			}
			after := names(t, m)
			for n := range before {
				isLegacy := n == filepath.Base(legacy) || n == filepath.Base(legacyTemp)
				stays := !strings.HasPrefix(n, base) && (!isLegacy || tc.legacyStays)
				if after[n] != stays {
					t.Errorf("%s: there=%v, want %v", n, after[n], stays)
				}
			}
		})
	}

	// Nothing there: nothing to do, twice.
	if err := os.Remove(legacy); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(legacyTemp); err != nil {
		t.Fatal(err)
	}
	if removed, left, err := m.SignOutRealm(soServer, "acme", nil); removed || len(left) != 0 || err != nil {
		t.Fatalf("again: %v, %v, %v", removed, left, err)
	}
	for _, bad := range []string{"", "a/b", "../x"} {
		if _, _, err := m.SignOutRealm(soServer, bad, nil); err == nil {
			t.Errorf("realm %q accepted", bad)
		}
	}
}

// A realm's sign-out that cannot take the lock changes nothing, except where
// nothing can lock and the sign-in is not desktop-shared.
func TestSignOutRealmWithoutTheLock(t *testing.T) {
	for _, tc := range []struct {
		name         string
		busy, shared bool
		removed      bool
	}{
		{"busy", true, false, false},
		{"busy, shared", true, true, false},
		{"unsupported", false, false, true},
		{"unsupported, shared", false, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := newTestManager(t)
			m.LockWait = 50 * time.Millisecond
			creds := sampleCreds(soServer, "acme")
			creds.Generation = NewGeneration()
			if err := m.Save(creds); err != nil {
				t.Fatal(err)
			}
			if tc.shared {
				share(t, m, creds)
			}
			if tc.busy {
				release, err := m.Lock(creds)
				if err != nil {
					t.Fatal(err)
				}
				defer release()
			} else {
				noLocks(t)
			}
			before := names(t, m)
			_, left, err := m.SignOutRealm(soServer, "acme", nil)
			if (err == nil && len(left) == 0) != tc.removed || errors.Is(err, ErrLockBusy) != tc.busy {
				t.Fatalf("got %v, %v", left, err)
			}
			if after := names(t, m); !tc.removed && len(after) != len(before) || tc.removed && len(after) != 0 {
				t.Errorf("before %v, after %v", before, after)
			}
		})
	}
}

// A sign-in stored by another login while the sign-out waits for the lock is
// not the one it was asked to remove. A refresh of the same sign-in is.
func TestSignOutRealmLeavesAReplacementMadeWhileItWaited(t *testing.T) {
	for _, replaced := range []bool{true, false} {
		m := newTestManager(t)
		creds := sampleCreds(soServer, "acme")
		creds.Generation = NewGeneration()
		if err := m.Save(creds); err != nil {
			t.Fatal(err)
		}
		release, err := m.Lock(creds)
		if err != nil {
			t.Fatal(err)
		}
		waiting := make(chan struct{})
		var once sync.Once
		prev := TryLock
		TryLock = func(f *os.File) (bool, error) {
			once.Do(func() { close(waiting) })
			return prev(f)
		}
		done := make(chan error, 1)
		go func() {
			_, _, err := m.SignOutRealm(soServer, "acme", nil)
			done <- err
		}()
		<-waiting
		next := *creds
		next.RefreshToken = "rt-next"
		if replaced {
			next.Generation, next.CreatedAt = NewGeneration(), time.Time{}
		}
		if err := m.Save(&next); err != nil {
			t.Fatal(err)
		}
		release()
		err = <-done
		TryLock = prev
		if errors.Is(err, ErrReplaced) != replaced || (err == nil) == replaced {
			t.Fatalf("replaced=%v: got %v", replaced, err)
		}
		if _, err := m.LoadForRealm(soServer, "acme"); (err == nil) != replaced {
			t.Fatalf("replaced=%v: the record: %v", replaced, err)
		}
	}
}

// What cannot be deleted is named, and the sign-out is not reported as done.
func TestSignOutRealmReportsWhatItCouldNotDelete(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("needs a folder that refuses deletion")
	}
	m := newTestManager(t)
	if err := m.Save(sampleCreds(soServer, "acme")); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(m.baseDir, 0500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(m.baseDir, 0700) })
	called := false
	_, left, err := m.SignOutRealm(soServer, "acme", func() { called = true })
	if err != nil || len(left) != 1 || !strings.Contains(left[0], filepath.Base(m.realmPath(soServer, "acme"))) || called {
		t.Fatalf("left %v, err %v, contexts removed: %v", left, err, called)
	}
}

// A server logout keeps a shared record whose lock is busy, says so, and still
// removes the legacy record of the same realm.
func TestLogoutRemovesTheLegacyRecordBesideABusySharedOne(t *testing.T) {
	m := newTestManager(t)
	m.LockWait = 50 * time.Millisecond
	creds := sampleCreds(soServer, "acme")
	creds.Generation = NewGeneration()
	if err := m.Save(creds); err != nil {
		t.Fatal(err)
	}
	share(t, m, creds)
	writeRecord(t, m.legacyPath(soServer), sampleCreds(soServer, "acme"))
	release, err := m.Lock(creds)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	if err := m.Delete(soServer); !errors.Is(err, ErrLockBusy) {
		t.Fatalf("got %v", err)
	}
	after := names(t, m)
	if after[filepath.Base(m.legacyPath(soServer))] || !after[filepath.Base(m.realmPath(soServer, "acme"))] {
		t.Fatalf("after: %v", after)
	}
}

// A record that is a link to a missing file (a volume that is not mounted) is
// removed too, as it was before.
func TestLogoutRemovesALinkWithoutItsTarget(t *testing.T) {
	for _, realmOnly := range []bool{false, true} {
		m := newTestManager(t)
		path := m.realmPath(soServer, "acme")
		if err := os.Symlink(filepath.Join(t.TempDir(), "gone"), path); err != nil {
			t.Skipf("no symbolic links: %v", err)
		}
		var err error
		if realmOnly {
			_, _, err = m.SignOutRealm(soServer, "acme", nil)
		} else {
			err = m.Delete(soServer)
		}
		if left := names(t, m); err != nil || len(left) != 0 {
			t.Fatalf("realmOnly=%v: %v, left %v", realmOnly, err, left)
		}
	}
}
