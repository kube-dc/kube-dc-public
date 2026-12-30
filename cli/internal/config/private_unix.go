//go:build !windows

package config

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

// UnsafeStoreError is returned when a shared sign-in is used and the
// credential store, or a file in it, is not restricted to the account that runs
// kube-dc.
type UnsafeStoreError struct {
	Path   string
	Reason string
}

func (e *UnsafeStoreError) Error() string {
	return fmt.Sprintf("the credential store is not restricted to your account: %s %s. Fix it (for example chmod 700 on the folder, chmod 600 on its files) and try again", e.Path, e.Reason)
}

// checkPrivateStore verifies the credential folder and everything in it, for
// the entry points that use a strict manager (see Strict):
//   - every folder above it, up to the root, is one that no other account can
//     use to put another folder in its place (checkAncestors);
//   - the credential folder itself is a real folder, not a link, owned by this
//     account, with no access for group or others (0700), on a filesystem that
//     enforces that (CheckFilesystem);
//   - every file in it is a regular file on the folder's own mount, owned by
//     this account with no access for group or others (0600). Lock files hold
//     nothing, so their mode is not checked.
//
// A store that fails is refused, not repaired: permissions someone widened
// are a reason to stop, not something to paper over.
func checkPrivateStore(dir string) error {
	ancestors, err := checkAncestors(dir)
	if err != nil {
		return err
	}
	info, err := os.Lstat(dir)
	if err != nil {
		return fmt.Errorf("check credential store: %w", err)
	}
	if err := checkOwnerOnly(dir, info, true); err != nil {
		return err
	}
	// The mode bits checked here and below mean something only where the
	// filesystem enforces them.
	if err := CheckFilesystem(dir); err != nil {
		return err
	}
	mount, err := mountIDAt(dir)
	if err != nil {
		return fmt.Errorf("check credential store: %w", err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return fmt.Errorf("check credential store: %w", err)
	}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		path := filepath.Join(dir, e.Name())
		info, err := os.Lstat(path)
		if err == nil {
			if strings.HasSuffix(e.Name(), ".lock") {
				err = checkLock(path, info)
			} else {
				err = checkOwnerOnly(path, info, false)
			}
		}
		if err == nil {
			// A file mounted over (a bind mount) can be on another
			// filesystem than its folder, or shared with another container.
			var id uint64
			if id, err = mountIDAt(path); err == nil && id != mount {
				err = &UnsafeStoreError{Path: path, Reason: "is mounted from elsewhere"}
			}
		}
		if errors.Is(err, os.ErrNotExist) {
			continue // removed meanwhile (a temporary file renamed)
		}
		if err != nil {
			var unsafe *UnsafeStoreError
			if errors.As(err, &unsafe) {
				return err
			}
			return fmt.Errorf("check credential store: %w", err)
		}
	}
	// Where the system has access control lists beyond the mode bits
	// (macOS), none may grant another account anything on the folders on
	// the way, the folder or its files.
	return checkNoExtendedACL(dir, ancestors)
}

// checkOpenLock verifies the lock file a strict manager opened: it is the one
// in the store's folder, on that folder's mount, so every process that uses
// the store takes the same lock.
func checkOpenLock(dir string, f *os.File) error {
	info, err := f.Stat()
	if err != nil {
		return err
	}
	if err := checkLock(f.Name(), info); err != nil {
		return err
	}
	at, err := os.Lstat(f.Name())
	if err != nil {
		return err
	}
	if !os.SameFile(info, at) {
		return &UnsafeStoreError{Path: f.Name(), Reason: "is not the file that was opened"}
	}
	want, err := mountIDAt(dir)
	if err != nil {
		return err
	}
	got, err := mountIDOf(f)
	if err != nil {
		return err
	}
	if got != want {
		return &UnsafeStoreError{Path: f.Name(), Reason: "is mounted from elsewhere"}
	}
	return nil
}

func checkLock(path string, info fs.FileInfo) error {
	st, ok := info.Sys().(*syscall.Stat_t)
	if !info.Mode().IsRegular() || !ok || st.Uid != uint32(os.Geteuid()) {
		return &UnsafeStoreError{Path: path, Reason: "is not a regular file of this account"}
	}
	return nil
}

