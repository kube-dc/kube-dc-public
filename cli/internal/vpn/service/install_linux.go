package service

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/shalb/kube-dc/cli/internal/vpn/tunnel"
)

const (
	socketPath = "/run/kube-dc-vpn.sock"
	// The service's own copy of kube-dc: the one that installed it may be in
	// a folder its owner, or another program of theirs, can change.
	programDir = "/opt/kube-dc-vpn"
	unitDir    = "/etc/systemd/system"
	unitName   = "kube-dc-vpn"
	idleEnd    = 30 * time.Second
)

const socketUnit = `[Unit]
Description=Kube-DC VPN service socket
Documentation=https://docs.kube-dc.com

[Socket]
ListenStream=` + socketPath + `
SocketMode=0666

[Install]
WantedBy=sockets.target
`

const serviceUnit = `[Unit]
Description=Kube-DC VPN service
Documentation=https://docs.kube-dc.com
Requires=` + unitName + `.socket
After=network.target systemd-resolved.service

[Service]
Type=exec
ExecStart=` + programDir + `/kube-dc vpn service run
Environment=KUBE_DC_NO_UPDATE=1
CapabilityBoundingSet=CAP_NET_ADMIN
NoNewPrivileges=yes
DevicePolicy=closed
DeviceAllow=/dev/net/tun rw
ProtectSystem=strict
ProtectHome=yes
PrivateTmp=yes
ProtectClock=yes
ProtectControlGroups=yes
ProtectHostname=yes
ProtectKernelLogs=yes
ProtectKernelModules=yes
ProtectKernelTunables=yes
RestrictAddressFamilies=AF_UNIX AF_INET AF_INET6 AF_NETLINK
RestrictNamespaces=yes
RestrictRealtime=yes
RestrictSUIDSGID=yes
LockPersonality=yes
MemoryDenyWriteExecute=yes
SystemCallArchitectures=native
UMask=0077
LimitCORE=0
`

// Supported: this system has the VPN service.
const Supported = true

// Dial connects to the service. The system starts it when needed.
func Dial(ctx context.Context) (net.Conn, error) {
	return (&net.Dialer{Timeout: 10 * time.Second}).DialContext(ctx, "unix", socketPath)
}

// Run is the service, as the system starts it for the first caller. It ends
// when nobody has been connected for a while.
func Run(ctx context.Context) error {
	ln, err := listen()
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()
	return (&Server{System: linux{}, Idle: idleEnd, Log: log.New(os.Stderr, "", 0)}).Serve(ctx, ln)
}

// listen is the socket the system started the service for.
func listen() (net.Listener, error) {
	if os.Getenv("LISTEN_PID") != strconv.Itoa(os.Getpid()) || os.Getenv("LISTEN_FDS") != "1" {
		return nil, errors.New("the VPN service is started by the system, not by hand")
	}
	f := os.NewFile(3, "socket")
	defer f.Close()
	ln, err := net.FileListener(f)
	if err != nil {
		return nil, err
	}
	// The socket is the system's: closing it here must not remove it.
	if u, ok := ln.(*net.UnixListener); ok {
		u.SetUnlinkOnClose(false)
	}
	return ln, nil
}

