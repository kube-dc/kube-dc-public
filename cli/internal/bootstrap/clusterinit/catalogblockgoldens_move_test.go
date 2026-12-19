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

func moveFixture(t *testing.T) (fleet, target, old, external string) {
	t.Helper()
	fleet, target = catalogFleetFixture(t)
	cluster := "clusters/" + target + "/"
	managedFile(t, fleet, cluster+"flux-system/gotk-components.yaml", []byte(catalogTestFluxCRD))
	for _, family := range []string{"debian-13", "ubuntu-24.04"} {
		name := catalogCandidateTestPair(t, fleet, "os", family, "a")
		managedFile(t, fleet, catalogBlockGoldensBase+"/selection/os/"+family+".yaml", fmt.Appendf(nil, `apiVersion: kube-dc.com/v1
kind: GoldenImageSelection
metadata: {name: %s-block, namespace: golden-images}
spec: {family: %s, mode: Block, snapshotName: %s, releaseDigest: "sha256:%s"}
`, strings.ReplaceAll(family, ".", "-"), family, name, strings.Repeat("a", 64)))
	}
	profile, err := preparedVMStorageFrom(nil)
	if err != nil {
		t.Fatal(err)
	}
	opts := catalogBlockOptions{fresh: true, profile: profile, required: true}
	if err := opts.resolve(fleet, target); err != nil {
		t.Fatal(err)
	}
	if err := writeCatalogBlockGoldens(fleet, target, opts, io.Discard); err != nil {
		t.Fatal(err)
	}
	old = managedFile(t, fleet, "before.env", []byte("DOMAIN=example.test\n"))
	for k, v := range fcProfileValues() {
		external += k + "=" + v + "\n"
	}
	managedFile(t, fleet, cluster+"cluster-config.env", []byte(external))
	managedFile(t, fleet, "platform/vm-prepared-storage/site-fc/kustomization.yaml", []byte("resources: [classes.yaml]\n"))
	return
}

func TestCatalogMoveRetainsImportsAndReverses(t *testing.T) {
	fleet, target, old, external := moveFixture(t)
	cluster := "clusters/" + target + "/"
	overlay := cluster + catalogBlockGoldensOverlay + "/"
	layer := overlay + catalogSelectionLayerName("debian-13") + ".yaml"
	first := readManagedFile(t, fleet, layer)
	prior := "rollout-catalog-debian-13-" + strings.Repeat("a", 16) + ".yaml"
	initial := readManagedFile(t, fleet, overlay+prior)
	for range 2 {
		if err := MoveCatalogBlockGoldens(fleet, target, old, io.Discard); err != nil {
			t.Fatal(err)
		}
	}
	profile, _ := preparedVMStorageFrom(fcProfileValues())
	for _, family := range []string{"debian-13", "ubuntu-24.04"} {
		next, err := readBlockCatalogCandidate(fleet, target, family, true, profile)
		if err != nil {
			t.Fatal(err)
		}
		selector := readManagedFile(t, fleet, overlay+catalogSelectionLayerName(family)+".yaml")
		if !strings.Contains(selector, next.name+"-snapshot") || !strings.Contains(selector, next.name+"/selection") {
			t.Fatal(selector)
		}
		for path, want := range map[string]string{"import/datavolume.yaml": "fc-storage", "snapshot/volumesnapshot.yaml": "fc-retain", "selection/selection.yaml": next.name} {
			if got := readManagedFile(t, fleet, overlay+next.name+"/"+path); !strings.Contains(got, want) || !strings.Contains(got, strings.Repeat("a", 64)) {
				t.Fatalf("%s lost placement or digest: %s", path, got)
			}
		}
	}
	if got := readManagedFile(t, fleet, overlay+prior); got != initial {
		t.Fatal("changed the prior rollout")
	}
	if got := readManagedFile(t, fleet, overlay+"kustomization.yaml"); strings.Count(got, prior) != 1 || strings.Count(got, "rollout-") != 4 {
		t.Fatal(got)
	}
	if !strings.Contains(readManagedFile(t, fleet, cluster+"platform.yaml"), "VM_PREPARED_STORAGE_CLASS") {
		t.Fatal("catalog disconnected from target config")
	}
	saved := managedFile(t, fleet, "previous-external.env", []byte(external))
	managedFile(t, fleet, cluster+"cluster-config.env", []byte("DOMAIN=example.test\n"))
	if err := MoveCatalogBlockGoldens(fleet, target, saved, io.Discard); err != nil {
		t.Fatal(err)
	}
	if got := readManagedFile(t, fleet, layer); got != first {
		t.Fatalf("rollback changed the original selection: %s", got)
	}
	if !strings.Contains(readManagedFile(t, fleet, overlay+"kustomization.yaml"), "site-fc.yaml") {
		t.Fatal("rollback lost the provider")
	}
}

func TestCatalogMoveRefusesDriftBeforeAnySwitch(t *testing.T) {
	fleet, target, old, _ := moveFixture(t)
	dir := filepath.Join("clusters", target, catalogBlockGoldensOverlay)
	layer := filepath.Join(dir, catalogSelectionLayerName("debian-13")+".yaml")
	first := readManagedFile(t, fleet, layer)
	prior := readManagedFile(t, fleet, dir+"/kustomization.yaml")
	path := filepath.Join(dir, "catalog-ubuntu-24-04-"+strings.Repeat("a", 16), "selection", "selection.yaml")
	managedFile(t, fleet, path, []byte(readManagedFile(t, fleet, path)+"# operator-owned\n"))
	if err := MoveCatalogBlockGoldens(fleet, target, old, io.Discard); err == nil || !strings.Contains(err.Error(), "changed catalog") {
		t.Fatalf("operator drift: %v", err)
	}
	if got := readManagedFile(t, fleet, layer); got != first || readManagedFile(t, fleet, dir+"/kustomization.yaml") != prior {
		t.Fatal("partial move")
	}
}

func TestCatalogMovePreflightsPlatformBeforeWritingImports(t *testing.T) {
	fleet, target, old, _ := moveFixture(t)
	cluster := "clusters/" + target + "/"
	overlay := cluster + catalogBlockGoldensOverlay + "/"
	index := readManagedFile(t, fleet, overlay+"kustomization.yaml")
	file := cluster + "platform.yaml"
	body := readManagedFile(t, fleet, file) + `  patches:
  - target: {kind: HelmRelease, name: kube-dc, namespace: kube-dc}
    patch: |
      - op: add
        path: /spec/values/backend/vmSSH/projectCatalog/storageClass
        value: my-class
`
	managedFile(t, fleet, file, []byte(body))
	if err := MoveCatalogBlockGoldens(fleet, target, old, io.Discard); err == nil || !strings.Contains(err.Error(), "operator-managed") {
		t.Fatalf("expected a refusal for operator placement: %v", err)
	}
	if index != readManagedFile(t, fleet, overlay+"kustomization.yaml") || body != readManagedFile(t, fleet, file) {
		t.Fatal("modified the target before validating placement")
	}
	if _, err := os.Stat(filepath.Join(fleet, overlay, "site-fc.yaml")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("provider created before placement check: %v", err)
	}
}
