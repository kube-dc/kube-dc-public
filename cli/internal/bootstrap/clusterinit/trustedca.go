package clusterinit

import (
	"bytes"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"encoding/pem"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/shalb/kube-dc/cli/internal/bootstrap/config"
)

const (
	trustedCAFileName  = "trusted-ca.yaml"
	trustedCAConfigMap = "kube-dc-private-ca"
	trustedCAKey       = "ca.pem"
	servicePublisherCA = "services-openbao-ca"
	// ArchiveCredentialReference.caBundle and the hub's archive reader
	// both limit the public PEM passed to an enrolled runner to 64 KiB.
	maxServicePublisherCABytes = 65536
)

// TrustedCAMaterial is a validated, certificate-only CA bundle. It is public
// trust material, not a secret; private keys and leaf certificates are refused.
type TrustedCAMaterial struct {
	PEM         []byte
	Fingerprint string
	CertCount   int
}

// LoadTrustedCABundle validates and canonicalizes a PEM CA bundle. The
// fingerprint binds a reviewed plan to the exact trust roots applied later.
func LoadTrustedCABundle(path string) (*TrustedCAMaterial, error) {
	if strings.TrimSpace(path) == "" {
		return nil, nil
	}
	body, err := readInputFile(path, "the private CA bundle file (--trusted-ca-bundle)", MaxTrustedCABundleBytes)
	if isTooLarge(err) {
		return nil, err
	} else if err != nil {
		return nil, fmt.Errorf("--trusted-ca-bundle: read %s: %w", path, err)
	}
	return parseTrustedCABundle(path, body)
}

func parseTrustedCABundle(path string, body []byte) (*TrustedCAMaterial, error) {
	remaining := body
	var canonical bytes.Buffer
	count := 0
	for {
		block, rest := pem.Decode(remaining)
		if block == nil {
			if len(bytes.TrimSpace(remaining)) != 0 {
				return nil, fmt.Errorf("--trusted-ca-bundle: %s contains non-PEM data", path)
			}
			break
		}
		remaining = rest
		if block.Type != "CERTIFICATE" {
			return nil, fmt.Errorf("--trusted-ca-bundle: %s contains forbidden PEM block %q (certificates only; never a private key)", path, block.Type)
		}
		cert, err := x509.ParseCertificate(block.Bytes)
		if err != nil {
			return nil, fmt.Errorf("--trusted-ca-bundle: parse certificate %d in %s: %w", count+1, path, err)
		}
		if !cert.IsCA || !cert.BasicConstraintsValid {
			return nil, fmt.Errorf("--trusted-ca-bundle: certificate %q is not a CA", cert.Subject.String())
		}
		now := time.Now()
		if now.Before(cert.NotBefore) || now.After(cert.NotAfter) {
			return nil, fmt.Errorf("--trusted-ca-bundle: CA certificate %q is not currently valid (%s to %s)",
				cert.Subject.String(), cert.NotBefore.UTC().Format(time.RFC3339), cert.NotAfter.UTC().Format(time.RFC3339))
		}
		if cert.KeyUsage != 0 && cert.KeyUsage&x509.KeyUsageCertSign == 0 {
			return nil, fmt.Errorf("--trusted-ca-bundle: CA certificate %q cannot sign certificates", cert.Subject.String())
		}
		if err := pem.Encode(&canonical, &pem.Block{Type: "CERTIFICATE", Bytes: cert.Raw}); err != nil {
			return nil, fmt.Errorf("--trusted-ca-bundle: canonicalize certificate: %w", err)
		}
		count++
	}
	if count == 0 {
		return nil, fmt.Errorf("--trusted-ca-bundle: %s contains no CA certificates", path)
	}
	sum := sha256.Sum256(canonical.Bytes())
	return &TrustedCAMaterial{
		PEM:         canonical.Bytes(),
		Fingerprint: hex.EncodeToString(sum[:]),
		CertCount:   count,
	}, nil
}

func validateServicePublisherCA(m *TrustedCAMaterial) error {
	if m == nil || len(m.PEM) == 0 || len(m.PEM) > maxServicePublisherCABytes {
		return fmt.Errorf("--trusted-ca-bundle must provide 1 to %d bytes of certificate PEM for managed services OpenBao archive references", maxServicePublisherCABytes)
	}
	return nil
}

