//go:build !windows

package forward

import "syscall"

var portTaken error = syscall.EADDRINUSE
