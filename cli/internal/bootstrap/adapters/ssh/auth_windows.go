//go:build windows

package ssh

// Windows auth flow (DT2.06): the agents of agent_select.go, reached over
// named pipes with github.com/Microsoft/go-winio (MIT, pure Go, no cgo),
// then the identity files.
//
// **Pipe security.** Named pipes share one namespace on a machine, and the
// first process to create a name serves it: any account could create
// `\\.\pipe\openssh-ssh-agent` before the agent service starts and collect
// signatures. So, as PuTTY does for Pageant, the pipe is opened and its
// owner read from the open handle (no second open by name in between). It
// is used when the owner is
//
//   - the current user (Pageant, or an agent the user runs), or
//   - LocalSystem, or
//   - the Administrators group, which is how the "ssh-agent" service's
//     pipe is owned: a LocalSystem service's objects get that owner by
//     default (seen on Windows 11 with OpenSSH 9.8p1). Only an elevated
//     administrator or SYSTEM can create a pipe with that owner. When the
//     service manager tells us the service's state, the pipe must also be
//     served by the running service's process; that keeps out a pipe an
//     elevated process created with its default owner. The service grants
//     that query to interactive and service logons only, not to a
//     standard user's network logon (an SSH session), so there the owner
//     alone decides.
//
// An administrator can still pass any owner check (SeRestorePrivilege sets
// any owner); the rule keeps out other non-administrator accounts. Every
// other owner is refused before anything is sent. The pipe is opened at
// SECURITY_IDENTIFICATION, so the agent can tell who is asking but cannot
// act as the caller. Only local pipes are opened (agent_select.go).

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"runtime"
	"sync/atomic"
	"time"
	"unsafe"

	"github.com/Microsoft/go-winio"
	"golang.org/x/crypto/ssh"
	"golang.org/x/sys/windows"
)

const cryptProtectMemoryCrossProcess = 0x1 // CRYPTPROTECTMEMORY_CROSS_PROCESS

var (
	// agentDialTimeout bounds opening an agent, as the Unix dial does.
	agentDialTimeout = 2 * time.Second
	// agentListTimeout bounds each read or write while the keys are
	// listed, before the SSH dial: nothing there asks the person anything.
	agentListTimeout = 10 * time.Second
	// agentIOTimeout bounds each read or write once the keys are listed: a
	// hung agent must not hold a handshake forever. It is long because
	// Pageant may ask for an encrypted key's passphrase when signing.
	agentIOTimeout = 2 * time.Minute

	modcrypt32             = windows.NewLazySystemDLL("crypt32.dll")
	procCryptProtectMemory = modcrypt32.NewProc("CryptProtectMemory")
	modadvapi32            = windows.NewLazySystemDLL("advapi32.dll")
	procGetUserNameW       = modadvapi32.NewProc("GetUserNameW")
)

func loadAuthMethods(identityFile string) ([]ssh.AuthMethod, error) {
	signers, notes := windowsSigners(identityFile)
	if len(signers) == 0 {
		return nil, noWindowsAuthError(notes, os.Getenv("SSH_AUTH_SOCK") != "")
	}
	return []ssh.AuthMethod{ssh.PublicKeys(signers...)}, nil
}

// windowsSigners is loadAuthMethods without the error, for diagnostics.
func windowsSigners(identityFile string) ([]ssh.Signer, []string) {
	return collectWindowsSigners(windowsAgentCandidates(os.Getenv("SSH_AUTH_SOCK")), dialWindowsAgent, identityFileSigners(identityFile))
}

// identityFileSigners reads the identity files the Unix flow reads.
func identityFileSigners(identityFile string) []ssh.Signer {
	var out []ssh.Signer
	for _, candidate := range identityFileCandidates(identityFile) {
		body, err := os.ReadFile(candidate)
		if err != nil {
			continue
		}
		if signer, err := ssh.ParsePrivateKey(body); err == nil {
			out = append(out, signer)
		}
	}
	return out
}

