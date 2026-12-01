package formspec

import (
	"strings"

	"github.com/shalb/kube-dc/cli/internal/bootstrap/clusterinit"
)

// The guided form is the one a front end shows when it can discover hosts:
// a Hosts section after Basics, a Network section built around a tenant
// network pattern and the platform access question, and a Storage section
// built around a storage layout. Its parts are below; GuidedForm lists them
// in display order.

// HostFields are the Hosts section: the primary's node name, pin and
// management address, and the other hosts' SSH targets and pins.
func HostFields() []Field {
	return []Field{
		{ID: "hosts.host-id", Section: "Hosts", Label: "Primary node name", Kind: KindText, Get: func(s *State) string { return s.HostID }, Set: assign(func(s *State, v string) { s.HostID = v }), Validate: clusterinit.ValidateK8sNodeNameField, Desc: "The Kubernetes node name for per-node NIC and disk assignments.", ConfigKey: clusterinit.KeyPrimaryNode},
		{ID: "hosts.host-key-sha256", Section: "Hosts", Label: "Primary server host key", Kind: KindText, Get: func(s *State) string { return s.HostKeySHA256 }, Set: assign(func(s *State, v string) {
			fingerprint, _ := clusterinit.NormalizeSSHHostKeyInput(v) // validated before Set
			s.HostKeySHA256 = fingerprint
		}), Validate: func(v string) error {
			_, err := clusterinit.NormalizeSSHHostKeyInput(v)
			return err
		}, Desc: "From a trusted console, paste /etc/ssh/ssh_host_ed25519_key.pub or its SHA256 fingerprint. Your ~/.ssh/id_ed25519.pub is a login key.", ConfigKey: clusterinit.KeySSHHostKeySHA256},
		{ID: "hosts.management-address", Section: "Hosts", Label: "Primary management IP", Kind: KindText, Get: func(s *State) string { return s.ManagementAddress }, Set: assign(func(s *State, v string) { s.ManagementAddress = v }), Validate: clusterinit.ValidateNodeIPField, Desc: "The address on this host used for management. Discovery does not select it."},
		{ID: "hosts.node-ssh-hosts", Section: "Hosts", Label: "Other SSH targets", Kind: KindText, Get: func(s *State) string { return s.NodeSSHHosts }, Set: assign(func(s *State, v string) { s.NodeSSHHosts = v }), Validate: func(v string) error {
			return clusterinit.ValidateInputSpec(map[string]string{clusterinit.KeyNodeSSHHosts: v})
		}, Desc: "Additional network or storage hosts: NODE=user@host, separated by commas. Each target uses strict known_hosts.", ConfigKey: clusterinit.KeyNodeSSHHosts},
		{ID: "hosts.node-ssh-host-keys", Section: "Hosts", Label: "Other host keys", Kind: KindText, Get: func(s *State) string { return s.NodeSSHHostKeys }, Set: assign(func(s *State, v string) { s.NodeSSHHostKeys = v }), Validate: func(v string) error {
			return clusterinit.ValidateInputSpec(map[string]string{clusterinit.KeyNodeSSHHostKeys: v})
		}, Desc: "SHA256 host-key pins for additional hosts: NODE=SHA256:fingerprint.", ConfigKey: clusterinit.KeyNodeSSHHostKeys},
	}
}

// GuidedNetwork is the guided Network section.
type GuidedNetwork struct {
	// Pattern is the tenant network choice, a radio field.
	Pattern Field
	// Main are the section's fields after the pattern, in order. Advanced
	// ones stay in place when shown. Per-host interface rows (Field.Host)
	// follow "Default interface".
	Main []Field
	// More are the folded settings shown after a "more settings" control.
	// All are Advanced.
	More []Field
}

