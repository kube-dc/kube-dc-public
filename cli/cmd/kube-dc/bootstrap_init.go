package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"charm.land/huh/v2"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
	clientcmdapi "k8s.io/client-go/tools/clientcmd/api"

	"github.com/shalb/kube-dc/cli/internal/bootstrap"
	k8sadapter "github.com/shalb/kube-dc/cli/internal/bootstrap/adapters/k8s"
	"github.com/shalb/kube-dc/cli/internal/bootstrap/adopt"
	"github.com/shalb/kube-dc/cli/internal/bootstrap/anchors"
	"github.com/shalb/kube-dc/cli/internal/bootstrap/clusterinit"
	"github.com/shalb/kube-dc/cli/internal/bootstrap/config"
	"github.com/shalb/kube-dc/cli/internal/bootstrap/discover"
	"github.com/shalb/kube-dc/cli/internal/bootstrap/fleetconfig"
	"github.com/shalb/kube-dc/cli/internal/bootstrap/ports"
	"github.com/shalb/kube-dc/cli/internal/bootstrap/tui/screens/initform"
)

// bootstrapInitCmd registers `kube-dc bootstrap init`. M4-T01 of the
// installer-agentic-implementation-plan: the cobra surface, flag
// binding, and typed `InitOptions` construction. The engine slices
// (M4-T02..T13) attach to this command as they ship.
//
// The flag count is high (≥25) but every flag corresponds to a
// cluster-config.env knob or a behaviour gate documented in
// installer-prd §4.1.3. The plan flagged a "split into --config file"
// option once flags exceed 30 — we're under that threshold; v1 stays
// flat-flag.
//
// **Three-mode RunE** (all live as of M4-T12):
//
//	--dry-run             : builds + renders the plan; writes
//	                        canonical JSON to --plan-file; consent
//	                        marker to ~/.kube-dc/init-state/.
//	--apply-plan <path>   : loads the plan, verifies inputs haven't
//	                        drifted, then runs the full apply
//	                        (Scaffold + commit + push + flux-install).
//	(default)             : builds the plan from current opts +
//	                        runs the full apply in one go.
//
// **Cobra cosmetics:** SilenceErrors + SilenceUsage are intentional —
// the validation error already renders the failure cleanly; cobra's
// default "Error: ... \n Usage: ..." block would just add noise on
// validation failure. Help output via `--help` still works.
func bootstrapInitCmd(fleetRepo *string) *cobra.Command {
	return bootstrapInitCmdWithOptions(fleetRepo, nil)
}

