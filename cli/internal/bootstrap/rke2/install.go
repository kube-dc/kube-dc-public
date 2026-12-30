// Package rke2 drives the host-side RKE2 install for
// `kube-dc bootstrap install` — the first step of a one-command
// install. It pushes the canonical RKE2 server config + installer to a
// control-plane node over SSH and runs it, leaving a `cni: none`
// cluster that `bootstrap fetch-kubeconfig` + `bootstrap init` then
// finish (kube-ovn + the platform arrive via Flux).
//
// The config is produced by the embedded install-server.sh (the script
// the fleet ships, minus two incident comments that named real hosts —
// see the drift guard test — and minus every download: it installs RKE2
// only from the installer and archive the CLI staged and verified, see
// pins.go). Embedding it keeps the CLI self-contained (no fleet checkout
// needed for the RKE2 step) and reuses the battle-tested memory-tier /
// tls-san logic rather than re-deriving it in Go. The CLI's only job is
// to resolve
// the right env from the operator's preset + the node's facts and hand
// it to the script — so the RKE2 CIDRs always match the fleet the
// operator will later `init` with (the class of mismatch behind E2E
// findings 12/13).
package rke2

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"

	_ "embed"

	"github.com/shalb/kube-dc/cli/internal/bootstrap/ports"
)

//go:embed install-server.sh
var installServerTemplate string

//go:embed ovn_host_guard.py
var hostGuard string

// Ship the reviewed helper inside the same verified installer. Never execute
// a second upload from a predictable path on the remote host.
var installServerScript = func() []byte {
	const marker = `raise SystemExit("use the compiled guard installer")`
	if strings.Count(installServerTemplate, marker) != 1 || strings.Contains(hostGuard, "KDC_OVN_GUARD_EOF") || len(hostGuard) == 0 {
		panic("invalid embedded OVN guard")
	}
	return embedFirewall(strings.Replace(installServerTemplate, marker, hostGuard, 1))
}()

// defaultRKE2Version pins the RKE2 line the installer requests when the
// operator doesn't override it. Kept in sync with the install guide +
// the fleet script default, and with the built-in pins (pins.go).
const defaultRKE2Version = "v1.36.8+rke2r1"

// InstallOptions parameterizes a single control-plane node install.
type InstallOptions struct {
	Firewall   map[string]string
	JoinSource ports.SSHHost
	// BeforeConfigure runs after private staging and before any durable host changes.
	BeforeConfigure func(context.Context) error
	SSH             ports.SSHClient
	Host            ports.SSHHost

	// NodeName is the RKE2 node-name (also the kube-ovn master label
	// target). Required — must match what the operator uses elsewhere
	// (e.g. --rook-osd-node, KUBE_OVN_MASTER_NODES).
	NodeName string
	// Domain is the cluster public FQDN; drives tls-san
	// (<domain> + kube-api.<domain>). Required.
	Domain string

	// PodCIDR / ServiceCIDR / ClusterDNS come from the operator's
	// preset (clusterinit.EnvMapFor) so RKE2 and the fleet agree.
	// Required.
	PodCIDR     string
	ServiceCIDR string
	ClusterDNS  string

	// NodeIP is the node's primary internal IP (also the apiserver
	// advertise-address — never a NAT/floating public IP, per E2E
	// finding 13). Empty → detected over SSH.
	NodeIP string
	// ExternalIP is RKE2's node-external-ip. Empty → defaults to
	// NodeIP, which is the safe choice on every topology (advertise-
	// address pins the apiserver to the internal IP regardless).
	ExternalIP string

	// RKE2Version overrides defaultRKE2Version.
	RKE2Version string
	// Artifacts are the pinned installer and archive of a release record. Nil
	// means the pins of Archive: built in for the default RKE2 version, from
	// the operator for another one.
	Artifacts *ArtifactSet
	Archive   ArchiveSource
	// TrustedCA is the platform's private CA, installed into this node's OS
	// trust store before RKE2 starts. Nil = public CAs only.
	//
	// This is the NODE half of trust (docs/prd/platform-trust-bundle.md); the
	// manager handles the pod half. An air-gapped install needs both, and needs
	// this one first: the registry is internal and served by this CA, so the
	// first image pull happens before any pod could carry trust.
	TrustedCA *TrustedCAMaterial

	// DisableEmbeddedRegistry opts out of RKE2's embedded spegel mirror.
	// The zero value preserves the product default (enabled). This is a
	// negative option deliberately: non-Cobra/API callers that predate
	// this field keep the same default instead of silently disabling it.
	DisableEmbeddedRegistry bool

	// JoinToken + JoinServer turn a first-server install into an
	// ADDITIONAL control-plane (server) join for HA/etcd-quorum.
	// JoinServer is the EXISTING control-plane's INTERNAL IP (the :9345
	// supervisor endpoint — never a NAT/floating public IP, same rule as
	// advertise-address). JoinToken is the cluster node-token (SECRET —
	// never printed; redacted from all output and errors). Both empty →
	// first-server install. install-server.sh branches on these as its
	// two positional args (<token> <server-ip>); an additional server
	// still needs Domain + the same CIDRs as the first server (it writes
	// its own tls-san / advertise-address), which is why this rides on
	// InstallOptions rather than the (config-inheriting) worker path.
	JoinToken  string
	JoinServer string
	// AgentToken is the cluster's separate worker token (join mode only, see
	// ResolveAgentToken). SECRET like JoinToken. Empty when the cluster has none.
	AgentToken string
	// CPPort overrides the control-plane supervisor port the joining
	// server dials (join mode only; 0 → 9345). Passed to the installer
	// via CP_PORT env.
	CPPort int

	// Force re-runs the installer even when rke2-server is already
	// active on the node.
	Force bool
	// DryRun resolves + prints the plan (incl. read-only SSH probes)
	// but writes nothing and installs nothing.
	DryRun bool

	Out io.Writer
}