// GuidedNetworkFields builds the guided Network section for s, with one
// interface row per node in nodes.
func GuidedNetworkFields(s *State, nodes []string) GuidedNetwork {
	g := GuidedNetwork{Pattern: Field{ID: "network.pattern", Section: "Network", Label: "Tenant network", Kind: KindRadio, Options: NetworkPatterns,
		Get: func(s *State) string { return s.NetworkChoice() },
		Set: func(s *State, v string) error { _, err := s.SelectNetworkPattern(v); return err }}}
	for _, f := range Fields(s) {
		if f.Section != "Network" {
			continue
		}
		if _, known := clusterinit.KnownSetting(f.Label); known {
			key := f.Label
			f.Validate = func(value string) error { return clusterinit.ValidateInputSpec(map[string]string{key: value}) }
		}
		switch f.Label {
		case "Preset", "MetalLB mode", "Per-node NIC overrides":
			continue
		case "EXT_NET_INTERFACE":
			f.Label, f.Desc = "Default interface", "Provider trunk or dedicated NIC. Existing management links require a reviewed host network design."
		case "EXT_NET_VLAN_ID":
			f.Label, f.Desc = "Cloud VLAN", "0 means untagged; otherwise enter the switch VLAN ID."
		case "KUBE_OVN_MASTER_NODES":
			f.Label, f.Desc = "Control-plane IPs", "Internal control-plane IPv4 addresses, separated by commas."
		case "Gateway nodes":
			f.Desc = "Kubernetes node names with access to the tenant external networks."
		case "Ingress nodes":
			f.Desc = "Empty uses gateway nodes. VIP ingress must run on gateway nodes."
		case "Front door":
			f.Label, f.Desc = "Platform access", "Independent of tenant networks. Node addresses, an L2 VIP, or a router-advertised BGP VIP."
			f.Options = make([]Option, len(PlatformAccessLayers))
			for i, layer := range PlatformAccessLayers {
				f.Options[i] = Option{Value: layer, Label: PlatformAccessLabels[i]}
			}
			// The guided choice clears the previous layer's knobs, so it
			// writes more than one key.
			f.ConfigKey = ""
			f.Set = func(s *State, layer string) error {
				for i, candidate := range PlatformAccessLayers {
					if candidate == layer {
						s.SelectPlatformAccess(PlatformAccessLabels[i])
					}
				}
				return nil
			}
		case "MetalLB VIP":
			f.Label, f.Desc = "Platform VIP", "An allocated spare address. Confirm availability and the return route."
		case "MetalLB L2 interface":
			f.Label, f.Desc = "VIP interface", "Host-facing VIP segment. A public OVS VLAN uses its anchor interface."
		case "EXT_PUBLIC_VLAN_ID":
			f.Label, f.Desc = "Public VLAN", "Switch tag for the public tenant pool."
		case "EXT_PUBLIC_CIDR":
			f.Label, f.Desc = "Public CIDR", "Public address range routed by your provider."
		case "EXT_PUBLIC_GATEWAY":
			f.Label, f.Desc = "Public gateway", "Upstream router on the public segment."
		case "EXT_PUBLIC_EXCLUDE_IPS_1":
			f.Label, f.Desc = "Public reserved range 1", "Reserve router, host, VIP, and anchor addresses before tenant allocation."
		case "EXT_PUBLIC_EXCLUDE_IPS_2":
			f.Label, f.Desc = "Public reserved range 2", "Additional reserved address or start..end range."
		}
		if f.Label == "Gateway type" || f.Label == "Ingress nodes" || f.Label == "BGP peer port" || f.Label == "BGP hold time" {
			f.Advanced = true
		}
		g.Main = append(g.Main, f)
		if f.Label == "Default interface" {
			for _, node := range nodes {
				g.Main = append(g.Main, Field{ID: "network.node-nic." + node, Section: "Network", Label: "Interface · " + node, Kind: KindText, Desc: "Per-server override. Empty uses Default interface.", Host: node,
					Get: func(s *State) string {
						pairs, _ := clusterinit.ParseSetPairs(splitComma(s.NodeNICs))
						return pairs[node]
					},
					Set: func(s *State, value string) error { return s.SetNodeInterface(node, value) },
					Validate: func(value string) error {
						if value == "" {
							return nil
						}
						return clusterinit.ValidateInputSpec(map[string]string{clusterinit.KeyNodeNICs: node + "=" + value})
					}})
			}
			g.Main = append(g.Main, networkSetting("network.ext-net-cidr", "Cloud CIDR", "EXT_NET_CIDR", "Tenant external address pool"), networkSetting("network.ext-net-gateway", "Cloud gateway", "EXT_NET_GATEWAY", "Upstream router on the cloud segment"))
		}
	}
	for _, spec := range []struct{ label, key, hint string }{
		{"External MTU", "EXT_NET_MTU", "Confirm the full path MTU; local link MTU is not an end-to-end test"},
		{"Cloud reserved range", "EXT_NET_EXCLUDE_IPS", "Exclude router, host, anchor, and private platform addresses"},
		{"Ingress source CIDR", "INGRESS_HOST_CIDR", "Actual source addresses used by ingress nodes to reach platform services"},
		{"Cloud anchor mapping", "EXT_NET_ANCHOR_IPS", "NODE=IP/PREFIX, separated by commas; allocate addresses before use"},
		{"Cloud anchor interface", "EXT_NET_ANCHOR_INTERFACE", "Host interface that carries the cloud anchor addresses"},
		{"Require cloud anchors", "EXT_NET_ANCHOR_REQUIRED", "true requires one reviewed anchor for every gateway node"},
		{"Node egress NAT", "EXT_NET_NODE_EGRESS_ENABLED", "Site-specific true/false; requires anchors and a reviewed upstream NAT path"},
		{"Private API VIP", "KUBE_API_INTERNAL_VIP", "Reserve in the cloud pool and add to both global allowlists"},
		{"Private API enabled", "PLATFORM_ENDPOINT_KUBE_API_ENABLED", "true/false; requires its endpoint overlay and reserved VIP"},
		{"Private ingress VIP", "ENVOY_GATEWAY_INTERNAL_VIP", "Reserve in the cloud pool; review controller and tenant reachability"},
		{"Private ingress enabled", "PLATFORM_ENDPOINT_ENVOY_GATEWAY_ENABLED", "true/false; requires its endpoint overlay and reserved VIP"},
	} {
		f := networkSetting("network."+kebab(spec.key), spec.label, spec.key, spec.hint)
		f.Advanced = true
		if spec.key == "EXT_NET_NODE_EGRESS_ENABLED" {
			// The settings file keeps this one under its own name.
			f.ConfigKey = clusterinit.KeyNodeEgress
		}
		g.More = append(g.More, f)
	}
	isPublic := func(s *State) bool { return clusterinit.PresetHasPublicNetwork(clusterinit.Preset(s.Preset)) }
	for _, spec := range []struct{ label, key, hint string }{
		{"Public anchor mapping", "EXT_NET_PUBLIC_ANCHOR_IPS", "NODE=IP/PREFIX; derived spare addresses still need allocation approval"},
		{"Public anchor interface", "EXT_NET_PUBLIC_ANCHOR_INTERFACE", "OVS internal port; do not use a competing Linux VLAN interface"},
		{"Public anchor default route", "EXT_NET_PUBLIC_ANCHOR_DEFAULT_ROUTE", "true moves host default routes; requires an explicit host-IP map and recovery plan"},
	} {
		f := networkSetting("network."+kebab(spec.key), spec.label, spec.key, spec.hint).with(isPublic)
		f.Advanced = true
		g.More = append(g.More, f)
	}
	return g
}

