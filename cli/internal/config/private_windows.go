//go:build windows

package config

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// UnsafeStoreError is returned when a shared sign-in is used and the
// credential store, or a file in it, is not restricted to the account that runs
// kube-dc.
type UnsafeStoreError struct {
	Path   string
	Reason string
}

func (e *UnsafeStoreError) Error() string {
	return fmt.Sprintf("the credential store is not restricted to your account: %s %s. Leave access only to your account, SYSTEM and Administrators and try again", e.Path, e.Reason)
}

// checkPrivateStore verifies the credential folder and everything in it, for
// the entry points that use a strict manager (see Strict). It asks of the
// access control lists what private_unix.go asks of the mode bits:
//   - nothing on the path to the credential folder is a link (a symbolic link,
//     a junction, a mounted folder, a drive letter that stands for a folder).
//     On Unix the links are followed and checked; here a home behind one is
//     refused;
//   - every folder above it is one that no other account can delete, rename or
//     take over, so none can put another folder in its place;
//   - it is on a local disk that enforces access lists (CheckFilesystem);
//   - the credential folder and every file in it, lock files included, are
//     plain, belong to this account and give no other account any access.
//
// SYSTEM and Administrators are to Windows what root is to Unix: they can take
// over any file, and every profile grants them access. They do not count as
// other accounts, nor as other owners: a file an elevated process makes can
// belong to Administrators.
//
// A store that fails is refused, not repaired: access someone granted is a
// reason to stop, not something to paper over.
func checkPrivateStore(dir string) error {
	self, err := currentAccount()
	if err != nil {
		return err
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return fmt.Errorf("check credential store: %w", err)
	}
	if !onDrive(abs) {
		return &UnsafeStoreError{Path: dir, Reason: "is not on a local drive"}
	}
	chain := pathTo(abs)
	// A drive letter can stand for a folder (subst), whose own path could then
	// lead through a link that nothing below would show.
	if root, err := finalPath(chain[0]); err != nil {
		return fmt.Errorf("check credential store: %w", err)
	} else if !strings.EqualFold(root, extended(chain[0])) {
		return &UnsafeStoreError{Path: dir, Reason: "is on a drive letter that stands for something else"}
	}
	if err := CheckFilesystem(abs); err != nil {
		return err
	}
	for i, p := range chain {
		o, err := inspect(p)
		if err != nil {
			return fmt.Errorf("check credential store: %w", err)
		}
		rule := aboveStore
		switch i {
		case 0:
			rule = driveRoot
		case len(chain) - 1:
			rule = inStore
		}
		if err := o.check(true, self, rule); err != nil {
			return err
		}
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return fmt.Errorf("check credential store: %w", err)
	}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		o, err := inspectFile(filepath.Join(abs, e.Name()))
		if errors.Is(err, fs.ErrNotExist) {
			continue // removed meanwhile (a temporary file renamed)
		}
		if err != nil {
			return fmt.Errorf("check credential store: %w", err)
		}
		if err := o.check(false, self, inStore); err != nil {
			return err
		}
	}
	return nil
}

// checkOpenLock verifies the lock file a strict manager opened: it is the one
// in the store's folder, so every process that uses the store takes the same
// lock, and no other account can open it to hold it.
func checkOpenLock(_ string, f *os.File) error {
	self, err := currentAccount()
	if err != nil {
		return err
	}
	o, err := inspectHandle(f.Name(), windows.Handle(f.Fd()))
	if err != nil {
		return err
	}
	if err := o.check(false, self, inStore); err != nil {
		return err
	}
	info, err := f.Stat()
	if err != nil {
		return err
	}
	at, err := os.Lstat(f.Name())
	if err != nil {
		return err
	}
	if !os.SameFile(info, at) {
		return &UnsafeStoreError{Path: f.Name(), Reason: "is not the file that was opened"}
	}
	return nil
}