// Errors.
var (
	ErrMissingDependency = fmt.Errorf("rke2 install: missing dependency")
	ErrInvalidOption     = fmt.Errorf("rke2 install: invalid option")
	ErrInstallFailed     = fmt.Errorf("rke2 install: installer script failed")
	ErrAlreadyRunning    = fmt.Errorf("rke2 install: rke2-server already active (use --force to re-run)")
)

// buildInstallEnv assembles the env the install-server.sh script reads.
// Pure (no I/O) so it's unit-testable; callers resolve NodeIP first.
func buildInstallEnv(o InstallOptions) map[string]string {
	ext := o.ExternalIP
	if ext == "" {
		ext = o.NodeIP
	}
	ver := o.RKE2Version
	if ver == "" {
		ver = defaultRKE2Version
	}
	env := map[string]string{
		"RKE2_VERSION": ver,
		"NODE_NAME":    o.NodeName,
		"NODE_IP":      o.NodeIP,
		"EXTERNAL_IP":  ext,
		"DOMAIN":       o.Domain,
		"POD_CIDR":     o.PodCIDR,
		"SERVICE_CIDR": o.ServiceCIDR,
		"CLUSTER_DNS":  o.ClusterDNS,
	}
	firewallEnv(env, o.Firewall)
	for _, key := range []string{"KDC_OVN_GUARD_SERVERS", "KDC_OVN_GUARD_NODES", "KDC_OVN_GUARD_INTERFACE"} {
		if v := os.Getenv(key); v != "" {
			env[key] = v
		}
	}
	if o.DisableEmbeddedRegistry {
		env["EMBEDDED_REGISTRY"] = "false"
	}
	if o.TrustedCA != nil {
		// Only the PATH rides in the environment; the bundle itself is pushed
		// as a file. A multi-KB PEM on the command line would be fragile and
		// would show up in process listings on the host.
		env[trustedCAEnv] = remoteTrustedCAPath
		// The fingerprint binds what the script installs to what THIS code
		// validated. The Go parser enforces certificates-only, CA-only and a
		// size bound; the shell can only look for PEM markers. Between the two
		// the file sits at a predictable path any local user can reach, so
		// without this the weaker parser decides what becomes a trust anchor on
		// every node. A hash is small enough to ride in the environment safely.
		env[trustedCASHAEnv] = o.TrustedCA.Fingerprint
	}
	// A non-default supervisor port only applies to a control-plane join;
	// otherwise let the script's own 9345 default stand (mirrors the
	// worker path, which sets CP_PORT only when non-default).
	if o.isJoin() && o.CPPort != 0 && o.CPPort != defaultSupervisorPort {
		env["CP_PORT"] = strconv.Itoa(o.CPPort)
	}
	return env
}

