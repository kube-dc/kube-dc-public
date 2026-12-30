//go:build linux

package config

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestEnforcingFilesystems(t *testing.T) {
	if err := checkFilesystem(t.TempDir()); err != nil {
		t.Fatalf("the test folder's filesystem was refused: %v", err)
	}
	for magic, want := range map[uint32]bool{
		0xEF53: true, 0x01021994: true,
		0x6969:       false, // NFS
		0x65735546:   false, // FUSE
		0xFF534D42:   false, // CIFS
		0xFE534D42:   false, // SMB2
		0x4D44:       false, // FAT
		overlayMagic: false, // only through checkRootOverlay
		0x12345678:   false, // unknown
	} {
		if enforcingFS[magic] != want {
			t.Errorf("enforcingFS[%#x] = %v", magic, !want)
		}
	}
	var unsafe *UnsafeStoreError
	if err := checkFilesystem("/nonexistent-dt132"); err == nil || errors.As(err, &unsafe) {
		t.Fatalf("a missing folder: %v", err)
	}
	// An overlay is accepted only as the root itself; a temporary folder on
	// a mount of its own is not one.
	if m, err := mountOf("/dev/shm"); err == nil && m.point != "/" {
		if err := checkRootOverlay("/dev/shm"); !errors.As(err, &unsafe) {
			t.Fatalf("an overlay outside the root: %v", err)
		}
	}
}

func TestMountByIDAndLayers(t *testing.T) {
	// 42 hides 41: only the ID tells them apart.
	info := "22 1 8:1 / / rw,relatime - overlay overlay rw,lowerdir=/l1:/l\\0402:/l\\134:3,upperdir=/up\\0541,workdir=/w\n" +
		"41 22 0:41 / /home/me/My\\040Files rw shared:1 - ext4 /dev/sdb rw\n" +
		"42 22 0:42 / /home/me/My\\040Files rw - nfs4 srv:/x rw\n"
	if m, ok := mountByID(info, 42); !ok || m.point != "/home/me/My Files" || m.options != "rw" {
		t.Errorf("mount 42: %+v, %v", m, ok)
	}
	if _, ok := mountByID(info, 4); ok {
		t.Error("found a mount that is not listed")
	}
	m, _ := mountByID(info, 22)
	if got := strings.Join(overlayLayers(m.options), "|"); got != "/l1|/l 2|/l:3|/up,1" {
		t.Errorf("overlay layers %q", got)
	}
	if got := strings.Join(overlayLayers("rw,lowerdir+=/a:1,lowerdir+=/b,datadir+=/c"), "|"); got != "/a:1|/b|/c" {
		t.Errorf("overlay layers, one per option: %q", got)
	}
	if got := strings.Join(overlayLayers("ro,lowerdir=/a::/data"), "|"); got != "/a|/data" {
		t.Errorf("overlay layers with a data-only layer: %q", got)
	}
}

func TestMountIDTellsMountsApart(t *testing.T) {
	root, err := mountIDAt("/")
	if err != nil {
		t.Fatal(err)
	}
	proc, err := mountIDAt("/proc")
	if err != nil || proc == root {
		t.Fatalf("/proc and / have mount IDs %d and %d (%v)", proc, root, err)
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "f")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	a, _ := mountIDAt(dir)
	b, _ := mountIDAt(path)
	if c, err := mountIDOf(f); err != nil || a != b || b != c {
		t.Fatalf("one folder, mount IDs %d, %d and %d (%v)", a, b, c, err)
	}
}