// Install puts a copy of the running program and the units in place, or
// updates them. A running tunnel ends when the program changes.
func Install() error {
	if os.Geteuid() != 0 {
		return errors.New("installing the VPN service needs administrator rights: sudo kube-dc vpn service install")
	}
	if _, err := os.Stat("/run/systemd/system"); err != nil {
		return errors.New("the VPN service needs systemd, which does not run here; use kube-dc vpn profile with the WireGuard app")
	}
	// Whoever could change one of these folders could change what runs as
	// administrator.
	if err := onlyAdministrator(filepath.Dir(programDir)); err != nil {
		return err
	}
	if err := os.Mkdir(programDir, 0o755); err != nil && !errors.Is(err, os.ErrExist) {
		return err
	}
	if err := onlyAdministrator(programDir); err != nil {
		return err
	}
	self, err := os.Open("/proc/self/exe")
	if err != nil {
		return err
	}
	defer self.Close()
	if err := place(filepath.Join(programDir, "kube-dc"), self, 0o755); err != nil {
		return err
	}
	for name, text := range map[string]string{".socket": socketUnit, ".service": serviceUnit} {
		if err := place(filepath.Join(unitDir, unitName+name), strings.NewReader(text), 0o644); err != nil {
			return err
		}
	}
	for _, args := range [][]string{
		{"daemon-reload"},
		{"stop", unitName + ".service"},
		{"enable", unitName + ".socket"},
		{"restart", unitName + ".socket"},
	} {
		if _, err := tool(context.Background(), "systemctl", args...); err != nil {
			return err
		}
	}
	return nil
}

// onlyAdministrator refuses a folder that anybody else can change or replace.
// It looks at every folder and every link on the way: /opt is a link on some
// systems, and a link can lead through a folder of somebody else.
func onlyAdministrator(dir string) error {
	refused := func(at string) error {
		return fmt.Errorf("%s must be a folder only the administrator can change", at)
	}
	at, left, links := "/", dir, 0
	for {
		st, err := os.Lstat(at)
		if err != nil {
			return err
		}
		if ownedBy(st) != 0 {
			return refused(at)
		}
		if st.Mode()&os.ModeSymlink != 0 {
			to, err := os.Readlink(at)
			if err != nil {
				return err
			}
			if links++; links > 40 {
				return refused(dir)
			}
			// What it names is walked from where it is, step by step.
			if at = filepath.Dir(at); filepath.IsAbs(to) {
				at = "/"
			}
			left = to + "/" + left
		} else if !st.IsDir() || st.Mode().Perm()&0o022 != 0 {
			return refused(at)
		}
		next := ""
		for next == "" || next == "." {
			if left == "" {
				return nil
			}
			next, left, _ = strings.Cut(left, "/")
		}
		// at has no link in it, so ".." is its parent.
		at = filepath.Join(at, next)
	}
}

// Uninstall ends a running tunnel and removes what Install made.
func Uninstall() error {
	if os.Geteuid() != 0 {
		return errors.New("removing the VPN service needs administrator rights: sudo kube-dc vpn service uninstall")
	}
	if _, err := os.Stat(filepath.Join(unitDir, unitName+".socket")); err == nil {
		if _, err := os.Stat("/run/systemd/system"); err == nil {
			if _, err := tool(context.Background(), "systemctl", "disable", "--now", unitName+".socket"); err != nil {
				return err
			}
			if _, err := tool(context.Background(), "systemctl", "stop", unitName+".service"); err != nil {
				return err
			}
		}
	}
	for _, f := range []string{
		filepath.Join(unitDir, unitName+".socket"), filepath.Join(unitDir, unitName+".service"),
		filepath.Join(unitDir, "sockets.target.wants", unitName+".socket"),
		filepath.Join(programDir, "kube-dc"), programDir, socketPath,
	} {
		if err := os.Remove(f); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	if _, err := os.Stat("/run/systemd/system"); err == nil {
		_, err := tool(context.Background(), "systemctl", "daemon-reload")
		return err
	}
	return nil
}

// place writes a file whole or not at all.
func place(path string, from io.Reader, mode os.FileMode) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".kube-dc-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = io.Copy(f, from)
	if err == nil {
		err = f.Chmod(mode)
	}
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

// Installed says whether the service is set up, and its protocol version
// when it answers. A *tunnel.Error is an answer too: not for this person now.
func Installed(ctx context.Context) (installed bool, version int, err error) {
	if _, err := os.Stat(socketPath); err != nil {
		return false, 0, nil
	}
	c, err := Dial(ctx)
	if err != nil {
		return true, 0, err
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(requestTimeout))
	version, err = tunnel.Hello(c)
	return true, version, err
}
