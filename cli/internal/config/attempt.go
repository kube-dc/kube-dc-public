package config

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// LoginAttempt is the non-secret journal of a program's login (kube-dc session
// login, DT1.32), in "<record>.attempt" beside the credential file. It is
// written under the record's lock just before the sign-in, and names the
// generation about to be stored. So after a crash the record itself says what
// happened: the attempt's sign-in is stored if, and only if, the record has
// that generation. A refresh keeps the generation; a later login or a logout
// ends it, and with it the journal's meaning, even where the file stays behind.
//
// It also holds what is needed to write the login's kubectl contexts again when
// the process ended between the two files. One journal per record is kept: the
// last login's.
type LoginAttempt struct {
	ID         string `json:"attempt"`
	Generation string `json:"generation"`
	// APICACert is the CA certificate of the API server for the contexts;
	// empty means the system's trust.
	APICACert string `json:"apiCaCert,omitempty"`
	// ExecCommand is the credential plugin's path; empty means kube-dc
	// through PATH.
	ExecCommand string `json:"execCommand,omitempty"`
	// Kubeconfig is the absolute path of the file the contexts go to. A
	// recovery can run with another KUBECONFIG than the login had.
	Kubeconfig string `json:"kubeconfig"`
	// ContextsWritten is set once the kubeconfig has the contexts. They are
	// then the person's, and never written again.
	ContextsWritten bool `json:"contextsWritten,omitempty"`
}

func attemptPath(credPath string) string {
	return strings.TrimSuffix(credPath, ".json") + ".attempt"
}

// LoginAttempt returns the journal beside the record of (server, realm), or
// nil when there is none that can be read as one.
func (m *CredentialsManager) LoginAttempt(server, realm string) (*LoginAttempt, error) {
	if err := m.check(); err != nil {
		return nil, err
	}
	data, err := readFile(attemptPath(m.realmPath(server, realm)))
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var a LoginAttempt
	if json.Unmarshal(data, &a) != nil || a.ID == "" || a.Generation == "" {
		return nil, nil
	}
	return &a, nil
}

// RecordLoginAttempt durably writes the journal beside the record of (server,
// realm). The caller holds that record's lock.
func (m *CredentialsManager) RecordLoginAttempt(server, realm string, a LoginAttempt) error {
	if err := m.check(); err != nil {
		return err
	}
	data, err := json.Marshal(a)
	if err != nil {
		return err
	}
	return writeFileAtomic(attemptPath(m.realmPath(server, realm)), data)
}

// SaveLoginAttempt stores creds as the login of attempt a: the journal first,
// then the record. last is called when only the replace of the record is left
// to do; its error stops the login with the previous record in place. The
// caller holds the record's lock.
func (m *CredentialsManager) SaveLoginAttempt(creds *Credentials, a LoginAttempt, last func() error) error {
	a.Generation = creds.Generation
	if err := m.RecordLoginAttempt(creds.Server, creds.Realm, a); err != nil {
		return err
	}
	if _, err := m.SaveGuarded(creds, nil, last); err != nil {
		return err
	}
	// The replaced sign-in's; neither has a meaning for the new one.
	_ = removeFiles(statePath(m.savePath(creds)), sharedPath(m.savePath(creds)))
	return nil
}

// CheckStore verifies the store, for a strict manager (see Strict).
func (m *CredentialsManager) CheckStore() error { return m.check() }

// AdoptStore is for a login, before CheckStore: see adoptStore.
func (m *CredentialsManager) AdoptStore() { adoptStore(m.baseDir) }

// LockRealm takes the lock of the record of (server, realm), waiting no later
// than until (see Lock).
func (m *CredentialsManager) LockRealm(server, realm string, until time.Time) (release func(), err error) {
	return m.lockPath(m.realmPath(server, realm), until)
}

// LockKubeconfig orders kube-dc processes that edit a kubeconfig: two logins to
// different realms hold different record locks but write the same file. It is
// best effort. When the lock cannot be had (no ~/.kube-dc, a filesystem without
// locks, a holder that is suspended) the edit goes on without it, as it did
// before the lock existed.
func LockKubeconfig() (release func()) {
	home, err := os.UserHomeDir()
	if err != nil {
		return func() {}
	}
	f, err := os.OpenFile(filepath.Join(home, ".kube-dc", "kubeconfig.lock"), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return func() {}
	}
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(lockPollInterval) {
		locked, err := TryLock(f)
		if locked {
			return func() {
				unlockFile(f)
				_ = f.Close()
			}
		}
		if err != nil || time.Now().After(deadline) {
			_ = f.Close()
			return func() {}
		}
	}
}

// removeFiles deletes files beside a record, and the temporary files of their
// saves.
func removeFiles(paths ...string) error {
	var failed []error
	for _, p := range paths {
		if err := os.Remove(p); err != nil && !os.IsNotExist(err) {
			failed = append(failed, err)
		}
		failed = append(failed, removeTemps(p))
	}
	return errors.Join(failed...)
}
