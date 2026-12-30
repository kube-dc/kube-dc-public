package clusterinit

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	yamlmarshal "sigs.k8s.io/yaml"
)

// Only the platform repository contains the private image builders. Once
// present, every missing or unreadable fixture is a test failure.
func requireManagedImageSources(t *testing.T) {
	t.Helper()
	if _, err := os.Stat(filepath.Join("..", "..", "..", "..", "images")); os.IsNotExist(err) {
		t.Skip("private image sources are outside the public CLI mirror")
	} else if err != nil {
		t.Fatal(err)
	}
}

// The manager's Project image catalog parses the same release files with
// internal/vmssh ParseManagedRootRelease (TestParseManagedRootRelease* in the
// root module). Both modules check the published release and the same
// invalid variants, so the installer and the manager accept the same files.
func TestManagedSSHReleaseParityWithTheManager(t *testing.T) {
	requireManagedImageSources(t)
	releases, err := filepath.Glob(filepath.Join("..", "..", "..", "..", "images", "vm-ssh", "releases", "managed-ssh-*.json"))
	if err != nil || len(releases) == 0 {
		t.Fatalf("no published releases: %v", err)
	}
	for _, release := range releases {
		if _, err := loadManagedSSHImageRelease(release); err != nil {
			t.Fatalf("the published release %s is refused: %v", filepath.Base(release), err)
		}
	}
	published := filepath.Join("..", "..", "..", "..", "images", "vm-ssh", "releases", "managed-ssh-r1-20261128.json")
	raw, err := os.ReadFile(published)
	if err != nil {
		t.Fatal(err)
	}
	for name, mutate := range map[string]func(map[string]any){
		"root login":             func(doc map[string]any) { releaseImageAt(doc, 1)["cloudUser"] = "root" },
		"managed login":          func(doc map[string]any) { releaseImageAt(doc, 1)["cloudUser"] = "kdc-vm-1" },
		"invalid login":          func(doc map[string]any) { releaseImageAt(doc, 1)["cloudUser"] = "admin,root" },
		"duplicate family":       func(doc map[string]any) { releaseImageAt(doc, 1)["family"] = releaseImageAt(doc, 0)["family"] },
		"duplicate os":           func(doc map[string]any) { releaseImageAt(doc, 1)["catalogOS"] = releaseImageAt(doc, 0)["catalogOS"] },
		"release id":             func(doc map[string]any) { delete(doc, "release") },
		"boot test":              func(doc map[string]any) { releaseImageAt(doc, 0)["bootTest"] = "skipped" },
		"filesystem":             func(doc map[string]any) { releaseImageAt(doc, 0)["volumeMode"] = "Filesystem" },
		"missing snapshot class": func(doc map[string]any) { doc["placement"] = map[string]string{"storageClass": "example-block"} },
		"invalid storage class": func(doc map[string]any) {
			doc["placement"] = map[string]string{"storageClass": "Bad/Class", "snapshotClass": "retain"}
		},
		"invalid snapshot class": func(doc map[string]any) {
			doc["placement"] = map[string]string{"storageClass": "block", "snapshotClass": "bad_class"}
		},
		"firmware":      func(doc map[string]any) { releaseImageAt(doc, 0)["firmware"] = "auto" },
		"explicit bios": func(doc map[string]any) { releaseImageAt(doc, 0)["firmware"] = "bios" },
	} {
		var doc map[string]any
		if err := json.Unmarshal(raw, &doc); err != nil {
			t.Fatal(err)
		}
		mutate(doc)
		body, _ := json.Marshal(doc)
		path := filepath.Join(t.TempDir(), "release.json")
		if err := os.WriteFile(path, body, 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := loadManagedSSHImageRelease(path); err == nil {
			t.Errorf("%s: the installer accepted a release the manager refuses", name)
		}
	}
	var qualified map[string]any
	if err := json.Unmarshal(raw, &qualified); err != nil {
		t.Fatal(err)
	}
	releaseImageAt(qualified, 0)["firmware"] = "efi"
	body, err := json.Marshal(qualified)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "efi-release.json")
	if err := os.WriteFile(path, body, 0o600); err != nil {
		t.Fatal(err)
	}
	release, err := loadManagedSSHImageRelease(path)
	if err != nil || release.Images[0].Firmware != "efi" {
		t.Fatalf("qualified EFI release did not preserve its firmware: %v", err)
	}
}

func releaseImageAt(doc map[string]any, i int) map[string]any {
	return doc["images"].([]any)[i].(map[string]any)
}