// accepted carries the reviewed panel values into the existing init pipeline.
// It skips only input collection; validation, plan, confirmation, and execution
// use the same path as standalone init. In particular it never implies --yes.
func bootstrapInitCmdWithOptions(fleetRepo *string, accepted *clusterinit.InitOptions) *cobra.Command {
	o := &clusterinit.InitOptions{}
	// Flag defaults, shared with the engine's draft.
	defaults := clusterinit.InitDefaults()
	var (
		cephDevicesFlag                                                                                                                string
		setFlags, nodeNICFlags, nodeSSHHostFlags, nodeSSHHostKeyFlags, addonFlags, cephNodeFlags, gpuNodeModeFlags, gpuSSHHostMapFlags []string
		gpuSSHHostOverrides                                                                                                            map[string]string
		// --object-storage-mode is canonical (OS-1); --rook-mode is a
		// deprecated alias for one release. Bound to separate vars so
		// RunE can detect a conflicting double-set instead of silently
		// letting parse order win.
		objectStorageModeFlag, rookModeAliasFlag string
		// --config prefills inputs from a cluster-config.env-format file;
		// --save-config writes the resolved inputs back out as one.
		configPath, saveConfigPath, gpuKubeconfig string
	)

	cmd := &cobra.Command{
		Use:           "init",
		Short:         "Bootstrap a new Kube-DC cluster overlay into the fleet repo (M4)",
		SilenceErrors: true,
		SilenceUsage:  true,
		Long: `Init scaffolds a new cluster overlay into the kube-dc-fleet repo
and drives the post-RKE2 install through to a Flux-reconciled,
OpenBao-initialised cluster. Per installer-prd §4.1.

Three operating modes:

  --dry-run            Print the plan; exit 0; no cluster or fleet mutation (--plan-file, --save-config, and the local consent marker may write operator-selected local files).
  --apply-plan <path>  Apply a previously-written plan (hash-pinned).
  (default)            Walk the install flow against the live fleet.

CI-friendly apply gate: when --no-tty is set, one of --yes,
--apply-plan, or --dry-run is required so unattended runs never
mutate without an explicit operator vouch.

The flag surface mirrors cluster-config.env; --set KEY=VALUE applies
deltas on top of the preset's defaults (--set keys must be
SCREAMING_SNAKE_CASE per the cluster-config.env convention).`,
		Example: `  # Dry-run an existing-fleet add (east1-shape):
  kube-dc bootstrap init \
    --preset=cloud+public-vlan \
    --mode=install \
    --name=east1 \
    --domain=kdc.east1.example.com \
    --node-external-ip=203.0.113.52 \
    --email=ops@east1.example.com \
    --fleet-mode=existing-fleet \
    --repo=~/projects/kube-dc-fleet \
    --object-storage-mode=rook-ceph-multi-node \
    --ceph-node=host5-a=sdb \
    --ceph-node=host6-a=sdb \
    --ceph-node=host7-a=sdb \
    --node-nic=host5-a=enp1s0 \
    --node-nic=host6-a=enp1s0 \
    --node-nic=host7-a=enp1s0 \
    --set=EXT_NET_VLAN_ID=1103 \
    --set=EXT_NET_INTERFACE=bond0 \
    --dry-run

  # CI apply:
  kube-dc bootstrap init --apply-plan=/tmp/east1-plan.json --no-tty`,
		RunE: func(cmd *cobra.Command, args []string) error {
			// Parse repeatable flags into the typed map shape before
			// validation runs. Surface parse errors with the flag name
			// so operators don't have to guess which --set was bad.
			if pairs, err := clusterinit.ParseSetPairs(setFlags); err != nil {
				return fmt.Errorf("--set: %w", err)
			} else {
				o.Sets = pairs
			}
			if pairs, err := clusterinit.ParseSetPairs(nodeNICFlags); err != nil {
				return fmt.Errorf("--node-nic: %w", err)
			} else {
				o.NodeNICs = pairs
			}
			if pairs, err := clusterinit.ParseSetPairs(nodeSSHHostFlags); err != nil {
				return fmt.Errorf("--node-ssh-host: %w", err)
			} else {
				o.NodeSSHHosts = pairs
			}
			if pairs, err := clusterinit.ParseSetPairs(nodeSSHHostKeyFlags); err != nil {
				return fmt.Errorf("--node-ssh-host-key: %w", err)
			} else {
				o.NodeSSHHostKeys = pairs
			}
			if pairs, err := clusterinit.ParseSetPairs(cephNodeFlags); err != nil {
				return fmt.Errorf("--ceph-node: %w", err)
			} else if len(pairs) > 0 {
				o.CephNodes = pairs
			}
			if cmd.Flags().Changed("ceph-devices") {
				if err := o.ImportCephDevices(cephDevicesFlag); err != nil {
					return err
				}
			}
			o.Addons = addonFlags
			if modes, err := clusterinit.ParseGPUNodeModes(gpuNodeModeFlags); err != nil {
				return fmt.Errorf("--gpu-node-mode: %w", err)
			} else if len(modes) > 0 {
				o.GPUNodeModes = modes
			}
			if overrides, err := anchors.ParseSSHHostMapSlice(gpuSSHHostMapFlags); err != nil {
				return fmt.Errorf("--gpu-ssh-host-map: %w", err)
			} else {
				gpuSSHHostOverrides = overrides
			}

			// Resolve the canonical/alias mode pair (OS-1).
			// --object-storage-mode wins; --rook-mode is honoured only
			// when the canonical flag is absent (pflag already printed
			// its deprecation notice). A conflicting double-set is an
			// error — silently preferring either would surprise.
			switch {
			case objectStorageModeFlag != "" && rookModeAliasFlag != "" &&
				objectStorageModeFlag != rookModeAliasFlag:
				return fmt.Errorf("init: --object-storage-mode=%s conflicts with --rook-mode=%s (drop the deprecated --rook-mode)",
					objectStorageModeFlag, rookModeAliasFlag)
			case objectStorageModeFlag != "":
				o.RookMode = clusterinit.RookMode(objectStorageModeFlag)
			case rookModeAliasFlag != "":
				o.RookMode = clusterinit.RookMode(rookModeAliasFlag)
			}

			if accepted != nil {
				*o = *accepted
			}

			// --repo is the persistent flag from the parent bootstrap
			// command; reflect it into options so the engine doesn't
			// have to re-resolve it.
			if o.Repo == "" && fleetRepo != nil {
				o.Repo = *fleetRepo
			}
			// Still empty means the operator passed no --repo, no
			// KUBE_DC_INIT_REPO, and no $KUBE_DC_FLEET. Apply the DOCUMENTED
			// default rather than carrying "" forward: the fleet starter is
			// extracted into this directory and the overlay written there, so an
			// empty value let a new-repo dry run pass and then failed the apply
			// at "starter: RepoPath is required" — after the operator had
			// already reviewed and approved the plan.
			// NOT for existing-fleet: that mode reads sibling clusters, age
			// recipients and version pins from the checkout, so silently
			// defaulting the path would render a plan with an empty "prior
			// clusters" list that looks authoritative. It is refused at
			// validation instead, which is the right behaviour and is pinned by
			// TestBootstrapInit_ExistingFleetRequiresRepo.
			// The rule is shared with the engine's draft (DefaultFleetRepo).
			if repo := clusterinit.DefaultFleetRepo(o, os.UserHomeDir); repo != "" {
				fmt.Fprintf(cmd.OutOrStdout(),
					"[init] no --repo given; using the default fleet path %s\n", repo)
			}

			// Real control-plane node names, for the ingress-placement checks.
			// Resolved before validation so a mixed control-plane/worker ingress
			// set is refused up front rather than discovered at scaffold time.
			//
			// ONLY when the current kubeconfig context actually addresses THIS
			// cluster. Otherwise an operator with an unrelated current context
			// would have that cluster's control-plane names used to judge this
			// one's ingress set — blocking a correct topology, or blessing a
			// mixed one, on evidence from somebody else's cluster. Empty means
			// the placement checks stand down, which is the right failure
			// direction for a rule we cannot evaluate.
			if _, targets := clusterinit.KubeconfigTargetsNamedCluster(o.Name, o.Domain, o.NodeExternalIP, controlPlaneAddrs(o)); targets {
				o.ControlPlaneNodes = controlPlaneNodeNames(cmd.Context())
			}

			// Prefill: seed o from --config (a cluster-config.env-format
			// file) + KUBE_DC_INIT_* env BEFORE the wizard/validation, so
			// the panel opens pre-filled and explicit flags still win
			// (precedence via cmd.Flags().Changed). See clusterinit/prefill.go.
			if accepted == nil {
				if err := applyInitPrefill(cmd, o, configPath); err != nil {
					return err
				}
			}

			// `--no-tty` auto-toggles when stdout is captured (tests,
			// pipelines). Mirror the doctor/status convention so the
			// apply gate doesn't trip on `kube-dc bootstrap init |
			// tee log.txt` (the consent here is the explicit `--yes`
			// or `--apply-plan`, not the writer shape).
			if !o.NoTTY && !isWriterTTY(cmd.OutOrStdout()) {
				o.NoTTY = true
			}

			// T6 wizard: `kube-dc bootstrap init` launched bare in a
			// TTY (no --name, no plan flags) runs the huh form to
			// populate the SAME InitOptions the flags would — then
			// the normal Validate → plan → confirm path continues
			// unchanged (thin-generator contract, OS-5 §7.1). A
			// cancelled form aborts cleanly with options untouched.
			wizardFlags := ""
			if accepted != nil && !o.NoTTY && !o.DryRun {
				state := &initform.State{}
				state.FromOptions(o)
				wizardFlags = state.EquivalentFlags(o)
			}
			if accepted == nil && bareInitInvocation(cmd) && !o.NoTTY {
				// Sibling-mode hint (OS-5 §7.3): computed against a
				// copy forced to existing-fleet — at this point the
				// operator hasn't picked a fleet mode yet, and the
				// hint helper soft-fails to "" on any miss.
				hintOpts := *o
				hintOpts.FleetMode = clusterinit.FleetExistingFleet
				// T6+: the Proxmox-style settings panel (RunPanel)
				// replaced the sequential huh form. A cancelled panel
				// aborts init cleanly.
				eq, err := initform.RunPanel(o, siblingObjectStorageModeHint(&hintOpts), panelProbeForTarget(cmd.Context(), o), bootstrapPanelServices(cmd.Context()))
				if err != nil {
					if errors.Is(err, initform.ErrPanelCancelled) {
						return nil
					}
					return fmt.Errorf("init wizard: %w", err)
				}
				wizardFlags = eq
			}

			// Resolve --mode=auto BEFORE Validate so the substituted
			// Mode reaches both Validate (which still refuses
			// ModeAuto as a safety net) and BuildPlan. Pass-through
			// for explicit --mode values is a no-op inside
			// ResolveMode. (M4-T03.)
			autoResolution, err := resolveAutoMode(cmd.Context(), cmd.OutOrStdout(), o)
			if err != nil {
				return err
			}
			if err := guardAutoDetectedMode(cmd.OutOrStdout(), o, autoResolution); err != nil {
				return err
			}

			if err := o.Validate(); err != nil {
				// OS-1 design call: never inherit the mode, but when a
				// template sibling exists its mode is the best hint an
				// operator could get. Enrich the typed required error;
				// any sniff failure degrades to the plain error.
				if errors.Is(err, clusterinit.ErrObjectStorageModeRequired) {
					if hint := siblingObjectStorageModeHint(o); hint != "" {
						return fmt.Errorf("%w; %s", err, hint)
					}
				}
				return err
			}
			if o.InstallationKind == "" {
				return fmt.Errorf("init: --installation-kind is required (kube-dc or cloudsigma)")
			}
			if err := deriveServicesStorageBudget(cmd.Context(), o); err != nil {
				return fmt.Errorf("init: %w", err)
			}
			if err := verifyServicesDatabaseClass(cmd.Context(), o); err != nil {
				return fmt.Errorf("init: %w", err)
			}
			if err := verifyServicesHAStorage(cmd.Context(), o); err != nil {
				return fmt.Errorf("init: %w", err)
			}
			if _, err := clusterinit.ResolveManagedServices(o); err != nil {
				return fmt.Errorf("init: %w", err)
			}
			// M4-T05 GitLab fail-closed boundary RETIRED (properly
			// this time): the coordinated `kube-dc-fleet` PR
			// landing alongside this slice made `flux-install.sh`
			// provider-aware via `KUBE_DC_PROVIDER` env — dispatches
			// `flux bootstrap github` vs `flux bootstrap gitlab`
			// with matching token env-var handling. `add-cluster.sh`
			// was already provider-agnostic (writes Flux
			// Kustomizations that reference the auto-generated
			// `GitRepository name: flux-system` — Flux stores the
			// remote URL there). `runFluxInstall` now passes
			// `KUBE_DC_PROVIDER` + owner/repo/token env through
			// ApplyOptions. The sentinel becomes a deprecated
			// no-op; retained one release for backward-compat
			// `errors.Is` checks.

			// Preset's required-key check runs after structural
			// Validate so the operator sees one error per pre-flight
			// concern (structural typos first, then preset-shape
			// gaps). M4-T04 catches "missing EXT_PUBLIC_VLAN_ID for
			// cloud+public-vlan" before the plan is ever rendered.
			if err := clusterinit.ValidatePresetRequiredKeys(o); err != nil {
				return err
			}
			// Input material loads + validates BEFORE any state mutates (and
			// before the plan renders), in one door shared with the engine's
			// draft: byo-wildcard TLS (a mismatched key, wrong-domain SAN or
			// expired certificate fails a dry-run too, with zero files
			// written), the acme-dns01-route53 and Cloudflare DNS-01 solver
			// credentials, and the private CA bundle. The plan binds each by
			// its fingerprint. Only non-secret facts are printed; the
			// runApplyEngine path re-loads through the same loaders so the
			// material never rides a plan or a config struct.
			if err := clusterinit.BindInputMaterial(o, os.Getenv, func(material any) {
				switch m := material.(type) {
				case *clusterinit.WildcardTLSMaterial:
					fmt.Fprintf(cmd.OutOrStdout(), "[preflight] byo-wildcard TLS validated: subject=%s notAfter=%s sha256=%s (nothing renews this for you)\n",
						m.Subject, m.NotAfter.Format("2006-01-02"), m.Fingerprint[:16])
				case *clusterinit.DNS01Route53Material:
					fmt.Fprintf(cmd.OutOrStdout(), "[preflight] acme-dns01-route53 validated: zone=%s accessKeyID=%s secret sha256=%s (cert-manager renews automatically)\n",
						m.ZoneID, m.AccessKeyID, m.Fingerprint[:16])
				case *clusterinit.DNS01CloudflareMaterial:
					fmt.Fprintf(cmd.OutOrStdout(), "[preflight] Cloudflare DNS-01 validated: scope=%s zone=%q token sha256=%s (cert-manager renews automatically)\n",
						m.Scope, m.Zone, m.Fingerprint[:16])
				case *clusterinit.TrustedCAMaterial:
					fmt.Fprintf(cmd.OutOrStdout(), "[preflight] private-CA bundle validated: certificates=%d sha256=%s\n",
						m.CertCount, m.Fingerprint[:16])
				}
			}); err != nil {
				return err
			}

			gpu := o.GPU()
			var gpuReader ports.GPUClusterReader
			if gpu.Platform == clusterinit.GPUPlatformEnabled {
				if strings.TrimSpace(gpuKubeconfig) == "" {
					return fmt.Errorf("init: --gpu-kubeconfig is required when --gpu-platform=enabled so plugin conflicts are checked against an explicit target cluster")
				}
				gpuReader, err = bootstrap.NewGPUClusterOnly(gpuKubeconfig)
				if err != nil {
					return fmt.Errorf("GPU target preflight: %w", err)
				}
			}
			inventories, err := runGPUHostCompatibilityPreflight(cmd.Context(), cmd.OutOrStdout(), gpu, gpuSSHHostOverrides)
			if err != nil {
				return err
			}
			if err := clusterinit.ValidateGPUClusterConflicts(cmd.Context(), gpu, inventories, gpuReader); err != nil {
				return fmt.Errorf("GPU target preflight: %w", err)
			}
			if gpu.Platform == clusterinit.GPUPlatformEnabled && gpu.SharedAllocator == clusterinit.GPUSharedAllocatorAuto {
				report, err := evaluateGPUAutoDRA(cmd.Context(), gpuKubeconfig, time.Now())
				if err != nil {
					return fmt.Errorf("GPU DRA auto-selection: %w", err)
				}
				for _, item := range report.Checks {
					state := "PASS"
					if !item.Pass {
						state = "FAIL"
					}
					fmt.Fprintf(cmd.OutOrStdout(), "[DRA %s] %s: %s\n", state, item.Name, item.Message)
				}
				if !report.Ready {
					return fmt.Errorf("GPU DRA auto-selection failed; choose an explicit staged allocator or resolve every failed check; compatibility mode was not selected")
				}
			}
			if gpu.Platform == clusterinit.GPUPlatformEnabled {
				fmt.Fprintln(cmd.OutOrStdout(), "[preflight] Accelerators: target identity, mode labels, and device-plugin ownership qualified")
			}

			// --save-config: persist the resolved input surface as a
			// reusable cluster-config.env-format spec (runs on --dry-run
			// too, to prepare a spec). Never includes the git token.
			if saveConfigPath != "" {
				// The spec is operator scratch, written BEFORE the plan is
				// verified and before the live-mode re-probe — so it must
				// never land inside the fleet checkout, where it would be a
				// pre-gate mutation of fleet state (codex 2026-08-16).
				if inside, ierr := pathInsideRepo(saveConfigPath, o.Repo); ierr != nil {
					return fmt.Errorf("init --save-config: %w", ierr)
				} else if inside {
					return fmt.Errorf("init --save-config: %s is inside the fleet checkout %s — write the spec outside the repo (it is reviewed input, not fleet state)", saveConfigPath, o.Repo)
				}
				if err := clusterinit.WriteSpec(o, saveConfigPath); err != nil {
					return fmt.Errorf("init --save-config: %w", err)
				}
				fmt.Fprintf(cmd.OutOrStdout(), "[spec] wrote reusable input spec → %s\n", saveConfigPath)
			}

			// M4-T13: domain-collision check against existing
			// siblings. Fails loudly if the operator's --domain is
			// already in use; otherwise no-op for non-existing-fleet
			// modes.
			if err := checkDomainCollision(o); err != nil {
				return err
			}

			// M4-T09: age-key enrollment check (existing-fleet branch).
			// Skipped on dry-run when there's no plausible age key on
			// disk — operators can still dry-run a plan without being
			// a keyholder yet; apply paths will refuse the engine
			// when M5-T01 needs the key.
			//
			// **Dry-run must NOT mutate** — the age-key auto-generate
			// path (M4-T09 greenfield-generate close) runs
			// `bootstrap/generate-age-key.sh` which creates `age.key`
			// on disk. Pass `mutationsAllowed=!o.DryRun` into the
			// gate so plan previews stay side-effect-free. Also pass
			// `cmd.Context()` so operator Ctrl-C cancellation
			// interrupts a long-running generate script.
			// mutationsAllowed=false HERE for every path (codex 2026-08-16):
			// generation used to fire at this point on a starter-shaped repo
			// with no age.key — creating age.key + committing .sops.yaml
			// BEFORE the plan was loaded/verified and before the live-mode
			// re-probe, so a stale/tampered plan or a cluster whose mode
			// changed mutated the checkout and was refused only afterwards.
			// The engine generates itself (runApplyEngine, after the
			// re-probe, before scaffold needs the key). This call now only
			// validates an already-present key; "not found / deferred" is a
			// warning on every path, a hard error only when a key exists
			// but is not enrolled.
			if err := validateAgeKeyEnrollment(cmd.Context(), cmd.OutOrStdout(), o, false); err != nil {
				if errors.Is(err, clusterinit.ErrAgeKeyNotFound) || errors.Is(err, clusterinit.ErrAgeKeyDryRunSkip) {
					// Keep the WARNING token: dry-run/CI logs grep for it, and
					// on existing-fleet a missing key is a real problem the
					// engine will refuse (it never generates there).
					switch {
					case o.DryRun:
						fmt.Fprintf(cmd.OutOrStdout(), "[sops] WARNING: %v (dry-run writes nothing; on apply the engine generates the key for a greenfield fleet after the plan is verified)\n", err)
					case o.FleetMode == clusterinit.FleetExistingFleet:
						fmt.Fprintf(cmd.OutOrStdout(), "[sops] WARNING: %v — existing-fleet expects the fleet's age key to be present; the apply engine will refuse without it\n", err)
					default:
						fmt.Fprintf(cmd.OutOrStdout(), "[sops] WARNING: %v — the apply engine generates it after the plan is verified and the cluster mode confirmed\n", err)
					}
				} else {
					return err
				}
			}

			// T6 wizard tail: render the plan for review, ask for an
			// explicit apply consent (the flag path's --yes
			// equivalent), and always print the equivalent flag
			// invocation so the interactive run is scriptable.
			if wizardFlags != "" {
				out := cmd.OutOrStdout()
				if err := runInitDryRun(cmd.Context(), out, o); err != nil {
					return err
				}
				// Adopt-mode wizard step: show the live drift preview and,
				// when there's writable drift, offer to pin versions inline
				// (so Flux adopts in place). Declining is fine — the
				// CheckAdoptPinned gate still runs during Apply.
				if o.Mode == clusterinit.ModeAdopt {
					if err := runInitAdoptWizardStep(cmd, out, o); err != nil {
						return err
					}
				}
				fmt.Fprintf(out, "\nEquivalent non-interactive invocation:\n\n%s\n\n", wizardFlags)
				applyNow := false
				if err := huh.NewConfirm().
					Title("Apply this plan now?").
					Description("scaffold + commit + push + flux-install against the fleet repo").
					Affirmative("Apply").Negative("No — just print the plan").
					Value(&applyNow).Run(); err != nil {
					return fmt.Errorf("init wizard: %w", err)
				}
				if !applyNow {
					return nil
				}
			}

			// Interactive apply on a real TTY runs inside the live
			// install screen (milestone checklist + colorized log
			// pane) instead of streaming raw script output to stdout.
			// Dry-run never uses it (nothing mutates); --no-tty / CI
			// keeps the plain stream with a NopReporter (byte-for-byte
			// unchanged output).
			if !o.NoTTY && !o.DryRun {
				return runInitInstallTUI(cmd.Context(), cmd.OutOrStdout(), o, autoResolution)
			}
			initErr := runInit(cmd.Context(), cmd.OutOrStdout(), o, autoResolution, clusterinit.NopReporter{})
			// Plain/CI path: runPostApply already wrote the password-free
			// access block (URLs + kubectl retrieval hint, NO password) to
			// stdout. o.AccessSummary is only set on the interactive path,
			// so this is a no-op here — the admin password never reaches
			// captured CI output.
			if o.AccessSummary != "" {
				fmt.Fprint(cmd.OutOrStdout(), o.AccessSummary)
			}
			return initErr
		},
	}

	// --- Topology ---
	cmd.Flags().StringVar((*string)(&o.Preset), "preset", "",
		fmt.Sprintf("Network topology preset (one of %s; required)", joinPresets(clusterinit.AllPresets)))
	cmd.Flags().StringVar((*string)(&o.Mode), "mode", "",
		fmt.Sprintf("Operating mode (one of %s; required). auto probes the cluster your kubeconfig reaches — it never guesses greenfield, names the cluster it read, and any auto-detected mode must be confirmed interactively or pinned with an explicit --mode before it changes anything", joinModes(clusterinit.AllModes)))
	cmd.Flags().StringVar(&o.Name, "name", "",
		"Cluster name (lowercase, dashes, optionally nested with /; required)")
	cmd.Flags().StringVar(&o.Domain, "domain", "",
		"Cluster FQDN (e.g. kdc.east1.example.com; required)")
	cmd.Flags().StringVar(&o.NodeExternalIP, "node-external-ip", "",
		"External IP of the cluster's wildcard target (one of the public IPs of any node; required)")
	cmd.Flags().StringVar(&o.Email, "email", "",
		"Operator email — used for cert-manager / LetsEncrypt registration (required)")

	// --- Fleet ---
	cmd.Flags().StringVar((*string)(&o.FleetMode), "fleet-mode", "",
		fmt.Sprintf("Fleet-repo relation (one of %s; required)", joinFleetModes(clusterinit.AllFleetModes)))
	cmd.Flags().StringVar(&o.ProviderHost, "provider-host", "", "Git provider hostname and optional HTTPS port (default: provider public host)")
	cmd.Flags().StringVar((*string)(&o.Provider), "provider", "",
		"Remote-repo hosting provider (`github` or `gitlab`): selects the repo created in new-repo mode, the Flux bootstrap flavour and the push credential; unset with a non-github.com remote uses the credential glab or gh stored for that host")
	cmd.Flags().StringVar(&o.GitHubOwner, "github-owner", "",
		"Owner/group for --fleet-mode=new-repo (required in that mode; holds the GitLab group when --provider=gitlab)")
	cmd.Flags().StringVar(&o.GitHubRepo, "github-repo", "",
		"Repo name for --fleet-mode=new-repo (required in that mode)")
	cmd.Flags().StringVar(&o.GitHubToken, "github-token", "",
		"Provider PAT; leave unset to source via `gh auth token` / `glab auth login` state (never logged)")

	// --- Overrides ---
	// StringArray, NOT StringSlice: StringSlice CSV-splits the value, so a
	// key whose value legitimately contains commas is torn apart. The
	// documented invocation
	//   --set=KUBE_OVN_MASTER_NODES=192.168.0.1,192.168.0.2,192.168.0.3
	// died with `--set: expected KEY=VALUE, got "192.168.0.2"`, and there was
	// no escaping that worked -- operators had to fall back to --config.
	// `--set` is already repeatable for multiple keys, so nothing is lost.
	// (bootstrap install's --set has always been StringArray; this aligns
	// init with it.)
	cmd.Flags().StringArrayVar(&setFlags, "set", nil,
		"Override a cluster-config.env key (repeatable; KEY=VALUE; SCREAMING_SNAKE_CASE; values may contain commas)")
	cmd.Flags().StringSliceVar(&nodeNICFlags, "node-nic", nil,
		"Per-node primary NIC (repeatable; NODE=IFACE; drives the customInterfaces patch)")
	cmd.Flags().StringSliceVar(&nodeSSHHostFlags, "node-ssh-host", nil,
		"SSH target for each additional raw Ceph disk node (repeatable; NODE=user@host; strict known_hosts)")
	cmd.Flags().StringSliceVar(&nodeSSHHostKeyFlags, "node-ssh-host-key", nil,
		"Expected server host key for a raw Ceph disk node (repeatable; NODE=SHA256:fingerprint)")

	// --- Object storage (OS-1) ---
	// REQUIRED, no default: the old silent default-to-disabled shipped
	// clusters whose monitoring layer could never converge. `disabled`
	// stays available as an explicit choice (loud plan warning).
	cmd.Flags().StringVar(&configPath, "config", "",
		"Prefill inputs from a cluster-config.env-format file (native keys + KUBE_DC_INIT_* orchestration). Precedence: defaults < --config < KUBE_DC_INIT_* env < flags < TUI edits. An existing cluster's cluster-config.env works as a template (clone-from-sibling)")
	cmd.Flags().StringVar(&saveConfigPath, "save-config", "",
		"After resolving inputs, write them as a reusable cluster-config.env-format spec (config keys + KUBE_DC_INIT_*; never the git token). Runs on --dry-run too, to prepare a spec")
	cmd.Flags().StringVar(&objectStorageModeFlag, "object-storage-mode", "",
		fmt.Sprintf("Object storage mode (REQUIRED; one of %s; external-* recognised but fail closed — fleet stubs)", joinRookModes(clusterinit.AllRookModes)))
	cmd.Flags().StringVar(&rookModeAliasFlag, "rook-mode", "",
		"Deprecated alias for --object-storage-mode")
	_ = cmd.Flags().MarkDeprecated("rook-mode", "use --object-storage-mode")
	cmd.Flags().StringVar(&o.RookOSDNode, "rook-osd-node", "",
		"Node hosting the OSD for --object-storage-mode=rook-ceph-local")
	cmd.Flags().IntVar(&o.RookOSDSizeGB, "rook-osd-size-gb", 0,
		"Backing file size in GiB for local loop storage; not required for a raw disk")
	cmd.Flags().StringVar(&o.RookOSDDevice, "rook-osd-device", "",
		"OSD device for --object-storage-mode=rook-ceph-local (default: fleet template's loop0)")
	cmd.Flags().StringSliceVar(&cephNodeFlags, "ceph-node", nil,
		"OSD node for --object-storage-mode=rook-ceph-multi-node (repeatable; NODE=DEVICE; up to 16 devices)")
	cmd.Flags().StringVar(&cephDevicesFlag, "ceph-devices", "", "Versioned JSON device lists per server; use instead of --ceph-node")
	cmd.Flags().StringVar(&o.CephStorageClass, "ceph-storage-class", "",
		"StorageClass backing OSD PVCs for --object-storage-mode=rook-ceph-pvc")
	cmd.Flags().IntVar(&o.CephOSDCount, "ceph-osd-count", 0,
		"OSD PVC count for --object-storage-mode=rook-ceph-pvc (0 = fleet default 2)")
	cmd.Flags().IntVar(&o.CephOSDVolumeSizeGB, "ceph-osd-volume-size-gb", 0,
		"OSD PVC size in GB for --object-storage-mode=rook-ceph-pvc (0 = fleet default 200)")
	cmd.Flags().StringVar(&o.S3Hostname, "s3-hostname", "",
		"S3 endpoint hostname for the exposure layer (default: s3.<domain>)")
	cmd.Flags().BoolVar(&o.NoS3Exposure, "no-s3-exposure", false,
		"Skip the S3 exposure layer (Certificate + HTTPRoute) — cluster-internal S3 only")
	cmd.Flags().BoolVar(&o.NoKubeVirt, "no-kubevirt", false,
		"VMs are out of scope for this cluster (e.g. cs/CloudSigma) — skip the KubeVirt-eligibility (KVM) preflight, select platform/components/no-kubevirt and leave managed SSH out")
	cmd.Flags().BoolVar(&o.VPN, "vpn", false,
		"Turn VPN access on for this NEW installation (default off): scaffolds the platform's VPN edge (internal Organization platform-vpn, Project edge and the shared VPN address, an EIp from the default EIp network) and enables VPN in the kube-dc HelmRelease. Needs --installation-kind=kube-dc with VMs (not --no-kubevirt). Optional: --set VPN_ADVERTISED_HOST=<name> for a host name in Shared profiles. See docs/platform/vpn.md")
	cmd.Flags().StringVar(&o.InstallationKind, "installation-kind", "",
		"Installation kind (required: kube-dc or cloudsigma); determines managed-services qualification")
	cmd.Flags().StringVar(&o.ManagedServicesMode, "managed-services", defaults.ManagedServicesMode,
		"Managed services on, off, or auto (auto enables on qualified kube-dc storage)")
	cmd.Flags().StringVar(&o.ServicesDatabaseClass, "services-database-class", "",
		"Expandable database StorageClass for managed services (normally derived from storage topology)")
	cmd.Flags().StringVar(&o.ServicesHAStorageClass, "services-ha-storage-class", "",
		"Local-path StorageClass for HA managed services; separate from expandable Development storage")
	cmd.Flags().StringVar(&o.ServicesHAStorageBudget, "services-ha-storage-budget", "",
		"Logical allocation budget for HA local storage, for example 128Gi (not a directory size limit)")
	cmd.Flags().StringVar(&o.ServicesStorageBudget, "services-storage-budget", "",
		"Bounded managed-services storage allocation, for example 100Gi")
	cmd.Flags().StringSliceVar(&o.ServicesEgressProbeURLs, "services-egress-probe", nil,
		"HTTPS URL used to verify managed-services egress (repeatable)")
	cmd.Flags().BoolVar(&o.PAYG, "payg", false,
		"Enable Kube-DC PAYG usage billing on this NEW installation (default off): scaffolds the platform/payg metering + billing layer, PAYG_ENABLED=true, a freshly generated PAYG_INSTALLATION_UID, PAYG_PRODUCTS_REVISION=<name>-<yyyymmdd>, the metering database login (SOPS) and its CNPG role. Requires --set BILLING_PROVIDER=stripe or whmcs; refused for installations billed by a partner. See docs/platform/installation-guide.md")
	cmd.Flags().BoolVar(&o.PAYGManagedFees, "payg-managed-fees", false,
		"With --payg and managed services: prepare managed-service fee evidence on this NEW installation (default off). Writes the platform/payg-managed-fee layer SUSPENDED and pins the fee census image; nothing bills until the scope rendered from the running installation is committed and the first fee period is enrolled. See docs/platform/payg-managed-fees.md")
	cmd.Flags().BoolVar(&o.ImageAcceleration, "image-acceleration", defaults.ImageAcceleration,
		"Wire the on-cluster image path (tenant-addons + cdi-os-mirror + registry-depot zot) into the scaffold; spegel (RKE2 embedded registry) is enabled per node by bootstrap install (default: true)")
	cmd.Flags().StringVar(&o.IngressAddressLayer, "ingress-address-layer", "",
		fmt.Sprintf("Who owns the address your users dial: %s. 'metallb-l2' is the recommended shape — one floating VIP (--set METALLB_FLOATING_IP) that moves between ingress nodes, which is what DNS wants. Use 'none' when your fabric cannot deliver a floating address: clients reach the ingress nodes' own IPs and no MetalLB is installed. Left UNSET this resolves to 'none' — a reserved METALLB_FLOATING_IP is NOT assumed to be your front door (spare and undeliverable reservations exist), so declaring one without a layer is refused rather than guessed. The data plane is identical either way, so this choice cannot make the front door faster — only reachable or not. See docs/platform/installation-guide.md",
			strings.Join(clusterinit.AllAddressLayers, " | ")))
	cmd.Flags().StringSliceVar(&o.IngressNodes, "ingress-node", nil,
		"Node that should carry the ingress label and bind :80/:443 (repeatable). Two or more for production. With a VIP layer these nodes must also run a MetalLB speaker and reach the VIP's L2/BGP fabric")
	cmd.Flags().StringVar(&o.TLSMode, "tls-mode", defaults.TLSMode,
		"Platform TLS mode: 'acme' (cert-manager via the ACME ClusterIssuer, HTTP-01 through the Gateway), 'acme-dns01-route53' or 'acme-dns01-cloudflare' (same issuer, DNS-01 — for private/VPN-only clusters; requires --dns01-route53-* or --dns01-cloudflare-*), or 'byo-wildcard' (operator-supplied *.<domain> certificate, SOPS-committed, ACME Certificates suppressed; requires --tls-cert/--tls-key). See docs/platform/certificates.md")
	cmd.Flags().StringVar(&o.DNS01Route53ZoneID, "dns01-route53-zone-id", "",
		"Route53 hosted-zone ID (Z…) the DNS-01 solver writes challenge records into; acme-dns01-route53 only")
	cmd.Flags().StringVar(&o.DNS01Route53Region, "dns01-route53-region", "",
		"AWS region for the Route53 API calls (default us-east-1); acme-dns01-route53 only")
	cmd.Flags().StringVar(&o.DNS01Route53AccessKeyID, "dns01-route53-access-key-id", "",
		"Static IAM access key ID (AKIA…) scoped to the hosted zone; acme-dns01-route53 only")
	cmd.Flags().StringVar(&o.DNS01Route53SecretKeyFile, "dns01-route53-secret-key-file", "",
		"Path to a file holding the AWS secret access key (alternatively set "+clusterinit.KubeDCDNS01SecretKeyEnv+"); read once, committed only SOPS-encrypted, never logged; acme-dns01-route53 only")
	cmd.Flags().StringVar(&o.DNS01CloudflareZone, "dns01-cloudflare-zone", "",
		"Cloudflare zone (apex, e.g. example.org) the API token is scoped to. With --tls-mode=acme-dns01-cloudflare it is optional (becomes a dnsZones selector guard); with --tls-mode=acme it is the opt-in that adds a Cloudflare DNS-01 solver for the platform WILDCARD only, HTTP-01 staying for every per-host certificate")
	cmd.Flags().StringVar(&o.DNS01CloudflareAPITokenFile, "dns01-cloudflare-api-token-file", "",
		"Path to a file holding the Cloudflare API token (Zone:DNS:Edit + Zone:Zone:Read on the one zone; alternatively set "+clusterinit.KubeDCDNS01CloudflareTokenEnv+"); read once, committed only SOPS-encrypted, never logged")
	cmd.Flags().StringVar(&o.TLSCert, "tls-cert", "",
		"Path to the wildcard certificate chain, leaf first (PEM); byo-wildcard only")
	cmd.Flags().StringVar(&o.TLSKey, "tls-key", "",
		"Path to the matching private key (PEM); read once, committed only SOPS-encrypted, never logged; byo-wildcard only")
	cmd.Flags().StringVar(&o.SiteComponents, "site-components", "",
		"Comma-separated LAYER=PATH entries attaching Fleet-repository Kustomize Components to generated Flux layers (KUBE_DC_INIT_SITE_COMPONENTS)")
	cmd.Flags().StringVar(&o.TrustedCABundle, "trusted-ca-bundle", "",
		"Path to a certificate-only PEM CA bundle trusted by manager, backend, OIDC and OpenBao; written as a public ConfigMap and plan-pinned by SHA-256")
	cmd.Flags().StringVar((*string)(&o.VMStorageMode), "vm-storage-mode", string(defaults.VMStorageMode),
		fmt.Sprintf("VM root-disk storage tier (%s). Auto prepares Block images with KubeVirt on Ceph or a qualified external CSI profile. Local uses local-path. Shared-rbd prepares Filesystem images", joinStringers(clusterinit.AllVMStorageModes)))
	cmd.Flags().StringSliceVar(&o.VMGoldens, "vm-golden", nil,
		"Filesystem golden family for --vm-storage-mode=shared-rbd, repeatable (defaults to Debian 12 and Windows 11 where available)")
	cmd.Flags().StringSliceVar(&o.VMGoldensBlock, "vm-golden-block", nil,
		"Block golden family for auto or shared-rbd-live-migration, repeatable (defaults to every prepared family in the Fleet starter)")
	cmd.Flags().StringVar(&o.ManagedSSHImages, "managed-ssh-images", defaults.ManagedSSHImages,
		"Prepare managed SSH images with KubeVirt (auto, on, or off). For external CSI, set VM_PREPARED_STORAGE_CLASS, VM_PREPARED_SNAPSHOT_CLASS, VM_PREPARED_CSI_DRIVER, and VM_PREPARED_FLUX_DEPENDENCY. Without a release the installation builds its own images (needs image acceleration with object storage); on fails when it cannot")
	cmd.Flags().StringVar(&o.ManagedSSHImagesRelease, "managed-ssh-images-release", "",
		"Path to a qualified managed-ssh-images.json release manifest. Defaults to the manifest in the selected Fleet starter")

	// --- Accelerators ---
	cmd.Flags().StringVar((*string)(&o.GPUPlatform), "gpu-platform", string(defaults.GPUPlatform),
		fmt.Sprintf("GPU platform mode (one of %s)", joinStringers(clusterinit.AllGPUPlatformModes)))
	cmd.Flags().StringVar((*string)(&o.GPUDriverSource), "gpu-driver-source", string(defaults.GPUDriverSource),
		fmt.Sprintf("NVIDIA driver ownership (one of %s)", joinStringers(clusterinit.AllGPUDriverSources)))
	cmd.Flags().StringVar(&o.GPUOperatorVersion, "gpu-operator-version", defaults.GPUOperatorVersion,
		"Pinned NVIDIA GPU Operator chart version")
	cmd.Flags().StringVar(&o.NVIDIADriverVersion, "nvidia-driver-version", defaults.NVIDIADriverVersion,
		"Pinned NVIDIA driver branch/version validated by kube-dc")
	cmd.Flags().StringVar(&o.NVIDIAToolkitVersion, "nvidia-toolkit-version", defaults.NVIDIAToolkitVersion,
		"Pinned NVIDIA container-toolkit version")
	cmd.Flags().BoolVar(&o.HAMiEnabled, "hami-enabled", false,
		"Install Shared GPU scheduling/runtime support (required by pod-hami mode)")
	cmd.Flags().StringVar((*string)(&o.GPUSharedAllocator), "gpu-shared-allocator", string(defaults.GPUSharedAllocator),
		fmt.Sprintf("Shared GPU allocator (one of %s; DRA is recommended and auto fails closed if DRA qualification is unavailable)", joinStringers(clusterinit.AllGPUSharedAllocators)))
	cmd.Flags().StringVar(&o.HAMiVersion, "hami-version", defaults.HAMiVersion,
		"Pinned Shared GPU runtime chart version")
	cmd.Flags().StringVar(&o.HAMiSchedulerVersion, "hami-scheduler-version", defaults.HAMiSchedulerVersion,
		"Pinned kube-scheduler image version used by Shared GPU scheduling")
	cmd.Flags().StringSliceVar(&gpuNodeModeFlags, "gpu-node-mode", nil,
		"Per-node GPU owner (repeatable/comma-separated NODE=pod-hami|vm-passthrough|vm-vgpu|disabled)")
	cmd.Flags().StringSliceVar(&gpuSSHHostMapFlags, "gpu-ssh-host-map", nil,
		"SSH target override for a GPU node (repeatable NODE=HOST); otherwise NODE is resolved through ~/.ssh/config")
	cmd.Flags().StringVar(&gpuKubeconfig, "gpu-kubeconfig", "",
		"Kubeconfig for the exact target cluster used to bind GPU host UUIDs and reject plugin conflicts (required when GPU platform is enabled)")
	cmd.Flags().StringSliceVar(&o.GPUProfiles, "gpu-profile", nil,
		"Stable GPU profile ID to enable (repeatable/comma-separated; never a native resource name)")
	cmd.Flags().BoolVar(&o.AllowUnassignedGPUs, "allow-unassigned-gpus", false,
		"Consent to detected GPU hardware remaining unassigned (required for detect-only)")
	cmd.Flags().BoolVar(&o.VGPUSecretReady, "vgpu-secret-ready", false,
		"Acknowledge that vGPU license/private-registry secrets exist in SOPS (never supplies the secret)")

	// --- Addons ---
	// NOTE: not yet wired into apply — passing --addon currently fails
	// closed (ErrAddonsNotImplemented). Flag + registry retained so the
	// surface is stable for when the addon engine slice ships.
	cmd.Flags().StringSliceVar(&addonFlags, "addon", nil,
		"Enable an addon (RESERVED — not yet implemented; repeatable; one of: metallb, sso-google, stripe-billing, velero)")

	// --- Behaviour gates ---
	cmd.Flags().BoolVar(&o.AllowDNSNotReady, "allow-dns-not-ready", false,
		"Proceed even when M1-T03 DNS probes fail (certs will land Pending until DNS is wired)")
	cmd.Flags().BoolVar(&o.AllowNoKubevirtEligible, "allow-no-kubevirt-eligible", false,
		"Proceed even when the target cluster reports 0 NFD kubevirt-eligible nodes (VM workloads will fail to schedule until at least one node exposes /dev/kvm)")
	cmd.Flags().BoolVar(&o.AllowUnpinnedAdopt, "allow-unpinned-adopt", false,
		"With --mode=adopt: proceed even when pre-existing components aren't version-pinned to their live versions (RISKY — Flux's first reconcile may upgrade/restart them; run `bootstrap adopt --pin-versions` first instead)")
	cmd.Flags().StringVar(&o.SSHHost, "ssh-host", "",
		"SSH host for auto-kubeconfig-pull (M4-T06; deferred — operator must pass kubeconfig manually for v1)")
	cmd.Flags().StringVar(&o.SSHHostKeySHA256, "ssh-host-key-sha256", "", "Expected target SHA256 fingerprint, in addition to known_hosts verification")
	cmd.Flags().StringVar(&o.PrimaryNode, "primary-node", "", "Kubernetes node name reached by --ssh-host; required to map its raw Ceph disk in a multi-node install")
	cmd.Flags().BoolVar(&o.NoSSH, "no-ssh", false,
		"Skip the SSH kubeconfig-pull step. NOTE: this also skips the OIDC-webhook cutover, "+
			"which needs SSH to the control-plane nodes — the install then finishes with every "+
			"Keycloak login returning 401 until you run `kube-dc bootstrap oidc-cutover` yourself")
	cmd.Flags().BoolVar(&o.NoOIDCCutover, "no-oidc-cutover", false,
		"Do NOT wire the apiservers to the OIDC webhook during finalize. Only for control planes whose "+
			"apiserver manifests are owned elsewhere — without the cutover the cluster looks healthy and "+
			"every Keycloak login is rejected; run `kube-dc bootstrap oidc-cutover` yourself")
	cmd.Flags().BoolVar(&o.NoInstallPrereqs, "no-install-prereqs", false,
		"Skip the auto-install-prerequisites step (M4-T07)")
	cmd.Flags().BoolVar(&o.NoCreateRepo, "no-create-repo", false,
		"Skip the GitHub repo creation step (M4-T05; existing-fleet mode skips this anyway)")
	cmd.Flags().StringVar(&o.StarterRef, "starter-ref", "",
		"Fleet-starter OCI artifact to extract into --repo when the shared fleet trees are absent "+
			"(default: oci://ghcr.io/kube-dc/fleet-starter:<qualified-bundle-version>; dev builds use :latest). "+
			"A --repo that already carries the trees skips the pull")
	cmd.Flags().StringVar(&o.MirrorRegistry, "mirror-registry", "",
		"Container image mirror registry (airgap installs)")
	cmd.Flags().StringVar(&o.BundlePullSecret, "bundle-pull-secret", "",
		"Path to a Docker pull-secret JSON (airgap installs)")
	cmd.Flags().StringVar(&o.OpenBaoSharesOut, "openbao-shares-out", "",
		"Operator-supplied write-only file for the 5 OpenBao shares (mode 0600; never under a git tree)")

	// --- Plan/apply flow ---
	cmd.Flags().BoolVar(&o.DryRun, "dry-run", false, "Print the plan; exit 0; no cluster or fleet mutation (--plan-file, --save-config, and the local consent marker may write operator-selected local files)")
	cmd.Flags().BoolVar(&o.DryRun, "print-plan", false, "Alias for --dry-run")
	cmd.Flags().StringVar(&o.PlanFile, "plan-file", "",
		"With --dry-run, write the plan JSON here; with --apply-plan, ignored unless it matches --apply-plan")
	cmd.Flags().StringVar(&o.ApplyPlan, "apply-plan", "",
		"Apply a previously-written plan JSON (hash-pinned; refuses on input drift)")
	cmd.Flags().BoolVar(&o.NoPush, "no-push", false, "Commit locally; do not push to the fleet remote")
	cmd.Flags().BoolVar(&o.NoTTY, "no-tty", false, "Plain stdout (required in CI)")
	cmd.Flags().BoolVarP(&o.Yes, "yes", "y", false, "Skip all interactive confirmations")

	// Mark --print-plan as deprecated-but-supported so help output
	// shows --dry-run as the canonical form. Cobra surfaces both.
	if f := cmd.Flags().Lookup("print-plan"); f != nil {
		f.Hidden = true
	}

	// Soft-validate the flag-set order at registration time. If a
	// future change forgets to wire a flag's parser, this is a fast
	// way to spot it.
	if err := assertRequiredFlagsRegistered(cmd.Flags()); err != nil {
		// Defensive panic — registration is static and bugs here are
		// build-time issues, not runtime.
		panic(fmt.Sprintf("bootstrap init: %v", err))
	}

	return cmd
}