func dialWindowsAgent(c agentCandidate) (io.ReadWriteCloser, error) {
	switch c.network {
	case agentNetUnix:
		conn, err := net.DialTimeout("unix", c.address, agentDialTimeout)
		if err != nil {
			return nil, err
		}
		return newAgentConn(conn), nil
	case agentNetPipe:
		address := c.address
		if c.pageant {
			name, err := currentPageantPipeName()
			if err != nil {
				return nil, err
			}
			address = name
		}
		conn, err := dialOwnedPipe(address)
		if err != nil {
			return nil, err
		}
		return newAgentConn(conn), nil
	default:
		return nil, fmt.Errorf("unknown agent network %q", c.network)
	}
}

// dialOwnedPipe opens a local named pipe and keeps it only when its owner
// passes checkPipeOwner.
func dialOwnedPipe(address string) (net.Conn, error) {
	if _, _, err := classifyAgentAddress(address); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), agentDialTimeout)
	defer cancel()
	conn, err := winio.DialPipeAccessImpLevel(ctx, address,
		uint32(windows.GENERIC_READ|windows.GENERIC_WRITE), winio.PipeImpLevelIdentification)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, errors.New("not running (no pipe)")
		}
		if errors.Is(err, context.DeadlineExceeded) {
			return nil, errors.New("pipe busy: timed out")
		}
		return nil, err
	}
	fd, ok := conn.(interface{ Fd() uintptr })
	if !ok {
		_ = conn.Close()
		return nil, errors.New("pipe handle unavailable for the owner check")
	}
	if err := checkPipeOwner(windows.Handle(fd.Fd())); err != nil {
		_ = conn.Close()
		return nil, err
	}
	return conn, nil
}

// openSSHAgentService is the service name of the OpenSSH for Windows agent.
const openSSHAgentService = "ssh-agent"

// checkPipeOwner applies the owner rule above to an open pipe.
func checkPipeOwner(h windows.Handle) error {
	sd, err := windows.GetSecurityInfo(h, windows.SE_KERNEL_OBJECT, windows.OWNER_SECURITY_INFORMATION)
	if err != nil {
		return fmt.Errorf("refused: cannot read the pipe's owner: %w", err)
	}
	owner, _, err := sd.Owner()
	if err != nil || owner == nil {
		return fmt.Errorf("refused: the pipe has no owner")
	}
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return fmt.Errorf("refused: cannot read the current user: %w", err)
	}
	var serverPID uint32
	svc := serviceState{}
	if owner.IsWellKnown(windows.WinBuiltinAdministratorsSid) {
		if err := windows.GetNamedPipeServerProcessId(h, &serverPID); err != nil {
			serverPID = 0
		}
		svc = queryServiceState(openSSHAgentService)
	}
	if pipeOwnerAllowed(owner, user.User.Sid, serverPID, svc) {
		return nil
	}
	if owner.IsWellKnown(windows.WinBuiltinAdministratorsSid) {
		if !svc.running {
			return fmt.Errorf("refused: the pipe is owned by %s and the %s service is not running", describeSID(owner), openSSHAgentService)
		}
		return fmt.Errorf("refused: the pipe is owned by %s and its server (process %d) is not the %s service (process %d)",
			describeSID(owner), serverPID, openSSHAgentService, svc.pid)
	}
	return fmt.Errorf("refused: the pipe is owned by %s, not by the current user, SYSTEM or the %s service", describeSID(owner), openSSHAgentService)
}

// serviceState is what the service manager said about a service. known is
// false when it could not be asked (a standard user's network logon has
// no right to query the agent service).
type serviceState struct {
	known   bool
	running bool
	pid     uint32
}

// pipeOwnerAllowed is the owner rule above.
func pipeOwnerAllowed(owner, user *windows.SID, serverPID uint32, svc serviceState) bool {
	switch {
	case owner.Equals(user), owner.IsWellKnown(windows.WinLocalSystemSid):
		return true
	case owner.IsWellKnown(windows.WinBuiltinAdministratorsSid):
		if !svc.known {
			return true
		}
		return svc.running && svc.pid != 0 && serverPID == svc.pid
	default:
		return false
	}
}

