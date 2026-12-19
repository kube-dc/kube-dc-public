package clusterinit

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// Site mode (kube-dc docs/prd/vm-ssh-site-images.md): instead of a release
// selected in Fleet, the installation builds its own managed SSH images. The
// starter ships platform/vm-ssh-site-images; the scaffold wires it with the
// candidate Namespace from platform/vm-ssh-managed-goldens.
const (
	managedSSHSiteComponent = "platform/vm-ssh-site-images"
	managedSSHSiteTrusted   = managedSSHImageBase + "/site-images"
	managedSSHSiteFile      = "vm-ssh-site-images.yaml"
	managedSSHSiteCAName    = "vm-ssh-site-ca"
)

// starterHasManagedSSHSite reports whether the Fleet checkout carries the
// site build component and the candidate Namespace base.
func starterHasManagedSSHSite(fleetRepo string) bool {
	for _, dir := range []string{managedSSHSiteComponent, managedSSHImageBase} {
		if info, err := os.Stat(filepath.Join(fleetRepo, dir)); err != nil || !info.IsDir() {
			return false
		}
	}
	return true
}

// managedSSHSiteSelected reports whether a target builds its own images.
func managedSSHSiteSelected(fleetRepo, target string) (bool, error) {
	body, err := os.ReadFile(filepath.Join(fleetRepo, "clusters", target, "kustomization.yaml"))
	if err != nil {
		return false, err
	}
	for _, line := range strings.Split(string(body), "\n") {
		if strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(line), "-")) == managedSSHSiteFile {
			return true, nil
		}
	}
	return false, nil
}

// writeManagedSSHSiteImages wires the site build for a new target. It needs
// the cdi-os-mirror bucket the image-acceleration stack scaffolds; the
// registry depot, when wired, also receives each ContainerDisk.
func writeManagedSSHSiteImages(fleetRepo, target, domain string, required, privateCA bool, out io.Writer) (bool, error) {
	skip := func(reason string) (bool, error) {
		if required {
			return false, fmt.Errorf("managed SSH images: %s", reason)
		}
		fmt.Fprintf(out, "[scaffold] managed SSH images skipped: %s\n", reason)
		return false, nil
	}
	if !starterHasManagedSSHSite(fleetRepo) {
		return skip(managedSSHSiteComponent + " is not in this Fleet starter")
	}
	clusterDir := filepath.Join(fleetRepo, "clusters", target)
	exists := func(name string) bool {
		_, err := os.Stat(filepath.Join(clusterDir, name))
		return err == nil
	}
	if !exists("cdi-os-mirror.yaml") {
		return skip("the site build stores its disks in the cdi-os-mirror bucket; enable image acceleration with object storage")
	}
	clusterIndex := filepath.Join(clusterDir, "kustomization.yaml")
	releaseLock, err := lockFile(sopsLockPath(clusterIndex))
	if err != nil {
		return false, err
	}
	defer releaseLock()
	overlay := filepath.Join(clusterDir, managedSSHImagesOverlay)
	overlayIndex := filepath.Join(overlay, "kustomization.yaml")
	if _, err := os.Stat(overlayIndex); os.IsNotExist(err) {
		base, err := filepath.Rel(overlay, filepath.Join(fleetRepo, managedSSHImageBase))
		if err != nil {
			return false, err
		}
		body, err := marshalManagedObjects(managedResourceList([]string{filepath.ToSlash(base)}))
		if err != nil {
			return false, err
		}
		if err := os.MkdirAll(overlay, 0o755); err != nil {
			return false, err
		}
		if err := atomicWrite(overlayIndex, body, 0o644); err != nil {
			return false, err
		}
	} else if err != nil {
		return false, err
	}
	registry := exists("registry-depot.yaml")
	if err := atomicWrite(filepath.Join(clusterDir, managedSSHSiteFile), []byte(managedSSHSiteYAML(domain, registry, privateCA, starterHasSiteTrust(fleetRepo))), 0o644); err != nil {
		return false, err
	}
	if err := patchVMOverlayResources(clusterIndex, []string{managedSSHImagesOverlay, managedSSHSiteFile}); err != nil {
		return false, err
	}
	where := "the cdi-os-images bucket"
	if registry {
		where += " and the registry depot (registry." + domain + ")"
	}
	fmt.Fprintf(out, "[scaffold] managed SSH images: built on this installation daily (%s), published to %s\n", managedSSHSiteFile, where)
	return true, nil
}

func starterHasSiteTrust(fleet string) bool {
	_, err := os.Stat(filepath.Join(fleet, managedSSHSiteTrusted, "kustomization.yaml"))
	return err == nil
}

func managedSSHSiteYAML(domain string, registry, privateCA, injected bool) string {
	component := managedSSHSiteComponent
	if injected {
		component = managedSSHSiteTrusted
		privateCA = false // No explicit CDI override. The builder checks the injected bundle.
	}
	var b strings.Builder
	b.WriteString(`# Managed SSH golden images built on this installation: a daily job bakes,
# qualifies and imports the managed SSH families and selects them for the
# Project image catalog (platform/vm-ssh-site-images/README.md).
# Scaffolded by kube-dc bootstrap init.
apiVersion: kustomize.toolkit.fluxcd.io/v1
kind: Kustomization
metadata:
  name: vm-ssh-site-images
  namespace: flux-system
spec:
  dependsOn:
    - name: cdi-os-mirror
    - name: platform
`)
	if registry {
		b.WriteString("    - name: registry-depot\n")
	}
	b.WriteString(`  interval: 10m
  retryInterval: 2m
  timeout: 5m
  path: ./` + component + `
  prune: true
  sourceRef:
    kind: GitRepository
    name: flux-system
  postBuild:
`)
	if registry || privateCA {
		b.WriteString("    substitute:\n")
	}
	if registry {
		b.WriteString(`      VM_SSH_SITE_REGISTRY_ENDPOINT: registry-depot.kube-dc.svc:5000
      VM_SSH_SITE_REGISTRY_HOST: registry.` + domain + `
`)
	}
	if privateCA {
		b.WriteString("      VM_SSH_SITE_CERT_CONFIGMAP: " + managedSSHSiteCAName + "\n")
	}
	b.WriteString(`    substituteFrom:
      - kind: ConfigMap
        name: cluster-config
`)
	return b.String()
}