func renderTrustedCA(m *TrustedCAMaterial, siteImages, publisher bool) string {
	var indented strings.Builder
	for _, line := range strings.Split(strings.TrimSuffix(string(m.PEM), "\n"), "\n") {
		indented.WriteString("    ")
		indented.WriteString(line)
		indented.WriteByte('\n')
	}
	var anchor string
	if siteImages || publisher {
		anchor = "&installation-ca "
	}
	platformCA := `apiVersion: v1
kind: ConfigMap
metadata:
  name: ` + trustedCAConfigMap + `
  namespace: kube-dc
  labels:
    kube-dc.com/system: "true"
    kube-dc.com/system-component: private-ca-trust
data:
  ` + trustedCAKey + `: ` + anchor + `|
` + indented.String()
	if !siteImages && !publisher {
		return platformCA
	}

	// Kustomize expands the List into individual resources at the cluster root.
	// All consumers use one PEM scalar so an issuer rotation cannot drift.
	var list strings.Builder
	list.WriteString(`# Update the anchored CA bundle below to rotate trust for all consumers.
apiVersion: v1
kind: List
items:
  - `)
	list.WriteString(strings.ReplaceAll(strings.TrimSuffix(platformCA, "\n"), "\n", "\n    "))
	list.WriteByte('\n')
	if siteImages {
		for _, namespace := range []string{"kube-dc", managedSSHNamespace} {
			list.WriteString(`  - apiVersion: v1
    kind: ConfigMap
    metadata:
      name: ` + managedSSHSiteCAName + `
      namespace: ` + namespace + `
    data:
      ca.crt: *installation-ca
`)
		}
	}
	if publisher {
		list.WriteString(`  - apiVersion: v1
    kind: Secret
    metadata:
      name: ` + servicePublisherCA + `
      namespace: kube-dc-services
      labels:
        kube-dc.com/system: "true"
        kube-dc.com/system-component: private-ca-trust
    type: Opaque
    stringData:
      ca.crt: *installation-ca
`)
	}
	return list.String()
}

// WriteTrustedCA persists the installation's private-CA trust source. The
// manager propagates it to per-Org OIDC and OpenBao. Site image builds also
// mount the bundle in the builder and in the candidate import namespace.
func WriteTrustedCA(fleetRepo, clusterName string, m *TrustedCAMaterial, siteImages bool, out io.Writer) error {
	return writeTrustedCA(fleetRepo, clusterName, m, siteImages, "", out)
}

func writeTrustedCA(fleetRepo, clusterName string, m *TrustedCAMaterial, siteImages bool, publisherDomain string, out io.Writer) error {
	publisher := publisherDomain != ""
	if publisher {
		if err := validateServicePublisherCA(m); err != nil {
			return err
		}
		// Scaffold also accepts material directly. Never serialize unverified
		// bytes or PEM headers into an unencrypted Git resource.
		parsed, err := parseTrustedCABundle("services OpenBao CA", m.PEM)
		if err != nil || !bytes.Equal(parsed.PEM, m.PEM) {
			return fmt.Errorf("managed services OpenBao trust requires a canonical CA-only PEM bundle")
		}
	}
	if m == nil {
		return nil
	}
	if out == nil {
		out = io.Discard
	}
	clusterDir := filepath.Join(fleetRepo, "clusters", clusterName)
	path := filepath.Join(clusterDir, trustedCAFileName)
	body := renderTrustedCA(m, siteImages, publisher)
	if existing, err := os.ReadFile(path); err == nil {
		if string(existing) != body {
			return fmt.Errorf("trusted-ca: %s already exists with different content; refuse to overwrite trust roots", path)
		}
	} else if !os.IsNotExist(err) {
		return fmt.Errorf("trusted-ca: read %s: %w", path, err)
	} else if err := atomicWrite(path, []byte(body), 0o644); err != nil {
		return fmt.Errorf("trusted-ca: write %s: %w", path, err)
	}
	namespaces := []string{"kube-dc"}
	if publisher {
		namespaces = append(namespaces, "kube-dc-services")
		if err := patchFileLines(filepath.Join(clusterDir, "services.yaml"), patchServicePublisherCA); err != nil {
			return fmt.Errorf("trusted-ca: patch services.yaml: %w", err)
		}
	}
	if err := ensureRootNamespaces(clusterDir, namespaces); err != nil {
		return fmt.Errorf("trusted-ca: %w", err)
	}
	if err := patchFileLines(filepath.Join(clusterDir, "kustomization.yaml"), patchKustomizationResource(trustedCAFileName)); err != nil {
		return fmt.Errorf("trusted-ca: patch kustomization.yaml: %w", err)
	}
	env, err := config.LoadEnv(filepath.Join(clusterDir, "cluster-config.env"))
	if err != nil {
		return fmt.Errorf("trusted-ca: load cluster-config.env: %w", err)
	}
	env.Set("MANAGER_TRUSTED_CA_CONFIGMAP", trustedCAConfigMap)
	env.Set("BACKEND_TRUSTED_CA_CONFIGMAP", trustedCAConfigMap)
	env.Set("BACKEND_TRUSTED_CA_FILENAME", trustedCAKey)
	if publisher {
		env.Set("SERVICES_OPENBAO_ADDRESS", "https://bao."+publisherDomain)
	}
	if err := env.Write(""); err != nil {
		return fmt.Errorf("trusted-ca: update cluster-config.env: %w", err)
	}
	fmt.Fprintf(out, "[scaffold] private-CA trust wired (%d certificate(s), sha256=%s)\n", m.CertCount, m.Fingerprint)
	return nil
}