// pathInsideRepo reports whether p resolves to a location inside repo
// (both made absolute + cleaned; symlinks are not followed — a symlink INTO
// the repo is the operator's deliberate choice, and EvalSymlinks would fail
// on the not-yet-existing spec path).
func pathInsideRepo(p, repo string) (bool, error) {
	if repo == "" {
		return false, nil
	}
	ap, err := filepath.Abs(p)
	if err != nil {
		return false, err
	}
	ar, err := filepath.Abs(repo)
	if err != nil {
		return false, err
	}
	rel, err := filepath.Rel(ar, ap)
	if err != nil {
		return false, nil // different volumes etc. → not inside
	}
	// rel == "." (the repo itself) or a descendant → inside; anything that
	// has to climb out ("..", "../x") is outside.
	if rel == "." {
		return true, nil
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)), nil
}

// modeResolution is the value `resolveAutoMode` returns: the
// detected (or explicit) Mode plus the human-readable reason
// rendered as the plan-header "Auto-detected: …" line.
type modeResolution struct {
	Mode   clusterinit.Mode
	Reason string
	// AutoDetected is true when ModeAuto was passed and a probe ran.
	// false for explicit --mode flags (we still record the reason
	// so the renderer can echo "explicit --mode=X" uniformly).
	AutoDetected bool
	// Identity is the cluster the verdict was read from: a sanitized
	// endpoint for humans and the kube-system UID as proof. A mode decision
	// is only meaningful ABOUT a cluster, so the apply path re-checks this
	// immediately before the first mutation — an --ssh-host fetch can swap
	// the current context between the decision and the change.
	Identity clusterIdentity
}

// resolveAutoMode handles `--mode=auto` by probing the current
// kubeconfig and substituting the detected mode into `o.Mode`. For
// any other --mode value this is a pure pass-through.
//
// Probe failures (no kubeconfig, apiserver unreachable, RBAC denied
// on the canary namespace) surface as typed errors via
// clusterinit.ErrK8sUnreachable + a wrap from the prober's
// constructor. The cobra layer prints these directly — operators
// fix the kubeconfig or pass --mode=install|adopt|resume explicitly.
//
// The 5-second probe timeout matches M1 doctor's per-probe budget;
// long enough for a healthy cluster, short enough that a hung
// kubeconfig doesn't block `init`.
func resolveAutoMode(ctx context.Context, out io.Writer, o *clusterinit.InitOptions) (modeResolution, error) {
	if o.Mode != clusterinit.ModeAuto {
		// Explicit --mode — no probe needed. Surface the choice for
		// the plan header uniformly.
		mode, reason, _ := clusterinit.ResolveMode(ctx, o, nil)
		return modeResolution{Mode: mode, Reason: reason, AutoDetected: false}, nil
	}

	if ctx == nil {
		ctx = context.Background()
	}
	probeCtx, cancel := context.WithTimeout(ctx, modeProbeTimeout)
	defer cancel()

	prober, err := newModeProber()
	if err != nil {
		if errors.Is(err, errNoKubeconfigConfigured) {
			// No kubeconfig source at all (fresh bastion). auto does NOT
			// guess greenfield: a "provisional install + re-probe later"
			// design was codex-reviewed twice (2026-08-16) and still left
			// fail-open holes (probe timeout, pre-engine writes such as
			// age-key enrollment, discriminator vs client-go drift). Until
			// those are closed the honest answer is precise remediation.
			return modeResolution{}, fmt.Errorf("%w — auto-detection needs a cluster to inspect; on a fresh bastion pass --mode=install (or fetch the kubeconfig first: kube-dc bootstrap fetch-kubeconfig <name> --ssh-host <user@cp> --domain <domain> --set-current)", err)
		}
		return modeResolution{}, fmt.Errorf("%w (pass --mode=install|adopt|resume explicitly)", err)
	}

	in, err := prober.Probe(probeCtx)
	if err != nil {
		return modeResolution{}, fmt.Errorf("--mode=auto probe failed: %w", err)
	}
	mode, reason, err := clusterinit.DetectMode(in)
	if err != nil {
		return modeResolution{}, err
	}
	if o.RequestedMode == "" {
		o.RequestedMode = clusterinit.ModeAuto
	}
	o.Mode = mode
	identity := clusterIdentity{Endpoint: originOf(prober), UID: in.ClusterUID}
	fmt.Fprintf(out, "Auto-detected mode: %s — %s\n  read from: %s\n\n", mode, reason, identity)
	return modeResolution{Mode: mode, Reason: reason, AutoDetected: true, Identity: identity}, nil
}

// runInit dispatches on the three operating modes documented in the
// cobra Long help: --dry-run / --apply-plan / default-apply. After
// M4-T12 the default-apply and --apply-plan paths both invoke the
// real Apply engine (Scaffold + commit + push + flux-install); only
// flag-validation gating differs.
func runInit(ctx context.Context, out io.Writer, o *clusterinit.InitOptions, modeRes modeResolution, rep clusterinit.StepReporter) error {
	if rep == nil {
		rep = clusterinit.NopReporter{}
	}
	switch {
	case o.DryRun:
		return runInitDryRun(ctx, out, o)

	case o.ApplyPlan != "":
		// The reviewed plan's mode is authoritative for what gets written,
		// but the live cluster may have changed since the dry-run — re-probe
		// before mutating so an `install` plan is never applied over a
		// cluster that has since become Flux-managed. An operator who pins
		// --mode explicitly on the apply is not second-guessed (same rule as
		// default-apply): the plan's hash gate still catches a mismatch.
		return runInitApplyPlan(ctx, out, o, rep, modeRes.AutoDetected, modeRes.Identity)

	default:
		// Default-flow apply: build the plan from validated current
		// inputs, then hand to Apply directly (no LoadPlan or
		// VerifyApplyPlanInput — those gates are specific to the
		// --apply-plan path where the plan was built in a prior
		// session). Re-probe when the mode was auto-resolved (a
		// provisional greenfield answer MUST be checked once the
		// kubeconfig exists; a probed answer is cheap to re-confirm);
		// an explicit --mode is the operator's call and is not second-guessed.
		return runInitDefaultApply(ctx, out, o, rep, modeRes.AutoDetected, modeRes.Identity)
	}
}

