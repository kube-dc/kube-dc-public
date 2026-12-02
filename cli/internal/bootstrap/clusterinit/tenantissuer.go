package clusterinit

import (
	"fmt"
	"io"
	"path/filepath"
	"strings"

	"github.com/shalb/kube-dc/cli/internal/bootstrap/config"
)

// DefaultTLSIssuerRefKey is the cluster-config.env key the kube-dc
// HelmRelease passes to the manager as defaultTLSIssuerRef: the issuer of
// tenant expose-route certificates (managed services, `expose-route: https`).
const DefaultTLSIssuerRefKey = "DEFAULT_TLS_ISSUER_REF"

// tenantIssuerMarker heads the comment this writer leaves in the env file.
const tenantIssuerMarker = "# Tenant expose-route certificates come from the platform ACME ClusterIssuer"

// WriteTenantCertIssuerDefault points tenant expose-route certificates at the
// platform ACME ClusterIssuer on every ACME TLS mode.
//
// Left empty, the manager asks a per-project Issuer named "letsencrypt" that
// a fresh installation does not create. Services and managed services that
// publish HTTPS hostnames stay pending until that issuer is available.
// The platform ClusterIssuer
// already issues the platform's own certificates in these modes, with
// whichever solver the mode chose (HTTP-01, or DNS-01 for a private front
// door), so it can issue tenant hostnames under the platform domain too.
//
// byo-wildcard has no platform ACME issuing, so it is left alone. An operator
// value wins: a non-empty value already in the file (a re-run, an inherited
// default) and any --set of the key, an empty one included, which keeps the
// historical per-project Issuer.
//
// Runs after the TLS writers, which record the final TLS_MODE.
func WriteTenantCertIssuerDefault(fleetRepo, clusterName string, sets map[string]string, out io.Writer) error {
	if out == nil {
		out = io.Discard
	}
	if _, chosen := sets[DefaultTLSIssuerRefKey]; chosen {
		return nil
	}
	envPath := filepath.Join(fleetRepo, "clusters", clusterName, "cluster-config.env")
	env, err := config.LoadEnv(envPath)
	if err != nil {
		return fmt.Errorf("tenant certificate issuer: %w", err)
	}
	if v, _ := env.Get(DefaultTLSIssuerRefKey); strings.TrimSpace(v) != "" {
		return nil
	}
	mode, _ := env.Get("TLS_MODE")
	switch strings.TrimSpace(mode) {
	case "", TLSModeACME, TLSModeACMEDNS01Route53, TLSModeACMEDNS01Cloudflare:
	default:
		return nil
	}
	ref := "ClusterIssuer/" + dns01ClusterIssuerName
	if _, present := env.Get(DefaultTLSIssuerRefKey); !present {
		env.AppendComment(tenantIssuerMarker)
		env.AppendComment("# (managed services, expose-route: https). Empty means a per-project Issuer")
		env.AppendComment("# \"letsencrypt\" that the platform does not create.")
	}
	env.Set(DefaultTLSIssuerRefKey, ref)
	if err := env.Write(""); err != nil {
		return fmt.Errorf("tenant certificate issuer: %w", err)
	}
	fmt.Fprintf(out, "[scaffold] tenant expose-route certificates issue from %s\n", ref)
	return nil
}
