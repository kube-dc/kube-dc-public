package main

import (
	"fmt"
	"net"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/shalb/kube-dc/cli/internal/bootstrap"
	sshadapter "github.com/shalb/kube-dc/cli/internal/bootstrap/adapters/ssh"
	"github.com/shalb/kube-dc/cli/internal/bootstrap/clusterinit"
	"github.com/shalb/kube-dc/cli/internal/bootstrap/ports"
	"github.com/shalb/kube-dc/cli/internal/bootstrap/rke2"
)

// bootstrapInstallCmd registers `kube-dc bootstrap install` (V1 — host
// RKE2 driver). It brings a bare Ubuntu node up as an RKE2 control
// plane with the canonical kube-dc config (cni:none, advertise-address
// = internal IP, preset-matched CIDRs, memory-tiered kubelet reserves +
// max-pods), over SSH. This is step 1 of the one-command install:
//
//	kube-dc bootstrap install --ssh-host root@node --domain acme.com --name dc1
//	kube-dc bootstrap fetch-kubeconfig dc1 --ssh-host root@node --domain acme.com
//	kube-dc bootstrap init --name dc1 --domain acme.com --ssh-host root@node ... --yes
//
// The RKE2 CIDRs come from the SAME preset the operator will pass to
// `init`, so kube-ovn and the fleet never disagree (the class of bug
// behind E2E findings 12/13). See internal/bootstrap/rke2.
func bootstrapInstallCmd(fleetRepo *string) *cobra.Command {
	var (
		sshHost          string
		domain           string
		nodeName         string
		preset           string
		sets             []string
		nodeIP           string
		externalIP       string
		rke2Version      string
		rke2Archive      rke2.ArchiveSource
		embeddedRegistry bool
		trustedCABundle  string
		force            bool
		dryRun           bool
		// Join mode (--join-server): worker by default, or an additional
		// control-plane with --role server.
		joinServer     string
		joinToken      string
		joinAgentToken string
		cpHost         string
		cpPort         int
		role           string
		// SSH reachability.
		sshJump      string
		sshAcceptNew bool
	)
	cmd := &cobra.Command{
		Use:           "install <cluster-node>",
		Short:         "Install RKE2 on a control-plane node over SSH (V1 — host driver)",
		SilenceErrors: true,
		SilenceUsage:  true,
		Long: `Installs RKE2 on a bare Ubuntu node as a kube-dc control plane, over
SSH, with the canonical config:
  - cni: none            (kube-ovn is installed later by Flux via 'init')
  - advertise-address    = the node's internal IP (never a NAT/floating
                           public IP — E2E finding 13)
  - cluster/service CIDRs = resolved from --preset (the SAME source
                           'bootstrap init' uses, so they can't drift)
  - kubelet system/kube-reserved + max-pods = auto-tiered from node memory
  - etcd/kube-apiserver CPU requests       = auto-tiered from node CPU count
                           (their cpu.shares floor under contention; static
                            pods live in kubepods, so *-reserved cannot shield them)

The node comes up NotReady (no CNI yet) — that is expected. Finish the
install with 'bootstrap fetch-kubeconfig' then 'bootstrap init'.

RKE2 comes from pinned bytes only. The CLI carries the upstream RKE2
install script and pushes it to the node; the node downloads the RKE2
release archive over HTTPS (github.com) and checks its SHA-256 before
anything on the node is changed. For the default RKE2 version the CLI
carries the hashes. For another --rke2-version pass --rke2-archive-sha256:
the SHA-256 of rke2.linux-<arch>.tar.gz from sha256sum-<arch>.txt of that
RKE2 release. A node that cannot reach github.com takes the same archive
from --rke2-archive-url (HTTPS; with --trusted-ca-bundle only that bundle
is trusted for this download).

Join an existing cluster: pass --join-server <control-plane-ssh> instead
of installing a first server. The join token and the control-plane's
INTERNAL IP are read over SSH (or supply --join-token + --cp-host
directly). Two roles:
  --role worker (default)  the node gets an rke2-agent and INHERITS
                           cluster config — no --domain / --preset.
  --role server            the node becomes an ADDITIONAL control-plane
                           (etcd quorum); it writes its own config so it
                           still needs --domain + --preset, same as the
                           first server.
Use --join-server to inherit site policy and authorize the new peer.
The CLI needs SSH access to the other nodes at their internal addresses.
Use --ssh-jump for a private network. A credentials-only server join
requires both KDC_OVN_GUARD_SERVERS and KDC_OVN_GUARD_NODES with the
complete planned inventory, including the new node.

Required flags:
  --ssh-host <endpoint>  Node SSH endpoint: user@host or a ~/.ssh/config alias.
  --domain <fqdn>        Cluster public FQDN (first-server only; drives tls-san).
  --name <node-name>     RKE2 node-name; use the SAME name in 'init'
                         (--rook-osd-node, KUBE_OVN_MASTER_NODES).

SSH auth: ssh-agent first, then ~/.ssh/config IdentityFile (never a
--ssh-key flag). Passwordless sudo (or a root login) is required on the
node — the installer runs 'sudo -n'.

Reaching nodes: an SSH jump/bastion is honoured from ~/.ssh/config
(ProxyJump) or via --ssh-jump user@bastion — so 'install' works from a
laptop against internal node IPs (the jump also covers the
--join-server control-plane). Host keys are verified strictly; for
unattended runs pass --ssh-accept-new-host-keys (records + trusts an
UNKNOWN key; a MISMATCH is still refused).`,
		Example: `  # First control-plane node — review first, then run
  kube-dc bootstrap install dc1 --ssh-host root@203.0.113.10 \
    --domain acme.com --name dc1 --preset cloud+public-vlan --dry-run
  kube-dc bootstrap install dc1 --ssh-host root@203.0.113.10 \
    --domain acme.com --name dc1 --preset cloud+public-vlan

  # Lab single node
  kube-dc bootstrap install lab --ssh-host ubuntu@192.0.2.10 \
    --domain lab.example.com --name lab --preset internal-only

  # Add a WORKER to an existing cluster (token + CP internal IP read over SSH)
  kube-dc bootstrap install worker-1 --ssh-host root@203.0.113.20 \
    --name worker-1 --join-server root@203.0.113.10

  # Add an ADDITIONAL control-plane (HA / etcd quorum) — needs --domain + --preset
  kube-dc bootstrap install master-2 --ssh-host root@203.0.113.11 \
    --name master-2 --join-server root@203.0.113.10 --role server \
    --domain acme.com --preset cloud+public-vlan`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			// The positional arg is a convenience label for --name.
			if nodeName == "" && len(args) == 1 {
				nodeName = args[0]
			}
			if sshHost == "" {
				return fmt.Errorf("bootstrap install: --ssh-host is required (user@host or a ~/.ssh/config alias)")
			}
			if nodeName == "" {
				return fmt.Errorf("bootstrap install: --name (node name) is required")
			}
			if err := clusterinit.ValidateK8sNodeNameField(nodeName); err != nil {
				return fmt.Errorf("bootstrap install: --name: %w", err)
			}
			if nodeIP != "" {
				if err := clusterinit.ValidateNodeIPField(nodeIP); err != nil {
					return fmt.Errorf("bootstrap install: --node-ip: %w", err)
				}
			}
			// No pinned RKE2 archive, no SSH: this runs before the join token
			// is read from the control plane.
			if err := rke2Archive.Check(rke2Version); err != nil {
				return err
			}

			role = strings.ToLower(strings.TrimSpace(role))
			switch role {
			case "", "worker", "server":
			default:
				return fmt.Errorf("bootstrap install: --role must be worker or server (got %q)", role)
			}

			// A "join shape" = enough flags to join an existing cluster:
			// --join-server (SSH to a CP, read token + internal IP), OR both
			// --join-token and --cp-host directly.
			joinComplete := isWorkerJoinMode(joinServer, joinToken, cpHost)
			// Validate the CA bundle BEFORE contacting any host: this becomes a
			// trust anchor on every node, and discovering a bad file halfway
			// through a fleet install is the worst time to discover it.
			nodeTrustedCA, err := rke2.LoadTrustedCAForNodes(trustedCABundle)
			if err != nil {
				return err
			}
			if expiring := nodeTrustedCA.ExpiringSoon(90*24*time.Hour, time.Now()); len(expiring) > 0 {
				for _, e := range expiring {
					fmt.Fprintf(cmd.ErrOrStderr(), "[warn] node trust anchor expires soon: %s\n", e)
				}
			}

			joinIntent := joinServer != "" || joinToken != "" || cpHost != "" || cpPort != 0

			// Fail CLOSED on a partial join shape. Any join-only flag with
			// an incomplete shape must error rather than silently fall into
			// a first-server install on the intended node (which a stray
			// --domain would otherwise let through — installing a brand-new
			// RKE2 server where a join was meant).
			if joinIntent && !joinComplete {
				return fmt.Errorf("bootstrap install: incomplete join flags — pass --join-server <control-plane>, or both --join-token and --cp-host")
			}
			// --role server without a join shape is a mistake: the FIRST
			// server needs neither --role nor --join-server. Fail closed
			// rather than quietly initialising a new cluster.
			if joinAgentToken != "" && (role != "server" || !joinComplete) {
				return fmt.Errorf("bootstrap install: --join-agent-token is for joining a control-plane node (--role server); a worker takes it as --join-token")
			}
			if role == "server" && joinComplete && joinServer == "" && joinAgentToken == "" {
				return fmt.Errorf("bootstrap install: without --join-server also pass --join-agent-token (the content of /var/lib/rancher/rke2/server/agent-token on an existing control-plane node): with a wrong one, workers cannot join through this server")
			}
			if role == "server" && !joinComplete {
				return fmt.Errorf("bootstrap install: --role server joins an ADDITIONAL control-plane — pass --join-server <existing-cp> (or --join-token + --cp-host); for the FIRST server omit --role and --join-server")
			}
			// --cp-port is a purely-local flag; validate it BEFORE any SSH so
			// a bad value can't fetch the node-token first. The worker engine
			// checks this pre-resolution; the server path resolves creds
			// before Install.validate(), so it must be gated here too.
			if cpPort != 0 && (cpPort < 1 || cpPort > 65535) {
				return fmt.Errorf("bootstrap install: --cp-port %d out of range (1-65535)", cpPort)
			}

			// SSH reachability, shared by every branch: --ssh-accept-new-
			// host-keys → adapter option; --ssh-jump → ProxyJump on every
			// host we build (target node AND control-plane), so a laptop can
			// reach internal IPs through a bastion. Empty jump still honours
			// ~/.ssh/config ProxyJump.
			var sshOpts []sshadapter.Option
			if sshAcceptNew {
				sshOpts = append(sshOpts, sshadapter.WithAcceptNewHostKeys())
			}
			hostFor := func(raw string) ports.SSHHost {
				h := parseSSHHostArg(raw)
				if sshJump != "" {
					h.ProxyJump = sshJump
				}
				return h
			}

			settings := map[string]string{}
			for _, pair := range sets {
				k, v, ok := strings.Cut(pair, "=")
				if !ok {
					return fmt.Errorf("expected KEY=VALUE")
				}
				settings[strings.TrimSpace(k)] = strings.TrimSpace(v)
			}
			if err := clusterinit.ValidateHostFirewall(settings); err != nil {
				return err
			}
			// WORKER join (default role): the node gets an rke2-agent and
			// inherits cluster config from the server it joins — no --domain
			// / --preset. --role server routes past this to the
			// install-server.sh path below.
			if joinComplete && role != "server" {
				sshClient, err := bootstrap.NewSSHOnly(sshOpts...)
				if err != nil {
					return fmt.Errorf("bootstrap install: build ssh adapter: %w", err)
				}
				if cpHost != "" {
					if err := clusterinit.ValidateNodeIPField(cpHost); err != nil {
						return fmt.Errorf("bootstrap install: --cp-host: %w", err)
					}
				}
				return rke2.JoinWorker(cmd.Context(), rke2.JoinWorkerOptions{
					Firewall: settings, UpdatePeers: joinServer != "",
					SSH:                     sshClient,
					Worker:                  hostFor(sshHost),
					WorkerName:              nodeName,
					WorkerIP:                nodeIP,
					ControlPlane:            hostFor(joinServer),
					JoinToken:               joinToken,
					CPHost:                  cpHost,
					CPPort:                  cpPort,
					RKE2Version:             rke2Version,
					Archive:                 rke2Archive,
					TrustedCA:               nodeTrustedCA,
					DisableEmbeddedRegistry: !embeddedRegistry,
					Force:                   force,
					DryRun:                  dryRun,
					Out:                     cmd.OutOrStdout(),
				})
			}

			// install-server.sh path: the FIRST server (no join shape) OR an
			// ADDITIONAL control-plane (--role server + join shape). Both
			// need --domain (drives tls-san) + preset CIDRs — an additional
			// server writes its own config, it does NOT inherit like a
			// worker. Name + node-ip were validated above.
			if domain == "" {
				return fmt.Errorf("bootstrap install: --domain is required (drives tls-san); for a WORKER use --join-server without --role server")
			}
			if err := clusterinit.ValidateDomainField(domain); err != nil {
				return fmt.Errorf("bootstrap install: --domain: %w", err)
			}
			if externalIP != "" {
				if err := clusterinit.ValidateNodeIPField(externalIP); err != nil {
					return fmt.Errorf("bootstrap install: --external-ip: %w", err)
				}
			}
			if joinComplete && cpHost != "" {
				if err := clusterinit.ValidateNodeIPField(cpHost); err != nil {
					return fmt.Errorf("bootstrap install: --cp-host: %w", err)
				}
			}

			podCIDR, svcCIDR, clusterDNS, err := resolveInstallCIDRs(preset, sets)
			if err != nil {
				return fmt.Errorf("bootstrap install: %w", err)
			}

			sshClient, err := bootstrap.NewSSHOnly(sshOpts...)
			if err != nil {
				return fmt.Errorf("bootstrap install: build ssh adapter: %w", err)
			}

			out := cmd.OutOrStdout()
			opts := rke2.InstallOptions{
				Firewall:                settings,
				SSH:                     sshClient,
				Host:                    hostFor(sshHost),
				NodeName:                nodeName,
				Domain:                  domain,
				PodCIDR:                 podCIDR,
				ServiceCIDR:             svcCIDR,
				ClusterDNS:              clusterDNS,
				NodeIP:                  nodeIP,
				ExternalIP:              externalIP,
				RKE2Version:             rke2Version,
				Archive:                 rke2Archive,
				TrustedCA:               nodeTrustedCA,
				DisableEmbeddedRegistry: !embeddedRegistry,
				Force:                   force,
				DryRun:                  dryRun,
				Out:                     out,
			}
			// Additional control-plane: resolve the join token + the
			// existing CP's internal IP (over SSH unless supplied), then
			// drive install-server.sh with its join positional args.
			if joinComplete { // role == "server" here
				token, cpIP, rerr := rke2.ResolveJoinCredentials(cmd.Context(), sshClient, hostFor(joinServer), joinToken, cpHost, out)
				if rerr != nil {
					return rerr
				}
				opts.JoinToken = token
				opts.JoinServer = cpIP
				if joinServer != "" {
					opts.JoinSource = hostFor(joinServer)
				}
				opts.CPPort = cpPort
				if joinAgentToken != "" || joinServer != "" {
					opts.AgentToken, rerr = rke2.ResolveAgentToken(cmd.Context(), sshClient, hostFor(joinServer), token, joinAgentToken)
					if rerr != nil {
						return fmt.Errorf("%w (or pass it with --join-agent-token)", rerr)
					}
				}
			}
			return rke2.Install(cmd.Context(), opts)
		},
	}
	cmd.Flags().StringVar(&sshHost, "ssh-host", "", "Node SSH endpoint — `user@host` or a ~/.ssh/config alias (required)")
	cmd.Flags().StringVar(&domain, "domain", "", "Cluster public FQDN — drives tls-san (required for a first-server install)")
	cmd.Flags().StringVar(&nodeName, "name", "", "RKE2 node-name (required; or pass as the positional arg)")
	cmd.Flags().StringVar(&preset, "preset", "internal-only", "Network preset for CIDR defaults: internal-only|cloud-vlan|cloud+public-vlan|custom (first-server only)")
	cmd.Flags().StringArrayVar(&sets, "set", nil, "Override a preset value, e.g. --set POD_CIDR=10.100.0.0/16 (repeatable)")
	cmd.Flags().StringVar(&nodeIP, "node-ip", "", "Node internal IP (default: auto-detected over SSH). First-server: also the apiserver advertise-address")
	cmd.Flags().StringVar(&externalIP, "external-ip", "", "RKE2 node-external-ip (default: same as --node-ip; first-server only)")
	cmd.Flags().StringVar(&rke2Version, "rke2-version", "", "RKE2 version (default: the pinned kube-dc default); another version also needs --rke2-archive-sha256")
	cmd.Flags().StringVar(&rke2Archive.SHA256, "rke2-archive-sha256", "", "SHA-256 of rke2.linux-<arch>.tar.gz for a --rke2-version the CLI carries no pin for (from that release's sha256sum-<arch>.txt)")
	cmd.Flags().StringVar(&rke2Archive.URL, "rke2-archive-url", "", "HTTPS address of the same RKE2 archive, for a node that cannot reach github.com (default: the RKE2 release download). With --trusted-ca-bundle only that bundle is trusted for this download")
	cmd.Flags().BoolVar(&embeddedRegistry, "embedded-registry", true, "Enable the RKE2 embedded spegel registry mirror; use --embedded-registry=false to opt out")
	cmd.Flags().StringVar(&trustedCABundle, "trusted-ca-bundle", "",
		"PEM bundle of private CA certificates to install into this node's OS trust store before RKE2 starts. "+
			"REQUIRED for an air-gapped install: containerd verifies the internal registry against the host trust "+
			"store, so the first image pull fails without it. Certificates only — a private key or a leaf is refused. "+
			"Pass the same bundle given to `bootstrap init --trusted-ca-bundle`.")
	cmd.Flags().BoolVar(&force, "force", false, "Re-run even if rke2 is already active on the node (restarts to apply config)")
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "Resolve + print the plan (incl. read-only SSH probes); change nothing")
	// Join mode.
	cmd.Flags().StringVar(&joinServer, "join-server", "", "Join instead of installing a first server: SSH endpoint of an existing control-plane node (its join token + internal IP are read over SSH)")
	cmd.Flags().StringVar(&role, "role", "worker", "Join role: worker (rke2-agent, inherits config) or server (additional control-plane; also needs --domain + --preset)")
	cmd.Flags().StringVar(&joinToken, "join-token", "", "Join: agent-token for a worker, node-token for a server (default: read from the --join-server node)")
	cmd.Flags().StringVar(&joinAgentToken, "join-agent-token", "", "Join with --role server: the content of agent-token on an existing control-plane node (default: read from the --join-server node)")
	cmd.Flags().StringVar(&cpHost, "cp-host", "", "Join: control-plane INTERNAL IP to dial (default: detected from --join-server)")
	cmd.Flags().IntVar(&cpPort, "cp-port", 0, "Join: control-plane supervisor port (default: 9345)")
	// SSH reachability (run from a laptop through a bastion, unattended).
	cmd.Flags().StringVar(&sshJump, "ssh-jump", "", "SSH jump chain to reach the node(s): `[user@]host[:port][,...]` (like ssh -J). Empty honours ~/.ssh/config ProxyJump")
	cmd.Flags().BoolVar(&sshAcceptNew, "ssh-accept-new-host-keys", false, "Trust-on-first-use: record + accept an UNKNOWN host key instead of refusing (a key MISMATCH is still refused). For unattended installs")
	_ = fleetRepo // install is fleet-independent (self-contained embedded installer); flag accepted for parity
	return cmd
}

