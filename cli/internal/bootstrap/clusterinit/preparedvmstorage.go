package clusterinit

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/shalb/kube-dc/cli/internal/bootstrap/config"
	"k8s.io/apimachinery/pkg/util/validation"
)

const preparedVMBlockStorageHealth = "has(status.claimPropertySets) && status.claimPropertySets.exists(set, has(set.volumeMode) && set.volumeMode == 'Block' && has(set.accessModes) && 'ReadWriteMany' in set.accessModes)"

const (
	vmPreparedClass      = "VM_PREPARED_STORAGE_CLASS"
	vmPreparedSnapshot   = "VM_PREPARED_SNAPSHOT_CLASS"
	vmPreparedDriver     = "VM_PREPARED_CSI_DRIVER"
	vmPreparedDependency = "VM_PREPARED_FLUX_DEPENDENCY"
)

// An empty set of overrides preserves the original Ceph rendering and disk identities.
type preparedVMStorage struct {
	class, snapshot, driver, dependency string
	external                            bool
}

func preparedVMStorageFrom(values map[string]string) (preparedVMStorage, error) {
	keys := []string{vmPreparedClass, vmPreparedSnapshot, vmPreparedDriver, vmPreparedDependency}
	var configured bool
	for _, key := range keys {
		if _, ok := values[key]; ok {
			configured = true
			break
		}
	}
	if !configured {
		return preparedVMStorage{class: managedSSHStorageClass, snapshot: managedSSHSnapshotClass, driver: managedSSHDriver, dependency: "rbd-vm-base"}, nil
	}
	for _, key := range keys {
		if len(validation.IsDNS1123Subdomain(values[key])) != 0 {
			return preparedVMStorage{}, fmt.Errorf("prepared VM storage: specify all four profile fields; %s must be a Kubernetes DNS name", key)
		}
	}
	if len(values[vmPreparedDependency]) > 63 {
		return preparedVMStorage{}, fmt.Errorf("prepared VM storage: %s exceeds the 63-character Flux ownership label limit", vmPreparedDependency)
	}
	driver := values[vmPreparedDriver]
	if len(driver) > 63 {
		return preparedVMStorage{}, fmt.Errorf("prepared VM storage: %s exceeds the CSI driver name limit", vmPreparedDriver)
	}
	return preparedVMStorage{class: values[vmPreparedClass], snapshot: values[vmPreparedSnapshot], driver: driver, dependency: values[vmPreparedDependency], external: true}, nil
}

// ExternalPreparedVMStorageConfigured reports whether the form should offer
// prepared Block roots on a target without Rook.
func ExternalPreparedVMStorageConfigured(values map[string]string) bool {
	profile, err := preparedVMStorageFrom(values)
	return err == nil && profile.external
}

func targetPreparedVMStorage(fleet, target string) (preparedVMStorage, error) {
	env, err := config.LoadEnv(filepath.Join(fleet, "clusters", target, "cluster-config.env"))
	if errors.Is(err, os.ErrNotExist) {
		return preparedVMStorageFrom(nil)
	}
	if err != nil {
		return preparedVMStorage{}, err
	}
	return preparedVMStorageFrom(env.AsMap())
}

func (p preparedVMStorage) importDependencies(catalog bool) []string {
	deps := []string{"platform"}
	if catalog && !p.external {
		deps = append([]string{"infra-object-storage"}, deps...)
	}
	if p.dependency != "platform" && p.dependency != "cdi-block-device-access" {
		deps = append(deps, p.dependency)
	}
	return append(deps, "cdi-block-device-access")
}

// The first of the two prepared-image overlays wires the storage provider. The
// second reuses its Flux object. A site may already own it in the target index.
func (p preparedVMStorage) storageLayer(fleet string, layers map[string]vmStorageFluxLayer) (string, []byte, error) {
	for _, name := range []string{"platform", "cdi-block-device-access"} {
		if layer := layers[name]; layer.path == "" || layer.suspended {
			return "", nil, fmt.Errorf("VM storage: wire or resume the %s Flux layer first", name)
		}
	}
	if !p.external {
		if layer := layers["infra-object-storage"]; layer.path == "" || layer.suspended {
			return "", nil, fmt.Errorf("VM storage: wire or resume the infra-object-storage Flux layer first")
		}
	}
	if layer, exists := layers[p.dependency]; exists {
		if layer.path == "" || layer.suspended {
			return "", nil, fmt.Errorf("VM storage: %s Flux layer is incomplete or suspended", p.dependency)
		}
		return "", nil, nil
	}
	path, deps := "platform/rbd-vm/base", []string{"infra-object-storage", "platform"}
	if p.external {
		path, deps = "platform/vm-prepared-storage/"+p.dependency, []string{"platform"}
	}
	if _, err := os.Stat(filepath.Join(fleet, path, "kustomization.yaml")); err != nil {
		return "", nil, fmt.Errorf("VM storage: wire Flux layer %s or supply the Fleet component %s: %w", p.dependency, path, err)
	}
	body, err := marshalManagedObjects(managedFluxLayer(p.dependency, "./"+path, deps))
	return p.dependency + ".yaml", body, err
}

// These declarations let the generic seeder resolve the exact external class
// and prevent a managed restore from waiting indefinitely for a consumer.
func (p preparedVMStorage) classHealth() string {
	expression := fmt.Sprintf("provisioner == %q", p.driver)
	if p.external {
		expression += " && volumeBindingMode == 'Immediate' && reclaimPolicy == 'Delete'"
		expression += " && has(metadata.annotations) && 'storage.kube-dc.com/prepared-images' in metadata.annotations && metadata.annotations['storage.kube-dc.com/prepared-images'] == 'true'"
		expression += " && has(metadata.labels) && 'storage.kube-dc.com/tier' in metadata.labels && metadata.labels['storage.kube-dc.com/tier'] != ''"
		expression += " && 'storage.kube-dc.com/capabilities' in metadata.annotations && metadata.annotations['storage.kube-dc.com/capabilities'].matches('(^|,)[[:space:]]*rwx-block[[:space:]]*(,|$)')"
		expression += fmt.Sprintf(" && 'storage.kube-dc.com/snapshot-class' in metadata.annotations && metadata.annotations['storage.kube-dc.com/snapshot-class'] == %q", p.snapshot)
	}
	return expression
}
