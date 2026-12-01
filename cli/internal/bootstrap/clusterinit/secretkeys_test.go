package clusterinit

import (
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// inventory reads the key names of docs/internal/installer-config-keys.md and
// the document itself.
func inventory(t *testing.T) ([]string, string) {
	t.Helper()
	body, err := os.ReadFile(filepath.Join("..", "..", "..", "..", "docs", "internal", "installer-config-keys.md"))
	if err != nil {
		t.Skipf("the key inventory is not beside this module: %v", err)
	}
	var keys []string
	for _, m := range regexp.MustCompile("(?m)^\\| `([A-Z0-9_]+)` \\|").FindAllStringSubmatch(string(body), -1) {
		keys = append(keys, m[1])
	}
	if len(keys) == 0 {
		t.Fatal("no keys read from the inventory")
	}
	return keys, string(body)
}

// Every key of the inventory that ends in _SECRET is either the name of a
// Secret or a credential, never both and never neither, and the two lists
// name no key the inventory does not have. A new _SECRET key fails this test
// until someone reads its consumers and lists it.
func TestEverySecretSuffixedInventoryKeyIsClassified(t *testing.T) {
	keys, doc := inventory(t)
	for _, k := range keys {
		if !strings.HasSuffix(k, "_SECRET") {
			continue
		}
		_, name := secretNameKeys[k]
		switch cred := credentialSecretKeys[k]; {
		case name && cred:
			t.Errorf("%s is listed both as a Secret's name and as a credential", k)
		case !name && !cred:
			t.Errorf("%s ends in _SECRET and is not classified: read what the chart and Fleet do with it, then list it in secretNameKeys or credentialSecretKeys", k)
		case name && IsSecretConfigKey(k):
			t.Errorf("%s holds a Secret's name and is still a credential key", k)
		case cred && !IsSecretConfigKey(k):
			t.Errorf("%s holds a credential and is not a credential key", k)
		}
	}
	for k := range secretNameKeys {
		if !slices.Contains(keys, k) {
			t.Errorf("%s is a Secret-name key the inventory does not list", k)
		}
	}
	for k := range credentialSecretKeys {
		if !slices.Contains(keys, k) {
			t.Errorf("%s is a credential key the inventory does not list", k)
		}
	}
	// The inventory documents the same two lists (the generator reads them
	// from secretkeys.go).
	listed := func(lead string) []string {
		m := regexp.MustCompile(`(?m)^- ` + regexp.QuoteMeta(lead) + `: (.*)\.$`).FindStringSubmatch(doc)
		if m == nil {
			t.Fatalf("the inventory has no line %q", lead)
		}
		var out []string
		for _, k := range regexp.MustCompile("`([A-Z0-9_]+)`").FindAllStringSubmatch(m[1], -1) {
			out = append(out, k[1])
		}
		return out
	}
	if got := listed("Hold a Secret's name, settings with values"); !slices.Equal(got, SecretNameKeys()) {
		t.Errorf("the inventory lists Secret-name keys %v, the installer %v", got, SecretNameKeys())
	}
	creds := slices.Sorted(maps.Keys(credentialSecretKeys))
	if got := listed("Hold a credential, empty in a settings file"); !slices.Equal(got, creds) {
		t.Errorf("the inventory lists credential keys %v, the installer %v", got, creds)
	}
	// A _SECRET key nobody has classified is a credential.
	if !IsSecretConfigKey("SOME_FUTURE_SECRET") {
		t.Error("an unclassified _SECRET key is not a credential key")
	}
}

// A file with every Secret-name key set is valid input and its values are
// carried, in a clone source and in a saved spec; a credential key with a
// value is still refused without its value, and a name key whose value is
// not a Secret's name is refused without its value too.
func TestSecretNameKeysAreSettingsAndCredentialsAreNot(t *testing.T) {
	src := map[string]string{"CLUSTER_NAME": "cloud-2"}
	for _, k := range SecretNameKeys() {
		src[k] = strings.ToLower(strings.ReplaceAll(k, "_", "-"))
	}
	if err := ValidateInputSpec(src); err != nil {
		t.Fatalf("a file with Secret-name keys set: %v", err)
	}
	for _, restore := range []bool{false, true} {
		values := maps.Clone(src)
		if restore {
			values[KeySpecVersion] = InputSpecVersion
		}
		var o InitOptions
		ignored := ImportMap(&o, values, noFlagsChanged)
		for _, k := range SecretNameKeys() {
			if !restore && denyImport(k) {
				// An installation's own setting (SERVICES_*), which a clone
				// source never hands on, a Secret's name or not.
				if !slices.Contains(ignored, k) {
					t.Errorf("clone source: %s is carried", k)
				}
				continue
			}
			if o.Sets[k] != src[k] {
				t.Errorf("restore=%v: %s was not carried: %q", restore, k, o.Sets[k])
			}
			if slices.Contains(ignored, k) {
				t.Errorf("restore=%v: %s is ignored", restore, k)
			}
		}
	}
	// Empty stays allowed: it leaves the Fleet default in place.
	if err := ValidateInputSpec(map[string]string{"PAYG_DB_CA_SECRET": ""}); err != nil {
		t.Fatal(err)
	}
	const private = "Pr1vate+Value=="
	for _, k := range append(slices.Sorted(maps.Keys(credentialSecretKeys)), "SMTP_PASSWORD", "GRAFANA_ADMIN_PASSWORD", "SOME_FUTURE_SECRET") {
		err := ValidateInputSpec(map[string]string{k: private})
		if err == nil || !strings.Contains(err.Error(), k) || !strings.Contains(err.Error(), "credential material") || strings.Contains(err.Error(), private) {
			t.Errorf("%s with a value: %v", k, err)
		}
		var o InitOptions
		if ignored := ImportMap(&o, map[string]string{k: private}, noFlagsChanged); !slices.Contains(ignored, k) || o.Sets[k] != "" {
			t.Errorf("%s was carried: %v %v", k, ignored, o.Sets)
		}
	}
	for _, bad := range []string{private, "Grafana-PG-CA", "name with space", strings.Repeat("a", 254), "-leading", "trailing."} {
		err := ValidateInputSpec(map[string]string{"PAYG_NATIVE_LOKI_SECRET": bad})
		if err == nil || !strings.Contains(err.Error(), "PAYG_NATIVE_LOKI_SECRET must be the name of a Kubernetes Secret") || strings.Contains(err.Error(), bad) {
			t.Errorf("%q: %v", bad, err)
		}
		o := validBase()
		o.Sets = map[string]string{"PAYG_NATIVE_LOKI_SECRET": bad}
		if err := o.ValidateFields(); err == nil || !strings.Contains(err.Error(), "PAYG_NATIVE_LOKI_SECRET") || strings.Contains(err.Error(), bad) {
			t.Errorf("--set %q: %v", bad, err)
		}
	}
	for _, good := range []string{"grafana-pg-ca", "kube-dc.payg-hot-archive", "a", strings.Repeat("a", 253)} {
		if err := ValidateInputSpec(map[string]string{"PAYG_NATIVE_LOKI_SECRET": good}); err != nil {
			t.Errorf("%q: %v", good, err)
		}
	}
	if info, ok := KnownSetting("PAYG_DB_CA_SECRET"); !ok || info.Format != "Kubernetes Secret name" || info.Description == "" {
		t.Errorf("KnownSetting: %+v %v", info, ok)
	}
}