func checkOwnerOnly(path string, info fs.FileInfo, wantDir bool) error {
	switch {
	case info.Mode()&fs.ModeSymlink != 0:
		return &UnsafeStoreError{Path: path, Reason: "is a symbolic link"}
	case wantDir && !info.IsDir():
		return &UnsafeStoreError{Path: path, Reason: "is not a folder"}
	case !wantDir && !info.Mode().IsRegular():
		return &UnsafeStoreError{Path: path, Reason: "is not a regular file"}
	}
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok || st.Uid != uint32(os.Geteuid()) {
		return &UnsafeStoreError{Path: path, Reason: "is owned by another account"}
	}
	if info.Mode().Perm()&0o077 != 0 {
		return &UnsafeStoreError{Path: path, Reason: fmt.Sprintf("can be accessed by others (mode %o)", info.Mode().Perm())}
	}
	return nil
}

// checkAncestors resolves the folder above dir one component at a time, as
// the system does when it opens the path, and checks everything it passes
// through: every folder, the targets of symbolic links included, must be owned
// by this account or root and writable by group or others only when it is
// sticky (like /tmp, where only an entry's owner may rename it); every
// symbolic link must be owned by this account or root, and the folder that
// holds it is one of the folders checked. No other account can then make the
// path lead elsewhere.
func checkAncestors(dir string) ([]string, error) {
	abs, err := filepath.Abs(filepath.Dir(dir))
	if err != nil {
		return nil, fmt.Errorf("check credential store: %w", err)
	}
	if err := checkAncestor("/"); err != nil {
		return nil, err
	}
	if err := CheckFilesystem("/"); err != nil {
		return nil, err
	}
	folders := []string{"/"}
	pending := splitPath(abs)
	cur := "/"
	for hops := 0; len(pending) > 0; {
		name := pending[0]
		pending = pending[1:]
		switch name {
		case ".":
			continue
		case "..":
			cur = filepath.Dir(cur)
			continue
		}
		next := filepath.Join(cur, name)
		info, err := os.Lstat(next)
		if err != nil {
			return nil, fmt.Errorf("check credential store: %w", err)
		}
		if info.Mode()&fs.ModeSymlink != 0 {
			if err := checkOwner(next, info); err != nil {
				return nil, err
			}
			// The link itself is checked for ACLs too (ls does not follow
			// a link named on its command line): a right to delete it
			// would let another account replace it.
			folders = append(folders, next)
			if hops++; hops > 64 {
				return nil, &UnsafeStoreError{Path: next, Reason: "has too many symbolic links on its path"}
			}
			target, err := os.Readlink(next)
			if err != nil {
				return nil, fmt.Errorf("check credential store: %w", err)
			}
			if filepath.IsAbs(target) {
				cur = "/"
			}
			pending = append(splitPath(target), pending...)
			continue
		}
		if err := checkAncestor(next); err != nil {
			return nil, err
		}
		// A folder on the way that sits on a filesystem without enforced
		// modes could be replaced by another account whatever its modes say.
		if err := CheckFilesystem(next); err != nil {
			return nil, err
		}
		folders = append(folders, next)
		cur = next
	}
	return folders, nil
}

// makeStore makes the credential folder, for this account alone.
func makeStore(dir string) error { return os.MkdirAll(dir, 0700) }

// adoptStore has nothing to do: older versions made the folder 0700 too.
func adoptStore(string) {}

// restrictStore takes away others' access to the credential folder.
func restrictStore(dir string) {
	if info, err := os.Stat(dir); err == nil && info.Mode().Perm()&0o077 != 0 {
		_ = os.Chmod(dir, 0700)
	}
}

func splitPath(p string) []string {
	var out []string
	for _, part := range strings.Split(p, "/") {
		if part != "" {
			out = append(out, part)
		}
	}
	return out
}

func checkOwner(p string, info fs.FileInfo) error {
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return &UnsafeStoreError{Path: p, Reason: "cannot be checked"}
	}
	if st.Uid != uint32(os.Geteuid()) && st.Uid != 0 {
		return &UnsafeStoreError{Path: p, Reason: "is owned by another account"}
	}
	return nil
}

func checkAncestor(p string) error {
	info, err := os.Lstat(p)
	if err != nil {
		return fmt.Errorf("check credential store: %w", err)
	}
	if err := checkOwner(p, info); err != nil {
		return err
	}
	if !info.IsDir() {
		return &UnsafeStoreError{Path: p, Reason: "is not a folder"}
	}
	mode := info.Mode()
	if mode.Perm()&0o022 != 0 && mode&fs.ModeSticky == 0 {
		return &UnsafeStoreError{Path: p, Reason: fmt.Sprintf("can be written by other accounts (mode %o)", mode.Perm())}
	}
	return nil
}
