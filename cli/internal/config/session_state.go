package config

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/shalb/kube-dc/cli/internal/atomicfile"
)

// Snapshot is one stored sign-in as read from (or written to) its file, with
// the revision of exactly those bytes.
type Snapshot struct {
	Creds *Credentials
	// Path is the credential file the snapshot came from. Lock and the
	// session state are keyed by it.
	Path string
	// Revision is an opaque value of the file's exact contents: it changes
	// whenever the stored record changes (every save sets UpdatedAt) and is
	// the same for two reads of an unchanged file. It is a truncated SHA-256
	// of the contents, so it cannot be turned back into a token.
	Revision string
}

func revisionOf(data []byte) string {
	sum := sha256.Sum256(data)
	return "r1." + base64.RawURLEncoding.EncodeToString(sum[:16])
}

// NewGeneration returns a fresh login generation (Credentials.Generation).
func NewGeneration() string {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		panic(fmt.Sprintf("crypto/rand: %v", err)) // never fails on supported systems
	}
	return "g1." + base64.RawURLEncoding.EncodeToString(b)
}

// RealmSnapshot reads the realm-scoped sign-in of (server, realm), and only
// that file: never the legacy single file of the server, whatever realm it
// names. A missing file is an error matching os.ErrNotExist.
func (m *CredentialsManager) RealmSnapshot(server, realm string) (*Snapshot, error) {
	if realm == "" {
		return nil, fmt.Errorf("a realm is required: %w", os.ErrNotExist)
	}
	if err := m.check(); err != nil {
		return nil, err
	}
	return readSnapshot(m.realmPath(server, realm))
}

// LegacyRealm reports whether the server has a sign-in in the legacy single
// file, and the realm stored inside it ("" for none).
func (m *CredentialsManager) LegacyRealm(server string) (realm string, ok bool) {
	c, err := readCredentials(m.legacyPath(server))
	if err != nil {
		return "", !os.IsNotExist(err)
	}
	return c.Realm, true
}

// SnapshotForRealm is LoadForRealm, returning the snapshot of the file it
// used.
func (m *CredentialsManager) SnapshotForRealm(server, realm string) (*Snapshot, error) {
	if err := m.check(); err != nil {
		return nil, err
	}
	if realm == "" {
		return m.snapshotLegacyLookup(server)
	}
	if s, err := readSnapshot(m.realmPath(server, realm)); err == nil {
		return s, nil
	} else if !os.IsNotExist(err) {
		return nil, err
	}
	// Fallback to the legacy file ONLY if its embedded realm matches —
	// otherwise we'd hand a tenant token to an admin context.
	if s, err := readSnapshot(m.legacyPath(server)); err == nil && s.Creds.Realm == realm {
		return s, nil
	}
	return nil, fmt.Errorf("no credentials found for %s realm=%s", server, realm)
}

func (m *CredentialsManager) snapshotLegacyLookup(server string) (*Snapshot, error) {
	if s, err := readSnapshot(m.legacyPath(server)); err == nil {
		return s, nil
	} else if !os.IsNotExist(err) {
		return nil, err
	}
	matches, err := m.realmMatches(server)
	if err != nil {
		return nil, err
	}
	switch len(matches) {
	case 0:
		return nil, fmt.Errorf("no credentials found for %s", server)
	case 1:
		// Exactly one identity is cached for this server, so there is nothing to
		// confuse it with. Refusing here would break every kubeconfig context
		// written before contexts carried --realm: those users would find each
		// kubectl call failing after a CLI upgrade until they logged in again,
		// which is a worse outcome than using the one credential that exists.
		return readSnapshot(matches[0])
	default:
		// Two or more identities (e.g. an Organization login and a
		// platform-admin login against the same cluster). Guessing would run
		// kubectl as the wrong one, so require the caller to say which.
		return nil, fmt.Errorf("credentials for %s exist for %d realms but this context names none; run kube-dc login again to pin this context to an identity", server, len(matches))
	}
}

func readSnapshot(path string) (*Snapshot, error) {
	c, data, err := readCredentialsData(path)
	if err != nil {
		return nil, err
	}
	return &Snapshot{Creds: c, Path: path, Revision: revisionOf(data)}, nil
}

