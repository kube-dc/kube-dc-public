package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/shalb/kube-dc/cli/internal/atomicfile"
)

// Sign-out against a refresh (DT1.33).
//
// A logout deletes a record; a refresh that started before it must not write
// the record back. The record's lock orders the two. An ordinary sign-in must
// also work where that lock cannot be had (NFS, SMB, FUSE or FAT home folders;
// a holder that is suspended for longer than LockWait), so the files
// themselves keep the order:
//
//	a refresh                            a logout
//	1. writes its temporary file         1. deletes the record
//	2. checks that the record is still   2. deletes the temporary files
//	   the one it started from           3. looks for the record again, and
//	3. renames the temporary file           starts over if it came back
//	   over the record
//
// A refresh whose check still finds the record made its temporary file before
// the logout's step 2. Either that step deletes the file, and the rename fails,
// or the rename came first, and the logout's step 3 finds the record. So
// whatever the timing, no record is left when the logout returns, and none
// appears later. This needs only that processes see each other's changes to the
// folder at once, which holds on one computer. Two computers that share a home
// folder over a network, without working locks, can still miss each other's
// changes for as long as their file system caches the folder.
//
// An older kube-dc makes its check before its temporary file; one that is
// stopped exactly between the two, for longer than a logout waits, can still
// write the record back.

// ErrReplaced means another login stored a sign-in while a logout waited or
// worked. That sign-in is left as it is.
var ErrReplaced = errors.New("another login replaced this sign-in meanwhile")

// sameLogin reports whether b, a later read of a record, comes from the same
// login as a. A refresh keeps both the generation and the creation time; an
// older kube-dc drops the generation when it rewrites the record, and a record
// without a creation time gets one when it is rewritten.
func sameLogin(a, b *Credentials) bool {
	if a.Generation != "" && b.Generation != "" {
		return a.Generation == b.Generation
	}
	return a.CreatedAt.Equal(b.CreatedAt) || a.CreatedAt.IsZero() && b.Generation == ""
}

// tempFiles returns the temporary files of saves of path that have not been
// renamed: "<path>.<random>.tmp", as atomicfile names them. A save that died
// leaves one behind; it holds tokens and no command reads it.
func tempFiles(path string) ([]string, error) {
	entries, err := os.ReadDir(filepath.Dir(path))
	if err != nil {
		return nil, err
	}
	var out []string
	for _, e := range entries {
		random, ok := strings.CutPrefix(e.Name(), filepath.Base(path)+".")
		if !ok {
			continue
		}
		if random, ok = strings.CutSuffix(random, ".tmp"); ok && !strings.Contains(random, ".") {
			out = append(out, filepath.Join(filepath.Dir(path), e.Name()))
		}
	}
	return out, nil
}

// removeTemps deletes the temporary files of path. Only a logout removes those
// of a record: a save cannot tell an abandoned file from one another process
// is about to rename.
func removeTemps(path string) error {
	temps, err := tempFiles(path)
	if err != nil {
		return err
	}
	var failed []error
	for _, tmp := range temps {
		if err := os.Remove(tmp); err != nil && !os.IsNotExist(err) {
			failed = append(failed, err)
		}
	}
	return errors.Join(failed...)
}

// recordsRemovedHook runs after the records were deleted and before the
// temporary files are. Tests use it to put another process exactly there.
var recordsRemovedHook = func() {}

// removeRecords deletes the credential files in records, and the temporary
// files of those in staged, in the order described above. It returns
// ErrReplaced when a sign-in of another login appeared after the deletion.
func removeRecords(records, staged []string) error {
	var removed []*Credentials
	for attempt := 0; attempt < 20; attempt++ {
		var failed []error
		found := false
		for _, path := range records {
			c, readErr := readCredentials(path)
			if os.IsNotExist(readErr) {
				// A link whose target is missing is there all the same.
				if _, err := os.Lstat(path); err != nil {
					continue
				}
			}
			if attempt > 0 {
				known := false
				for _, r := range removed {
					known = known || readErr == nil && sameLogin(r, c)
				}
				if !known {
					return ErrReplaced
				}
			}
			found = true
			if err := atomicfile.Remove(path); err != nil {
				failed = append(failed, err)
			} else if readErr == nil {
				removed = append(removed, c)
			}
		}
		if attempt > 0 && !found {
			return nil
		}
		recordsRemovedHook()
		for _, path := range staged {
			failed = append(failed, removeTemps(path))
		}
		if err := errors.Join(failed...); err != nil {
			return err
		}
	}
	return errors.New("another process keeps storing this sign-in")
}

// removeLocked deletes the files of one sign-in and what belongs to them. It
// waits for a refresh that is in flight. When a lock cannot be taken it deletes
// anyway, except for a desktop-shared record, which is kept and the error
// returned: nothing touches one without its lock. A logout never checks the
// store: removing tokens from a folder that is not private is better than
// leaving them there.
func (m *CredentialsManager) removeLocked(paths ...string) error {
	busy := false
	for _, path := range paths {
		release, err := m.lockPath(path, time.Time{})
		if err == nil {
			defer release()
			continue
		}
		if m.sharedAt(path) {
			return err
		}
		busy = busy || errors.Is(err, ErrLockBusy)
	}
	switch err := removeRecords(paths, paths); {
	case errors.Is(err, ErrReplaced):
		return nil // a login that came after the logout stays
	case err != nil:
		return err
	}
	if !busy {
		for _, path := range paths {
			_ = removeSidecars(path)
		}
	}
	return nil
}

