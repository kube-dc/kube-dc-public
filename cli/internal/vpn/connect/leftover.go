package connect

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"

	"github.com/shalb/kube-dc/cli/internal/atomicfile"
	"github.com/shalb/kube-dc/cli/internal/config"
)

// Leftover remembers the devices of this cloud and Organization that are not
// known to be revoked, so that a later connection can revoke what a crash or
// a network failure left behind. It holds no secret.
type Leftover interface {
	Read() []string
	Add(id string)
	Remove(id string)
}

// Folder is where one person's connection keeps its lock and its Leftover:
// one connection per person at a time.
type Folder struct {
	path                 string
	server, organization string
	lock                 *os.File
	alive                *os.File // see Running
	// ids is what the file has, also when it cannot be written.
	ids []string
}

type leftDevices struct {
	Server       string   `json:"server"`
	Organization string   `json:"organization"`
	Devices      []string `json:"devices"`
}

// OpenFolder takes the lock. It fails with CodeAlready while another
// connection of this person has it.
func OpenFolder(path, server, organization string) (*Folder, error) {
	if err := os.MkdirAll(path, 0o700); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(filepath.Join(path, "lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	locked, err := config.TryLock(f)
	if err != nil || !locked {
		_ = f.Close()
		if err == nil {
			err = failure(CodeAlready, "You are already connected to a VPN of Kube-DC. Disconnect it first.")
		}
		return nil, err
	}
	// Of a connection that is no more.
	_ = atomicfile.Remove(runningFile(path))
	out := &Folder{path: path, server: server, organization: organization, lock: f}
	var left leftDevices
	if b, err := atomicfile.ReadFile(out.file()); err == nil && json.Unmarshal(b, &left) == nil && left.Server == server && left.Organization == organization {
		out.ids = left.Devices
	}
	return out, nil
}

func (f *Folder) Close() error {
	_ = atomicfile.Remove(runningFile(f.path))
	if f.alive != nil {
		_ = f.alive.Close()
	}
	return f.lock.Close()
}

// maxLeft is far above any limit of devices per person.
const maxLeft = 32

// file is one per cloud and Organization: a connection to another one must
// not forget what is left here.
func (f *Folder) file() string {
	sum := sha256.Sum256([]byte(f.server + "\n" + f.organization))
	return filepath.Join(f.path, "devices-"+hex.EncodeToString(sum[:8])+".json")
}

func (f *Folder) Read() []string { return slices.Clone(f.ids) }

func (f *Folder) Add(id string) {
	if slices.Contains(f.ids, id) {
		return
	}
	f.ids = append(f.ids, id)
	f.ids = f.ids[max(0, len(f.ids)-maxLeft):]
	f.write()
}

func (f *Folder) Remove(id string) {
	f.ids = slices.DeleteFunc(f.ids, func(have string) bool { return have == id })
	f.write()
}

// write does its best: without it a crash leaves a device that ends by
// itself later.
func (f *Folder) write() {
	if len(f.ids) == 0 {
		_ = atomicfile.Remove(f.file())
		return
	}
	b, err := json.Marshal(leftDevices{Server: f.server, Organization: f.organization, Devices: f.ids})
	if err != nil {
		return
	}
	replaceFile(f.file(), b)
}

// replaceFile writes a file whole or not at all. Only one connection writes
// here: it has the lock.
func replaceFile(path string, b []byte) {
	_ = atomicfile.Write(path, b, 0o600)
}
