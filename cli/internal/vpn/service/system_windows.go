package service

import (
	"context"
	"errors"
	"fmt"
	"math/bits"
	"net"
	"net/netip"
	"slices"
	"syscall"
	"time"

	"golang.org/x/sys/windows"
	"golang.zx2c4.com/wireguard/tun"
	"golang.zx2c4.com/wireguard/windows/tunnel/winipcfg"

	"github.com/shalb/kube-dc/cli/internal/vpn/tunnel"
)

// interfaceWait is how long Windows may take to give a new interface its IP
// settings.
const interfaceWait = 10 * time.Second

// interfaceID is the tunnel's interface for Windows, which keeps what it
// knows of a network under it: the same one each time, not a new network.
var interfaceID = windows.GUID{Data1: 0x6b646376, Data2: 0x706e, Data3: 0x4a1c, Data4: [8]byte{0x9d, 0x2e, 0x5f, 0x3b, 0x0c, 0x71, 0xa8, 0x44}}

// NewSystem is the operating system the service runs on.
func NewSystem() (System, error) { return windowsSystem{}, nil }

type windowsSystem struct{}

// route is what decides about one of this computer's routes.
type route struct {
	to       netip.Prefix
	next     netip.Addr // unspecified: this computer is on that network
	link     uint32
	fromAddr bool // Windows made it for an address of the interface
}

type adapter struct {
	name     string
	up       bool
	loopback bool
	servers  []netip.Addr
}

func (windowsSystem) Networks(_ context.Context, except string) (tunnel.Networks, error) {
	list, err := winipcfg.GetAdaptersAddresses(windows.AF_INET, winipcfg.GAAFlagSkipAnycast|winipcfg.GAAFlagSkipMulticast)
	if err != nil {
		return tunnel.Networks{}, fmt.Errorf("read the interfaces: %w", err)
	}
	adapters := make(map[uint32]adapter, len(list))
	for _, a := range list {
		it := adapter{name: a.FriendlyName(), up: a.OperStatus == winipcfg.IfOperStatusUp, loopback: a.IfType == winipcfg.IfTypeSoftwareLoopback}
		for s := a.FirstDNSServerAddress; s != nil; s = s.Next {
			if ip, ok := netip.AddrFromSlice(s.Address.IP()); ok {
				it.servers = append(it.servers, ip.Unmap())
			}
		}
		adapters[a.IfIndex] = it
	}
	rows, err := winipcfg.GetIPForwardTable2(windows.AF_INET)
	if err != nil {
		return tunnel.Networks{}, fmt.Errorf("read the routes: %w", err)
	}
	routes := make([]route, 0, len(rows))
	for i := range rows {
		r := &rows[i]
		routes = append(routes, route{to: r.DestinationPrefix.Prefix(), next: r.NextHop.Addr(), link: r.InterfaceIndex,
			fromAddr: r.Protocol == winipcfg.RouteProtocolLocal})
	}
	// Another program's rules can have name servers of their own.
	rules, err := allRules()
	if err != nil {
		return tunnel.Networks{}, fmt.Errorf("read the name rules: %w", err)
	}
	var servers []netip.Addr
	for _, r := range rules {
		if !r.ours() {
			servers = append(servers, r.servers...)
		}
	}
	return networks(adapters, routes, servers, except), nil
}

// networks sorts this computer's routes into what tunnel.Select asks for.
func networks(adapters map[uint32]adapter, routes []route, servers []netip.Addr, except string) tunnel.Networks {
	var on tunnel.Networks
	need := func(a netip.Addr) {
		if a.Is4() && !a.IsLoopback() && !a.IsUnspecified() && !slices.Contains(on.Needed, a) {
			on.Needed = append(on.Needed, a)
		}
	}
	for _, r := range routes {
		a, known := adapters[r.link]
		if !known || a.name == except || a.loopback || !r.to.IsValid() || !r.to.Addr().Is4() {
			continue
		}
		if r.to.Bits() == 0 {
			need(r.next)
			continue
		}
		if r.to.Addr().IsMulticast() || r.to.Addr() == netip.AddrFrom4([4]byte{255, 255, 255, 255}) {
			continue
		}
		n := tunnel.Network{Prefix: r.to.Masked(), Interface: a.name}
		// Nobody is on the network of an interface that is down.
		if !r.fromAddr || !r.next.IsUnspecified() || !a.up {
			on.Other = append(on.Other, n)
			continue
		}
		// Besides the network there is a route for the computer's own
		// address and for the last one: a part of it, and no news.
		within := func(w route) bool {
			return w.link == r.link && w.fromAddr && w.to.Bits() > 0 && w.to.Bits() < r.to.Bits() && w.to.Contains(r.to.Addr())
		}
		if r.to.Bits() == 32 && slices.ContainsFunc(routes, within) {
			continue
		}
		on.Local = append(on.Local, n)
	}
	for _, a := range adapters {
		if a.up && a.name != except && a.name != interfaceName {
			for _, s := range a.servers {
				need(s)
			}
		}
	}
	for _, s := range servers {
		need(s)
	}
	slices.SortFunc(on.Needed, netip.Addr.Compare)
	return on
}

