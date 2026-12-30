package service

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"net"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/vishvananda/netlink"
	"golang.org/x/sys/unix"
	"golang.zx2c4.com/wireguard/tun"

	"github.com/shalb/kube-dc/cli/internal/vpn/tunnel"
)

const (
	commandTimeout = 10 * time.Second
	// routeProtocol marks the routes the service made.
	routeProtocol = netlink.RouteProtocol(0x6b)
)

// Where systemd-resolved lists the name servers of all networks, and the file
// programs read.
const (
	resolvedServers = "/run/systemd/resolve/resolv.conf"
	resolvConf      = "/etc/resolv.conf"
)

// Where the servers are written that a name server on this computer itself
// (dnsmasq, unbound) asks: by NetworkManager and by resolvconf. One set up by
// hand in its own configuration is not known here.
var forwarderServers = []string{"/run/NetworkManager/no-stub-resolv.conf", "/run/dnsmasq/resolv.conf"}

// NewSystem is the operating system the service runs on.
func NewSystem() (System, error) { return linux{}, nil }

type linux struct{}

// tool runs a system program from its fixed place, with a fixed environment.
func tool(ctx context.Context, name string, args ...string) (string, error) {
	var path string
	for _, dir := range []string{"/usr/bin", "/bin"} {
		if p := filepath.Join(dir, name); isFile(p) {
			path = p
			break
		}
	}
	if path == "" {
		return "", fmt.Errorf("%s: %w", name, exec.ErrNotFound)
	}
	ctx, cancel := context.WithTimeout(ctx, commandTimeout)
	defer cancel()
	var out, errOut bytes.Buffer
	cmd := exec.CommandContext(ctx, path, args...)
	cmd.Env = []string{"LC_ALL=C", "PATH=/usr/bin:/bin"}
	cmd.Stdout, cmd.Stderr = &out, &errOut
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("%s %s: %w: %s", name, args[0], err, strings.TrimSpace(errOut.String()))
	}
	return out.String(), nil
}

func isFile(p string) bool {
	st, err := os.Stat(p)
	return err == nil && st.Mode().IsRegular()
}

func (linux) Account(c net.Conn) (string, error) {
	uid, err := peerUID(c)
	return strconv.FormatUint(uint64(uid), 10), err
}

// Authorize takes root, and a person with an active session at this
// computer. A session over SSH does not count: the tunnel changes the
// networks of whoever sits here.
func (linux) Authorize(ctx context.Context, c net.Conn) error {
	uid, err := peerUID(c)
	if err != nil {
		return err
	}
	if uid == 0 {
		return nil
	}
	out, err := tool(ctx, "loginctl", "show-user", strconv.FormatUint(uint64(uid), 10), "--property=Sessions", "--value")
	if err == nil {
		for _, id := range strings.Fields(out) {
			props, err := tool(ctx, "loginctl", "show-session", id, "--property=State", "--property=Remote", "--property=Class")
			if err != nil {
				continue
			}
			if localSession(props) {
				return nil
			}
		}
	}
	return &tunnel.Error{Code: tunnel.CodeForbidden, Message: "Only the person working at this computer may use the VPN."}
}

func localSession(props string) bool {
	lines := strings.Split(strings.TrimSpace(props), "\n")
	// State is "online" while another person is at the screen and "closing"
	// once this one has signed out.
	return slices.Contains(lines, "State=active") && slices.Contains(lines, "Remote=no") && slices.Contains(lines, "Class=user")
}

func peerUID(c net.Conn) (uint32, error) {
	u, ok := c.(*net.UnixConn)
	if !ok {
		return 0, errors.New("the caller is not on a local socket")
	}
	raw, err := u.SyscallConn()
	if err != nil {
		return 0, err
	}
	var cred *unix.Ucred
	var cerr error
	if err := raw.Control(func(fd uintptr) {
		cred, cerr = unix.GetsockoptUcred(int(fd), unix.SOL_SOCKET, unix.SO_PEERCRED)
	}); err != nil {
		return 0, err
	}
	if cerr != nil {
		return 0, cerr
	}
	return cred.Uid, nil
}