// Session states recorded beside a sign-in (SessionState.State).
const (
	// StatePending: a token request for this exact snapshot was about to be
	// sent while its access token was still unexpired, and its outcome was
	// not recorded. Until a renewal settles it, the snapshot's access token
	// is in doubt: the provider may have ended or rotated the grant.
	StatePending = "pending"
	// StateEnded: the provider refused this snapshot's refresh token
	// (invalid_grant). The snapshot's access token is not to be used again.
	StateEnded = "ended"
)

// SessionState is the non-secret state kept beside one sign-in, in
// "<record>.state". It applies only to the revisions it names: a newer
// revision of the record (a refresh or a login that committed) makes it moot.
// A renewal about to publish a new revision names both the one it started
// from and the one it is writing (Also), so that whichever is on disk after a
// failure stays in doubt.
type SessionState struct {
	Generation string    `json:"generation"`
	Revision   string    `json:"revision"`
	Also       []string  `json:"also,omitempty"`
	State      string    `json:"state"`
	Since      time.Time `json:"since"`
}

func (st *SessionState) covers(revision string) bool {
	if st.Revision == revision {
		return true
	}
	for _, r := range st.Also {
		if r == revision {
			return true
		}
	}
	return false
}

func statePath(credPath string) string {
	return strings.TrimSuffix(credPath, ".json") + ".state"
}

// SessionStateFor returns the recorded state of snapshot s, or nil when none
// is recorded for exactly this revision.
func (m *CredentialsManager) SessionStateFor(s *Snapshot) (*SessionState, error) {
	if err := m.check(); err != nil {
		return nil, err
	}
	path := statePath(s.Path)
	data, err := readFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	st, ok := decodeSessionState(data)
	if !ok {
		// A state file that cannot be read, or that is not a state (null,
		// {}, an unknown state), cannot clear a snapshot either: it counts
		// as unresolved for whatever revision is current.
		return &SessionState{Revision: s.Revision, Generation: s.Creds.Generation, State: StatePending}, nil
	}
	if !st.covers(s.Revision) {
		return nil, nil
	}
	return st, nil
}

// decodeSessionState reads a state file strictly: one JSON object, each
// member at most once, of its type and never null; a non-empty revision, every
// entry of "also" a non-empty string, and a known state. Anything else is not
// a state.
func decodeSessionState(data []byte) (*SessionState, bool) {
	dec := json.NewDecoder(bytes.NewReader(data))
	if tok, err := dec.Token(); err != nil || tok != json.Delim('{') {
		return nil, false
	}
	var st SessionState
	seen := map[string]bool{}
	for dec.More() {
		tok, err := dec.Token()
		if err != nil {
			return nil, false
		}
		key, ok := tok.(string)
		if !ok || seen[key] {
			return nil, false
		}
		seen[key] = true
		var raw json.RawMessage
		if err := dec.Decode(&raw); err != nil || string(bytes.TrimSpace(raw)) == "null" {
			return nil, false
		}
		switch key {
		case "generation":
			err = json.Unmarshal(raw, &st.Generation)
		case "revision":
			err = json.Unmarshal(raw, &st.Revision)
		case "state":
			err = json.Unmarshal(raw, &st.State)
		case "since":
			err = json.Unmarshal(raw, &st.Since)
		case "also":
			var also []json.RawMessage
			if err = json.Unmarshal(raw, &also); err == nil {
				for _, a := range also {
					var r string
					if string(bytes.TrimSpace(a)) == "null" || json.Unmarshal(a, &r) != nil || r == "" {
						return nil, false
					}
					st.Also = append(st.Also, r)
				}
			}
		default:
			return nil, false
		}
		if err != nil {
			return nil, false
		}
	}
	if tok, err := dec.Token(); err != nil || tok != json.Delim('}') {
		return nil, false
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil, false
	}
	// Every member is required ("generation" may be empty, for a record
	// without one), and every revision has the form revisionOf writes.
	for _, k := range []string{"generation", "revision", "state", "since"} {
		if !seen[k] {
			return nil, false
		}
	}
	if !validRevision(st.Revision) || st.Since.IsZero() || (st.State != StatePending && st.State != StateEnded) {
		return nil, false
	}
	for _, r := range st.Also {
		if !validRevision(r) {
			return nil, false
		}
	}
	return &st, true
}

