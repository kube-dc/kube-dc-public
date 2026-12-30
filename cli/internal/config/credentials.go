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
	// Generation identifies one login: each successful login sets a new
	// one, and a refresh keeps it. An older kube-dc does not know the field
	// and drops it when it rewrites the file, so a record without one is
	// treated as replaced by anything that tracks a generation
	// (kube-dc session).
	Generation string    `json:"generation,omitempty"`
	CreatedAt  time.Time `json:"created_at"`
	UpdatedAt  time.Time `json:"updated_at"`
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
	// strict makes every operation verify the store first (see Strict).
	strict bool
}

// NewCredentialsManager creates a new credentials manager
func NewCredentialsManager() (*CredentialsManager, error) {
	homeDir, err := os.UserHomeDir()
	if err != nil {
		return nil, fmt.Errorf("failed to get home directory: %w", err)
	}

	baseDir := filepath.Join(homeDir, ".kube-dc", "credentials")
	if err := makeStore(baseDir); err != nil {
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
	return m.LoadForRealm(server, "")
}

// LoadForRealm loads credentials for a specific (server, realm) pair.
// This is what the exec plugin uses when the kubeconfig context's exec
// args include `--realm <name>`. When realm == "" the call is
// equivalent to Load (legacy fallback first).
func (m *CredentialsManager) LoadForRealm(server, realm string) (*Credentials, error) {
	s, err := m.SnapshotForRealm(server, realm)
	if err != nil {
		return nil, err
	}
	return s.Creds, nil
}

// Save saves credentials for a (server, realm) pair. Older callers that
// don't set creds.Realm continue to write the legacy filename so an
// existing operator's tenant kubeconfig keeps working through the
// upgrade.
func (m *CredentialsManager) Save(creds *Credentials) error {
	_, err := m.SaveGuarded(creds, nil, nil)
	return err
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
// before the login does. See MayProceedUnlocked for a lock it cannot take.
func (m *CredentialsManager) Store(creds *Credentials) error {
	release, err := m.Lock(creds)
	if err == nil {
		defer release()
	} else if !m.MayProceedUnlocked(creds) {
		return err
	}
	return m.SaveLogin(creds, err == nil)
}

// SaveLogin saves a new login. The record it replaces may have been
// desktop-shared; the new one is not (see Shared). The credential folder is
// restricted to the account where the system allows it; a filesystem that
// cannot do that does not stop a login. locked says whether the caller holds
// the lock of the file Save writes; without it, MayProceedUnlocked allowed the
// login to go on.
func (m *CredentialsManager) SaveLogin(creds *Credentials, locked bool) error {
	restrictStore(m.baseDir)
	if err := m.Save(creds); err != nil {
		return err
	}
	if locked {
		_ = removeSidecars(m.savePath(creds))
	}
	return nil
}

// MayProceedUnlocked reports whether a login may replace, or a logout remove,
// the stored record of creds without its lock (busy after the wait, or not
// available on this filesystem). They always could, and SaveRefreshed's check
// protects them. Not so for a desktop-shared record: a renewal that holds its
// lock could store it again over the login or the logout, so nothing is
// changed then.
func (m *CredentialsManager) MayProceedUnlocked(creds *Credentials) bool {
	return !m.sharedAt(m.savePath(creds))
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
// The lock makes this exact for every process that holds it. For the ones that
// could not take it (a logout that gave up waiting for a stalled refresh, a
// filesystem without locks), the store is looked at again when only the
// replace is left to do, which is what lets a logout win: see signout.go.
//
// guard, when not nil, is called before the new revision is written (see
// SaveGuarded).
func (m *CredentialsManager) SaveRefreshed(creds *Credentials, usedRefreshToken string, guard func(candidate string) error) (current *Credentials, saved bool, err error) {
	current, same, err := m.refreshBase(creds, usedRefreshToken)
	if err != nil || !same {
		return current, false, err
	}
	_, err = m.SaveGuarded(creds, guard, func() error {
		_, same, err := m.refreshBase(creds, usedRefreshToken)
		if err == nil && !same {
			err = errors.New("the stored sign-in changed")
		}
		return err
	})
	if err != nil {
		// A login or logout that came during the save wins, however the save
		// noticed it: the look above, or a logout that removed the temporary
		// file. (Stored but not flushed is still this refresh's own failure.)
		now, same, lookErr := m.refreshBase(creds, usedRefreshToken)
		if lookErr == nil && !same && (now == nil || now.AccessToken != creds.AccessToken) {
			return now, false, nil
		}
		return creds, false, err
	}
	return creds, true, nil
}

// refreshBase returns the stored credentials that a refresh of creds would
// replace (nil after a logout), and whether they still are the ones it started
// from. What LoadForRealm serves is compared: the file Save writes, or the
// legacy file that names the same realm. Only the absence of both is a logout;
// any other failure to read is an error, not a logout.
func (m *CredentialsManager) refreshBase(creds *Credentials, usedRefreshToken string) (stored *Credentials, same bool, err error) {
	stored, err = readCredentials(m.savePath(creds))
	if os.IsNotExist(err) && creds.Realm != "" {
		stored, err = readCredentials(m.legacyPath(creds.Server))
		if err == nil && stored.Realm != creds.Realm {
			return nil, false, nil
		}
	}
	if os.IsNotExist(err) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	return stored, stored.RefreshToken == usedRefreshToken, nil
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
		release, err := m.lockPath(dest, time.Time{})
		if errors.Is(err, ErrLockBusy) {
			// Something is still writing this credential. Its temporary file
			// is not known to be abandoned; leave it for the next logout.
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

// TryLock and CheckFilesystem are what the store asks of the filesystem: to
// take a lock without waiting, and whether it is known to restrict access and
// to lock (a strict manager's check). Tests replace them to stand in for a
// filesystem that does not.
var (
	TryLock         = tryLockFile
	CheckFilesystem = checkFilesystem
)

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
// obtain a credential because a lock is unavailable. A desktop-shared record
// is the exception: nothing renews or replaces one without its lock.
//
// The lock is not reentrant: a process that holds it and asks again waits for
// itself until lockWait runs out.
func (m *CredentialsManager) Lock(creds *Credentials) (release func(), err error) {
	return m.lockPath(m.savePath(creds), time.Time{})
}

// ErrLockBusy means another process held the credentials lock for longer than
// lockWait.
var ErrLockBusy = errors.New("credentials are locked by another process")

// lockPath takes the lock of the credential file at path, waiting no longer
// than LockWait from now and, when until is set, no later than that.
func (m *CredentialsManager) lockPath(path string, until time.Time) (release func(), err error) {
	wait := m.LockWait
	if wait <= 0 {
		wait = lockWait
	}
	deadline := time.Now().Add(wait)
	if !until.IsZero() && until.Before(deadline) {
		deadline = until
	}
	if err := m.check(); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(path+".lock", os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, fmt.Errorf("open credentials lock: %w", err)
	}
	if m.strict {
		if err := checkOpenLock(m.baseDir, f); err != nil {
			_ = f.Close()
			return nil, fmt.Errorf("check credentials lock: %w", err)
		}
	}
	for {
		locked, err := TryLock(f)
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

		c, err := readCredentials(filepath.Join(m.baseDir, entry.Name()))
		if err != nil {
			continue
		}
		creds = append(creds, c)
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
	c, _, err := readCredentialsData(path)
	return c, err
}

// readCredentialsData is readCredentials, and returns the bytes it decoded.
func readCredentialsData(path string) (*Credentials, []byte, error) {
	data, err := readFile(path)
	if err != nil {
		return nil, nil, err
	}
	var creds Credentials
	if err := json.Unmarshal(data, &creds); err != nil {
		// The decoder's error can quote the value it rejected, which in a
		// damaged file may be a token: name the file only.
		return nil, nil, fmt.Errorf("the stored sign-in %s is malformed", path)
	}
	return &creds, data, nil
}
