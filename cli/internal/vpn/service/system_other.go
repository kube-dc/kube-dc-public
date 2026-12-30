//go:build !linux && !windows

package service

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"syscall"
)

// Supported: this system has the VPN service.
const Supported = false

var errSystem = errors.New("the VPN service is not available on this system yet; use kube-dc vpn profile")

// NewSystem is the operating system the service runs on.
func NewSystem() (System, error) { return nil, errSystem }

func Dial(context.Context) (net.Conn, error)                        { return nil, errSystem }
func Run(context.Context) error                                     { return errSystem }
func Install() error                                                { return errSystem }
func Uninstall() error                                              { return errSystem }
func NamesHere(context.Context, string, netip.Addr, []string) error { return errSystem }
func WayTo(netip.Addr) (string, error)                              { return "", errSystem }
func through(string) func(string, string, syscall.RawConn) error    { return nil }
func Installed(context.Context) (bool, int, error)                  { return false, 0, nil }
