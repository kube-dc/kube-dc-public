//go:build !windows

package atomicfile

import (
	"errors"
	"io/fs"
	"os"
	"syscall"
)

// replaceFile moves tmp over path. rename(2) is atomic, and a reader that
// already has the old file open keeps reading the old contents.
func replaceFile(tmp, path string) error {
	return os.Rename(tmp, path)
}

// keepOwner gives tmp the owner and group of old when they differ, as a write
// in place would have kept them: for example a kubeconfig written by `sudo -E`.
// Only root may give a file away, and a group only to one of its own; when the
// system refuses, the file keeps the writer's, which is what a new file gets.
func keepOwner(tmp *os.File, old fs.FileInfo) {
	st, ok := old.Sys().(*syscall.Stat_t)
	if !ok {
		return
	}
	// Compared with what the new file got, not with the process's ids: a
	// setgid folder gives it the folder's group.
	cur, err := tmp.Stat()
	if err != nil {
		return
	}
	now, ok := cur.Sys().(*syscall.Stat_t)
	if !ok || (now.Uid == st.Uid && now.Gid == st.Gid) {
		return
	}
	_ = tmp.Chown(int(st.Uid), int(st.Gid))
}

// syncDir flushes a directory, which is what makes a rename in it survive a
// power loss: fsync of the file alone does not persist its directory entry.
func syncDir(dir string) error {
	d, err := os.Open(dir)
	if err != nil {
		return err
	}
	err = d.Sync()
	if cerr := d.Close(); err == nil {
		err = cerr
	}
	if syncUnsupported(err) {
		// Some filesystems (network and FUSE mounts among them) cannot sync
		// a directory. The file is in place; only its durability across a
		// power loss is unknown, which must not fail a login.
		return nil
	}
	return err
}

// syncUnsupported reports whether err means the filesystem has no directory
// sync, as opposed to a sync that was attempted and failed.
func syncUnsupported(err error) bool {
	return errors.Is(err, syscall.EINVAL) || errors.Is(err, syscall.ENOTSUP) ||
		errors.Is(err, syscall.EOPNOTSUPP) || errors.Is(err, syscall.ENOSYS)
}

func readFile(path string) ([]byte, error) {
	return os.ReadFile(path)
}
