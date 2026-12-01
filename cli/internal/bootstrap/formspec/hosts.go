package formspec

import (
	"fmt"
	"sort"
	"strings"

	"github.com/shalb/kube-dc/cli/internal/bootstrap/clusterinit"
)

// HostTarget is one host as discovery reads it: the form's answers for that
// node, with the device path discovery expects. It carries the fields of
// setup.Host the form decides; a front end adds what discovery itself needs.
type HostTarget struct {
	ID                string
	SSHAlias          string
	Role              string
	Primary           bool
	HostKeySHA256     string
	ManagementAddress string
	// NIC is the node's interface override, or the default interface.
	NIC string
	// Disk is "/dev/<device>" of the node's first selected storage device,
	// or "" when the node gives none.
	Disk string
}

// HostTarget returns the discovery view of node. The primary is the node
// named by HostID; any other name is an agent with its SSH target and pin
// from the other-host fields.
func (s *State) HostTarget(node string) HostTarget {
	h := HostTarget{ID: s.HostID, SSHAlias: s.SSHHost, Role: "server", Primary: true, HostKeySHA256: s.HostKeySHA256, ManagementAddress: s.ManagementAddress, NIC: s.NetInterface}
	if node != s.HostID {
		targets, _ := clusterinit.ParseSetPairs(splitComma(s.NodeSSHHosts))
		keys, _ := clusterinit.ParseSetPairs(splitComma(s.NodeSSHHostKeys))
		h = HostTarget{ID: node, SSHAlias: targets[node], HostKeySHA256: keys[node], Role: "agent", NIC: s.NetInterface}
	}
	for _, pair := range splitComma(s.NodeNICs) {
		node, nic, ok := strings.Cut(pair, "=")
		if ok && node == h.ID {
			h.NIC = nic
		}
	}

	if s.OSMode == string(clusterinit.RookCephLocal) && s.OSDNode == h.ID {
		h.Disk = "/dev/" + strings.TrimPrefix(nonEmpty(s.OSDDevice, "loop0"), "/dev/")
	}
	if s.OSMode == string(clusterinit.RookCephMultiNode) {
		for _, pair := range s.CephNodes {
			node, disk, ok := strings.Cut(pair, "=")
			if ok && node == h.ID {
				h.Disk = "/dev/" + strings.TrimPrefix(strings.Split(disk, ",")[0], "/dev/")
			}
		}
	}
	return h
}

// KVMRequired reports whether discovery must find /dev/kvm.
func (s *State) KVMRequired() bool { return !s.NoKubeVirt && !s.AllowNoKubevirtEligible }

// HostTargets lists every host the form names, sorted by name: the primary,
// the other SSH targets, and every node that has an interface override or a
// storage assignment, even without an SSH target, so that discovery and the
// handoff gate cannot silently omit a selected storage server.
func (s *State) HostTargets() ([]HostTarget, error) {
	if s.HostID == "" || s.SSHHost == "" {
		return nil, fmt.Errorf("Enter the primary node name and SSH host first.")
	}
	names, err := s.hostNames()
	if err != nil {
		return nil, err
	}
	if len(names) > 32 {
		return nil, fmt.Errorf("Inspect at most 32 hosts in one discovery run.")
	}
	sort.Strings(names)
	var targets []HostTarget
	for _, node := range names {
		if err := clusterinit.ValidateK8sNodeNameField(node); err != nil {
			return nil, err
		}
		targets = append(targets, s.HostTarget(node))
	}
	return targets, nil
}

// hostNames returns the primary and every other node the form names, the
// primary first and the others in the order the form names them: SSH
// targets, interface overrides, the local OSD node, multi-node storage
// servers, then monitor nodes.
func (s *State) hostNames() ([]string, error) {
	targets, err := clusterinit.ParseSetPairs(splitComma(s.NodeSSHHosts))
	if err != nil {
		return nil, err
	}
	if _, err := clusterinit.ParseSetPairs(splitComma(s.NodeSSHHostKeys)); err != nil {
		return nil, err
	}
	if _, err := clusterinit.ParseSetPairs(splitComma(s.NodeNICs)); err != nil {
		return nil, err
	}
	names := []string{s.HostID}
	seen := map[string]bool{s.HostID: true}
	add := func(node string) {
		if !seen[node] {
			seen[node] = true
			names = append(names, node)
		}
	}
	for _, pair := range splitComma(s.NodeSSHHosts) {
		node, _, _ := strings.Cut(pair, "=")
		if _, ok := targets[strings.TrimSpace(node)]; ok {
			add(strings.TrimSpace(node))
		}
	}
	for _, pair := range splitComma(s.NodeNICs) {
		node, _, _ := strings.Cut(pair, "=")
		add(strings.TrimSpace(node))
	}
	if s.OSMode == string(clusterinit.RookCephLocal) && s.OSDNode != "" {
		add(s.OSDNode)
	}
	if s.OSMode == string(clusterinit.RookCephMultiNode) {
		for _, pair := range s.CephNodes {
			if node, _, ok := strings.Cut(pair, "="); ok {
				add(node)
			}
		}
		for _, node := range splitComma(s.CephMonNodes) {
			add(node)
		}
	}
	return names, nil
}

func nonEmpty(value, fallback string) string {
	if value == "" {
		return fallback
	}
	return value
}