func (linux) Networks(ctx context.Context, except string) (tunnel.Networks, error) {
	var on tunnel.Networks
	links, err := netlink.LinkList()
	if err != nil {
		return on, err
	}
	byIndex := make(map[int]*netlink.LinkAttrs, len(links))
	for _, l := range links {
		byIndex[l.Attrs().Index] = l.Attrs()
	}
	routes, err := netlink.RouteList(nil, netlink.FAMILY_V4)
	if err != nil {
		return on, err
	}
	for _, r := range routes {
		l := byIndex[r.LinkIndex]
		if l == nil || l.Name == except || l.Flags&net.FlagLoopback != 0 {
			continue
		}
		if gw, ok := netip.AddrFromSlice(r.Gw); ok && isDefault(r.Dst) {
			on.Needed = append(on.Needed, gw.Unmap())
		}
		if isDefault(r.Dst) {
			continue
		}
		p, ok := prefix(r.Dst)
		if !ok {
			continue
		}
		n := tunnel.Network{Prefix: p, Interface: l.Name}
		// The kernel makes a route for each address of an interface: the
		// network this computer is directly on. Nobody is on one that is
		// down, such as a container network without containers: only the
		// very same route is then in the way.
		if r.Protocol == unix.RTPROT_KERNEL && l.OperState != netlink.OperDown && l.OperState != netlink.OperLowerLayerDown {
			on.Local = append(on.Local, n)
		} else {
			on.Other = append(on.Other, n)
		}
	}
	servers, err := nameServers(ctx, except)
	if err != nil {
		return on, fmt.Errorf("read the name servers: %w", err)
	}
	for _, a := range servers {
		if a.Is4() && !a.IsLoopback() {
			on.Needed = append(on.Needed, a)
		}
	}
	return on, nil
}

// serverAddress reads a name server as resolvectl shows it:
// address[:port][%interface][#name].
func serverAddress(s string) netip.Addr {
	s, _, _ = strings.Cut(s, "#")
	s, _, _ = strings.Cut(s, "%")
	if a, err := netip.ParseAddr(s); err == nil {
		return a
	}
	p, _ := netip.ParseAddrPort(s)
	return p.Addr()
}

// global stands for the name servers and domains of no link.
const global = "Global:"

// perLink reads the output of "resolvectl dns" and "resolvectl domain":
// "Global: a b" and "Link 3 (tun0): c", with long lists going on in the
// next line. Those of no link are under global.
func perLink(out string) map[string][]string {
	links, now := map[string][]string{}, global
	for line := range strings.Lines(out) {
		if rest, ok := strings.CutPrefix(line, global); ok {
			now, line = global, rest
		} else if rest, ok := strings.CutPrefix(line, "Link "); ok {
			if _, rest, ok = strings.Cut(rest, "("); !ok {
				continue
			}
			if now, line, ok = strings.Cut(rest, "):"); !ok {
				continue
			}
		}
		links[now] = append(links[now], strings.Fields(line)...)
	}
	return links
}

func isDefault(n *net.IPNet) bool {
	if n == nil {
		return true
	}
	ones, _ := n.Mask.Size()
	return ones == 0
}

func prefix(n *net.IPNet) (netip.Prefix, bool) {
	a, ok := netip.AddrFromSlice(n.IP)
	ones, _ := n.Mask.Size()
	p := netip.PrefixFrom(a.Unmap(), ones)
	return p.Masked(), ok && p.IsValid()
}

// nameServers are all this computer may ask: those systemd-resolved has for
// its other connections, and those of the file programs read when somebody
// else writes it. The tunnel's own is in neither.
func nameServers(ctx context.Context, except string) ([]netip.Addr, error) {
	var out []netip.Addr
	resolved, err := os.Stat(resolvedServers)
	if err == nil {
		list, err := tool(ctx, "resolvectl", "dns")
		switch {
		case errors.Is(err, exec.ErrNotFound):
			// Then nothing told it of the tunnel's either.
			out = append(out, serversOf(resolvedServers)...)
		case err != nil:
			return nil, err
		}
		for link, servers := range perLink(list) {
			// Of the name of the tunnel there is no other interface: Open
			// refuses it. It can be one that has just gone.
			if link == except || link == interfaceName {
				continue
			}
			for _, s := range servers {
				out = append(out, serverAddress(s))
			}
		}
	}
	if used, err := os.Stat(resolvConf); err == nil && (resolved == nil || !os.SameFile(used, resolved)) {
		out = append(out, serversOf(resolvConf)...)
	}
	for _, f := range forwarderServers {
		out = append(out, serversOf(f)...)
	}
	return out, nil
}

