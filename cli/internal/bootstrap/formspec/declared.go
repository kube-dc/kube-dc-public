package formspec

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"unicode"

	"github.com/shalb/kube-dc/cli/internal/bootstrap/clusterinit"
)

// Host is one server as the form declares it, in a list a front end can show
// as rows. The form holds the primary server as fields (Basics and Hosts) and
// every other server as entries of comma-separated NODE=VALUE fields; this is
// the same data, host by host.
//
// What the form cannot say, a Host cannot either:
//   - Only the primary is a server. Every other host is an agent; the form has
//     no role per host.
//   - Only the primary has a management address.
//   - NIC is the host's interface override. Empty means the default interface
//     (Network), not "no interface".
//   - Disk is the form's own device text: the device list of a multi-node
//     storage server ("sdb,sdc"), or the local OSD's device (loop0 for the
//     evaluation file). It is empty when the storage layout uses no host disk.
//   - A host named only by Monitor nodes has no other setting, and it stays in
//     the list for as long as Monitor nodes names it.
//   - The primary's ID is its node name, which the form allows to be empty
//     while the SSH target is being entered.
type Host struct {
	ID                string
	SSHTarget         string
	Primary           bool
	ManagementAddress string
	NIC               string
	Disk              string
	Ingress           bool
	HostKeySHA256     string
}

// RoleServer and RoleAgent are the parts a Host plays; see Host.
const (
	RoleServer = "server"
	RoleAgent  = "agent"
)

// Role is the host's part in the cluster.
func (h Host) Role() string {
	if h.Primary {
		return RoleServer
	}
	return RoleAgent
}

// HostError is a host the form cannot hold. Field names the Host member at
// fault ("id", "sshTarget", "managementAddress", "nic", "disk", "ingress",
// "hostKeySHA256", "role") and Index the host in the list given, or -1.
type HostError struct {
	Index   int
	Field   string
	Host    string
	Message string
}

func (e *HostError) Error() string {
	if e.Index < 0 {
		return e.Message
	}
	return fmt.Sprintf("hosts[%d].%s (host %q): %s", e.Index, e.Field, e.Host, e.Message)
}

// DeclaredHosts lists the hosts of the form: the primary first, then the
// hosts with an SSH target in the order the form names them, then the
// others by name. The primary is listed when any of its fields is set;
// another node is listed when the form holds something for it: an SSH
// target, an interface, a disk, the local OSD, or a monitor role. An entry
// without a value (NODE= in a NODE=VALUE field) holds nothing and lists no
// host.
func (s *State) DeclaredHosts() []Host {
	names, err := s.hostNames()
	if err != nil {
		// A malformed NODE=VALUE field: list the primary only. Its field
		// error is reported with the field.
		names = []string{s.HostID}
	}
	targets, _ := clusterinit.ParseSetPairs(splitComma(s.NodeSSHHosts))
	keys, _ := clusterinit.ParseSetPairs(splitComma(s.NodeSSHHostKeys))
	nics, _ := clusterinit.ParseSetPairs(splitComma(s.NodeNICs))
	ingress := map[string]bool{}
	for _, node := range splitComma(s.IngressNodes) {
		ingress[node] = true
	}
	monitors := s.monitorNodes()
	var withTarget, others []Host
	var primary []Host
	for i, node := range names {
		h := Host{ID: node, SSHTarget: targets[node], HostKeySHA256: keys[node], NIC: nics[node], Disk: s.hostDisk(node), Ingress: ingress[node]}
		if i == 0 {
			if s.HostID == "" && s.SSHHost == "" && s.HostKeySHA256 == "" && s.ManagementAddress == "" {
				continue
			}
			h.Primary, h.SSHTarget, h.HostKeySHA256, h.ManagementAddress = true, s.SSHHost, s.HostKeySHA256, s.ManagementAddress
			if node == "" {
				h.NIC, h.Disk, h.Ingress = "", "", false
			}
			primary = append(primary, h)
			continue
		}
		switch {
		case h.SSHTarget != "":
			withTarget = append(withTarget, h)
		case h.NIC != "" || h.Disk != "" || monitors[node] || s.isLocalOSD(node):
			others = append(others, h)
		}
	}
	slices.SortFunc(others, func(a, b Host) int { return strings.Compare(a.ID, b.ID) })
	return append(append(primary, withTarget...), others...)
}

