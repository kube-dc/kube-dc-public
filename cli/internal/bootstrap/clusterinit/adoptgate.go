package clusterinit

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/shalb/kube-dc/cli/internal/bootstrap/adopt"
)

// Item 5 — `init --mode=adopt` consumes the resolved adopt plan.
//
// When the operator runs `kube-dc bootstrap init --mode=adopt`, kube-dc
// is being layered onto a cluster that ALREADY runs some of the
// components it would otherwise install (cert-manager, kube-ovn,
// kubevirt, …). The fleet's Kustomizations run prune:false + force:true,
// so Flux ADOPTS each running Helm release in place rather than deleting
// it — but the FIRST reconcile will still UPGRADE/RESTART a component if
// cluster-config.env pins a version different from the one running.
//
// The safe workflow is: `bootstrap adopt <cluster> --pin-versions` FIRST
// (pins cluster-config.env to the live versions), THEN `init`. This gate
// enforces that ordering rather than silently re-detecting and guessing:
// it re-runs the SAME adopt.PinVersions engine and FAILS CLOSED when any
// pre-existing component would drift (a pending pin) or is undetected. It
// is strictly read-only — no mutation, no overlay surgery.

// AdoptGateOptions configures the adopt-safety preflight.
type AdoptGateOptions struct {
	// Inspector is the live-cluster reader (session.K8s). Nil → soft-skip
	// (e.g. a mock apply with no cluster): behavior is unchanged.
	Inspector adopt.Inspector
	// Env is the effective cluster-config.env the apply will write —
	// the on-disk file with any `--set KEY=VALUE` overrides layered on
	// top. Nil → soft-skip.
	Env adopt.EnvReader
	// Allow downgrades a hard failure to a warning (--allow-unpinned-adopt).
	Allow bool
	// OverlayMissing is true when the cluster has no
	// clusters/<name>/cluster-config.env in the fleet yet. This is the
	// boundary case: adopt-in-place pins INTO an existing overlay, so
	// with none the failure guidance becomes "scaffold the cluster into
	// the fleet first" rather than the circular "run adopt --pin-versions"
	// (which would also have nowhere to write). Full foreign-cluster
	// import (no overlay) isn't automated yet.
	OverlayMissing bool
	// FreshProfile is what the overlay selects of the new-install profile
	// (ReadFreshProfile). infrastructure/core-managed-v3 installs Kyverno 1.20
	// and Rook 1.20 with its ceph-csi-drivers chart, and the platform component
	// kubevirt/components/cdi-v1.66 applies CDI 1.66: they replace what a
	// running cluster has instead of adopting it, so the gate refuses a cluster
	// that already runs one of them.
	FreshProfile FreshProfile
	// ClusterName is only used to render the exact remediation command.
	ClusterName string
	Out         io.Writer
}

// FreshProfile records which parts of the new-install profile an overlay
// selects.
type FreshProfile struct {
	Core bool // a Flux Kustomization's spec.path is infrastructure/core-managed-v3
	CDI  bool // platform.yaml's spec.components include kubevirt/components/cdi-v1.66
}

// freshUpgrades are the components the new-install profile installs at a newer
// line than an existing installation runs, with the CRD that shows one is
// already there. Pinning cannot hold them: Kyverno and CDI are vendored
// manifests, and the Rook 1.20 tree adds the Ceph-CSI drivers chart that a
// Rook 1.19 operator conflicts with.
var freshUpgrades = []struct {
	name, crd, why string
	cdi            bool // selected by the CDI component rather than core-managed-v3
}{
	{"Kyverno", "clusterpolicies.kyverno.io", "Kyverno 1.20 no longer runs kyverno.io ClusterPolicies", false},
	{"Rook-Ceph", "cephclusters.ceph.rook.io", "the Rook 1.20 tree adds the ceph-csi-drivers chart; Rook 1.19 -> 1.20 is its own upgrade", false},
	{"CDI", "cdis.cdi.kubevirt.io", "kubevirt/components/cdi-v1.66 applies CDI 1.66 over the vendored release", true},
}

