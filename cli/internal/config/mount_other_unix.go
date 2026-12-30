//go:build !windows && !linux

package config

import (
	"fmt"
	"os"
	"syscall"
)

// mountIDAt identifies the filesystem path is on, by its device number.
// These systems have no mounts of a single file.
func mountIDAt(path string) (uint64, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return 0, err
	}
	return deviceOf(info)
}

func mountIDOf(f *os.File) (uint64, error) {
	info, err := f.Stat()
	if err != nil {
		return 0, err
	}
	return deviceOf(info)
}

func deviceOf(info os.FileInfo) (uint64, error) {
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return 0, fmt.Errorf("cannot identify its filesystem")
	}
	return uint64(st.Dev), nil
}