// serversOf are the name servers of a file in resolv.conf's format.
func serversOf(file string) []netip.Addr {
	b, err := os.ReadFile(file)
	if err != nil {
		return nil
	}
	var out []netip.Addr
	for line := range strings.Lines(string(b)) {
		if w := strings.Fields(line); len(w) >= 2 && w[0] == "nameserver" {
			if a, err := netip.ParseAddr(w[1]); err == nil {
				out = append(out, a)
			}
		}
	}
	return out
}

func (linux) Open(mtu int) (Link, error) {
	// Another program's: CreateTUN would fail and leave a file open.
	if _, err := netlink.LinkByName(interfaceName); err == nil {
		return nil, fmt.Errorf("there is a network interface %s already", interfaceName)
	}
	dev, err := tun.CreateTUN(interfaceName, mtu)
	if err != nil {
		return nil, err
	}
	name, err := dev.Name()
	if err == nil {
		var l netlink.Link
		if l, err = netlink.LinkByName(name); err == nil {
			return &linuxLink{dev: dev, link: l, name: name}, nil
		}
	}
	_ = dev.Close()
	return nil, err
}

// linuxLink is a tun interface. It is not persistent: the kernel removes it
// with its addresses and routes when the service ends in any way, and
// systemd-resolved then forgets its names.
type linuxLink struct {
	dev    tun.Device
	link   netlink.Link
	name   string
	routes []netip.Prefix
}

func (l *linuxLink) Name() string       { return l.name }
func (l *linuxLink) Device() tun.Device { return l.dev }
func (l *linuxLink) Close() error       { return nil }

func ipNet(p netip.Prefix) *net.IPNet {
	return &net.IPNet{IP: p.Addr().AsSlice(), Mask: net.CIDRMask(p.Bits(), p.Addr().BitLen())}
}

func (l *linuxLink) Up(address netip.Addr) error {
	if err := netlink.AddrAdd(l.link, &netlink.Addr{IPNet: ipNet(netip.PrefixFrom(address, 32))}); err != nil {
		return err
	}
	return netlink.LinkSetUp(l.link)
}

func (l *linuxLink) SetRoutes(routes []netip.Prefix) error {
	route := func(p netip.Prefix) *netlink.Route {
		return &netlink.Route{LinkIndex: l.link.Attrs().Index, Dst: ipNet(p), Scope: netlink.SCOPE_LINK, Protocol: routeProtocol}
	}
	for _, p := range l.routes {
		if !slices.Contains(routes, p) {
			if err := netlink.RouteDel(route(p)); err != nil && !errors.Is(err, unix.ESRCH) {
				return fmt.Errorf("%s: %w", p, err)
			}
		}
	}
	for _, p := range routes {
		if !slices.Contains(l.routes, p) {
			// Never replaces another program's route.
			if err := netlink.RouteAdd(route(p)); err != nil {
				return fmt.Errorf("%s: %w", p, err)
			}
		}
	}
	l.routes = slices.Clone(routes)
	return nil
}

// SetNames uses systemd-resolved, which keeps names per interface. A
// computer that does not ask it has no way to send only some names to the
// gateway, and its names are left alone.
func (l *linuxLink) SetNames(ctx context.Context, server netip.Addr, zones []string) (bool, error) {
	if !asksResolved() {
		return false, nil
	}
	// Two connections with the same zone would both be asked.
	if out, err := tool(ctx, "resolvectl", "domain"); err != nil || claimed(out, l.name, zones) {
		return false, err
	}
	domains := make([]string, 0, len(zones))
	for _, z := range zones {
		// "~": send this zone here, and do not add it to short names.
		domains = append(domains, "~"+z)
	}
	// The server comes last: until its zones are set, systemd-resolved would
	// ask it for every name.
	for _, args := range [][]string{
		append([]string{"domain", l.name}, domains...),
		{"default-route", l.name, "false"},
		// The gateway signs nothing and speaks no TLS; a computer that asks
		// for either everywhere would refuse its answers.
		{"dnssec", l.name, "no"},
		{"dnsovertls", l.name, "no"},
		{"llmnr", l.name, "no"},
		{"mdns", l.name, "no"},
		{"dns", l.name, server.String()},
	} {
		if _, err := tool(ctx, "resolvectl", args...); err != nil {
			if errors.Is(err, exec.ErrNotFound) {
				return false, nil
			}
			return false, err
		}
	}
	return true, nil
}

