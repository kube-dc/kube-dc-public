//go:build windows

package atomicfile

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/sys/windows"
)

// sharingError reports whether err is one of the two errors another program's
// open handle causes. Go opens files without FILE_SHARE_DELETE, so for as long
// as any process is reading the file (kubectl and the credential plugin read
// the whole file and close it), replacing it fails with ERROR_ACCESS_DENIED,
// and a read that comes exactly during the replace fails with
// ERROR_SHARING_VIOLATION; virus scanners and indexers that open a newly
// written file cause the same two errors. Both pass on their own.
func sharingError(err error) bool {
	return errors.Is(err, windows.ERROR_ACCESS_DENIED) || errors.Is(err, windows.ERROR_SHARING_VIOLATION)
}

// retrySharing runs op, retrying a sharing error for sharingWindow (see
// retry). When the window ran out it returns op's last error inside an
// *InUseError for op name and path, unclassified; otherwise op's result and
// nil.
func retrySharing(name, path string, op func() error) (err error, gaveUp *InUseError) {
	start := time.Now()
	err, attempts, out := retry(op, sharingError, sharingWindow, maxSharingWait, realClock)
	if !out {
		return err, nil
	}
	return err, &InUseError{Op: name, Path: path, Waited: time.Since(start).Round(100 * time.Millisecond), Attempts: attempts, Err: err}
}

// replaceFile moves tmp over path (MoveFileEx with MOVEFILE_REPLACE_EXISTING).
// When the window runs out, path is still the previous file and the error says
// why as far as it can be told (see classify).
func replaceFile(tmp, path string) error {
	err, gaveUp := retrySharing("replace", path, func() error { return os.Rename(tmp, path) })
	if err == nil {
		return nil
	}
	if gaveUp != nil {
		switch classify(path, err) {
		case held:
			return gaveUp
		case unsure:
			return &GaveUpError{Path: path, Waited: gaveUp.Waited, Attempts: gaveUp.Attempts, Err: err}
		}
	}
	// Named by the file, not by the temporary file, which write then tries
	// to remove.
	return &os.PathError{Op: "replace", Path: path, Err: systemError(err)}
}

type verdict int

const (
	refused verdict = iota // the system refuses the replace
	held                   // another program has path open
	unsure                 // either
)

// classify tells a replace that ran out of retries because another program has
// path open from one the system refuses: both can end in ERROR_ACCESS_DENIED.
//   - A read-only file or a folder is refused, whatever the last error.
//   - A last attempt that met ERROR_SHARING_VIOLATION was held.
//   - Otherwise path is opened for deletion, which the replace needs:
//     ERROR_SHARING_VIOLATION means a handle that does not share deletion is
//     open (held), ERROR_ACCESS_DENIED that the user may not delete it
//     (refused). An open that succeeds proves neither: the program may have
//     just closed the file, or MoveFileEx may refuse for another reason, such
//     as a reader that shares deletion (V12 DT1.12 probe) or the temporary
//     file. So does a path that cannot be examined.
func classify(path string, err error) verdict {
	info, serr := os.Lstat(path)
	if serr == nil && (info.IsDir() || info.Mode().Perm()&0200 == 0) {
		return refused
	}
	if errors.Is(err, windows.ERROR_SHARING_VIOLATION) {
		return held
	}
	p, perr := windows.UTF16PtrFromString(longPath(path))
	if perr != nil {
		return unsure
	}
	h, oerr := windows.CreateFile(p, windows.DELETE,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE,
		nil, windows.OPEN_EXISTING, windows.FILE_FLAG_OPEN_REPARSE_POINT, 0)
	switch {
	case oerr == nil:
		_ = windows.CloseHandle(h)
		return unsure
	case errors.Is(oerr, windows.ERROR_SHARING_VIOLATION):
		return held
	case errors.Is(oerr, windows.ERROR_ACCESS_DENIED):
		return refused
	}
	return unsure
}

// longPath spells path for a direct CreateFile call the way Go's own file
// functions reach it: a path too long for the legacy limit is made absolute
// (GetFullPathName, which also turns / into \) and given the extended prefix,
// \\?\UNC\ for a share. A path already in the device or extended namespace
// is kept.
func longPath(path string) string {
	if devicePath(path) {
		return path
	}
	abs, err := filepath.Abs(path)
	if err != nil || len(abs) < 248 {
		return path
	}
	if strings.HasPrefix(abs, `\\`) {
		return `\\?\UNC\` + abs[2:]
	}
	return `\\?\` + abs
}

// devicePath reports whether path is in the device or extended namespace:
// \\?\ or \\.\ with either separator, or \??\ exactly.
func devicePath(p string) bool {
	if strings.HasPrefix(p, `\??\`) {
		return true
	}
	sep := func(c byte) bool { return c == '\\' || c == '/' }
	return len(p) >= 4 && sep(p[0]) && sep(p[1]) && (p[2] == '?' || p[2] == '.') && sep(p[3])
}

// keepOwner has nothing to do: a new file takes the access list its folder
// passes on, which for a file in the user's profile is the user's.
func keepOwner(*os.File, fs.FileInfo) {}

// syncDir has nothing to do: Windows has no directory handle to flush, and
// MoveFileEx is journaled by NTFS.
func syncDir(string) error { return nil }

// readFile reads path, retrying a sharing error for the same window as a
// replace. A read that still meets ERROR_SHARING_VIOLATION when the window
// ends gives an *InUseError. ERROR_ACCESS_DENIED at the end is returned as it
// is: outside the instant of a replace it means the read is refused.
func readFile(path string) (data []byte, err error) {
	err, gaveUp := retrySharing("read", path, func() error {
		data, err = os.ReadFile(path)
		return err
	})
	if gaveUp != nil && errors.Is(err, windows.ERROR_SHARING_VIOLATION) {
		return nil, gaveUp
	}
	return data, err
}
