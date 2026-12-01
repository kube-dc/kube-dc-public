//go:build windows

package config

import (
	"errors"
	"os"

	"golang.org/x/sys/windows"
)

// allBytes locks the whole file, as the Go toolchain's own file lock does
// (cmd/go/internal/lockedfile).
const allBytes = ^uint32(0)

// tryLockFile takes an exclusive LockFileEx lock on f without blocking. It
// reports false with a nil error while another process holds the lock.
func tryLockFile(f *os.File) (bool, error) {
	err := windows.LockFileEx(windows.Handle(f.Fd()),
		windows.LOCKFILE_EXCLUSIVE_LOCK|windows.LOCKFILE_FAIL_IMMEDIATELY,
		0, allBytes, allBytes, new(windows.Overlapped))
	switch {
	case err == nil:
		return true, nil
	case errors.Is(err, windows.ERROR_LOCK_VIOLATION):
		return false, nil
	default:
		return false, err
	}
}

// unlockFile releases the lock explicitly. Windows also releases it when the
// handle is closed, but documents that as happening "eventually"; a waiting
// process should not depend on that delay.
func unlockFile(f *os.File) {
	_ = windows.UnlockFileEx(windows.Handle(f.Fd()), 0, allBytes, allBytes, new(windows.Overlapped))
}
