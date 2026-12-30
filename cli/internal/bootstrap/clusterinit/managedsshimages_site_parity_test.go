package clusterinit

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// The site bake (images/qga-bake/site_bake.py) writes the candidates and the
// selection itself, without the CLI. Its record must pass the installer's
// release checks, and its DataVolume and VolumeSnapshot must be the objects
// this renderer writes: test_site_bake.py compares its own rendering with
// the same golden file (docs/prd/vm-ssh-site-images.md S7).
// UPDATE_GOLDEN=1 rewrites site-candidates.golden.yaml.
func TestSiteBakeCandidatesMatchTheCLI(t *testing.T) {
	requireManagedImageSources(t)
	testdata := filepath.Join("..", "..", "..", "..", "images", "qga-bake", "testdata")
	recordPath := filepath.Join(testdata, "site-record.golden.json")
	release, err := loadManagedSSHImageRelease(recordPath)
	if err != nil {
		t.Fatalf("the site bake record is refused: %v", err)
	}
	if err := release.validatePublicStarter(); err != nil {
		t.Fatalf("the site bake record has site-specific references: %v", err)
	}
	profile := preparedVMStorage{class: managedSSHStorageClass, snapshot: managedSSHSnapshotClass, driver: managedSSHDriver}
	var rendered bytes.Buffer
	for i, image := range release.Images {
		if image.CloudUser == "" {
			t.Fatalf("site record has no cloud user for %s", image.Family)
		}
		files := map[string][]byte{}
		name := image.name(profile)
		if err := renderManagedSSHImage(files, image, "rollout.yaml", filepath.Join(name, "import"), filepath.Join(name, "snapshot"), "./"+name, profile); err != nil {
			t.Fatal(err)
		}
		if i > 0 {
			rendered.WriteString("---\n")
		}
		rendered.Write(files[filepath.Join(name, "import", "datavolume.yaml")])
		rendered.WriteString("---\n")
		rendered.Write(files[filepath.Join(name, "snapshot", "volumesnapshot.yaml")])
	}
	golden := filepath.Join(testdata, "site-candidates.golden.yaml")
	if os.Getenv("UPDATE_GOLDEN") != "" {
		if err := os.WriteFile(golden, rendered.Bytes(), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(golden)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(rendered.Bytes(), want) {
		t.Fatalf("the CLI renders other candidates than %s; rerun with UPDATE_GOLDEN=1 and check test_site_bake.py", golden)
	}
	var doc struct {
		Images []map[string]any `json:"images"`
	}
	raw, _ := os.ReadFile(recordPath)
	if err := json.Unmarshal(raw, &doc); err != nil || len(doc.Images) != 14 {
		t.Fatalf("expected fourteen families in the site record: %v", err)
	}
}