// runGPUHostCompatibilityPreflight is the command boundary for the read-only
// GPU host gate. Only enabled product installs open SSH connections; disabled
// and detect-only configurations return before the adapter is constructed.
func runGPUHostCompatibilityPreflight(ctx context.Context, out io.Writer, g clusterinit.GPUConfig, overrides map[string]string) (map[string]discover.GPUHostInventory, error) {
	if g.Platform == "" || g.Platform == clusterinit.GPUPlatformDisabled || g.Platform == clusterinit.GPUPlatformDetectOnly {
		return map[string]discover.GPUHostInventory{}, nil
	}
	sshClient, err := bootstrap.NewSSHOnly()
	if err != nil {
		return nil, fmt.Errorf("GPU host preflight: build SSH adapter: %w", err)
	}
	resolver := anchors.NewHostResolver(overrides)
	inventories, err := clusterinit.DiscoverAndValidateGPUHostsSSH(ctx, g, sshClient, clusterinit.GPUHostResolver(resolver))
	if err != nil {
		return nil, fmt.Errorf("GPU host preflight: %w", err)
	}
	nodes := make([]string, 0, len(inventories))
	for node := range inventories {
		nodes = append(nodes, node)
	}
	sort.Strings(nodes)
	for _, node := range nodes {
		inv := inventories[node]
		fmt.Fprintf(out, "[preflight] Accelerators: node %s qualified for %s: devices=%d iommu=%t vfio=%t kvm=%t\n",
			node, g.NodeModes[node], len(inv.Devices), inv.IOMMUEnabled, inv.VFIOReady, inv.KVMReady)
	}
	return inventories, nil
}

// step runs one milestone function, bracketing it with reporter
// Start/Done so a TUI (or any StepReporter) can render a live checklist
// without the engine's control flow changing. The err is reported AND
// returned unchanged, so existing `if err := …; err != nil { return }`
// call sites keep their semantics.
func step(rep clusterinit.StepReporter, id clusterinit.StepID, fn func() error) error {
	return clusterinit.ExecuteStep(rep, id, fn)
}

// runInitDryRun derives the Plan from `o`, renders it for human
// review, optionally writes the canonical JSON to --plan-file, and
// writes the local consent marker so `--no-tty` apply paths can verify
// "yes, this exact plan was reviewed in this session".
//
// **FleetState in T02**: stubbed — M4-T13 will populate from disk
// (clusters/ listing + sibling cluster-config.env parse). For now,
// fleet-mode=existing-fleet plans surface placeholder prior-cluster
// info derived from the cobra layer's resolveFleetRepo + a directory
// scan if --repo is set; otherwise empty.
func runInitDryRun(ctx context.Context, out io.Writer, o *clusterinit.InitOptions) error {
	fleet := discoverFleetState(o)
	// Freeze the starter ref into the plan (review P1 2026-07-20): an
	// empty override must hash as the CONCRETE version this binary
	// resolves, or a plan reviewed under v0.5.1 could be applied by
	// v0.5.2 and silently pull the newer starter.
	o.StarterRef = starterRefForPlan(out, o)
	if err := requireGreenfieldStarterDigest(o); err != nil {
		return err
	}
	if err := checkStarterChange(out, o); err != nil {
		return err
	}
	plan, err := clusterinit.BuildPlan(o, fleet)
	if err != nil {
		return fmt.Errorf("build plan: %w", err)
	}

	if err := checkInitNodePreflight(ctx, out, o, plan, true); err != nil {
		return err
	}

	fmt.Fprintln(out, "=== kube-dc bootstrap init — DRY RUN ===")
	fmt.Fprintln(out)
	plan.Render(out)
	fmt.Fprintln(out)
	fmt.Fprintln(out, "No mutations performed. To apply this plan, re-run with --apply-plan <plan-file> --yes (or drop --dry-run + add --yes for the default-apply path).")

	if o.PlanFile != "" {
		if err := clusterinit.WritePlanFile(plan, o.PlanFile); err != nil {
			return fmt.Errorf("write plan-file: %w", err)
		}
		fmt.Fprintf(out, "Plan written to %s (mode 0644, atomic temp+rename).\n", o.PlanFile)
	}

	// Write the local consent marker so a subsequent `--no-tty`
	// apply (without --yes / --apply-plan) can verify the operator
	// just reviewed this exact plan. Marker is a per-cluster file
	// under ~/.kube-dc/init-state/ — non-fatal if it fails.
	if err := clusterinit.WriteConsentMarker(plan); err != nil {
		fmt.Fprintf(out, "Note: could not write consent marker (%v); --no-tty apply without --yes/--apply-plan will refuse.\n", err)
	}
	return nil
}

// runInitApplyPlan is the `--apply-plan <path>` flow per the
// reviewer's pre-T10 gate ordering: Validate (already run upstream
// in cobra RunE) → LoadPlan → VerifyApplyPlanInput → Apply.
//
// The plan loaded from disk is the source of truth for the
// cluster's identity (Name, Domain, Preset, Mode,
// InheritedDefaults); the operator's current `--set` /
// `--node-nic` values must hash-match what was in the plan
// (`VerifyApplyPlanInput`) — that's how we ensure the operator
// applies exactly what they reviewed at dry-run time.
//
// The apply-plan verbatim contract from plan.go is enforced here
// by SHAPE: Apply receives `plan` (loaded) + `o.Sets` / `o.NodeNICs`
// (verified to match the plan's inputs via the hash). The engine
// never calls `discoverFleetState` or `InheritFromSiblings` on this
// path — fleet-state changes between dry-run and apply do not
// influence what gets written.
func runInitApplyPlan(ctx context.Context, out io.Writer, o *clusterinit.InitOptions, rep clusterinit.StepReporter, reprobe bool, decided clusterIdentity) error {
	fmt.Fprintln(out, "=== kube-dc bootstrap init — APPLY-PLAN ===")
	fmt.Fprintf(out, "Plan source: %s\n", o.ApplyPlan)

	// The saved plan records the reviewed ref. When a previous attempt
	// already extracted the starter, replay uses that ref without a
	// registry call. Otherwise the current tag is resolved again and
	// VerifyApplyPlanInput detects any changed digest.
	plan, err := clusterinit.LoadPlan(o.ApplyPlan)
	if err != nil {
		return fmt.Errorf("load plan: %w", err)
	}
	if plan.ManagedServicesMode == "on" && o.ServicesDatabaseClass != "" && !o.ServicesClassExpansionVerified {
		return fmt.Errorf("apply plan: explicit managed-services StorageClass must still allow volume expansion on the verified target cluster")
	}
	o.StarterRef = starterRefForReplay(out, o, plan.StarterRef)
	if err := requireGreenfieldStarterDigest(o); err != nil {
		return err
	}
	if err := clusterinit.VerifyApplyPlanInput(plan, o); err != nil {
		return fmt.Errorf("verify plan inputs: %w", err)
	}

	fmt.Fprintf(out, "Loaded plan for cluster %q (planHash=%s, %d scripts).\n",
		plan.ClusterName, plan.PlanHash, len(plan.ScriptsToRun))
	fmt.Fprintln(out, "Inputs verified — applying plan verbatim.")
	return runApplyEngine(ctx, out, o, plan, rep, reprobe, decided)
}

// runInitDefaultApply is the no-flags-apply path: BuildPlan from
// current inputs in this session, then call Apply. No drift check
// is needed because the plan and the engine's `Sets`/`NodeNICs`
// come from the same InitOptions instance — they're coherent by
// construction.
func runInitDefaultApply(ctx context.Context, out io.Writer, o *clusterinit.InitOptions, rep clusterinit.StepReporter, reprobe bool, decided clusterIdentity) error {
	fmt.Fprintln(out, "=== kube-dc bootstrap init — APPLY ===")
	fleet := discoverFleetState(o)
	// Freeze the starter ref into the plan (review P1 2026-07-20): an
	// empty override must hash as the CONCRETE version this binary
	// resolves, or a plan reviewed under v0.5.1 could be applied by
	// v0.5.2 and silently pull the newer starter.
	o.StarterRef = starterRefForPlan(out, o)
	if err := requireGreenfieldStarterDigest(o); err != nil {
		return err
	}
	if err := checkStarterChange(out, o); err != nil {
		return err
	}
	plan, err := clusterinit.BuildPlan(o, fleet)
	if err != nil {
		return fmt.Errorf("build plan: %w", err)
	}
	fmt.Fprintf(out, "Built plan for cluster %q (planHash=%s, %d scripts).\n",
		plan.ClusterName, plan.PlanHash, len(plan.ScriptsToRun))
	return runApplyEngine(ctx, out, o, plan, rep, reprobe, decided)
}

// layeredAdoptEnv presents the effective cluster-config.env to the
// adopt gate: `--set KEY=VALUE` overrides win, then the on-disk file.
// Satisfies adopt.EnvReader.
type layeredAdoptEnv struct {
	overlay map[string]string
	base    adopt.EnvReader // *config.Env, or nil when not scaffolded yet
}

func (l layeredAdoptEnv) GetOr(key, fallback string) string {
	if v, ok := l.overlay[key]; ok {
		return v
	}
	if l.base != nil {
		return l.base.GetOr(key, fallback)
	}
	return fallback
}

// effectiveAdoptEnv builds the env the adopt gate compares against the
// live cluster: the cluster's on-disk cluster-config.env (if it exists)
// with the operator's `--set` overrides layered on top — i.e. exactly
// what the apply will write. The bool return is whether a fleet overlay
// (clusters/<name>/cluster-config.env) exists; false routes the gate to
// the "scaffold first — adopt needs an existing overlay" boundary
// message instead of the circular "run adopt --pin-versions" (which
// would itself have nowhere to write).
func effectiveAdoptEnv(o *clusterinit.InitOptions, out io.Writer) (adopt.EnvReader, bool) {
	le := layeredAdoptEnv{overlay: o.Sets}
	env, _, err := loadClusterEnv(o.Repo, o.Name)
	switch {
	case err == nil:
		le.base = env
		return le, true
	case errors.Is(err, errClusterNotInFleet):
		// No overlay yet — the boundary case. The gate emits the
		// scaffold-first guidance; here just note the state.
		fmt.Fprintf(out, "[adopt] no fleet overlay for %q yet — treating all component versions as unpinned.\n", o.Name)
		return le, false
	default:
		// A different failure (repo unreadable, env parse error). Still
		// treat as unpinned but surface the underlying error.
		fmt.Fprintf(out, "[adopt] could not read cluster-config.env for %q (%v) — treating all component versions as unpinned.\n", o.Name, err)
		return le, false
	}
}

// runInitAdoptWizardStep runs the live adopt drift-preview during the
// interactive wizard (Mode==adopt) and — when there's writable drift —
// offers to write the version pins inline (the same commit/push
// transaction as `adopt --pin-versions --yes`) so Flux adopts each
// component in place. Declining is safe: the CheckAdoptPinned gate still
// runs during Apply and fails closed unless --allow-unpinned-adopt.
//
// Interactive (huh.Confirm) + a fleet mutation on "yes" — this glue is
// exercised via manual TTY validation; the pieces it composes are
// unit-tested (initform.BuildAdoptPreview, adopt.PinVersions,
// applyConfigSet's git transaction).
func runInitAdoptWizardStep(cmd *cobra.Command, out io.Writer, o *clusterinit.InitOptions) error {
	session, err := bootstrap.NewSession(bootstrap.Options{FleetRepoPath: o.Repo})
	if session != nil {
		defer session.Close()
	}
	if err != nil || session.K8s == nil {
		fmt.Fprintln(out, "[adopt] live preview skipped (no cluster client) — the adopt gate still runs during apply.")
		return nil
	}

	// On-disk overlay (tolerate not-found → the no-overlay boundary).
	env, repoRoot, lerr := loadClusterEnv(o.Repo, o.Name)
	overlayExists := lerr == nil
	envReader := layeredAdoptEnv{overlay: o.Sets}
	if overlayExists {
		envReader.base = env
	}

	res, err := adopt.PinVersions(cmd.Context(), session.K8s, envReader, adopt.PinOptions{})
	if err != nil {
		return fmt.Errorf("adopt preview: %w", err)
	}
	pv := initform.BuildAdoptPreview(o.Name, res, overlayExists)
	fmt.Fprintln(out, pv.Render())

	// Only offer to write when there's actionable, writable drift (overlay
	// exists + pending pins). No-overlay / undetected-only / already-safe
	// all short-circuit — the gate (or the preview text) covers them.
	if !pv.NeedsPinning() {
		return nil
	}

	writeNow := false
	if err := huh.NewConfirm().
		Title("Write these version pins now?").
		Description("commits + pushes clusters/" + o.Name + "/cluster-config.env so Flux adopts each component in place (no upgrade/restart)").
		Affirmative("Write pins").Negative("No — pin later / bypass").
		Value(&writeNow).Run(); err != nil {
		return fmt.Errorf("init wizard adopt: %w", err)
	}
	if !writeNow {
		fmt.Fprintln(out, "[adopt] pins not written — the adopt gate will fail closed at apply unless you pin first or pass --allow-unpinned-adopt.")
		return nil
	}

	kvs := make([]fleetconfig.KV, 0, len(res.Pins))
	for _, p := range res.Pins {
		kvs = append(kvs, fleetconfig.KV{Key: p.VersionKey, Value: p.Live})
	}
	changes, err := fleetconfig.Plan(env, kvs, true)
	if err != nil {
		return fmt.Errorf("init wizard adopt: %w", err)
	}
	token := ""
	if !o.NoPush {
		token = resolveGitHubToken(o, out)
	}
	return applyConfigSet(cmd, out, repoRoot, env, changes, o.Name, o.NoPush, token, string(o.Provider), o.ProviderHost)
}

