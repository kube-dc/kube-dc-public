package config

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/shalb/kube-dc/cli/internal/atomicfile"
)

// Credentials stores the cached authentication tokens for a server
type Credentials struct {
	Server             string    `json:"server"`
	KeycloakURL        string    `json:"keycloak_url"`
	Realm              string    `json:"realm"`
	ClientID           string    `json:"client_id"`
	AccessToken        string    `json:"access_token"`
	RefreshToken       string    `json:"refresh_token"`
	IDToken            string    `json:"id_token,omitempty"`
	AccessTokenExpiry  time.Time `json:"access_token_expiry"`
	RefreshTokenExpiry time.Time `json:"refresh_token_expiry"`
	User               UserInfo  `json:"user"`
	CACert             string    `json:"ca_cert,omitempty"`
	Insecure           bool      `json:"insecure,omitempty"`
	CreatedAt          time.Time `json:"created_at"`
	UpdatedAt          time.Time `json:"updated_at"`
}

// UserInfo contains user details extracted from the JWT token
type UserInfo struct {
	Email      string   `json:"email"`
	Org        string   `json:"org"`
	Groups     []string `json:"groups"`
	Namespaces []string `json:"namespaces"`
}

// CredentialsManager handles loading and saving credentials
type CredentialsManager struct {
	baseDir string
	// LockWait bounds how long Lock waits for another process. Tests shorten
	// it; everything else leaves the default.
	LockWait time.Duration
}

// NewCredentialsManager creates a new credentials manager
func NewCredentialsManager() (*CredentialsManager, error) {
	homeDir, err := os.UserHomeDir()
	if err != nil {
		return nil, fmt.Errorf("failed to get home directory: %w", err)
	}

	baseDir := filepath.Join(homeDir, ".kube-dc", "credentials")
	if err := os.MkdirAll(baseDir, 0700); err != nil {
		return nil, fmt.Errorf("failed to create credentials directory: %w", err)
	}

	return &CredentialsManager{baseDir: baseDir, LockWait: lockWait}, nil
}

// Load supports kubeconfigs that predate realm-aware credential files. It
// returns the legacy single-file entry when present. Realm-specific entries
// are never selected without an explicit realm, even when only one exists: an
// old Organization context must not silently consume a different identity.
// New callers must use LoadForRealm.
func (m *CredentialsManager) Load(server string) (*Credentials, error) {
	// Legacy path: single <server-hash>.json file (no realm in name).
	if c, err := readCredentials(m.legacyPath(server)); err == nil {
		return c, nil
	} else if !os.IsNotExist(err) {
		return nil, err
	}
	// Realm-specific files require an explicit realm, regardless of count.
	matches, err := m.realmMatches(server)
	if err != nil {
		return nil, err
	}
	if len(matches) == 0 {
		return nil, fmt.Errorf("no credentials found for %s", server)
	}
	if len(matches) == 1 {
		// Exactly one identity is cached for this server, so there is nothing to
		// confuse it with. Refusing here would break every kubeconfig context
		// written before contexts carried --realm: those users would find each
		// kubectl call failing after a CLI upgrade until they logged in again,
		// which is a worse outcome than using the one credential that exists.
		return readCredentials(matches[0])
	}
	// Two or more identities (e.g. an Organization login and a platform-admin
	// login against the same cluster). Guessing would run kubectl as the wrong
	// one, so require the caller to say which.
	return nil, fmt.Errorf("credentials for %s exist for %d realms but this context names none; run kube-dc login again to pin this context to an identity", server, len(matches))
}

// LoadForRealm loads credentials for a specific (server, realm) pair.
// This is what the exec plugin uses when the kubeconfig context's exec
// args include `--realm <name>`. When realm == "" the call is
// equivalent to Load (legacy fallback first).
func (m *CredentialsManager) LoadForRealm(server, realm string) (*Credentials, error) {
	if realm == "" {
		return m.Load(server)
	}
	// New realm-aware path first.
	if c, err := readCredentials(m.realmPath(server, realm)); err == nil {
		return c, nil
	} else if !os.IsNotExist(err) {
		return nil, err
	}
	// Fallback to the legacy file ONLY if its embedded realm matches —
	// otherwise we'd hand a tenant token to an admin context.
	if c, err := readCredentials(m.legacyPath(server)); err == nil {
		if c.Realm == realm {
			return c, nil
		}
	}
	return nil, fmt.Errorf("no credentials found for %s realm=%s", server, realm)
}

