package clusterinit

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

func TestPlacementComposesWithFlux(t *testing.T) {
	dir := t.TempDir()
	file := managedFile(t, dir, "platform.yaml", []byte(`apiVersion: kustomize.toolkit.fluxcd.io/v1
kind: Kustomization
metadata: {name: platform, namespace: flux-system}
spec:
  path: ./platform
  sourceRef: {kind: GitRepository, name: flux-system}
  patches:
  - target: {kind: HelmRelease, name: kube-dc, namespace: kube-dc}
    patch: |-
      - op: add
        path: /spec/values/backend/other
        value: true
  postBuild:
    substituteFrom:
      - kind: ConfigMap
        name: cluster-config
`))
	for range 2 {
		if err := wireProjectCatalogPlacement(dir); err != nil {
			t.Fatal(err)
		}
	}
	body := readManagedFile(t, dir, "platform.yaml")
	if strings.Count(body, "projectCatalog:") != 1 || !strings.Contains(body, "\n  postBuild:") {
		t.Fatalf("bad composition: %s", body)
	}
	if _, err := exec.LookPath("flux"); err != nil {
		t.Skip("Flux CLI unavailable")
	}
	managedFile(t, dir, "platform/kustomization.yaml", []byte("resources: [release.yaml]\n"))
	managedFile(t, dir, "platform/release.yaml", []byte(`apiVersion: helm.toolkit.fluxcd.io/v2
kind: HelmRelease
metadata: {name: kube-dc, namespace: kube-dc}
spec:
  values:
    backend:
      vmSSH:
        projectCatalog:
          mode: shadow
`))
	cmd := exec.Command("flux", "build", "kustomization", "platform", "--dry-run", "--path", filepath.Join(dir, "platform"), "--kustomization-file", file)
	cmd.Env = append(os.Environ(), "KUBECONFIG="+filepath.Join(dir, "no-kubeconfig"))
	rendered, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	for _, external := range []bool{false, true} {
		sub := exec.Command("flux", "envsubst")
		sub.Stdin = strings.NewReader(string(rendered))
		sc, vs := managedSSHStorageClass, managedSSHSnapshotClass
		sub.Env = []string{"PATH=" + os.Getenv("PATH")}
		if external {
			sc, vs = "fast-block", "fast-retain"
			sub.Env = append(sub.Env, vmPreparedClass+"="+sc, vmPreparedSnapshot+"="+vs)
		}
		output, err := sub.Output()
		if err != nil {
			t.Fatal(err)
		}
		var result struct {
			Spec struct {
				Values struct {
					Backend struct {
						Other bool
						SSH   struct {
							Catalog map[string]string `yaml:"projectCatalog"`
						} `yaml:"vmSSH"`
					}
				}
			}
		}
		if err := yaml.Unmarshal(output, &result); err != nil {
			t.Fatal(err)
		}
		cat := result.Spec.Values.Backend.SSH.Catalog
		if !result.Spec.Values.Backend.Other || cat["mode"] != "shadow" || cat["storageClass"] != sc || cat["snapshotClass"] != vs {
			t.Fatalf("unexpected Flux output: %s", output)
		}
	}
}

func TestPlacementRefusesExistingOperatorValues(t *testing.T) {
	dir := t.TempDir()
	body := `spec:
  patches:
    - target: {kind: HelmRelease, name: kube-dc, namespace: kube-dc}
      patch: |
        - op: add
          path: /spec/values/backend/vmSSH/projectCatalog/storageClass
          value: operator
# ${VM_PREPARED_STORAGE_CLASS:=rbd-vm} ${VM_PREPARED_SNAPSHOT_CLASS:=rbd-vm-golden}
`
	for _, selector := range []string{
		"kind: HelmRelease, name: kube-dc, namespace: kube-dc",
		"kind: HelmRelease, name: kube-dc",
		"kind: HelmRelease, name: kube-.*",
		"kind: HelmRelease",
		"",
	} {
		input := strings.Replace(body, "kind: HelmRelease, name: kube-dc, namespace: kube-dc", selector, 1)
		managedFile(t, dir, "platform.yaml", []byte(input))
		if err := wireProjectCatalogPlacement(dir); err == nil || readManagedFile(t, dir, "platform.yaml") != input {
			t.Fatalf("overrode operator placement for %q", selector)
		}
	}
	other := strings.Replace(body, "namespace: kube-dc", "namespace: unrelated", 1)
	managedFile(t, dir, "platform.yaml", []byte(other))
	if err := wireProjectCatalogPlacement(dir); err != nil {
		t.Fatal(err)
	}
}
