package service

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/eventlog"
	"golang.org/x/sys/windows/svc/mgr"

	"github.com/shalb/kube-dc/cli/internal/vpn/tunnel"
)

const (
	serviceName = "kube-dc-vpn"
	displayName = "Kube-DC VPN"
	// The folder's name in Program Files. The service has its own copy of
	// kube-dc: the one that installed it may be in a folder its owner, or
	// another program of theirs, can change.
	folderName  = "Kube-DC VPN"
	programName = "kube-dc.exe"
	wintunName  = "wintun.dll"
	lockName    = "install.lock"
	stopWait    = 30 * time.Second
	// A program that has just ended, or a virus scanner, keeps a file open
	// for a moment.
	fileWait = 10 * time.Second
	// Only administrators and the system can change it; everybody can read.
	fileSecurity   = "O:BAG:BAD:P(A;;FA;;;SY)(A;;FA;;;BA)(A;;0x1200a9;;;BU)"
	folderSecurity = "O:BAG:BAD:P(A;OICI;FA;;;SY)(A;OICI;FA;;;BA)(A;OICI;0x1200a9;;;BU)"
)

// wintun is the driver library of wireguard.com, version 0.14.1, as it is
// published. No other file is installed under its name.
var wintun = map[string]string{
	"amd64": "e5da8447dc2c320edc0fc52fa01885c103de8c118481f683643cacc3220dafce",
	"arm64": "f7ba89005544be9d85231a9e0d5f23b2d15b3311667e2dad0debd344918a3f80",
}

// Supported: this system has the VPN service.
const Supported = true