// Save saves credentials for a (server, realm) pair. Older callers that
// don't set creds.Realm continue to write the legacy filename so an
// existing operator's tenant kubeconfig keeps working through the
// upgrade.
func (m *CredentialsManager) Save(creds *Credentials) error {
	creds.UpdatedAt = time.Now()
	if creds.CreatedAt.IsZero() {
		creds.CreatedAt = creds.UpdatedAt
	}

	data, err := json.MarshalIndent(creds, "", "  ")
	if err != nil {
		return fmt.Errorf("failed to marshal credentials: %w", err)
	}

	if err := writeFileAtomic(m.savePath(creds), data); err != nil {
		return fmt.Errorf("failed to write credentials: %w", err)
	}

	return nil
}

// savePath is the file Save writes for creds, and so the file Lock guards.
func (m *CredentialsManager) savePath(creds *Credentials) string {
	if creds.Realm != "" {
		return m.realmPath(creds.Server, creds.Realm)
	}
	return m.legacyPath(creds.Server)
}

// Store saves credentials that did not come from a refresh: a login. It takes
// the refresh lock first, so a refresh that is in flight finishes and saves
// before the login does. A login must always succeed in storing what the user
// just obtained, so it saves even when the lock cannot be taken; a refresh
// that outlives that wait finds the stored credentials changed and does not
// write its own (SaveRefreshed).
func (m *CredentialsManager) Store(creds *Credentials) error {
	if release, err := m.lockPath(m.savePath(creds)); err == nil {
		defer release()
	}
	return m.Save(creds)
}

// SaveRefreshed stores the result of a refresh, unless the stored credentials
// are no longer the ones the refresh started from. usedRefreshToken is the
// refresh token that was presented to the identity provider.
//
// It returns the credentials now in the store and whether creds was written:
//   - (creds, true): nothing changed underneath; creds is stored.
//   - (other, false): a login or another refresh stored different credentials
//     meanwhile. They win; the caller should use them, not its own result.
//   - (nil, false): the credentials were removed meanwhile, by a logout.
//     Saving would undo it.
//
// The lock makes this exact for every process that holds it. The check is what
// protects against the ones that could not: a login or logout that gave up
// waiting for a stalled refresh, and a logout of a legacy file, whose lock is
// not the one a refresh of the same identity holds.
func (m *CredentialsManager) SaveRefreshed(creds *Credentials, usedRefreshToken string) (current *Credentials, saved bool, err error) {
	stored, err := m.LoadForRealm(creds.Server, creds.Realm)
	if err != nil {
		return nil, false, nil
	}
	if stored.RefreshToken != usedRefreshToken {
		return stored, false, nil
	}
	if err := m.Save(creds); err != nil {
		return creds, false, err
	}
	return creds, true, nil
}

// writeFileAtomic replaces a credential file so that a concurrent reader sees
// either the previous file or the new one, never an empty or half-written one:
// kubectl starts one exec plugin per invocation, so a second process regularly
// reads the file while the first is saving it. Credentials are stored 0600.
func writeFileAtomic(path string, data []byte) error {
	return atomicfile.Write(path, data, 0600)
}

func readFile(path string) ([]byte, error) {
	return atomicfile.ReadFile(path)
}

// removeTemps deletes the temporary files matching pattern. A save that died
// between writing and renaming leaves one behind; it holds tokens and no
// command reads it. Only a logout removes them: a save cannot tell an
// abandoned file from one another process is about to rename. The caller holds
// the lock of the credential file they belong to.
func removeTemps(pattern string) {
	matches, err := filepath.Glob(pattern)
	if err != nil {
		return
	}
	for _, tmp := range matches {
		_ = os.Remove(tmp)
	}
}

// removeTempsLocked deletes the temporary files matching pattern, taking the
// lock of the credential file each belongs to first. A login holds that lock
// from before it creates its temporary file until after the rename, so its
// file is never removed from under it.
func (m *CredentialsManager) removeTempsLocked(pattern string) {
	matches, err := filepath.Glob(pattern)
	if err != nil {
		return
	}
	byDest := map[string][]string{}
	for _, tmp := range matches {
		// "<credential file>.<random>.tmp", as writeFileAtomic names it.
		dest := strings.TrimSuffix(tmp, ".tmp")
		if i := strings.LastIndex(dest, "."); i > 0 {
			dest = dest[:i]
		}
		byDest[dest] = append(byDest[dest], tmp)
	}
	for dest, temps := range byDest {
		release, err := m.lockPath(dest)
		if errors.Is(err, ErrLockBusy) {
			// Something is still writing this credential. Its temporary
			// file is not abandoned; leave it for the next logout.
			continue
		}
		for _, tmp := range temps {
			_ = os.Remove(tmp)
		}
		if err == nil {
			release()
		}
	}
}

