package selfupdate

import (
	"os"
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
			Name string `yaml:"name_template"`
		}
		Snapshot struct {
			Version string `yaml:"version_template"`
		}
	}
	if err := yaml.Unmarshal(raw, &cfg); err != nil {
		t.Fatal(err)
	}
	if len(cfg.Archives) != 1 || !slices.Equal(cfg.Archives[0].Formats, []string{"binary"}) {
		t.Fatal("the updater needs raw binaries in archives.formats")
	}
	if cfg.Checksum.Name != "checksums.txt" || cfg.Snapshot.Version == "" {
		t.Fatal("expected checksums.txt and a snapshot.version_template")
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
