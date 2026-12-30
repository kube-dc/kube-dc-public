package config

import (
	"os"
	"strconv"
	"strings"
	"testing"
	"time"
)

// A state whose revision differs from the record's only in a form a lenient
// decoder accepts (an inserted newline, other trailing bits) is not a state:
// it counts as unresolved, never as a stale state for another revision.
func TestNonCanonicalStateRevisionIsUnresolved(t *testing.T) {
	m := newTestManager(t)
	creds := sampleCreds("https://kube-api.example.test:6443", "acme")
	snap, err := m.SaveGuarded(creds, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	const alphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-_"
	rest := strings.TrimPrefix(snap.Revision, "r1.")
	last := strings.IndexByte(alphabet, rest[len(rest)-1])
	trailing := rest[:len(rest)-1] + string(alphabet[last^1]) // the lowest bit is a trailing bit
	for _, rev := range []string{"r1." + rest[:10] + "\n" + rest[10:], "r1." + trailing} {
		if validRevision(rev) {
			t.Errorf("%q passed as a revision", rev)
		}
		content := `{"generation":"","revision":` + strconv.Quote(rev) + `,"state":"ended","since":"2026-11-28T00:00:00Z"}`
		if err := os.WriteFile(statePath(snap.Path), []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
		st, err := m.SessionStateFor(snap)
		if err != nil || st == nil || st.State != StatePending {
			t.Errorf("%q: got %+v, %v; want unresolved", rev, st, err)
		}
	}
	if !validRevision(snap.Revision) {
		t.Fatal("the record's own revision is not valid")
	}
}

// A logout of every realm of a server removes each one it can lock and
// reports the busy one, which it keeps.
func TestDeleteGoesOnPastABusyRealm(t *testing.T) {
	m := newTestManager(t)
	server := "https://kube-api.example.test:6443"
	for _, realm := range []string{"a", "b", "c"} {
		creds := sampleCreds(server, realm)
		creds.Generation = NewGeneration()
		if err := m.Save(creds); err != nil {
			t.Fatal(err)
		}
		share(t, m, creds) // only a shared one is kept while busy
	}
	release, err := m.Lock(sampleCreds(server, "b"))
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	m.LockWait = 50 * time.Millisecond
	if err := m.Delete(server); err == nil {
		t.Fatal("Delete reported success with a busy realm")
	}
	for realm, want := range map[string]bool{"a": false, "b": true, "c": false} {
		if _, err := os.Stat(m.realmPath(server, realm)); (err == nil) != want {
			t.Errorf("realm %s present=%v, want %v", realm, err == nil, want)
		}
	}
}

// What makes a sign-in desktop-shared: the mark for its own login generation,
// and nothing else.
func TestSharedMark(t *testing.T) {
	m := newTestManager(t)
	creds := sampleCreds("https://kube-api.example.test:6443", "acme")
	creds.Generation = NewGeneration()
	if err := m.Save(creds); err != nil {
		t.Fatal(err)
	}
	if m.Shared(creds) {
		t.Fatal("a generation alone made the sign-in shared")
	}
	share(t, m, creds)
	other := *creds
	other.Realm = "other"
	if m.Shared(&other) {
		t.Fatal("another realm is shared")
	}
	refreshed := *creds
	refreshed.AccessToken = "renewed"
	if err := m.Save(&refreshed); err != nil {
		t.Fatal(err)
	}
	if !m.Shared(&refreshed) {
		t.Fatal("a refresh ended the sharing")
	}
	// An older kube-dc rewrites the record without the generation.
	old := *creds
	old.Generation = ""
	if m.Shared(&old) {
		t.Fatal("a record without a generation is shared")
	}
	// A mark that cannot be read counts.
	mark := sharedPath(m.savePath(creds))
	if err := os.WriteFile(mark, []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	if !m.Shared(creds) {
		t.Fatal("a damaged mark was ignored")
	}
	// A new login starts unshared, and a logout leaves no mark.
	next := *creds
	next.Generation = NewGeneration()
	if err := m.Store(&next); err != nil {
		t.Fatal(err)
	}
	if m.Shared(&next) {
		t.Fatal("a new login is shared")
	}
	share(t, m, &next)
	if err := m.Delete(next.Server); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(mark); !os.IsNotExist(err) {
		t.Fatal("the mark outlived the logout")
	}
}