// Install puts a copy of the running program and of wintun.dll in place and
// makes the service, or updates it. A running tunnel ends. Without
// administrator rights it asks Windows for them, once.
func Install() error {
	exe, dir, err := places()
	if err != nil {
		return err
	}
	if strings.HasPrefix(strings.ToLower(exe), strings.ToLower(dir)+`\`) {
		return errors.New("this is the service's own kube-dc; run the one you use")
	}
	// Before the question, not after it.
	library, err := readWintun(filepath.Dir(exe))
	if err != nil {
		return err
	}
	// Nobody can change or replace the program until the end.
	self, err := openHeld(exe)
	if err != nil {
		return err
	}
	defer self.Close()
	if !windows.GetCurrentProcessToken().IsElevated() {
		return asAdministrator(exe, "install")
	}
	_ = eventlog.InstallAsEventCreate(serviceName, eventlog.Info|eventlog.Warning|eventlog.Error) // or there already
	return noted(install(self, library, dir))
}

// Uninstall ends a running tunnel and removes what Install made. The wintun
// driver stays with Windows: other programs share it.
func Uninstall() error {
	exe, dir, err := places()
	if err != nil {
		return err
	}
	if strings.HasPrefix(strings.ToLower(exe), strings.ToLower(dir)+`\`) {
		return errors.New("this is the service's own kube-dc; run the one you use")
	}
	if !windows.GetCurrentProcessToken().IsElevated() {
		self, err := openHeld(exe)
		if err != nil {
			return err
		}
		defer self.Close()
		return asAdministrator(exe, "uninstall")
	}
	if err := noted(uninstall(dir)); err != nil {
		return err
	}
	_ = eventlog.Remove(serviceName) // or not there
	return nil
}

// places are the running program and the service's folder.
func places() (exe, dir string, err error) {
	if exe, err = image(); err != nil {
		return "", "", err
	}
	// Asked of Windows: a variable of the environment is the caller's.
	programs, err := windows.KnownFolderPath(windows.FOLDERID_ProgramFiles, 0)
	return exe, filepath.Join(programs, folderName), err
}

// image is where the file this process runs from is. Not os.Executable: that
// is the path it was started with, and a link in it can lead elsewhere by now.
func image() (string, error) {
	b := make([]uint16, windows.MAX_LONG_PATH)
	n := uint32(len(b))
	if err := windows.QueryFullProcessImageName(windows.CurrentProcess(), 0, &b[0], &n); err != nil {
		return "", fmt.Errorf("find this program: %w", err)
	}
	return windows.UTF16ToString(b[:n]), nil
}

// noted writes a failure to the event log: the window of a program Windows
// started after its question is not seen.
func noted(err error) error {
	if err != nil {
		if l, lerr := eventlog.Open(serviceName); lerr == nil {
			_ = l.Error(1, "set up the VPN service: "+err.Error())
			_ = l.Close()
		}
	}
	return err
}

func readWintun(dir string) ([]byte, error) {
	want, ok := wintun[runtime.GOARCH]
	if !ok {
		return nil, fmt.Errorf("there is no VPN service for Windows on %s", runtime.GOARCH)
	}
	const where = "%s: %s of version 0.14.1 for %s must be beside kube-dc.exe. Kube-DC Desktop brings it; otherwise take it from https://www.wintun.net"
	b, err := os.ReadFile(filepath.Join(dir, wintunName))
	if errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf(where, "a file is missing", wintunName, runtime.GOARCH)
	}
	if err != nil {
		return nil, err
	}
	if sum := sha256.Sum256(b); hex.EncodeToString(sum[:]) != want {
		return nil, fmt.Errorf(where, "this is another file", wintunName, runtime.GOARCH)
	}
	return b, nil
}

// openHeld opens a file so that it can be neither written nor replaced, nor a
// folder above it renamed, while it is open.
func openHeld(path string) (*os.File, error) {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return nil, err
	}
	h, err := windows.CreateFile(p, windows.GENERIC_READ, windows.FILE_SHARE_READ, nil, windows.OPEN_EXISTING, windows.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		return nil, &os.PathError{Op: "open", Path: path, Err: err}
	}
	return os.NewFile(uintptr(h), path), nil
}

// install gives the service a folder of its own for this version, whole and
// checked before the service is switched to it. The one it had stays until the
// new one runs: whatever goes wrong before that, and an end in the middle,
// leaves the service with files that work.
func install(self io.Reader, library []byte, dir string) (err error) {
	if err := makeFolder(dir); err != nil {
		return err
	}
	done, err := alone(dir)
	if err != nil {
		return err
	}
	defer done()
	own := filepath.Join(dir, time.Now().UTC().Format("20060102-150405.000"))
	defer func() {
		if err != nil {
			// Nothing else: a service that was there still needs its files.
			_ = patiently(func() error { return os.RemoveAll(own) })
			return
		}
		_ = tidy(dir, own)
	}()
	if err := makeFolder(own); err != nil {
		return err
	}
	program, dll := filepath.Join(own, programName), filepath.Join(own, wintunName)
	h := sha256.New()
	if err := write(program, io.TeeReader(self, h)); err != nil {
		return err
	}
	if err := write(dll, bytes.NewReader(library)); err != nil {
		return err
	}
	for path, want := range map[string]string{program: hex.EncodeToString(h.Sum(nil)), dll: wintun[runtime.GOARCH]} {
		if err := same(path, want); err != nil {
			return err
		}
	}

	m, err := mgr.Connect()
	if err != nil {
		return err
	}
	defer m.Disconnect()
	config := mgr.Config{
		ServiceType: windows.SERVICE_WIN32_OWN_PROCESS, StartType: mgr.StartAutomatic, ErrorControl: mgr.ErrorNormal,
		DisplayName: displayName, Description: "Connects this computer to Kube-DC Projects for the person working at it.",
		Dependencies: []string{"Nsi", "Tcpip"}, SidType: windows.SERVICE_SID_TYPE_UNRESTRICTED,
	}
	args := []string{"vpn", "service", "run"}
	s, err := m.OpenService(serviceName)
	switch {
	case errors.Is(err, windows.ERROR_SERVICE_DOES_NOT_EXIST):
		err = patiently(func() (err error) {
			s, err = m.CreateService(serviceName, program, config, args...)
			return err
		})
		if err != nil {
			return fmt.Errorf("make the service: %w", err)
		}
		defer s.Close()
		defer func() {
			if err != nil {
				_ = stop(s)
				_ = s.Delete()
			}
		}()
	case err != nil:
		return err
	default:
		defer s.Close()
		before, cerr := s.Config()
		if cerr != nil {
			return cerr
		}
		defer func() {
			if err != nil {
				_ = stop(s)
				_ = s.UpdateConfig(before)
				_ = s.Start()
			}
		}()
		if err := stop(s); err != nil {
			return err
		}
		config.BinaryPathName = `"` + program + `" ` + strings.Join(args, " ")
		config.ServiceStartName = "LocalSystem"
		if err := s.UpdateConfig(config); err != nil {
			return fmt.Errorf("update the service: %w", err)
		}
	}
	again := mgr.RecoveryAction{Type: mgr.ServiceRestart, Delay: time.Second}
	later := mgr.RecoveryAction{Type: mgr.ServiceRestart, Delay: time.Minute}
	if err := s.SetRecoveryActions([]mgr.RecoveryAction{again, again, later}, 3600); err != nil {
		return err
	}
	if err := s.SetRecoveryActionsOnNonCrashFailures(true); err != nil {
		return err
	}
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, `SYSTEM\CurrentControlSet\Services\`+serviceName, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	if err := k.SetStringsValue("Environment", []string{"KUBE_DC_NO_UPDATE=1"}); err != nil {
		return err
	}
	if err := s.Start(); err != nil {
		return fmt.Errorf("start the service: %w", err)
	}
	return running(s)
}

func uninstall(dir string) error {
	if err := makeFolder(dir); err != nil {
		return err
	}
	done, err := alone(dir)
	if err != nil {
		return err
	}
	if err := func() error {
		defer done()
		m, err := mgr.Connect()
		if err != nil {
			return err
		}
		defer m.Disconnect()
		s, err := m.OpenService(serviceName)
		if err == nil {
			err = stop(s)
			if err == nil {
				err = s.Delete()
			}
			_ = s.Close()
		}
		if err != nil && !errors.Is(err, windows.ERROR_SERVICE_DOES_NOT_EXIST) {
			return err
		}
		if _, err := removeRules(); err != nil {
			return err
		}
		return tidy(dir, "")
	}(); err != nil {
		return err
	}
	return patiently(func() error { return os.Remove(dir) })
}

// alone keeps a second install or uninstall away until done is called. Only
// administrators can make the file it holds.
func alone(dir string) (done func(), err error) {
	p, err := windows.UTF16PtrFromString(filepath.Join(dir, lockName))
	if err != nil {
		return nil, err
	}
	var h windows.Handle
	err = patiently(func() (err error) {
		h, err = windows.CreateFile(p, windows.GENERIC_WRITE|windows.DELETE, 0, nil, windows.OPEN_ALWAYS, windows.FILE_FLAG_DELETE_ON_CLOSE, 0)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("the VPN service is being set up or removed already: %w", err)
	}
	return func() { _ = windows.CloseHandle(h) }, nil
}

// tidy removes the service's files but those of the folder keep.
func tidy(dir, keep string) error {
	entries, err := os.ReadDir(dir)
	for _, e := range entries {
		path := filepath.Join(dir, e.Name())
		if e.Name() != lockName && !strings.EqualFold(path, keep) {
			err = errors.Join(err, patiently(func() error { return os.RemoveAll(path) }))
		}
	}
	return err
}

// patiently repeats what another program's open file, or a service on its way
// out, stands in the way of.
func patiently(do func() error) error {
	end := time.Now().Add(fileWait)
	for {
		err := do()
		passing := errors.Is(err, windows.ERROR_ACCESS_DENIED) || errors.Is(err, windows.ERROR_SHARING_VIOLATION) ||
			errors.Is(err, windows.ERROR_SERVICE_MARKED_FOR_DELETE)
		if !passing || time.Now().After(end) {
			return err
		}
		time.Sleep(200 * time.Millisecond)
	}
}

func stop(s *mgr.Service) error {
	for end := time.Now().Add(stopWait); ; time.Sleep(100 * time.Millisecond) {
		// Asked again: on its way up it does not listen yet.
		_, err := s.Control(svc.Stop)
		if errors.Is(err, windows.ERROR_SERVICE_NOT_ACTIVE) {
			return nil
		}
		if err != nil && !errors.Is(err, windows.ERROR_SERVICE_CANNOT_ACCEPT_CTRL) && !errors.Is(err, windows.ERROR_INVALID_SERVICE_CONTROL) {
			return fmt.Errorf("stop the service: %w", err)
		}
		if time.Now().After(end) {
			return errors.New("the service does not stop in time")
		}
	}
}

func running(s *mgr.Service) error {
	for end := time.Now().Add(stopWait); ; time.Sleep(100 * time.Millisecond) {
		st, err := s.Query()
		if err != nil {
			return err
		}
		if st.State == svc.Running {
			return nil
		}
		if st.State == svc.Stopped {
			return fmt.Errorf("the service ended when it started (%d)", st.Win32ExitCode)
		}
		if time.Now().After(end) {
			return errors.New("the service does not start in time")
		}
	}
}

// makeFolder makes the service's folder one that only administrators can
// change, also when it was there with other rights.
func makeFolder(dir string) error {
	sd, err := windows.SecurityDescriptorFromString(folderSecurity)
	if err != nil {
		return err
	}
	p, err := windows.UTF16PtrFromString(dir)
	if err != nil {
		return err
	}
	err = windows.CreateDirectory(p, &windows.SecurityAttributes{Length: uint32(unsafe.Sizeof(windows.SecurityAttributes{})), SecurityDescriptor: sd})
	if err == nil {
		return nil
	}
	if !errors.Is(err, windows.ERROR_ALREADY_EXISTS) {
		return &os.PathError{Op: "make", Path: dir, Err: err}
	}
	attributes, err := windows.GetFileAttributes(p)
	if err != nil {
		return err
	}
	if attributes&windows.FILE_ATTRIBUTE_DIRECTORY == 0 || attributes&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
		return fmt.Errorf("%s must be a folder", dir)
	}
	owner, _, err := sd.Owner()
	if err != nil {
		return err
	}
	dacl, _, err := sd.DACL()
	if err != nil {
		return err
	}
	return windows.SetNamedSecurityInfo(dir, windows.SE_FILE_OBJECT,
		windows.OWNER_SECURITY_INFORMATION|windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION, owner, nil, dacl, nil)
}

// write makes a new file, one of the administrators from its first byte.
// The account that installs would own it otherwise on some computers, and an
// owner can always change a file's rights.
func write(path string, from io.Reader) error {
	sd, err := windows.SecurityDescriptorFromString(fileSecurity)
	if err != nil {
		return err
	}
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	h, err := windows.CreateFile(p, windows.GENERIC_WRITE, 0, &windows.SecurityAttributes{Length: uint32(unsafe.Sizeof(windows.SecurityAttributes{})), SecurityDescriptor: sd},
		windows.CREATE_NEW, windows.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		return &os.PathError{Op: "make", Path: path, Err: err}
	}
	f := os.NewFile(uintptr(h), path)
	_, err = io.Copy(f, from)
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	return err
}

// same reads what is on the disk now.
func same(path, want string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return err
	}
	if hex.EncodeToString(h.Sum(nil)) != want {
		return fmt.Errorf("%s was changed while it was written", path)
	}
	return nil
}

// shellExecuteInfo is SHELLEXECUTEINFOW.
type shellExecuteInfo struct {
	size       uint32
	mask       uint32
	window     windows.Handle
	verb       *uint16
	file       *uint16
	parameters *uint16
	directory  *uint16
	show       int32
	instance   windows.Handle
	idList     uintptr
	class      *uint16
	classKey   windows.Handle
	hotKey     uint32
	icon       windows.Handle
	process    windows.Handle
}

var procShellExecuteEx = windows.NewLazySystemDLL("shell32.dll").NewProc("ShellExecuteExW")

// ErrDeclined: the person did not give the approval Windows asked for.
var ErrDeclined = errors.New("Windows' question was not approved, and nothing has changed")

// asAdministrator runs a command of this same program again, after Windows has
// asked the person, and waits for its end.
func asAdministrator(exe, command string) error {
	const noCloseProcess, noAsync, noErrorBox = 0x40, 0x100, 0x400
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if err := windows.CoInitializeEx(0, windows.COINIT_APARTMENTTHREADED|windows.COINIT_DISABLE_OLE1DDE); err == nil {
		defer windows.CoUninitialize()
	}
	file, err := windows.UTF16PtrFromString(exe)
	if err != nil {
		return err
	}
	info := shellExecuteInfo{
		mask: noCloseProcess | noAsync | noErrorBox, verb: windows.StringToUTF16Ptr("runas"), file: file,
		parameters: windows.StringToUTF16Ptr("vpn service " + command), show: windows.SW_HIDE,
	}
	info.size = uint32(unsafe.Sizeof(info))
	if ok, _, err := procShellExecuteEx.Call(uintptr(unsafe.Pointer(&info))); ok == 0 {
		if errors.Is(err, windows.ERROR_CANCELLED) {
			return ErrDeclined
		}
		return fmt.Errorf("ask Windows for administrator rights: %w", err)
	}
	if info.process == 0 {
		return errors.New("Windows did not say what became of it; see kube-dc vpn service status")
	}
	defer windows.CloseHandle(info.process)
	if _, err := windows.WaitForSingleObject(info.process, windows.INFINITE); err != nil {
		return err
	}
	var code uint32
	if err := windows.GetExitCodeProcess(info.process, &code); err != nil {
		return err
	}
	if code != 0 {
		return fmt.Errorf("it did not work. Windows' event log (Application, source %s) says why", serviceName)
	}
	return nil
}

// Installed says whether the service is set up, and its protocol version
// when it answers. A *tunnel.Error is an answer too: not for this person now.
func Installed(ctx context.Context) (installed bool, version int, err error) {
	m, err := windows.OpenSCManager(nil, nil, windows.SC_MANAGER_CONNECT)
	if err != nil {
		return false, 0, err
	}
	defer windows.CloseServiceHandle(m)
	s, err := windows.OpenService(m, windows.StringToUTF16Ptr(serviceName), windows.SERVICE_QUERY_STATUS)
	if errors.Is(err, windows.ERROR_SERVICE_DOES_NOT_EXIST) {
		return false, 0, nil
	}
	if err != nil {
		return true, 0, err
	}
	_ = windows.CloseServiceHandle(s)
	c, err := Dial(ctx)
	if err != nil {
		return true, 0, err
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(requestTimeout))
	version, err = tunnel.Hello(c)
	return true, version, err
}