// The overlay selects the prepared release for the manager's Project image
// catalog: ConfigMap vm-ssh-managed-images holds the exact release file, and
// a newer release moves only the selection (kube-dc contract §14 D2, RP07).
func TestManagedSSHImagesSelectTheReleaseForTheManager(t *testing.T) {
	fleet, target := managedFleetFixture(t)
	overlay := "clusters/" + target + "/" + managedSSHImagesOverlay + "/"
	first := managedFile(t, fleet, "first.json", managedReleaseFixture("release-1", strings.Repeat("a", 64)))
	if err := PrepareManagedSSHImages(fleet, target, first, io.Discard); err != nil {
		t.Fatal(err)
	}
	selected := func() (map[string]any, string) {
		t.Helper()
		var cm map[string]any
		if err := yamlmarshal.Unmarshal([]byte(readManagedFile(t, fleet, overlay+managedSSHSelectedRelease)), &cm); err != nil {
			t.Fatal(err)
		}
		return cm, cm["data"].(map[string]any)[managedSSHReleaseFile].(string)
	}
	cm, raw := selected()
	want, _ := os.ReadFile(first)
	metadata := cm["metadata"].(map[string]any)
	if cm["kind"] != "ConfigMap" || metadata["name"] != "vm-ssh-managed-images" || metadata["namespace"] != managedSSHNamespace || raw != string(want) {
		t.Fatalf("selected release ConfigMap %+v", cm)
	}
	if !strings.Contains(readManagedFile(t, fleet, overlay+"kustomization.yaml"), managedSSHSelectedRelease) {
		t.Fatal("the selected release is not in the overlay")
	}
	second := managedFile(t, fleet, "second.json", managedReleaseFixture("release-2", strings.Repeat("b", 64)))
	if err := PrepareManagedSSHImages(fleet, target, second, io.Discard); err != nil {
		t.Fatal(err)
	}
	want2, _ := os.ReadFile(second)
	if _, raw := selected(); raw != string(want2) {
		t.Fatal("a newer release did not move the selection")
	}
	if readManagedFile(t, fleet, overlay+"releases/release-1.json") == "" {
		t.Fatal("the older release was removed")
	}
	if strings.Count(readManagedFile(t, fleet, overlay+"kustomization.yaml"), managedSSHSelectedRelease) != 1 {
		t.Fatal("the selection is listed twice")
	}
	checkDigest := func(raw string, cm map[string]any) {
		t.Helper()
		annotations := cm["metadata"].(map[string]any)["annotations"].(map[string]any)
		sum := sha256.Sum256([]byte(raw))
		if annotations["security.kube-dc.com/vm-ssh-release-sha256"] != hex.EncodeToString(sum[:]) {
			t.Fatalf("the sha256 annotation does not match the data: %v", annotations)
		}
	}
	cm, raw = selected()
	checkDigest(raw, cm)
	// The same release again is a no-op: identical bytes, one entry.
	before := readManagedFile(t, fleet, overlay+managedSSHSelectedRelease)
	if err := PrepareManagedSSHImages(fleet, target, second, io.Discard); err != nil {
		t.Fatal(err)
	}
	if readManagedFile(t, fleet, overlay+managedSSHSelectedRelease) != before ||
		strings.Count(readManagedFile(t, fleet, overlay+"kustomization.yaml"), managedSSHSelectedRelease) != 1 {
		t.Fatal("re-running the same release changed the selection")
	}
	// Rolling back to the first release moves the selection back and keeps the
	// newer release's files.
	if err := PrepareManagedSSHImages(fleet, target, first, io.Discard); err != nil {
		t.Fatal(err)
	}
	cm, raw = selected()
	if raw != string(want) || cm["metadata"].(map[string]any)["annotations"].(map[string]any)["security.kube-dc.com/vm-ssh-release"] != "release-1" {
		t.Fatal("a rollback did not move the selection back")
	}
	checkDigest(raw, cm)
	if readManagedFile(t, fleet, overlay+"releases/release-2.json") == "" {
		t.Fatal("the rollback removed the newer release")
	}
}

// A release the selected ConfigMap cannot carry is refused before any file is
// written: one byte over the API server's 1 MiB key-plus-value limit, or bytes
// that are not valid UTF-8 (YAML would rewrite them).
func TestManagedSSHImagesRefuseAReleaseTheConfigMapCannotCarry(t *testing.T) {
	limit := 1<<20 - len(managedSSHReleaseFile)
	if maxManagedSSHRelease != limit {
		t.Fatalf("bound %d, want %d", maxManagedSSHRelease, limit)
	}
	valid := managedReleaseFixture("release-1", strings.Repeat("a", 64))
	pad := func(n int) []byte {
		body := append([]byte{}, valid[:len(valid)-1]...)
		body = append(body, []byte(`,"padding":"`)...)
		for len(body) < n-2 {
			body = append(body, 'x')
		}
		return append(body, '"', '}')
	}
	for name, body := range map[string][]byte{
		"over the ConfigMap limit": pad(limit + 1),
		"invalid UTF-8":            append(append([]byte{}, valid[:len(valid)-1]...), []byte(",\"padding\":\"\xff\"}")...),
	} {
		fleet, target := managedFleetFixture(t)
		release := managedFile(t, fleet, "release.json", body)
		if err := PrepareManagedSSHImages(fleet, target, release, io.Discard); err == nil {
			t.Errorf("%s: the release was accepted", name)
		}
		if _, err := os.Stat(filepath.Join(fleet, "clusters", target, managedSSHImagesOverlay)); !os.IsNotExist(err) {
			t.Errorf("%s: the overlay was written: %v", name, err)
		}
	}
	fleet, target := managedFleetFixture(t)
	if err := PrepareManagedSSHImages(fleet, target, managedFile(t, fleet, "release.json", pad(limit)), io.Discard); err != nil {
		t.Fatalf("a release of exactly the limit was refused: %v", err)
	}
}
