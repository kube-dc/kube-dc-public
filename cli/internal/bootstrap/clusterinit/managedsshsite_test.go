package clusterinit

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	corev1 "k8s.io/api/core/v1"
	"sigs.k8s.io/yaml"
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
	if wired, err := writeManagedSSHSiteImages(fleet, target, "example.test", false, false, io.Discard); err != nil || wired {
		t.Fatalf("auto without cdi-os-mirror: wired=%v err=%v", wired, err)
	}
	if _, err := writeManagedSSHSiteImages(fleet, target, "example.test", true, false, io.Discard); err == nil || !strings.Contains(err.Error(), "cdi-os-mirror") {
		t.Fatalf("on without cdi-os-mirror: %v", err)
	}
	if err := os.RemoveAll(filepath.Join(fleet, managedSSHSiteComponent)); err != nil {
		t.Fatal(err)
	}
	if _, err := writeManagedSSHSiteImages(fleet, target, "example.test", true, false, io.Discard); err == nil || !strings.Contains(err.Error(), managedSSHSiteComponent) {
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
		// A pre-existing file is not an authorization to add a private CA.
		const orphanCA = "vm-ssh-site-ca.yaml"
		unrelated := []byte("kind: ConfigMap\n")
		managedFile(t, fleet, cluster+orphanCA, unrelated)
		wired, err := writeManagedSSHSiteImages(fleet, target, "example.test", true, false, io.Discard)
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
		if strings.Contains(index, orphanCA) || strings.Contains(site, "VM_SSH_SITE_CERT_CONFIGMAP") {
			t.Fatalf("public CA build should use the default trust store:\n%s\n%s", index, site)
		}
		if got := readManagedFile(t, fleet, cluster+orphanCA); got != string(unrelated) {
			t.Fatal("public CA build changed a pre-existing, unwired manifest")
		}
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

func TestManagedSSHSiteImagesWireThePrivateCA(t *testing.T) {
	root, _ := testCAPEM(t, true)
	otherRoot, _ := testCAPEM(t, true)
	caPath := managedFile(t, t.TempDir(), "site-ca.pem", append(root, otherRoot...))
	trustedCA, err := LoadTrustedCABundle(caPath)
	if err != nil {
		t.Fatal(err)
	}
	rotatedCA, err := LoadTrustedCABundle(managedFile(t, t.TempDir(), "other-ca.pem", otherRoot))
	if err != nil {
		t.Fatal(err)
	}
	for _, registry := range []bool{false, true} {
		fleet, target := siteFleetFixture(t)
		cluster := "clusters/" + target + "/"
		managedFile(t, fleet, cluster+"cluster-config.env", []byte("DOMAIN=example.test\n"))
		managedFile(t, fleet, cluster+"cdi-os-mirror.yaml", []byte("kind: Kustomization\n"))
		if registry {
			managedFile(t, fleet, cluster+"registry-depot.yaml", []byte("kind: Kustomization\n"))
		}
		for range 2 {
			wired, err := writeManagedSSHSiteImages(fleet, target, "example.test", true, true, io.Discard)
			if err != nil || !wired {
				t.Fatalf("registry=%v: wired=%v err=%v", registry, wired, err)
			}
			if err := WriteTrustedCA(fleet, target, trustedCA, wired, io.Discard); err != nil {
				t.Fatal(err)
			}
		}
		index := readManagedFile(t, fleet, cluster+"kustomization.yaml")
		if strings.Count(index, "- "+trustedCAFileName+"\n") != 1 {
			t.Fatalf("trusted CA file not wired exactly once:\n%s", index)
		}
		site := readManagedFile(t, fleet, cluster+managedSSHSiteFile)
		if strings.Count(site, "    substitute:\n") != 1 || !strings.Contains(site, "      VM_SSH_SITE_CERT_CONFIGMAP: "+managedSSHSiteCAName+"\n") {
			t.Fatalf("registry=%v: site builder does not point CDI at the CA:\n%s", registry, site)
		}
		body := readManagedFile(t, fleet, cluster+trustedCAFileName)
		verifyManagedSiteTrust(t, body, trustedCA)
		if err := WriteTrustedCA(fleet, target, rotatedCA, true, io.Discard); err == nil {
			t.Fatal("scaffold should refuse to overwrite existing installation roots")
		}
		verifyManagedSiteTrust(t, readManagedFile(t, fleet, cluster+trustedCAFileName), trustedCA)
		// Simulate the operator rotating the bundle in Git. Removing a single
		// anchored certificate must remove it from both importer and builder.
		indent := func(pem []byte) string {
			return "        " + strings.ReplaceAll(strings.TrimSuffix(string(pem), "\n"), "\n", "\n        ") + "\n"
		}
		rotated := strings.Replace(body, indent(root), "", 1)
		verifyManagedSiteTrust(t, rotated, rotatedCA)
	}
}

func verifyManagedSiteTrust(t *testing.T, body string, material *TrustedCAMaterial) {
	t.Helper()
	var trust struct {
		APIVersion string
		Kind       string
		Items      []corev1.ConfigMap
	}
	if err := yaml.Unmarshal([]byte(body), &trust); err != nil {
		t.Fatal(err)
	}
	if trust.APIVersion != "v1" || trust.Kind != "List" || len(trust.Items) != 3 || strings.Count(body, "BEGIN CERTIFICATE") != material.CertCount {
		t.Fatal("expected three ConfigMaps sharing a single PEM bundle")
	}
	for i, expected := range []struct{ namespace, name, key string }{
		{"kube-dc", trustedCAConfigMap, trustedCAKey},
		{"kube-dc", managedSSHSiteCAName, "ca.crt"},
		{managedSSHNamespace, managedSSHSiteCAName, "ca.crt"},
	} {
		cm := trust.Items[i]
		if cm.APIVersion != "v1" || cm.Kind != "ConfigMap" || cm.Name != expected.name || cm.Namespace != expected.namespace ||
			len(cm.Data) != 1 || cm.Data[expected.key] != string(material.PEM) || len(cm.BinaryData) != 0 {
			t.Fatalf("invalid trust map %s/%s", expected.namespace, expected.name)
		}
	}
}

func TestManagedSSHSitePrivateCAPlanForReviewedStarter(t *testing.T) {
	o := validBase()
	o.Repo, o.Sets = t.TempDir(), fcProfileValues()
	o.FleetMode = FleetNewRepo
	o.RookMode = RookCephLocal
	o.RookOSDNode = "worker-1"
	o.RookOSDSizeGB = 100
	o.ImageAcceleration = true
	o.ManagedSSHImages = "auto"
	o.TrustedCAFingerprint = strings.Repeat("a", 64)
	for _, marker := range starterShapeMarkers {
		managedFile(t, o.Repo, marker, nil)
	}
	check := func(want bool) {
		t.Helper()
		plan, err := BuildPlan(&o, FleetState{})
		if err != nil {
			t.Fatal(err)
		}
		var preview strings.Builder
		plan.Render(&preview)
		const consumers = "the image builder and CDI importer share this bundle"
		if got := strings.Contains(preview.String(), consumers); got != want {
			t.Fatalf("preview reports site-build CA consumers=%v, want %v:\n%s", got, want, preview.String())
		}
	}
	check(false)
	managedFile(t, o.Repo, managedSSHImageBase+"/kustomization.yaml", nil)
	managedFile(t, o.Repo, managedSSHSiteComponent+"/kustomization.yaml", nil)
	check(true)
	// The plan must not assume a replacement starter has the capabilities
	// of the checkout it is replacing.
	o.managedSSHStarterDigest = nil
	for _, file := range filesForOptions(&o, FleetState{}) {
		if strings.HasSuffix(file.Path, managedSSHImagesOverlay+"/") && !strings.Contains(file.Description, "when the starter has the component") {
			t.Fatalf("unreviewed starter reported definite site wiring: %s", file.Description)
		}
	}
	o.ImageAcceleration = false
	check(false)
	o.ImageAcceleration = true
	o.ManagedSSHImages = "off"
	check(false)
}

func TestManagedSSHSiteInjectedCA(t *testing.T) {
	fleet, target := siteFleetFixture(t)
	cluster := "clusters/" + target + "/"
	managedFile(t, fleet, managedSSHSiteTrusted+"/kustomization.yaml", []byte("resources: []\n"))
	managedFile(t, fleet, cluster+"cluster-config.env", []byte("DOMAIN=example.test\n"))
	managedFile(t, fleet, cluster+"cdi-os-mirror.yaml", []byte("kind: Kustomization\n"))
	root, _ := testCAPEM(t, true)
	material, err := LoadTrustedCABundle(managedFile(t, t.TempDir(), "ca.pem", root))
	if err != nil {
		t.Fatal(err)
	}
	wired, err := writeManagedSSHSiteImages(fleet, target, "example.test", true, true, io.Discard)
	if err != nil || !wired {
		t.Fatalf("site not wired: %v", err)
	}
	if err := WriteTrustedCA(fleet, target, material, wired && !starterHasSiteTrust(fleet), io.Discard); err != nil {
		t.Fatal(err)
	}
	body := readManagedFile(t, fleet, cluster+managedSSHSiteFile)
	if !strings.Contains(body, "path: ./"+managedSSHSiteTrusted+"\n") || strings.Contains(body, "VM_SSH_SITE_CERT_CONFIGMAP") {
		t.Fatalf("expected automatic CA injection: %s", body)
	}
	data := readManagedFile(t, fleet, cluster+trustedCAFileName)
	if !strings.Contains(data, "name: "+trustedCAConfigMap) || strings.Contains(data, managedSSHSiteCAName) {
		t.Fatal("the starter must write just the platform trust source")
	}
}
