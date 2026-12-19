package clusterinit

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"path"
	"strings"

	"github.com/shalb/kube-dc/cli/internal/bootstrap/ports"
	"gopkg.in/yaml.v3"
)

// Check the committed blobs, even when a local ignored issuer exists. The
// bootstrap working copy is disposable and does not provide key recovery.
func verifyOVNRecovery(tree ports.TreeFileReader, overlay string, config, root []byte, resources []string) error {
	const issuer = "ovn-issuer.offline.yaml"
	if bytes.Contains(root, []byte(issuer)) || bytes.Contains(root, []byte("ovn-issuer.enc.yaml")) {
		return fmt.Errorf("the OVN issuer must stay outside the deployed kustomization")
	}
	enabled := false
	for _, line := range strings.Split(string(config), "\n") {
		key, val, ok := strings.Cut(strings.TrimSpace(line), "=")
		if ok && strings.TrimSpace(key) == "OVN_TRANSPORT_ENABLED" && strings.Trim(strings.TrimSpace(val), "'\"") == "true" {
			enabled = true
		}
	}
	counts := map[string]int{}
	for _, res := range resources {
		counts[path.Clean(res)]++
	}
	if !enabled && counts["ovn-manager.enc.yaml"] == 0 && counts["ovn-native.enc.yaml"] == 0 {
		return nil
	}
	if !enabled || counts["ovn-native.enc.yaml"] != 1 || counts["ovn-manager.enc.yaml"] != 1 || counts["ovn-namespace.yaml"] != 1 {
		return fmt.Errorf("incomplete OVN TLS overlay in commit")
	}
	var recipient string
	for _, item := range []struct{ file, name, namespace string }{
		{issuer, "ovn-offline-issuer", "kube-system"},
		{"ovn-native.enc.yaml", "kube-ovn-tls", "kube-system"},
		{"ovn-manager.enc.yaml", "ovn-manager-client", "kube-dc"},
	} {
		body, ok, err := tree(overlay + item.file)
		if err != nil || !ok {
			return fmt.Errorf("missing regular file %s%s in commit", overlay, item.file)
		}
		if err := secretsEncrypted(body); err != nil {
			return fmt.Errorf("%s is not a SOPS encrypted secret: %w", item.file, err)
		}
		var o struct {
			Kind     string
			Metadata struct{ Name, Namespace string }
			Values   map[string]string `yaml:"stringData"`
			Sops     struct {
				Age   []struct{ Recipient, Enc string }
				Other map[string]interface{} `yaml:",inline"`
			}
		}
		dec := yaml.NewDecoder(bytes.NewReader(body))
		if dec.Decode(&o) != nil || !errors.Is(dec.Decode(new(any)), io.EOF) || o.Kind != "Secret" || o.Metadata.Name != item.name || o.Metadata.Namespace != item.namespace ||
			o.Values["key"] == "" || o.Values["cacert"] == "" || (item.file != issuer && o.Values["cert"] == "") {
			return fmt.Errorf("invalid OVN identity in %s", item.file)
		}
		if item.file == issuer {
			if len(o.Sops.Age) != 1 || !strings.HasPrefix(o.Sops.Age[0].Recipient, "age1") || o.Sops.Age[0].Enc == "" {
				return fmt.Errorf("one offline OVN issuer recipient is required")
			}
			for _, k := range []string{"kms", "gcp_kms", "azure_kv", "hc_vault", "pgp", "key_groups"} {
				if v := o.Sops.Other[k]; v != nil && fmt.Sprint(v) != "[]" {
					return fmt.Errorf("unexpected OVN issuer recipient mechanism")
				}
			}
			recipient = o.Sops.Age[0].Recipient
		} else if bytes.Contains(body, []byte(recipient)) {
			return fmt.Errorf("OVN issuer key must be independent of deployed leaf recipients")
		}
	}
	return nil
}
