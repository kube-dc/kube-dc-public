package clusterinit

import "path/filepath"

// InitDefaults are the options `bootstrap init` starts from before any
// flag, settings file or form is applied: the defaults of its flags. init
// registers its flags with these values, and the engine's draft starts from
// them, so an input both compile carries the same values for what it leaves
// out.
func InitDefaults() *InitOptions {
	return &InitOptions{
		ManagedServicesMode:  "auto",
		ImageAcceleration:    true,
		TLSMode:              TLSModeACME,
		VMStorageMode:        VMStorageAuto,
		ManagedSSHImages:     "auto",
		GPUPlatform:          GPUPlatformDisabled,
		GPUDriverSource:      GPUDriverOperator,
		GPUOperatorVersion:   DefaultGPUOperatorVersion,
		NVIDIADriverVersion:  DefaultNVIDIADriverVersion,
		NVIDIAToolkitVersion: DefaultNVIDIAToolkitVersion,
		GPUSharedAllocator:   GPUSharedAllocatorAuto,
		HAMiVersion:          DefaultHAMiVersion,
		HAMiSchedulerVersion: DefaultHAMiSchedulerKubeVersion,
	}
}

// DefaultFleetRepo applies the documented fleet path, ~/.kube-dc/fleet under
// home, when o names none, and returns the path it applied, or "" when it
// applied none. existing-fleet gets no default: that mode reads sibling
// clusters, age recipients and version pins from the checkout, so a
// defaulted path would render a plan whose empty "prior clusters" list looks
// authoritative; it is refused at validation instead. A home directory that
// cannot be found applies nothing.
func DefaultFleetRepo(o *InitOptions, home func() (string, error)) string {
	if o.Repo != "" || o.FleetMode == FleetExistingFleet {
		return ""
	}
	dir, err := home()
	if err != nil {
		return ""
	}
	o.Repo = filepath.Join(dir, ".kube-dc", "fleet")
	return o.Repo
}