// validate checks the caller-supplied (pre-detection) options. Beyond
// presence it SEMANTICALLY validates every value that gets interpolated
// into /etc/rancher/rke2/config.yaml — a bad CIDR / IP or a
// whitespace/newline in domain/name would otherwise produce a broken
// RKE2 config (and with --force, restart a live server onto it). This is
// the airtight backstop for any caller; the cobra layer additionally
// runs the richer clusterinit field validators for nicer UX.
func (o InstallOptions) validate() error {
	switch {
	case o.SSH == nil:
		return fmt.Errorf("%w: SSH client", ErrMissingDependency)
	case o.NodeName == "":
		return fmt.Errorf("%w: NodeName", ErrMissingDependency)
	case o.Domain == "":
		return fmt.Errorf("%w: Domain", ErrMissingDependency)
	case o.PodCIDR == "" || o.ServiceCIDR == "" || o.ClusterDNS == "":
		return fmt.Errorf("%w: PodCIDR/ServiceCIDR/ClusterDNS (from the preset)", ErrMissingDependency)
	}
	if _, _, err := net.ParseCIDR(o.PodCIDR); err != nil {
		return fmt.Errorf("%w: PodCIDR %q is not a CIDR", ErrInvalidOption, o.PodCIDR)
	}
	if _, _, err := net.ParseCIDR(o.ServiceCIDR); err != nil {
		return fmt.Errorf("%w: ServiceCIDR %q is not a CIDR", ErrInvalidOption, o.ServiceCIDR)
	}
	if net.ParseIP(o.ClusterDNS) == nil {
		return fmt.Errorf("%w: ClusterDNS %q is not an IP", ErrInvalidOption, o.ClusterDNS)
	}
	if o.NodeIP != "" && net.ParseIP(o.NodeIP) == nil {
		return fmt.Errorf("%w: NodeIP %q is not an IP", ErrInvalidOption, o.NodeIP)
	}
	if o.ExternalIP != "" && net.ParseIP(o.ExternalIP) == nil {
		return fmt.Errorf("%w: ExternalIP %q is not an IP", ErrInvalidOption, o.ExternalIP)
	}
	// Server-join consistency: both or neither, and JoinServer (the
	// existing CP's supervisor IP) must be an IP — it goes verbatim into
	// the join config's `server:` URL and tls-san.
	if o.AgentToken != "" && !o.isJoin() {
		return fmt.Errorf("%w: AgentToken is for a control-plane join; a first server makes its own", ErrInvalidOption)
	}
	if (o.JoinToken == "") != (o.JoinServer == "") {
		return fmt.Errorf("%w: a control-plane join needs BOTH JoinToken and JoinServer", ErrInvalidOption)
	}
	if o.JoinServer != "" && net.ParseIP(o.JoinServer) == nil {
		return fmt.Errorf("%w: JoinServer %q is not an IP", ErrInvalidOption, o.JoinServer)
	}
	if o.CPPort != 0 && (o.CPPort < 1 || o.CPPort > 65535) {
		return fmt.Errorf("%w: CPPort %d out of range (1-65535)", ErrInvalidOption, o.CPPort)
	}
	// Domain + NodeName go verbatim into YAML (tls-san / node-name) —
	// reject anything that could break the document or inject a line.
	for _, f := range []struct{ name, val string }{{"Domain", o.Domain}, {"NodeName", o.NodeName}} {
		if strings.ContainsAny(f.val, " \t\r\n\"'") {
			return fmt.Errorf("%w: %s %q contains whitespace or quotes", ErrInvalidOption, f.name, f.val)
		}
	}
	return nil
}

// isJoin reports whether these options describe an additional
// control-plane (server) join rather than a first-server install.
func (o InstallOptions) isJoin() bool { return o.JoinToken != "" && o.JoinServer != "" }