// PurgeTemps removes every temporary credential file. A logout of all servers
// calls it, because a save that died before its first rename left a file that
// belongs to no listed credential.
func (m *CredentialsManager) PurgeTemps() {
	m.removeTempsLocked(filepath.Join(m.baseDir, "*.json.*.tmp"))
}

// lockWait is the default for CredentialsManager.LockWait. The holder's
// critical section is one token request, which auth.CreateHTTPClient limits to
// 30 seconds, so a live holder always finishes within this.
var lockWait = 35 * time.Second

const lockPollInterval = 25 * time.Millisecond

// Lock takes the cross-process lock that serialises refreshes of one
// credential file, and returns the function that releases it.
//
// A refresh is a read-modify-write of the file around a token request. Without
// the lock, every process that finds the access token expired presents the
// same refresh token; an identity provider that rotates refresh tokens honours
// one of them and rejects the rest, which then report an expired session. The
// caller must load the credentials again after taking the lock: another
// process may have refreshed them while it waited.
//
// The lock is advisory and keyed by the file Save writes for creds. It is a
// separate "<file>.lock", because Save replaces the credential file itself, and
// it is never removed: unlinking it would let a third process lock a different
// file than the one a waiter already holds open. The operating system drops the
// lock when the holder exits, so a crash cannot wedge later runs.
//
// An error means the lock could not be taken: ErrLockBusy when another process
// still held it after lockWait, anything else when the filesystem cannot lock
// at all. Callers should then carry on unlocked rather than fail: that is the
// behaviour before the lock existed, and it must not become impossible to
// obtain a credential because a lock is unavailable.
//
// The lock is not reentrant: a process that holds it and asks again waits for
// itself until lockWait runs out.
func (m *CredentialsManager) Lock(creds *Credentials) (release func(), err error) {
	return m.lockPath(m.savePath(creds))
}

// ErrLockBusy means another process held the credentials lock for longer than
// lockWait.
var ErrLockBusy = errors.New("credentials are locked by another process")

func (m *CredentialsManager) lockPath(path string) (release func(), err error) {
	f, err := os.OpenFile(path+".lock", os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, fmt.Errorf("open credentials lock: %w", err)
	}
	wait := m.LockWait
	if wait <= 0 {
		wait = lockWait
	}
	deadline := time.Now().Add(wait)
	for {
		locked, err := tryLockFile(f)
		if locked {
			return func() {
				unlockFile(f)
				_ = f.Close()
			}, nil
		}
		if err != nil {
			_ = f.Close()
			return nil, fmt.Errorf("lock credentials: %w", err)
		}
		if !time.Now().Before(deadline) {
			_ = f.Close()
			return nil, fmt.Errorf("%w for %s", ErrLockBusy, wait)
		}
		time.Sleep(lockPollInterval)
	}
}

// Delete removes the legacy file plus every realm-specific file for the
// given server. Callers that want to delete just one realm should use
// DeleteForRealm.
func (m *CredentialsManager) Delete(server string) error {
	if err := m.removeLegacy(server); err != nil {
		return fmt.Errorf("failed to delete credentials: %w", err)
	}
	matches, err := m.realmMatches(server)
	if err != nil {
		return err
	}
	for _, p := range matches {
		if err := m.removeLocked(p); err != nil {
			return fmt.Errorf("failed to delete %s: %w", p, err)
		}
	}
	// Temporary files of realms that never got as far as a credential file.
	m.removeTempsLocked(filepath.Join(m.baseDir, serverHash(server)+"-*.json.*.tmp"))
	return nil
}

// removeLegacy deletes the legacy single file of a server. When that file
// names a realm, a refresh of it holds the lock of the realm file, because
// that is where Save puts the result; the logout takes that lock too, so it
// waits for the refresh instead of slipping in between its check of the store
// and its save.
func (m *CredentialsManager) removeLegacy(server string) error {
	path := m.legacyPath(server)
	if c, err := readCredentials(path); err == nil && c.Realm != "" {
		if release, err := m.lockPath(m.realmPath(server, c.Realm)); err == nil {
			defer release()
		}
	}
	return m.removeLocked(path)
}

