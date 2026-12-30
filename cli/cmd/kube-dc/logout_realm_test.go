//go:build !windows

package main

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/shalb/kube-dc/cli/internal/atomicfile"
	"github.com/shalb/kube-dc/cli/internal/config"
	"github.com/shalb/kube-dc/cli/internal/kubeconfig"
	"github.com/shalb/kube-dc/cli/pkg/credential"
)

const otherCmdServer = "https://kube-api.other.test:6443"

// newLogoutFixture is newCmdSession (realm acme signed in) with realm beta and
// another server signed in too, and contexts for all of them. An unpinned
// acme context names no realm in its plugin arguments, as old logins wrote.
func newLogoutFixture(t *testing.T, accessLeft time.Duration, unpinned bool) (*cmdSessionStub, *config.CredentialsManager, *kubeconfig.Manager) {
	t.Helper()
	s, mgr := newCmdSession(t, accessLeft)
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("KUBECONFIG", filepath.Join(home, "kubeconfig"))
	kubeMgr, err := kubeconfig.NewManager()
	if err != nil {
		t.Fatal(err)
	}
	acme, err := mgr.LoadForRealm(cmdSessServer, "acme")
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range [][2]string{{cmdSessServer, "beta"}, {otherCmdServer, "acme"}} {
		c := *acme
		c.Server, c.Realm, c.AccessTokenExpiry = id[0], id[1], time.Now().Add(time.Hour)
		c.AccessToken, c.Generation = cmdAccessToken(c.AccessTokenExpiry), config.NewGeneration()
		if err := mgr.Save(&c); err != nil {
			t.Fatal(err)
		}
	}
	first := tenantContextParams("example.test", "acme", cmdSessServer, "acme-dev", "", false, true, "")
	if unpinned {
		first.Realm = ""
	}
	if err := kubeMgr.AddKubeDCContexts([]kubeconfig.AddContextParams{
		tenantContextParams("example.test", "beta", cmdSessServer, "beta-dev", "", false, false, ""),
		tenantContextParams("other.test", "acme", otherCmdServer, "acme-dev", "", false, false, ""),
		first,
	}); err != nil {
		t.Fatal(err)
	}
	return s, mgr, kubeMgr
}

func contextNames(t *testing.T, m *kubeconfig.Manager) string {
	t.Helper()
	cfg, err := m.Load()
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, c := range cfg.Contexts {
		out = append(out, c.Name)
	}
	if len(cfg.Users) != len(out) || len(cfg.Clusters) != len(out) {
		t.Errorf("%d contexts, %d users, %d clusters", len(out), len(cfg.Users), len(cfg.Clusters))
	}
	return strings.Join(out, " ")
}

// After a realm logout, kubectl's plugin and kube-dc ns have no credential for
// that realm, whatever form its record had, and ask the provider nothing.
func TestRealmLogoutSignsOutOnlyThatRealm(t *testing.T) {
	for name, tc := range map[string]struct {
		left                     time.Duration
		legacy, contexts, shared bool
	}{
		"valid token":               {left: time.Hour, contexts: true},
		"expired token":             {left: -time.Hour, contexts: true},
		"legacy, valid token":       {left: time.Hour, legacy: true, contexts: true},
		"legacy, expired token":     {left: -time.Hour, legacy: true, contexts: true},
		"contexts kept":             {left: -time.Hour},
		"shared with Desktop":       {left: time.Hour, shared: true},
		"shared, contexts too":      {left: time.Hour, shared: true, contexts: true},
		"shared, and legacy beside": {left: time.Hour, shared: true, legacy: true},
	} {
		t.Run(name, func(t *testing.T) {
			s, mgr, kubeMgr := newLogoutFixture(t, tc.left, false)
			dir := filepath.Join(filepath.Dir(kubeMgr.Path()), ".kube-dc", "credentials")
			if tc.shared {
				if _, errOut, code := runSession(t, nil, sessionArgs(s, "token")...); code != 0 {
					t.Fatal(errOut)
				}
			}
			if tc.legacy {
				snap, err := mgr.RealmSnapshot(cmdSessServer, "acme")
				if err != nil {
					t.Fatal(err)
				}
				data, _ := json.Marshal(snap.Creds)
				hash, _, _ := strings.Cut(filepath.Base(snap.Path), "-")
				if err := os.WriteFile(filepath.Join(dir, hash+".json"), data, 0600); err != nil {
					t.Fatal(err)
				}
				if !tc.shared {
					if err := os.Remove(snap.Path); err != nil {
						t.Fatal(err)
					}
				}
			}
			before := s.count()

			args := []string{"logout", "--server", cmdSessServer, "--realm", "acme"}
			if tc.contexts {
				args = append(args, "--remove-contexts")
			}
			out, errOut, code := runSession(t, nil, args...)
			if code != 0 || !strings.Contains(out, "Removed the sign-in") {
				t.Fatalf("exit %d: %s%s", code, out, errOut)
			}
			want := "kube-dc/example.test/beta/dev kube-dc/other.test/acme/dev"
			if !tc.contexts {
				want += " kube-dc/example.test/acme/dev"
			}
			if got := contextNames(t, kubeMgr); got != want {
				t.Errorf("contexts: %s", got)
			}

			p, err := credential.NewProvider()
			if err != nil {
				t.Fatal(err)
			}
			if _, err := p.GetCredentialForRealm(cmdSessServer, "acme"); err == nil {
				t.Error("kubectl still gets a credential")
			}
			if !tc.contexts {
				if err := runNs(nil); err == nil || !strings.Contains(err.Error(), "not logged in") {
					t.Errorf("kube-dc ns: %v", err)
				}
			}
			for _, id := range [][2]string{{cmdSessServer, "beta"}, {otherCmdServer, "acme"}} {
				if _, err := p.GetCredentialForRealm(id[0], id[1]); err != nil {
					t.Errorf("%v: %v", id, err)
				}
			}
			if s.count() != before {
				t.Errorf("%d provider requests", s.count()-before)
			}
			for _, pattern := range []string{"*.state", "*.desktop", "*.tmp"} {
				if left, _ := filepath.Glob(filepath.Join(dir, pattern)); len(left) != 0 {
					t.Errorf("left: %v", left)
				}
			}

			out, _, code = runSession(t, nil, args...)
			if code != 0 || !strings.Contains(out, "No stored sign-in") {
				t.Errorf("again: exit %d, %q", code, out)
			}
		})
	}
}

