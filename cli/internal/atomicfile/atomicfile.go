// Package atomicfile replaces files so that a reader, or a process that is
// killed half way, sees the previous file or the new one, never an empty or
// half-written one. The credential store (DT0.6) and the kubeconfig (DT1.09)
// both write through it.
package atomicfile

import (
	"io/fs"
	"os"
	"path/filepath"
)

// Step names a point in Write, for tests that stop a process there.
type Step string

const (
	// StepCreated: the temporary file exists and is still empty.
	StepCreated Step = "created"
	// StepWritten: the data is in the temporary file, not yet flushed.
	StepWritten Step = "written"
	// StepSynced: the temporary file is flushed, closed and has its mode; the
	// destination is still the previous file.
	StepSynced Step = "synced"
	// StepRenamed: the destination is the new file; its directory is not
	// flushed yet.
	StepRenamed Step = "renamed"
)

// AtStep, when set, is called at each Step with the destination path. Only
// tests set it, to stop a process at a known point of a write.
var AtStep func(path string, step Step)

func at(path string, step Step) {
	if AtStep != nil {
		AtStep(path, step)
	}
}

// Write replaces path with data, giving the file the permission bits perm.
//
// Writing in place (truncate, then write) cannot keep readers safe: kubectl
// starts one exec plugin per invocation, so a second process regularly reads a
// file while the first is saving it, and a process stopped between the
// truncate and the write leaves the file empty. Write puts the data in a
// temporary file in the same folder, flushes it, and renames it over path.
//
// On Windows the rename fails while another program has path open, as kubectl
// does for a moment on every run. Write retries it for 2 seconds (see retry).
// When it still fails, path is still the previous file, and the error is an
// *InUseError (matching ErrInUse) when another program is known to have it
// open, a *GaveUpError when that cannot be told, and the system's error,
// named by path, when the system refuses the replace.
func Write(path string, data []byte, perm fs.FileMode) error {
	return WriteIf(path, data, perm, nil)
}

// WriteIf is Write, and calls check when only the replace is left to do: the
// complete temporary file is in the folder and path is still the previous
// file. An error from check removes the temporary file, leaves path as it is
// and is returned unchanged.
func WriteIf(path string, data []byte, perm fs.FileMode, check func() error) error {
	return write(path, data, func(tmp *os.File) error { return tmp.Chmod(perm) }, check)
}

// Replace is Write for a file that exists: the new file keeps old's
// permission bits and, where the system allows it, its owner and group. old is
// the result of os.Stat on path.
func Replace(path string, data []byte, old fs.FileInfo) error {
	return ReplaceIf(path, data, old, nil)
}

// ReplaceIf is Replace with the check of WriteIf.
func ReplaceIf(path string, data []byte, old fs.FileInfo, check func() error) error {
	return write(path, data, func(tmp *os.File) error {
		if err := tmp.Chmod(old.Mode().Perm()); err != nil {
			return err
		}
		keepOwner(tmp, old)
		return nil
	}, check)
}

// write is WriteIf and ReplaceIf. prepare runs on the flushed temporary file
// before it is published, and check, when not nil, once that file is closed.
func write(path string, data []byte, prepare func(*os.File) error, check func() error) error {
	// CreateTemp creates the file 0600, so nobody else can read it while it is
	// being written; prepare sets the final mode. A ".tmp" suffix keeps it out
	// of the credential store's "*.json" listings.
	tmp, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".*.tmp")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	at(path, StepCreated)
	_, err = tmp.Write(data)
	if err == nil {
		at(path, StepWritten)
		// Flush before publishing: a rename that reaches the disk ahead of its
		// data would leave an empty file after a crash.
		err = tmp.Sync()
	}
	if err == nil {
		err = prepare(tmp)
	}
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		at(path, StepSynced)
		if check != nil {
			err = check()
		}
	}
	if err == nil {
		err = replaceFile(tmpPath, path)
	}
	if err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	at(path, StepRenamed)
	// The rename is durable only once the directory is: without this a power
	// loss could bring back the previous file, for credentials one whose
	// refresh token a rotating identity provider has already retired.
	return syncDir(filepath.Dir(path))
}

// ReadFile reads path. On Windows it retries for up to 2 seconds while another
// process is replacing the file, as Write does there. A read that still meets
// a sharing violation then returns an *InUseError; one that still meets
// ERROR_ACCESS_DENIED returns the system's error as it is.
func ReadFile(path string) ([]byte, error) {
	return readFile(path)
}

// Remove deletes path and flushes its folder, so that the removal survives
// a power loss once Remove returns. A missing path is not an error.
func Remove(path string) error {
	if err := os.Remove(path); err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	return syncDir(filepath.Dir(path))
}
