//go:build !windows

package ssh

import (
	"fmt"
	"net"
	"os"
	"time"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/agent"
)

// loadAuthMethods is the Linux and macOS auth flow, unchanged by DT2.06
// (moved here from client.go). Windows has its own in auth_windows.go.
func loadAuthMethods(identityFile string) ([]ssh.AuthMethod, error) {
	var methods []ssh.AuthMethod

	// 1. ssh-agent — per B-004 this is the preferred path. A short
	// Timeout protects against a hung agent socket.
	if sock := os.Getenv("SSH_AUTH_SOCK"); sock != "" {
		d := &net.Dialer{Timeout: 2 * time.Second}
		conn, err := d.Dial("unix", sock)
		if err == nil {
			ag := agent.NewClient(conn)
			methods = append(methods, ssh.PublicKeysCallback(ag.Signers))
		}
	}

	// 2. IdentityFile from ssh_config, or OpenSSH's standard identity-file
	// defaults when the target is an explicit user@host/IP without a Host
	// block. We never accept key bytes or a --ssh-key flag from callers.
	for _, candidate := range identityFileCandidates(identityFile) {
		body, err := os.ReadFile(candidate)
		if err == nil {
			signer, err := ssh.ParsePrivateKey(body)
			if err == nil {
				methods = append(methods, ssh.PublicKeys(signer))
			}
		}
	}

	if len(methods) == 0 {
		return nil, fmt.Errorf("ssh: no auth methods available (set SSH_AUTH_SOCK, configure IdentityFile, or install a standard ~/.ssh/id_* key)")
	}
	return methods, nil
}
