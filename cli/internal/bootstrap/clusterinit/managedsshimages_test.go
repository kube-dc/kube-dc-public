package clusterinit

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	yamlmarshal "sigs.k8s.io/yaml"
)

func managedReleaseFixture(release, hash string) []byte {
	return fmt.Appendf(nil, `{"schemaVersion":1,"release":%q,"architecture":"amd64","images":[{"family":"debian-13","catalogOS":"Debian 13","image":"registry.example.test/project/debian@sha256:%s","source":{"http":{"url":"https://images.example.test/vm-ssh/sha256/%s/disk.qcow2","checksum":"sha256:%s"}},"volumeMode":"Block","accessMode":"ReadWriteMany","minimumGiB":10,"bootTest":"two-clone-kvm-passed"}]}`, release, hash, hash, hash)
}

func managedFile(t *testing.T, root, name string, body []byte) string {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, body, 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func readManagedFile(t *testing.T, root, name string) string {
	t.Helper()
	body, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(name)))
	if err != nil {
		t.Fatal(err)
	}
	return string(body)
}

func managedFleetFixture(t *testing.T) (string, string) {
	t.Helper()
	fleet, target := t.TempDir(), "eu/sandbox"
	cluster := "clusters/" + target + "/"
	managedFile(t, fleet, managedSSHImageBase+"/kustomization.yaml", []byte("resources:\n  - namespace.yaml\n"))
	managedFile(t, fleet, "platform/rbd-vm/base/kustomization.yaml", []byte("resources:\n  - storageclass.yaml\n"))
	const index = "resources:\n  - platform.yaml\n  # preserve other operators' comments\n  - infra-object-storage.yaml\n  - cdi-block-device-access.yaml\n"
	managedFile(t, fleet, cluster+"kustomization.yaml", []byte(index))
	for _, name := range []string{"platform", "infra-object-storage", "cdi-block-device-access"} {
		body := fmt.Sprintf("apiVersion: %s\nkind: Kustomization\nmetadata:\n  name: %s\n  namespace: flux-system\nspec:\n  path: ./platform/%s\n", fluxKustomizeAPI, name, name)
		managedFile(t, fleet, cluster+name+".yaml", []byte(body))
	}
	return fleet, target
}

func TestManagedSSHImageReleaseValidation(t *testing.T) {
	fleet := t.TempDir()
	valid := string(managedReleaseFixture("release-1", strings.Repeat("a", 64)))
	cases := map[string]string{
		"unpinned OCI":       strings.Replace(valid, "@sha256:"+strings.Repeat("a", 64), ":latest", 1),
		"source credentials": strings.Replace(valid, "https://", "https://user:pass@", 1),
		"source token":       strings.Replace(valid, ".qcow2", ".qcow2?token=private", 1),
		"mutable source":     strings.Replace(valid, "/sha256/", "/latest/", 1),
		"filesystem disk":    strings.Replace(valid, "Block", "Filesystem", 1),
		"boot failure":       strings.Replace(valid, "two-clone-kvm-passed", "failed", 1),
		"unsafe release":     strings.Replace(valid, "release-1", "../release", 1),
	}
	for name, raw := range cases {
		t.Run(name, func(t *testing.T) {
			file := managedFile(t, fleet, "release.json", []byte(raw))
			if digest, err := ValidateManagedSSHImageRelease(file, false); err == nil {
				t.Errorf("invalid record accepted with %s", digest)
			}
		})
	}
	path := managedFile(t, fleet, "release.json", []byte(valid))
	if digest, err := ValidateManagedSSHImageRelease(path, true); err != nil || !managedDigest.MatchString(digest) {
		t.Fatalf("valid release: digest %q, error %v", digest, err)
	}
	site := strings.Replace(valid, `"checksum":`, `"certConfigMap":"site-private-ca","secretRef":"object-store-auth","checksum":`, 1)
	path = managedFile(t, fleet, "private.json", []byte(site))
	if _, err := ValidateManagedSSHImageRelease(path, false); err != nil {
		t.Fatal(err)
	}
	if _, err := ValidateManagedSSHImageRelease(path, true); err == nil {
		t.Fatal("public starter accepted a site-specific release")
	}
}

