//go:build !linux && !darwin && !windows

package config

// checkFilesystem refuses the store here: on this system kube-dc has no list
// of filesystems known to enforce owner and mode bits, so nothing proves that
// the store is restricted to the account.
func checkFilesystem(dir string) error {
	return &UnsafeStoreError{Path: dir, Reason: "cannot be checked for a filesystem that enforces permissions on this system"}
}
