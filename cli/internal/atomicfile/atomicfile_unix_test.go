//go:build !windows

package atomicfile

import (
	"fmt"
	"syscall"
	"testing"
)

// A filesystem without directory sync must not turn a successful save into a
// failed login, while a sync that was attempted and failed is still reported.
func TestSyncUnsupportedIsNotAFailure(t *testing.T) {
	for _, errno := range []syscall.Errno{syscall.EINVAL, syscall.ENOTSUP, syscall.EOPNOTSUPP, syscall.ENOSYS} {
		if !syncUnsupported(fmt.Errorf("sync dir: %w", errno)) {
			t.Errorf("%v must count as unsupported", errno)
		}
	}
	for _, errno := range []syscall.Errno{syscall.EIO, syscall.ENOSPC, syscall.EACCES} {
		if syncUnsupported(fmt.Errorf("sync dir: %w", errno)) {
			t.Errorf("%v is a real failure and must be reported", errno)
		}
	}
	if syncUnsupported(nil) {
		t.Error("nil is not an error")
	}
	if err := syncDir(t.TempDir()); err != nil {
		t.Errorf("syncing an ordinary directory: %v", err)
	}
}
