package selfupdate

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"text/template"

	"gopkg.in/yaml.v3"
)

// The updater fetches individual executables by name. A valid archive
// configuration that wraps them in tarballs would still break updates.
func TestGoReleaserProducesUpdaterAssets(t *testing.T) {
	raw, err := os.ReadFile("../../.goreleaser.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var cfg struct {
		Project string `yaml:"project_name"`
		Builds  []struct {
			Goos, Goarch []string
		}
		Archives []struct {
			Formats []string
			Name    string `yaml:"name_template"`
		}
		Checksum struct {
			Name           string `yaml:"name_template"`
			Algorithm      string
			Disable, Split bool
		}
		Snapshot struct {
			Version string `yaml:"version_template"`
		}
		Release struct {
			Prerelease string
			MakeLatest string `yaml:"make_latest"`
		}
	}
	if err := yaml.Unmarshal(raw, &cfg); err != nil {
		t.Fatal(err)
	}
	if len(cfg.Archives) != 1 || !slices.Equal(cfg.Archives[0].Formats, []string{"binary"}) {
		t.Fatal("the updater needs raw binaries in archives.formats")
	}
	if cfg.Checksum.Name != "checksums.txt" || cfg.Checksum.Algorithm != "sha256" || cfg.Checksum.Disable || cfg.Checksum.Split {
		t.Fatal("the updater needs one SHA-256 list named checksums.txt")
	}
	if cfg.Snapshot.Version == "" {
		t.Fatal("expected snapshot.version_template")
	}
	if cfg.Release.Prerelease != "true" || cfg.Release.MakeLatest != "false" {
		t.Fatal("a candidate must remain a prerelease until explicitly promoted")
	}
	if len(cfg.Builds) != 1 {
		t.Fatalf("expected one CLI build, got %d", len(cfg.Builds))
	}
	name, err := template.New("asset").Option("missingkey=error").Parse(cfg.Archives[0].Name)
	if err != nil {
		t.Fatal(err)
	}
	build := cfg.Builds[0]
	for _, platform := range []string{"linux", "darwin", "windows"} {
		for _, arch := range []string{"amd64", "arm64"} {
			if !slices.Contains(build.Goos, platform) || !slices.Contains(build.Goarch, arch) {
				t.Errorf("missing CLI target %s/%s", platform, arch)
			}
			var asset strings.Builder
			if err := name.Execute(&asset, map[string]string{
				"ProjectName": cfg.Project, "Os": platform, "Arch": arch,
			}); err != nil {
				t.Fatal(err)
			}
			if platform == "windows" {
				asset.WriteString(".exe")
			}
			updater := Updater{GOOS: platform, GOARCH: arch}
			if want := updater.AssetName(); asset.String() != want {
				t.Errorf("release builds %q, updater requests %q", asset.String(), want)
			}
		}
	}
}

// GoReleaser puts the binaries in platform-specific subdirectories. The
// upload names in artifacts.json are the ones the updater will request.
func TestGoReleaserSnapshot(t *testing.T) {
	if os.Getenv("KUBE_DC_VERIFY_SNAPSHOT") != "1" {
		t.Skip("run make release-snapshot to check actual artifacts")
	}
	read := func(name string) []byte {
		t.Helper()
		if !filepath.IsLocal(name) {
			t.Fatalf("unexpected artifact path %q", name)
		}
		data, err := os.ReadFile(filepath.Join("../..", name))
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	var artifacts []struct{ Name, Path, Type string }
	if err := json.Unmarshal(read("dist/artifacts.json"), &artifacts); err != nil {
		t.Fatal(err)
	}
	sums := read("dist/checksums.txt")
	for _, platform := range []string{"linux", "darwin", "windows"} {
		for _, arch := range []string{"amd64", "arm64"} {
			updater := Updater{GOOS: platform, GOARCH: arch}
			name := updater.AssetName()
			var path string
			for _, a := range artifacts {
				if a.Type == "Binary" && a.Name == name {
					if path != "" {
						t.Fatalf("duplicate release binary %s", name)
					}
					path = a.Path
				}
			}
			if path == "" {
				t.Fatalf("missing release binary %s", name)
			}
			data := read(path)
			sum := sha256.Sum256(data)
			if len(data) == 0 || !slices.Contains(strings.Split(string(sums), "\n"), hex.EncodeToString(sum[:])+"  "+name) {
				t.Fatalf("missing or incorrect SHA-256 for %s", name)
			}
		}
	}
}