// ReadFreshProfile reads clusters/<name>/infrastructure.yaml and platform.yaml
// in overlayDir. Paths are compared after YAML decoding, without a leading
// "./" or a trailing "/". An infrastructure.yaml that cannot be read or parsed
// is an error: the caller fails closed. A missing platform.yaml selects no
// CDI component.
func ReadFreshProfile(overlayDir string) (FreshProfile, error) {
	var p FreshProfile
	clean := func(s string) string { return strings.TrimSuffix(strings.TrimPrefix(strings.TrimSpace(s), "./"), "/") }
	docs := func(name string) ([]map[string]any, error) {
		b, err := os.ReadFile(filepath.Join(overlayDir, name))
		if err != nil {
			return nil, err
		}
		var out []map[string]any
		dec := yaml.NewDecoder(bytes.NewReader(b))
		for {
			var d map[string]any
			if err := dec.Decode(&d); err != nil {
				if errors.Is(err, io.EOF) {
					return out, nil
				}
				return nil, fmt.Errorf("%s: %w", name, err)
			}
			out = append(out, d)
		}
	}
	spec := func(d map[string]any) map[string]any { s, _ := d["spec"].(map[string]any); return s }
	infra, err := docs("infrastructure.yaml")
	if err != nil {
		return p, err
	}
	for _, d := range infra {
		if path, ok := spec(d)["path"].(string); ok && clean(path) == "infrastructure/core-managed-v3" {
			p.Core = true
		}
	}
	platform, err := docs("platform.yaml")
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return p, err
	}
	for _, d := range platform {
		components, _ := spec(d)["components"].([]any)
		for _, c := range components {
			if s, ok := c.(string); ok && clean(s) == "kubevirt/components/cdi-v1.66" {
				p.CDI = true
			}
		}
	}
	return p, nil
}

