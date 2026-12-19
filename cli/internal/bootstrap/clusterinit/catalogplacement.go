package clusterinit

import (
	"fmt"
	"path/filepath"
	"regexp"
	"strings"

	"gopkg.in/yaml.v3"
)

// Merge only the class names. Enabling the catalog or changing admission
// requires separate approval. Substitution follows the same variables as the
// site builder on each reconciliation, including a later placement change.
const catalogPlacementBody = `apiVersion: helm.toolkit.fluxcd.io/v2
kind: HelmRelease
metadata:
  name: kube-dc
  namespace: kube-dc
spec:
  values:
    backend:
      vmSSH:
        projectCatalog:
          storageClass: "${VM_PREPARED_STORAGE_CLASS:=` + managedSSHStorageClass + `}"
          snapshotClass: "${VM_PREPARED_SNAPSHOT_CLASS:=` + managedSSHSnapshotClass + `}"`

const catalogPlacementPatch = `    - target:
        kind: HelmRelease
        name: kube-dc
        namespace: kube-dc
      patch: |`

func wireProjectCatalogPlacement(clusterDir string) error {
	return patchFileLines(filepath.Join(clusterDir, "platform.yaml"), patchCatalogPlacement)
}

func patchCatalogPlacement(lines []string) ([]string, bool, error) {
	var before, after struct{ Spec struct{ Patches []yaml.Node } }
	body := strings.Join(lines, "\n")
	if err := yaml.Unmarshal([]byte(body), &before); err != nil {
		return nil, false, err
	}
	found := false
	for _, raw := range before.Spec.Patches {
		var entry struct {
			Target struct{ Kind, Name, Namespace string }
			Patch  string
		}
		if err := raw.Decode(&entry); err != nil {
			return nil, false, err
		}
		// Flux accepts an omitted selector and regular expressions. A
		// broad match must not hide an operator-owned placement patch.
		if !strings.Contains(entry.Patch, "projectCatalog") {
			continue
		}
		target := entry.Target
		if !placementMatch(target.Kind, "HelmRelease") || !placementMatch(target.Name, "kube-dc") ||
			!placementMatch(target.Namespace, "kube-dc") {
			continue
		}
		// Only accept the generated patch as our own. Do not treat
		// substitutions in comments or other values as placement.
		if target.Kind == "HelmRelease" && target.Name == "kube-dc" && target.Namespace == "kube-dc" &&
			strings.TrimSpace(entry.Patch) == catalogPlacementBody {
			found = true
			continue
		}
		return nil, false, fmt.Errorf("platform.yaml already specifies an operator-managed Project catalog")
	}
	if found {
		return lines, false, nil
	}
	entry := strings.Split(catalogPlacementPatch, "\n")
	for _, line := range strings.Split(catalogPlacementBody, "\n") {
		entry = append(entry, "        "+line)
	}
	out, changed, err := appendPlatformPatch(lines, entry)
	if err != nil {
		return nil, false, err
	}
	if err := yaml.Unmarshal([]byte(strings.Join(out, "\n")), &after); err != nil || len(after.Spec.Patches) != len(before.Spec.Patches)+1 {
		return nil, false, fmt.Errorf("cannot safely append Project catalog placement to platform.yaml spec.patches")
	}
	return out, changed, nil
}

// Treat an invalid selector conservatively. Flux will reject the patch.
func placementMatch(pattern, value string) bool {
	if pattern == "" {
		return true
	}
	match, err := regexp.MatchString("^(?:"+pattern+")$", value)
	return err != nil || match
}