// validRevision reports whether r has the form revisionOf writes.
func validRevision(r string) bool {
	rest, ok := strings.CutPrefix(r, "r1.")
	if !ok {
		return false
	}
	// Strict decoding refuses trailing bits; the re-encoding must also be
	// the same text (the decoder skips CR and LF).
	b, err := base64.RawURLEncoding.Strict().DecodeString(rest)
	return err == nil && len(b) == 16 && base64.RawURLEncoding.EncodeToString(b) == rest
}

// RecordSessionState durably records state for snapshot s. The caller holds
// the lock of s's file.
func (m *CredentialsManager) RecordSessionState(s *Snapshot, state string, also ...string) error {
	if err := m.check(); err != nil {
		return err
	}
	data, err := json.Marshal(SessionState{
		Generation: s.Creds.Generation,
		Revision:   s.Revision,
		Also:       also,
		State:      state,
		Since:      time.Now().UTC(),
	})
	if err != nil {
		return err
	}
	return writeFileAtomic(statePath(s.Path), data)
}

// ClearSessionState removes the state recorded beside the file of s, once a
// renewal of s settled it. The caller holds the lock of s's file.
func (m *CredentialsManager) ClearSessionState(s *Snapshot) error {
	if err := m.check(); err != nil {
		return err
	}
	return atomicfile.Remove(statePath(s.Path))
}

// SaveGuarded saves creds and returns the snapshot it wrote. guard, when not
// nil, is called first with the revision about to be written, so the caller can
// record it as in doubt before it can appear on disk. A guard error stops the
// save. unchanged, when not nil, is called last, when only the replace of the
// stored file is left to do; its error stops the save too. See signout.go for
// why a renewal must look at the store at that point.
func (m *CredentialsManager) SaveGuarded(creds *Credentials, guard func(candidate string) error, unchanged func() error) (*Snapshot, error) {
	if err := m.check(); err != nil {
		return nil, err
	}
	creds.UpdatedAt = time.Now()
	if creds.CreatedAt.IsZero() {
		creds.CreatedAt = creds.UpdatedAt
	}
	data, err := json.MarshalIndent(creds, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("failed to marshal credentials: %w", err)
	}
	s := &Snapshot{Creds: creds, Path: m.savePath(creds), Revision: revisionOf(data)}
	if guard != nil {
		if err := guard(s.Revision); err != nil {
			return nil, err
		}
	}
	if err := atomicfile.WriteIf(s.Path, data, 0600, unchanged); err != nil {
		return nil, fmt.Errorf("failed to write credentials: %w", err)
	}
	return s, nil
}

// LockSnapshot takes the lock of the file s came from (see Lock), waiting no
// later than until when that is set.
func (m *CredentialsManager) LockSnapshot(s *Snapshot, until time.Time) (release func(), err error) {
	return m.lockPath(s.Path, until)
}

// ErrSnapshotChanging is returned when the record kept changing while its
// state was read.
var ErrSnapshotChanging = errors.New("the stored sign-in kept changing while it was read; try again")

// SnapshotAndState reads a snapshot with load and the state recorded for it,
// then reads the record again: the two are returned only when the record is
// still the same revision, so a state cleared by a renewal that committed in
// between is never paired with the snapshot it settled.
func (m *CredentialsManager) SnapshotAndState(load func() (*Snapshot, error)) (*Snapshot, *SessionState, error) {
	for attempt := 0; attempt < 5; attempt++ {
		s, err := load()
		if err != nil {
			return nil, nil, err
		}
		st, err := m.SessionStateFor(s)
		if err != nil {
			return nil, nil, err
		}
		again, err := load()
		if err != nil {
			return nil, nil, err
		}
		if again.Revision == s.Revision {
			return s, st, nil
		}
	}
	return nil, nil, ErrSnapshotChanging
}

// LockFile names the lock that Lock(creds) takes.
func (m *CredentialsManager) LockFile(creds *Credentials) string {
	return m.savePath(creds) + ".lock"
}
