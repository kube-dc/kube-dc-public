//go:build linux

package config

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"

	"golang.org/x/sys/unix"
)

// enforcingFS are the filesystems, by statfs magic number, known to enforce
// owner and mode bits for every account, and file locks between every
// process that can open the files: local disk filesystems, tmpfs, and the
// read-only system images. Anything else gives no such evidence and is
// refused: FUSE, SMB/CIFS, FAT and NTFS may serve the files to other accounts
// whatever modes they report, and NFS can do so too (an export with all_squash
// maps every account to one), while its locks may exclude only processes of
// the same client. Overlayfs has its own rule (checkRootOverlay).
// Keyed by the 32-bit magic, as f_type is 32 bits on 32-bit systems.
var enforcingFS = map[uint32]bool{
	0xEF53:     true, // ext2/3/4
	0x58465342: true, // XFS
	0x9123683E: true, // Btrfs
	0x01021994: true, // tmpfs
	0x2FC12FC1: true, // ZFS
	0xF2F52010: true, // F2FS
	0xCA451A4E: true, // bcachefs
	0x52654973: true, // ReiserFS
	0x3153464A: true, // JFS
	0x858458F6: true, // ramfs
	0xE0F5E1E2: true, // EROFS
	0x73717368: true, // SquashFS
	// The automounter's own folders (such as /home); only root changes
	// their entries. What it mounts below them is checked for itself.
	0x0187: true,
}

const overlayMagic = 0x794C7630

// checkFilesystem refuses a folder on a filesystem that is not known to
// enforce owner and mode bits and file locks.
func checkFilesystem(path string) error {
	var st syscall.Statfs_t
	if err := syscall.Statfs(path, &st); err != nil {
		return fmt.Errorf("check credential store: %w", err)
	}
	magic := uint32(st.Type)
	switch {
	case enforcingFS[magic]:
		return nil
	case magic == overlayMagic:
		return checkRootOverlay(path)
	}
	return &UnsafeStoreError{Path: path, Reason: fmt.Sprintf("is on a filesystem (type %#x) that is not known to restrict access by owner and permission bits; a shared sign-in needs a home folder on a local disk (not NFS, SMB, FAT, NTFS or FUSE)", magic)}
}

// checkRootOverlay accepts an overlay only as the root filesystem itself: a
// container's root, or an image-based system's. Its layers are checked where
// they can be seen. A layer that cannot be seen is taken on trust (owner
// decision, 29 Nov 2026): inside a container the layers are paths of the host,
// and the console's cloud shell keeps its credentials on that root. An overlay
// mounted anywhere else is refused.
func checkRootOverlay(path string) error {
	m, err := mountOf(path)
	if err != nil {
		return &UnsafeStoreError{Path: path, Reason: "is on an overlay whose mount cannot be read: " + err.Error()}
	}
	if m.point != "/" {
		return &UnsafeStoreError{Path: path, Reason: "is on an overlay filesystem mounted at " + m.point + ", which cannot be checked"}
	}
	for _, layer := range overlayLayers(m.options) {
		var st syscall.Statfs_t
		if !filepath.IsAbs(layer) || syscall.Statfs(layer, &st) != nil {
			continue // not visible from here: trusted, see above
		}
		if !enforcingFS[uint32(st.Type)] {
			return &UnsafeStoreError{Path: path, Reason: "is on an overlay whose layer " + layer + " is on a filesystem that is not known to restrict access by owner and permission bits"}
		}
	}
	return nil
}

// overlayLayers names the backing folders in an overlay's mount options, as
// /proc/self/mountinfo shows them.
func overlayLayers(options string) []string {
	var out []string
	for _, opt := range strings.Split(options, ",") {
		key, val, _ := strings.Cut(opt, "=")
		val = unescapeMount(val)
		switch key {
		case "upperdir", "lowerdir+", "datadir+":
			out = append(out, val) // one folder
		case "lowerdir":
			// A colon separates layers; one inside a name is written "\:".
			const colon = "\x00"
			for _, l := range strings.Split(strings.ReplaceAll(val, `\:`, colon), ":") {
				if l != "" {
					out = append(out, strings.ReplaceAll(l, colon, ":"))
				}
			}
		}
	}
	return out
}

type mountEntry struct{ point, options string }

// mountOf returns the mount that holds path, found by its mount ID, so that
// a mount hidden under another one is never taken for it.
func mountOf(path string) (mountEntry, error) {
	id, err := mountIDAt(path)
	if err != nil {
		return mountEntry{}, err
	}
	data, err := os.ReadFile("/proc/self/mountinfo")
	if err != nil {
		return mountEntry{}, err
	}
	m, ok := mountByID(string(data), id)
	if !ok {
		return mountEntry{}, fmt.Errorf("mount %d is not listed", id)
	}
	return m, nil
}

func mountByID(mountinfo string, id uint64) (mountEntry, bool) {
	for _, line := range strings.Split(mountinfo, "\n") {
		pre, post, ok := strings.Cut(line, " - ")
		f, g := strings.Fields(pre), strings.Fields(post)
		if !ok || len(f) < 5 || len(g) < 3 || f[0] != strconv.FormatUint(id, 10) {
			continue
		}
		return mountEntry{point: unescapeMount(f[4]), options: g[2]}, true
	}
	return mountEntry{}, false
}

// mountIDAt identifies the mount path is on, without following a link at
// its end or opening the file for reading.
func mountIDAt(path string) (uint64, error) {
	fd, err := unix.Open(path, unix.O_PATH|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return 0, &os.PathError{Op: "open", Path: path, Err: err}
	}
	defer unix.Close(fd)
	return mountIDOfFD(fd)
}

func mountIDOf(f *os.File) (uint64, error) { return mountIDOfFD(int(f.Fd())) }

func mountIDOfFD(fd int) (uint64, error) {
	data, err := os.ReadFile("/proc/self/fdinfo/" + strconv.Itoa(fd))
	if err != nil {
		return 0, fmt.Errorf("cannot identify its mount: %v", err)
	}
	for _, line := range strings.Split(string(data), "\n") {
		if v, ok := strings.CutPrefix(line, "mnt_id:"); ok {
			return strconv.ParseUint(strings.TrimSpace(v), 10, 64)
		}
	}
	return 0, fmt.Errorf("cannot identify its mount")
}

// unescapeMount undoes the octal escapes of mountinfo (\040 for a space).
func unescapeMount(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+3 < len(s) {
			if n, err := strconv.ParseUint(s[i+1:i+4], 8, 8); err == nil {
				b.WriteByte(byte(n))
				i += 3
				continue
			}
		}
		b.WriteByte(s[i])
	}
	return b.String()
}
