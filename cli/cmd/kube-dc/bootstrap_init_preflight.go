package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"time"

	"github.com/shalb/kube-dc/cli/internal/bootstrap/adapters/k8s"
	"github.com/shalb/kube-dc/cli/internal/bootstrap/clusterinit"
	"github.com/shalb/kube-dc/cli/internal/bootstrap/ports"
	"k8s.io/client-go/tools/clientcmd"
	clientcmdapi "k8s.io/client-go/tools/clientcmd/api"
)

// checkInitNodePreflight runs before preparing the starter or creating a
// Fleet repo or age key. The apply step still checks ingress before labelling
// the nodes because placement can change after the preflight.
func checkInitNodePreflight(ctx context.Context, out io.Writer, o *clusterinit.InitOptions, plan *clusterinit.Plan, dryRun bool) error {
	if !o.NoPush {
		if err := clusterinit.CheckIngressNodeSelection(ctx, nil, plan.IngressNodes, plan.IngressNodeLabel); err != nil {
			return fmt.Errorf("bootstrap init: node preflight: %w", err)
		}
	}
	if os.Getenv("KUBE_DC_MOCK") != "" || (o.NoPush && plan.Mode != clusterinit.ModeInstall) {
		return nil
	}

	probeCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	kube, err := initNodePreflightClient(probeCtx, out, o, dryRun)
	if err != nil {
		return fmt.Errorf("bootstrap init: node preflight: %w", err)
	}
	if kube == nil {
		if !dryRun && !o.NoPush {
			return fmt.Errorf("apply: node preflight needs the target kubeconfig or --ssh-host <user@control-plane>")
		}
		fmt.Fprintln(out, "[preflight] Node checks unverified. Select the target kubeconfig or pass --ssh-host <user@control-plane> to check the live nodes.")
		return nil
	}
	var cephErr, ingressErr error
	if plan.Mode == clusterinit.ModeInstall {
		cephErr = clusterinit.CheckCephKernels(probeCtx, clusterinit.CephKernelGateOptions{
			Nodes:           kube,
			Mode:            o.RookMode,
			OverlayPath:     filepath.Join(o.Repo, "clusters", o.Name, "object-storage", "kustomization.yaml"),
			Out:             out,
			RequireEvidence: true,
		})
	}
	if !o.NoPush {
		ingressErr = clusterinit.CheckIngressNodeSelection(probeCtx, kube, plan.IngressNodes, plan.IngressNodeLabel)
	}
	if err := errors.Join(cephErr, ingressErr); err != nil {
		return fmt.Errorf("bootstrap init: node preflight: %w", err)
	}
	if !o.NoPush {
		fmt.Fprintf(out, "[preflight] Ingress node selection: PASS (%d node(s))\n", len(plan.IngressNodes))
	}
	if plan.Mode == clusterinit.ModeInstall && plan.InstallationKind == "kube-dc" {
		reportInstallCapacity(probeCtx, out, kube, plan.ManagedServicesMode, o.RookMode)
	}
	return nil
}

type nodeAllocationReader interface {
	NodeAllocatable(context.Context) (ports.NodeAllocatable, error)
}

