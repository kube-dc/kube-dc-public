package clusterinit

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// The kube-dc CRDs of a chart that ships no CRD templates come from their OCI
// artifact (kube-dc docs/prd/crd-delivery.md): the cluster pins the
// artifact's digest in KUBE_DC_CRDS_DIGEST, and the kube-dc-crds.yaml layer
// applies it before platform. The digest is the artifact OF the chart that
// KUBE_DC_VERSION names, so the two keys are one unit: whichever layer sets
// the version (release pins, a sibling, --set) also decides the digest.
const (
	crdVersionKey = "KUBE_DC_VERSION"
	crdDigestKey  = "KUBE_DC_CRDS_DIGEST"
	// ScaffoldCRDDigestEnv hands the resolved digest to add-cluster.sh, which
	// writes the layer from it (empty: no layer) instead of from the release
	// pins alone.
	ScaffoldCRDDigestEnv = "SCAFFOLD_KUBE_DC_CRDS_DIGEST"
)

var crdDigestRE = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)

// ReadReleasePins reads <repo>/bootstrap/release-pins.env (KEY=value lines,
// the pins add-cluster.sh appends to a new cluster). nil when the file is
// absent: then they are unknown (a starter not fetched yet), not empty.
func ReadReleasePins(repo string) map[string]string {
	data, err := os.ReadFile(filepath.Join(repo, "bootstrap", "release-pins.env"))
	if err != nil {
		return nil
	}
	pins := map[string]string{}
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(strings.TrimRight(line, "\r"))
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if k, v, ok := strings.Cut(line, "="); ok {
			pins[strings.TrimSpace(k)] = strings.TrimSpace(stripInlineComment(v))
		}
	}
	return pins
}

// resolveCRDDigest returns the KUBE_DC_CRDS_DIGEST a new cluster gets ("" for
// none), layer by layer, lowest first: the release pins, then the sibling
// that KUBE_DC_VERSION is inherited from (InheritFromSiblings takes the
// digest from that sibling only, so an inherited version without one drops
// the pins' digest), then --set. A --set of either key alone is refused: the
// version alone would keep another version's CRDs (or none for a chart that
// ships none), the digest alone would pair the pinned chart with another
// version's CRDs, or with none.
func resolveCRDDigest(releasePins, inherited, sets map[string]string) (string, error) {
	digest := releasePins[crdDigestKey]
	if _, ok := inherited[crdVersionKey]; ok {
		digest = inherited[crdDigestKey]
	}
	_, setVersion := sets[crdVersionKey]
	setDigest, digestSet := sets[crdDigestKey]
	if setVersion != digestSet {
		return "", fmt.Errorf("--set %s and --set %s go together: the chart version and the digest of its "+
			"kube-dc-crds:<version> artifact (empty for a chart that ships its CRDs), kube-dc docs/prd/crd-delivery.md",
			crdVersionKey, crdDigestKey)
	}
	if digestSet {
		digest = setDigest
	}
	digest = strings.TrimSpace(digest)
	if digest != "" && !crdDigestRE.MatchString(digest) {
		return "", fmt.Errorf("%s=%q is not sha256:<64 lowercase hex>", crdDigestKey, digest)
	}
	return digest, nil
}

// crdPinDecidedWithoutReleasePins: a sibling's version or a --set digest
// decides the digest whatever the release pins say.
func crdPinDecidedWithoutReleasePins(inherited, sets map[string]string) bool {
	_, inheritedVersion := inherited[crdVersionKey]
	_, setDigest := sets[crdDigestKey]
	return inheritedVersion || setDigest
}

// writeCRDDigest makes the env carry exactly the resolved digest: one
// KUBE_DC_CRDS_DIGEST line after KUBE_DC_VERSION, or none when empty (an
// empty key would read as half-wired to the release).
func writeCRDDigest(envPath, digest string) error {
	body, err := os.ReadFile(envPath)
	if err != nil {
		return fmt.Errorf("scaffold: read %s: %w", envPath, err)
	}
	lines := strings.Split(strings.TrimSuffix(string(body), "\n"), "\n")
	out := make([]string, 0, len(lines)+1)
	placed := digest == ""
	for _, l := range lines {
		if strings.HasPrefix(l, crdDigestKey+"=") {
			continue
		}
		out = append(out, l)
		if !placed && strings.HasPrefix(l, crdVersionKey+"=") {
			out = append(out, crdDigestKey+"="+digest)
			placed = true
		}
	}
	if !placed {
		out = append(out, crdDigestKey+"="+digest)
	}
	return os.WriteFile(envPath, []byte(strings.Join(out, "\n")+"\n"), 0o644)
}

// checkCRDWiring: the layer is present exactly when the env pins a
// well-formed digest. A digest without the layer installs a chart whose CRDs
// nothing applies; the layer with an empty or malformed digest never becomes
// Ready, and platform waits on it forever.
func checkCRDWiring(clusterDir, envPath string) error {
	body, err := os.ReadFile(envPath)
	if err != nil {
		return fmt.Errorf("scaffold: read %s: %w", envPath, err)
	}
	digest := envValue(string(body), crdDigestKey)
	_, statErr := os.Stat(filepath.Join(clusterDir, "kube-dc-crds.yaml"))
	layer := statErr == nil
	switch {
	case layer && !crdDigestRE.MatchString(digest):
		return fmt.Errorf("scaffold: kube-dc-crds.yaml was written but %s is %q, not a sha256 digest: "+
			"its Kustomization would never become Ready and platform would wait on it", crdDigestKey, digest)
	case !layer && digest != "":
		return fmt.Errorf("scaffold: cluster-config.env pins %s, but add-cluster.sh wrote no kube-dc-crds.yaml "+
			"(it did not take the digest from %s): the chart's CRDs would not be applied. Update the fleet's "+
			"bootstrap/add-cluster.sh from a starter that carries the kube-dc-crds layer, or pin a chart that ships its CRDs",
			crdDigestKey, ScaffoldCRDDigestEnv)
	}
	return nil
}
