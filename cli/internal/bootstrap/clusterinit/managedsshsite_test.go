package clusterinit

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func siteFleetFixture(t *testing.T) (string, string) {
	t.Helper()
	fleet, target := t.TempDir(), "eu/site"
	managedFile(t, fleet, managedSSHImageBase+"/kustomization.yaml", []byte("resources:\n  - namespace.yaml\n"))
	managedFile(t, fleet, managedSSHSiteComponent+"/kustomization.yaml", []byte("resources: []\n"))
	managedFile(t, fleet, "clusters/"+target+"/kustomization.yaml", []byte("apiVersion: kustomize.config.k8s.io/v1beta1\nkind: Kustomization\nresources:\n  - platform.yaml\n"))
	return fleet, target
}

func TestManagedSSHSiteImagesNeedTheMirror(t *testing.T) {
	fleet, target := siteFleetFixture(t)
	if wired, err := writeManagedSSHSiteImages(fleet, target, "example.test", false, io.Discard); err != nil || wired {
		t.Fatalf("auto without cdi-os-mirror: wired=%v err=%v", wired, err)
	}
	if _, err := writeManagedSSHSiteImages(fleet, target, "example.test", true, io.Discard); err == nil || !strings.Contains(err.Error(), "cdi-os-mirror") {
		t.Fatalf("on without cdi-os-mirror: %v", err)
	}
	if err := os.RemoveAll(filepath.Join(fleet, managedSSHSiteComponent)); err != nil {
		t.Fatal(err)
	}
	if _, err := writeManagedSSHSiteImages(fleet, target, "example.test", true, io.Discard); err == nil || !strings.Contains(err.Error(), managedSSHSiteComponent) {
		t.Fatalf("on without the component: %v", err)
	}
}

func TestManagedSSHSiteImagesWireTheBuild(t *testing.T) {
	for _, registry := range []bool{false, true} {
		fleet, target := siteFleetFixture(t)
		cluster := "clusters/" + target + "/"
		managedFile(t, fleet, cluster+"cdi-os-mirror.yaml", []byte("kind: Kustomization\n"))
		if registry {
			managedFile(t, fleet, cluster+"registry-depot.yaml", []byte("kind: Kustomization\n"))
		}
		wired, err := writeManagedSSHSiteImages(fleet, target, "example.test", true, io.Discard)
		if err != nil || !wired {
			t.Fatalf("registry=%v: wired=%v err=%v", registry, wired, err)
		}
		index := readManagedFile(t, fleet, cluster+"kustomization.yaml")
		for _, resource := range []string{managedSSHImagesOverlay, managedSSHSiteFile} {
			if !strings.Contains(index, "- "+resource+"\n") {
				t.Fatalf("cluster index lacks %s:\n%s", resource, index)
			}
		}
		overlay := readManagedFile(t, fleet, cluster+managedSSHImagesOverlay+"/kustomization.yaml")
		if !strings.Contains(overlay, "../../../../"+managedSSHImageBase) || strings.Contains(overlay, managedSSHSelectedRelease) {
			t.Fatalf("overlay must carry only the candidate Namespace base:\n%s", overlay)
		}
		site := readManagedFile(t, fleet, cluster+managedSSHSiteFile)
		pushes := strings.Contains(site, "VM_SSH_SITE_REGISTRY_HOST: registry.example.test") && strings.Contains(site, "- name: registry-depot")
		if pushes != registry || !strings.Contains(site, "path: ./"+managedSSHSiteComponent) {
			t.Fatalf("registry=%v:\n%s", registry, site)
		}
		if selected, err := managedSSHSiteSelected(fleet, target); err != nil || !selected {
			t.Fatalf("site target not recognised: %v %v", selected, err)
		}
		// A release from the CLI would take the selection from the job.
		release := managedFile(t, fleet, "release.json", managedReleaseFixture("release-1", strings.Repeat("a", 64)))
		if err := PrepareManagedSSHImages(fleet, target, release, io.Discard); err == nil || !strings.Contains(err.Error(), "builds its own images") {
			t.Fatalf("release accepted for a site target: %v", err)
		}
	}
}
