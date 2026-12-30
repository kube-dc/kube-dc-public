//go:build darwin

package config

import (
	"fmt"
	"syscall"
)

// enforcingFS are the filesystems known to enforce owner and mode bits for
// every account, and locks between all processes using them (see
// fstype_linux.go). Anything else (nfs, smbfs, msdos, exfat, ntfs, webdav,
// macFUSE...) is refused, and so is an APFS or HFS volume mounted with
// "ignore ownership", where every account owns every file.
var enforcingFS = map[string]bool{"apfs": true, "hfs": true}

// mntIgnoreOwnership is MNT_IGNORE_OWNERSHIP of <sys/mount.h>.
const mntIgnoreOwnership = 0x00200000

func checkFilesystem(dir string) error {
	var st syscall.Statfs_t
	if err := syscall.Statfs(dir, &st); err != nil {
		return fmt.Errorf("check credential store: %w", err)
	}
	b := make([]byte, 0, len(st.Fstypename))
	for _, c := range st.Fstypename {
		if c == 0 {
			break
		}
		b = append(b, byte(c))
	}
	if name := string(b); !enforcingFS[name] {
		return &UnsafeStoreError{Path: dir, Reason: "is on a " + name + " filesystem, which is not known to restrict access by owner and permission bits; a shared sign-in needs a home folder on a local disk"}
	}
	if st.Flags&mntIgnoreOwnership != 0 {
		return &UnsafeStoreError{Path: dir, Reason: "is on a volume mounted with ownership ignored, where every account owns every file"}
	}
	return nil
}
