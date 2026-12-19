package clusterinit

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const catalogTestFluxCRD = `apiVersion: apiextensions.k8s.io/v1
kind: CustomResourceDefinition
metadata:
  name: kustomizations.kustomize.toolkit.fluxcd.io
spec:
  versions:
    - name: v1
      served: true
      schema:
        openAPIV3Schema:
          properties:
            spec:
              properties:
                healthCheckExprs:
                  type: array
`

func catalogCandidateTestPair(t *testing.T, repo, scope, family, hex string) string {
	t.Helper()
	digest := strings.Repeat(hex, 64)
	name := "catalog-" + strings.ReplaceAll(family, ".", "-") + "-" + digest[:16]
	metadata := fmt.Sprintf(`metadata:
  name: %s
  namespace: golden-images-block
  labels:
    kube-dc.com/golden-mode: Block
    kube-dc.com/golden-candidate-family: %s
  annotations:
    kube-dc.com/golden-release-digest: sha256:%s
    kube-dc.com/os-name: Prepared image
    cdi.kubevirt.io/storage.usePopulator: "false"
`, name, family, digest)
	dv := "apiVersion: cdi.kubevirt.io/v1beta1\nkind: DataVolume\n" + metadata + fmt.Sprintf(`spec:
  source:
    http:
      url: https://images.example.test/sha256/%s/root.qcow2
      checksum: sha256:%s
  storage:
    volumeMode: Block
    accessModes: [ReadWriteMany]
    storageClassName: rbd-vm
    resources:
      requests:
        storage: 20Gi
`, digest, digest)
	vs := "apiVersion: snapshot.storage.k8s.io/v1\nkind: VolumeSnapshot\n" + metadata + fmt.Sprintf(`spec:
  volumeSnapshotClassName: rbd-vm-golden
  source:
    persistentVolumeClaimName: %s
`, name)
	managedFile(t, repo, catalogBlockGoldensBase+"/import/"+scope+"/"+family+".yaml", []byte(dv))
	managedFile(t, repo, catalogBlockGoldensBase+"/snapshot/"+scope+"/"+family+".yaml", []byte(vs))
	return name
}

func catalogFleetFixture(t *testing.T) (string, string) {
	t.Helper()
	fleet, target := managedFleetFixture(t)
	managedFile(t, fleet, catalogBlockGoldensBase+"/base/kustomization.yaml", []byte("resources:\n  - namespace.yaml\n"))
	return fleet, target
}

func TestCatalogBlockGoldensUpgradeAddsVersions(t *testing.T) {
	fleet, target := catalogFleetFixture(t)
	cluster := "clusters/" + target + "/"
	// An existing installation may own the RBD base through the independent,
	// already-installed managed SSH image overlay. It must retain ownership.
	body, err := marshalManagedObjects(managedFluxLayer("rbd-vm-base", "./platform/rbd-vm/base", []string{"platform"}))
	if err != nil {
		t.Fatal(err)
	}
	managedFile(t, fleet, cluster+managedSSHImagesOverlay+"/kustomization.yaml", []byte("resources:\n  - rbd-vm-base.yaml\n"))
	managedFile(t, fleet, cluster+managedSSHImagesOverlay+"/rbd-vm-base.yaml", body)
	legacy, err := marshalManagedObjects(managedFluxLayer("rbd-vm-block-import", "./clusters/"+target+"/rbd-vm-block/import", []string{"rbd-vm-base"}))
	if err != nil {
		t.Fatal(err)
	}
	managedFile(t, fleet, cluster+"rbd-vm-block.yaml", legacy)
	if err := patchVMOverlayResources(filepath.Join(fleet, cluster, "kustomization.yaml"), []string{managedSSHImagesOverlay, "rbd-vm-block.yaml"}); err != nil {
		t.Fatal(err)
	}

	sharedCandidate := catalogCandidateTestPair(t, fleet, "os", "debian-13", "a")
	candidate := catalogCandidateTestPair(t, fleet, target, "debian-13", "b")
	if err := PrepareCatalogBlockGoldens(fleet, target, nil, io.Discard); err == nil || !strings.Contains(err.Error(), "Flux") {
		t.Fatalf("missing Flux CEL compatibility check: %v", err)
	}
	managedFile(t, fleet, cluster+"flux-system/gotk-components.yaml", []byte(catalogTestFluxCRD))
	if err := PrepareCatalogBlockGoldens(fleet, target, nil, io.Discard); err != nil {
		t.Fatal(err)
	}
	overlay := cluster + catalogBlockGoldensOverlay + "/"
	index := readManagedFile(t, fleet, overlay+"kustomization.yaml")
	if strings.Contains(index, "base") || strings.Contains(index, sharedCandidate) || !strings.Contains(index, candidate) {
		t.Fatalf("incorrect existing namespace, RBD ownership or source choice:\n%s", index)
	}
	originalPath := overlay + candidate + "/import/datavolume.yaml"
	original := readManagedFile(t, fleet, originalPath)
	rollout := readManagedFile(t, fleet, overlay+"rollout-"+candidate+".yaml")
	for _, required := range []string{"status.phase == 'Succeeded'", "status.phase == 'Bound'", "StorageProfile", "status.claimPropertySets", "deletionPolicy: Orphan", "name: " + candidate + "-import"} {
		if !strings.Contains(rollout, required) {
			t.Errorf("missing import or snapshot gate %q", required)
		}
	}
	next := catalogCandidateTestPair(t, fleet, target, "debian-13", "c")
	for range 2 {
		if err := PrepareCatalogBlockGoldens(fleet, target, []string{"debian-13"}, io.Discard); err != nil {
			t.Fatal(err)
		}
	}
	index = readManagedFile(t, fleet, overlay+"kustomization.yaml")
	if strings.Count(index, candidate) != 1 || strings.Count(index, next) != 1 || strings.Contains(index, "selection-") {
		t.Fatalf("upgrade did not append candidates without activating:\n%s", index)
	}
	if readManagedFile(t, fleet, originalPath) != original {
		t.Fatal("previously imported source bytes changed")
	}
}

