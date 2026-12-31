package clusterinit

import (
	"bytes"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/shalb/kube-dc/cli/internal/bootstrap/config"
)

func testCAPEM(t *testing.T, isCA bool) ([]byte, []byte) {
	t.Helper()
	usage := x509.KeyUsageDigitalSignature
	if isCA {
		usage |= x509.KeyUsageCertSign
	}
	return testCertificatePEM(t, isCA, time.Now().Add(-time.Hour), time.Now().Add(24*time.Hour), usage)
}

func testCertificatePEM(t *testing.T, isCA bool, notBefore, notAfter time.Time, usage x509.KeyUsage) ([]byte, []byte) {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "Installer Test CA"},
		NotBefore:             notBefore,
		NotAfter:              notAfter,
		IsCA:                  isCA,
		BasicConstraintsValid: true,
		KeyUsage:              usage,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	cert := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	priv := pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)})
	return cert, priv
}

func TestLoadTrustedCABundleValidatesCertificateOnlyMaterial(t *testing.T) {
	cert, key := testCAPEM(t, true)
	path := filepath.Join(t.TempDir(), "ca.pem")
	if err := os.WriteFile(path, cert, 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := LoadTrustedCABundle(path)
	if err != nil {
		t.Fatalf("LoadTrustedCABundle: %v", err)
	}
	if got.CertCount != 1 || len(got.Fingerprint) != 64 || !strings.Contains(string(got.PEM), "BEGIN CERTIFICATE") {
		t.Fatalf("unexpected material: %+v", got)
	}

	if err := os.WriteFile(path, append(cert, key...), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadTrustedCABundle(path); err == nil || !strings.Contains(err.Error(), "forbidden PEM block") {
		t.Fatalf("private key must be rejected, got %v", err)
	}
	leaf, _ := testCAPEM(t, false)

	expired, _ := testCertificatePEM(t, true, time.Now().Add(-2*time.Hour), time.Now().Add(-time.Hour), x509.KeyUsageCertSign)
	if err := os.WriteFile(path, expired, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadTrustedCABundle(path); err == nil || !strings.Contains(err.Error(), "not currently valid") {
		t.Fatalf("expired CA must be rejected, got %v", err)
	}

	nonSigning, _ := testCertificatePEM(t, true, time.Now().Add(-time.Hour), time.Now().Add(time.Hour), x509.KeyUsageDigitalSignature)
	if err := os.WriteFile(path, nonSigning, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadTrustedCABundle(path); err == nil || !strings.Contains(err.Error(), "cannot sign certificates") {
		t.Fatalf("non-signing CA must be rejected, got %v", err)
	}
	if err := os.WriteFile(path, leaf, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadTrustedCABundle(path); err == nil || !strings.Contains(err.Error(), "is not a CA") {
		t.Fatalf("leaf certificate must be rejected, got %v", err)
	}
}

func TestWriteTrustedCAWiresAllChartTrustConsumers(t *testing.T) {
	repo := seedScaffold(t, "east1")
	cert, _ := testCAPEM(t, true)
	path := filepath.Join(t.TempDir(), "ca.pem")
	if err := os.WriteFile(path, cert, 0o600); err != nil {
		t.Fatal(err)
	}
	material, err := LoadTrustedCABundle(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := WriteTrustedCA(repo, "east1", material, false, nil); err != nil {
		t.Fatalf("WriteTrustedCA: %v", err)
	}
	clusterDir := filepath.Join(repo, "clusters", "east1")
	manifest, err := os.ReadFile(filepath.Join(clusterDir, trustedCAFileName))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(manifest), "name: "+trustedCAConfigMap) || !strings.Contains(string(manifest), "BEGIN CERTIFICATE") {
		t.Fatalf("bad trusted CA manifest:\n%s", manifest)
	}
	root, _ := os.ReadFile(filepath.Join(clusterDir, "kustomization.yaml"))
	if strings.Count(string(root), trustedCAFileName) != 1 {
		t.Fatalf("trusted CA resource not wired exactly once:\n%s", root)
	}
	env, err := config.LoadEnv(filepath.Join(clusterDir, "cluster-config.env"))
	if err != nil {
		t.Fatal(err)
	}
	values := env.AsMap()
	if values["MANAGER_TRUSTED_CA_CONFIGMAP"] != trustedCAConfigMap ||
		values["BACKEND_TRUSTED_CA_CONFIGMAP"] != trustedCAConfigMap ||
		values["BACKEND_TRUSTED_CA_FILENAME"] != trustedCAKey {
		t.Fatalf("trust env not wired: %+v", values)
	}
	if err := WriteTrustedCA(repo, "east1", material, false, nil); err != nil {
		t.Fatalf("idempotent WriteTrustedCA: %v", err)
	}
}

const servicesLayer = `apiVersion: kustomize.toolkit.fluxcd.io/v1
kind: Kustomization
metadata:
  name: services
  namespace: flux-system
spec:
  path: ./platform/kube-dc-services
  wait: true
`

func TestWriteServicePublisherCA(t *testing.T) {
	root, _ := testCAPEM(t, true)
	next, _ := testCAPEM(t, true)
	m, err := LoadTrustedCABundle(managedFile(t, t.TempDir(), "roots.pem", append(root, next...)))
	if err != nil {
		t.Fatal(err)
	}
	for _, siteImages := range []bool{false, true} {
		repo := seedScaffold(t, "east1")
		dir := filepath.Join(repo, "clusters", "east1")
		managedFile(t, dir, "services.yaml", []byte(servicesLayer))
		for range 2 {
			if err := writeTrustedCA(repo, "east1", m, siteImages, "example.test", nil); err != nil {
				t.Fatal(err)
			}
		}
		body := readManagedFile(t, dir, trustedCAFileName)
		if strings.Count(body, "BEGIN CERTIFICATE") != 2 || strings.Contains(body, "PRIVATE KEY") {
			t.Fatal("only one copy of the validated issuer bundle belongs in the trust manifest")
		}
		// Editing the one anchored bundle in Git rotates both trust stores.
		rotated := strings.Replace(body, "        "+strings.ReplaceAll(strings.TrimSuffix(string(root), "\n"), "\n", "\n        ")+"\n", "", 1)
		for manifest, want := range map[string]string{body: string(m.PEM), rotated: string(next)} {
			var list struct {
				Items []struct {
					Kind       string
					Metadata   struct{ Namespace, Name string }
					Data       map[string]string
					StringData map[string]string `yaml:"stringData"`
				}
			}
			if err := yaml.Unmarshal([]byte(manifest), &list); err != nil {
				t.Fatal(err)
			}
			if len(list.Items) < 2 || list.Items[0].Data["ca.pem"] != want {
				t.Fatal("platform trust drifted")
			}
			last := list.Items[len(list.Items)-1]
			if last.Kind != "Secret" || last.Metadata.Name != servicePublisherCA || last.Metadata.Namespace != "kube-dc-services" ||
				len(last.StringData) != 1 || last.StringData["ca.crt"] != want {
				t.Fatal("hub trust drifted")
			}
		}
		if strings.Count(readManagedFile(t, dir, rootNamespacesFileName), "name: kube-dc-services\n") != 1 ||
			strings.Count(readManagedFile(t, dir, "kustomization.yaml"), "- "+trustedCAFileName+"\n") != 1 ||
			strings.Count(readManagedFile(t, dir, "services.yaml"), "/spec/values/openbao/caSecretName") != 1 {
			t.Fatal("root and services Kustomizations must wire the issuer exactly once")
		}
		env, err := config.LoadEnv(filepath.Join(dir, "cluster-config.env"))
		if err != nil {
			t.Fatal(err)
		}
		if err := ValidateInputSpec(env.AsMap()); err != nil {
			t.Fatal(err)
		}
		if env.AsMap()["SERVICES_OPENBAO_ADDRESS"] != "https://bao.example.test" || strings.Contains(readManagedFile(t, dir, "cluster-config.env"), "SERVICES_OPENBAO_CA_SECRET") {
			t.Fatal("only the public HTTPS address belongs in the services settings")
		}
	}
}

func TestServicePublisherCAInput(t *testing.T) {
	root, key := testCAPEM(t, true)
	fleet := seedScaffold(t, "test")
	if err := writeTrustedCA(fleet, "test", &TrustedCAMaterial{PEM: bytes.Join([][]byte{root, key}, nil)}, false, "example.test", nil); err == nil {
		t.Fatal("refuse mixed trust and private material even from direct scaffold callers")
	}
	if _, err := os.Stat(filepath.Join(fleet, "clusters/test", trustedCAFileName)); !os.IsNotExist(err) {
		t.Fatal("unvalidated material reached the trust manifest")
	}
	big := bytes.Repeat(root, maxServicePublisherCABytes/len(root)+1)
	o := InitOptions{Mode: ModeInstall, InstallationKind: "kube-dc", RookMode: RookCephPVC, ManagedServicesMode: "auto",
		TrustedCABundle: managedFile(t, t.TempDir(), "ca.pem", big), Sets: map[string]string{openBaoModeKey: "only"}}
	if err := BindInputMaterial(&o, func(string) string { return "" }, nil); err == nil || !strings.Contains(err.Error(), "65536") || o.TrustedCAFingerprint != "" {
		t.Fatalf("plan accepted an oversized OpenBao CA bundle: %v", err)
	}
	if err := validateServicePublisherCA(&TrustedCAMaterial{PEM: big[:maxServicePublisherCABytes]}); err != nil {
		t.Fatal(err)
	}
	if err := writeTrustedCA(t.TempDir(), "test", &TrustedCAMaterial{PEM: big}, false, "example.test", nil); err == nil || !strings.Contains(err.Error(), "65536") {
		t.Fatal("apply must enforce the same limit as the plan")
	}
	o.ManagedServicesMode = "off"
	if _, err := TrustedCAFor(&o); err != nil {
		t.Fatal(err)
	}
	o.ManagedServicesMode, o.Sets = "on", nil
	if _, err := TrustedCAFor(&o); err != nil {
		t.Fatal(err)
	}
	o.Sets = map[string]string{"SERVICES_OPENBAO_CA_SECRET": "hidden-input"}
	if err := ValidateInputSpec(o.Sets); err == nil || strings.Contains(err.Error(), "hidden-input") {
		t.Fatal("the configuration file must reject credential data without echoing it")
	}
	if errs := validateSets(o.Sets); len(errs) == 0 || strings.Contains(strings.Join(errs, " "), "hidden-input") {
		t.Fatal("the CLI must reject the obsolete Secret override without echoing it")
	}
}

func TestServicePublisherCAKustomize(t *testing.T) {
	kustomize, err := exec.LookPath("kustomize")
	if err != nil {
		t.Skip("kustomize not installed")
	}
	repo := t.TempDir()
	dir := filepath.Join(repo, "clusters", "test")
	managedFile(t, dir, "kustomization.yaml", []byte("resources:\n  - services.yaml\n"))
	managedFile(t, dir, "cluster-config.env", []byte("SERVICES_OPENBAO_ADDRESS=\n"))
	managedFile(t, dir, "services.yaml", []byte(servicesLayer))
	root, _ := testCAPEM(t, true)
	if err := writeTrustedCA(repo, "test", &TrustedCAMaterial{PEM: root}, false, "example.test", nil); err != nil {
		t.Fatal(err)
	}
	out, err := exec.CommandContext(t.Context(), kustomize, "build", dir).CombinedOutput()
	if err != nil || !bytes.Contains(out, []byte("name: services-openbao-ca")) || bytes.Count(out, []byte("BEGIN CERTIFICATE")) != 2 {
		t.Fatalf("Kustomize did not render both trust stores: %v", err)
	}
	var layer struct {
		Spec struct{ Patches []map[string]any }
	}
	if err := yaml.Unmarshal([]byte(readManagedFile(t, dir, "services.yaml")), &layer); err != nil {
		t.Fatal(err)
	}
	base := t.TempDir()
	managedFile(t, base, "release.yaml", []byte(`apiVersion: helm.toolkit.fluxcd.io/v2
kind: HelmRelease
metadata:
  namespace: kube-dc-services
  name: kube-dc-services
spec:
  values:
    openbao:
      address: https://bao.example.test
      role: kube-dc-services-hub
`))
	index, err := yaml.Marshal(map[string]any{"resources": []string{"release.yaml"}, "patches": layer.Spec.Patches})
	if err != nil {
		t.Fatal(err)
	}
	managedFile(t, base, "kustomization.yaml", index)
	out, err = exec.CommandContext(t.Context(), kustomize, "build", base).CombinedOutput()
	if err != nil || !bytes.Contains(out, []byte("caSecretName: services-openbao-ca")) ||
		!bytes.Contains(out, []byte("role: kube-dc-services-hub")) || !bytes.Contains(out, []byte("address: https://bao.example.test")) {
		t.Fatalf("services patch failed to preserve the hub identity and endpoint: %v", err)
	}
}

func TestServicePublisherTrustRetry(t *testing.T) {
	for _, siteImages := range []bool{false, true} {
		root, _ := testCAPEM(t, true)
		next, _ := testCAPEM(t, true)
		original, _ := parseTrustedCABundle("first", root)
		rotated, _ := parseTrustedCABundle("next", next)
		repo := seedScaffold(t, "east1")
		dir := filepath.Join(repo, "clusters", "east1")
		managedFile(t, dir, "services.yaml", []byte(servicesLayer))
		plan := &Plan{Domain: "example.test", TrustedCAFingerprint: original.Fingerprint}
		if err := writeTrustedCA(repo, "east1", original, siteImages, plan.Domain, nil); err != nil {
			t.Fatal(err)
		}
		if err := checkServicePublisherTrust(dir, plan, original); err != nil {
			t.Fatal(err)
		}
		plan.TrustedCAFingerprint = rotated.Fingerprint
		if err := checkServicePublisherTrust(dir, plan, rotated); err == nil {
			t.Fatal("retry accepted a previous issuer")
		}
		plan.TrustedCAFingerprint = original.Fingerprint
		for file, edit := range map[string][2]string{
			"cluster-config.env": {"https://bao.example.test", "https://bao.other.test"},
			"services.yaml":      {servicePublisherCA, "old-ca"},
			"kustomization.yaml": {trustedCAFileName, "missing.yaml"},
		} {
			body := readManagedFile(t, dir, file)
			managedFile(t, dir, file, []byte(strings.ReplaceAll(body, edit[0], edit[1])))
			if err := checkServicePublisherTrust(dir, plan, original); err == nil {
				t.Errorf("retry accepted different %s", file)
			}
			managedFile(t, dir, file, []byte(body))
		}
	}
}