func TestManagedSSHImageInstallPlanGate(t *testing.T) {
	fleet, target := managedFleetFixture(t)
	o := InitOptions{RookMode: RookDisabled, ManagedSSHImages: "auto"}
	if err := o.prepareManagedSSHImages(); err != nil || o.VMStorage().managedSSHImages != nil {
		t.Fatalf("unsupported auto install: %v", err)
	}
	o.ManagedSSHImages = "on"
	if err := o.prepareManagedSSHImages(); err == nil {
		t.Fatal("explicit enable accepted without Ceph")
	}
	o.RookMode, o.NoKubeVirt = RookCephLocal, true
	if err := o.prepareManagedSSHImages(); err == nil {
		t.Fatal("explicit enable accepted without KubeVirt")
	}
	o.NoKubeVirt = false
	if err := o.prepareManagedSSHImages(); err != nil {
		t.Fatal(err)
	}
	on := *o.VMStorage().managedSSHImages
	if err := writeManagedSSHImages(fleet, target, on, io.Discard); err == nil || !strings.Contains(err.Error(), "neither a release") {
		t.Fatalf("explicit enable without a shipped release: %v", err)
	}
	// A starter with the site component satisfies an explicit enable: the
	// scaffold wires the site build instead of a release overlay.
	managedFile(t, fleet, managedSSHSiteComponent+"/kustomization.yaml", []byte("resources: []\n"))
	if err := writeManagedSSHImages(fleet, target, on, io.Discard); err != nil {
		t.Fatalf("explicit enable with the site component: %v", err)
	}
	o.ManagedSSHImages = "auto"
	auto := *o.VMStorage().managedSSHImages
	if err := writeManagedSSHImages(fleet, target, auto, io.Discard); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(readManagedFile(t, fleet, "clusters/"+target+"/kustomization.yaml"), managedSSHImagesOverlay) {
		t.Fatal("auto installed an unshipped release")
	}
	shipped := managedFile(t, fleet, managedSSHImageBase+"/"+managedSSHReleaseFile, managedReleaseFixture("release-1", strings.Repeat("a", 64)))
	if err := writeManagedSSHImages(fleet, target, auto, io.Discard); err != nil {
		t.Fatal(err)
	}
	o.ManagedSSHImagesRelease = shipped
	if err := o.prepareManagedSSHImages(); err != nil {
		t.Fatal(err)
	}
	hash, err := ComputeInputHash(&o)
	if err != nil {
		t.Fatal(err)
	}
	managedFile(t, fleet, managedSSHImageBase+"/"+managedSSHReleaseFile, managedReleaseFixture("release-2", strings.Repeat("b", 64)))
	if err := VerifyApplyPlanInput(&Plan{InputHash: hash}, &o); !errors.Is(err, ErrPlanInputDrift) {
		t.Fatalf("changed explicit release was not rejected: %v", err)
	}
}

