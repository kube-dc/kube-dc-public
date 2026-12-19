package clusterinit

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/cel-go/cel"
	"gopkg.in/yaml.v3"
)

func fcProfileValues() map[string]string {
	return map[string]string{
		vmPreparedClass: "fc-storage", vmPreparedSnapshot: "fc-retain",
		vmPreparedDriver: "fc.csi.example.test", vmPreparedDependency: "site-fc",
	}
}

func TestPreparedVMStorageFlags(t *testing.T) {
	o := InitDefaults()
	o.RookMode = RookDisabled
	o.Sets = fcProfileValues()
	before, err := ComputeInputHash(o)
	if err != nil {
		t.Fatal(err)
	}
	if err := o.prepareManagedSSHImages(); err != nil {
		t.Fatal(err)
	}
	spec := o.VMStorage()
	if spec.catalogBlock == nil || spec.managedSSHImages == nil {
		t.Fatal("external storage must enable both eligible prepare paths")
	}
	o.Sets[vmPreparedDependency] = "different-inventory"
	after, err := ComputeInputHash(o)
	if err != nil || before == after {
		t.Fatalf("profile must be plan-bound: %v", err)
	}
	o.NoKubeVirt = true
	if o.supportsPreparedVMStorage() {
		t.Fatal("a profile cannot override disabled KubeVirt")
	}
	for _, length := range []int{63, 64} {
		values := fcProfileValues()
		values[vmPreparedDependency] = strings.Repeat("a", length)
		if _, err := preparedVMStorageFrom(values); (err == nil) != (length == 63) {
			t.Errorf("Flux dependency length %d: %v", length, err)
		}
	}
	for _, key := range []string{vmPreparedClass, vmPreparedSnapshot, vmPreparedDriver, vmPreparedDependency} {
		for _, invalid := range []string{"", "../fc", "FC:bad"} {
			values := fcProfileValues()
			values[key] = invalid
			if _, err := preparedVMStorageFrom(values); err == nil {
				t.Errorf("accepted %s=%q", key, invalid)
			}
		}
	}
}

