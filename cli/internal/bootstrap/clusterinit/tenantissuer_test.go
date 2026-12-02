package clusterinit

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A fresh ACME install must point tenant expose-route certificates at the
// platform ClusterIssuer. The historical per-project Issuer "letsencrypt"
// is not created on a fresh install.
func TestWriteTenantCertIssuerDefault(t *testing.T) {
	const want = "DEFAULT_TLS_ISSUER_REF=ClusterIssuer/letsencrypt-prod-http"
	cases := []struct {
		name  string
		env   string
		sets  map[string]string
		want  string // the line expected; "" = the file is unchanged
		lacks string // a line that must not appear
	}{
		{name: "default acme mode (no TLS_MODE line)", env: "DOMAIN=example.test\n", want: want},
		{name: "acme", env: "TLS_MODE=acme\n", want: want},
		{name: "cloudflare dns01", env: "TLS_MODE=acme-dns01-cloudflare\nDNS01_CLOUDFLARE_ZONE=example.test\n", want: want},
		{name: "route53 dns01", env: "TLS_MODE=acme-dns01-route53\n", want: want},
		{name: "empty key in the template is filled", env: "TLS_MODE=acme\nDEFAULT_TLS_ISSUER_REF=\n", want: want},
		{name: "byo-wildcard has no platform ACME", env: "TLS_MODE=byo-wildcard\n", lacks: "DEFAULT_TLS_ISSUER_REF"},
		{name: "a value already in the file wins", env: "TLS_MODE=acme\nDEFAULT_TLS_ISSUER_REF=ClusterIssuer/corp-acme\n",
			want: "DEFAULT_TLS_ISSUER_REF=ClusterIssuer/corp-acme"},
		{name: "an operator --set wins, even empty", env: "TLS_MODE=acme\n", sets: map[string]string{DefaultTLSIssuerRefKey: ""},
			lacks: "DEFAULT_TLS_ISSUER_REF"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			repo := t.TempDir()
			dir := filepath.Join(repo, "clusters", "c1")
			if err := os.MkdirAll(dir, 0o755); err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(dir, "cluster-config.env")
			if err := os.WriteFile(path, []byte(tc.env), 0o644); err != nil {
				t.Fatal(err)
			}
			if err := WriteTenantCertIssuerDefault(repo, "c1", tc.sets, nil); err != nil {
				t.Fatal(err)
			}
			got, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if tc.want != "" && !strings.Contains(string(got), tc.want+"\n") {
				t.Fatalf("env lacks %q:\n%s", tc.want, got)
			}
			if tc.lacks != "" && strings.Contains(string(got), tc.lacks) {
				t.Fatalf("env has %q:\n%s", tc.lacks, got)
			}
			if strings.Count(string(got), "DEFAULT_TLS_ISSUER_REF=") > 1 {
				t.Fatalf("key written twice:\n%s", got)
			}
			// A second run changes nothing.
			if err := WriteTenantCertIssuerDefault(repo, "c1", tc.sets, nil); err != nil {
				t.Fatal(err)
			}
			again, _ := os.ReadFile(path)
			if string(again) != string(got) {
				t.Fatalf("not idempotent:\n%s\n---\n%s", got, again)
			}
		})
	}
}
