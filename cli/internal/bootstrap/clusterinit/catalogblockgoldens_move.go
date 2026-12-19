package clusterinit

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

// MoveCatalogBlockGoldens prepares a local Fleet change. No API credentials
// are needed. Both profiles are explicit so a missing file cannot silently
// select the default. The original, reviewed imports are the rollback path.
func MoveCatalogBlockGoldens(fleet, target, previousFile string, out io.Writer) error {
	previous, profile, err := loadClassMove(fleet, target, previousFile)
	if err != nil {
		return err
	}
	cluster := filepath.Join(fleet, "clusters", target)
	if err := checkCatalogFluxCEL(filepath.Join(cluster, "flux-system", "gotk-components.yaml")); err != nil {
		return err
	}
	return writeCatalogBlockGoldens(fleet, target, catalogBlockOptions{profile: profile, previous: &previous}, out)
}

// Resolve only the families the target actually selects. Check every source
// before writing anything. A move must never promote a different release or
// replace a manually maintained selection.
func resolveCatalogMove(fleet, target string, previous, profile preparedVMStorage) ([]catalogBlockCandidate, []string, error) {
	cluster := filepath.Join(fleet, "clusters", target)
	platform, err := os.ReadFile(filepath.Join(cluster, "platform.yaml"))
	if err != nil {
		return nil, nil, err
	}
	if _, _, err := patchCatalogPlacement(strings.Split(string(platform), "\n")); err != nil {
		return nil, nil, fmt.Errorf("cannot move Block selections: %w", err)
	}
	dir := filepath.Join(cluster, catalogBlockGoldensOverlay)
	docs, err := readFleetObjects(filepath.Join(dir, "kustomization.yaml"))
	if err != nil {
		return nil, nil, err
	}
	if len(docs) != 1 {
		return nil, nil, fmt.Errorf("expected a single Block catalog index")
	}
	resources, _, err := unstructured.NestedStringSlice(docs[0].Object, "resources")
	if err != nil {
		return nil, nil, err
	}
	listed := map[string]bool{}
	for _, name := range resources {
		listed[name] = true
	}
	var candidates []catalogBlockCandidate
	var updates []string
	for _, path := range resources {
		if strings.HasPrefix(path, "select-") {
			return nil, nil, fmt.Errorf("%s is an operator-owned selection, refusing to move it", path)
		}
		if !strings.HasSuffix(path, "-selection.yaml") {
			continue
		}
		if filepath.Base(path) != path || !strings.HasPrefix(path, "catalog-") {
			return nil, nil, fmt.Errorf("unexpected selection path %q", path)
		}
		layer, _, err := readSingleFleetObject(filepath.Join(dir, path), fluxKustomizeAPI, "Kustomization")
		if err != nil {
			return nil, nil, err
		}
		prefix := "./clusters/" + target + "/" + catalogBlockGoldensOverlay + "/"
		leaf := strings.TrimPrefix(fleetResourceString(layer, "spec", "path"), prefix)
		name, ok := strings.CutSuffix(leaf, "/selection")
		if !ok || !strings.HasPrefix(name, "catalog-") || filepath.Base(name) != name || !listed["rollout-"+name+".yaml"] {
			return nil, nil, fmt.Errorf("selection %s does not point at a generated candidate", path)
		}
		sel, _, err := readSingleFleetObject(filepath.Join(dir, leaf, "selection.yaml"), "kube-dc.com/v1", "GoldenImageSelection")
		if err != nil {
			return nil, nil, err
		}
		family := fleetResourceString(sel, "spec", "family")
		if !vmGoldenNameRegex.MatchString(family) || path != catalogSelectionLayerName(family)+".yaml" {
			return nil, nil, fmt.Errorf("unexpected selection family in %s", path)
		}
		old, err := readBlockCatalogCandidate(fleet, target, family, true, previous)
		if err != nil {
			return nil, nil, err
		}
		next, err := readBlockCatalogCandidate(fleet, target, family, true, profile)
		if err != nil {
			return nil, nil, err
		}
		if old.selectsOther != "" || next.selectsOther != "" || len(next.selectBody) == 0 || old.releaseDigest != next.releaseDigest {
			return nil, nil, fmt.Errorf("refusing to change the selected release for %s", family)
		}
		// Allow a retry, including after an interrupted multi-file write.
		expected := old
		if name == next.name {
			expected = next
		}
		if name != expected.name {
			return nil, nil, fmt.Errorf("%s differs from the saved profile or reviewed release: found %s, expected %s or %s", family, name, old.name, next.name)
		}
		files := map[string][]byte{}
		if err := renderCatalogBlockCandidate(target, expected, "rollout-"+name+".yaml", files); err != nil {
			return nil, nil, err
		}
		for rel, want := range files {
			got, err := os.ReadFile(filepath.Join(dir, rel))
			if err != nil {
				return nil, nil, err
			}
			if !bytes.Equal(got, want) {
				return nil, nil, fmt.Errorf("changed catalog render at %s differs from this CLI, check the rendering version and operator edits", rel)
			}
		}
		candidates = append(candidates, next)
		if name != next.name {
			updates = append(updates, path)
		}
	}
	if len(candidates) == 0 {
		return nil, nil, fmt.Errorf("no generated Block selections in %s", dir)
	}
	return candidates, updates, nil
}
