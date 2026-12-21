package openbao

// M5-T07 — policy-generation compile-time marker (B-001 resolution).
//
// The controller-tier policies + roles (ManagerPolicy, DBManagerPolicy,
// their k8s-host auth-role bindings) evolve across kube-dc releases —
// new HCL paths for new engines, rotated SA names, changed TTLs. When
// a chart upgrade extends the policy set, EXISTING clusters carry the
// OLDER policies until the operator re-runs `openbao setup-controller-
// auth --refresh-policy`.
//
// Detecting that drift needs a version cookie the CLI can compare
// against a marker stamped on the cluster:
//
//   - `PolicyGeneration` — compile-time constant, bumped in the
//     SAME PR that extends ManagerPolicyHCL / DBManagerPolicyHCL /
//     ManagerRoleParams / DBManagerRoleParams. Every kube-dc binary
//     carries the generation number it knows how to install.
//
//   - `AnnotationPolicyGeneration` — Kubernetes annotation on
//     svc/openbao. Stamped by SetupControllerAuth after every
//     successful run (Full OR RefreshPolicy — the whole point of
//     Refresh is to close this drift, so it MUST bump the stamp).
//
//   - `ReadPolicyGenerationInstalled(ctx, bao)` — the read side.
//     Absent annotation → 0 (represents "legacy install pre-M5-T07");
//     malformed value → 0 with a wrapped error so callers can
//     distinguish "never set" from "adapter/parse failed".
//
// Drift is `PolicyGeneration > installed`. Consumers:
//
//   - `bootstrap openbao status` (M5-T04) renders "Policy generation:
//     N (installed: M) — DRIFT: run refresh-policy" under drift, "up
//     to date" otherwise.
//   - M1 doctor's `PolicyGenerationProbe` (this file's `NewProbe`)
//     surfaces the same signal in the doctor's Verifies+Suggests
//     section with the `refresh-policy` FixHint.
//
// **CLI never blocks on drift** — the operator decides when to run
// refresh-policy. Drift is StatusPartial + SeverityInfo, not Blocker.
// Rationale: a chart-published PolicyGeneration bump can arrive on
// an operator's laptop days before the cluster's next planned
// maintenance window; refusing to run any other subcommand until
// they refresh would be the wrong ergonomic.
//
// **Bump policy** — increment PolicyGeneration by 1 in the SAME PR
// that changes any of: ManagerPolicyHCL, DBManagerPolicyHCL,
// ManagerRoleParams(), DBManagerRoleParams(), ManagerSAName,
// DBManagerSAName, ManagerSAns, DBManagerSAns, or the KubernetesAuth
// config-write behaviour. Skipping the bump means clusters that ran
// the PRIOR generation will silently carry the OLD policies with
// no drift signal.

import (
	"context"
	"fmt"
	"strconv"

	"github.com/shalb/kube-dc/cli/internal/bootstrap/ports"
)

// PolicyGeneration is the compile-time generation number this
// binary knows how to install. Bump alongside any change to the
// controller-tier policies/roles (see file header).
//
// **Generation history**:
//   - Generation 1: initial manager + db-manager policies and roles; first
//     stamped by clusters running M5-T07 (2026-07-03).
//   - Generation 2: adds SnapshotPolicyHCL and the openbao/openbao-snapshot
//     Kubernetes-auth role with a 15-minute no-default-policy token (2026-07-17).
//   - Generation 3: denies the manager token the reserved managed-service KV
//     prefix (kube-dc-svc-*) in every Org and mount, so a tenant-created
//     ManagedSecret under that prefix cannot have this controller write the
//     credential on their behalf (2026-09-13).
//   - Generation 4: dedicated managed-service KV publisher and CAS retirement.
//   - Generation 5: managed-service database engine paths (kube-dc-svc-*
//     config, roles, static roles and credentials, rotation, lease
//     revoke-prefix) (2026-09-18).
//   - Generation 6: lease lookup and revoke for database lease expiry
//     (2026-09-30).
//   - Generation 7: the manager may configure the managed VM SSH engines of a
//     pilot Organization: the key registry's KV /config, the SSH CA's
//     /config/ca and its /roles/managed-user; the root auth, sys and
//     identity configuration and roles are denied, which the `+/+/...`
//     rules (generations 5 and 7) would otherwise match (2026-11-29).
//   - Generation 8: the manager provisions each Organization's VPN CA, the
//     pki mount kube-dc-vpn-ca (named, so the SSH CA's roles and issue
//     paths stay closed): root generation, roles device and server, and
//     issue/server; never sign/ (2026-12-11).
//   - Generation 9 removes manager data access under the reserved
//     _kdc_gitops directory for Project repository credentials.
const PolicyGeneration = 9

// AnnotationPolicyGeneration stores the last-stamped generation
// number on svc/openbao. Distinct from AnnotationControllerAuthInstalled
// (which stores an RFC3339 timestamp — WHEN setup ran) so the two
// signals can evolve independently. A cluster where setup ran but
// the CLI bumped PolicyGeneration since then carries a truthful
// installed-timestamp but a stale installed-generation.
const AnnotationPolicyGeneration = "kube-dc.com/openbao-policy-generation"

// ReadPolicyGenerationInstalled reads the currently-stamped
// generation off svc/openbao. Returns (0, nil) when the annotation
// is absent — the canonical "legacy install pre-M5-T07" signal;
// callers interpret 0 vs the compile-time PolicyGeneration to
// detect drift.
//
// Returns (0, err) for adapter failures (apiserver unreachable,
// RBAC denied) OR malformed values (non-integer, negative,
// overflowing int). The distinction between "absent" and "parse
// failed" lets consumers render different guidance — absent is
// "run setup-controller-auth (or --refresh-policy)"; malformed is
// "manually inspect svc/openbao annotations".
func ReadPolicyGenerationInstalled(ctx context.Context, bao ports.OpenBaoClient) (int, error) {
	if bao == nil {
		return 0, fmt.Errorf("openbao: ReadPolicyGenerationInstalled: OpenBaoClient is nil")
	}
	raw, err := bao.GetAnnotation(ctx, "openbao", AnnotationPolicyGeneration)
	if err != nil {
		return 0, fmt.Errorf("openbao: read %s: %w", AnnotationPolicyGeneration, err)
	}
	if raw == "" {
		// Absent — legacy install / never stamped.
		return 0, nil
	}
	n, err := strconv.Atoi(raw)
	if err != nil {
		return 0, fmt.Errorf("openbao: parse %s=%q: %w", AnnotationPolicyGeneration, raw, err)
	}
	if n < 0 {
		return 0, fmt.Errorf("openbao: negative generation %d in %s — legacy stamp corruption?", n, AnnotationPolicyGeneration)
	}
	return n, nil
}
