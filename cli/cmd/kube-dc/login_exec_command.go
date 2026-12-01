package main

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"unicode/utf8"
)

// `kube-dc login --exec-command <path>` writes <path> as the kubectl credential
// plugin's command in every context the login writes, instead of `kube-dc`,
// which kubectl finds through PATH.
//
// It is for a program that keeps its own copy of this binary somewhere that is
// not on PATH and wants kubectl in an ordinary terminal to run that copy: Kube-DC
// Desktop copies its bundled kube-dc to a fixed place in its data folder and
// logs in with that place. Without the flag nothing changes. A later login
// without it writes `kube-dc` again for the contexts it writes.
//
// The value must be an absolute path, in the form of the system the CLI runs
// on, to an existing regular file (executable, outside Windows), in valid UTF-8
// without control characters. It is checked before the login sends anything,
// so a wrong value fails before the browser opens.

// resolveExecCommand checks the value of --exec-command and returns the path to
// write, cleaned, or "" for the default.
func resolveExecCommand(value string) (string, error) {
	if value == "" {
		return "", nil
	}
	if err := checkExecCommandForm(runtime.GOOS, value); err != nil {
		return "", err
	}
	path := filepath.Clean(value)
	info, err := os.Stat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return "", fmt.Errorf("--exec-command: %s does not exist", path)
	}
	if err != nil {
		return "", fmt.Errorf("--exec-command: %w", err)
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("--exec-command: %s is not a file", path)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm()&0o111 == 0 {
		return "", fmt.Errorf("--exec-command: %s is not executable", path)
	}
	return path, nil
}

// checkExecCommandForm refuses a value that is not an absolute path on goos, is
// not valid UTF-8 (YAML would write it as binary and kubectl would read back
// another path), or holds a control character. It is a function of goos, not
// of the running system, so the tests cover the Linux, macOS and Windows forms
// on any host.
func checkExecCommandForm(goos, value string) error {
	if !utf8.ValidString(value) {
		return fmt.Errorf("--exec-command must be valid UTF-8")
	}
	for _, r := range value {
		if r < 0x20 || r == 0x7f {
			return fmt.Errorf("--exec-command must not contain control characters")
		}
	}
	if !isAbsoluteOn(goos, value) {
		return fmt.Errorf("--exec-command must be an absolute path, got %q", value)
	}
	return nil
}

// isAbsoluteOn decides what an absolute path is on goos. Outside Windows it is
// filepath.IsAbs's rule: a leading "/". On Windows it is stricter than
// filepath.IsAbs, which also accepts "1:\x", "\\server" without a share and
// NT object paths ("\??\C:\x"): here a drive letter must be A to Z and a UNC
// or device path must name a server and a share (\\server\share\x,
// \\?\C:\x). "\x" (rooted on the current drive) and "C:x" (relative to the
// drive's current folder) are refused by both. Every path accepted here is
// absolute for filepath.IsAbs too.
func isAbsoluteOn(goos, p string) bool {
	if goos != "windows" {
		return strings.HasPrefix(p, "/")
	}
	slash := func(c byte) bool { return c == '\\' || c == '/' }
	if len(p) >= 3 && p[1] == ':' && slash(p[2]) {
		c := p[0] | 0x20
		return c >= 'a' && c <= 'z'
	}
	if len(p) < 2 || !slash(p[0]) || !slash(p[1]) {
		return false
	}
	rest := p[2:]
	server := strings.IndexAny(rest, `\/`)
	if server <= 0 {
		return false
	}
	share := rest[server+1:]
	if end := strings.IndexAny(share, `\/`); end >= 0 {
		share = share[:end]
	}
	return share != ""
}