// runApplyEngine is the shared tail that both apply paths converge
// on. Builds a `bootstrap.Session` for the adapters, resolves the
// GitHub token if --github-token wasn't passed, then calls
// `clusterinit.Apply`.
func runApplyEngine(ctx context.Context, out io.Writer, o *clusterinit.InitOptions, plan *clusterinit.Plan, rep clusterinit.StepReporter, reprobe bool, decided clusterIdentity) error {
	if rep == nil {
		rep = clusterinit.NopReporter{}
	}
	// Announce the full ordered milestone set once, before any step,
	// so a StepReporter (the install TUI) can render the whole
	// checklist up front. The finalize steps run only when there's a
	// pushed, reconciling cluster to finalize against.
	sshEnabled := o.SSHHost != "" && !o.NoSSH
	rawOSDs := o.ObjectStorage().RawOSDDevices()
	if err := validateRawOSDApplyInputs(o, sshEnabled); err != nil {
		return err
	}
	gpu := o.GPU()
	// Run the starter step for EVERY greenfield mode — EnsureStarter
	// itself decides pull vs skip vs REPAIR (shape present with broken
	// git state). Gating on shape-absence here made the repair path
	// unreachable from the real CLI (review P1 2026-07-20): a retry
	// after a died-at-commit run would skip the step and fail later.
	starterNeeded := plan.FleetMode != clusterinit.FleetExistingFleet
	if err := clusterinit.ValidateStarterCLI(o.Repo, version); err != nil {
		return err
	}
	rep.Plan(clusterinit.InstallSteps(clusterinit.PlannedInstallStepInputs(o, plan.FleetMode, plan.ManagedServicesMode == "on")))

	// GitLab fail-closed guard retired — the coordinated
	// `kube-dc-fleet` PR made `flux-install.sh` provider-aware.
	// Provider info now flows through `ApplyOptions` (see
	// `runFluxInstall`).

	// FETCH BEFORE SESSION. The session builds a Kubernetes client, which needs
	// a kubeconfig to LOAD (not to reach) — so on a genuinely fresh bastion,
	// where the operator has SSH to a control-plane node and nothing else, init
	// used to die here with "build session" while the kubeconfig auto-fetch it
	// advertises ran hundreds of lines later, in the post-apply finalizer. The
	// documented Phase-2-to-Phase-3 handoff was therefore impossible to follow
	// as written.
	//
	// This runs only when there is no usable kubeconfig AND the operator gave us
	// --ssh-host. It is best-effort: a failure here falls through to the session
	// error below, which is the same outcome as before, plus an explanation.
	if o.SSHHost != "" && !o.NoSSH {
		server, targets := clusterinit.KubeconfigTargetsNamedCluster(o.Name, o.Domain, o.NodeExternalIP, controlPlaneAddrs(o))
		switch {
		case targets:
			fmt.Fprintf(out, "[apply] using the current kubeconfig context (%s)\n", server)
		case server == "":
			fmt.Fprintf(out, "[apply] no usable kubeconfig found — fetching it from %s over SSH first\n", o.SSHHost)
			if ferr := autoFetchKubeconfig(ctx, out, o); ferr != nil {
				fmt.Fprintf(out, "[apply] WARNING: pre-session kubeconfig fetch failed (%v)\n", ferr)
			}
		default:
			// A kubeconfig exists but points SOMEWHERE ELSE. Continuing would
			// bootstrap Flux against that cluster — the worst possible outcome
			// of this command — so fetch the right one instead of inheriting a
			// stranger's current context.
			fmt.Fprintf(out, "[apply] the current kubeconfig context points at %s, which is not %s — "+
				"fetching this cluster's kubeconfig from %s over SSH instead\n", server, o.Domain, o.SSHHost)
			if ferr := autoFetchKubeconfig(ctx, out, o); ferr != nil {
				return fmt.Errorf("apply: the current kubeconfig points at %s, not at %s, and fetching "+
					"the right one from %s failed: %w\n\n"+
					"Refusing to continue: bootstrapping Flux against the wrong cluster is not recoverable "+
					"by re-running. Fix SSH access, or point KUBECONFIG at %s yourself",
					server, o.Domain, o.SSHHost, ferr, o.Domain)
			}
		}
	}

	if o.ServicesHAStorageClass != "" && plan.Mode != clusterinit.ModeInstall {
		if _, targets := clusterinit.KubeconfigTargetsNamedCluster(o.Name, o.Domain, o.NodeExternalIP, controlPlaneAddrs(o)); !targets {
			return fmt.Errorf("apply: HA storage requires a verified target kubeconfig after fetching")
		}
		if err := verifyServicesHAStorage(ctx, o); err != nil {
			return fmt.Errorf("apply: %w", err)
		}
	}

	// Mode re-probe (auto-mode safety net): the pre-session block above has
	// fetched or located this cluster's kubeconfig; before the first
	// mutation, confirm the LIVE cluster still resolves to the mode this run
	// was planned with. Refuses when they differ (an install plan over a
	// now-Flux-managed cluster is the dangerous direction). Skipped only for
	// an operator-pinned --mode.
	if reprobe {
		if err := reprobeModeAfterFetch(ctx, out, plan.Mode, decided); err != nil {
			return err
		}
	}

	if err := checkInitNodePreflight(ctx, out, o, plan, false); err != nil {
		return err
	}

	if os.Getenv("KUBE_DC_MOCK") == "" {
		checks, err := initWorkstationChecks(ctx, o)
		if err != nil {
			return fmt.Errorf("apply: check local tools: %w", err)
		}
		if blocked := manualToolBlockers(checks, !o.NoInstallPrereqs); len(blocked) != 0 {
			return fmt.Errorf("apply: install or upgrade these local tools before continuing: %s", manualToolBlockerSummary(checks, blocked))
		}
	}

	// Starter acquisition and the prerequisite script need no Kubernetes
	// client. Build only their local adapters here; a clean workstation may
	// have no kubeconfig and may not have Flux installed yet.
	var session *bootstrap.Session
	var starterPuller interface {
		PullArtifact(context.Context, string, string) error
	}
	var starterGit ports.GitClient
	var prereqRunner ports.ScriptRunner
	if err := step(rep, clusterinit.StepPrepare, func() error {
		if os.Getenv("KUBE_DC_MOCK") != "" {
			var err error
			session, err = bootstrap.NewSession(bootstrap.Options{FleetRepoPath: o.Repo})
			if err != nil {
				return err
			}
			starterPuller, starterGit, prereqRunner = session.Flux, session.Git, session.Scripts
			return nil
		}
		var err error
		starterPuller = clusterinit.OCIPuller{}
		starterGit, err = bootstrap.NewGitOnly()
		if err != nil {
			return err
		}
		prereqRunner, err = bootstrap.NewScriptOnly(o.Repo)
		return err
	}); err != nil {
		return fmt.Errorf("apply: prepare local adapters: %w", err)
	}
	if session != nil {
		defer session.Close()
	}

	// Fleet-starter acquisition (greenfield new-repo/existing-repo).
	// MUST precede install-prereqs: scripts/install-prerequisites.sh
	// and bootstrap/add-cluster.sh live INSIDE the starter trees, so a
	// customer with an empty --repo has no runnable scripts until this
	// extracts. Skipped entirely when the operator supplied a fleet
	// checkout (the legacy rsync flow keeps working unchanged).
	if starterNeeded {
		if err := step(rep, clusterinit.StepStarter, func() error {
			_, e := clusterinit.EnsureStarter(ctx, clusterinit.EnsureStarterOptions{
				RepoPath:      o.Repo,
				ClientVersion: version,
				Ref:           o.StarterRef, // pinned pre-plan; see runInitDryRun/DefaultApply
				Flux:          starterPuller,
				Git:           starterGit,
				Out:           out,
				// Only existing-repo keeps an operator's content; new-repo
				// still refuses a populated directory.
				OperatorRepository: plan.FleetMode == clusterinit.FleetExistingRepo,
			})
			return e
		}); err != nil {
			return fmt.Errorf("apply: fleet starter: %w", err)
		}
	}
	if !o.NoPush {
		if err := clusterinit.CheckProviderHostSupport(o.Repo, o.Provider, o.ProviderHost); err != nil {
			return err
		}
	}
	// M4-T07 auto-install prereqs. Runs FIRST — before DNS / NFD /
	// create-repo / Apply — so a missing binary surfaces before we
	// commit + push. Gated on `!--no-install-prereqs`. Consent
	// piggybacks on `--yes` (interactive prompt in the middle of a
	// long apply flow would be a UX regression; if tools are
	// missing, the operator either passed --yes (auto-install) or
	// gets a clean error telling them to run `bootstrap
	// install-prereqs` first). No-op contract preserved — 0
	// missing → no ScriptRunner call, cheap.
	if !o.NoInstallPrereqs {
		if err := step(rep, clusterinit.StepInstallPrereqs, func() error {
			var probes []ports.Probe
			if os.Getenv("KUBE_DC_MOCK") == "" {
				var err error
				probes, err = discover.ToolProbesFor(initToolSelection(o))
				if err != nil {
					return err
				}
			}
			_, e := clusterinit.InstallPrereqs(ctx, clusterinit.InstallPrereqsOptions{
				Runner:    prereqRunner,
				Probes:    probes,
				Assume:    o.Yes,
				Out:       out,
				FleetRepo: o.Repo,
			})
			return e
		}); err != nil {
			// Consent-required maps to a helpful message rather than
			// a bare error. Structural failures bubble as-is.
			if errors.Is(err, clusterinit.ErrInstallPrereqsConsentRequired) {
				return fmt.Errorf("apply: %w; re-run with --yes to auto-install OR pre-install via `kube-dc bootstrap install-prereqs`", err)
			}
			return fmt.Errorf("apply: %w", err)
		}
	}
	if os.Getenv("KUBE_DC_MOCK") == "" {
		checks, err := discover.CheckRequiredTools(ctx, initToolSelection(o))
		if err != nil {
			return fmt.Errorf("apply: check required local tools: %w", err)
		}
		var unavailable []string
		for _, check := range checks {
			if check.Result.Status != ports.StatusInstalled && check.Result.Status != ports.StatusManaged {
				unavailable = append(unavailable, fmt.Sprintf("%s (%s)", check.Requirement.Name, check.Result.Detail))
			}
		}
		if len(unavailable) != 0 {
			return fmt.Errorf("apply: required local tools are not ready: %s", strings.Join(unavailable, "; "))
		}
	}
	// Age-key generation uses the starter script and age-keygen, so it must
	// follow prerequisite installation. The starter's .gitignore has already
	// been checked to exclude age.key from commits.
	if err := validateAgeKeyEnrollment(ctx, out, o, true); err != nil {
		return fmt.Errorf("apply: age key: %w", err)
	}

	// Cluster adapters are constructed only after local preparation. They
	// still require a kubeconfig; the existing fetch and target checks above
	// guard the cluster that the subsequent steps will mutate.
	if session == nil {
		var err error
		session, err = bootstrap.NewSession(bootstrap.Options{FleetRepoPath: o.Repo})
		if err != nil {
			if o.SSHHost == "" && !clusterinit.HaveUsableKubeconfig() {
				return fmt.Errorf("apply: build session: %w\n\n"+
					"There is no usable kubeconfig on this machine, and no --ssh-host was given for me to "+
					"fetch one. Either point KUBECONFIG at the cluster from Phase 2, or pull it first:\n"+
					"  kube-dc bootstrap fetch-kubeconfig %s --ssh-host <user@control-plane> --domain %s --set-current",
					err, o.Name, o.Domain)
			}
			return fmt.Errorf("apply: build session: %w", err)
		}
		defer session.Close()
	}

	// M4-T08: DNS verification gate. Runs BEFORE the token
	// resolution / Apply so a failure surfaces as fast as possible,
	// before any disk-mutating step or `gh auth token` subshell.
	// Reads the same DNSClient the doctor probes use. The gate
	// ALWAYS runs; `--allow-dns-not-ready` doesn't skip it — it
	// DOWNGRADES a failed probe to a warning (with the record-set
	// still printed so the operator can wire the records later)
	// and lets Apply proceed. Success (probes report Installed)
	// takes precedence over the flag either way. See
	// clusterinit/dnsgate.go for the wildcard + explicit-FQDN
	// fallback + record-set printer.
	if err := step(rep, clusterinit.StepDNS, func() error {
		return clusterinit.CheckDNSReady(ctx, clusterinit.DNSGateOptions{
			Domain:           o.Domain,
			NodeExternalIP:   o.NodeExternalIP,
			AllowDNSNotReady: o.AllowDNSNotReady,
			DNS:              session.DNS,
			Out:              out,
		})
	}); err != nil {
		return err
	}

	// M6-T05: NFD-derived KubeVirt-eligibility gate. Runs after the
	// DNS gate (both are read-only pre-Apply preflights; DNS first
	// because it also gates non-VM install shapes) and before Apply.
	// Soft-skips on any of: no K8sClient, NFDDetect error, NFD not
	// installed yet (fresh-RKE2 pre-Apply — Apply is what will
	// install it). Blocks only when NFD IS installed and reports 0
	// kubevirt-eligible nodes (a demonstrable hardware/config
	// misconfig). Escape hatch: --allow-no-kubevirt-eligible.
	if err := step(rep, clusterinit.StepKubeVirt, func() error {
		return clusterinit.CheckKubeVirtEligibility(ctx, clusterinit.NFDGateOptions{
			K8s:                     session.K8s,
			AllowNoKubevirtEligible: o.AllowNoKubevirtEligible,
			NoKubeVirt:              o.NoKubeVirt,
			Out:                     out,
		})
	}); err != nil {
		return err
	}

	// Item 5: --mode=adopt safety gate. Consumes the resolved adopt plan
	// (the pinned cluster-config.env) rather than silently re-detecting:
	// re-runs adopt.PinVersions against the live cluster + the effective
	// env and FAILS CLOSED when a pre-existing component would drift
	// (Flux's first reconcile would upgrade/restart it) or is undetected.
	// Read-only; only runs in adopt mode. Escape: --allow-unpinned-adopt.
	if o.Mode == clusterinit.ModeAdopt {
		adoptEnv, overlayExists := effectiveAdoptEnv(o, out)
		// The overlay's selection of the new-install profile. When an existing
		// overlay cannot be read, assume it selects the profile: the gate then
		// refuses only a cluster that already runs one of its components.
		var fresh clusterinit.FreshProfile
		if overlayExists {
			if repoRoot, err := resolveFleetRepo(o.Repo); err == nil {
				if fresh, err = clusterinit.ReadFreshProfile(filepath.Join(repoRoot, "clusters", o.Name)); err != nil {
					fmt.Fprintf(out, "[adopt] could not read the overlay's profile (%v) — treating it as the new-install profile.\n", err)
					fresh = clusterinit.FreshProfile{Core: true, CDI: true}
				}
			} else {
				fresh = clusterinit.FreshProfile{Core: true, CDI: true}
			}
		}
		if err := step(rep, clusterinit.StepAdoptGate, func() error {
			return clusterinit.CheckAdoptPinned(ctx, clusterinit.AdoptGateOptions{
				Inspector:      session.K8s,
				Env:            adoptEnv,
				Allow:          o.AllowUnpinnedAdopt,
				OverlayMissing: !overlayExists,
				FreshProfile:   fresh,
				ClusterName:    o.Name,
				Out:            out,
			})
		}); err != nil {
			return err
		}
	}

	// Findings 17/17b (single-IP NAT): resolve the IP with which
	// external traffic actually ARRIVES at the node. Behind a 1:1
	// NAT (kube-dc FIP, EC2 elastic IP, floating IPs) the public IP
	// is never a local address — NODE_EXTERNAL_IP must be the node's
	// primary IP or the whole 80/443 front door silently RSTs, and
	// the 6443 passthrough listener must be dropped (see natgate.go).
	// Runs AFTER the DNS gate (which correctly probes the PUBLIC IP)
	// and before Apply (which scaffolds the arriving IP). Detection
	// failure fails OPEN with a warning — behavior without --ssh-host
	// is unchanged.
	applyNodeIP := o.NodeExternalIP
	singleIPNAT := false
	// Node LAN prefix for Tenant Networking v2. Empty means "not determined",
	// which writes dual-homing DISABLED rather than guessing — see the probe
	// below and postProcessClusterConfig.
	nodeCIDR := ""
	if v, ok := o.Sets["NODE_CIDR"]; ok && v != "" {
		// An explicit --set NODE_CIDR wins over any probe: it is the only way to
		// get a dual-homed cluster with --no-ssh, where nothing can be detected.
		nodeCIDR = v
	}
	if sshEnabled {
		// Probe never hard-fails (fails open with a warning) — report
		// it as a milestone that always succeeds; the log pane carries
		// the detail (skipped / kept / arriving-IP substituted).
		_ = step(rep, clusterinit.StepNATProbe, func() error {
			// A MetalLB VIP is bound to no node until MetalLB announces it,
			// so "not bound locally" is not NAT there. Treating it as NAT
			// replaced the VIP with one node's address and dropped the
			// 6443 passthrough listener (found in a 2026-10-31 installation rehearsal).
			if layer := o.IngressAddressLayer; layer == clusterinit.AddressLayerMetalLBL2 || layer == clusterinit.AddressLayerMetalLBBGP {
				fmt.Fprintf(out, "[apply] NAT-topology probe skipped: %s is a %s VIP owned by MetalLB\n", o.NodeExternalIP, layer)
				return nil
			}
			sshClient, err := bootstrap.NewSSHOnly()
			if err != nil {
				fmt.Fprintf(out, "[apply] WARNING: NAT-topology probe skipped (ssh adapter: %v)\n", err)
				return nil
			}
			arriving, nat, err := clusterinit.DetectArrivingIP(ctx, clusterinit.ArrivingIPOptions{
				SSH:      sshClient,
				Host:     initSSHHost(o),
				PublicIP: o.NodeExternalIP,
				Out:      out,
			})
			if err != nil {
				fmt.Fprintf(out, "[apply] WARNING: NAT-topology probe failed (%v) — keeping NODE_EXTERNAL_IP=%s\n", err, o.NodeExternalIP)
				return nil
			}
			if nat {
				applyNodeIP = arriving
				singleIPNAT = true
				fmt.Fprintf(out, "[apply] single-IP NAT detected: %s is not bound on the node; NODE_EXTERNAL_IP=%s (arriving IP), 6443 passthrough listener will be dropped\n",
					o.NodeExternalIP, arriving)
			}
			return nil
		})

		// Node LAN prefix. Separate from the NAT probe because the two have
		// opposite failure policies: NAT detection fails OPEN (a wrong answer
		// costs a passthrough listener), while this feeds a routing table where
		// a wrong answer misroutes silently, so it fails CLOSED and simply
		// leaves dual-homing off.
		if nodeCIDR == "" {
			_ = step(rep, clusterinit.StepNATProbe, func() error {
				sshClient, err := bootstrap.NewSSHOnly()
				if err != nil {
					fmt.Fprintf(out, "[apply] WARNING: node-CIDR probe skipped (ssh adapter: %v); Tenant Networking v2 will be DISABLED\n", err)
					return nil
				}
				cidr, err := clusterinit.DetectNodeCIDR(ctx, clusterinit.ArrivingIPOptions{
					SSH:      sshClient,
					Host:     initSSHHost(o),
					PublicIP: o.NodeExternalIP,
					Out:      out,
				})
				if err != nil {
					fmt.Fprintf(out, "[apply] WARNING: could not determine the node network CIDR (%v)\n", err)
					fmt.Fprintf(out, "[apply]          Tenant Networking v2 will be DISABLED for this cluster. Enable it later with:\n")
					fmt.Fprintf(out, "[apply]          kube-dc bootstrap config set %s NODE_CIDR=<cidr> INFRA_ATTACHMENT_ROUTES=<node>,<join>,<pod> INFRA_ATTACHMENT_ENABLED=true\n", o.Name)
					return nil
				}
				nodeCIDR = cidr
				fmt.Fprintf(out, "[apply] node network CIDR: %s (Tenant Networking v2 enabled)\n", cidr)
				return nil
			})
		}

		// Egress-gateway reachability. Fails OPEN (warning) like the NAT probe:
		// a false negative must never block a valid install, but a gateway that
		// is in-CIDR yet silent on ARP means tenant internet egress will
		// black-hole — the #1 "green install, dead egress" cause. Best-effort
		// pre-CNI (see ProbeEgressGateway).
		env, eerr := clusterinit.ResolvedEnvFor(o)
		gw := ""
		if eerr == nil {
			gw = strings.TrimSpace(env["EXT_NET_GATEWAY"])
		}
		if gw == "" {
			// No egress gateway to probe — terminalize the planned milestone so
			// the TUI checklist does not leave it pending forever.
			rep.Skip(clusterinit.StepEgressGW, "no EXT_NET_GATEWAY configured")
		} else {
			_ = step(rep, clusterinit.StepEgressGW, func() error {
				sshClient, serr := bootstrap.NewSSHOnly()
				if serr != nil {
					fmt.Fprintf(out, "[apply] WARNING: egress-gateway probe skipped (ssh adapter: %v)\n", serr)
					return nil
				}
				res, perr := clusterinit.ProbeEgressGateway(ctx, clusterinit.EgressGatewayProbeOptions{
					SSH:       sshClient,
					Host:      initSSHHost(o),
					Gateway:   gw,
					ExtIface:  strings.TrimSpace(env["EXT_NET_INTERFACE"]),
					AnchorIPs: env["EXT_NET_ANCHOR_IPS"],
					Out:       out,
				})
				if perr != nil {
					fmt.Fprintf(out, "[apply] WARNING: egress-gateway probe failed (%v)\n", perr)
					return nil
				}
				switch {
				case !res.Probed && res.Warn:
					// The check couldn't run, but the config itself looks wrong.
					fmt.Fprintf(out, "[apply] WARNING: egress gateway %s: %s\n", gw, res.Note)
				case !res.Probed:
					fmt.Fprintf(out, "[apply] egress gateway %s: not verified (%s)\n", gw, res.Note)
				case !res.Reachable:
					fmt.Fprintf(out, "[apply] WARNING: egress gateway %s did NOT answer ARP on %s.\n", gw, res.Iface)
					fmt.Fprintf(out, "[apply]          Tenant internet egress will BLACK-HOLE until the upstream gateway answers\n")
					fmt.Fprintf(out, "[apply]          ARP for %s on that VLAN (the #1 'green install, dead egress' cause).\n", gw)
					fmt.Fprintf(out, "[apply]          Fix the upstream gateway or correct EXT_NET_GATEWAY before relying on tenant egress.\n")
				default:
					fmt.Fprintf(out, "[apply] egress gateway %s answered ARP on %s — tenant egress next hop reachable\n", gw, res.Iface)
				}
				return nil
			})
		}

		// Recheck explicitly selected raw OSD devices before writing Fleet
		// configuration. Rook cannot consume a missing, occupied, or unknown
		// device. Loop backings are created by Fleet and have no raw disk here.
		if rawDevs := rawOSDs; o.Mode == clusterinit.ModeInstall && len(rawDevs) > 0 {
			if err := step(rep, clusterinit.StepStorageDev, func() error {
				sshClient, serr := bootstrap.NewSSHOnly()
				if serr != nil {
					return fmt.Errorf("OSD device check requires SSH: %w", serr)
				}
				// A resumed install finds its OSDs already consumed by Ceph.
				// Accept that only for the devices the existing overlay names,
				// and only while this cluster runs its Ceph cluster: a rebuilt
				// cluster with a kept overlay must not adopt stale OSDs from an
				// earlier Ceph cluster.
				overlaySelects, cephRunning := false, false
				envPath := filepath.Join(o.Repo, "clusters", o.Name, "cluster-config.env")
				if _, statErr := os.Stat(envPath); statErr == nil {
					if err := clusterinit.RequireUnchangedRawOSDSelection(envPath, o.ObjectStorage()); err != nil {
						return err
					}
					overlaySelects = true
					if session != nil && session.K8s != nil {
						fsid, ferr := session.K8s.GetResourceFieldFirst(ctx, "ceph.rook.io", "v1", "cephclusters", "rook-ceph", "rook-ceph", "status.ceph.fsid")
						cephRunning = ferr == nil && fsid != ""
					}
				}
				for _, nd := range rawDevs {
					node, dev := nd[0], nd[1]
					target, terr := rawOSDTarget(o, node)
					if terr != nil {
						return terr
					}
					res, perr := clusterinit.ProbeStorageDevice(ctx, clusterinit.StorageDeviceProbeOptions{
						SSH:    sshClient,
						Host:   target,
						Node:   node,
						Device: dev,
						Out:    out,
					})
					if perr != nil {
						return fmt.Errorf("OSD device check failed for %s on %s: %w", dev, node, perr)
					}
					if err := clusterinit.RequireEmptyStorageDevice(res, overlaySelects, cephRunning); err != nil {
						return err
					}
					if res.State == clusterinit.StorageDevCeph {
						fmt.Fprintf(out, "[apply] OSD device /dev/%s on %s: OSD of this cluster's running Ceph, selected by the existing overlay — resuming\n", dev, node)
						continue
					}
					fmt.Fprintf(out, "[apply] OSD device /dev/%s on %s: empty block device — ready for rook\n", dev, node)
				}
				return nil
			}); err != nil {
				return fmt.Errorf("apply: %w", err)
			}
		}
	} else if nodeCIDR == "" {
		// --no-ssh has no discovery source at all: no SSH, and no cluster
		// kubeconfig at scaffold time. Say so plainly rather than silently
		// producing a cluster that is not dual-homed.
		fmt.Fprintf(out, "[apply] NOTE: --no-ssh cannot detect the node network CIDR, so Tenant Networking v2 will be DISABLED.\n")
		fmt.Fprintf(out, "[apply]       Pass --set NODE_CIDR=<node-lan-cidr> to enable it at install time.\n")
	}

	// --no-push uses Git.Commit (no push), so a GitHub token would
	// be ignored. Skip the resolution entirely to avoid an
	// unnecessary `gh auth token` subshell + log noise (M4-T12
	// review-pass — P3).
	var token string
	bindProvider := func() error {
		if os.Getenv("KUBE_DC_MOCK") != "" || o.NoPush {
			return nil
		}
		host, err := clusterinit.ResolveRepositoryProviderHost(ctx, o.Provider, o.ProviderHost, o.Repo)
		if err != nil {
			return err
		}
		binder, ok := session.Git.(ports.GitProviderBinder)
		if !ok {
			return fmt.Errorf("Git adapter cannot bind the reviewed provider")
		}
		session.Git, err = binder.ForProvider(ctx, o.Repo, host)
		if err != nil {
			return fmt.Errorf("apply: review Git provider destination: %w", err)
		}
		return nil
	}
	if plan.FleetMode != clusterinit.FleetNewRepo {
		if err := bindProvider(); err != nil {
			return err
		}
	}
	if !o.NoPush {
		token = resolveGitHubToken(o, out)
	}

	// M4-T05: auto-create the remote GitHub repo when the operator
	// opted into new-repo mode. Runs BEFORE Apply so the remote
	// exists by the time the commit+push phase fires. Idempotent
	// (422 "already exists" is success), so re-running after a
	// downstream failure doesn't create a mess. `--no-create-repo`
	// is the escape hatch — operators whose org manages repo
	// creation externally skip this step entirely.
	//
	// Skipped on `--no-push` too: without a push, there's no reason
	// to have created the remote in the first place, and the token
	// isn't resolved on that path.
	if plan.FleetMode == clusterinit.FleetNewRepo && !o.NoCreateRepo && !o.NoPush {
		if err := step(rep, clusterinit.StepCreateRepo, func() error {
			return clusterinit.CreateRemoteRepo(ctx, clusterinit.CreateRepoOptions{
				Provider:     o.Provider,
				ProviderHost: o.ProviderHost,
				Owner:        o.GitHubOwner,
				Name:         o.GitHubRepo,
				Token:        token,
				Out:          out,
			})
		}); err != nil {
			return err
		}
	}

	// E2E finding 5 + review P1 (2026-07-04): ensure `origin` points at
	// the canonical remote for EVERY new-repo apply — including
	// --no-create-repo (org pre-created the repo), which previously
	// skipped this entirely and died in commit-push with "remote not
	// found". A pre-existing origin pointing elsewhere (fleet-starter
	// template remote) is corrected with set-url, never silently kept:
	// pushing the bootstrap commit to the wrong remote is worse than
	// failing.
	if plan.FleetMode == clusterinit.FleetNewRepo && !o.NoPush {
		if err := step(rep, clusterinit.StepRemote, func() error {
			return ensureOriginRemoteAtHost(ctx, out, o.Repo, o.Provider, o.ProviderHost, o.GitHubOwner, o.GitHubRepo)
		}); err != nil {
			return err
		}
	}
	if err := bindProvider(); err != nil {
		return err
	}

	// Re-load the byo-wildcard material from the operator's paths. The RunE
	// preflight already validated + reported it; loading again here keeps the
	// material out of every intermediate signature (it must never ride a plan
	// or a config struct) at the cost of two cheap file reads. Any change to
	// the files between preflight and apply is re-validated, not trusted —
	// and the PLAN pins the certificate identity, so the material that ships
	// must be byte-for-byte the certificate the operator reviewed.
	wildcardTLS, err := loadWildcardTLSFromOptions(o)
	if err != nil {
		return err
	}
	switch {
	case wildcardTLS != nil && plan.TLSMode != clusterinit.TLSModeBYOWildcard:
		return fmt.Errorf("init: --tls-mode=byo-wildcard supplied but the plan under review was generated without it — re-run the plan")
	case wildcardTLS == nil && plan.TLSMode == clusterinit.TLSModeBYOWildcard:
		return fmt.Errorf("init: the reviewed plan requires byo-wildcard TLS but no --tls-cert/--tls-key material was supplied")
	case wildcardTLS != nil && plan.TLSCertFingerprint != wildcardTLS.Fingerprint:
		return fmt.Errorf(
			"init: the certificate at --tls-cert is NOT the one the reviewed plan approved (plan sha256=%.16s, supplied sha256=%.16s) — re-run the plan against the current material",
			plan.TLSCertFingerprint, wildcardTLS.Fingerprint)
	}

	dns01, err := loadDNS01FromOptions(o)
	if err != nil {
		return err
	}
	switch {
	case dns01 != nil && plan.TLSMode != clusterinit.TLSModeACMEDNS01Route53:
		return fmt.Errorf("init: --tls-mode=acme-dns01-route53 supplied but the plan under review was generated without it — re-run the plan")
	case dns01 == nil && plan.TLSMode == clusterinit.TLSModeACMEDNS01Route53:
		return fmt.Errorf("init: the reviewed plan requires acme-dns01-route53 but no solver credentials were supplied")
	case dns01 != nil && plan.DNS01SecretKeyFingerprint != dns01.Fingerprint:
		return fmt.Errorf(
			"init: the secret access key supplied is NOT the one the reviewed plan approved (plan sha256=%.16s, supplied sha256=%.16s) — re-run the plan against the current material",
			plan.DNS01SecretKeyFingerprint, dns01.Fingerprint)
	}

	cf, err := loadDNS01CloudflareFromOptions(o)
	if err != nil {
		return err
	}
	switch {
	case cf != nil && plan.DNS01CloudflareTokenFingerprint == "":
		return fmt.Errorf("init: Cloudflare DNS-01 flags supplied but the plan under review was generated without them — re-run the plan")
	case cf == nil && plan.DNS01CloudflareTokenFingerprint != "":
		return fmt.Errorf("init: the reviewed plan requires Cloudflare DNS-01 but no --dns01-cloudflare-* flags/token were supplied")
	case cf != nil && plan.DNS01CloudflareTokenFingerprint != cf.Fingerprint:
		return fmt.Errorf(
			"init: the Cloudflare API token supplied is NOT the one the reviewed plan approved (plan sha256=%.16s, supplied sha256=%.16s) — re-run the plan against the current material",
			plan.DNS01CloudflareTokenFingerprint, cf.Fingerprint)
	}

	trustedCA, err := loadTrustedCAFromOptions(o)
	if err != nil {
		return err
	}
	switch {
	case trustedCA != nil && plan.TrustedCAFingerprint == "":
		return fmt.Errorf("init: --trusted-ca-bundle supplied but the reviewed plan omitted private-CA trust — re-run the plan")
	case trustedCA == nil && plan.TrustedCAFingerprint != "":
		return fmt.Errorf("init: the reviewed plan requires --trusted-ca-bundle material")
	case trustedCA != nil && plan.TrustedCAFingerprint != trustedCA.Fingerprint:
		return fmt.Errorf("init: the CA bundle is NOT the one the reviewed plan approved (plan sha256=%.16s, supplied sha256=%.16s) — re-run the plan", plan.TrustedCAFingerprint, trustedCA.Fingerprint)
	}

	if err := clusterinit.Apply(ctx, clusterinit.ApplyOptions{
		Plan:             plan,
		FleetRepo:        o.Repo,
		NodeExternalIP:   applyNodeIP,
		PublicEndpointIP: o.NodeExternalIP,
		NodeCIDR:         nodeCIDR,
		SingleIPNAT:      singleIPNAT,
		// The EXPLICIT flag — see ApplyOptions.RequestedIngressLayer.
		RequestedIngressLayer: o.IngressAddressLayer,
		// Real control-plane names, or nil when the cluster is unreachable —
		// see controlPlaneNodeNames for why the gateway set is not a substitute.
		ControlPlaneNodes: controlPlaneNodeNames(ctx),
		Sets:              o.Sets,
		NodeNICs:          o.NodeNICs,
		ObjectStorage:     o.ObjectStorage(),
		VMStorage:         o.VMStorage(),
		ImageAccel:        o.ImageAccel(),
		WildcardTLS:       wildcardTLS,
		DNS01Route53:      dns01,
		DNS01Cloudflare:   cf,
		TrustedCA:         trustedCA,
		PAYG:              o.PAYG,
		PAYGManagedFees:   o.PAYGManagedFees,
		GPU:               o.GPU(),
		// Hand the script-side discovery the SAME kubeconfig this process loads —
		// but only when it has been verified to target THIS cluster (the guard a
		// few hundred lines up either confirmed it or fetched the right one).
		// Without this the script fell back to ~/.kube/<name>_config, which the
		// default flow never creates, and every fresh install silently scaffolded
		// Tenant Networking v2 DISABLED (mod, 2026-08-09).
		KubeconfigPath: applyKubeconfigPathIfTargets(o),
		Runner:         session.Scripts,
		Git:            session.Git,
		// Lets Apply label the front-door ingress nodes before the overlay is
		// committed. session.K8s is nil when the cluster is unreachable, and Apply
		// skips the step in that case rather than failing — an unreachable cluster is
		// already reported by the earlier gates.
		K8s:            session.K8s,
		GitHubToken:    token,
		Provider:       o.Provider,
		ProviderHost:   o.ProviderHost,
		GitHubOwner:    o.GitHubOwner,
		GitHubRepo:     o.GitHubRepo,
		NoPush:         o.NoPush,
		Out:            out,
		Reporter:       rep,
		GitHost:        fleetRemoteWebHost(o.Repo),
		SiteComponents: siteComponents(o),
	}); err != nil {
		return err
	}

	// M4-T06 auto-fetch kubeconfig. Runs LAST — after flux-install
	// has succeeded — so the operator's kubeconfig points at a
	// cluster that's actually reconciling. Gated on `--ssh-host !=
	// "" && !--no-ssh` (the presence of --ssh-host is the operator's
	// explicit opt-in to the SSH auto-pull; --no-ssh is the escape
	// hatch for operators managing kubeconfig externally). Uses an
	// SSH-only session so a fresh laptop with no prior kubeconfig
	// works — the whole point of this step is to CREATE that
	// kubeconfig. Failure here is a WARNING not a hard error — the
	// cluster is up + reconciling; the operator can re-run
	// `bootstrap fetch-kubeconfig` manually if the auto-pull
	// couldn't reach the master.
	fetchOK := true
	var fetchErr error
	if sshEnabled {
		// Fetch is best-effort (cluster is already up) — report as a
		// milestone that reflects success/failure but never aborts the
		// run. A failure here downgrades to a warning + re-run hint.
		fetchErr = step(rep, clusterinit.StepFetchKubeconfig, func() error {
			return autoFetchKubeconfig(ctx, out, o)
		})
		if fetchErr != nil {
			fetchOK = false
			fmt.Fprintf(out, "[apply] WARNING: auto-fetch kubeconfig failed: %v\n", fetchErr)
			fmt.Fprintf(out, "[apply]          re-run: kube-dc bootstrap fetch-kubeconfig %s --ssh-host %s --domain %s\n",
				o.Name, o.SSHHost, o.Domain)
		}
	}

	// Finalize phase (full-flow): keep collecting re-run hints when a
	// required milestone defers, then report Action required rather than
	// claiming a complete installation.
	if !o.NoPush {
		var finalization clusterinit.FinalizationResult
		if sshEnabled && !fetchOK {
			recorder := clusterinit.NewFinalizationRecorder(rep, gpu.Platform == clusterinit.GPUPlatformEnabled, gpu.HAMiEnabled, plan.ManagedServicesMode == "on")
			rep = recorder
			reason := fmt.Sprintf("kubeconfig fetch failed: %v", fetchErr)
			rep.Skip(clusterinit.StepBreakGlass, reason)
			rep.Skip(clusterinit.StepReconcile, reason)
			skipGPUInstallSteps(rep, gpu, reason)
			rep.Skip(clusterinit.StepOpenBao, reason)
			rep.Skip(clusterinit.StepKeycloakOIDC, reason)
			// The cutover must be reported here too. An unreported milestone
			// renders as nothing at all, and "nothing at all" is precisely the
			// state that shipped four unusable clusters: the operator sees a
			// successful install and no mention of the one step whose absence
			// makes every Keycloak login fail.
			rep.Skip(clusterinit.StepOIDCCutover, reason)
			if plan.ManagedServicesMode == "on" {
				rep.Skip(clusterinit.StepManagedServices, reason)
			}
			fmt.Fprintln(out, "[post] skipped because the fresh admin kubeconfig was not fetched; refusing to guess from the current context")
			finalizeHint(out, o, "", false)
			finalization = recorder.Result()
		} else {
			// fetchVerified: true exactly when sshEnabled && fetchOK — the ONLY
			// case where fetch-kubeconfig actually renamed a context to o.Name
			// for THIS run. On --no-ssh this branch also runs (finalize is not
			// gated on SSH) with fetchVerified=false, so runPostApply knows not
			// to assert a --kube-context guarantee it cannot back up.
			finalization = runPostApply(ctx, out, o, rep, sshEnabled && fetchOK, plan.ManagedServicesMode == "on")
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := finalization.ActionRequired(); err != nil {
			return err
		}
	} else if plan.ManagedServicesMode == "on" {
		fmt.Fprintf(out, "[post] managed-services catalog remains suspended under --no-push; after pushing and reconciling the overlay, run kube-dc bootstrap services finalize %s --repo %s\n", o.Name, shellQuote(o.Repo))
	}
	return nil
}

// autoFetchKubeconfig is the init-side wiring of the M4-T06
// engine. Kept as a small helper so the main runApplyEngine flow
// stays readable. Uses `bootstrap.NewSSHOnly()` (not the session's
// SSH port) so the SSH adapter is constructed even when the
// session had no kubeconfig at build time — matches the standalone
// `bootstrap fetch-kubeconfig` subcommand's shape.
// applyKubeconfigPathIfTargets returns the default-chain kubeconfig path when
// its CURRENT context targets the cluster being installed, else "". On the
// fresh-bastion path the pre-session auto-fetch merges into that same default
// path and (since the fresh-file fix) sets current-context, so by the time this
// runs the check passes there too. "" only remains for a kubeconfig that points
// at a DIFFERENT cluster and could not be replaced — where handing it to
// discovery would read the wrong cluster's node network, which is worse than
// reading none.
func applyKubeconfigPathIfTargets(o *clusterinit.InitOptions) string {
	if _, targets := clusterinit.KubeconfigTargetsNamedCluster(o.Name, o.Domain, o.NodeExternalIP, controlPlaneAddrs(o)); !targets {
		return ""
	}
	// A multi-file $KUBECONFIG chain is verified as the MERGED view, but the
	// script can only take one path — and the first file may not contain the
	// context the merge resolved (KUBECONFIG=/base:/pilot with the entries in
	// /pilot: verification passes, the script's kubectl fails, discovery
	// silently finds nothing). Refusing the pass-through falls back to the
	// script's own default, which is the pre-existing behaviour, not a
	// regression (2026-08-09 review).
	if env := os.Getenv("KUBECONFIG"); env != "" && len(filepath.SplitList(env)) > 1 {
		return ""
	}
	return clusterinit.DefaultKubeconfigPath()
}

func fetchInitKubeconfig(ctx context.Context, out io.Writer, o *clusterinit.InitOptions) (*clientcmdapi.Config, error) {
	sshClient, err := bootstrap.NewSSHOnly()
	if err != nil {
		return nil, fmt.Errorf("build ssh adapter: %w", err)
	}
	return fetchInitKubeconfigFromSSH(ctx, out, o, sshClient)
}

func fetchInitKubeconfigFromSSH(ctx context.Context, out io.Writer, o *clusterinit.InitOptions, sshClient ports.SSHClient) (*clientcmdapi.Config, error) {
	cfg, err := clusterinit.FetchKubeconfig(ctx, clusterinit.FetchKubeconfigOptions{
		SSH:         sshClient,
		Host:        initSSHHost(o),
		ClusterName: o.Name,
		Domain:      o.Domain,
		// Keep a control-plane address the operator chose (fetch-kubeconfig
		// --server): kube-api.<domain> may be a VIP that serves nothing yet.
		Server: clusterinit.ControlPlaneKubeconfigServer(o.Name, controlPlaneAddrs(o)),
		Out:    out,
	})
	if err != nil {
		return nil, err
	}
	if err := validateFetchedInitKubeconfig(cfg); err != nil {
		return nil, err
	}
	return cfg, nil
}

func autoFetchKubeconfig(ctx context.Context, out io.Writer, o *clusterinit.InitOptions) error {
	cfg, err := fetchInitKubeconfig(ctx, out, o)
	if err != nil {
		return err
	}
	// Merge into the operator's local kubeconfig; setCurrent=true
	// on a fresh install so `kubectl` after `bootstrap init`
	// immediately targets the new cluster. Existing operators
	// re-running init would already have their context set;
	// setCurrent=true refreshes it, matching the "you just
	// installed this cluster" mental model.
	dest := clusterinit.DefaultKubeconfigPath()
	if err := clusterinit.MergeKubeconfig(dest, cfg, true); err != nil {
		return fmt.Errorf("merge kubeconfig into %s: %w", dest, err)
	}
	fmt.Fprintf(out, "[apply] kubeconfig merged into %s (current-context=%s)\n", dest, o.Name)
	return nil
}

// resolveGitHubToken returns the push token for the Fleet remote. The name
// and the --github-token flag predate GitLab support; both carry the token for
// the selected provider. Precedence: the flag, the provider's environment
// variable, then the provider CLI's stored credential for the remote's host.
// Never logged.
func resolveGitHubToken(o *clusterinit.InitOptions, out io.Writer) string {
	return resolveGitHubTokenWithExec(o, out, defaultTokenExec)
}

// tokenExecFn is the test seam over the provider CLI subshell.
// Production wires defaultTokenExec (exec.Command); tests inject a
// fake that returns canned stdout/err without forking.
type tokenExecFn func(binary string, args ...string) (stdout []byte, err error)

// defaultTokenExec runs the provider CLI and captures stdout, discarding
// stderr. `glab auth status` is the exception: it reports on stderr, so its
// combined output is returned for extractGlabToken.
func defaultTokenExec(binary string, args ...string) ([]byte, error) {
	cmd := exec.Command(binary, args...)
	// glab and gh answer from token variables before their per-host stores,
	// for any host. The CLI applies environment tokens itself, per provider
	// and host (resolveProviderToken), so the subprocess sees none of them.
	cmd.Env = withoutTokenEnv(os.Environ())
	if binary == "glab" && len(args) > 1 && args[0] == "auth" && args[1] == "status" {
		return cmd.CombinedOutput()
	}
	cmd.Stderr = io.Discard
	return cmd.Output()
}

// resolveGitHubTokenWithExec is the testable form of resolveGitHubToken.
func resolveGitHubTokenWithExec(o *clusterinit.InitOptions, out io.Writer, execFn tokenExecFn) string {
	provider := o.Provider
	authority, err := clusterinit.ResolveRepositoryProviderHost(context.Background(), provider, o.ProviderHost, o.Repo)
	if err != nil {
		fmt.Fprintln(out, "[apply] Git provider authority is invalid or differs from the checkout")
		return ""
	}
	u, _ := url.Parse("https://" + authority)
	host := u.Hostname()
	if o.GitHubToken != "" {
		fmt.Fprintln(out, "[apply] using --github-token flag value")
		return o.GitHubToken
	}
	if provider == "" && host != "" && host != "github.com" {
		// No provider was named and the remote is not github.com: use only
		// what glab or gh stored for this exact host.
		return resolveStoredHostToken("apply", host, out, execFn)
	}
	if provider == "" {
		provider = clusterinit.ProviderGitHub
	}
	if host == "" {
		host = defaultProviderHost(provider)
	}
	// The remote's host bounds which credential may be sent. GitHub
	// environment tokens are used only for github.com (see
	// resolveProviderToken), and a GitLab credential never goes to github.com.
	if provider == clusterinit.ProviderGitLab && host == "github.com" {
		fmt.Fprintf(out, "[apply] no token resolved: the Fleet remote %s does not match --provider=%s; set --provider or pass --github-token\n", host, provider)
		return ""
	}
	return resolveProviderToken("apply", provider, host, out, execFn)
}

// defaultProviderHost is the hosted service for a provider.
func defaultProviderHost(p clusterinit.Provider) string {
	if p == clusterinit.ProviderGitLab {
		return "gitlab.com"
	}
	return "github.com"
}

// fleetRemoteHost returns the host of the Fleet checkout's origin push URL, or
// "" when it cannot be read. Self-managed GitLab and GitHub Enterprise remotes
// keep their own host, so their tokens are looked up for that host only.
func fleetRemoteHost(repo string) string {
	if repo == "" {
		return ""
	}
	raw, err := exec.Command("git", "-C", repo, "remote", "get-url", "--push", "origin").Output()
	if err != nil {
		return ""
	}
	host, _, ok := remoteIdentity(string(raw))
	if !ok {
		return ""
	}
	return strings.ToLower(host)
}

// fleetRemoteWebHost is fleetRemoteHost with an HTTPS remote's port kept:
// Flux's GitLab bootstrap reaches the API on it. An SSH port is not the API's,
// and credential lookups keep using the bare host glab and gh store tokens under.
func fleetRemoteWebHost(repo string) string {
	host := fleetRemoteHost(repo)
	if host == "" {
		return ""
	}
	raw, err := exec.Command("git", "-C", repo, "remote", "get-url", "--push", "origin").Output()
	if err != nil {
		return host
	}
	u, err := url.Parse(strings.TrimSpace(string(raw)))
	if err == nil && (u.Scheme == "https" || u.Scheme == "http") && u.Port() != "" {
		return host + ":" + u.Port()
	}
	return host
}

// fleetRemoteIsSSH reports whether the Fleet pushes over SSH, where the git
// adapter uses SSH credentials and a token is never sent.
func fleetRemoteIsSSH(repo string) bool {
	raw, err := exec.Command("git", "-C", repo, "remote", "get-url", "--push", "origin").Output()
	if err != nil {
		return false
	}
	u := strings.TrimSpace(string(raw))
	return strings.HasPrefix(u, "ssh://") || (!strings.Contains(u, "://") && strings.Contains(u, ":"))
}

// resolveProviderToken looks a token up for one provider and host. A GitHub
// credential is only ever returned for a GitHub host, and a GitLab credential
// only for the GitLab host it was stored for.
func resolveProviderToken(component string, provider clusterinit.Provider, host string, out io.Writer, execFn tokenExecFn) string {
	if provider == clusterinit.ProviderGitLab {
		// GITLAB_TOKEN names no host; it is for the remote the operator is
		// installing against, which is never github.com (checked by callers).
		if t := strings.TrimSpace(os.Getenv("GITLAB_TOKEN")); t != "" {
			fmt.Fprintf(out, "[%s] using GITLAB_TOKEN from the environment\n", component)
			return t
		}
		if raw, err := execFn("glab", "config", "get", "token", "--host", host); err == nil {
			if t := strings.TrimSpace(string(raw)); t != "" && !strings.ContainsAny(t, " \t\n") {
				fmt.Fprintf(out, "[%s] resolved token via glab for %s\n", component, host)
				return t
			}
		}
		label := "glab auth status --show-token"
		raw, err := execFn("glab", "auth", "status", "--hostname", host, "--show-token")
		if err != nil && len(raw) == 0 {
			fmt.Fprintf(out, "[%s] no token resolved (%s failed for %s; push may fail if remote requires auth)\n", component, label, host)
			return ""
		}
		if t := extractGlabToken(strings.TrimSpace(string(raw))); t != "" {
			fmt.Fprintf(out, "[%s] resolved token via %s for %s\n", component, label, host)
			return t
		}
		fmt.Fprintf(out, "[%s] no token resolved (%s returned empty for %s)\n", component, label, host)
		return ""
	}
	// GITHUB_TOKEN/GH_TOKEN are github.com credentials. For any other GitHub
	// host only gh's stored credential for that host is used.
	for _, name := range []string{"GITHUB_TOKEN", "GH_TOKEN"} {
		if host != "github.com" {
			break
		}
		if t := strings.TrimSpace(os.Getenv(name)); t != "" {
			fmt.Fprintf(out, "[%s] using %s from the environment\n", component, name)
			return t
		}
	}
	args := []string{"auth", "token", "--hostname", host}
	label := "gh auth token"
	if host != "github.com" {
		label += " --hostname " + host
	}
	raw, err := execFn("gh", args...)
	if err != nil {
		fmt.Fprintf(out, "[%s] no token resolved (%s failed; push may fail if remote requires auth)\n", component, label)
		return ""
	}
	t := strings.TrimSpace(string(raw))
	if t == "" {
		fmt.Fprintf(out, "[%s] no token resolved (%s returned empty)\n", component, label)
		return ""
	}
	fmt.Fprintf(out, "[%s] resolved token via %s\n", component, label)
	return t
}

// resolveStoredHostToken returns the credential glab or gh stored for host,
// never an environment token: the provider was inferred, so a variable meant
// for another service must not reach this host.
func resolveStoredHostToken(component, host string, out io.Writer, execFn tokenExecFn) string {
	if raw, err := execFn("glab", "config", "get", "token", "--host", host); err == nil {
		if t := strings.TrimSpace(string(raw)); t != "" && !strings.ContainsAny(t, " \t\n") {
			fmt.Fprintf(out, "[%s] resolved token via glab for %s\n", component, host)
			return t
		}
	}
	if raw, err := execFn("glab", "auth", "status", "--hostname", host, "--show-token"); err == nil || len(raw) > 0 {
		if t := extractGlabToken(strings.TrimSpace(string(raw))); t != "" {
			fmt.Fprintf(out, "[%s] resolved token via glab auth status for %s\n", component, host)
			return t
		}
	}
	if raw, err := execFn("gh", "auth", "token", "--hostname", host); err == nil {
		if t := strings.TrimSpace(string(raw)); t != "" {
			fmt.Fprintf(out, "[%s] resolved token via gh for %s\n", component, host)
			return t
		}
	}
	fmt.Fprintf(out, "[%s] no token resolved: neither glab nor gh has a credential for %s (glab auth login --hostname %s)\n", component, host, host)
	return ""
}

// extractGlabToken isolates the token in `glab auth status --show-token`
// output: a "Token: <value>" line, which newer glab decorates ("✓ Token:").
// A bare single-line body is returned as-is; anything else yields "".
func extractGlabToken(body string) string {
	for _, line := range strings.Split(body, "\n") {
		if i := strings.Index(line, "Token:"); i >= 0 {
			if f := strings.Fields(line[i+len("Token:"):]); len(f) > 0 {
				return f[0]
			}
		}
	}
	if !strings.Contains(body, "\n") && body != "" && !strings.ContainsAny(body, " \t") {
		return body
	}
	return ""
}

// discoverFleetState returns a best-effort snapshot of the fleet repo
// for plan generation. M4-T13 wired the full sibling walk + version
// inheritance + domain-collision check.
//
// **Two-level walk**: `discover.ListClusters` handles the nested
// `clusters/eu/dc1/` shape (CloudSigma's multi-region grouping) so
// prior clusters list correctly without re-rolling the walker.
//
// **Inheritance (M4-T13)**: for each non-self sibling, load
// cluster-config.env + the file's ModTime, hand to
// `clusterinit.InheritFromSiblings` which picks the
// most-recently-modified sibling as the template and merges version
// pins (KUBE_DC_VERSION, *_CHART_VERSION, *_TAG suffixes). The
// resulting Defaults seed `Plan.InheritedDefaults`.
//
// **Domain-collision check**: deferred to the cobra RunE
// (`checkDomainCollision` below) so the error surfaces BEFORE
// BuildPlan rather than as a downstream symptom.
func discoverFleetState(o *clusterinit.InitOptions) clusterinit.FleetState {
	if o.FleetMode != clusterinit.FleetExistingFleet || o.Repo == "" {
		return clusterinit.FleetState{}
	}
	// The repo is at hand: a missing release-pins.env is known to be empty,
	// not unknown.
	pins := clusterinit.ReadReleasePins(o.Repo)
	if pins == nil {
		pins = map[string]string{}
	}
	st := clusterinit.FleetState{ReleasePins: pins}
	clusters, err := discover.ListClusters(o.Repo)
	if err != nil {
		// Don't fail the whole dry-run — surface "no priors" silently
		// and let the operator notice the empty list. The hard
		// "existing-fleet requires --repo" check has already passed
		// at this point (Validate), so a ListClusters failure here is
		// usually a perms / sub-directory shape issue worth seeing
		// rather than dying on.
		return st
	}

	// Build the sibling list (excluding self if the operator's new
	// cluster name accidentally matches a sibling — the engine's
	// scaffold step rejects that loudly; here we just skip).
	siblings := make([]clusterinit.SiblingCluster, 0, len(clusters))
	for _, c := range clusters {
		if c.Name == o.Name {
			continue
		}
		st.PriorClusters = append(st.PriorClusters, c.Name)
		// ModTime of cluster-config.env drives the "most-recently-
		// modified template" pick. Failing the stat is non-fatal —
		// such a sibling falls to the alphabetic tiebreak.
		var modTime time.Time
		if info, ierr := os.Stat(c.EnvPath); ierr == nil {
			modTime = info.ModTime()
		}
		// Convert the parsed Env to the flat map InheritFromSiblings
		// expects. Iterating Keys preserves the operator's intent
		// without coupling clusterinit to config.Env's internals.
		envMap := make(map[string]string, len(c.Env.Keys()))
		for _, k := range c.Env.Keys() {
			envMap[k], _ = c.Env.Get(k)
		}
		siblings = append(siblings, clusterinit.SiblingCluster{
			Name:    c.Name,
			Domain:  c.Domain,
			Env:     envMap,
			ModTime: modTime,
		})
	}

	st.Siblings = siblings
	inheritance := clusterinit.InheritFromSiblings(siblings)
	st.InheritedDefaults = inheritance.Defaults
	st.InheritanceTemplate = inheritance.TemplateName

	// SOPS recipient count for the plan's "sops encrypt" step note.
	// Best-effort: a missing/unreadable/recipient-less .sops.yaml
	// leaves SOPSRecipients at 0, which `sopsRecipientsNote` renders
	// as the safe "single recipient (operator's local age key)"
	// default. When the fleet DOES carry the canonical multi-recipient
	// `age: 'k1,k2,k3'` block, the plan now reports the real count so
	// the operator sees the secret will be readable by every enrolled
	// keyholder — not just themselves. (E2E shakedown 2026-07-04: this
	// was silently 0 because discoverFleetState never read .sops.yaml.)
	if body, rerr := os.ReadFile(filepath.Join(o.Repo, ".sops.yaml")); rerr == nil {
		st.SOPSRecipients = len(clusterinit.ParseSOPSConfigRecipients(body))
	}
	return st
}

// bareInitInvocation reports whether `init` was launched with no
// init-local flags at all — the ONLY shape that enters the T6 wizard
// (reviewer P2: gating on "missing --name" let partial invocations
// like `init --provider=gitlab --fleet-mode=new-repo` enter the form,
// which then OVERWROTE the flags the operator had already passed —
// the wizard preseeds from defaults, not from every InitOptions
// field). Partial invocations fall through to flag validation, whose
// errors name exactly what's missing.
//
// The parent's persistent `--repo` is deliberately exempt: it's
// fleet-repo CONTEXT (same role as the KUBE_DC_FLEET env var, which
// can't be detected as a flag anyway) and the wizard preseeds it.
func bareInitInvocation(cmd *cobra.Command) bool {
	bare := true
	cmd.Flags().Visit(func(f *pflag.Flag) {
		switch f.Name {
		case "repo", "config", "save-config", "gpu-kubeconfig":
			// Context/prefill flags, not content — the wizard preseeds from
			// them (repo = fleet context; config = prefill source; save-config
			// = where to persist; gpu-kubeconfig = the target cluster an
			// enabled GPU platform is checked against, a local path with no
			// panel row). `init --config x.env` opens the panel
			// PRE-FILLED; mixing in a content flag (--name, …) still routes to
			// the flag path per the reviewer-P2 rule below.
		default:
			bare = false
		}
	})
	return bare
}

// applyInitPrefill seeds o from --config (a cluster-config.env-format
// file) and KUBE_DC_INIT_* environment variables before the wizard /
// validation. A single merged ImportMap (env-over-file) keeps precedence
// consistent across scalars + overlay; explicit flags still win via
// cmd.Flags().Changed. Logs a one-line summary + any ignored (non-input)
// keys so a clone-from-sibling is honest about what it dropped.
func applyInitPrefill(cmd *cobra.Command, o *clusterinit.InitOptions, configPath string) error {
	merged := map[string]string{}
	if configPath != "" {
		env, err := config.LoadEnv(configPath)
		if err != nil {
			return fmt.Errorf("init --config: %w", err)
		}
		for k, v := range env.AsMap() {
			merged[k] = v
		}
	}
	for k, v := range initEnvPrefill() { // KUBE_DC_INIT_* env wins over the file
		merged[k] = v
	}
	if len(merged) == 0 {
		return nil
	}
	if err := clusterinit.ValidateInputSpec(merged); err != nil {
		return fmt.Errorf("init --config: %w", err)
	}
	ignored := clusterinit.ImportMap(o, merged, cmd.Flags().Changed)
	out := cmd.OutOrStdout()
	if configPath != "" {
		fmt.Fprintf(out, "[prefill] loaded %d input key(s) from %s\n", len(merged)-len(ignored), configPath)
	}
	if len(ignored) > 0 {
		fmt.Fprintf(out, "[prefill] ignored %d non-input key(s) (versions/derived/feature): %s\n",
			len(ignored), strings.Join(ignored, ", "))
	}
	// Legacy-key translations change what gets BUILT, so they are never silent.
	for _, note := range o.PrefillNotes {
		fmt.Fprintf(out, "[prefill] %s\n", note)
	}
	return nil
}

// initEnvPrefill collects KUBE_DC_INIT_*-prefixed env vars into the prefill
// vocabulary: orchestration keys keep the prefix (KUBE_DC_INIT_MODE); a
// prefixed native config key strips it (KUBE_DC_INIT_CLUSTER_NAME →
// CLUSTER_NAME). Confining env to one prefix stops a stray CLUSTER_NAME in
// the shell from hijacking init.
func initEnvPrefill() map[string]string {
	out := map[string]string{}
	for _, e := range os.Environ() {
		if !strings.HasPrefix(e, clusterinit.InitPrefix) {
			continue
		}
		eq := strings.IndexByte(e, '=')
		if eq < 0 {
			continue
		}
		name, val := e[:eq], e[eq+1:]
		// A recognized orchestration key KEEPS its prefix so ImportMap finds it
		// (single shared registry — see clusterinit.IsOrchestrationKey). This is
		// the whole set, so a correctly-prefixed KUBE_DC_INIT_VM_STORAGE_MODE /
		// _GPU_PLATFORM / _NODE_EGRESS_ENABLED etc. no longer gets stripped to a
		// bare name that the scanner ignores and silently drops. Orchestration
		// keys are a fixed, known set — never secret VALUES — so they bypass the
		// secret guard below (KUBE_DC_INIT_VGPU_SECRET_READY is a boolean flag,
		// not a secret, and was being dropped by the "SECRET" substring match).
		if clusterinit.IsOrchestrationKey(name) {
			out[name] = val
			continue
		}
		// Not an orchestration key → a native config key passed via the env
		// namespace (KUBE_DC_INIT_CLUSTER_NAME → CLUSTER_NAME). Guard against an
		// operator pasting a secret here: an imported key ends up in Sets and
		// then IN CLEARTEXT in cluster-config.env / --save-config output (codex
		// 2026-08-06, P0). Dedicated secret channels live outside this namespace.
		// A key that holds a Secret's name is a setting (clusterinit.IsSecretNameKey).
		native := strings.TrimPrefix(name, clusterinit.InitPrefix)
		if !clusterinit.IsSecretNameKey(native) && (strings.Contains(name, "SECRET") || strings.Contains(name, "TOKEN") || strings.Contains(name, "PASSWORD")) {
			continue
		}
		out[native] = val
	}
	return out
}

// siblingObjectStorageModeHint returns a one-line hint naming the
// template sibling's object-storage mode, or "" when it can't be
// determined (greenfield, no repo, no template, no overlay, unreadable
// file — all silent: the hint is best-effort sugar on the typed
// ErrObjectStorageModeRequired, never a second failure mode).
//
// Design call (2026-07-04): existing-fleet runs never INHERIT the
// mode — an explicit operator decision is forced — but the error
// should say what the fleet already runs, e.g.
// "template sibling eu/dc1 uses rook-ceph-pvc".
func siblingObjectStorageModeHint(o *clusterinit.InitOptions) string {
	if o.FleetMode != clusterinit.FleetExistingFleet || o.Repo == "" {
		return ""
	}
	fleet := discoverFleetState(o)
	if fleet.InheritanceTemplate == "" {
		return ""
	}
	body, err := os.ReadFile(filepath.Join(o.Repo, "clusters", fleet.InheritanceTemplate, "object-storage", "kustomization.yaml"))
	if err != nil {
		return ""
	}
	m := objectStorageModeRefRegex.FindSubmatch(body)
	if m == nil {
		return ""
	}
	return fmt.Sprintf("template sibling %s uses %s", fleet.InheritanceTemplate, string(m[1]))
}

// objectStorageModeRefRegex extracts the mode name from an overlay's
// resource line, e.g. `- ../../../infrastructure/object-storage/modes/rook-ceph-pvc`.
var objectStorageModeRefRegex = regexp.MustCompile(`object-storage/modes/([a-z0-9-]+)`)

// checkDomainCollision runs the M4-T13 domain-collision check
// before BuildPlan. Returns the typed ErrDomainCollision wrapped
// with the sibling list so the cobra layer can surface a clean
// error. No-op for non-existing-fleet modes.
func checkDomainCollision(o *clusterinit.InitOptions) error {
	if o.FleetMode != clusterinit.FleetExistingFleet || o.Repo == "" {
		return nil
	}
	clusters, err := discover.ListClusters(o.Repo)
	if err != nil {
		return nil // ListClusters failures already surface in discoverFleetState
	}
	siblings := make([]clusterinit.SiblingCluster, 0, len(clusters))
	for _, c := range clusters {
		if c.Name == o.Name {
			continue
		}
		siblings = append(siblings, clusterinit.SiblingCluster{
			Name:   c.Name,
			Domain: c.Domain,
		})
	}
	return clusterinit.CheckDomainCollision(o.Domain, siblings)
}

// writeOptionsSummary prints a stable, redaction-safe view of the
// resolved InitOptions. GitHubToken is always shown as `<set>` or
// `<unset>` — never the value — so this output is safe to commit to
// CI logs.
func writeOptionsSummary(out io.Writer, o *clusterinit.InitOptions) {
	tok := "<unset>"
	if o.GitHubToken != "" {
		tok = "<set>"
	}
	pull := "<unset>"
	if o.BundlePullSecret != "" {
		pull = o.BundlePullSecret
	}
	sharesOut := "<unset>"
	if o.OpenBaoSharesOut != "" {
		sharesOut = o.OpenBaoSharesOut
	}
	fmt.Fprintf(out, "Cluster:      %s (preset=%s mode=%s)\n", o.Name, o.Preset, o.Mode)
	fmt.Fprintf(out, "Domain:       %s\n", o.Domain)
	fmt.Fprintf(out, "Node IP:      %s\n", o.NodeExternalIP)
	fmt.Fprintf(out, "Email:        %s\n", o.Email)
	fmt.Fprintf(out, "Fleet:        mode=%s repo=%s\n", o.FleetMode, o.Repo)
	if o.FleetMode == clusterinit.FleetNewRepo {
		provider := string(o.Provider)
		if provider == "" {
			provider = "github (default)"
		}
		fmt.Fprintf(out, "Remote:       provider=%s owner=%s repo=%s token=%s\n",
			provider, o.GitHubOwner, o.GitHubRepo, tok)
	}
	fmt.Fprintf(out, "Object store: mode=%s osd-node=%s osd-size=%dGB\n", o.RookMode, o.RookOSDNode, o.RookOSDSizeGB)
	vmGoldens := "default"
	if len(o.VMGoldens) > 0 {
		vmGoldens = strings.Join(o.VMGoldens, ",")
	}
	fmt.Fprintf(out, "VM root disk: mode=%s goldens=%s\n", o.VMStorageMode, vmGoldens)
	if len(o.Addons) > 0 {
		fmt.Fprintf(out, "Addons:       %v\n", o.Addons)
	}
	if len(o.Sets) > 0 {
		fmt.Fprintln(out, "Overrides:")
		// Sort keys so the summary output is deterministic for
		// snapshot tests + log-diffing (M4-T01+T02 review-pass — P3).
		keys := make([]string, 0, len(o.Sets))
		for k := range o.Sets {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			fmt.Fprintf(out, "  %s=%s\n", k, o.Sets[k])
		}
	}
	if len(o.NodeNICs) > 0 {
		fmt.Fprintln(out, "Node NICs:")
		keys := make([]string, 0, len(o.NodeNICs))
		for k := range o.NodeNICs {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			fmt.Fprintf(out, "  %s=%s\n", k, o.NodeNICs[k])
		}
	}
	fmt.Fprintln(out, "Gates:")
	fmt.Fprintf(out, "  allow-dns-not-ready=%t  allow-no-kubevirt-eligible=%t  no-ssh=%t  no-oidc-cutover=%t  no-install-prereqs=%t  no-create-repo=%t  no-push=%t  no-tty=%t  yes=%t\n",
		o.AllowDNSNotReady, o.AllowNoKubevirtEligible, o.NoSSH, o.NoOIDCCutover, o.NoInstallPrereqs, o.NoCreateRepo, o.NoPush, o.NoTTY, o.Yes)
	fmt.Fprintf(out, "Files:        mirror-registry=%s  bundle-pull-secret=%s  openbao-shares-out=%s\n",
		emptyAsNone(o.MirrorRegistry), pull, sharesOut)
}

func emptyAsNone(s string) string {
	if s == "" {
		return "<unset>"
	}
	return s
}

// joinPresets / joinModes / joinFleetModes / joinRookModes are
// thin wrappers so the cobra layer doesn't import strings just to
// pretty-print a slice. They mirror the in-package helpers in
// clusterinit/options.go but operate on the public types.
func joinPresets(p []clusterinit.Preset) string { return joinStringers(p) }
func joinModes(m []clusterinit.Mode) string     { return joinStringers(m) }
func joinFleetModes(f []clusterinit.FleetMode) string {
	return joinStringers(f)
}
func joinRookModes(r []clusterinit.RookMode) string { return joinStringers(r) }

// joinStringers takes any string-aliased slice and pipe-joins it.
// Generics keep the four wrappers above to one-line each without
// reflection.
func joinStringers[T ~string](in []T) string {
	out := ""
	for i, v := range in {
		if i > 0 {
			out += "|"
		}
		out += string(v)
	}
	return out
}

// assertRequiredFlagsRegistered is a defensive build-time check that
// every flag in the §4.1.3 contract is registered. If a future commit
// forgets to wire one in (or renames it), the panic at registration
// surfaces it in tests immediately instead of producing a silent
// validation gap.
func assertRequiredFlagsRegistered(fs *pflag.FlagSet) error {
	required := []string{
		"preset", "mode", "name", "domain", "node-external-ip", "email",
		"fleet-mode", "provider", "provider-host", "github-owner", "github-repo", "github-token",
		"set", "node-nic", "node-ssh-host", "node-ssh-host-key", "primary-node",
		"object-storage-mode", "rook-mode", // rook-mode = deprecated alias, one release
		"rook-osd-node", "rook-osd-size-gb", "rook-osd-device",
		"ceph-node", "ceph-storage-class", "ceph-osd-count", "ceph-osd-volume-size-gb",
		"s3-hostname", "no-s3-exposure", "payg", "payg-managed-fees", "installation-kind", "managed-services",
		"services-database-class", "services-storage-budget", "services-ha-storage-class", "services-ha-storage-budget", "services-egress-probe",
		"vm-storage-mode", "vm-golden", "vm-golden-block", "managed-ssh-images", "managed-ssh-images-release",
		"ingress-address-layer", "ingress-node",
		"tls-mode", "tls-cert", "tls-key", "trusted-ca-bundle",
		"dns01-route53-zone-id", "dns01-route53-region", "dns01-route53-access-key-id", "dns01-route53-secret-key-file",
		"dns01-cloudflare-zone", "dns01-cloudflare-api-token-file",
		"gpu-platform", "gpu-driver-source", "gpu-operator-version", "nvidia-driver-version", "nvidia-toolkit-version",
		"hami-enabled", "gpu-shared-allocator", "hami-version", "hami-scheduler-version", "gpu-node-mode", "gpu-ssh-host-map", "gpu-kubeconfig", "gpu-profile",
		"allow-unassigned-gpus", "vgpu-secret-ready",
		"addon",
		"allow-dns-not-ready", "ssh-host", "ssh-host-key-sha256", "no-ssh", "no-oidc-cutover", "no-install-prereqs", "no-create-repo",
		"starter-ref", "mirror-registry", "bundle-pull-secret", "openbao-shares-out",
		"dry-run", "plan-file", "apply-plan", "no-push", "no-tty", "yes",
	}
	for _, name := range required {
		if fs.Lookup(name) == nil {
			return fmt.Errorf("flag %q missing from init cobra surface", name)
		}
	}
	return nil
}

// ensureOriginRemote points the fleet repo's `origin` at the canonical
// provider URL. Missing → added; present but DIFFERENT → set-url with a
// visible notice (a stale fleet-starter/template remote must never
// receive the bootstrap push); matching → no-op. Kept independent of
// the create-repo step (review P1): --no-create-repo skips repo
// creation but still needs a correct origin before CommitAndPush.
func ensureOriginRemote(ctx context.Context, out io.Writer, repo string, provider clusterinit.Provider, owner, name string) error {
	return ensureOriginRemoteAtHost(ctx, out, repo, provider, "", owner, name)
}

func ensureOriginRemoteAtHost(ctx context.Context, out io.Writer, repo string, provider clusterinit.Provider, authority, owner, name string) error {
	host, err := clusterinit.ResolveProviderHost(provider, authority)
	if err != nil {
		return err
	}
	want := fmt.Sprintf("https://%s/%s/%s.git", host, owner, name)

	get := exec.CommandContext(ctx, "git", "-C", repo, "remote", "get-url", "origin")
	cur, err := get.Output()
	switch {
	case err != nil: // no origin configured
		add := exec.CommandContext(ctx, "git", "-C", repo, "remote", "add", "origin", want)
		if outB, aerr := add.CombinedOutput(); aerr != nil {
			return fmt.Errorf("init: add origin remote: %w (%s)", aerr, strings.TrimSpace(string(outB)))
		}
		fmt.Fprintf(out, "[apply] origin remote set to %s\n", want)
	case strings.TrimSpace(string(cur)) != want:
		// A global insteadOf rewrite or an embedded credential can
		// decorate what git reports, so don't compare raw strings —
		// compare the provider HOST plus the EXACT owner/repo path
		// (credentials + port + a trailing .git stripped). Review P1
		// (2026-07-05): the old `strings.Contains(cur, "/"+owner+"/"+name)`
		// ignored the host (a github.com remote satisfied a gitlab
		// apply) and false-positived on path prefixes (`/acme/fleet`
		// matched `/acme/fleet-starter`). Only a genuine host-or-repo
		// mismatch corrects; pushing the bootstrap commit to the wrong
		// remote is worse than failing.
		if remoteMatches(strings.TrimSpace(string(cur)), host, owner, name) {
			return nil
		}
		set := exec.CommandContext(ctx, "git", "-C", repo, "remote", "set-url", "origin", want)
		if outB, serr := set.CombinedOutput(); serr != nil {
			return fmt.Errorf("init: correct origin remote: %w (%s)", serr, strings.TrimSpace(string(outB)))
		}
		fmt.Fprintf(out, "[apply] origin remote CORRECTED %s → %s\n", strings.TrimSpace(string(cur)), want)
	}
	return nil
}

// remoteMatches reports whether git remote URL `raw` already points at
// host/owner/name — used by ensureOriginRemote to decide a decorated
// but-equivalent remote is a no-op. Host comparison is case-insensitive
// (hostnames are); path is compared exactly to owner/name.
func remoteMatches(raw, host, owner, name string) bool {
	rHost, rPath, ok := remoteIdentity(raw)
	if !ok {
		return false
	}
	return strings.EqualFold(rHost, host) && rPath == owner+"/"+name
}

// remoteIdentity extracts (host, "owner/repo") from a git remote URL,
// stripping embedded credentials, port, and a trailing ".git". Handles
// both the URL form (`scheme://[user[:pass]@]host[:port]/path`) and the
// scp-like SSH shorthand (`[user@]host:path`). ok=false when the URL
// can't be parsed into a host plus a non-empty path — callers treat
// that as "not a match" and correct the remote.
func remoteIdentity(raw string) (host, path string, ok bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", "", false
	}
	if strings.Contains(raw, "://") {
		u, err := url.Parse(raw)
		if err != nil || u.Hostname() == "" {
			return "", "", false
		}
		host = u.Hostname() // drops userinfo + port
		path = u.Path
	} else {
		// scp-like: [user@]host:owner/repo(.git) — the first colon
		// separates host from path (git scp paths carry no colon).
		colon := strings.Index(raw, ":")
		if colon < 0 {
			return "", "", false
		}
		hostAndUser := raw[:colon]
		path = raw[colon+1:]
		if at := strings.LastIndex(hostAndUser, "@"); at >= 0 {
			host = hostAndUser[at+1:]
		} else {
			host = hostAndUser
		}
	}
	path = strings.Trim(path, "/")
	path = strings.TrimSuffix(path, ".git")
	if host == "" || path == "" {
		return "", "", false
	}
	return host, path, true
}