// reportInstallCapacity uses conservative planning budgets from the installer
// rehearsals. The budgets reserve the whole reference guest size after
// Kubernetes overhead. Per-node constraints and existing Pod requests can
// require more.
func reportInstallCapacity(ctx context.Context, out io.Writer, reader nodeAllocationReader, servicesMode string, storageMode clusterinit.RookMode) {
	const gib = 1 << 30
	allocation, err := reader.NodeAllocatable(ctx)
	if err != nil {
		fmt.Fprintf(out, "[preflight] WARNING: Installation capacity unverified (%v).\n", err)
		return
	}
	if allocation.NodesWithoutAllocatable > 0 {
		fmt.Fprintf(out, "[preflight] WARNING: Installation capacity unverified. %d uncordoned node(s) did not report both allocatable CPU and memory.\n", allocation.NodesWithoutAllocatable)
		return
	}
	if allocation.NodeCount == 0 {
		fmt.Fprintln(out, "[preflight] WARNING: Installation capacity unverified. The target has no uncordoned nodes with allocatable CPU and memory.")
		return
	}
	fmt.Fprintf(out, "[preflight] Uncordoned nodes (%d) report %.3g vCPU and %.3g GiB allocatable memory.\n",
		allocation.NodeCount, float64(allocation.MilliCPU)/1000, float64(allocation.MemoryBytes)/gib)
	if allocation.NotReadyNodeCount > 0 {
		fmt.Fprintf(out, "[preflight] %d of these node(s) have yet to report Ready. Fresh RKE2 nodes can stay NotReady until the cluster network is installed.\n", allocation.NotReadyNodeCount)
	}
	if storageMode == clusterinit.RookDisabled {
		fmt.Fprintln(out, "[preflight] The storage-disabled profile suspends Mimir and Loki. No measured sizing floor is available for this profile.")
		return
	}
	profile, cores, memGiB := "Ceph and monitoring lab", 12, 27
	if servicesMode == "on" {
		profile, cores, memGiB = "managed services, Ceph and monitoring", 15, 48
	}
	if allocation.MilliCPU < int64(cores)*1000 || allocation.MemoryBytes < int64(memGiB)*gib {
		fmt.Fprintf(out, "[preflight] WARNING: Allocatable capacity is below the %s planning budget of %d vCPU and %d GiB. Workloads may stay Pending.\n", profile, cores, memGiB)
	}
}

func initNodePreflightClient(ctx context.Context, out io.Writer, o *clusterinit.InitOptions, dryRun bool) (*k8s.Client, error) {
	raw, err := clientcmd.NewDefaultClientConfigLoadingRules().Load()
	if err != nil {
		return nil, fmt.Errorf("load kubeconfig: %w", err)
	}
	current := raw.Contexts[raw.CurrentContext]
	if current == nil || raw.Clusters[current.Cluster] == nil ||
		!clusterinit.KubeconfigServerMatchesTarget(raw.Clusters[current.Cluster].Server, raw.CurrentContext,
			o.Name, o.Domain, o.NodeExternalIP, controlPlaneAddrs(o)) {
		if !dryRun || o.SSHHost == "" || o.NoSSH {
			return nil, nil
		}
		// Apply uses this same fetch path, then merges the result. Dry run
		// keeps the fetched credentials in memory.
		raw, err = fetchInitKubeconfig(ctx, out, o)
		if err != nil {
			return nil, err
		}
	}
	cfg, err := clientcmd.NewNonInteractiveClientConfig(*raw, raw.CurrentContext, &clientcmd.ConfigOverrides{}, nil).ClientConfig()
	if err != nil {
		return nil, fmt.Errorf("build target Kubernetes client: %w", err)
	}
	endpoint, err := url.Parse(cfg.Host)
	if err != nil || endpoint.Scheme != "https" || endpoint.User != nil || cfg.Insecure {
		return nil, fmt.Errorf("node preflight requires verified TLS for the target Kubernetes API")
	}
	cfg.Timeout = 5 * time.Second
	return k8s.NewWithConfig(cfg, "")
}

// RKE2 embeds credentials in its config. Reject fields that would make
// the preflight or a later apply use workstation files, plugins or proxies
// selected by the remote config.
func validateFetchedInitKubeconfig(cfg *clientcmdapi.Config) error {
	for _, cluster := range cfg.Clusters {
		if cluster.CertificateAuthority != "" || cluster.InsecureSkipTLSVerify || cluster.ProxyURL != "" || cluster.TLSServerName != "" {
			return fmt.Errorf("fetched RKE2 kubeconfig must use inline CA data and endpoint TLS verification")
		}
	}
	for _, auth := range cfg.AuthInfos {
		if auth.Exec != nil || auth.AuthProvider != nil || auth.TokenFile != "" || auth.ClientCertificate != "" || auth.ClientKey != "" {
			return fmt.Errorf("fetched RKE2 kubeconfig must use inline credentials")
		}
	}
	return nil
}