// queryServiceState asks the service manager for a service's status only.
func queryServiceState(name string) serviceState {
	scm, err := windows.OpenSCManager(nil, nil, windows.SC_MANAGER_CONNECT)
	if err != nil {
		return serviceState{}
	}
	defer func() { _ = windows.CloseServiceHandle(scm) }()
	n, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return serviceState{}
	}
	svc, err := windows.OpenService(scm, n, windows.SERVICE_QUERY_STATUS)
	if errors.Is(err, windows.ERROR_SERVICE_DOES_NOT_EXIST) {
		return serviceState{known: true}
	}
	if err != nil {
		return serviceState{}
	}
	defer func() { _ = windows.CloseServiceHandle(svc) }()
	var st windows.SERVICE_STATUS_PROCESS
	var needed uint32
	if err := windows.QueryServiceStatusEx(svc, windows.SC_STATUS_PROCESS_INFO, (*byte)(unsafe.Pointer(&st)), uint32(unsafe.Sizeof(st)), &needed); err != nil {
		return serviceState{}
	}
	return serviceState{known: true, running: st.CurrentState == windows.SERVICE_RUNNING, pid: st.ProcessId}
}

func describeSID(sid *windows.SID) string {
	if account, domain, _, err := sid.LookupAccount(""); err == nil {
		if domain != "" {
			return fmt.Sprintf("%s\\%s (%s)", domain, account, sid.String())
		}
		return fmt.Sprintf("%s (%s)", account, sid.String())
	}
	return sid.String()
}

// currentPageantPipeName computes the pipe the running user's Pageant
// serves (Pageant 0.75 and later).
func currentPageantPipeName() (string, error) {
	user, err := pageantUserName()
	if err != nil {
		return "", fmt.Errorf("pipe name: %w", err)
	}
	buf := pageantObfuscationInput("Pageant")
	if err := procCryptProtectMemory.Find(); err != nil {
		return "", fmt.Errorf("pipe name: %w", err)
	}
	r, _, callErr := procCryptProtectMemory.Call(uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)), cryptProtectMemoryCrossProcess)
	runtime.KeepAlive(buf)
	if r == 0 {
		return "", fmt.Errorf("pipe name: CryptProtectMemory: %w", callErr)
	}
	return pageantPipeName(user, buf), nil
}

func pageantUserName() (string, error) {
	if user := pageantUserPart(userNameEx(windows.NameUserPrincipal), userNameW()); user != "" {
		return user, nil
	}
	return "", errors.New("cannot read the current user name")
}

func userNameEx(format uint32) string {
	n := uint32(256)
	for i := 0; i < 2; i++ {
		buf := make([]uint16, n)
		err := windows.GetUserNameEx(format, &buf[0], &n)
		if err == nil {
			return windows.UTF16ToString(buf[:n])
		}
		if !errors.Is(err, windows.ERROR_MORE_DATA) {
			return ""
		}
	}
	return ""
}

func userNameW() string {
	if err := procGetUserNameW.Find(); err != nil {
		return ""
	}
	n := uint32(257) // UNLEN + 1
	buf := make([]uint16, n)
	r, _, _ := procGetUserNameW.Call(uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&n)))
	if r == 0 {
		return ""
	}
	return windows.UTF16ToString(buf)
}

// agentConn gives every read and write on an agent a deadline, and closes
// the connection when nothing refers to it any more (the net package does
// the same for the Unix socket through its file finalizer).
type agentConn struct {
	conn    net.Conn
	signing atomic.Bool
}

func newAgentConn(conn net.Conn) *agentConn {
	c := &agentConn{conn: conn}
	runtime.AddCleanup(c, func(conn net.Conn) { _ = conn.Close() }, conn)
	return c
}

func (c *agentConn) timeout() time.Duration {
	if c.signing.Load() {
		return agentIOTimeout
	}
	return agentListTimeout
}

// keysListed switches to the longer signing deadline.
func (c *agentConn) keysListed() { c.signing.Store(true) }

// Read and Write arm a deadline for one operation and clear it after, so
// no deadline is left to expire between operations. This relies on the
// agent client reading only while it waits for an answer
// (readWriterOnly in agent_select.go).
func (c *agentConn) Read(p []byte) (int, error) {
	_ = c.conn.SetReadDeadline(time.Now().Add(c.timeout()))
	n, err := c.conn.Read(p)
	_ = c.conn.SetReadDeadline(time.Time{})
	return n, err
}

func (c *agentConn) Write(p []byte) (int, error) {
	_ = c.conn.SetWriteDeadline(time.Now().Add(c.timeout()))
	n, err := c.conn.Write(p)
	_ = c.conn.SetWriteDeadline(time.Time{})
	return n, err
}

func (c *agentConn) Close() error { return c.conn.Close() }
