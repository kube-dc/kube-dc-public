package formspec

import (
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/shalb/kube-dc/cli/internal/bootstrap/clusterinit"
)

// ErrStorageNeedsMigration refuses an object-storage layout change outside a
// fresh install.
var ErrStorageNeedsMigration = errors.New("Storage changes require a separate migration for adopt or resume.")

// ErrNoRawStorage refuses a disk assignment while the storage layout uses no
// raw disk.
var ErrNoRawStorage = errors.New("Choose local or multi-node raw Ceph storage before selecting a disk.")

// StorageLayouts are the object-storage choices of the guided form, in
// order. Their values are what StorageChoice returns.
var StorageLayouts = []Option{
	{"raw", "Server disks (default)", "Select disks per server. Default: two copies; one on a single server."},
	{"file-one", "Evaluation file", "Uses shared filesystem space on one server. No redundancy."},
	{"pvc", "Provider volumes", "Uses a StorageClass that supplies raw block volumes."},
}

// StorageReplication is the number of data copies the form shows: the
// explicit answer, or the default for the selected layout.
func (s *State) StorageReplication() string {
	if s.OSMode == string(clusterinit.RookCephLocal) {
		return "1"
	}
	if s.OSMode != string(clusterinit.RookCephMultiNode) && s.OSMode != string(clusterinit.RookCephPVC) {
		return ""
	}
	if s.CephReplicationSize != "" {
		return s.CephReplicationSize
	}
	if s.OSMode == string(clusterinit.RookCephMultiNode) && len(s.StorageDevices()) == 1 {
		return "1"
	}
	return "2"
}

// StorageDevices maps each multi-node storage server to its device list.
func (s *State) StorageDevices() map[string]string {
	devices := map[string]string{}
	for _, pair := range s.CephNodes {
		if node, device, ok := strings.Cut(pair, "="); ok && strings.TrimSpace(node) != "" && strings.TrimSpace(device) != "" {
			devices[strings.TrimSpace(node)] = strings.TrimSpace(device)
		}
	}
	return devices
}

// SetStorageDevice sets or, with an empty device, removes the device list of
// one multi-node storage server.
func (s *State) SetStorageDevice(node, device string) error {
	devices := s.StorageDevices()
	delete(devices, node)
	if device != "" {
		devices[node] = device
	}
	count := 0
	for _, selected := range devices {
		count += len(strings.Split(selected, ","))
	}
	if count > clusterinit.MaxCephSlots {
		return fmt.Errorf("Select at most %d storage devices.", clusterinit.MaxCephSlots)
	}
	names := make([]string, 0, len(devices))
	for name := range devices {
		names = append(names, name)
	}
	sort.Strings(names)
	s.CephNodes = nil
	for _, name := range names {
		s.CephNodes = append(s.CephNodes, name+"="+devices[name])
	}
	return nil
}

// StorageChoice is the guided layout the State amounts to: "raw", "file-one",
// "pvc", or "" for none of them.
func (s *State) StorageChoice() string {
	switch s.OSMode {
	case string(clusterinit.RookCephMultiNode):
		return "raw"
	case string(clusterinit.RookCephPVC):
		return "pvc"
	case string(clusterinit.RookCephLocal):
		if s.OSDDevice == "" || strings.HasPrefix(strings.TrimPrefix(s.OSDDevice, "/dev/"), "loop") {
			return "file-one"
		}
		return "raw"
	}
	return ""
}

// SelectStorageMode switches to a guided layout and resets the answers only
// the previous one used. It reports whether the State changed: selecting the
// current layout, or one that is not offered, does nothing. Outside a fresh
// install it refuses with ErrStorageNeedsMigration.
func (s *State) SelectStorageMode(id string) (bool, error) {
	if s.Mode != string(clusterinit.ModeInstall) {
		return false, ErrStorageNeedsMigration
	}
	if s.StorageChoice() == id {
		return false, nil
	}
	s.CephReplicationSize = ""
	switch id {
	case "raw":
		s.OSMode = string(clusterinit.RookCephMultiNode)
	case "file-one":
		s.OSMode = string(clusterinit.RookCephLocal)
		s.OSDNode, s.OSDDevice, s.OSDSizeGB = s.HostID, "loop0", ""
	case "pvc":
		s.OSMode = string(clusterinit.RookCephPVC)
	default:
		// Not offered. The cleared copy count stays cleared, as it always has.
		return false, nil
	}
	s.DisabledConsent = false
	return true, nil
}

// NodeDevice assigns one storage device to one node.
type NodeDevice struct{ Node, Device string }

// UseStorageLayout replaces the storage answers with a suggested mapping:
// mode, the node and device assignments, and for a file-backed local OSD
// its backing size in GiB (0 for none).
func (s *State) UseStorageLayout(mode clusterinit.RookMode, assignments []NodeDevice, backingSizeGiB int) {
	if s.OSMode != string(mode) {
		s.CephReplicationSize = ""
	}
	s.OSMode = string(mode)
	s.DisabledConsent = false
	s.CephNodes = nil
	s.OSDNode, s.OSDDevice, s.OSDSizeGB = "", "", ""
	if mode == clusterinit.RookCephLocal {
		s.OSDNode = assignments[0].Node
		s.OSDDevice = strings.TrimPrefix(assignments[0].Device, "/dev/")
		if backingSizeGiB > 0 {
			s.OSDSizeGB = strconv.Itoa(backingSizeGiB)
			if s.ExtraSets == nil {
				s.ExtraSets = map[string]string{}
			}
			s.ExtraSets["CEPH_LOCAL_OSD_BACKING_FILE"] = "/var/lib/ceph-osd-block.img"
		}
	}
	if mode == clusterinit.RookCephMultiNode {
		for _, assignment := range assignments {
			s.CephNodes = append(s.CephNodes, assignment.Node+"="+strings.TrimPrefix(assignment.Device, "/dev/"))
		}
	}
}

func sortedStorageNodes(nodes map[string][]string) []string {
	names := make([]string, 0, len(nodes))
	for node := range nodes {
		names = append(names, node)
	}
	sort.Strings(names)
	return names
}

// AssignStorageDisk gives device to node in the selected raw-disk layout: the
// local OSD, or one multi-node server's device list.
func (s *State) AssignStorageDisk(node, device string) error {
	switch s.OSMode {
	case string(clusterinit.RookCephLocal):
		s.OSDNode, s.OSDDevice = node, device
		return nil
	case string(clusterinit.RookCephMultiNode):
		return s.SetStorageDevice(node, device)
	}
	return ErrNoRawStorage
}