// Install runs the full host-side flow: resolve node IP, idempotency
// check, (dry-run) plan, push the script, run it, verify the node.
// With JoinToken+JoinServer set it joins the node as an ADDITIONAL
// control-plane instead (same embedded install-server.sh, driven with
// its two join positional args).
func Install(ctx context.Context, o InstallOptions) (resultErr error) {
	out := o.Out
	if out == nil {
		out = io.Discard
	}
	if err := o.validate(); err != nil {
		return err
	}
	if o.Artifacts != nil {
		version := o.RKE2Version
		if version == "" {
			version = defaultRKE2Version
		}
		if err := o.Artifacts.Validate(version); err != nil {
			return err
		}
	} else if err := o.Archive.Check(o.RKE2Version); err != nil {
		return err
	}

	wasActive, err := rke2Active(ctx, o.SSH, o.Host)
	if err != nil {
		return fmt.Errorf("rke2 install: probe rke2-server state: %w", err)
	}
	if (wasActive || o.Force) && (o.NodeIP == "" || o.ExternalIP == "") {
		local, external, err := configuredAddresses(ctx, o.SSH, o.Host)
		if err != nil {
			return fmt.Errorf("rke2 install: read existing addresses: %w", err)
		}
		if o.NodeIP == "" {
			o.NodeIP = local
		}
		if o.ExternalIP == "" {
			o.ExternalIP = external
		}
	}

	// Resolve the node's primary internal IP if the operator didn't
	// pin it — this becomes both node-ip and advertise-address.
	if o.NodeIP == "" {
		ip, err := detectForInstall(ctx, o.SSH, o.Host, o.JoinServer)
		if err != nil {
			return fmt.Errorf("rke2 install: resolve node IP (pass --node-ip to skip): %w", err)
		}
		o.NodeIP = ip
		fmt.Fprintf(out, "[install] detected node IP %s (apiserver advertise-address)\n", ip)
	}

	if !wasActive && !o.isJoin() {
		if err := checkHostResolverCIDRs(ctx, o); err != nil {
			return err
		}
	}

	env := buildInstallEnv(o)
	var policy joinPolicy
	if o.isJoin() {
		policy, err = resolveJoinPolicy(ctx, o.SSH, o.JoinSource, env, o.Firewall)
		if err != nil {
			return err
		}
		if !wasActive && o.JoinSource.Alias == "" && o.JoinSource.Hostname == "" &&
			(env["KDC_OVN_GUARD_SERVERS"] == "" || env["KDC_OVN_GUARD_NODES"] == "") {
			return fmt.Errorf("%w: a server join needs --join-server or the complete KDC_OVN_GUARD_SERVERS and KDC_OVN_GUARD_NODES lists", ErrInvalidOption)
		}
		o.PodCIDR = env["POD_CIDR"]
	}
	renderPlan(out, o, env)
	if wasActive {
		env["KDC_KEEP_HOST_POLICIES"] = "true"
		fmt.Fprintln(out, "  Existing RKE2 installation. Preserve the host firewall and OVN policy.")
	} else {
		FirewallPlan(out, env)
	}

	if o.DryRun {
		fmt.Fprintln(out, "[install] --dry-run: no changes made.")
		return nil
	}

	// Idempotency: skip when rke2-server is already active unless --force.
	if wasActive && !o.Force {
		fmt.Fprintf(out, "[install] rke2-server already active on %s — nothing to do (use --force to re-run).\n", o.NodeName)
		return nil
	}
	if wasActive {
		if err := ensureNoRunningVMs(ctx, o.SSH, o.Host); err != nil {
			return fmt.Errorf("rke2 install: pre-restart VM safety gate: %w", err)
		}
	}

	// Stage the pinned installer and archive and check them on the node before
	// anything else there changes. Without a release record the pins are the
	// built-in or the operator's ones for this node's architecture.
	version := o.RKE2Version
	if version == "" {
		version = defaultRKE2Version
	}
	artifacts, downloadCA := o.Artifacts, o.TrustedCA
	if artifacts == nil {
		set, err := o.Archive.forHost(ctx, o.SSH, o.Host, version, out)
		if err != nil {
			return err
		}
		artifacts = &set
		if o.Archive.URL == "" {
			// The public release download is verified with the node's own CAs.
			// The private bundle is for the operator's mirror.
			downloadCA = nil
		}
	}
	artifactEnv, cleanup, err := stageArtifacts(ctx, o.SSH, o.Host, *artifacts, version, downloadCA)
	if cleanup != nil {
		defer func() { resultErr = errors.Join(resultErr, cleanup()) }()
	}
	if err != nil {
		if o.Artifacts == nil {
			return stageError(err, *artifacts)
		}
		return err
	}
	for key, value := range artifactEnv {
		env[key] = value
	}
	if o.BeforeConfigure != nil {
		if err := o.BeforeConfigure(ctx); err != nil {
			return err
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	// Grant a new peer access only after the pinned artifacts pass verification.
	if o.isJoin() && !wasActive {
		if err := prepareJoin(ctx, o.SSH, o.JoinSource, o.JoinServer, o.NodeIP, true, env, policy); err != nil {
			return err
		}
	}
	// Push the CA bundle first: the installer refuses to continue if the file
	// it was told about is missing, which is the right failure but a confusing
	// one to hit because of ordering.
	if o.TrustedCA != nil {
		fmt.Fprintf(out, "[install] pushing platform CA bundle to %s\n", remoteTrustedCAPath)
		// 0600: the staging path is predictable and lives in a world-writable
		// directory. The content is public trust material, but a readable file
		// there is still a collision target, and the installer removes it once
		// the anchors are in place.
		if err := o.SSH.Put(ctx, o.Host, remoteTrustedCAPath, o.TrustedCA.PEM, 0o600); err != nil {
			return fmt.Errorf("rke2 install: push trusted CA bundle: %w", err)
		}
	}

	// Push the installer next to the staged artifacts, in the root-only directory.
	scriptPath := env["INSTALL_RKE2_ARTIFACT_PATH"] + "/install-server.sh"
	fmt.Fprintf(out, "[install] pushing RKE2 installer to %s\n", scriptPath)
	if err := o.SSH.Put(ctx, o.Host, scriptPath, installServerScript, 0o755); err != nil {
		return fmt.Errorf("rke2 install: push installer: %w", err)
	}

	// Run it. Buffered (the SSH port returns combined output on
	// completion); warn the operator it takes a few minutes. For a
	// control-plane join the tokens travel in a file (putJoinTokens); the
	// remote output and any error still go through redactToken, a no-op for
	// a first-server install (empty token).
	if o.isJoin() {
		fmt.Fprintln(out, "[install] running RKE2 installer (writes join config, installs + joins as an additional control-plane — ~2-4 min)...")
	} else {
		fmt.Fprintln(out, "[install] running RKE2 installer (writes config, installs + starts rke2-server — ~2-4 min)...")
	}
	var joinArgs []string
	if o.isJoin() {
		// The same token twice tells the installer that the cluster has no
		// separate worker token.
		agentToken := o.AgentToken
		if agentToken == "" {
			agentToken = o.JoinToken
		}
		if err := putJoinTokens(ctx, o.SSH, o.Host, o.JoinToken, agentToken); err != nil {
			return err
		}
		joinArgs = []string{"@" + remoteJoinTokenPath, o.JoinServer}
	}
	cmd := reviewedScriptCommand(env, scriptPath, installServerScript, joinArgs...)
	res, err := o.SSH.Run(ctx, o.Host, cmd)
	if len(res) > 0 {
		fmt.Fprintln(out, indent(redactToken(redactToken(string(res), o.JoinToken), o.AgentToken), "    | "))
	}
	if err != nil {
		return fmt.Errorf("%w: %s", ErrInstallFailed, redactToken(redactToken(err.Error(), o.JoinToken), o.AgentToken))
	}

	// --force over an ALREADY-RUNNING node: the installer's
	// `systemctl start` is a no-op on a live service, so a rewritten
	// config (e.g. a bumped max-pods) sits on disk unapplied. Restart
	// to apply it. Skipped on a fresh install (the service's first
	// start already loaded the new config) so we never blip a
	// just-installed apiserver needlessly.
	if wasActive {
		fmt.Fprintln(out, "[install] --force on a running node: restarting rke2-server to apply the rewritten config...")
		if _, rerr := o.SSH.Run(ctx, o.Host, "sudo -n systemctl restart rke2-server"); rerr != nil {
			return fmt.Errorf("rke2 install: restart rke2-server to apply config: %w", rerr)
		}
	}

	if o.isJoin() {
		fmt.Fprintf(out, "[install] additional control-plane up on %s — it joins the existing cluster's etcd quorum (NotReady until kube-ovn schedules onto it)\n", o.NodeName)
		fmt.Fprintln(out, "[install] verify: kubectl get nodes            (expect the new node, control-plane role)")
		fmt.Fprintln(out, "[install]         kubectl -n kube-system get pods -l component=etcd -o wide   (a new etcd member)")
		fmt.Fprintln(out, "[install] reminder: run the OIDC-webhook per-node cutover on this node too (see the installer output banner)")
		return nil
	}
	fmt.Fprintf(out, "[install] RKE2 server up on %s (node will be NotReady until a CNI is installed — that's expected)\n", o.NodeName)
	fmt.Fprintf(out, "[install] next: kube-dc bootstrap fetch-kubeconfig %s --ssh-host %s --domain %s\n",
		o.NodeName, sshHostArg(o.Host), o.Domain)
	fmt.Fprintf(out, "[install]       then: kube-dc bootstrap init --name <cluster> --domain %s --ssh-host %s ... --yes\n",
		o.Domain, sshHostArg(o.Host))
	return nil
}

// Include the upstream nameservers when systemd-resolved supplies a localhost stub.
const readHostResolvers = `if [ -r /etc/resolv.conf ]; then
    cat /etc/resolv.conf
    if grep -Eq '^[[:blank:]]*nameserver[[:blank:]]+127\.0\.0\.(53|54)([[:space:]#;]|$)' /etc/resolv.conf && [ -r /run/systemd/resolve/resolv.conf ]; then
        cat /run/systemd/resolve/resolv.conf
    fi
fi`

func checkHostResolverCIDRs(ctx context.Context, o InstallOptions) error {
	const maxResolverBytes = 8 * 1024
	ctx, cancel := context.WithTimeout(ctx, maxNodeReadDuration)
	defer cancel()
	var output []byte
	var err error
	if ssh, ok := o.SSH.(ports.CappedSSHClient); ok {
		output, err = ssh.RunCapped(ctx, o.Host, readHostResolvers, maxResolverBytes)
	} else {
		output, err = o.SSH.Run(ctx, o.Host, readHostResolvers)
	}
	if err != nil {
		return fmt.Errorf("rke2 install: read the host DNS resolvers: %w", err)
	}
	if len(output) > maxResolverBytes {
		return fmt.Errorf("rke2 install: host DNS resolver output exceeds %d bytes", maxResolverBytes)
	}
	_, podNetwork, _ := net.ParseCIDR(o.PodCIDR) // Already validated by Install.
	_, serviceNetwork, _ := net.ParseCIDR(o.ServiceCIDR)
	for _, line := range strings.Split(string(output), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 || fields[0] != "nameserver" {
			continue
		}
		address, _, _ := strings.Cut(fields[1], "%")
		ip := net.ParseIP(address)
		if podNetwork.Contains(ip) {
			return fmt.Errorf("%w: host DNS resolver %s falls inside the pod CIDR %s; set POD_CIDR to a different network", ErrInvalidOption, ip, podNetwork)
		}
		if serviceNetwork.Contains(ip) {
			return fmt.Errorf("%w: host DNS resolver %s falls inside the service CIDR %s; set SVC_CIDR to a different network and choose a CLUSTER_DNS address inside it", ErrInvalidOption, ip, serviceNetwork)
		}
	}
	return nil
}

// detectNodeIPAttempts / detectNodeIPDelay bound the just-booted-node
// retry below. On a VM seconds after SSH comes up BOTH the default route
// AND `hostname -I` can transiently return nothing (netplan/DHCP still
// settling), so a single probe pass can spuriously fail. Vars (not
// consts) so tests can zero the delay.
var (
	detectNodeIPAttempts = 3
	detectNodeIPDelay    = 2 * time.Second
)

// DetectNodeIP returns the node's primary internal IPv4. It prefers the
// route-source IP (what the kernel uses to reach the internet) and falls
// back to `hostname -I`'s first address — the same default the installer
// script uses. Each pass tries both; the whole pass is retried a few
// times (see detectNodeIP*) to ride out a just-booted node whose
// networking hasn't settled. Exported so the cobra layer can surface it
// in error text. Honors ctx cancellation between retries.
func DetectNodeIP(ctx context.Context, ssh ports.SSHClient, host ports.SSHHost) (string, error) {
	var lastErr error
	for attempt := 0; attempt < detectNodeIPAttempts; attempt++ {
		if attempt > 0 {
			select {
			case <-ctx.Done():
				return "", ctx.Err()
			case <-time.After(detectNodeIPDelay):
			}
		}
		ip, err := detectNodeIPOnce(ctx, ssh, host)
		if err == nil {
			return ip, nil
		}
		lastErr = err
	}
	return "", lastErr
}

// A reinstall must stay on the management network protected by the guard.
// Read only the scalar IPs written by our installer. Never fetch the config,
// which can also contain join credentials.
func configuredAddresses(ctx context.Context, ssh ports.SSHClient, host ports.SSHHost) (string, string, error) {
	out, err := ssh.Run(ctx, host, `sudo -n awk '
		$1 == "node-ip:" && $2 ~ /^[0-9a-fA-F.:]+$/ {local=$2}
		$1 == "node-external-ip:" && $2 ~ /^[0-9a-fA-F.:]+$/ {ext=$2}
		END {print local; print ext}
	' /etc/rancher/rke2/config.yaml 2>/dev/null || sudo -n test ! -e /etc/rancher/rke2/config.yaml`)
	if err != nil {
		return "", "", err
	}
	local, rest, _ := strings.Cut(string(out), "\n")
	local, external := strings.TrimSpace(local), strings.TrimSpace(rest)
	for _, addr := range []string{local, external} {
		if addr != "" && net.ParseIP(addr) == nil {
			return "", "", fmt.Errorf("invalid configured node address")
		}
	}
	return local, external, nil
}

// Use the path to the supervisor for a join. On a new server the Internet
// route can be a public bridge while the OVN guard requires a private IP.
// Prefer an unambiguous management address on that fresh host.
func detectForInstall(ctx context.Context, ssh ports.SSHClient, host ports.SSHHost, supervisor string) (string, error) {
	if ip := net.ParseIP(supervisor); ip != nil && ip.To4() != nil {
		if out, err := ssh.Run(ctx, host, "ip -4 route get "+ip.String()); err == nil {
			if src, err := parseRouteSrc(out); err == nil && net.ParseIP(src).IsPrivate() {
				return src, nil
			}
		}
	}
	ip, err := DetectNodeIP(ctx, ssh, host)
	if err != nil || net.ParseIP(ip).IsPrivate() {
		return ip, err
	}
	raw, err := ssh.Run(ctx, host, "ip -o -4 addr show up scope global")
	if err != nil {
		return "", fmt.Errorf("resolve private management interface: %w", err)
	}
	var candidate string
	for _, line := range strings.Split(string(raw), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 4 || fields[2] != "inet" {
			continue
		}
		iface := fields[1]
		if strings.HasPrefix(iface, "veth") || strings.HasPrefix(iface, "docker") ||
			strings.HasPrefix(iface, "cni") || strings.HasPrefix(iface, "ovn") ||
			strings.HasPrefix(iface, "kube-") || strings.HasPrefix(iface, "virbr") {
			continue
		}
		addr, _, err := net.ParseCIDR(fields[3])
		if err != nil || addr.To4() == nil || !addr.IsPrivate() {
			continue
		}
		if candidate != "" && candidate != addr.String() {
			return "", fmt.Errorf("multiple private management addresses, select one with --node-ip")
		}
		candidate = addr.String()
	}
	if candidate != "" {
		return candidate, nil
	}
	return ip, nil
}

// detectNodeIPOnce runs a single route-then-hostname-I probe pass.
func detectNodeIPOnce(ctx context.Context, ssh ports.SSHClient, host ports.SSHHost) (string, error) {
	if out, err := ssh.Run(ctx, host, "ip -4 route get 1.1.1.1"); err == nil {
		if ip, perr := parseRouteSrc(out); perr == nil {
			return ip, nil
		}
	}
	// Fallback: first global IPv4 from `hostname -I`.
	out, err := ssh.Run(ctx, host, "hostname -I")
	if err != nil {
		return "", fmt.Errorf("route lookup empty and `hostname -I` failed: %w", err)
	}
	if ip := firstIPv4(out); ip != "" {
		return ip, nil
	}
	return "", fmt.Errorf("could not determine node IP (route lookup empty; `hostname -I` = %q)", strings.TrimSpace(string(out)))
}

// firstIPv4 returns the first IPv4 token in `hostname -I` output.
func firstIPv4(out []byte) string {
	for _, f := range strings.Fields(string(out)) {
		if ip := net.ParseIP(f); ip != nil && ip.To4() != nil {
			return f
		}
	}
	return ""
}

// parseRouteSrc extracts the `src <ip>` token from `ip route get`.
func parseRouteSrc(out []byte) (string, error) {
	f := strings.Fields(string(out))
	for i, tok := range f {
		if tok == "src" && i+1 < len(f) {
			if net.ParseIP(f[i+1]) == nil {
				return "", fmt.Errorf("route lookup returned invalid src %q", f[i+1])
			}
			return f[i+1], nil
		}
	}
	return "", fmt.Errorf("no `src` in route output %q", strings.TrimSpace(string(out)))
}

// rke2Active reports whether rke2-server.service is active on the node.
// (`is-active` exits non-zero when inactive; the `|| true` keeps a clean
// "not active" rather than an error — see serviceActive in join.go.)
func rke2Active(ctx context.Context, ssh ports.SSHClient, host ports.SSHHost) (bool, error) {
	return serviceActive(ctx, ssh, host, "rke2-server"), nil
}

// remoteInstallCmd builds the `sudo -n env K=V ... bash <script>` line.
// Deterministic key order so the command (and tests) are stable.
// `sudo -n` fails fast instead of hanging on a password prompt (the SSH
// session has no TTY) — passwordless sudo or a root login is required.
func remoteInstallCmd(env map[string]string, scriptPath string) string {
	keys := make([]string, 0, len(env))
	for k := range env {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var b strings.Builder
	b.WriteString("sudo -n env")
	for _, k := range keys {
		fmt.Fprintf(&b, " %s=%s", k, shellQuote(env[k]))
	}
	b.WriteString(" bash ")
	b.WriteString(scriptPath)
	return b.String()
}

// runningVMProbeCmd is intentionally process-based rather than Kubernetes-API
// based: bootstrap install may run while the apiserver is unavailable, and the
// failure we are preventing is local to this node. The bracketed first letter
// keeps pgrep from matching its own command line.
const runningVMProbeCmd = `sudo -n sh -c 'command -v pgrep >/dev/null || { echo "pgrep not found" >&2; exit 127; }; pgrep -fa "[q]emu-system|[q]emu-kvm|[v]irt-launcher" || true'`

// ensureNoRunningVMs refuses an in-place RKE2 restart while KubeVirt/QEMU
// workloads are still resident. Restarting RKE2 under a live RBD-backed VMI
// can race kubelet/CSI teardown and leave an unkillable mount. Operators must
// migrate/drain or stop the VMs first; there is deliberately no unsafe bypass.
func ensureNoRunningVMs(ctx context.Context, ssh ports.SSHClient, host ports.SSHHost) error {
	out, err := ssh.Run(ctx, host, runningVMProbeCmd)
	if err != nil {
		return fmt.Errorf("cannot verify that the node has no running VMs: %w", err)
	}
	if procs := strings.TrimSpace(string(out)); procs != "" {
		return fmt.Errorf("refusing to restart RKE2 while KubeVirt/QEMU processes are running; migrate/drain or stop every VM on this node, then retry:\n%s", procs)
	}
	return nil
}

// shellQuote single-quotes a value for safe shell interpolation.
func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// sshHostArg reconstructs a user@host / alias string for the printed
// "next step" hints.
func sshHostArg(h ports.SSHHost) string {
	if h.Alias != "" {
		return h.Alias
	}
	if h.User != "" {
		return h.User + "@" + h.Hostname
	}
	return h.Hostname
}

func indent(s, prefix string) string {
	lines := strings.Split(strings.TrimRight(s, "\n"), "\n")
	for i, l := range lines {
		lines[i] = prefix + l
	}
	return strings.Join(lines, "\n")
}

// renderPlan prints the resolved install plan (dry-run and real runs).
func renderPlan(out io.Writer, o InstallOptions, env map[string]string) {
	if o.isJoin() {
		port := o.CPPort
		if port == 0 {
			port = defaultSupervisorPort
		}
		fmt.Fprintf(out, "== RKE2 control-plane JOIN plan — node %q (%s) ==\n", o.NodeName, sshHostArg(o.Host))
		fmt.Fprintf(out, "  mode:              additional control-plane (server), joins %s:%d\n", o.JoinServer, port)
		fmt.Fprintln(out, "  join token:        (from control-plane, redacted)")
	} else {
		fmt.Fprintf(out, "== RKE2 install plan — node %q (%s) ==\n", o.NodeName, sshHostArg(o.Host))
	}
	fmt.Fprintf(out, "  RKE2 version:      %s\n", env["RKE2_VERSION"])
	fmt.Fprintf(out, "  node trust anchor: %s\n", o.TrustedCA.Summary())
	fmt.Fprintf(out, "  node-ip / advertise-address: %s\n", env["NODE_IP"])
	fmt.Fprintf(out, "  node-external-ip:  %s\n", env["EXTERNAL_IP"])
	fmt.Fprintf(out, "  cluster-cidr:      %s\n", env["POD_CIDR"])
	fmt.Fprintf(out, "  service-cidr:      %s\n", env["SERVICE_CIDR"])
	fmt.Fprintf(out, "  cluster-dns:       %s\n", env["CLUSTER_DNS"])
	if o.DisableEmbeddedRegistry {
		fmt.Fprintln(out, "  embedded registry: disabled (explicit opt-out)")
	} else {
		fmt.Fprintln(out, "  embedded registry: enabled (spegel, wildcard mirror)")
	}
	fmt.Fprintf(out, "  tls-san:           %s, kube-api.%s, %s, %s\n", o.Domain, o.Domain, env["EXTERNAL_IP"], env["NODE_IP"])
	fmt.Fprintln(out, "  cni:               none (kube-ovn installed later by Flux)")
	fmt.Fprintln(out, "  kubelet reserved + max-pods: auto-tiered from the node's memory")
	fmt.Fprintln(out, "  labels:            kube-dc-manager=true, kube-ovn/role=master")
}
