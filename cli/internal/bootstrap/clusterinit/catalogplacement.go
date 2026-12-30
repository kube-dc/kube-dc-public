package clusterinit

import (
	"fmt"
	"path/filepath"
	"regexp"
	"strings"

	"gopkg.in/yaml.v3"
)

// Keep storage moves independent of signing and enrollment. Both kinds
// of generated patch track the site builder's storage substitutions.
const catalogRelease = `apiVersion: helm.toolkit.fluxcd.io/v2
kind: HelmRelease
metadata:
  name: kube-dc
  namespace: kube-dc
spec:
  values:
    backend:
      vmSSH:`

const catalogClasses = `
          storageClass: "${VM_PREPARED_STORAGE_CLASS:=` + managedSSHStorageClass + `}"
          snapshotClass: "${VM_PREPARED_SNAPSHOT_CLASS:=` + managedSSHSnapshotClass + `}"`

const catalogPlacementBody = catalogRelease + `
        projectCatalog:` + catalogClasses

// Only a new installation that selects managed images receives these
// defaults. The chart still evaluates its OpenBao, webhook, Console API
// and replica requirements. Use the same host as the Fleet backend route.
const freshCatalogBody = catalogRelease + `
        certificateSigner: true
        launcherAudience: "urn:kube-dc:vm-ssh:backend.${DOMAIN}"
        autoEnrollment: true
        projectCatalog:
          mode: "dynamic"` + catalogClasses

const catalogPlacementPatch = `    - target:
        kind: HelmRelease
        name: kube-dc
        namespace: kube-dc
      patch: |`

func wireProjectCatalogPlacement(clusterDir string) error {
	return patchFileLines(filepath.Join(clusterDir, "platform.yaml"), patchCatalogPlacement)
}

// Use the installation's existing ConfigMap as the only trust source. Append
// to the starter's valuesFrom list so chart secrets survive and a CA rotation
// updates both consumers of the enrollment bundle.
const freshCatalogCA = `- op: add
  path: /spec/valuesFrom/-
  value:
    kind: ConfigMap
    name: ` + trustedCAConfigMap + `
    valuesKey: ` + trustedCAKey + `
    targetPath: backend.vmSSH.ephemeralCreateCABundle`

func wireFreshManagedSSH(clusterDir string, privateCA bool) error {
	return patchFileLines(filepath.Join(clusterDir, "platform.yaml"), func(lines []string) ([]string, bool, error) {
		out, changed, err := appendCatalogPatch(lines, freshCatalogBody)
		if err != nil || !privateCA {
			return out, changed, err
		}
		next, added, err := appendCatalogPatch(out, freshCatalogCA)
		return next, changed || added, err
	})
}

func patchCatalogPlacement(lines []string) ([]string, bool, error) {
	return appendCatalogPatch(lines, catalogPlacementBody)
}

func appendCatalogPatch(lines []string, desired string) ([]string, bool, error) {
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
		placement := strings.Contains(entry.Patch, "projectCatalog")
		if !placement && (desired == catalogPlacementBody || !strings.Contains(entry.Patch, "vmSSH")) {
			continue
		}
		target := entry.Target
		if !placementMatch(target.Kind, "HelmRelease") || !placementMatch(target.Name, "kube-dc") ||
			!placementMatch(target.Namespace, "kube-dc") {
			continue
		}
		// Only accept the generated patch as our own. Do not treat
		// substitutions in comments or other values as placement.
		patch := strings.TrimSpace(entry.Patch)
		if target.Kind == "HelmRelease" && target.Name == "kube-dc" && target.Namespace == "kube-dc" {
			if patch == desired || (desired == catalogPlacementBody && patch == freshCatalogBody) {
				found = true
				continue
			}
			if (desired == freshCatalogBody && patch == freshCatalogCA) || (desired == freshCatalogCA && patch == freshCatalogBody) {
				continue
			}
		}
		return nil, false, fmt.Errorf("platform.yaml already specifies operator-managed VM SSH or Project catalog settings")
	}
	if found {
		return lines, false, nil
	}
	entry := strings.Split(catalogPlacementPatch, "\n")
	for _, line := range strings.Split(desired, "\n") {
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
