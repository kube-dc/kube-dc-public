package ssh

// Windows SSH agent selection (DT2.06). The rules live here, free of
// Windows APIs, so they are tested on every platform; the pipe dialer,
// the owner check and the Pageant pipe name's CryptProtectMemory step are
// in auth_windows.go. Linux and macOS do not use this file: their auth
// flow is auth_other.go, unchanged.
//
// **Order on Windows.**
//
//  1. SSH_AUTH_SOCK, when set, names the only agent, as with OpenSSH: a
//     local named pipe (`\\.\pipe\…` or `//./pipe/…`) or an AF_UNIX
//     socket path. A pipe on another machine (`\\host\pipe\…`) is refused
//     without being opened.
//  2. Otherwise the OpenSSH for Windows agent, `\\.\pipe\openssh-ssh-agent`
//     (the "OpenSSH Authentication Agent" service, and any agent that
//     serves the same pipe), then Pageant's named pipe. The keys of both
//     are offered, OpenSSH's first: a running but empty agent service must
//     not hide the keys someone keeps in Pageant. OpenSSH comes first
//     because it is what `ssh` in a Windows terminal uses.
//  3. Then the IdentityFile and the standard ~/.ssh/id_* files.
//
// Every key goes into ONE publickey method. golang.org/x/crypto/ssh tries
// each auth method name once, so a second publickey method after a
// failed first one would never be offered to the server. Within the
// method, a key the server accepts but the agent then fails to sign with
// (a refused prompt, a timeout) ends key authentication; the later keys
// are not tried, as on Unix.

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"strings"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/agent"
)

