package config

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/windows"

	"github.com/shalb/kube-dc/cli/internal/testaccess"
)

const (
	testSelf  = "S-1-5-21-1-2-3-1001"
	testOther = "S-1-5-21-1-2-3-1002"
)

// What each rule makes of an access list, with lists as Windows sets them.
func TestAccessListRules(t *testing.T) {
	const (
		store   = "O:" + testSelf + "D:P(A;OICI;FA;;;" + testSelf + ")(A;OICI;FA;;;SY)(A;OICI;FA;;;BA)"
		profile = "O:" + testSelf + "D:P(A;OICI;FA;;;SY)(A;OICI;FA;;;BA)(A;OICI;FA;;;" + testSelf + ")"
		users   = "O:SYD:PAI(A;OICI;0x1200a9;;;WD)(A;OICI;0x1200a9;;;BU)(A;OICI;FA;;;SY)(A;OICI;FA;;;BA)"
		// Windows 11: every account may make a folder in the drive's root.
		root = "O:" + trustedInstaller + "D:PAI(A;;LC;;;AU)(A;OICIIO;SDGXGWGR;;;AU)(A;;FA;;;SY)(A;OICIIO;GA;;;SY)(A;OICIIO;GA;;;BA)(A;;FA;;;BA)(A;OICI;0x1200a9;;;BU)"
		// A data disk as Windows formats it: every account may modify.
		data = "O:SYD:(A;OICI;FA;;;BA)(A;OICI;FA;;;SY)(A;OICI;0x1301bf;;;AU)(A;OICI;0x1200a9;;;BU)"
	)
	self, err := windows.StringToSid(testSelf)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name string
		sddl string
		rule rule
		safe bool
	}{
		{"store", store, inStore, true},
		{"store made by an elevated process", strings.Replace(store, "O:"+testSelf, "O:BA", 1), inStore, true},
		{"store owned by another", strings.Replace(store, "O:"+testSelf, "O:"+testOther, 1), inStore, false},
		{"store owned by the installer", strings.Replace(store, "O:"+testSelf, "O:"+trustedInstaller, 1), inStore, false},
		{"store another may read", store + "(A;;FR;;;" + testOther + ")", inStore, false},
		{"store another may list the attributes of", store + "(A;;0x80;;;" + testOther + ")", inStore, false},
		{"store whose new files another may read", store + "(A;OIIO;FR;;;" + testOther + ")", inStore, false},
		{"store an app may read", store + "(A;OICI;0x1200a9;;;S-1-15-3-65536-1888954469-739942743-1668119174-2468466756-4239452838-1296943325-355587736-700089176)", inStore, false},
		{"store the users may read", store + "(A;;FR;;;BU)", inStore, false},
		{"store another may read on a condition", "O:" + testSelf + "D:P(XA;;FR;;;WD;(Member_of {SID(BU)}))", inStore, false},
		{"store with a denial", "O:" + testSelf + "D:P(D;;FR;;;" + testOther + ")(A;;FA;;;" + testSelf + ")", inStore, true},
		{"store with the entry for whoever makes a file", store + "(A;OICIIO;FA;;;CO)", inStore, true},
		{"store with the entry for their group", store + "(A;OICIIO;FA;;;CG)", inStore, false},
		{"store with the owner's rights", store + "(A;OICI;FA;;;OW)", inStore, true},
		{"store with an entry for an object type", store + "(OA;;FR;00000000-0000-0000-0000-000000000001;;WD)", inStore, false},
		{"store without a list", "O:" + testSelf, inStore, false},
		{"store whose list lets everyone in", "O:" + testSelf + "D:NO_ACCESS_CONTROL", inStore, false},
		{"store with an empty list", "O:" + testSelf + "D:P", inStore, true},

		{"profile", profile, aboveStore, true},
		{"profile another may read", profile + "(A;OICI;0x1200a9;;;" + testOther + ")", aboveStore, true},
		{"profile another may delete from", profile + "(A;;0x40;;;" + testOther + ")", aboveStore, false},
		{"profile another may delete", profile + "(A;;SD;;;" + testOther + ")", aboveStore, false},
		{"profile another may give away", profile + "(A;;WD;;;" + testOther + ")", aboveStore, false},
		{"profile another may take", profile + "(A;;WO;;;" + testOther + ")", aboveStore, false},
		{"profile another may do everything with", profile + "(A;;GA;;;" + testOther + ")", aboveStore, false},
		{"profile owned by another", strings.Replace(profile, "O:"+testSelf, "O:"+testOther, 1), aboveStore, false},
		{"C:\\Users", users, aboveStore, true},

		{"C:\\", root, driveRoot, true},
		{"C:\\ of a data disk", data, driveRoot, true},
		{"a folder of a data disk", data, aboveStore, false},
		{"C:\\ others may delete from", root + "(A;;0x40;;;AU)", driveRoot, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sd, err := windows.SecurityDescriptorFromString(tc.sddl)
			if err != nil {
				t.Fatal(err)
			}
			o := &object{path: `C:\x`, attr: windows.FILE_ATTRIBUTE_DIRECTORY, sd: sd}
			err = o.check(true, self, tc.rule)
			var unsafe *UnsafeStoreError
			if (err == nil) != tc.safe || err != nil && !errors.As(err, &unsafe) {
				t.Fatalf("got %v, want safe=%v", err, tc.safe)
			}
		})
	}
}

