//go:build !windows

package credential

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/shalb/kube-dc/cli/internal/atomicfile"
	"github.com/shalb/kube-dc/cli/internal/config"
)

// atSync runs do once, when the record's new contents are complete beside it
// and only the replace is left.
func atSync(t *testing.T, do func()) {
	t.Helper()
	t.Cleanup(func() { atomicfile.AtStep = nil })
	atomicfile.AtStep = func(path string, step atomicfile.Step) {
		if step == atomicfile.StepSynced && filepath.Ext(path) == ".json" {
			atomicfile.AtStep = nil
			do()
		}
	}
}

func assertSignedOut(t *testing.T, f *sessionFixture) {
	t.Helper()
	for _, pattern := range []string{"*.json", "*.json.*.tmp"} {
		if left, _ := filepath.Glob(filepath.Join(f.home, ".kube-dc", "credentials", pattern)); len(left) != 0 {
			t.Errorf("left after the logout: %v", left)
		}
	}
}

// A logout that gave up waiting for a stalled refresh, or that cannot lock at
// all, wins although the refresh is about to replace the record.
func TestPluginRefreshDoesNotUndoALogout(t *testing.T) {
	for name, locks := range map[string]bool{"lock held by the refresh": true, "no locks": false} {
		t.Run(name, func(t *testing.T) {
			f := newSessionFixture(t, -time.Minute)
			if !locks {
				unsupportedHome(t, f.home)
			}
			f.mgr.LockWait = 50 * time.Millisecond
			atSync(t, func() {
				if err := f.mgr.Delete(sessServer); err != nil {
					t.Errorf("logout: %v", err)
				}
			})
			if c, err := f.p.GetCredentialForRealm(sessServer, sessRealm); err == nil || c != nil {
				t.Fatalf("a token was handed out after the logout: %v", err)
			}
			assertSignedOut(t, f)
			if _, err := f.p.GetCredentialForRealm(sessServer, sessRealm); err == nil || f.idp.count() != 1 {
				t.Fatalf("got %v, %d provider requests", err, f.idp.count())
			}
		})
	}
}

// A realm logout does not cut in on a refresh that holds the lock: it removes
// nothing, and the refresh completes.
func TestRealmLogoutLeavesARefreshInFlight(t *testing.T) {
	f := newSessionFixture(t, -time.Minute)
	f.mgr.LockWait = 50 * time.Millisecond
	f.idp.during = func() {
		if _, _, err := f.mgr.SignOutRealm(sessServer, sessRealm, nil); !errors.Is(err, config.ErrLockBusy) {
			t.Errorf("got %v", err)
		}
	}
	if _, err := f.p.GetCredentialForRealm(sessServer, sessRealm); err != nil {
		t.Fatal(err)
	}
	f.record(t)
}

// kube-dc session does not write a renewal over a sign-in that something
// without the lock (an older kube-dc) removed or replaced at the last moment.
func TestSessionRenewalDoesNotUndoALogout(t *testing.T) {
	for name, tc := range map[string]struct {
		do   func(*sessionFixture)
		want SessionErrorKind
	}{
		"removed":  {func(f *sessionFixture) { _ = os.Remove(filepath.Join(f.home, ".kube-dc", "credentials", filepathOf(t, f))) }, SessionNotSignedIn},
		"replaced": {func(f *sessionFixture) { f.login(t, "other", time.Hour, "g1.other") }, SessionReplaced},
	} {
		t.Run(name, func(t *testing.T) {
			f := newSessionFixture(t, -time.Minute)
			atSync(t, func() { tc.do(f) })
			s, err := f.p.SessionToken(context.Background(), f.options)
			if kind, ok := sessionKind(err); s != nil || !ok || kind != tc.want {
				t.Fatalf("got %v, %v", s, err)
			}
			if name == "removed" {
				assertSignedOut(t, f)
			} else if f.record(t).RefreshToken != "other" {
				t.Error("the renewal replaced the new login")
			}
		})
	}
}