func (windowsSystem) Open(mtu int) (Link, error) {
	// Another program's: a new one with this name would rename it.
	if _, err := net.InterfaceByName(interfaceName); err == nil {
		return nil, fmt.Errorf("there is a network interface %s already", interfaceName)
	}
	tun.WintunTunnelType = "Kube-DC"
	dev, err := tun.CreateTUNWithRequestedGUID(interfaceName, &interfaceID, mtu)
	if err != nil {
		return nil, err
	}
	l := &windowsLink{dev: dev, luid: winipcfg.LUID(dev.(*tun.NativeTun).LUID())}
	if err := l.configure(uint32(mtu)); err != nil {
		_ = dev.Close()
		return nil, err
	}
	return l, nil
}

// windowsLink is a wintun interface. Its driver removes it with its addresses
// and routes when the service ends in any way. Only the name rules outlive it.
type windowsLink struct {
	dev    tun.Device
	luid   winipcfg.LUID
	routes []netip.Prefix
	names  bool
}

func (l *windowsLink) Name() string       { return interfaceName }
func (l *windowsLink) Device() tun.Device { return l.dev }

func (l *windowsLink) Close() error {
	if !l.names {
		return nil
	}
	_, err := removeRules()
	return err
}

// configure sets the MTU and turns off what a tunnel to one peer does not
// need. Windows makes the IP settings of a new interface in its own time.
func (l *windowsLink) configure(mtu uint32) error {
	return whenThere(func() error {
		row, err := l.luid.IPInterface(windows.AF_INET)
		if err != nil {
			return err
		}
		row.NLMTU = mtu
		row.DadTransmits = 0
		row.RouterDiscoveryBehavior = winipcfg.RouterDiscoveryDisabled
		row.ManagedAddressConfigurationSupported = false
		row.OtherStatefulConfigurationSupported = false
		return row.Set()
	})
}

func whenThere(do func() error) error {
	end := time.Now().Add(interfaceWait)
	for {
		err := do()
		if !errors.Is(err, windows.ERROR_NOT_FOUND) || time.Now().After(end) {
			return err
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func (l *windowsLink) Up(address netip.Addr) error {
	return whenThere(func() error {
		return l.luid.SetIPAddressesForFamily(windows.AF_INET, []netip.Prefix{netip.PrefixFrom(address, 32)})
	})
}

func (l *windowsLink) SetRoutes(routes []netip.Prefix) error {
	here := netip.IPv4Unspecified()
	for _, p := range l.routes {
		if !slices.Contains(routes, p) {
			if err := l.luid.DeleteRoute(p, here); err != nil && !errors.Is(err, windows.ERROR_NOT_FOUND) {
				return fmt.Errorf("%s: %w", p, err)
			}
		}
	}
	for _, p := range routes {
		if !slices.Contains(l.routes, p) {
			if err := l.luid.AddRoute(p, here, 0); err != nil {
				return fmt.Errorf("%s: %w", p, err)
			}
		}
	}
	l.routes = slices.Clone(routes)
	return nil
}

func (l *windowsLink) SetNames(_ context.Context, server netip.Addr, zones []string) (bool, error) {
	// Also after a failure: some rules can be there.
	l.names = true
	return setRules(server, zones)
}

// WayTo is the interface this computer sends to an address through.
func WayTo(to netip.Addr) (string, error) {
	var index uint32
	if err := windows.GetBestInterfaceEx(&windows.SockaddrInet4{Addr: to.As4()}, &index); err != nil {
		return "", err
	}
	i, err := net.InterfaceByIndex(int(index))
	if err != nil {
		return "", err
	}
	return i.Name, nil
}

// through keeps a socket on one interface.
func through(link string) func(network, address string, c syscall.RawConn) error {
	const ipUnicastIf = 31
	return func(_, _ string, c syscall.RawConn) error {
		i, err := net.InterfaceByName(link)
		if err != nil {
			return err
		}
		var serr error
		if err := c.Control(func(fd uintptr) {
			// In network byte order, unlike its IPv6 brother.
			serr = windows.SetsockoptInt(windows.Handle(fd), windows.IPPROTO_IP, ipUnicastIf, int(int32(bits.ReverseBytes32(uint32(i.Index)))))
		}); err != nil {
			return err
		}
		return serr
	}
}