// NormalizedHosts is the list DeclaredHosts returns once SetDeclaredHosts
// has accepted hosts: the primary first, then the hosts with an SSH target
// in the order given, then the others by name. Pins are as SetDeclaredHosts
// keeps them, so an empty HostKeySHA256 shows the kept pin; kept is that
// pin per host ID.
func NormalizedHosts(hosts []Host, kept map[string]string) []Host {
	var primary, withTarget, others []Host
	for _, h := range hosts {
		h.HostKeySHA256 = kept[h.ID]
		switch {
		case h.Primary:
			primary = append(primary, h)
		case h.SSHTarget != "":
			withTarget = append(withTarget, h)
		default:
			others = append(others, h)
		}
	}
	slices.SortFunc(others, func(a, b Host) int { return strings.Compare(a.ID, b.ID) })
	return append(append(primary, withTarget...), others...)
}

// monitorNodes are the nodes Monitor nodes names while it applies.
func (s *State) monitorNodes() map[string]bool {
	out := map[string]bool{}
	if s.OSMode == string(clusterinit.RookCephMultiNode) {
		for _, node := range splitComma(s.CephMonNodes) {
			out[node] = true
		}
	}
	return out
}

// isLocalOSD reports whether node holds the local OSD.
func (s *State) isLocalOSD(node string) bool {
	return node != "" && s.OSMode == string(clusterinit.RookCephLocal) && s.OSDNode == node
}

// hostDisk is the form's device text for node.
func (s *State) hostDisk(node string) string {
	if node == "" {
		return ""
	}
	switch s.OSMode {
	case string(clusterinit.RookCephLocal):
		if s.OSDNode == node {
			return s.OSDDevice
		}
	case string(clusterinit.RookCephMultiNode):
		return s.StorageDevices()[node]
	}
	return ""
}

// SetDeclaredHosts replaces the hosts of the form with hosts, all or
// nothing: on an error the State is unchanged.
//
// A pin is kept only for a host whose ID and SSH target are unchanged; a
// host's HostKeySHA256 must be empty or that kept pin, because pins are set
// by trusting a host, not by declaring it. A part of the form a host list
// does not change keeps its text, so declaring the same hosts again changes
// nothing.
func (s *State) SetDeclaredHosts(hosts []Host) error {
	next := s.Clone()
	if err := next.setDeclaredHosts(s, hosts); err != nil {
		return err
	}
	*s = *next
	return nil
}