// resolveStarterRef returns the fleet-starter OCI ref to pull:
// operator override verbatim, else the platform bundle qualified with this CLI.
// Development builds track latest; an empty bundle pin retains the historical
// same-version fallback for independently built installers.
func resolveStarterRef(override string) string {
	if override != "" {
		return override
	}
	if version == "" || version == "dev" {
		return "oci://ghcr.io/kube-dc/fleet-starter:latest"
	}
	if starterBundleDigest != "" {
		return "oci://ghcr.io/kube-dc/fleet-starter@" + starterBundleDigest
	}
	v := starterBundleVersion
	if v == "" {
		v = version
	}
	if !strings.HasPrefix(v, "v") {
		v = "v" + v
	}
	return "oci://ghcr.io/kube-dc/fleet-starter:" + v
}

// gatherPanelProbe reads live-cluster node facts for the init panel's
// probe-driven prefill (T6 polish). STRICTLY best-effort: 3s budget,
// ambient kubeconfig resolution, and ANY failure returns nil — the
// panel must open identically on a laptop with no cluster in reach.
// controlPlaneNodeNames resolves the control-plane node NAMES from the live
// cluster, for the :6443 passthrough-listener decision.
//
// Nothing in cluster-config.env carries these names — KUBE_OVN_MASTER_NODES
// holds control-plane IPs, and KUBE_OVN_GW_NODES is a DIFFERENT set (verified
// live: the reference cluster has an external-gateway node that is an ordinary
// worker). Substituting the gateway set inverts the listener decision for
// exactly those nodes, so when the cluster cannot be reached this returns nil
// and the derivation stands down in favour of the address heuristic.
func controlPlaneNodeNames(ctx context.Context) []string {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	facts, err := k8sadapter.GatherNodeNetworkFacts(ctx, "")
	if err != nil {
		return nil
	}
	var names []string
	for _, f := range facts {
		if f.ControlPlane && f.Name != "" {
			names = append(names, f.Name)
		}
	}
	sort.Strings(names)
	return names
}