// Delete removes every sign-in of the given server: the legacy file and every
// realm-specific one. SignOutRealm removes just one realm's.
func (m *CredentialsManager) Delete(server string) error {
	// Each sign-in under its own lock: one that is busy is kept and
	// reported, and the others are still removed.
	var failed []error
	// When the legacy file names a realm, a refresh of it holds the lock of
	// the realm file and stores its result there: the two go together.
	legacy, withLegacy := []string{m.legacyPath(server)}, ""
	if c, err := readCredentials(legacy[0]); err == nil && c.Realm != "" {
		withLegacy = m.realmPath(server, c.Realm)
		legacy = []string{withLegacy, legacy[0]}
	}
	if err := m.removeLocked(legacy...); err != nil {
		failed = append(failed, fmt.Errorf("failed to delete credentials: %w", err))
		if withLegacy != "" {
			// The realm's record is kept (shared and busy); the legacy one
			// is not shared, and goes.
			if err := m.removeLocked(m.legacyPath(server)); err != nil {
				failed = append(failed, fmt.Errorf("failed to delete credentials: %w", err))
			}
		}
	}
	matches, err := m.realmMatches(server)
	if err != nil {
		return errors.Join(append(failed, err)...)
	}
	for _, p := range matches {
		if p == withLegacy {
			continue
		}
		if err := m.removeLocked(p); err != nil {
			failed = append(failed, fmt.Errorf("failed to delete %s: %w", p, err))
		}
	}
	if len(failed) != 0 {
		return errors.Join(failed...)
	}
	// Temporary files of realms that never got as far as a credential file.
	m.removeTempsLocked(filepath.Join(m.baseDir, serverHash(server)+"-*.json.*.tmp"))
	return nil
}

// SignOutRealm removes the sign-in of one server and realm, and nothing of any
// other: the realm's record, its temporary files, state file and shared mark,
// and the server's legacy record when that names the realm. It makes no
// network request.
//
// An error means the sign-out stopped: the lock stayed busy (ErrLockBusy,
// nothing was changed), or another login's sign-in is there now and was left
// (ErrReplaced).
// Otherwise left says what may still hold this sign-in and why it was not
// removed; empty means the cleanup is complete.
//
// then, when not nil, is called once the realm's record is gone, still under
// the lock, so that a login of the same realm comes wholly before or after it.
func (m *CredentialsManager) SignOutRealm(server, realm string, then func()) (removed bool, left []string, err error) {
	if realm == "" || slugify(realm) != realm {
		return false, nil, fmt.Errorf("%q is not a realm name", realm)
	}
	record, legacy := m.realmPath(server, realm), m.legacyPath(server)
	before, _ := m.LoadForRealm(server, realm)
	release, lockErr := m.lockPath(record, time.Time{})
	if lockErr == nil {
		defer release()
	} else if errors.Is(lockErr, ErrLockBusy) {
		return false, nil, lockErr
	} else if m.sharedAt(record) {
		return false, []string{fmt.Sprintf("%s, which Kube-DC Desktop shares and which cannot be locked: %v", record, lockErr)}, nil
	}
	if now, err := m.LoadForRealm(server, realm); err == nil && (before == nil || !sameLogin(before, now)) {
		return false, nil, ErrReplaced
	}

	// owner sorts a file by the realm stored in it.
	const mine, others, unknown = 0, 1, 2
	owner := func(path string) int {
		switch c, err := readCredentials(path); {
		case err != nil || c.Realm == "":
			return unknown
		case c.Realm == realm:
			return mine
		}
		return others
	}
	exists := func(path string) bool {
		_, err := os.Lstat(path)
		return !os.IsNotExist(err)
	}

	// The realm's own file is this realm's by its name, readable or not. Only
	// a file system that ignores case can have another realm's there.
	if exists(record) && owner(record) == others {
		return false, []string{record + " holds the sign-in of another realm"}, nil
	}
	records := []string{record}
	staged, err := tempFiles(record)
	if err != nil {
		return false, nil, err
	}
	removed = exists(record) || len(staged) > 0
	// The legacy file is keyed by the server alone.
	if exists(legacy) {
		switch owner(legacy) {
		case mine:
			records, removed = append(records, legacy), true
		case unknown:
			left = append(left, legacy+" does not say which realm it belongs to")
		}
	}
	switch err := removeRecords(records, []string{record}); {
	case errors.Is(err, ErrReplaced):
		return removed, left, err
	case err != nil:
		return removed, append(left, err.Error()), nil
	}
	// Where the lock cannot be taken at all, no program can have shared a
	// newer record of this realm meanwhile.
	if err := removeSidecars(record); err != nil {
		left = append(left, err.Error())
	}
	temps, err := tempFiles(legacy)
	if err != nil {
		left = append(left, err.Error())
	}
	for _, tmp := range temps {
		switch owner(tmp) {
		case mine:
			if err := os.Remove(tmp); err != nil && !os.IsNotExist(err) {
				left = append(left, err.Error())
			}
		case unknown:
			left = append(left, tmp+" does not say which realm it belongs to")
		}
	}
	if then != nil {
		then()
	}
	return removed, left, nil
}