func TestCatalogBlockGoldensInstallGates(t *testing.T) {
	fleet, target := catalogFleetFixture(t)
	opts := InitDefaults()
	opts.RookMode = RookDisabled
	if opts.vmCatalogBlockOptions() != nil {
		t.Fatal("unsupported auto install would prepare Block images")
	}
	opts.RookMode = RookCephLocal
	spec := opts.vmCatalogBlockOptions()
	if spec == nil || spec.required || !spec.fresh {
		t.Fatal("supported auto install did not choose the optional Block catalog")
	}
	candidate := catalogCandidateTestPair(t, fleet, "os", "debian-13", "a")
	toolLock := "scripts/tool-versions.json"
	managedFile(t, fleet, toolLock, []byte(`{"tools":{"flux":{"version":"2.4.0"}}}`))
	if err := spec.resolve(fleet, target); err != nil || len(spec.candidates) != 0 || spec.skipped == "" {
		t.Fatalf("unsupported pinned Flux should fall back: %v", err)
	}
	explicit := *spec
	explicit.required = true
	if err := explicit.resolve(fleet, target); err == nil || !strings.Contains(err.Error(), "Flux 2.5") {
		t.Fatalf("explicit Block request with old Flux: %v", err)
	}
	managedFile(t, fleet, toolLock, []byte(`{"tools":{"flux":{"version":"2.8.5"}}}`))
	if err := spec.resolve(fleet, target); err != nil || len(spec.candidates) != 1 || len(spec.candidates[0].selectBody) != 0 {
		t.Fatalf("fresh Block default must prepare candidates without selecting an unreviewed image: %v", err)
	}
	selection := fmt.Sprintf(`apiVersion: kube-dc.com/v1
kind: GoldenImageSelection
metadata:
  name: debian-13-block
  namespace: golden-images
spec:
  family: debian-13
  mode: Block
  snapshotName: %s
  releaseDigest: sha256:%s
`, candidate, strings.Repeat("a", 64))
	path := catalogBlockGoldensBase + "/selection/os/debian-13.yaml"
	// The release digest is the operator's record, never a gate: a missing or
	// different one is kept as written.
	for _, digest := range []string{"", "sha256:" + strings.Repeat("a", 16) + strings.Repeat("b", 48)} {
		changed := strings.Replace(selection, "sha256:"+strings.Repeat("a", 64), digest, 1)
		managedFile(t, fleet, path, []byte(changed))
		if err := spec.resolve(fleet, target); err != nil || string(spec.candidates[0].selectBody) != changed ||
			spec.candidates[0].selectsOther != "" {
			t.Fatalf("selection with digest %q must be kept for the candidate: %v", digest, err)
		}
	}
	// A selection of another image is the operator's choice.
	other := strings.Replace(selection, "snapshotName: "+candidate, "snapshotName: site-debian-13-block", 1)
	managedFile(t, fleet, path, []byte(other))
	if err := spec.resolve(fleet, target); err != nil || string(spec.candidates[0].selectBody) != other ||
		spec.candidates[0].selectsOther != "site-debian-13-block" {
		t.Fatalf("an operator's selection of another image must be kept as written: %v", err)
	}
	otherFleet := t.TempDir()
	if err := copyTree(fleet, otherFleet); err != nil {
		t.Fatal(err)
	}
	var printed strings.Builder
	if err := writeCatalogBlockGoldens(otherFleet, target, *spec, &printed); err != nil {
		t.Fatal(err)
	}
	otherLayer := readManagedFile(t, otherFleet, "clusters/"+target+"/"+catalogBlockGoldensOverlay+"/"+catalogSelectionLayerName("debian-13")+".yaml")
	if strings.Contains(otherLayer, candidate+"-snapshot") || !strings.Contains(otherLayer, "/"+catalogSelectionLayerName("debian-13")+"/selection") ||
		!strings.Contains(printed.String(), "Kept the Fleet's debian-13 Block selection") {
		t.Fatalf("an operator's selection must not wait for or live with the candidate:\n%s\n%s", otherLayer, printed.String())
	}
	kept := filepath.Join(otherFleet, "clusters", target, catalogBlockGoldensOverlay, catalogSelectionLayerName("debian-13"), "selection", "selection.yaml")
	if body, err := os.ReadFile(kept); err != nil || string(body) != other {
		t.Fatalf("an operator's selection must be written under its family: %v", err)
	}
	// A file in the family's slot that is not a valid Block selection for it is
	// refused here, before Flux or the CRD would refuse it.
	for _, bad := range []string{
		strings.Replace(selection, "family: debian-13", "family: debian-12", 1),
		strings.Replace(selection, "mode: Block", "mode: block", 1),
		strings.Replace(selection, "  snapshotName: "+candidate+"\n", "", 1),
	} {
		managedFile(t, fleet, path, []byte(bad))
		if err := spec.resolve(fleet, target); err == nil || !strings.Contains(err.Error(), "Block GoldenImageSelection for family debian-13") {
			t.Fatalf("expected a misfiled selection to be refused:\n%s\n%v", bad, err)
		}
	}
	managedFile(t, fleet, path, []byte(selection))
	if err := spec.resolve(fleet, target); err != nil {
		t.Fatal(err)
	}
	if err := writeCatalogBlockGoldens(fleet, target, *spec, io.Discard); err != nil {
		t.Fatal(err)
	}
	cluster := "clusters/" + target + "/"
	overlay := cluster + catalogBlockGoldensOverlay + "/"
	layer := readManagedFile(t, fleet, overlay+catalogSelectionLayerName("debian-13")+".yaml")
	if !strings.Contains(layer, "- name: "+candidate+"-snapshot") || !strings.Contains(layer, "prune: true") || !strings.Contains(layer, "deletionPolicy: Delete") {
		t.Fatalf("reviewed Block selection does not wait for its exact snapshot:\n%s", layer)
	}
	// Cloud runs these selection layers: the name stays stable across candidate
	// digests, removal deletes only the selection, and build layers orphan
	// their imports and snapshots.
	if !strings.Contains(layer, "name: catalog-debian-13-selection") {
		t.Fatalf("selection layer identity must stay stable across candidate digests:\n%s", layer)
	}
	if layers := readManagedFile(t, fleet, overlay+"rollout-"+candidate+".yaml"); strings.Count(layers, "deletionPolicy: Orphan") != 2 {
		t.Fatalf("removing catalog build layers must preserve their imports and snapshots:\n%s", layers)
	}
	if rendered := readManagedFile(t, fleet, overlay+candidate+"/selection/selection.yaml"); rendered != selection {
		t.Fatalf("reviewed selection was not copied exactly:\n%s", rendered)
	}
	if _, err := os.Stat(filepath.Join(fleet, cluster, "rbd-vm.yaml")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("Block catalog changed the legacy default-class marker: %v", err)
	}
	managedFile(t, fleet, cluster+"flux-system/gotk-components.yaml", []byte(catalogTestFluxCRD))
	if err := PrepareCatalogBlockGoldens(fleet, target, nil, io.Discard); err != nil {
		t.Fatalf("existing upgrade cannot reapply a candidate from the original install: %v", err)
	}
}