// Nil is also returned when there are no facts, so the panel never
// renders an empty "probed from live cluster" hint.
func gatherPanelProbe(ctx context.Context) *initform.ProbePrefill {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	facts, err := k8sadapter.GatherNodeNetworkFacts(ctx, "")
	if err != nil || len(facts) == 0 {
		return nil
	}
	pf := make([]initform.ProbeNodeFact, 0, len(facts))
	for _, f := range facts {
		pf = append(pf, initform.ProbeNodeFact{
			Name: f.Name, InternalIP: f.InternalIP, ControlPlane: f.ControlPlane,
		})
	}
	p := initform.BuildProbePrefill(pf)
	if len(p.ControlPlaneIPs) == 0 && len(p.AllNodeNames) == 0 {
		return nil
	}
	return &p
}

// loadWildcardTLSFromOptions loads + validates the byo-wildcard material named
// by the operator's flags, or returns (nil, nil) in acme mode. Both the RunE
// preflight (early, user-visible failure — a dry-run validates too) and
// runApplyEngine (the value that actually ships) go through this one door.
func loadWildcardTLSFromOptions(o *clusterinit.InitOptions) (*clusterinit.WildcardTLSMaterial, error) {
	return clusterinit.WildcardTLSFor(o)
}

// loadDNS01FromOptions loads + validates the acme-dns01-route53 solver
// config named by the operator's flags (secret key from file or environment),
// or returns (nil, nil) in other TLS modes. Both the RunE preflight and
// runApplyEngine go through this one door.
func loadDNS01FromOptions(o *clusterinit.InitOptions) (*clusterinit.DNS01Route53Material, error) {
	return clusterinit.DNS01Route53For(o, os.Getenv)
}

