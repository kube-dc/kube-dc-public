package clusterinit

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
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

func TestFreshManagedSSHAndPlacementAreIndependent(t *testing.T) {
	dir := t.TempDir()
	managedFile(t, dir, "platform.yaml", []byte("spec:\n  patches:\n    - target: {kind: Deployment, name: other}\n      patch: '[]'\n"))

	fresh := func(dir string) error { return wireFreshManagedSSH(dir, true) }
	for _, wire := range []func(string) error{fresh, fresh, wireProjectCatalogPlacement} {
		if err := wire(dir); err != nil {
			t.Fatal(err)
		}
	}
	body := readManagedFile(t, dir, "platform.yaml")
	for _, want := range []string{"targetPath: backend.vmSSH.ephemeralCreateCABundle", "certificateSigner: true", "projectCatalog:", `mode: "dynamic"`,
		`autoEnrollment: true`, `launcherAudience: "urn:kube-dc:vm-ssh:backend.${DOMAIN}"`,
		"${VM_PREPARED_STORAGE_CLASS:=rbd-vm}", "${VM_PREPARED_SNAPSHOT_CLASS:=rbd-vm-golden}"} {
		if strings.Count(body, want) != 1 {
			t.Fatalf("want exactly one %q in %s", want, body)
		}
	}
	changed := strings.Replace(body, "certificateSigner: true", "certificateSigner: false", 1)
	managedFile(t, dir, "platform.yaml", []byte(changed))
	if err := fresh(dir); err == nil || readManagedFile(t, dir, "platform.yaml") != changed {
		t.Fatal("fresh install overwrote a site-specific signing policy")
	}
}

func TestFreshManagedSSHRefusesOperatorSigningOverride(t *testing.T) {
	dir := t.TempDir()

	body := "spec:\n  patches:\n    - target: {kind: HelmRelease, name: kube-dc}\n      patch: 'spec: {values: {backend: {vmSSH: {enabled: false}}}}'\n"
	managedFile(t, dir, "platform.yaml", []byte(body))
	if err := wireFreshManagedSSH(dir, false); err == nil || body != readManagedFile(t, dir, "platform.yaml") {
		t.Fatal("overrode operator VM SSH patch")
	}
	if err := wireProjectCatalogPlacement(dir); err != nil {
		t.Fatal(err)
	}
}

