package formspec

import (
	"fmt"

	"github.com/shalb/kube-dc/cli/internal/bootstrap/clusterinit"
)

// DraftOptions maps the whole form, including incomplete drafts. Consent is
// required only for applying; all parsing errors still prevent a partial save.
func (s *State) DraftOptions() (*clusterinit.InitOptions, error) {
	copy := *s
	copy.DisabledConsent = true
	o := &clusterinit.InitOptions{}
	if err := copy.Apply(o); err != nil {
		return nil, err
	}
	return o, nil
}

// ConfigMap is the settings-file view of the whole form, drafts included.
func (s *State) ConfigMap() (map[string]string, error) {
	o, err := s.DraftOptions()
	if err != nil {
		return nil, err
	}
	return clusterinit.ExportMap(o), nil
}

// EditedConfig uses the same importer as --config. Construct a fresh State so
// clearing a value cannot restore the prior value through an overlay merge.
func (s *State) EditedConfig(key, value string, remove bool) (State, error) {
	if key == clusterinit.KeySpecVersion {
		return State{}, fmt.Errorf("the file format version cannot be edited")
	}
	values, err := s.ConfigMap()
	if err != nil {
		return State{}, err
	}
	if remove {
		delete(values, key)
	} else {
		values[key] = value
	}
	if err := clusterinit.ValidateInputSpec(values); err != nil {
		return State{}, err
	}
	if !remove && value != "" && clusterinit.IsCredentialFileKey(key) {
		if err := ValidateCredentialFile(value); err != nil {
			return State{}, fmt.Errorf("%s: %w", key, err)
		}
	}
	o := &clusterinit.InitOptions{}
	if ignored := clusterinit.ImportMap(o, values, func(string) bool { return false }); len(ignored) > 0 {
		return State{}, fmt.Errorf("unsupported input key %s", key)
	}
	next := State{ManagementAddress: s.ManagementAddress, DisabledConsent: s.DisabledConsent}
	// HostID is the primary-node input. Preserve the inspected host identity
	// while editing another key, but let a primary-node clear/remove take
	// effect before FromOptions overlays non-empty values.
	if key != clusterinit.KeyPrimaryNode {
		next.HostID = s.HostID
	}
	next.FromOptions(o)
	next.carryDroppedCredentialRefs(s.DroppedCredentialRefs, key)
	// The Shared GPU allocator has no row, and ConfigMap leaves it out while
	// the GPU platform is off: keep the form's allocator then. A file
	// without the key installs init's default, so removing it gives that.
	if _, named := values[KeyGPUSharedAllocator]; !named {
		allocator := s.RetainedInputs[KeyGPUSharedAllocator]
		if key == KeyGPUSharedAllocator {
			allocator = string(clusterinit.InitDefaults().GPUSharedAllocator)
		}
		next.retainGPUSharedAllocator(allocator)
	}
	return next, nil
}