func TestExternalPreparedVMStorage(t *testing.T) {
	fleet, target := catalogFleetFixture(t)
	cluster := "clusters/" + target + "/"
	hash := strings.Repeat("a", 64)
	original := catalogCandidateTestPair(t, fleet, "os", "debian-13", "a")
	release := managedFile(t, fleet, managedSSHImageBase+"/"+managedSSHReleaseFile, managedReleaseFixture("release-1", hash))
	var env strings.Builder
	values := fcProfileValues()
	for key, value := range values {
		fmt.Fprintf(&env, "%s=%s\n", key, value)
	}
	managedFile(t, fleet, cluster+"cluster-config.env", []byte(env.String()))
	managedFile(t, fleet, cluster+"flux-system/gotk-components.yaml", []byte(catalogTestFluxCRD))
	managedFile(t, fleet, cluster+"kustomization.yaml", []byte("resources:\n- platform.yaml\n- cdi-block-device-access.yaml\n"))
	managedFile(t, fleet, catalogBlockGoldensBase+"/selection/os/debian-13.yaml", fmt.Appendf(nil, `apiVersion: kube-dc.com/v1
kind: GoldenImageSelection
metadata: {name: debian-13-block, namespace: golden-images}
spec: {family: debian-13, mode: Block, snapshotName: %s, releaseDigest: "sha256:%s"}
`, original, hash))
	opts := InitDefaults()
	opts.RookMode, opts.Sets = RookDisabled, values
	spec := opts.vmCatalogBlockOptions()
	if err := spec.resolve(fleet, target); err != nil {
		t.Fatal(err)
	}
	candidate := spec.candidates[0]
	if original == candidate.name || !strings.Contains(string(candidate.selectBody), candidate.name) || !strings.Contains(string(candidate.selectBody), hash) {
		t.Fatalf("external snapshot must preserve the approved guest digest with a distinct storage-specific identity: %s", candidate.selectBody)
	}
	// A selection that already names the storage-specific candidate selects it.
	managedFile(t, fleet, catalogBlockGoldensBase+"/selection/os/debian-13.yaml", fmt.Appendf(nil, `apiVersion: kube-dc.com/v1
kind: GoldenImageSelection
metadata: {name: debian-13-block, namespace: golden-images}
spec: {family: debian-13, mode: Block, snapshotName: %s}
`, candidate.name))
	if err := spec.resolve(fleet, target); err != nil || spec.candidates[0].selectsOther != "" ||
		!strings.Contains(string(spec.candidates[0].selectBody), candidate.name) {
		t.Fatalf("a selection of the rendered candidate name must select the candidate: %v", err)
	}
	if err := writeCatalogBlockGoldens(fleet, target, *spec, io.Discard); err == nil || !strings.Contains(err.Error(), "site-fc") {
		t.Fatalf("missing provider should fail: %v", err)
	}
	managedFile(t, fleet, "platform/vm-prepared-storage/site-fc/classes.yaml", []byte("apiVersion: storage.k8s.io/v1\nkind: StorageClass\nmetadata: {name: fc-storage}\nprovisioner: fc.csi.example.test\n"))
	managedFile(t, fleet, "platform/vm-prepared-storage/site-fc/kustomization.yaml", []byte("resources: [classes.yaml]\n"))
	if err := writeCatalogBlockGoldens(fleet, target, *spec, io.Discard); err != nil {
		t.Fatal(err)
	}
	if err := writeManagedSSHImages(fleet, target, *opts.VMStorage().managedSSHImages, io.Discard); err != nil {
		t.Fatal(err)
	}
	if err := PrepareCatalogBlockGoldens(fleet, target, nil, io.Discard); err != nil {
		t.Fatal(err)
	}
	if err := PrepareManagedSSHImages(fleet, target, release, io.Discard); err != nil {
		t.Fatal(err)
	}

	catalogOverlay := cluster + catalogBlockGoldensOverlay + "/"
	managedOverlay := cluster + managedSSHImagesOverlay + "/"
	record, err := loadManagedSSHImageRelease(release)
	if err != nil {
		t.Fatal(err)
	}
	name := record.Images[0].name(spec.profile)
	for path, disk := range map[string]string{catalogOverlay: candidate.name, managedOverlay: name} {
		rollout := readManagedFile(t, fleet, path+"rollout-"+disk+".yaml")
		testExternalStorageClassHealth(t, rollout)
		for _, want := range []string{"fc-storage", "fc-retain", "fc.csi.example.test", "site-fc", "StorageProfile", "Immediate", "Delete", "rwx-block", "prepared-images", "Retain", "ReadWriteMany"} {
			if !strings.Contains(rollout, want) {
				t.Errorf("%s rollout omitted %s", path, want)
			}
		}
		if strings.Contains(rollout, "rbd-vm") || strings.Contains(rollout, "infra-object-storage") {
			t.Errorf("Ceph dependency leaked into %s", path)
		}
		dv := readManagedFile(t, fleet, path+disk+"/import/datavolume.yaml")
		vs := readManagedFile(t, fleet, path+disk+"/snapshot/volumesnapshot.yaml")
		if !strings.Contains(dv, "storageClassName: fc-storage") || !strings.Contains(vs, "volumeSnapshotClassName: fc-retain") || !strings.Contains(vs, "persistentVolumeClaimName: "+disk) {
			t.Fatalf("wrong storage in %s", path)
		}
		if _, err := os.Stat(filepath.Join(fleet, path, "rbd-vm-base.yaml")); !os.IsNotExist(err) {
			t.Fatalf("unexpected RBD layer: %v", err)
		}
	}
	owners := 0
	for _, overlay := range []string{catalogOverlay, managedOverlay} {
		owners += strings.Count(readManagedFile(t, fleet, overlay+"kustomization.yaml"), "site-fc.yaml")
	}
	if owners != 1 {
		t.Fatalf("two renderers must share one Flux provider layer; got %d owners", owners)
	}
	layer := readManagedFile(t, fleet, catalogOverlay+"site-fc.yaml")
	managedFile(t, fleet, catalogOverlay+"site-fc.yaml", []byte(strings.Replace(layer, "spec:\n", "spec:\n  suspend: true\n", 1)))
	if err := PrepareManagedSSHImages(fleet, target, release, io.Discard); err == nil || !strings.Contains(err.Error(), "suspended") {
		t.Fatalf("suspended provider: %v", err)
	}
}

func testExternalStorageClassHealth(t *testing.T, rollout string) {
	t.Helper()
	var layer struct {
		Spec struct {
			Rules []struct{ Kind, Current string } `yaml:"healthCheckExprs"`
		}
	}
	// The first Flux object in each rollout imports the disk.
	if err := yaml.NewDecoder(strings.NewReader(rollout)).Decode(&layer); err != nil {
		t.Fatal(err)
	}
	var expression string
	for _, rule := range layer.Spec.Rules {
		if rule.Kind == "StorageClass" {
			expression = rule.Current
		}
	}
	env, err := cel.NewEnv(cel.Variable("volumeBindingMode", cel.StringType), cel.Variable("reclaimPolicy", cel.StringType),
		cel.Variable("provisioner", cel.StringType), cel.Variable("metadata", cel.DynType))
	if err != nil {
		t.Fatal(err)
	}
	ast, issues := env.Compile(expression)
	if issues.Err() != nil {
		t.Fatalf("invalid rendered StorageClass health expression: %v", issues.Err())
	}
	program, err := env.Program(ast)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		binding, reclaim string
		healthy          bool
	}{{"Immediate", "Delete", true}, {"WaitForFirstConsumer", "Delete", false}, {"Immediate", "Retain", false}} {
		got, _, err := program.Eval(map[string]any{
			"volumeBindingMode": tc.binding, "reclaimPolicy": tc.reclaim, "provisioner": "fc.csi.example.test",
			"metadata": map[string]any{
				"labels": map[string]string{"storage.kube-dc.com/tier": "fc"},
				"annotations": map[string]string{
					"storage.kube-dc.com/prepared-images": "true", "storage.kube-dc.com/capabilities": "snapshot, rwx-block",
					"storage.kube-dc.com/snapshot-class": "fc-retain",
				},
			},
		})
		if err != nil || got.Value() != tc.healthy {
			t.Errorf("rendered StorageClass health for %s/%s = %v, %v", tc.binding, tc.reclaim, got, err)
		}
	}
}