func (s *State) setDeclaredHosts(old *State, hosts []Host) error {
	fail := func(i int, field, format string, args ...any) error {
		e := &HostError{Index: i, Field: field, Message: fmt.Sprintf(format, args...)}
		if i >= 0 && i < len(hosts) {
			e.Host = hosts[i].ID
		}
		return e
	}
	before := map[string]Host{}
	for _, h := range old.DeclaredHosts() {
		before[h.ID] = h
	}
	hosts = slices.Clone(hosts)
	primary := -1
	seen := map[string]bool{}
	for i, h := range hosts {
		for _, member := range []struct{ name, value string }{{"id", h.ID}, {"sshTarget", h.SSHTarget}, {"managementAddress", h.ManagementAddress}, {"nic", h.NIC}} {
			if strings.ContainsAny(member.value, ",= ") || strings.IndexFunc(member.value, unicode.IsControl) >= 0 {
				return fail(i, member.name, "cannot contain commas, equals signs, spaces or control characters")
			}
		}
		if strings.ContainsAny(h.Disk, "= ") || strings.IndexFunc(h.Disk, unicode.IsControl) >= 0 {
			return fail(i, "disk", "a device list cannot contain equals signs, spaces or control characters")
		}
		if strings.IndexFunc(h.HostKeySHA256, unicode.IsControl) >= 0 {
			return fail(i, "hostKeySHA256", "cannot contain control characters")
		}
		if h.Primary {
			if primary >= 0 {
				return fail(i, "role", "the form has one server, the primary; every other host is an agent")
			}
			primary = i
		} else if h.ManagementAddress != "" {
			return fail(i, "managementAddress", "the form holds a management address for the primary only")
		}
		if h.ID == "" {
			if !h.Primary {
				return fail(i, "id", "a host other than the primary needs its node name")
			}
			if h.NIC != "" || h.Disk != "" || h.Ingress {
				return fail(i, "id", "enter the primary's node name before assigning its interface, disk or ingress")
			}
		} else if err := clusterinit.ValidateK8sNodeNameField(h.ID); err != nil {
			return fail(i, "id", "%v", err)
		}
		if seen[h.ID] {
			return fail(i, "id", "host %s is declared twice", h.ID)
		}
		seen[h.ID] = true
		if h.Primary && h.ManagementAddress != "" {
			if err := clusterinit.ValidateNodeIPField(h.ManagementAddress); err != nil {
				return fail(i, "managementAddress", "%v", err)
			}
		}
		kept := ""
		if prev, ok := before[h.ID]; ok && prev.SSHTarget == h.SSHTarget {
			kept = prev.HostKeySHA256
		}
		if h.HostKeySHA256 != "" && h.HostKeySHA256 != kept {
			return fail(i, "hostKeySHA256", "a host key is pinned by trusting the host, not by declaring it")
		}
		hosts[i].HostKeySHA256 = kept
	}
	// A node named by Monitor nodes is listed for as long as it is named.
	monitors := s.monitorNodes()
	for _, node := range slices.Sorted(maps.Keys(monitors)) {
		if !seen[node] {
			return fail(-1, "id", "host %s is a monitor node; change Storage, Monitor nodes first", node)
		}
	}
	// The form holds another host only through its SSH target, interface,
	// disk, monitor role, or the local OSD while its device stays empty; a
	// host with none of them would vanish from the list.
	localOSD := ""
	if s.OSMode == string(clusterinit.RookCephLocal) && s.OSDDevice == "" {
		localOSD = s.OSDNode
	}
	for i, h := range hosts {
		if h.Primary {
			if h.ID == "" && h.SSHTarget == "" && h.ManagementAddress == "" && h.HostKeySHA256 == "" {
				return fail(i, "id", "a primary with no node name, SSH target or management address declares nothing; leave it out")
			}
			continue
		}
		if h.SSHTarget == "" && h.NIC == "" && h.Disk == "" && !monitors[h.ID] && h.ID != localOSD {
			return fail(i, "sshTarget", "host %s needs an SSH target, an interface or a disk for the form to hold it", h.ID)
		}
	}

	// The primary.
	s.HostID, s.SSHHost, s.HostKeySHA256, s.ManagementAddress = "", "", "", ""
	if primary >= 0 {
		h := hosts[primary]
		s.HostID, s.SSHHost, s.HostKeySHA256, s.ManagementAddress = h.ID, h.SSHTarget, h.HostKeySHA256, h.ManagementAddress
	}

	// The other hosts' SSH targets and pins, in the order given.
	var targets, pins []string
	for _, h := range hosts {
		if h.Primary {
			continue
		}
		if h.SSHTarget != "" {
			targets = append(targets, h.ID+"="+h.SSHTarget)
		}
		if h.HostKeySHA256 != "" {
			pins = append(pins, h.ID+"="+h.HostKeySHA256)
		}
	}
	if err := clusterinit.ValidateInputSpec(map[string]string{clusterinit.KeyNodeSSHHosts: strings.Join(targets, ",")}); err != nil {
		return fail(-1, "sshTarget", "%v", err)
	}
	keepText(&s.NodeSSHHosts, targets)
	keepText(&s.NodeSSHHostKeys, pins)

	// Interface overrides.
	nics := map[string]string{}
	for i, h := range hosts {
		if h.NIC == "" {
			continue
		}
		if err := clusterinit.ValidateInputSpec(map[string]string{clusterinit.KeyNodeNICs: h.ID + "=" + h.NIC}); err != nil {
			return fail(i, "nic", "%v", err)
		}
		nics[h.ID] = h.NIC
	}
	if !sameOverrides(s.NodeNICs, nics, seen) {
		s.NodeNICs = ""
		for _, node := range slices.Sorted(maps.Keys(nics)) {
			if err := s.SetNodeInterface(node, nics[node]); err != nil {
				return fail(-1, "nic", "%v", err)
			}
		}
	}

	// Storage disks.
	disks := map[string]string{}
	for i, h := range hosts {
		if h.Disk == "" {
			continue
		}
		switch s.OSMode {
		case string(clusterinit.RookCephMultiNode):
			if err := clusterinit.ValidateDeviceListField(h.Disk); err != nil {
				return fail(i, "disk", "%v", err)
			}
		case string(clusterinit.RookCephLocal):
			if err := clusterinit.ValidateDeviceNameField(h.Disk); err != nil {
				return fail(i, "disk", "%v", err)
			}
			if len(disks) > 0 {
				return fail(i, "disk", "local storage uses one disk on one host")
			}
		default:
			return fail(i, "disk", "the selected object storage uses no host disk")
		}
		disks[h.ID] = h.Disk
	}
	// A storage assignment of a node that is no longer declared goes with
	// it, also one without a device, which no disk map shows. Only the
	// selected layout's assignments name hosts.
	switch s.OSMode {
	case string(clusterinit.RookCephMultiNode):
		kept := s.CephNodes[:0:0]
		for _, pair := range s.CephNodes {
			if node, _, ok := strings.Cut(pair, "="); ok && !seen[node] {
				continue
			}
			kept = append(kept, pair)
		}
		if len(kept) != len(s.CephNodes) {
			s.CephNodes = kept
		}
	case string(clusterinit.RookCephLocal):
		if s.OSDNode != "" && !seen[s.OSDNode] {
			s.OSDNode, s.OSDDevice = "", ""
		}
	}
	switch s.OSMode {
	case string(clusterinit.RookCephMultiNode):
		if !maps.Equal(s.StorageDevices(), disks) {
			s.CephNodes = nil
			for _, node := range slices.Sorted(maps.Keys(disks)) {
				if err := s.SetStorageDevice(node, disks[node]); err != nil {
					return fail(-1, "disk", "%v", err)
				}
			}
		}
	case string(clusterinit.RookCephLocal):
		current := map[string]string{}
		if s.OSDNode != "" && s.OSDDevice != "" {
			current[s.OSDNode] = s.OSDDevice
		}
		if !maps.Equal(current, disks) {
			s.OSDNode, s.OSDDevice = "", ""
			for node, device := range disks {
				s.OSDNode, s.OSDDevice = node, device
			}
		}
	}

	// Ingress. Names that never were declared hosts are kept; a host that
	// is no longer declared stops being an ingress node.
	var ingress []string
	for _, node := range splitComma(s.IngressNodes) {
		if _, declared := before[node]; !seen[node] && !declared {
			ingress = append(ingress, node)
		}
	}
	for _, h := range hosts {
		if h.Ingress {
			ingress = append(ingress, h.ID)
		}
	}
	if !sameSet(splitComma(s.IngressNodes), ingress) {
		s.IngressNodes = strings.Join(ingress, ",")
	}

	// The form must now list exactly these hosts. A host it cannot hold as
	// given is refused, never changed or dropped in silence.
	kept := map[string]string{}
	for _, h := range hosts {
		kept[h.ID] = h.HostKeySHA256
	}
	want, got := NormalizedHosts(hosts, kept), s.DeclaredHosts()
	for i := range max(len(want), len(got)) {
		switch {
		case i >= len(got):
			return fail(indexOf(hosts, want[i].ID), "id", "the form cannot hold host %s as given", want[i].ID)
		case i >= len(want) || got[i] != want[i]:
			id := got[i].ID
			if i < len(want) {
				id = want[i].ID
			}
			return fail(indexOf(hosts, id), "id", "the form cannot hold host %s as given", id)
		}
	}
	return nil
}