// claimed says whether another connection has one of the zones, from the
// output of "resolvectl domain".
func claimed(out, except string, zones []string) bool {
	for link, domains := range perLink(out) {
		if link != except && slices.ContainsFunc(domains, func(d string) bool {
			return slices.Contains(zones, strings.ToLower(strings.Trim(d, "~.")))
		}) {
			return true
		}
	}
	return false
}

// asksResolved: programs here ask systemd-resolved, through its address or
// the name service switch.
func asksResolved() bool {
	if !isFile("/usr/bin/resolvectl") && !isFile("/bin/resolvectl") {
		return false
	}
	if _, err := os.Stat("/run/systemd/resolve/stub-resolv.conf"); err != nil {
		return false
	}
	if b, err := os.ReadFile("/etc/resolv.conf"); err == nil {
		for line := range strings.Lines(string(b)) {
			if w := strings.Fields(line); len(w) >= 2 && w[0] == "nameserver" && (w[1] == "127.0.0.53" || w[1] == "127.0.0.54") {
				return true
			}
		}
	}
	if b, err := os.ReadFile("/etc/nsswitch.conf"); err == nil {
		for line := range strings.Lines(string(b)) {
			if w := strings.Fields(line); len(w) > 1 && w[0] == "hosts:" && slices.Contains(w, "resolve") {
				return true
			}
		}
	}
	return false
}

func ownedBy(st os.FileInfo) uint32 {
	if s, ok := st.Sys().(*syscall.Stat_t); ok {
		return s.Uid
	}
	return ^uint32(0)
}

// NamesHere says whether programs of this computer ask the tunnel's name
// server for the zones. It needs no rights.
func NamesHere(ctx context.Context, link string, server netip.Addr, zones []string) error {
	if !asksResolved() {
		return ErrNoNames
	}
	domains, err := tool(ctx, "resolvectl", "domain")
	if err != nil {
		return err
	}
	if claimed(domains, link, zones) {
		return ErrNamesTaken
	}
	servers, err := tool(ctx, "resolvectl", "dns")
	if err != nil {
		return err
	}
	if !setHere(domains, servers, link, server, zones) {
		return ErrNamesLost
	}
	// A name nobody has and nobody asked for before: the answer that there
	// is none comes from the gateway, by the way set up above, and from
	// nobody else when the tunnel goes away now. resolvectl works also where
	// systemd-resolved has no address.
	_, err = tool(ctx, "resolvectl", "query", "--legend=no", "-4", "--interface="+link, fmt.Sprintf("kube-dc-vpn-check-%08x.%s", rand.Uint32(), zones[0]))
	if err == nil || strings.Contains(err.Error(), "not found") {
		return nil
	}
	return errors.New("this computer's resolver gets no answer")
}

// WayTo is the interface this computer sends to an address through, with
// every routing table and rule counted.
func WayTo(to netip.Addr) (string, error) {
	routes, err := netlink.RouteGet(to.AsSlice())
	if err != nil {
		return "", err
	}
	if len(routes) == 0 {
		return "", errors.New("no route")
	}
	l, err := netlink.LinkByIndex(routes[0].LinkIndex)
	if err != nil {
		return "", err
	}
	return l.Attrs().Name, nil
}

// through keeps a socket on one interface. A kernel that lets only an
// administrator say so leaves it to the routes.
func through(link string) func(network, address string, c syscall.RawConn) error {
	return func(_, _ string, c syscall.RawConn) error {
		var berr error
		if err := c.Control(func(fd uintptr) { berr = unix.BindToDevice(int(fd), link) }); err != nil {
			return err
		}
		if errors.Is(berr, unix.EPERM) {
			return nil
		}
		return berr
	}
}

func setHere(domains, servers, link string, server netip.Addr, zones []string) bool {
	// Another server on the same interface would be asked too.
	own := perLink(servers)[link]
	return len(own) == 1 && serverAddress(own[0]) == server &&
		!slices.ContainsFunc(zones, func(z string) bool { return !claimed(domains, "", []string{z}) })
}
