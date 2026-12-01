//go:build !windows

package config

import (
	"errors"
	"os"
	"syscall"
)

// tryLockFile takes an exclusive advisory flock on f without blocking. It
// reports false with a nil error while another process holds the lock.
func tryLockFile(f *os.File) (bool, error) {
	for {
		err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		switch {
		case err == nil:
			return true, nil
		case errors.Is(err, syscall.EINTR):
			continue
		case errors.Is(err, syscall.EWOULDBLOCK):
			return false, nil
		default:
			return false, err
		}
	}
}

// unlockFile has nothing to do: closing the descriptor releases a flock.
func unlockFile(*os.File) {}
