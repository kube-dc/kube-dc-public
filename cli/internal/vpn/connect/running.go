package connect

import (
	"encoding/json"
	"errors"
	"net/netip"
	"os"
	"path/filepath"
	"time"

	"github.com/shalb/kube-dc/cli/internal/atomicfile"
	"github.com/shalb/kube-dc/cli/internal/config"
)

// Running is what the connection of this person says about itself to
// kube-dc vpn check. It is a file that counts only while the connection holds
// the lock of a second file, "alive". The lock that keeps connections apart
// is not touched for a look. It has no key and no token.
type Running struct {
	Server string `json:"server"`
	Status Status `json:"status"`
	Setup  Setup  `json:"setup"`
}

// Setup is what the connection asked the VPN service for.
type Setup struct {
	Gateway netip.Addr     `json:"gateway"`
	Routes  []netip.Prefix `json:"routes,omitempty"`
	Zones   []string       `json:"zones,omitempty"`
}

func runningFile(path string) string { return filepath.Join(path, "running.json") }

func aliveFile(path string) string { return filepath.Join(path, "alive") }

// live takes the lock that says so. A look can have it for a moment, and
// then the next Note takes it.
func (f *Folder) live() {
	if f.alive != nil {
		return
	}
	a, err := os.OpenFile(aliveFile(f.path), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return
	}
	if locked, err := config.TryLock(a); !locked || err != nil {
		_ = a.Close()
		return
	}
	f.alive = a
}

// Note keeps the state of the connection that has this Folder.
func (f *Folder) Note(s Status, setup Setup) {
	f.live()
	if b, err := json.Marshal(Running{Server: f.server, Status: s, Setup: setup}); err == nil {
		replaceFile(runningFile(f.path), b)
	}
}

// FindRunning is this person's running connection, or nil.
func FindRunning(path string) (*Running, error) {
	f, err := os.OpenFile(aliveFile(path), os.O_RDWR, 0)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	// Another look has the lock for a moment only.
	for range 4 {
		if free, err := config.TryLock(f); free || err != nil {
			return nil, err
		}
		time.Sleep(25 * time.Millisecond)
	}
	b, err := atomicfile.ReadFile(runningFile(path))
	if errors.Is(err, os.ErrNotExist) {
		// It is just ending.
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var r Running
	if err := json.Unmarshal(b, &r); err != nil {
		return nil, err
	}
	return &r, nil
}