func indexOf(hosts []Host, id string) int {
	for i, h := range hosts {
		if h.ID == id {
			return i
		}
	}
	return -1
}

// sameOverrides reports whether the interface overrides text already says
// nics: the same values, entries without a value aside, and no entry for a
// node that is not declared.
func sameOverrides(text string, nics map[string]string, seen map[string]bool) bool {
	current, err := clusterinit.ParseSetPairs(splitComma(text))
	if err != nil {
		return false
	}
	for node, nic := range current {
		if !seen[node] {
			return false
		}
		if nic == "" {
			delete(current, node)
		}
	}
	return maps.Equal(current, nics)
}

// keepText rewrites a NODE=VALUE field only when its pairs change.
func keepText(field *string, pairs []string) {
	current, err := clusterinit.ParseSetPairs(splitComma(*field))
	wanted, _ := clusterinit.ParseSetPairs(pairs)
	if err == nil && maps.Equal(current, wanted) && slices.Equal(pairKeys(splitComma(*field)), pairKeys(pairs)) {
		return
	}
	*field = strings.Join(pairs, ",")
}

// pairKeys are the keys of NODE=VALUE pairs, in order.
func pairKeys(pairs []string) []string {
	var keys []string
	for _, p := range pairs {
		k, _, _ := strings.Cut(p, "=")
		keys = append(keys, strings.TrimSpace(k))
	}
	return keys
}

func sameSet(a, b []string) bool {
	as, bs := map[string]bool{}, map[string]bool{}
	for _, v := range a {
		as[v] = true
	}
	for _, v := range b {
		bs[v] = true
	}
	return maps.Equal(as, bs)
}