// Contexts written before contexts named a realm are served by the server's
// only sign-in. When a realm logout leaves another realm's as the only one, the
// person is told before kubectl runs as someone else.
func TestRealmLogoutReportsContextsOfAnotherIdentity(t *testing.T) {
	_, mgr, kubeMgr := newLogoutFixture(t, time.Hour, true)
	args := []string{"logout", "--server", cmdSessServer, "--realm", "acme"}
	_, errOut, code := runSession(t, nil, args...)
	if code != exitLogoutIncomplete || !strings.Contains(errOut, "kube-dc/example.test/acme/dev") || !strings.Contains(errOut, `"beta"`) {
		t.Fatalf("exit %d: %s", code, errOut)
	}
	if _, err := mgr.LoadForRealm(cmdSessServer, "acme"); err == nil {
		t.Error("the sign-in is still there")
	}
	if _, errOut, code := runSession(t, nil, append(args, "--remove-contexts")...); code != 0 {
		t.Fatalf("exit %d: %s", code, errOut)
	}
	if got := contextNames(t, kubeMgr); strings.Contains(got, "example.test/acme") {
		t.Errorf("contexts: %s", got)
	}
}

// The same for the contexts of a realm that was signed out earlier: they were
// refused while two sign-ins were left, and the second logout leaves one.
func TestRealmLogoutReportsEarlierContextsOfAnotherIdentity(t *testing.T) {
	for _, renamed := range []string{"", "work"} {
		t.Run("renamed "+renamed, func(t *testing.T) { testEarlierContexts(t, renamed) })
	}
}

func testEarlierContexts(t *testing.T, renamed string) {
	t.Helper()
	_, mgr, kubeMgr := newLogoutFixture(t, time.Hour, true)
	admin, err := mgr.LoadForRealm(cmdSessServer, "acme")
	if err != nil {
		t.Fatal(err)
	}
	admin.Realm, admin.Generation = "master", config.NewGeneration()
	if err := mgr.Save(admin); err != nil {
		t.Fatal(err)
	}
	if renamed != "" {
		cfg, err := kubeMgr.Load()
		if err != nil {
			t.Fatal(err)
		}
		for i, c := range cfg.Contexts {
			if c.Name == "kube-dc/example.test/acme/dev" {
				cfg.Contexts[i].Name = renamed
			}
		}
		if err := kubeMgr.Save(cfg); err != nil {
			t.Fatal(err)
		}
	} else {
		renamed = "kube-dc/example.test/acme/dev"
	}
	for _, tc := range []struct {
		realm string
		code  int
	}{{"acme", 0}, {"beta", exitLogoutIncomplete}} {
		args := []string{"logout", "--server", cmdSessServer, "--realm", tc.realm}
		if tc.realm == "beta" {
			args = append(args, "--remove-contexts")
		}
		_, errOut, code := runSession(t, nil, args...)
		if code != tc.code || code != 0 && (!strings.Contains(errOut, renamed) || !strings.Contains(errOut, `"master"`)) {
			t.Fatalf("%s: exit %d: %s", tc.realm, code, errOut)
		}
	}
	if got := contextNames(t, kubeMgr); strings.Contains(got, "beta") || !strings.Contains(got, renamed) {
		t.Errorf("contexts: %s", got)
	}
}

