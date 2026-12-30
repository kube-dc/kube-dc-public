package config

import (
	"encoding/json"
	"os"
	"strings"
)

// Desktop-shared sign-ins (DT1.32; owner decision, 29 Nov 2026).
//
// A stored sign-in is desktop-shared once "kube-dc session token" has been run
// for it: a program that keeps running (Kube-DC Desktop) then relies on the
// same record as the terminal. Only such a sign-in gets the strict rules: the
// store must pass checkPrivateStore, nothing renews or replaces the record
// without its lock, and a renewal records its doubt before it starts
// (SessionState). Every other sign-in keeps the behaviour the CLI had before:
// it works on NFS, SMB, FUSE or FAT home folders, without locks, and below
// folders others can write to.
//
// The mark is a file beside the record, "<record>.desktop", that names the
// record's login generation:
//
//	{"generation":"g1.…"}
//
// It counts only while the record has exactly that generation. Every login
// writes a new generation, so a login, desktop-shared before or not, starts
// unshared; having a generation does not make a record shared. An older
// kube-dc drops the generation when it rewrites the record, which ends the
// sharing: "kube-dc session" then reports the sign-in as replaced.

type sharedMark struct {
	Generation string `json:"generation"`
}

func sharedPath(credPath string) string {
	return strings.TrimSuffix(credPath, ".json") + ".desktop"
}

// Shared reports whether creds, as read from the store, is desktop-shared. A
// mark that cannot be read counts for whatever generation is stored.
func (m *CredentialsManager) Shared(creds *Credentials) bool {
	if creds.Realm == "" || creds.Generation == "" {
		return false // kube-dc session serves neither
	}
	path := sharedPath(m.savePath(creds))
	if info, err := os.Lstat(path); err != nil {
		return !os.IsNotExist(err)
	} else if !info.Mode().IsRegular() {
		return true // not opened: it could be a pipe that blocks
	}
	data, err := readFile(path)
	if err != nil {
		return !os.IsNotExist(err)
	}
	var mark sharedMark
	return json.Unmarshal(data, &mark) != nil || mark.Generation == "" || mark.Generation == creds.Generation
}

func (m *CredentialsManager) sharedAt(credPath string) bool {
	// Without a mark the record is not even opened: a login or a logout never
	// depended on being able to read it.
	if _, err := os.Lstat(sharedPath(credPath)); os.IsNotExist(err) {
		return false
	}
	c, err := readCredentials(credPath)
	return err == nil && m.Shared(c)
}

// MarkShared durably marks the record of s as desktop-shared. The caller holds
// its lock, and m is strict: a store that does not pass the check never gets a
// shared sign-in.
func (m *CredentialsManager) MarkShared(s *Snapshot) error {
	if err := m.check(); err != nil {
		return err
	}
	if m.Shared(s.Creds) {
		return nil
	}
	data, err := json.Marshal(sharedMark{Generation: s.Creds.Generation})
	if err != nil {
		return err
	}
	if err := writeFileAtomic(sharedPath(s.Path), data); err != nil {
		// It may be in place but not flushed; a later run must not take it
		// for a durable mark.
		_ = os.Remove(sharedPath(s.Path))
		return err
	}
	return nil
}

// Strict returns a manager of the same store that verifies, before every
// operation, that the store is restricted to the account (checkPrivateStore),
// and fails with an *UnsafeStoreError when it is not. "kube-dc session" uses
// it, and so does whatever renews a desktop-shared sign-in.
func (m *CredentialsManager) Strict() *CredentialsManager {
	strict := *m
	strict.strict = true
	return &strict
}

func (m *CredentialsManager) check() error {
	if !m.strict {
		return nil
	}
	return checkPrivateStore(m.baseDir)
}

// removeSidecars removes the session state, the shared mark and the login
// journal beside a credential file, for a record that was removed or replaced by a login. The
// caller holds the record's lock, or knows that nothing can take it: otherwise
// they could already be those of a newer record. Each names a revision or
// generation that no longer exists, so one that stays behind has no effect.
func removeSidecars(credPath string) error {
	return removeFiles(statePath(credPath), sharedPath(credPath), attemptPath(credPath))
}
