package clusterinit

import (
	"regexp"
	"slices"
)

// A key that ends in _SECRET is a credential unless it is listed in
// secretNameKeys. The two lists below classify every such key of the
// platform's settings (docs/internal/installer-config-keys.md); a test fails
// when the inventory has one that is in neither. A new key is classified by
// what its consumers in the chart and Fleet do with it, and a key used as a
// Secret's name in one place and as a credential in another is a credential.
// hack/installer/config-inventory.py reads both lists into the inventory.

// secretNameKeys hold the name of a Kubernetes Secret, never its contents:
// Fleet substitutes each into a secretName, a configSecret, a caSecretName,
// a Role's resourceNames, or a variable a job reads the Secret by. They are
// settings, so a settings file carries them with their values. The value is
// the description the installer shows for the key.
var secretNameKeys = map[string]string{
	"ALERTMANAGER_CONFIG_SECRET":             "Name of the Secret with the Alertmanager configuration.",
	"PAYG_DB_CA_SECRET":                      "Name of the Secret with the billing database's CA, in monitoring.",
	"PAYG_HOT_CONFIG_SECRET":                 "Name of the Secret with the hot-archive maintenance settings.",
	"PAYG_HOT_DB_SECRET":                     "Name of the Secret with the hot-archive maintenance database role.",
	"PAYG_KDC_FEE_PURCHASE_SIGNER_SECRET":    "Name of the Secret with the fee purchase signer, in monitoring.",
	"PAYG_NATIVE_LOKI_SECRET":                "Name of the protected writer input Secret of native Loki metering.",
	"PAYG_NATIVE_MIMIR_SECRET":               "Name of the protected writer input Secret of native Mimir metering.",
	"PAYG_STOCK_SHADOW_PROMETHEUS_CA_SECRET": "Name of the Secret with the CA of the Prometheus the stock telemetry shadow reads.",
	"SERVICES_PAYG_ARCHIVE_CA_SECRET":        "Name of the Secret with the Core listener CA of the services billing archive.",
	"TELEMETRY_CANARY_CREDENTIAL_SECRET":     "Name of the MachineIdentity Secret the telemetry canary signs in with.",
}

// credentialSecretKeys end in _SECRET and hold a credential: an OAuth
// client secret or Keycloak's identity-broker secret, substituted into a
// Secret's data or a Helm value. A settings file holds them empty or not at
// all. Listing them changes nothing in IsSecretConfigKey, which refuses
// every unlisted _SECRET key anyway; the list is what makes the
// classification complete and checked.
var credentialSecretKeys = map[string]bool{
	"FLUX_WEB_OIDC_CLIENT_SECRET": true,
	"GOOGLE_CLIENT_SECRET":        true,
	"GRAFANA_OIDC_CLIENT_SECRET":  true,
	"SSO_BROKER_SECRET":           true,
}

// IsSecretNameKey reports a key whose value is the name of a Kubernetes
// Secret: a setting, not a credential, whatever its name says.
func IsSecretNameKey(k string) bool {
	_, ok := secretNameKeys[k]
	return ok
}

// SecretNameKeys returns the keys IsSecretNameKey reports, sorted.
func SecretNameKeys() []string {
	out := make([]string, 0, len(secretNameKeys))
	for k := range secretNameKeys {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

// secretName is the shape of a Kubernetes Secret's name: an RFC 1123
// subdomain of at most 253 characters.
var secretName = regexp.MustCompile(`^[a-z0-9]([-a-z0-9]*[a-z0-9])?(\.[a-z0-9]([-a-z0-9]*[a-z0-9])?)*$`)

func validSecretName(v string) bool { return len(v) <= 253 && secretName.MatchString(v) }