// isWorkerJoinMode reports whether the flags describe a COMPLETE
// worker-join shape: either --join-server (SSH to a control-plane to
// read the token + internal IP) or both --join-token and --cp-host
// supplied directly (no control-plane SSH needed). A lone --join-token
// or --cp-host is NOT a complete shape; the caller treats any join-only
// flag with an incomplete shape as an error (fail closed) rather than
// silently falling into a first-server install on the worker.
func isWorkerJoinMode(joinServer, joinToken, cpHost string) bool {
	return joinServer != "" || (joinToken != "" && cpHost != "")
}

// resolveInstallCIDRs pulls POD_CIDR / SERVICE_CIDR / CLUSTER_DNS from
// the preset's defaults with --set overrides layered on. It uses
// SpecFor (not EnvMapFor) deliberately: install only needs the three
// CIDRs, which every preset defines, and must NOT fail on a preset's
// network-required keys (EXT_NET_*) that are irrelevant to RKE2.
func resolveInstallCIDRs(preset string, sets []string) (pod, svc, dns string, err error) {
	spec, ok := clusterinit.SpecFor(clusterinit.Preset(preset))
	if !ok {
		return "", "", "", fmt.Errorf("unknown preset %q (want internal-only|cloud-vlan|cloud+public-vlan|custom)", preset)
	}
	vals := map[string]string{
		"POD_CIDR":     spec.Defaults["POD_CIDR"],
		"SERVICE_CIDR": spec.Defaults["SVC_CIDR"], // fleet env key is SVC_CIDR; RKE2/script expects SERVICE_CIDR
		"CLUSTER_DNS":  spec.Defaults["CLUSTER_DNS"],
	}
	dnsPinned := false
	var serviceIP string
	for _, kv := range sets {
		k, v, found := strings.Cut(kv, "=")
		if !found {
			return "", "", "", fmt.Errorf("malformed --set %q (want KEY=VALUE)", kv)
		}
		k = strings.TrimSpace(k)
		switch k {
		case "POD_CIDR":
			vals["POD_CIDR"] = strings.TrimSpace(v)
		case "SVC_CIDR":
			// SVC_CIDR is the ONLY accepted service-CIDR key — it's what
			// `bootstrap init`/the fleet use. SERVICE_CIDR is deliberately
			// rejected below: it works here but is a silent no-op in init,
			// so allowing it would let RKE2 and the fleet drift on the
			// service CIDR — the exact invariant this feature protects.
			vals["SERVICE_CIDR"] = strings.TrimSpace(v)
		case "SERVICE_CIDR":
			return "", "", "", fmt.Errorf("use --set SVC_CIDR=... (not SERVICE_CIDR) to match `bootstrap init` — SERVICE_CIDR is ignored by init and would drift RKE2 from the fleet")
		case "K8S_SERVICE_IP":
			serviceIP = strings.TrimSpace(v)
		case "CLUSTER_DNS":
			dnsPinned = true
			vals["CLUSTER_DNS"] = strings.TrimSpace(v)
		}
	}
	// Semantic validation — these values are written verbatim into the
	// RKE2 config, so a bad CIDR/IP must fail here, not on the node.
	if _, _, err := net.ParseCIDR(vals["POD_CIDR"]); err != nil {
		return "", "", "", fmt.Errorf("POD_CIDR %q is not a valid CIDR", vals["POD_CIDR"])
	}
	if _, _, err := net.ParseCIDR(vals["SERVICE_CIDR"]); err != nil {
		return "", "", "", fmt.Errorf("SVC_CIDR %q is not a valid CIDR", vals["SERVICE_CIDR"])
	}
	if !dnsPinned && vals["SERVICE_CIDR"] != spec.Defaults["SVC_CIDR"] && clusterinit.Preset(preset) != clusterinit.PresetCustom {
		vals["CLUSTER_DNS"] = clusterinit.PresetHost(vals["SERVICE_CIDR"], "CLUSTER_DNS")
	}
	if err := clusterinit.ValidatePresetHost(vals["SERVICE_CIDR"], "CLUSTER_DNS", vals["CLUSTER_DNS"]); err != nil {
		return "", "", "", err
	}
	if serviceIP != "" && serviceIP != clusterinit.PresetHost(vals["SERVICE_CIDR"], "K8S_SERVICE_IP") {
		return "", "", "", fmt.Errorf("K8S_SERVICE_IP must be the first host in SVC_CIDR")
	}
	if vals["CLUSTER_DNS"] == clusterinit.PresetHost(vals["SERVICE_CIDR"], "K8S_SERVICE_IP") {
		return "", "", "", fmt.Errorf("CLUSTER_DNS must differ from the Kubernetes service address")
	}
	return vals["POD_CIDR"], vals["SERVICE_CIDR"], vals["CLUSTER_DNS"], nil
}
