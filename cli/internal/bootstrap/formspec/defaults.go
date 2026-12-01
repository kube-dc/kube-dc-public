package formspec

import (
	"maps"
	"slices"
	"strings"

	"github.com/shalb/kube-dc/cli/internal/bootstrap/clusterinit"
)

// InitialState builds the form's starting State from o. Defaults are
// chosen for the FIRST-TIME user: a brand-new operator has no fleet yet,
// so FleetMode starts on new-repo (create the fleet) — adding a cluster to
// an existing fleet is a 1-key cycle away on the Fleet mode field. An
// explicit --fleet-mode flag (non-empty o.FleetMode) always wins.
func InitialState(o *clusterinit.InitOptions) *State {
	// Wizard defaults first (first-time user)…
	st := &State{
		Mode: string(clusterinit.ModeInstall), OSMode: string(clusterinit.RookCephMultiNode), Provider: "github", Preset: string(clusterinit.PresetCloudVLAN), InstallationKind: "kube-dc", ManagedServicesMode: "auto",
		// NOTE: the front-door default is applied AFTER the prefill overlay,
		// not here — see the block below FromOptions. Seeding it here would
		// convert an untouched recommendation into an explicit answer for a
		// config file that declared a VIP and no layer, which the flag path
		// REFUSES as ambiguous. The wizard must not launder that ambiguity.
		MetalLBMode: "l2",
		GPUPlatform: string(clusterinit.GPUPlatformDisabled), GPUDriverSource: string(clusterinit.GPUDriverOperator),
		GPUOperatorVersion:   clusterinit.DefaultGPUOperatorVersion,
		NVIDIADriverVersion:  clusterinit.DefaultNVIDIADriverVersion,
		NVIDIAToolkitVersion: clusterinit.DefaultNVIDIAToolkitVersion,
		HAMiVersion:          clusterinit.DefaultHAMiVersion,
		HAMiSchedulerVersion: clusterinit.DefaultHAMiSchedulerKubeVersion,
	}
	// …then overlay any prefill present in o (--config / KUBE_DC_INIT_* env
	// / flags). FromOptions only overlays non-empty values, so defaults
	// survive where the prefill is silent.
	st.FromOptions(o)
	if st.FleetMode == "" {
		st.FleetMode = string(clusterinit.FleetNewRepo)
	}
	// Front-door default, applied only when the prefill left the question
	// genuinely OPEN. A greenfield operator gets the recommended answer
	// (metallb-l2 — a stable address is what DNS wants); an operator opening
	// the wizard over a config that declares a VIP but no layer gets an EMPTY
	// field, so the same ambiguity the flag path refuses surfaces here as a
	// question rather than being answered on their behalf.
	if st.IngressAddressLayer == "" && strings.TrimSpace(st.MetalLBVIP) == "" {
		st.IngressAddressLayer = clusterinit.AddressLayerMetalLBL2
	}
	return st
}

// Clone returns a copy of s that shares no map or slice with it, so a
// caller can try a set of changes on the copy and keep or drop all of them.
func (s *State) Clone() *State {
	c := *s
	c.CephNodes = slices.Clone(s.CephNodes)
	c.ExtraSets = maps.Clone(s.ExtraSets)
	c.RetainedInputs = maps.Clone(s.RetainedInputs)
	c.DroppedCredentialRefs = slices.Clone(s.DroppedCredentialRefs)
	c.ExplicitEmptySets = maps.Clone(s.ExplicitEmptySets)
	return &c
}