// CheckAdoptPinned verifies that every pre-existing component kube-dc
// would install is version-pinned to its LIVE version in
// cluster-config.env, so Flux's first reconcile adopts it in place
// without an upgrade/restart. It re-runs adopt.PinVersions (the same
// engine as `bootstrap adopt --pin-versions`) with NO escape options —
// at init time the operator is expected to have already resolved every
// component. Outcomes:
//
//   - all pre-existing components already pinned (or none present) → pass
//     (prints a one-line adopt-safe note when any were adopted).
//   - one or more would drift (pending pin) or are undetected → FAIL
//     CLOSED with the `bootstrap adopt --pin-versions` remediation,
//     unless opts.Allow (then a warning + proceed).
//
// Soft-skips (returns nil) when Inspector or Env is absent — the gate
// only bites when it has a live cluster AND the effective env to compare.
func CheckAdoptPinned(ctx context.Context, opts AdoptGateOptions) error {
	if opts.Inspector == nil || opts.Env == nil {
		return nil
	}
	res, err := adopt.PinVersions(ctx, opts.Inspector, opts.Env, adopt.PinOptions{})
	if err != nil {
		return fmt.Errorf("adopt preflight: %w", err)
	}

	target := opts.ClusterName
	if target == "" {
		target = "<cluster>"
	}

	// The no-overlay boundary is enforced FIRST — before the "nothing to
	// pin" success path. --mode=adopt pins INTO an existing
	// clusters/<name>/cluster-config.env, so with no overlay there is
	// nothing to adopt in place. Even a reachable cluster with ZERO
	// detected components must NOT silently proceed to Apply (that would
	// be foreign-cluster import, which isn't automated yet). Telling the
	// operator to "run adopt --pin-versions" would be circular (nowhere to
	// write) — guide them to scaffold the cluster into the fleet first.
	// Fail closed unless --allow-unpinned-adopt.
	if opts.OverlayMissing {
		fmt.Fprintf(opts.Out, "[adopt] cluster %q has no fleet overlay (clusters/%s/cluster-config.env) yet.\n", target, target)
		if names := unpinnedNames(res); len(names) > 0 {
			fmt.Fprintf(opts.Out, "        detected but unpinnable without an overlay: %s\n", strings.Join(names, ", "))
		}
		fmt.Fprintln(opts.Out, "  Adopt-in-place pins INTO an existing overlay — scaffold the cluster into")
		fmt.Fprintln(opts.Out, "  the fleet first (importing a foreign cluster with no overlay isn't automated yet).")
		if opts.Allow {
			fmt.Fprintln(opts.Out, "[adopt] --allow-unpinned-adopt set — proceeding anyway (RISKY: expect upgrades/restarts on first reconcile).")
			return nil
		}
		return fmt.Errorf("init --mode=adopt: cluster %q has no fleet overlay to pin into (clusters/%s/cluster-config.env) — scaffold it into the fleet first; foreign-cluster import isn't automated yet (or pass --allow-unpinned-adopt to proceed anyway)",
			target, target)
	}

	// The new-install profile upgrades what it finds: adopting a running
	// cluster onto it is not an in-place adoption. Fail closed when the
	// cluster already runs one of those components.
	if opts.FreshProfile.Core || opts.FreshProfile.CDI {
		crds, err := opts.Inspector.ListCRDs(ctx)
		if err != nil {
			return fmt.Errorf("adopt preflight: list CRDs: %w", err)
		}
		present := make(map[string]bool, len(crds))
		for _, c := range crds {
			present[c] = true
		}
		var found []string
		for _, u := range freshUpgrades {
			if selected := (u.cdi && opts.FreshProfile.CDI) || (!u.cdi && opts.FreshProfile.Core); selected && present[u.crd] {
				found = append(found, u.name)
				fmt.Fprintf(opts.Out, "[adopt] %s is already installed (CRD %s): %s.\n", u.name, u.crd, u.why)
			}
		}
		if len(found) > 0 {
			fmt.Fprintf(opts.Out, "  clusters/%s selects the profile for new installations (infrastructure/core-managed-v3, kubevirt/components/cdi-v1.66).\n", target)
			fmt.Fprintln(opts.Out, "  To adopt a cluster on Kyverno 1.19 / Rook 1.19 / CDI 1.65 in place, select infrastructure/core-managed-v2,")
			fmt.Fprintln(opts.Out, "  platform/cdi-block-device-access and kube-dc/components/private-ca-workloads, and leave out kubevirt/components/cdi-v1.66.")
			fmt.Fprintln(opts.Out, "  A cluster that already runs Kyverno 1.20, Rook 1.20 with the ceph-csi-drivers release and CDI 1.66 can pass --allow-unpinned-adopt.")
			if !opts.Allow {
				return fmt.Errorf("init --mode=adopt: cluster %q already runs %s, which the new-install profile (infrastructure/core-managed-v3, kubevirt/components/cdi-v1.66) would replace — adopt it with core-managed-v2 (see above), or pass --allow-unpinned-adopt to proceed anyway",
					target, strings.Join(found, ", "))
			}
			fmt.Fprintln(opts.Out, "[adopt] --allow-unpinned-adopt set — proceeding anyway (RISKY: the first reconcile replaces these components).")
		}
	}

	// Overlay exists. Nothing would drift and nothing is undetected → adopt-safe.
	if len(res.Pins) == 0 && !res.HasUnresolved() {
		if n := len(res.AlreadyPinned); n > 0 {
			fmt.Fprintf(opts.Out, "[adopt] %d pre-existing component(s) already pinned to live versions — safe to adopt in place.\n", n)
		}
		return nil
	}

	// Overlay exists but components would drift or are undetected. Build
	// the detailed list (printed line-by-line) + a compact names-only list
	// (for the returned error, so it isn't a wall of text that repeats what
	// was just printed). Drifting pins first (would upgrade/restart), then
	// undetected (can't verify → unsafe).
	var problems, names []string
	for _, p := range res.Pins {
		cur := p.Current
		if cur == "" {
			cur = "(unset)"
		}
		problems = append(problems, fmt.Sprintf("%s: %s=%s but live is %s", p.Component, p.VersionKey, cur, p.Live))
		names = append(names, p.Component)
	}
	for _, u := range res.Undetected {
		problems = append(problems, u+": live version not readable and not pinned")
		names = append(names, u)
	}

	fmt.Fprintf(opts.Out, "[adopt] %d pre-existing component(s) are NOT pinned to their live versions:\n", len(problems))
	for _, p := range problems {
		fmt.Fprintf(opts.Out, "        - %s\n", p)
	}
	fmt.Fprintf(opts.Out, "  Flux's first reconcile would upgrade/restart these. Pin them first:\n")
	fmt.Fprintf(opts.Out, "      kube-dc bootstrap adopt %s --kubeconfig <target> --pin-versions --yes\n", target)

	if opts.Allow {
		fmt.Fprintln(opts.Out, "[adopt] --allow-unpinned-adopt set — proceeding anyway (RISKY: expect upgrades/restarts on first reconcile).")
		return nil
	}
	return fmt.Errorf("init --mode=adopt: %d pre-existing component(s) not version-pinned (%s) — run `bootstrap adopt %s --pin-versions` first (see list above), or pass --allow-unpinned-adopt to proceed anyway",
		len(names), strings.Join(names, ", "), target)
}

// unpinnedNames is the set of detected components that would need pinning
// (pending pins + undetected). Used only to enrich the no-overlay message
// when components were detected on a cluster that has no fleet overlay.
func unpinnedNames(res *adopt.PinResult) []string {
	names := make([]string, 0, len(res.Pins)+len(res.Undetected))
	for _, p := range res.Pins {
		names = append(names, p.Component)
	}
	names = append(names, res.Undetected...)
	return names
}