// A context the person renamed is still that realm's.
func TestRealmLogoutRemovesARenamedContext(t *testing.T) {
	_, _, kubeMgr := newLogoutFixture(t, time.Hour, false)
	cfg, err := kubeMgr.Load()
	if err != nil {
		t.Fatal(err)
	}
	for i, c := range cfg.Contexts {
		if c.Name == "kube-dc/example.test/acme/dev" {
			cfg.Contexts[i].Name = "work"
		}
	}
	if err := kubeMgr.Save(cfg); err != nil {
		t.Fatal(err)
	}
	if _, errOut, code := runSession(t, nil, "logout", "--server", cmdSessServer, "--realm", "acme", "--remove-contexts"); code != 0 {
		t.Fatalf("exit %d: %s", code, errOut)
	}
	if got := contextNames(t, kubeMgr); got != "kube-dc/example.test/beta/dev kube-dc/other.test/acme/dev" {
		t.Errorf("contexts: %s", got)
	}
}

// A hand-written context that reaches another server with this sign-in belongs
// to that server.
func TestRealmLogoutKeepsAnotherServersContext(t *testing.T) {
	_, _, kubeMgr := newLogoutFixture(t, time.Hour, false)
	cfg, err := kubeMgr.Load()
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range cfg.Contexts {
		if c.Name == "kube-dc/example.test/acme/dev" {
			c.Name, c.Context.Cluster = "elsewhere", "elsewhere"
			cfg.Contexts = append(cfg.Contexts, c)
		}
	}
	cfg.Clusters = append(cfg.Clusters, kubeconfig.NamedCluster{Name: "elsewhere", Cluster: kubeconfig.Cluster{Server: "https://elsewhere.test"}})
	if err := kubeMgr.Save(cfg); err != nil {
		t.Fatal(err)
	}
	if _, errOut, code := runSession(t, nil, "logout", "--server", cmdSessServer, "--realm", "acme", "--remove-contexts"); code != 0 {
		t.Fatalf("exit %d: %s", code, errOut)
	}
	if got := contextNames(t, kubeMgr); !strings.Contains(got, "elsewhere") || strings.Contains(got, "example.test/acme") {
		t.Errorf("contexts: %s", got)
	}
}

func TestRealmLogoutNamesAContextItCannotAttribute(t *testing.T) {
	_, mgr, kubeMgr := newLogoutFixture(t, time.Hour, true)
	if _, _, err := mgr.SignOutRealm(cmdSessServer, "beta", nil); err != nil {
		t.Fatal(err)
	}
	cfg, err := kubeMgr.Load()
	if err != nil {
		t.Fatal(err)
	}
	for i, c := range cfg.Contexts {
		if c.Name == "kube-dc/example.test/acme/dev" {
			cfg.Contexts[i].Name = "work"
		}
	}
	if err := kubeMgr.Save(cfg); err != nil {
		t.Fatal(err)
	}
	_, errOut, code := runSession(t, nil, "logout", "--server", cmdSessServer, "--realm", "acme", "--remove-contexts")
	if code != exitLogoutIncomplete || !strings.Contains(errOut, "work") {
		t.Fatalf("exit %d: %s", code, errOut)
	}
}

func TestExecArg(t *testing.T) {
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"credential", "--server", "s", "--realm", "acme"}, "acme"},
		{[]string{"credential", "--server=s", "--realm=acme"}, "acme"},
		{[]string{"credential", "--realm=beta", "--realm", "acme"}, "acme"},
		{[]string{"credential", "--server", "--realm"}, ""},
		{[]string{"credential", "--realm"}, ""},
	} {
		if got := execArg(tc.args, "--realm"); got != tc.want {
			t.Errorf("%v: %q, want %q", tc.args, got, tc.want)
		}
	}
}