func TestPathTo(t *testing.T) {
	got := strings.Join(pathTo(`C:\Users\me\.kube-dc`), " ")
	if want := `C:\ C:\Users C:\Users\me C:\Users\me\.kube-dc`; got != want {
		t.Errorf("got %s", got)
	}
	if got := pathTo(`C:\`); len(got) != 1 || got[0] != `C:\` {
		t.Errorf("got %q", got)
	}
	for path, want := range map[string]bool{`C:\Users`: true, `\\server\share\me`: false, `\\?\C:\Users`: false, `C:Users`: false, `UNC\server\x`: false} {
		if onDrive(path) != want {
			t.Errorf("onDrive(%q) = %v", path, !want)
		}
	}
}

func wantUnsafe(t *testing.T, m *CredentialsManager, what string) {
	t.Helper()
	var unsafe *UnsafeStoreError
	if err := m.Strict().check(); !errors.As(err, &unsafe) {
		t.Fatalf("%s: got %v, want an unsafe store", what, err)
	}
}

// newHomeStore makes the store as kube-dc does, in a home with the given list
// (what it passes on is what a real profile would).
func newHomeStore(t *testing.T, sddl string) (*CredentialsManager, string) {
	t.Helper()
	home := filepath.Join(t.TempDir(), "me")
	if err := os.Mkdir(home, 0700); err != nil {
		t.Fatal(err)
	}
	testaccess.SetSDDL(t, home, sddl)
	t.Setenv("USERPROFILE", home)
	m, err := NewCredentialsManager()
	if err != nil {
		t.Fatal(err)
	}
	return m, home
}

// The store takes its own access list, also when the profile passes on more,
// and one an older kube-dc made without a list of its own gets it at a desktop
// login, its files included. An entry set on the store itself is not undone.
func TestNewStoreIsRestricted(t *testing.T) {
	passesOn := "D:P(A;OICI;FA;;;" + testaccess.Self(t) + ")(A;OICI;FA;;;SY)(A;OICI;FA;;;BA)(A;OICI;FR;;;WD)"
	m, home := newHomeStore(t, passesOn)
	creds := sampleCreds("https://kube-api.example.test:6443", "acme")
	if err := m.Save(creds); err != nil {
		t.Fatal(err)
	}
	if err := m.Strict().check(); err != nil {
		t.Fatalf("a new store: %v", err)
	}

	old := filepath.Join(home, "old")
	t.Setenv("USERPROFILE", old)
	dir := filepath.Join(old, ".kube-dc", "credentials")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "x.json"), []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	wantUnsafe(t, &CredentialsManager{baseDir: dir}, "before kube-dc runs")
	m, err := NewCredentialsManager()
	if err != nil {
		t.Fatal(err)
	}
	// Reading it, as kubectl's plugin does, changes nobody's access.
	wantUnsafe(t, m, "after it was read")
	m.AdoptStore()
	if err := m.Strict().check(); err != nil {
		t.Fatalf("an older store: %v", err)
	}

	testaccess.OthersRead(t, dir)
	m.AdoptStore()
	wantUnsafe(t, m, "after someone let others in")
	// A login takes that away, as it sets mode 0700 on Unix.
	if err := m.SaveLogin(creds, false); err != nil {
		t.Fatal(err)
	}
	if err := m.Strict().check(); err != nil {
		t.Fatalf("after a login: %v", err)
	}
}

// isProtected reports whether dir has an access list of its own.
func isProtected(t *testing.T, dir string) bool {
	t.Helper()
	o, err := inspect(dir)
	if err != nil {
		t.Fatal(err)
	}
	control, _, err := o.sd.Control()
	if err != nil {
		t.Fatal(err)
	}
	return control&windows.SE_DACL_PROTECTED != 0
}

// An administrator who runs kube-dc in another person's profile, where the
// lists name that person, does not shut them out.
func TestAnotherAccountsStoreKeepsItsAccess(t *testing.T) {
	m, _ := newHomeStore(t, "D:P(A;OICI;FA;;;"+testOther+")(A;OICI;FA;;;SY)(A;OICI;FA;;;BA)(A;OICI;FA;;;WD)")
	creds := sampleCreds("https://kube-api.example.test:6443", "acme")
	if err := m.Save(creds); err != nil {
		t.Fatal(err)
	}
	m.AdoptStore()
	if err := m.SaveLogin(creds, false); err != nil {
		t.Fatal(err)
	}
	o, err := inspect(m.baseDir)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(o.sd.String(), testOther) || isProtected(t, m.baseDir) {
		t.Fatalf("the folder's list was replaced: %s", o.sd)
	}
	wantUnsafe(t, m, "another account's store")
}

func TestStoreRefusesOthersAccess(t *testing.T) {
	m := newTestManager(t)
	creds := sampleCreds("https://kube-api.example.test:6443", "acme")
	if err := m.Save(creds); err != nil {
		t.Fatal(err)
	}
	if err := m.Strict().check(); err != nil {
		t.Fatal(err)
	}
	for name, change := range map[string]func(t *testing.T){
		"folder":       func(t *testing.T) { testaccess.OthersRead(t, m.baseDir) },
		"record":       func(t *testing.T) { testaccess.OthersRead(t, m.savePath(creds)) },
		"folder above": func(t *testing.T) { testaccess.OthersReplace(t, filepath.Dir(m.baseDir)) },
		"lock file": func(t *testing.T) {
			release, err := m.Lock(creds)
			if err != nil {
				t.Fatal(err)
			}
			release()
			testaccess.OthersRead(t, m.savePath(creds)+".lock")
		},
	} {
		t.Run(name, func(t *testing.T) {
			change(t)
			wantUnsafe(t, m, name)
		})
		if err := m.Strict().check(); err != nil {
			t.Fatalf("after %s was put back: %v", name, err)
		}
	}
	release, err := m.Strict().Lock(creds)
	if err != nil {
		t.Fatal(err)
	}
	release()
}

// A home behind a junction is refused, whoever made the junction: ordinary
// sign-ins there go on as before.
func TestStoreRefusesAJunction(t *testing.T) {
	m := newTestManager(t)
	link := filepath.Join(t.TempDir(), "home")
	if out, err := exec.Command("cmd", "/c", "mklink", "/J", link, filepath.Dir(m.baseDir)).CombinedOutput(); err != nil {
		t.Fatalf("mklink: %v: %s", err, out)
	}
	behind := &CredentialsManager{baseDir: filepath.Join(link, filepath.Base(m.baseDir))}
	if err := behind.Save(sampleCreds("https://kube-api.example.test:6443", "acme")); err != nil {
		t.Fatal(err)
	}
	wantUnsafe(t, behind, "behind a junction")
	if err := m.Strict().check(); err != nil {
		t.Fatalf("the folder itself: %v", err)
	}
}

// The lock a strict manager holds is the file in the store.
func TestStrictRefusesALockElsewhere(t *testing.T) {
	m := newTestManager(t)
	creds := sampleCreds("https://kube-api.example.test:6443", "acme")
	elsewhere := filepath.Join(t.TempDir(), "lock")
	if err := os.WriteFile(elsewhere, nil, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(elsewhere, m.savePath(creds)+".lock"); err != nil {
		t.Skipf("this account may not make symbolic links: %v", err)
	}
	var unsafe *UnsafeStoreError
	if _, err := m.Strict().Lock(creds); !errors.As(err, &unsafe) {
		t.Fatalf("got %v, want an unsafe store", err)
	}
}

// A home on a drive letter that stands for a folder is refused, wherever it
// leads: the letter hides the path it goes through.
func TestStoreRefusesASubstitutedDrive(t *testing.T) {
	m := newTestManager(t)
	drive := ""
	for _, letter := range "RSTUVWXY" {
		if _, err := os.Lstat(string(letter) + `:\`); err != nil {
			drive = string(letter) + ":"
			break
		}
	}
	if out, err := exec.Command("subst", drive, filepath.Dir(m.baseDir)).CombinedOutput(); err != nil {
		t.Fatalf("subst: %v: %s", err, out)
	}
	t.Cleanup(func() { _ = exec.Command("subst", drive, "/D").Run() })
	behind := &CredentialsManager{baseDir: drive + `\` + filepath.Base(m.baseDir)}
	if err := behind.Save(sampleCreds("https://kube-api.example.test:6443", "acme")); err != nil {
		t.Fatal(err)
	}
	wantUnsafe(t, behind, "on a substituted drive")
}

// Go reaches a path longer than the old limit of 260 characters, and so must
// the check.
func TestStoreWithALongPath(t *testing.T) {
	home := t.TempDir()
	for len(home) < 300 {
		home = filepath.Join(home, strings.Repeat("d", 40))
	}
	t.Setenv("USERPROFILE", home)
	m, err := NewCredentialsManager()
	if err != nil {
		t.Fatal(err)
	}
	creds := sampleCreds("https://kube-api.example.test:6443", "acme")
	if err := m.Save(creds); err != nil {
		t.Fatal(err)
	}
	if !isProtected(t, m.baseDir) {
		t.Error("the folder did not get an access list of its own")
	}
	release, err := m.Strict().Lock(creds)
	if err != nil {
		t.Fatal(err)
	}
	release()
}