// loadDNS01CloudflareFromOptions loads + validates the Cloudflare DNS-01
// solver config; (nil, nil) when neither the dedicated mode nor the
// wildcard opt-in (--dns01-cloudflare-zone with --tls-mode=acme) is in play.
func loadDNS01CloudflareFromOptions(o *clusterinit.InitOptions) (*clusterinit.DNS01CloudflareMaterial, error) {
	return clusterinit.DNS01CloudflareFor(o, os.Getenv)
}

// loadTrustedCAFromOptions validates the public CA material named by the
// operator. Only the canonical fingerprint enters the plan; apply reloads and
// compares it before any fleet mutation.
func loadTrustedCAFromOptions(o *clusterinit.InitOptions) (*clusterinit.TrustedCAMaterial, error) {
	return clusterinit.TrustedCAFor(o)
}

// siteComponents returns the validated KUBE_DC_INIT_SITE_COMPONENTS entries.
func siteComponents(o *clusterinit.InitOptions) []clusterinit.SiteComponent {
	comps, _ := clusterinit.ParseSiteComponents(o.SiteComponents)
	return comps
}

// controlPlaneAddrs are the cluster's control-plane addresses from
// KUBE_OVN_MASTER_NODES, which identify it as reliably as its domain.
func controlPlaneAddrs(o *clusterinit.InitOptions) []string {
	var addrs []string
	for _, a := range strings.Split(o.Sets["KUBE_OVN_MASTER_NODES"], ",") {
		if a = strings.TrimSpace(a); a != "" {
			addrs = append(addrs, a)
		}
	}
	return addrs
}

// tokenEnvNames are variables glab or gh read as a credential for any host.
var tokenEnvNames = map[string]bool{
	"GITLAB_TOKEN": true, "GITLAB_ACCESS_TOKEN": true, "OAUTH_TOKEN": true,
	"GH_TOKEN": true, "GITHUB_TOKEN": true, "GH_ENTERPRISE_TOKEN": true, "GITHUB_ENTERPRISE_TOKEN": true,
}

func withoutTokenEnv(env []string) []string {
	out := env[:0:0]
	for _, kv := range env {
		if name, _, _ := strings.Cut(kv, "="); !tokenEnvNames[name] {
			out = append(out, kv)
		}
	}
	return out
}