// checkFilesystem accepts a local disk whose filesystem keeps access lists:
// NTFS and ReFS. A network share is refused although it may report NTFS: who
// can read it is decided on the server.
func checkFilesystem(path string) error {
	h, err := open(path, 0)
	if err != nil {
		return fmt.Errorf("check credential store: %w", err)
	}
	defer windows.CloseHandle(h)
	final, err := finalPathOf(h)
	if err != nil {
		return fmt.Errorf("check credential store: %w", err)
	}
	if !onDrive(strings.TrimPrefix(final, `\\?\`)) {
		return &UnsafeStoreError{Path: path, Reason: "is not on a local drive"}
	}
	var flags uint32
	var name [windows.MAX_PATH + 1]uint16
	if err := windows.GetVolumeInformationByHandle(h, nil, 0, nil, nil, &flags, &name[0], uint32(len(name))); err != nil {
		return fmt.Errorf("check credential store: %w", err)
	}
	switch filesystem := windows.UTF16ToString(name[:]); {
	case filesystem != "NTFS" && filesystem != "ReFS":
		return &UnsafeStoreError{Path: path, Reason: fmt.Sprintf("is on a filesystem not known to enforce permissions and locks (%s)", filesystem)}
	case flags&windows.FILE_PERSISTENT_ACLS == 0:
		return &UnsafeStoreError{Path: path, Reason: "is on a disk that keeps no permissions"}
	}
	return nil
}

// makeStore makes the credential folder with an access list of its own, for
// this account, SYSTEM and Administrators. A profile can pass on more than that
// (Windows and some programs add entries to it), and a file made in the folder
// takes over the folder's list. A folder that is there is left as it is: this
// runs for every read by kubectl.
func makeStore(dir string) error {
	if err := os.MkdirAll(filepath.Dir(dir), 0700); err != nil {
		return err
	}
	if err := os.Mkdir(dir, 0700); err != nil {
		return os.MkdirAll(dir, 0700) // nil for a folder that is there
	}
	if _, self := ownFolder(dir); self != nil {
		setPrivate(dir, self)
	}
	return nil
}

// adoptStore gives the credential folder of an older kube-dc, which has only
// what the folders above it pass on, the access list makeStore gives. It is for
// a login, before the store is checked: the sign-in it stores is a new one, in
// new files. An entry set on the folder itself is left alone, for
// checkPrivateStore to refuse.
func adoptStore(dir string) {
	o, self := ownFolder(dir)
	if self == nil {
		return
	}
	control, _, err := o.sd.Control()
	if err != nil || control&windows.SE_DACL_PROTECTED != 0 {
		return
	}
	entries, err := o.entries()
	if err != nil {
		return
	}
	for _, e := range entries {
		if e.Header.AceFlags&windows.INHERITED_ACE == 0 {
			return
		}
	}
	setPrivate(dir, self)
}

// restrictStore is what a login does to a folder that others can access, as
// it sets mode 0700 on Unix.
func restrictStore(dir string) {
	if o, self := ownFolder(dir); self != nil && o.check(true, self, inStore) != nil {
		setPrivate(dir, self)
	}
}

// ownFolder returns dir and the account that runs kube-dc when dir's access
// list is that account's to replace, and nil otherwise:
//   - it is on a local disk. On a server's share the entries are the server's
//     business, and the folder would not be used for a shared sign-in anyway;
//   - its list names the account, as everything in the account's own profile
//     does. An administrator who runs kube-dc in another person's profile must
//     not shut that person out.
func ownFolder(dir string) (*object, *windows.SID) {
	self, err := currentAccount()
	if err != nil || checkFilesystem(dir) != nil {
		return nil, nil
	}
	o, err := inspect(dir)
	if err != nil || o.plain(true) != nil {
		return nil, nil
	}
	entries, err := o.entries()
	if err != nil {
		return nil, nil
	}
	for _, e := range entries {
		if e.Header.AceType == windows.ACCESS_ALLOWED_ACE_TYPE && (*windows.SID)(unsafe.Pointer(&e.SidStart)).Equals(self) {
			return o, self
		}
	}
	return nil, nil
}

// setPrivate replaces dir's access list, and what its files inherit from it.
// One that could not be replaced is refused by checkPrivateStore, if it lets
// others in.
func setPrivate(dir string, self *windows.SID) {
	sd, err := windows.SecurityDescriptorFromString("D:P(A;OICI;FA;;;" + self.String() + ")(A;OICI;FA;;;SY)(A;OICI;FA;;;BA)")
	if err != nil {
		return
	}
	dacl, _, err := sd.DACL()
	if err != nil {
		return
	}
	_ = windows.SetNamedSecurityInfo(extended(dir), windows.SE_FILE_OBJECT,
		windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION, nil, nil, dacl, nil)
}

func currentAccount() (*windows.SID, error) {
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return nil, fmt.Errorf("check credential store: %w", err)
	}
	return user.User.Sid, nil
}

// ── One file or folder ──────────────────────────────────────────────────────

// rule is what is asked of a file or folder: whether another account's access
// matters, by kind.
type rule int

const (
	// inStore: the credential folder and its files. No access at all.
	inStore rule = iota
	// aboveStore: a folder on the way. Nothing that lets another account
	// delete, rename or take over the folder or what is in it. Making new
	// entries is fine: Windows lets every account do that in the drive's root.
	aboveStore
	// driveRoot: as aboveStore; the right to delete it means nothing.
	driveRoot
)

const fileDeleteChild = 0x40 // FILE_DELETE_CHILD

func (r rule) minds(mask windows.ACCESS_MASK) bool {
	const takeOver = windows.WRITE_DAC | windows.WRITE_OWNER | windows.GENERIC_ALL | fileDeleteChild
	switch r {
	case aboveStore:
		return mask&(takeOver|windows.DELETE) != 0
	case driveRoot:
		return mask&takeOver != 0
	default:
		return mask != 0
	}
}

type object struct {
	path string
	attr uint32
	tag  uint32
	sd   *windows.SECURITY_DESCRIPTOR
}

// open opens path itself, not what a link there leads to. Asking only for
// attributes and the access list never conflicts with how others have it open.
func open(path string, access uint32) (windows.Handle, error) {
	full := path
	if onDrive(path) {
		full = extended(path)
	}
	p, err := windows.UTF16PtrFromString(full)
	if err != nil {
		return 0, err
	}
	h, err := windows.CreateFile(p, windows.FILE_READ_ATTRIBUTES|access,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE, nil,
		windows.OPEN_EXISTING, windows.FILE_FLAG_BACKUP_SEMANTICS|windows.FILE_FLAG_OPEN_REPARSE_POINT, 0)
	if err != nil {
		return 0, &os.PathError{Op: "open", Path: path, Err: err}
	}
	return h, nil
}

func inspect(path string) (*object, error) {
	h, err := open(path, windows.READ_CONTROL)
	if err != nil {
		return nil, err
	}
	defer windows.CloseHandle(h)
	return inspectHandle(path, h)
}

// inspectFile is inspect for a file of the store. Windows answers "access
// denied" for one that is being deleted or replaced at that moment.
func inspectFile(path string) (*object, error) {
	for wait := 5 * time.Millisecond; ; wait *= 2 {
		o, err := inspect(path)
		if !errors.Is(err, windows.ERROR_ACCESS_DENIED) && !errors.Is(err, windows.ERROR_DELETE_PENDING) || wait > 640*time.Millisecond {
			return o, err
		}
		time.Sleep(wait)
	}
}

func inspectHandle(path string, h windows.Handle) (*object, error) {
	// FILE_ATTRIBUTE_TAG_INFO
	var info struct{ attributes, tag uint32 }
	if err := windows.GetFileInformationByHandleEx(h, windows.FileAttributeTagInfo, (*byte)(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info))); err != nil {
		return nil, &os.PathError{Op: "examine", Path: path, Err: err}
	}
	sd, err := windows.GetSecurityInfo(h, windows.SE_FILE_OBJECT, windows.OWNER_SECURITY_INFORMATION|windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		return nil, &os.PathError{Op: "read the permissions of", Path: path, Err: err}
	}
	return &object{path: path, attr: info.attributes, tag: info.tag, sd: sd}, nil
}

// plain refuses a link and the wrong kind of entry. Other reparse points (a
// compressed or deduplicated file) stand for themselves.
func (o *object) plain(wantDir bool) error {
	const nameSurrogate = 0x20000000 // IsReparseTagNameSurrogate
	isDir := o.attr&windows.FILE_ATTRIBUTE_DIRECTORY != 0
	switch {
	case o.attr&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 && o.tag&nameSurrogate != 0:
		return o.unsafe("is a link")
	case wantDir && !isDir:
		return o.unsafe("is not a folder")
	case !wantDir && isDir:
		return o.unsafe("is not a regular file")
	}
	return nil
}

func (o *object) check(wantDir bool, self *windows.SID, r rule) error {
	if err := o.plain(wantDir); err != nil {
		return err
	}
	owner, _, err := o.sd.Owner()
	if err != nil || owner == nil {
		return o.unsafe("has no known owner")
	}
	// An owner can always change the access list.
	if !trusted(owner, self, r) {
		return o.unsafe("is owned by another account (" + owner.String() + ")")
	}
	entries, err := o.entries()
	if err != nil {
		return err
	}
	for _, e := range entries {
		// What an entry only passes on matters in the store, where files are
		// made; the folders on the way are each checked for themselves.
		inheritOnly := e.Header.AceFlags&windows.INHERIT_ONLY_ACE != 0
		if inheritOnly && r != inStore {
			continue
		}
		switch e.Header.AceType {
		case windows.ACCESS_DENIED_ACE_TYPE, 0x06, 0x0A, 0x0C:
			continue // the forms of a denial: they only take away
		case windows.ACCESS_ALLOWED_ACE_TYPE, 0x09:
			// 0x09 is an allowance with a condition, which has the same
			// layout up to the account: counted as if it were met.
		default:
			return o.unsafe(fmt.Sprintf("has a permission that cannot be checked (type %d)", e.Header.AceType))
		}
		sid := (*windows.SID)(unsafe.Pointer(&e.SidStart))
		if trusted(sid, self, r) || sid.IsWellKnown(windows.WinCreatorOwnerRightsSid) ||
			// Stands for whoever makes the file, and grants nothing itself.
			inheritOnly && sid.IsWellKnown(windows.WinCreatorOwnerSid) {
			continue
		}
		if r.minds(e.Mask) {
			if r == inStore {
				return o.unsafe("can be accessed by another account (" + sid.String() + ")")
			}
			return o.unsafe("can be replaced by another account (" + sid.String() + ")")
		}
	}
	return nil
}

func (o *object) entries() ([]*windows.ACCESS_ALLOWED_ACE, error) {
	dacl, _, err := o.sd.DACL()
	if err != nil || dacl == nil { // no list at all: everyone may do everything
		return nil, o.unsafe("has no access list, so every account can use it")
	}
	entries := make([]*windows.ACCESS_ALLOWED_ACE, dacl.AceCount)
	for i := range entries {
		if err := windows.GetAce(dacl, uint32(i), &entries[i]); err != nil {
			return nil, &os.PathError{Op: "read the permissions of", Path: o.path, Err: err}
		}
	}
	return entries, nil
}

func (o *object) unsafe(reason string) error {
	return &UnsafeStoreError{Path: o.path, Reason: reason}
}

// trustedInstaller owns the drive's root and other folders of Windows itself.
const trustedInstaller = "S-1-5-80-956008885-3418522649-1831038044-1853292631-2271478464"

func trusted(sid, self *windows.SID, r rule) bool {
	return sid.Equals(self) ||
		sid.IsWellKnown(windows.WinLocalSystemSid) ||
		sid.IsWellKnown(windows.WinBuiltinAdministratorsSid) ||
		r != inStore && sid.String() == trustedInstaller
}

// ── Paths ───────────────────────────────────────────────────────────────────

// onDrive reports whether an absolute path starts with a drive letter, and so
// is not a share or a device path.
func onDrive(abs string) bool {
	return len(abs) >= 3 && abs[1] == ':' && abs[2] == '\\'
}

// extended spells an absolute drive path so that its length is not limited.
func extended(abs string) string { return `\\?\` + abs }

// pathTo lists the drive's root and every folder down to abs, itself included.
func pathTo(abs string) []string {
	const root = len(`C:\`)
	out := []string{abs[:root]}
	for i := root; i < len(abs); i++ {
		if abs[i] == '\\' {
			out = append(out, abs[:i])
		}
	}
	if len(abs) > root {
		out = append(out, abs)
	}
	return out
}

func finalPath(path string) (string, error) {
	h, err := open(path, 0)
	if err != nil {
		return "", err
	}
	defer windows.CloseHandle(h)
	return finalPathOf(h)
}

// finalPathOf is the path of an open file with every link, subst drive and
// short name resolved: \\?\C:\…, or \\?\UNC\… for a share.
func finalPathOf(h windows.Handle) (string, error) {
	buf := make([]uint16, windows.MAX_PATH)
	for {
		n, err := windows.GetFinalPathNameByHandle(h, &buf[0], uint32(len(buf)), 0)
		if err != nil {
			return "", err
		}
		if int(n) < len(buf) {
			return windows.UTF16ToString(buf[:n]), nil
		}
		buf = make([]uint16, n+1)
	}
}
