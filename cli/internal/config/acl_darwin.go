//go:build darwin

package config

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
)

// checkNoExtendedACL refuses a store when an access control list grants
// another account a right that matters: on the folders on its path, any that
// changes where the path leads; on the store folder and its files, anything. On
// macOS an ACL "allow" entry can let another account read a file whose mode
// bits say 0600, or replace a folder's entries although its mode bits forbid
// it. "deny" entries take nothing away from the owner and are accepted (a
// home folder has "group:everyone deny delete" by default). Go has no call
// that reads ACLs without cgo, so the system's ls reports them (ls -lde).
//
// A file can be renamed away between the listing and ls (another realm's
// save); the check is then repeated, a few times at most.
func checkNoExtendedACL(dir string, ancestors []string) error {
	// The folders on the way: no entry may let another account change where
	// the path leads; searching them is fine.
	if err := lsACL(ancestors, false); err != nil {
		return err
	}
	for attempt := 0; attempt < 3; attempt++ {
		entries, err := os.ReadDir(dir)
		if err != nil {
			return fmt.Errorf("check credential store: %w", err)
		}
		paths := []string{dir}
		for _, e := range entries {
			if !e.IsDir() {
				paths = append(paths, filepath.Join(dir, e.Name()))
			}
		}
		// The store and its files: no "allow" entry at all.
		err = lsACL(paths, true)
		var unsafe *UnsafeStoreError
		if err == nil || errors.As(err, &unsafe) && unsafe.Reason != errNotChecked {
			return err
		}
	}
	return &UnsafeStoreError{Path: dir, Reason: errNotChecked}
}

const errNotChecked = "could not be checked for access control lists"

func lsACL(paths []string, store bool) error {
	cmd := exec.Command("/bin/ls", append([]string{"-lde"}, paths...)...)
	cmd.Env = []string{"LC_ALL=C", "PATH=/usr/bin:/bin"}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	// ls reports a failed ACL lookup on standard error and then prints no
	// entries, which would look like no ACL: anything on standard error
	// means the ACLs are not known.
	if err != nil || stderr.Len() != 0 {
		// A file renamed away in between (another realm's save) makes ls
		// fail; the caller lists again.
		return &UnsafeStoreError{Path: paths[0], Reason: errNotChecked}
	}
	if aclGrants(string(out), store) {
		return &UnsafeStoreError{Path: paths[len(paths)-1], Reason: "or a folder on its path has an access control list that grants access (see ls -lde; remove it with chmod -N)"}
	}
	return nil
}