func TestFreshManagedSSHFluxHelm(t *testing.T) {
	for _, tool := range []string{"flux", "helm"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skip(tool + " unavailable")
		}
	}
	chart := filepath.Join("..", "..", "..", "..", "charts", "kube-dc")
	if _, err := os.Stat(filepath.Join(chart, "Chart.yaml")); os.IsNotExist(err) {
		t.Skip("standalone CLI checkout")
	}
	for _, private := range []bool{false, true} {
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
		managedFile(t, dir, "platform/kustomization.yaml", []byte("resources: [release.yaml]\n"))
		managedFile(t, dir, "platform/release.yaml", []byte(`apiVersion: helm.toolkit.fluxcd.io/v2
kind: HelmRelease
metadata: {name: kube-dc, namespace: kube-dc}
spec:
  valuesFrom:
  - {kind: Secret, name: kube-dc-chart-secrets, valuesKey: values.yaml}
  values:
    backend:
      gateway:
        hostname: backend.${DOMAIN}
    frontend: {gateway: {hostname: "console.${DOMAIN}"}}
    manager:
      openBao: {enabled: true, url: "https://bao.example.test"}
`))
		if err := wireFreshManagedSSH(dir, private); err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command("flux", "build", "kustomization", "platform", "--dry-run", "--path", filepath.Join(dir, "platform"), "--kustomization-file", file)
		cmd.Env = append(os.Environ(), "KUBECONFIG="+filepath.Join(dir, "no-kubeconfig"))
		rendered, err := cmd.Output()
		if err != nil {
			t.Fatal(err)
		}
		sub := exec.Command("flux", "envsubst")
		sub.Env = []string{"PATH=" + os.Getenv("PATH"), "DOMAIN=example.test"}
		sub.Stdin = strings.NewReader(string(rendered))
		substituted, err := sub.Output()
		if err != nil {
			t.Fatal(err)
		}
		var result struct {
			Spec struct {
				Values map[string]any
				From   []map[string]string `yaml:"valuesFrom"`
			}
		}
		if err := yaml.Unmarshal(substituted, &result); err != nil {
			t.Fatal(err)
		}
		refs := result.Spec.From
		if len(refs) == 0 || refs[0]["name"] != "kube-dc-chart-secrets" || (!private && len(refs) != 1) ||
			(private && (len(refs) != 2 || refs[1]["name"] != trustedCAConfigMap || refs[1]["valuesKey"] != trustedCAKey || refs[1]["targetPath"] != "backend.vmSSH.ephemeralCreateCABundle")) {
			t.Fatalf("unexpected chart inputs: %v", refs)
		}
		values, err := yaml.Marshal(result.Spec.Values)
		if err != nil {
			t.Fatal(err)
		}
		render := func(extra ...string) string {
			t.Helper()
			args := []string{"template", "kube-dc", chart, "-n", "kube-dc", "-f", "-"}
			if private {
				// Model the ConfigMap value the Helm controller applies to
				// targetPath. No private key or network access is needed.
				ca := managedFile(t, dir, "enrollment.pem", []byte("-----BEGIN CERTIFICATE-----\nfixture\n-----END CERTIFICATE-----\n"))
				args = append(args, "--set-file", refs[1]["targetPath"]+"="+ca)
			}
			helm := exec.Command("helm", append(args, extra...)...)
			helm.Stdin = strings.NewReader(string(values))
			output, err := helm.CombinedOutput()
			if err != nil {
				t.Fatalf("%v: %s", err, output)
			}
			return string(output)
		}
		output := render()
		for _, want := range []string{"urn:kube-dc:vm-ssh:backend.example.test", "https://backend.example.test", "name: vm-ssh\n", "VMSSH_SIGNER_ENABLED"} {
			if !strings.Contains(output, want) {
				t.Errorf("fresh chart missing %q", want)
			}
		}
		for _, setting := range []struct {
			pattern string
			count   int
		}{
			{`VMSSH_PROJECT_CATALOG_MODE\s+value: "dynamic"`, 2},
			{`VMSSH_EPHEMERAL_CREATE_ORIGIN\s+value: "https://backend\.example\.test"`, 2},
		} {
			if got := len(regexp.MustCompile(setting.pattern).FindAllString(output, -1)); got != setting.count {
				t.Errorf("found %d matches for %q, want %d", got, setting.pattern, setting.count)
			}
		}
		if private {
			if n := strings.Count(output, "-----BEGIN CERTIFICATE-----"); n != 2 {
				t.Errorf("want the enrollment CA in both deployments, got %d", n)
			}
			continue
		}
		// Helm sees site components after the CLI has written its patch.
		for _, setting := range []string{
			"backend.vmSSH.enabled=false",
			"manager.webhook.enabled=false,projectPolicies.protectManagedServices.enabled=false",
			"manager.openBao.enabled=false",
			"backend.consoleApi.enabled=false,ui.enabled=false",
		} {
			disabled := render("--set", setting)
			for _, value := range []string{"name: vm-ssh\n", "VMSSH_EPHEMERAL_CREATE_ORIGIN", "VMSSH_SIGNER_ENABLED", "VMSSH_PROJECT_CATALOG_MODE",
				"variables.projectRef.split('/')", "name: protect-vm-ssh-provision-dynamic-root"} {
				if strings.Contains(disabled, value) {
					t.Errorf("%s still produced %q", setting, value)
				}
			}
		}
		override := render("--set-string", "backend.vmSSH.ephemeralCreateOrigin=https://enroll.example.test")
		if strings.Count(override, "https://enroll.example.test") != 2 {
			t.Error("explicit enrollment origin must take precedence in both deployments")
		}
		if !strings.Contains(output, "variables.projectRef.split('/')") || !strings.Contains(output, "name: protect-vm-ssh-provision-dynamic-root") {
			t.Error("dynamic catalog admission or namespace attestation missing")
		}
		if strings.Contains(render("--set", "backend.vmSSH.certificateSigner=false"), "VMSSH_SIGNER_ENABLED") {
			t.Error("signer override ignored")
		}
	}
}