const (
	// openSSHAgentPipe is the pipe the OpenSSH for Windows agent serves.
	openSSHAgentPipe = `\\.\pipe\openssh-ssh-agent`
	// localPipePrefix is the only pipe namespace an agent may be in.
	localPipePrefix = `\\.\pipe\`
	// cryptProtectMemoryBlockSize is CRYPTPROTECTMEMORY_BLOCK_SIZE.
	cryptProtectMemoryBlockSize = 16
)

// agentNetwork says how an agent candidate is reached.
type agentNetwork string

const (
	agentNetPipe agentNetwork = "pipe"
	agentNetUnix agentNetwork = "unix"
)

// agentCandidate is one agent to try. For Pageant the pipe name depends on
// the user and a per-boot Windows key, so the dialer computes it.
type agentCandidate struct {
	label   string
	network agentNetwork
	address string
	pageant bool
	// err is set when the candidate cannot be used at all (an unusable
	// SSH_AUTH_SOCK); it is reported and nothing is dialed.
	err error
}

// windowsAgentCandidates returns the agents to try, in order.
func windowsAgentCandidates(sshAuthSock string) []agentCandidate {
	if sshAuthSock != "" {
		network, address, err := classifyAgentAddress(sshAuthSock)
		return []agentCandidate{{
			label:   fmt.Sprintf("SSH_AUTH_SOCK (%s)", sshAuthSock),
			network: network,
			address: address,
			err:     err,
		}}
	}
	return []agentCandidate{
		{label: "OpenSSH agent (" + openSSHAgentPipe + ")", network: agentNetPipe, address: openSSHAgentPipe},
		{label: "Pageant", network: agentNetPipe, pageant: true},
	}
}

// classifyAgentAddress reads an SSH_AUTH_SOCK value on Windows. A value
// starting with two slashes of either kind is a UNC path and must be a
// local named pipe; anything else is an AF_UNIX socket path.
func classifyAgentAddress(sock string) (agentNetwork, string, error) {
	if !strings.HasPrefix(sock, `\\`) && !strings.HasPrefix(sock, `//`) &&
		!strings.HasPrefix(sock, `\/`) && !strings.HasPrefix(sock, `/\`) {
		return agentNetUnix, sock, nil
	}
	p := strings.ReplaceAll(sock, "/", `\`)
	if len(p) <= len(localPipePrefix) || !strings.EqualFold(p[:len(localPipePrefix)], localPipePrefix) {
		return "", "", fmt.Errorf("not a named pipe on this machine (only %s<name> is used)", localPipePrefix)
	}
	name := p[len(localPipePrefix):]
	// Win32 collapses "." and ".." in a \\.\ path before the open, so
	// \\.\pipe\..\C:\file would open a file, not a pipe. Refuse them.
	for _, seg := range strings.Split(name, `\`) {
		if seg == "" || seg == "." || seg == ".." {
			return "", "", fmt.Errorf("not a named pipe on this machine (the name has an empty, \".\" or \"..\" part)")
		}
	}
	return agentNetPipe, localPipePrefix + name, nil
}

// pageantObfuscationInput is the buffer PuTTY passes to
// CryptProtectMemory: the string with its NUL, zero-padded to the block
// size.
func pageantObfuscationInput(s string) []byte {
	n := len(s) + 1
	n = (n + cryptProtectMemoryBlockSize - 1) / cryptProtectMemoryBlockSize * cryptProtectMemoryBlockSize
	buf := make([]byte, n)
	copy(buf, s)
	return buf
}

// pageantPipeName builds Pageant's pipe name as PuTTY does
// (windows/utils/agent_named_pipe_name.c and capi_obfuscate_string):
// `\\.\pipe\pageant.<user>.<hex SHA-256 of uint32 length || protected>`,
// where protected is pageantObfuscationInput("Pageant") after
// CryptProtectMemory with CRYPTPROTECTMEMORY_CROSS_PROCESS.
func pageantPipeName(user string, protected []byte) string {
	h := sha256.New()
	var l [4]byte
	binary.BigEndian.PutUint32(l[:], uint32(len(protected)))
	h.Write(l[:])
	h.Write(protected)
	return localPipePrefix + "pageant." + user + "." + hex.EncodeToString(h.Sum(nil))
}

// pageantUserPart is the user part of the pipe name: PuTTY's
// get_username takes the user principal name up to its '@' and falls
// back to the account name when there is no principal name.
func pageantUserPart(principal, account string) string {
	if principal != "" {
		if i := strings.IndexByte(principal, '@'); i >= 0 {
			return principal[:i]
		}
		return principal
	}
	return account
}

// agentDialer opens one agent. The returned connection stays open while
// its signers are in use.
type agentDialer func(agentCandidate) (io.ReadWriteCloser, error)

// collectWindowsSigners lists the keys of every candidate agent, then
// appends the identity-file signers, dropping repeats of the same public
// key (the first one wins). notes say what each agent gave, for the
// error and for diagnostics.
func collectWindowsSigners(candidates []agentCandidate, dial agentDialer, files []ssh.Signer) ([]ssh.Signer, []string) {
	var signers []ssh.Signer
	var notes []string
	for _, c := range candidates {
		if c.err != nil {
			notes = append(notes, c.label+": "+c.err.Error())
			continue
		}
		conn, err := dial(c)
		if err != nil {
			notes = append(notes, c.label+": "+err.Error())
			continue
		}
		// readWriterOnly hides Close: given an io.ReadWriteCloser,
		// x/crypto's agent client (v0.58) starts a reader goroutine that
		// keeps a read pending for the connection's whole life. That read
		// outlives any per-call deadline and keeps the connection
		// reachable, so it would never be closed. Without Close the client
		// makes one request and reads its answer at a time.
		got, err := agent.NewClient(readWriterOnly{conn}).Signers()
		if l, ok := conn.(interface{ keysListed() }); ok {
			l.keysListed()
		}
		if err != nil {
			_ = conn.Close()
			notes = append(notes, c.label+": list keys: "+err.Error())
			continue
		}
		if len(got) == 0 {
			_ = conn.Close()
			notes = append(notes, c.label+": no keys")
			continue
		}
		notes = append(notes, fmt.Sprintf("%s: %d key(s)", c.label, len(got)))
		signers = append(signers, got...)
	}
	signers = append(signers, files...)
	return dedupeSigners(signers), notes
}

// readWriterOnly exposes only Read and Write of an agent connection.
type readWriterOnly struct{ rw io.ReadWriter }

func (r readWriterOnly) Read(p []byte) (int, error)  { return r.rw.Read(p) }
func (r readWriterOnly) Write(p []byte) (int, error) { return r.rw.Write(p) }

// dedupeSigners keeps the first signer for each public key.
func dedupeSigners(in []ssh.Signer) []ssh.Signer {
	var out []ssh.Signer
	var seen [][]byte
	for _, s := range in {
		blob := s.PublicKey().Marshal()
		dup := false
		for _, b := range seen {
			if bytes.Equal(b, blob) {
				dup = true
				break
			}
		}
		if !dup {
			seen = append(seen, blob)
			out = append(out, s)
		}
	}
	return out
}

// errNoWindowsAuth is wrapped by the error loadAuthMethods returns on
// Windows when no agent key and no identity file was found.
var errNoWindowsAuth = errors.New("ssh: no auth methods available")

// noWindowsAuthError explains what was tried and how to fix it. With
// SSH_AUTH_SOCK set, the OpenSSH agent and Pageant were not looked for.
func noWindowsAuthError(notes []string, sockSet bool) error {
	tried := "none"
	if len(notes) > 0 {
		tried = strings.Join(notes, "; ")
	}
	fix := "Start the \"OpenSSH Authentication Agent\" service and add a key with ssh-add, run Pageant with a key loaded, set SSH_AUTH_SOCK, configure IdentityFile, or install a standard ~/.ssh/id_* key"
	if sockSet {
		fix = "Fix or unset SSH_AUTH_SOCK (when it is set, the OpenSSH agent and Pageant are not used), configure IdentityFile, or install a standard ~/.ssh/id_* key"
	}
	return fmt.Errorf("%w: no SSH agent key and no identity file.\n\tAgents: %s.\n\t%s", errNoWindowsAuth, tried, fix)
}
