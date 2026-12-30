//go:build !windows

package credential

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/shalb/kube-dc/cli/internal/config"
	"github.com/shalb/kube-dc/cli/internal/testaccess"
)

// unsupportedHome makes the store look like one on a network, FUSE or FAT home
// folder: a filesystem that is not known to enforce permissions and cannot
// lock, below a folder the group can write to.
func unsupportedHome(t *testing.T, home string) {
	t.Helper()
	prevFS, prevLock := config.CheckFilesystem, config.TryLock
	t.Cleanup(func() { config.CheckFilesystem, config.TryLock = prevFS, prevLock })
	config.CheckFilesystem = func(path string) error {
		return &config.UnsafeStoreError{Path: path, Reason: "is on a test filesystem that cannot be used"}
	}
	config.TryLock = func(*os.File) (bool, error) { return false, syscall.ENOLCK }
	testaccess.OthersReplace(t, filepath.Join(home, ".kube-dc"))
	testaccess.OthersRead(t, filepath.Join(home, ".kube-dc", "credentials"))
}

// The credential plugin keeps working for an ordinary sign-in where the store
// cannot be verified or locked: a cached token is read, an expired one is
// refreshed and saved. kube-dc session refuses there, asks the provider
// nothing and does not mark the sign-in as shared.
func TestPluginOnAnUnsupportedHome(t *testing.T) {
	for name, left := range map[string]time.Duration{"cached": 10 * time.Minute, "expired": -time.Minute} {
		t.Run(name, func(t *testing.T) {
			f := newSessionFixture(t, left)
			unsupportedHome(t, f.home)
			for _, run := range []func() (*Session, error){
				func() (*Session, error) { return f.p.SessionStatus(f.options) },
				func() (*Session, error) { return f.p.SessionToken(context.Background(), f.options) },
			} {
				if s, err := run(); s != nil || err == nil {
					t.Fatal("kube-dc session used the store")
				} else if kind, _ := sessionKind(err); kind != SessionFailed {
					t.Fatalf("got %v", err)
				}
			}
			before := f.record(t)
			if f.mgr.Shared(before) || f.idp.count() != 0 {
				t.Fatalf("a refused session left a mark or sent %d requests", f.idp.count())
			}

			c, err := f.p.GetCredentialForRealm(sessServer, sessRealm)
			if err != nil {
				t.Fatalf("the plugin: %v", err)
			}
			if got := f.record(t); c.Status.Token != got.AccessToken || got.Generation != before.Generation {
				t.Error("the token handed out is not the stored one, or the generation changed")
			}
			if (c.Status.Token == before.AccessToken) != (name == "cached") {
				t.Error("refreshed a cached token, or handed out an expired one")
			}
		})
	}
}

// A refresh that cannot be saved still gives kubectl its token for an ordinary
// sign-in, with a warning, as before.
func TestPluginHandsOutAnUnsavedRefreshOfAnOrdinarySignIn(t *testing.T) {
	f := newSessionFixture(t, -time.Minute)
	refuse, _ := testaccess.RefuseNewFiles(t, filepath.Join(f.home, ".kube-dc", "credentials"))
	refuse()
	if c, err := f.p.GetCredentialForRealm(sessServer, sessRealm); err != nil || c.Status.Token == "" {
		t.Fatalf("got %v", err)
	}
}

// Session token shares the sign-in: from then on the plugin applies the strict
// rules to it, and a new login ends that.
func TestSessionTokenSharesTheSignIn(t *testing.T) {
	f := newSessionFixture(t, 10*time.Minute)
	if _, err := f.p.SessionStatus(f.options); err != nil {
		t.Fatal(err)
	}
	if f.mgr.Shared(f.record(t)) {
		t.Fatal("session status marked the sign-in")
	}
	first, err := f.p.SessionToken(context.Background(), f.options)
	if err != nil {
		t.Fatal(err)
	}
	if !f.mgr.Shared(f.record(t)) {
		t.Fatal("session token did not mark the sign-in")
	}
	if again, err := f.p.SessionStatus(f.options); err != nil || again.Revision != first.Revision {
		t.Fatal("the mark changed the revision")
	}
	if _, err := f.p.GetCredentialForRealm(sessServer, sessRealm); err != nil {
		t.Fatalf("the plugin on a good store: %v", err)
	}
	f.edit(t, func(c *config.Credentials) { c.AccessTokenExpiry = time.Now().Add(-time.Minute) })

	unsupportedHome(t, f.home)
	var unsafe *config.UnsafeStoreError
	if _, err := f.p.GetCredentialForRealm(sessServer, sessRealm); !errors.As(err, &unsafe) {
		t.Fatalf("the plugin used a shared sign-in on an unsupported filesystem: %v", err)
	}
	if n := f.idp.count(); n != 0 {
		t.Fatalf("%d provider requests", n)
	}
	c := f.record(t)
	c.Generation, c.AccessTokenExpiry = config.NewGeneration(), time.Now().Add(time.Hour)
	if err := f.mgr.SaveLogin(c, false); err != nil {
		t.Fatal(err)
	}
	if _, err := f.p.GetCredentialForRealm(sessServer, sessRealm); err != nil {
		t.Fatalf("a new login is still strict: %v", err)
	}
}

// Without locks, a context that names no realm refreshes the legacy sign-in it
// was served from, never a newer one of another account beside it.
func TestLegacyRefreshWithoutLocksKeepsTheAccount(t *testing.T) {
	f := newSessionFixture(t, -time.Minute)
	legacy := *f.record(t)
	legacy.Realm, legacy.RefreshToken = "", refreshSentinel+"-legacy"
	if err := f.mgr.Save(&legacy); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(f.home, ".kube-dc", "credentials", legacyName(t, f))
	legacy.Realm = sessRealm // the file names its realm
	data, err := json.Marshal(legacy)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	unsupportedHome(t, f.home)
	var presented string
	f.idp.answer = func(w http.ResponseWriter, r *http.Request) bool {
		_ = r.ParseForm()
		presented = r.PostForm.Get("refresh_token")
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid_grant"})
		return true
	}
	if _, err := f.p.GetCredentialForRealm(sessServer, ""); err == nil {
		t.Fatal("handed out a token although the provider refused")
	}
	if presented != legacy.RefreshToken {
		t.Fatal("refreshed another record than the one it was served from")
	}
}

// A shared sign-in is not refreshed without its lock.
func TestSharedRefreshNeedsTheLock(t *testing.T) {
	f := newSessionFixture(t, -time.Minute)
	f.share(t)
	prev := config.TryLock
	t.Cleanup(func() { config.TryLock = prev })
	config.TryLock = func(*os.File) (bool, error) { return false, syscall.ENOLCK }
	if _, err := f.p.GetCredentialForRealm(sessServer, sessRealm); err == nil || f.idp.count() != 0 {
		t.Fatalf("got %v, %d provider requests", err, f.idp.count())
	}
}
