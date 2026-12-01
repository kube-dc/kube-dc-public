//go:build !windows

package main

import "os"

func newVMSSHCredentialDir() (string, error) {
	return os.MkdirTemp("", "kube-dc-vm-ssh-")
}