func TestManagedSSHImagesLocalStarterPlan(t *testing.T) {
	o := validBase()
	o.Repo, o.Sets = t.TempDir(), fcProfileValues()
	o.FleetMode = FleetNewRepo
	for _, path := range starterShapeMarkers {
		managedFile(t, o.Repo, path, nil)
	}
	rel := filepath.Join(managedSSHImageBase, managedSSHReleaseFile)
	body := managedReleaseFixture("release-1", strings.Repeat("a", 64))
	path := managedFile(t, o.Repo, rel, body)
	digest, err := ValidateManagedSSHImageRelease(path, true)
	if err != nil {
		t.Fatal(err)
	}
	plan, err := BuildPlan(&o, FleetState{})
	if err != nil {
		t.Fatal(err)
	}
	var preview strings.Builder
	plan.Render(&preview)
	if plan.StarterManagedSSHImagesDigest == nil || *plan.StarterManagedSSHImagesDigest != digest ||
		!strings.Contains(preview.String(), managedSSHImagesOverlay+"/") || !strings.Contains(preview.String(), "release-1 ("+digest+")") {
		t.Fatalf("local release was missing from preview:\n%s", preview.String())
	}
	saved := filepath.Join(t.TempDir(), "plan.json")
	if err := WritePlanFile(plan, saved); err != nil {
		t.Fatal(err)
	}
	plan, err = LoadPlan(saved)
	if err != nil {
		t.Fatal(err)
	}
	if err := VerifyApplyPlanInput(plan, &o); err != nil {
		t.Fatal(err)
	}
	spec := o.VMStorage()
	managedFile(t, o.Repo, rel, append(body, '\n'))
	runner := &fakeScriptRunner{}
	err = Scaffold(context.Background(), ScaffoldOptions{Plan: plan, FleetRepo: o.Repo, Sets: o.Sets, VMStorage: spec, NodeExternalIP: o.NodeExternalIP, Runner: runner})
	if !errors.Is(err, ErrPlanInputDrift) || len(runner.calls) != 0 {
		t.Fatalf("scaffold accepted changed bytes after replay verification: %v", err)
	}
	changed, err := BuildPlan(&o, FleetState{})
	if err != nil || changed.InputHash == plan.InputHash {
		t.Fatalf("new release bytes must alter the input hash: %v", err)
	}
	if err := VerifyApplyPlanInput(plan, &o); !errors.Is(err, ErrPlanInputDrift) {
		t.Fatalf("replay accepted changed bytes: %v", err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := VerifyApplyPlanInput(plan, &o); !errors.Is(err, ErrPlanInputDrift) {
		t.Fatalf("replay accepted removed release: %v", err)
	}
	absent, err := BuildPlan(&o, FleetState{})
	if err != nil {
		t.Fatal(err)
	}
	preview.Reset()
	absent.Render(&preview)
	if absent.StarterManagedSSHImagesDigest == nil || *absent.StarterManagedSSHImagesDigest != "" || strings.Contains(preview.String(), managedSSHImagesOverlay) {
		t.Fatalf("reviewed absence was not recorded accurately")
	}
	o.ManagedSSHImages = "on"
	if _, err := BuildPlan(&o, FleetState{}); err == nil {
		t.Fatal("required release missing from a local starter was accepted")
	}
	o.ManagedSSHImages = "auto"
	managedFile(t, o.Repo, rel, body)
	if err := VerifyApplyPlanInput(absent, &o); !errors.Is(err, ErrPlanInputDrift) {
		t.Fatalf("replay accepted a newly added release: %v", err)
	}
	site := strings.Replace(string(body), `"checksum":`, `"secretRef":"site-auth","checksum":`, 1)
	managedFile(t, o.Repo, rel, []byte(site))
	if _, err := BuildPlan(&o, FleetState{}); err == nil {
		t.Fatal("plan accepted site-specific credentials in the public starter")
	}
}

func TestManagedSSHImagesDeferredStarterPlan(t *testing.T) {
	o := validBase()
	o.FleetMode, o.Repo, o.Sets = FleetNewRepo, t.TempDir(), fcProfileValues()
	o.StarterRef = "oci://registry.example.test/starter@sha256:" + strings.Repeat("b", 64)
	plan, err := BuildPlan(&o, FleetState{})
	if err != nil {
		t.Fatal(err)
	}
	var preview strings.Builder
	plan.Render(&preview)
	if plan.StarterManagedSSHImagesDigest != nil || !strings.Contains(preview.String(), "or built on this installation") {
		t.Fatalf("greenfield preview omitted conditional starter images")
	}
	for _, path := range starterShapeMarkers {
		managedFile(t, o.Repo, path, nil)
	}
	managedFile(t, o.Repo, filepath.Join(managedSSHImageBase, managedSSHReleaseFile), managedReleaseFixture("release-1", strings.Repeat("a", 64)))
	if err := VerifyApplyPlanInput(plan, &o); err != nil {
		t.Fatalf("greenfield plan cannot resume after extraction: %v", err)
	}
	spec := o.VMStorage().managedSSHImages
	if err := spec.resolveRelease(o.Repo); err != nil || spec.release == nil {
		t.Fatalf("greenfield replay omitted extracted release: %v", err)
	}

	oldRef := "oci://registry.example.test/starter@sha256:" + strings.Repeat("c", 64)
	managedFile(t, o.Repo, ".starter-version", []byte("installedRef: "+oldRef+"\n"))
	replacing, err := BuildPlan(&o, FleetState{})
	if err != nil || replacing.StarterManagedSSHImagesDigest != nil {
		t.Fatalf("plan reviewed the old starter scheduled for replacement: %v", err)
	}
}

func TestManagedSSHImageUpgradeIsAdditive(t *testing.T) {
	fleet, target := managedFleetFixture(t)
	cluster := "clusters/" + target + "/"
	overlay := cluster + managedSSHImagesOverlay + "/"
	record := managedFile(t, fleet, "first.json", managedReleaseFixture("release-1", strings.Repeat("a", 64)))
	release, err := loadManagedSSHImageRelease(record)
	if err != nil {
		t.Fatal(err)
	}
	profile, _ := preparedVMStorageFrom(nil)
	name := release.Images[0].name(profile)
	if err := PrepareManagedSSHImages(fleet, target, record, io.Discard); err != nil {
		t.Fatal(err)
	}
	indexBefore := readManagedFile(t, fleet, cluster+"kustomization.yaml")
	if strings.Count(indexBefore, managedSSHImagesOverlay) != 1 || !strings.Contains(indexBefore, "# preserve other operators' comments") {
		t.Fatalf("unexpected root wiring:\n%s", indexBefore)
	}
	if _, err := os.Stat(filepath.Join(fleet, cluster, "rbd-vm.yaml")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("managed images changed legacy VM storage wiring: %v", err)
	}
	dvPath := overlay + name + "/import/datavolume.yaml"
	dvBefore := readManagedFile(t, fleet, dvPath)
	var dv managedObject
	if err := yamlmarshal.Unmarshal([]byte(dvBefore), &dv); err != nil {
		t.Fatal(err)
	}
	if dv["kind"] != "DataVolume" || !strings.Contains(dvBefore, "storage.usePopulator: \"false\"") ||
		!strings.Contains(dvBefore, "volumeMode: Block") || !strings.Contains(dvBefore, "ReadWriteMany") ||
		strings.Contains(dvBefore, "golden-image") {
		t.Fatalf("unexpected DataVolume:\n%s", dvBefore)
	}
	snap := readManagedFile(t, fleet, overlay+name+"/snapshot/volumesnapshot.yaml")
	if !strings.Contains(snap, "volumeSnapshotClassName: rbd-vm-golden") || !strings.Contains(snap, "persistentVolumeClaimName: "+name) {
		t.Fatalf("unexpected VolumeSnapshot:\n%s", snap)
	}
	rollout := readManagedFile(t, fleet, overlay+"rollout-"+name+".yaml")
	if strings.Count(rollout, "deletionPolicy: Orphan") != 2 || !strings.Contains(rollout, "status.phase == 'Succeeded'") ||
		!strings.Contains(rollout, "cdi.kubevirt.io/storage.import.checksum") || !strings.Contains(rollout, "- name: "+name+"-import") {
		t.Fatalf("unexpected rollout:\n%s", rollout)
	}
	unchanged := managedFile(t, fleet, "repeat.json", managedReleaseFixture("release-2", strings.Repeat("a", 64)))
	if err := PrepareManagedSSHImages(fleet, target, unchanged, io.Discard); err != nil {
		t.Fatal(err)
	}
	second := managedFile(t, fleet, "second.json", managedReleaseFixture("release-3", strings.Repeat("b", 64)))
	if err := PrepareManagedSSHImages(fleet, target, second, io.Discard); err != nil {
		t.Fatal(err)
	}
	index := readManagedFile(t, fleet, overlay+"kustomization.yaml")
	if strings.Count(index, "rollout-") != 2 || strings.Count(index, name) != 1 || !strings.Contains(index, "../../../../platform") {
		t.Fatalf("unexpected additive overlay:\n%s", index)
	}
	conflict := managedFile(t, fleet, "conflict.json", managedReleaseFixture("release-1", strings.Repeat("c", 64)))
	if err := PrepareManagedSSHImages(fleet, target, conflict, io.Discard); err == nil || !strings.Contains(err.Error(), "already has different content") {
		t.Fatalf("rewriting an immutable release: %v", err)
	}
	if before, now := dvBefore, readManagedFile(t, fleet, dvPath); before != now {
		t.Fatal("previous DataVolume changed during the upgrade")
	}
	if before, now := indexBefore, readManagedFile(t, fleet, cluster+"kustomization.yaml"); before != now {
		t.Fatal("existing cluster wiring changed during the upgrade")
	}
}

func TestManagedSSHImagePlacementBeforeScaffolding(t *testing.T) {
	profile, err := preparedVMStorageFrom(nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ name, storage, snapshot string }{
		{"storage", "different-block", profile.snapshot},
		{"snapshot", profile.class, "different-retain"},
		{"matching", profile.class, profile.snapshot},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fleet, target := managedFleetFixture(t)
			cluster := filepath.Join(fleet, "clusters", target)
			index := readManagedFile(t, cluster, "kustomization.yaml")
			body := string(managedReleaseFixture("release-1", strings.Repeat("a", 64)))
			placement := fmt.Sprintf(`"placement":{"storageClass":%q,"snapshotClass":%q},`, tc.storage, tc.snapshot)
			record := managedFile(t, fleet, "placement.json", []byte(strings.Replace(body, "{", "{"+placement, 1)))
			err := PrepareManagedSSHImages(fleet, target, record, io.Discard)
			_, statErr := os.Stat(filepath.Join(cluster, managedSSHImagesOverlay))
			if tc.name == "matching" {
				if err != nil || statErr != nil {
					t.Fatalf("matching placement: %v, %v", err, statErr)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), "differs from target") {
				t.Fatalf("unexpected result: %v", err)
			}
			if !errors.Is(statErr, os.ErrNotExist) || index != readManagedFile(t, cluster, "kustomization.yaml") {
				t.Fatal("mismatched placement modified the overlay")
			}
		})
	}
}
