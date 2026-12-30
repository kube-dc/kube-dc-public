package service

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"runtime"
	"time"
	"unsafe"

	"github.com/Microsoft/go-winio"
	"golang.org/x/sys/windows"

	"github.com/shalb/kube-dc/cli/internal/vpn/tunnel"
)

const (
	// Under this prefix Windows lets only administrators make a pipe, so
	// nobody else can wait here in the service's place.
	pipePath = `\\.\pipe\ProtectedPrefix\Administrators\kube-dc-vpn`
	// Read and write, without the right to make another instance of the pipe
	// (FILE_CREATE_PIPE_INSTANCE, a part of "generic write").
	pipeAccess = windows.FILE_GENERIC_READ | windows.FILE_GENERIC_WRITE&^windows.FILE_APPEND_DATA
)

// pipeSecurity: the service's own, open to administrators and to people
// signed in at this computer. Nobody can open it from another one: go-winio
// refuses remote clients.
var pipeSecurity = fmt.Sprintf("O:SYG:SYD:P(A;;GA;;;SY)(A;;0x%[1]x;;;BA)(A;;0x%[1]x;;;IU)", pipeAccess)

// Dial connects to the service, and to nobody else in its place.
func Dial(ctx context.Context) (net.Conn, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	// The service may learn who asks, and not act for them.
	c, err := winio.DialPipeAccessImpLevel(ctx, pipePath, pipeAccess, winio.PipeImpLevelIdentification)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, errors.New("it does not run")
		}
		return nil, err
	}
	h, err := handleOf(c)
	if err == nil {
		err = ownedBySystem(h)
	}
	if err != nil {
		_ = c.Close()
		return nil, err
	}
	return c, nil
}

func handleOf(c net.Conn) (windows.Handle, error) {
	f, ok := c.(interface{ Fd() uintptr })
	if !ok {
		return 0, errors.New("the caller is not on a local pipe")
	}
	return windows.Handle(f.Fd()), nil
}

func ownedBySystem(h windows.Handle) error {
	sd, err := windows.GetSecurityInfo(h, windows.SE_KERNEL_OBJECT, windows.OWNER_SECURITY_INFORMATION)
	if err != nil {
		return fmt.Errorf("read the owner of the service's pipe: %w", err)
	}
	if owner, _, err := sd.Owner(); err != nil || owner == nil || !owner.IsWellKnown(windows.WinLocalSystemSid) {
		return errors.New("something else answers in its place")
	}
	return nil
}

// With buffers, as a socket has. Without them a write waits until the other
// end reads, and connect does not read while it asks the cloud.
func pipeConfig(security string) *winio.PipeConfig {
	return &winio.PipeConfig{SecurityDescriptor: security, InputBufferSize: 64 << 10, OutputBufferSize: 64 << 10}
}

// listen waits a little for the pipe of the service before it: that lasts
// until its last caller has closed it too.
func listen() (ln net.Listener, err error) {
	err = patiently(func() (err error) {
		ln, err = winio.ListenPipe(pipePath, pipeConfig(pipeSecurity))
		return err
	})
	return ln, err
}

var procImpersonateNamedPipeClient = windows.NewLazySystemDLL("advapi32.dll").NewProc("ImpersonateNamedPipeClient")

// callerToken is the caller's token as it was when it opened the pipe: it says
// who that is, and nothing can be done with it.
func callerToken(c net.Conn) (windows.Token, error) {
	h, err := handleOf(c)
	if err != nil {
		return 0, err
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if ok, _, err := procImpersonateNamedPipeClient.Call(uintptr(h)); ok == 0 {
		return 0, fmt.Errorf("read who the caller is: %w", err)
	}
	var t windows.Token
	err = windows.OpenThreadToken(windows.CurrentThread(), windows.TOKEN_QUERY, true, &t)
	if rerr := windows.RevertToSelf(); rerr != nil {
		// This thread is the caller now, and must not do anything more.
		panic("the service cannot leave the caller's account: " + rerr.Error())
	}
	if err != nil {
		return 0, fmt.Errorf("read who the caller is: %w", err)
	}
	return t, nil
}

func (windowsSystem) Account(c net.Conn) (string, error) {
	t, err := callerToken(c)
	if err != nil {
		return "", err
	}
	defer t.Close()
	u, err := t.GetTokenUser()
	if err != nil {
		return "", err
	}
	return u.User.Sid.String(), nil
}

// Authorize takes administrators, and a person with an active session: the
// one at the screen, or one who uses this computer through Remote Desktop,
// which on Windows is the same session. A service or a login over SSH has
// none, and a person whose session another one replaced is not active.
func (windowsSystem) Authorize(_ context.Context, c net.Conn) error {
	t, err := callerToken(c)
	if err != nil {
		return err
	}
	defer t.Close()
	admins, err := windows.CreateWellKnownSid(windows.WinBuiltinAdministratorsSid)
	if err != nil {
		return err
	}
	// Not one who could be: that is another token.
	if is, err := t.IsMember(admins); err == nil && is {
		return nil
	}
	u, err := t.GetTokenUser()
	if err != nil {
		return err
	}
	if active(u.User.Sid) {
		return nil
	}
	return &tunnel.Error{Code: tunnel.CodeForbidden, Message: "Only the person working at this computer may use the VPN."}
}

func active(who *windows.SID) bool {
	var list *windows.WTS_SESSION_INFO
	var n uint32
	if err := windows.WTSEnumerateSessions(0, 0, 1, &list, &n); err != nil {
		return false
	}
	defer windows.WTSFreeMemory(uintptr(unsafe.Pointer(list)))
	for _, s := range unsafe.Slice(list, n) {
		if s.State != windows.WTSActive {
			continue
		}
		var t windows.Token
		if err := windows.WTSQueryUserToken(s.SessionID, &t); err != nil {
			continue // nobody has signed in there
		}
		u, err := t.GetTokenUser()
		_ = t.Close()
		if err == nil && u.User.Sid.Equals(who) {
			return true
		}
	}
	return false
}