func TestRealmLogoutExitCodes(t *testing.T) {
	base := []string{"logout", "--server", cmdSessServer}
	stored := func(t *testing.T, mgr *config.CredentialsManager, want bool) {
		t.Helper()
		if _, err := mgr.LoadForRealm(cmdSessServer, "acme"); (err == nil) != want {
			t.Errorf("stored sign-in: %v, want it there: %v", err, want)
		}
	}
	t.Run("an empty realm is not every realm", func(t *testing.T) {
		_, mgr, _ := newLogoutFixture(t, time.Hour, false)
		for _, args := range [][]string{{"--realm", ""}, {"--realm", "acme", "--all"}, {"--realm", "a/b"}} {
			if _, _, code := runSession(t, nil, append(base, args...)...); code != 1 {
				t.Errorf("%v: exit %d", args, code)
			}
		}
		stored(t, mgr, true)
	})
	t.Run("deletion refused", func(t *testing.T) {
		if os.Geteuid() == 0 {
			t.Skip("root deletes from a read-only folder")
		}
		_, mgr, kubeMgr := newLogoutFixture(t, time.Hour, false)
		dir := filepath.Join(filepath.Dir(kubeMgr.Path()), ".kube-dc", "credentials")
		if err := os.Chmod(dir, 0500); err != nil {
			t.Fatal(err)
		}
		_, errOut, code := runSession(t, nil, append(base, "--realm", "acme", "--remove-contexts")...)
		if err := os.Chmod(dir, 0700); err != nil {
			t.Fatal(err)
		}
		if code != exitLogoutIncomplete || !strings.Contains(errOut, "incomplete") {
			t.Fatalf("exit %d: %s", code, errOut)
		}
		stored(t, mgr, true)
		if !strings.Contains(contextNames(t, kubeMgr), "example.test/acme") {
			t.Error("the contexts of a sign-in that is still there were removed")
		}
	})
	t.Run("the kubeconfig cannot be written", func(t *testing.T) {
		if os.Geteuid() == 0 {
			t.Skip("root writes a read-only file")
		}
		_, mgr, kubeMgr := newLogoutFixture(t, time.Hour, false)
		if err := os.Chmod(kubeMgr.Path(), 0400); err != nil {
			t.Fatal(err)
		}
		_, errOut, code := runSession(t, nil, append(base, "--realm", "acme", "--remove-contexts")...)
		if code != exitLogoutIncomplete || !strings.Contains(errOut, kubeMgr.Path()) {
			t.Fatalf("exit %d: %s", code, errOut)
		}
		stored(t, mgr, false)
	})
	t.Run("the kubeconfig cannot be read", func(t *testing.T) {
		_, mgr, _ := newLogoutFixture(t, time.Hour, false)
		link := filepath.Join(t.TempDir(), "gone")
		if err := os.Symlink(filepath.Join(link+"-target", "x"), link); err != nil {
			t.Fatal(err)
		}
		t.Setenv("KUBECONFIG", filepath.Join(link, "config"))
		_, errOut, code := runSession(t, nil, append(base, "--realm", "acme")...)
		if code != exitLogoutIncomplete || !strings.Contains(errOut, "kubeconfig") {
			t.Fatalf("exit %d: %s", code, errOut)
		}
		stored(t, mgr, false)
	})
	t.Run("the server of the current context", func(t *testing.T) {
		_, mgr, _ := newLogoutFixture(t, time.Hour, false)
		if _, errOut, code := runSession(t, nil, "logout", "--realm", "acme"); code != 0 {
			t.Fatalf("exit %d: %s", code, errOut)
		}
		stored(t, mgr, false)
	})
}

// A login stores its sign-in and its contexts under one lock, so a realm logout
// that removes contexts never leaves the contexts of a sign-in it removed.
func TestRealmLogoutWaitsForALoginsContexts(t *testing.T) {
	_, mgr, kubeMgr := newLogoutFixture(t, time.Hour, false)
	next, err := mgr.LoadForRealm(cmdSessServer, "acme")
	if err != nil {
		t.Fatal(err)
	}
	next.Generation = config.NewGeneration()
	done := make(chan error, 1)
	t.Cleanup(func() { atomicfile.AtStep = nil })
	atomicfile.AtStep = func(path string, step atomicfile.Step) {
		if path != kubeMgr.Path() || step != atomicfile.StepCreated {
			return
		}
		atomicfile.AtStep = nil
		// The login has stored its sign-in and is writing its contexts.
		go func() { done <- runRealmLogout(io.Discard, cmdSessServer, "acme", true) }()
		select {
		case err := <-done:
			t.Errorf("the logout did not wait: %v", err)
			done <- err
		case <-time.After(200 * time.Millisecond):
		}
	}
	guard := &loginGuard{exit: func(int) {}, stderr: io.Discard}
	params := tenantContextParams("example.test", "acme", cmdSessServer, "acme-new", "", false, true, "")
	if err := storeLogin(guard, mgr, next, kubeMgr, []kubeconfig.AddContextParams{params}); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if got := contextNames(t, kubeMgr); strings.Contains(got, "example.test/acme") {
		t.Errorf("contexts of the removed sign-in: %s", got)
	}
}
