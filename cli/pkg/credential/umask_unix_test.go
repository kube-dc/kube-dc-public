//go:build !windows

package credential

import "syscall"

// The credential store refuses folders that another account could write to
// (DT1.32), and t.TempDir creates its folders with the process umask. This
// host's tests can run with a umask of 002, which makes them group-writable;
// run them with the common 022 instead, also in helper processes.
func init() { syscall.Umask(0o022) }