// Only the new cluster's services Kustomization names the CA Secret.
// Other sites consuming the same Fleet HelmRelease keep their own settings.
func patchServicePublisherCA(lines []string) ([]string, bool, error) {
	const patch = `- op: add
  path: /spec/values/openbao/caSecretName
  value: ` + servicePublisherCA
	var layer struct {
		APIVersion string `yaml:"apiVersion"`
		Kind       string
		Metadata   struct{ Name, Namespace string }
		Spec       struct {
			Path    string
			Patches []struct {
				Target struct{ Kind, Name, Namespace string }
				Patch  string
			}
		}
	}
	body := strings.Join(lines, "\n")
	if err := yaml.Unmarshal([]byte(body), &layer); err != nil || layer.APIVersion != fluxKustomizeAPI || layer.Kind != "Kustomization" ||
		layer.Metadata.Name != "services" || layer.Metadata.Namespace != "flux-system" || layer.Spec.Path != "./platform/kube-dc-services" {
		return nil, false, fmt.Errorf("expected the services Flux Kustomization")
	}
	found := false
	for _, current := range layer.Spec.Patches {
		if !found && current.Target.Kind == "HelmRelease" && current.Target.Name == "kube-dc-services" &&
			current.Target.Namespace == "kube-dc-services" && strings.TrimSpace(current.Patch) == patch {
			found = true
			continue
		}
		if strings.Contains(current.Patch, "openbao") && strings.Contains(current.Patch, "caSecretName") {
			return nil, false, fmt.Errorf("services Kustomization already specifies OpenBao CA trust")
		}
	}
	if found {
		return lines, false, nil
	}
	count := len(layer.Spec.Patches)
	entry := `    - target:
        kind: HelmRelease
        name: kube-dc-services
        namespace: kube-dc-services
      patch: |
        ` + strings.ReplaceAll(patch, "\n", "\n        ")
	next, changed, err := appendPlatformPatch(lines, strings.Split(entry, "\n"))
	if err != nil {
		return nil, false, err
	}
	if err := yaml.Unmarshal([]byte(strings.Join(next, "\n")), &layer); err != nil || len(layer.Spec.Patches) != count+1 {
		return nil, false, fmt.Errorf("cannot safely append CA patch to services Kustomization")
	}
	return next, changed, nil
}

// A retry leaves the existing files untouched. Do not promise publication
// through the reviewed issuer if a previous attempt wrote different trust.
func checkServicePublisherTrust(clusterDir string, plan *Plan, m *TrustedCAMaterial) error {
	if err := validateServicePublisherCA(m); err != nil {
		return err
	}
	if fmt.Sprintf("%x", sha256.Sum256(m.PEM)) != plan.TrustedCAFingerprint {
		return fmt.Errorf("the supplied issuer differs from the reviewed CA")
	}
	trust, err := os.ReadFile(filepath.Join(clusterDir, trustedCAFileName))
	if err != nil || (string(trust) != renderTrustedCA(m, false, true) && string(trust) != renderTrustedCA(m, true, true)) {
		return fmt.Errorf("%s must contain the reviewed public certificates and hub Secret", trustedCAFileName)
	}
	root, err := os.ReadFile(filepath.Join(clusterDir, "kustomization.yaml"))
	if err != nil {
		return err
	}
	var k struct{ Resources []string }
	if yaml.Unmarshal(root, &k) != nil || !slices.Contains(k.Resources, trustedCAFileName) {
		return fmt.Errorf("the root Kustomization must include %s", trustedCAFileName)
	}
	services, err := os.ReadFile(filepath.Join(clusterDir, "services.yaml"))
	if err != nil {
		return err
	}
	if _, missing, err := patchServicePublisherCA(strings.Split(string(services), "\n")); err != nil || missing {
		return fmt.Errorf("services.yaml must select the reviewed OpenBao CA Secret")
	}
	env, err := config.LoadEnv(filepath.Join(clusterDir, "cluster-config.env"))
	if err != nil || env.GetOr("SERVICES_OPENBAO_ADDRESS", "") != "https://bao."+plan.Domain {
		return fmt.Errorf("the managed services OpenBao address differs from the reviewed gateway")
	}
	return nil
}
