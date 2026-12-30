//go:build windows

package testaccess

import (
	"testing"

	"golang.org/x/sys/windows"
)

// Private leaves path to this account, SYSTEM and Administrators.
func Private(t testing.TB, path string) {
	t.Helper()
	SetSDDL(t, path, "D:P(A;OICI;FA;;;"+Self(t)+")(A;OICI;FA;;;SY)(A;OICI;FA;;;BA)")
}

// Self is the SID of the account that runs the test.
func Self(t testing.TB) string {
	t.Helper()
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		t.Fatal(err)
	}
	return user.User.Sid.String()
}

// SetSDDL replaces path's own access list; one with P after D: takes nothing
// from the folder above.
func SetSDDL(t testing.TB, path, sddl string) {
	t.Helper()
	sd, err := windows.SecurityDescriptorFromString(sddl)
	if err != nil {
		t.Fatal(err)
	}
	dacl, _, err := sd.DACL()
	if err != nil {
		t.Fatal(err)
	}
	set(t, path, dacl)
}

func set(t testing.TB, path string, dacl *windows.ACL) {
	t.Helper()
	if err := windows.SetNamedSecurityInfo(path, windows.SE_FILE_OBJECT,
		windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION, nil, nil, dacl, nil); err != nil {
		t.Fatalf("set the access list of %s: %v", path, err)
	}
}

// OthersRead lets every account read path.
func OthersRead(t testing.TB, path string) { add(t, path, windows.GENERIC_READ) }

// OthersReplace lets every account change folder path: rename or delete it and
// what is in it.
func OthersReplace(t testing.TB, path string) { add(t, path, windows.GENERIC_ALL) }

func add(t testing.TB, path string, mask windows.ACCESS_MASK) {
	t.Helper()
	everyone, err := windows.CreateWellKnownSid(windows.WinWorldSid)
	if err != nil {
		t.Fatal(err)
	}
	restore := entry(t, path, everyone, windows.GRANT_ACCESS, mask)
	t.Cleanup(restore)
}

// entry adds an entry to path's access list, for path itself only, and returns
// what puts the previous list back.
func entry(t testing.TB, path string, sid *windows.SID, mode windows.ACCESS_MODE, mask windows.ACCESS_MASK) (restore func()) {
	t.Helper()
	sd, err := windows.GetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		t.Fatal(err)
	}
	old, _, err := sd.DACL()
	if err != nil {
		t.Fatal(err)
	}
	dacl, err := windows.ACLFromEntries([]windows.EXPLICIT_ACCESS{{
		AccessPermissions: mask, AccessMode: mode, Inheritance: windows.NO_INHERITANCE,
		Trustee: windows.TRUSTEE{TrusteeForm: windows.TRUSTEE_IS_SID, TrusteeValue: windows.TrusteeValueFromSID(sid)},
	}}, old)
	if err != nil {
		t.Fatal(err)
	}
	set(t, path, dacl)
	return func() {
		_ = windows.SetNamedSecurityInfo(path, windows.SE_FILE_OBJECT,
			windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION, nil, nil, old, nil)
		_ = sd // old points into it
	}
}

// RefuseNewFiles makes folder dir refuse new files, and what replaces or
// removes one, until allow is called.
func RefuseNewFiles(t testing.TB, dir string) (refuse, allow func()) {
	t.Helper()
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		t.Fatal(err)
	}
	restore := func() {}
	allow = func() { restore() }
	t.Cleanup(allow)
	// FILE_ADD_FILE and FILE_DELETE_CHILD. A denial takes nothing from who
	// may read the store, so a strict manager still accepts it.
	return func() { restore = entry(t, dir, user.User.Sid, windows.DENY_ACCESS, 0x2|0x40) }, allow
}
