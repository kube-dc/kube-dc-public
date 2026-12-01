package formspec

import (
	"errors"
	"sort"
	"strings"

	"github.com/shalb/kube-dc/cli/internal/bootstrap/clusterinit"
)

// ErrNetworkNeedsMigration refuses a tenant network change outside a fresh
// install.
var ErrNetworkNeedsMigration = errors.New("Network changes require a separate migration for adopt or resume.")

// NetworkChoice is the tenant network pattern the form shows as selected.
// The legacy internal-only preset is shown as the cloud network.
func (s *State) NetworkChoice() string {
	if s.Preset == string(clusterinit.PresetInternalOnly) {
		return string(clusterinit.PresetCloudVLAN)
	}
	return s.Preset
}

// NetworkPatterns are the tenant network choices of the guided form, in order.
var NetworkPatterns = []Option{
	{string(clusterinit.PresetCloudVLAN), "Cloud network", "One tenant external pool. Confirm its upstream gateway."},
	{string(clusterinit.PresetCloudPublicVLAN), "Cloud + public network", "Adds a public tenant address pool on the same provider trunk."},
	{string(clusterinit.PresetCustom), "Custom configuration", "Expert path. Review the complete environment and Fleet layers."},
}

// SelectNetworkPattern switches the tenant network pattern and drops the
// overrides only the previous pattern used. It reports whether the State
// changed: selecting the current pattern, or one that is not offered, does
// nothing. Outside a fresh install it refuses with ErrNetworkNeedsMigration.
func (s *State) SelectNetworkPattern(pattern string) (bool, error) {
	if s.Mode != string(clusterinit.ModeInstall) {
		return false, ErrNetworkNeedsMigration
	}
	if s.NetworkChoice() == pattern {
		return false, nil
	}
	if pattern != string(clusterinit.PresetCloudVLAN) && pattern != string(clusterinit.PresetCloudPublicVLAN) && pattern != string(clusterinit.PresetCustom) {
		return false, nil
	}
	s.Preset = pattern
	if pattern != string(clusterinit.PresetCustom) {
		for _, key := range []string{"DEFAULT_GW_NETWORK_TYPE", "DEFAULT_EIP_NETWORK_TYPE", "DEFAULT_FIP_NETWORK_TYPE", "DEFAULT_SVC_LB_NETWORK_TYPE"} {
			delete(s.ExtraSets, key)
		}
	}
	if pattern == string(clusterinit.PresetCloudVLAN) {
		for key := range s.ExtraSets {
			if strings.HasPrefix(key, "EXT_PUBLIC_") || strings.HasPrefix(key, "EXT_NET_PUBLIC_") {
				delete(s.ExtraSets, key)
			}
		}
	}
	return true, nil
}

// PlatformAccessLabels and PlatformAccessLayers are the guided form's names
// for the ingress address layers, index for index.
var PlatformAccessLabels = []string{"Node addresses / upstream NAT", "Floating VIP (L2)", "Routed VIP (BGP)"}
var PlatformAccessLayers = []string{clusterinit.AddressLayerNone, clusterinit.AddressLayerMetalLBL2, clusterinit.AddressLayerMetalLBBGP}

// SelectPlatformAccess selects an address layer by its guided label. A
// deliberate address-layer change clears only the prior layer's inactive
// knobs. Loading a conflicting file still reaches the normal validator.
func (s *State) SelectPlatformAccess(label string) {
	for i, candidate := range PlatformAccessLabels {
		if label != candidate || s.IngressAddressLayer == PlatformAccessLayers[i] {
			continue
		}
		s.IngressAddressLayer = PlatformAccessLayers[i]
		for _, key := range []string{"ENVOY_SERVICE_TYPE", "ENVOY_LB_CLASS", "ENVOY_TRAFFIC_POLICY"} {
			delete(s.ExtraSets, key)
		}
		s.MetalLBMode = "l2"
		keys := []string{}
		if s.IngressAddressLayer == clusterinit.AddressLayerMetalLBBGP {
			s.MetalLBMode = "bgp"
			s.MetalLBInterface = ""
			keys = append(keys, "METALLB_INTERFACE")
		} else {
			s.MetalLBLocalASN, s.MetalLBPeerASN, s.MetalLBPeerAddress, s.MetalLBPeerPort, s.MetalLBHoldTime = "", "", "", "", ""
			keys = append(keys, "METALLB_BGP_LOCAL_ASN", "METALLB_BGP_PEER_ASN", "METALLB_BGP_PEER_ADDRESS", "METALLB_BGP_PEER_PORT", "METALLB_BGP_HOLD_TIME")
		}
		if s.IngressAddressLayer == clusterinit.AddressLayerNone {
			s.MetalLBVIP, s.MetalLBInterface = "", ""
			keys = append(keys, "METALLB_FLOATING_IP", "METALLB_INTERFACE")
		}
		for _, key := range keys {
			delete(s.ExplicitEmptySets, key)
			delete(s.ExtraSets, key)
		}
	}
}

func (s *State) networkValue(key string) string {
	if value, exists := s.ExtraSets[key]; exists {
		return value
	}
	spec, _ := clusterinit.SpecFor(clusterinit.Preset(s.Preset))
	return spec.Defaults[key]
}

// SetNodeInterface sets or, with an empty nic, removes the tenant
// interface override of one node.
func (s *State) SetNodeInterface(node, nic string) error {
	pairs, err := clusterinit.ParseSetPairs(splitComma(s.NodeNICs))
	if err != nil {
		return err
	}
	if pairs == nil {
		pairs = map[string]string{}
	}
	if nic == "" {
		delete(pairs, node)
	} else {
		pairs[node] = nic
	}
	keys := make([]string, 0, len(pairs))
	for key := range pairs {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	values := make([]string, 0, len(keys))
	for _, key := range keys {
		values = append(values, key+"="+pairs[key])
	}
	s.NodeNICs = strings.Join(values, ",")
	return nil
}

// UseInterfaces sets the interface override of every node in choices, all or
// none, and makes the primary's choice the default interface when there is
// none yet.
func (s *State) UseInterfaces(choices map[string]string) error {
	next := *s
	for node, nic := range choices {
		if err := next.SetNodeInterface(node, nic); err != nil {
			return err
		}
	}
	if next.NetInterface == "" {
		next.NetInterface = choices[next.HostID]
	}
	*s = next
	return nil
}