// removeLocked deletes one credential file and any temporary file a dead save
// left beside it. It waits for a refresh that is in flight. Like a login, a
// logout goes ahead even when the lock cannot be taken; a refresh that
// outlives that wait finds the file gone and does not write it back
// (SaveRefreshed).
func (m *CredentialsManager) removeLocked(path string) error {
	if release, err := m.lockPath(path); err == nil {
		defer release()
	}
	removeTemps(path + ".*.tmp")
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

// DeleteForRealm removes a single (server, realm) credential file.
func (m *CredentialsManager) DeleteForRealm(server, realm string) error {
	var err error
	if realm == "" {
		err = m.removeLegacy(server)
	} else {
		err = m.removeLocked(m.realmPath(server, realm))
	}
	if err != nil {
		return fmt.Errorf("failed to delete credentials: %w", err)
	}
	return nil
}

// List lists all saved credentials
func (m *CredentialsManager) List() ([]*Credentials, error) {
	entries, err := os.ReadDir(m.baseDir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("failed to list credentials: %w", err)
	}

	var creds []*Credentials
	for _, entry := range entries {
		if entry.IsDir() || filepath.Ext(entry.Name()) != ".json" {
			continue
		}

		data, err := readFile(filepath.Join(m.baseDir, entry.Name()))
		if err != nil {
			continue
		}

		var c Credentials
		if err := json.Unmarshal(data, &c); err != nil {
			continue
		}
		creds = append(creds, &c)
	}

	return creds, nil
}

// IsAccessTokenValid checks if the access token is still valid
func (c *Credentials) IsAccessTokenValid() bool {
	// Add 30 second buffer for clock skew
	return time.Now().Add(30 * time.Second).Before(c.AccessTokenExpiry)
}

// IsRefreshTokenValid checks if the refresh token is still valid
func (c *Credentials) IsRefreshTokenValid() bool {
	// Add 60 second buffer for clock skew
	return time.Now().Add(60 * time.Second).Before(c.RefreshTokenExpiry)
}

// legacyPath returns the pre-realm-aware credential path. Old logins
// landed here; we keep reading from it forever so an in-flight upgrade
// doesn't invalidate a working tenant kubeconfig on the operator's
// machine.
func (m *CredentialsManager) legacyPath(server string) string {
	return filepath.Join(m.baseDir, serverHash(server)+".json")
}

// realmPath is the new layout: <server-hash>-<realm>.json. The realm
// name is slug-cleaned to keep filenames safe across operating systems
// (master, shalb, demo-org, etc. are all fine; we strip anything else).
func (m *CredentialsManager) realmPath(server, realm string) string {
	return filepath.Join(m.baseDir, serverHash(server)+"-"+slugify(realm)+".json")
}

// realmMatches returns every realm-specific credential path for a
// server (does not include the legacy file).
func (m *CredentialsManager) realmMatches(server string) ([]string, error) {
	prefix := serverHash(server) + "-"
	entries, err := os.ReadDir(m.baseDir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("read credentials dir: %w", err)
	}
	var out []string
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		if filepath.Ext(name) != ".json" {
			continue
		}
		if len(name) > len(prefix) && name[:len(prefix)] == prefix {
			out = append(out, filepath.Join(m.baseDir, name))
		}
	}
	return out, nil
}

func serverHash(server string) string {
	h := sha256.Sum256([]byte(server))
	return hex.EncodeToString(h[:8])
}

// slugify keeps [a-zA-Z0-9._-] from the realm name. Realm names from
// Keycloak are already simple identifiers (master, shalb, demo) so this
// usually passes through unchanged.
func slugify(s string) string {
	out := make([]byte, 0, len(s))
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c >= 'a' && c <= 'z',
			c >= 'A' && c <= 'Z',
			c >= '0' && c <= '9',
			c == '-' || c == '_' || c == '.':
			out = append(out, c)
		}
	}
	if len(out) == 0 {
		return "default"
	}
	return string(out)
}

// readCredentials is the shared decoder used by every Load* path.
func readCredentials(path string) (*Credentials, error) {
	data, err := readFile(path)
	if err != nil {
		return nil, err
	}
	var creds Credentials
	if err := json.Unmarshal(data, &creds); err != nil {
		return nil, fmt.Errorf("parse %s: %w", path, err)
	}
	return &creds, nil
}