// Reasons PinHostKey refuses a pin.
var (
	// ErrHostNotDeclared: the form declares no host with that ID.
	ErrHostNotDeclared = errors.New("the form declares no such host")
	// ErrHostTargetChanged: the host's SSH target is not the one the key
	// was confirmed for, or it has none.
	ErrHostTargetChanged = errors.New("the host's SSH target is not the one the key was confirmed for")
	// ErrHostKeyPinned: the host already has another pinned key. A pin is
	// never replaced: the host is declared again without it first.
	ErrHostKeyPinned = errors.New("the host already has another pinned host key")
)

// PinHostKey pins fingerprint for the declared host id, whose SSH target
// must be sshTarget: the key a person confirmed for that target. fingerprint
// is what the installer's host-key field takes (NormalizeSSHHostKeyInput): a
// SHA256 fingerprint, or one SSH server public-key line copied from a
// trusted console, which is pinned as its fingerprint. Pinning the key a host
// already has changes nothing; a host with another pin is refused with
// ErrHostKeyPinned and keeps its pin. On an error the State is unchanged.
func (s *State) PinHostKey(id, sshTarget, fingerprint string) error {
	var host *Host
	for _, h := range s.DeclaredHosts() {
		if h.ID == id {
			host = &h
			break
		}
	}
	switch {
	case host == nil:
		return ErrHostNotDeclared
	case host.SSHTarget == "" || host.SSHTarget != sshTarget:
		return ErrHostTargetChanged
	}
	fingerprint, err := clusterinit.NormalizeSSHHostKeyInput(fingerprint)
	if err != nil || fingerprint == "" {
		return fmt.Errorf("enter a SHA256: fingerprint or one SSH server public-key line")
	}
	switch host.HostKeySHA256 {
	case fingerprint:
		return nil
	case "":
	default:
		return ErrHostKeyPinned
	}
	if host.Primary {
		s.HostKeySHA256 = fingerprint
		return nil
	}
	// An entry of this node without a value holds no pin and gives way.
	var next []string
	for _, pair := range splitComma(s.NodeSSHHostKeys) {
		if node, _, _ := strings.Cut(pair, "="); strings.TrimSpace(node) != id {
			next = append(next, pair)
		}
	}
	next = append(next, id+"="+fingerprint)
	if _, err := clusterinit.ParseSetPairs(next); err != nil {
		return fmt.Errorf("the other hosts' keys cannot hold the pin: %w", err)
	}
	s.NodeSSHHostKeys = strings.Join(next, ",")
	return nil
}

// UnpinHostKeys removes every host-key pin of s that keep refuses and returns
// them, the primary's first, then the other hosts' in the order the form
// holds them. Each is given as a Host with its ID, SSH target (empty when the
// form gives the node none), Primary and the pin as the form holds it. An
// entry without a value holds no pin and is kept. The SSH targets, and
// everything else, are unchanged; the settings snapshot (RetainedInputs)
// follows the pins.
func (s *State) UnpinHostKeys(keep func(Host) bool) []Host {
	var out []Host
	if pin := strings.TrimSpace(s.HostKeySHA256); pin != "" {
		h := Host{ID: s.HostID, SSHTarget: s.SSHHost, Primary: true, HostKeySHA256: pin}
		if !keep(h) {
			out = append(out, h)
			s.HostKeySHA256 = ""
		}
	}
	targets, _ := clusterinit.ParseSetPairs(splitComma(s.NodeSSHHosts))
	var kept []string
	for _, pair := range splitComma(s.NodeSSHHostKeys) {
		node, pin, _ := strings.Cut(pair, "=")
		h := Host{ID: strings.TrimSpace(node), SSHTarget: targets[strings.TrimSpace(node)], HostKeySHA256: strings.TrimSpace(pin)}
		if h.HostKeySHA256 == "" || keep(h) {
			kept = append(kept, pair)
			continue
		}
		out = append(out, h)
	}
	if len(out) > 0 {
		s.NodeSSHHostKeys = strings.Join(kept, ",")
		// The settings snapshot the form keeps must not hold a pin the form
		// no longer does; Apply overrides it, but nothing should read it.
		for key, v := range map[string]string{clusterinit.KeySSHHostKeySHA256: s.HostKeySHA256, clusterinit.KeyNodeSSHHostKeys: s.NodeSSHHostKeys} {
			if _, ok := s.RetainedInputs[key]; ok {
				s.setRetainedInput(key, v)
			}
		}
	}
	return out
}