// networkSetting is a field over one settings-file key without a State field
// of its own: it reads the key from the preserved settings, or the preset's
// default, and writes it there.
func networkSetting(id, label, key, hint string) Field {
	return Field{ID: id, Section: "Network", Label: label, Kind: KindText, Desc: hint + " (" + key + ")", ConfigKey: key,
		Get: func(s *State) string { return s.networkValue(key) },
		Set: assign(func(s *State, value string) {
			if s.ExtraSets == nil {
				s.ExtraSets = map[string]string{}
			}
			s.ExtraSets[key] = value
		}),
		Validate: func(value string) error { return clusterinit.ValidateInputSpec(map[string]string{key: value}) }}
}

// GuidedStorage is the guided Storage section.
type GuidedStorage struct {
	// Layout is the storage layout choice, a radio field.
	Layout Field
	// Disks are per-host device rows (Field.Host), present while the layout
	// uses server disks.
	Disks []Field
	// Main are the remaining fields of the section, in order.
	Main []Field
}

// GuidedStorageFields builds the guided Storage section for s, with one disk
// row per node in nodes.
func GuidedStorageFields(s *State, nodes []string) GuidedStorage {
	g := GuidedStorage{Layout: Field{ID: "storage.layout", Section: "Storage", Label: "Storage layout", Kind: KindRadio, Options: StorageLayouts,
		Get: func(s *State) string { return s.StorageChoice() },
		Set: func(s *State, v string) error { _, err := s.SelectStorageMode(v); return err }}}
	if s.OSMode == string(clusterinit.RookCephMultiNode) {
		for _, node := range nodes {
			g.Disks = append(g.Disks, Field{ID: "storage.node-disk." + node, Section: "Storage", Label: "Disk · " + node, Kind: KindText, Host: node,
				Get:      func(s *State) string { return s.StorageDevices()[node] },
				Set:      func(s *State, v string) error { return s.SetStorageDevice(node, v) },
				Validate: clusterinit.ValidateDeviceListField, Desc: "Device paths separated by commas, for example sdb,sdc. Empty excludes this server."})
		}
	}
	for _, f := range Fields(s) {
		if f.Section != "Storage" || f.Label == "Object storage" || strings.HasPrefix(f.Label, "Ceph node ") {
			continue
		}
		g.Main = append(g.Main, f)
	}
	return g
}

// GuidedForm lists every value field of the guided form in display order,
// with the folded network settings and without per-host rows, which a host
// list carries instead. Its IDs do not depend on s: the same fields are
// listed for every State, and only their values and visibility change.
func GuidedForm(s *State) []Field {
	var out []Field
	network, storage := false, false
	for _, f := range Fields(s) {
		switch f.Section {
		case "Network":
			if !network {
				g := GuidedNetworkFields(s, nil)
				out = append(out, g.Pattern)
				out = append(out, g.Main...)
				out = append(out, g.More...)
				network = true
			}
			continue
		case "Storage":
			if !storage {
				g := GuidedStorageFields(s, nil)
				out = append(out, g.Layout)
				out = append(out, g.Main...)
				storage = true
			}
			continue
		}
		out = append(out, f)
		if f.ID == "basics.mode" {
			out = append(out, HostFields()...)
		}
	}
	return out
}

// kebab turns a settings-file key into an ID name: EXT_NET_MTU → ext-net-mtu.
func kebab(key string) string {
	b := []byte(key)
	for i, c := range b {
		switch {
		case c == '_':
			b[i] = '-'
		case c >= 'A' && c <= 'Z':
			b[i] = c + 'a' - 'A'
		}
	}
	return string(b)
}
