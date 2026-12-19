package clusterinit

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/shalb/kube-dc/cli/internal/bootstrap/config"
)

// VPN access (`--vpn`) is scaffolded with the platform's own edge Project.
// add-cluster.sh
// writes clusters/<name>/vpn-edge.yaml (the internal Organization platform-vpn,
// its Project edge and the EIp vpn-shared, from platform/vpn-edge) and turns
// VPN on in the kube-dc HelmRelease with that Project as the shared address.
const (
	// ScaffoldVPNEnv tells add-cluster.sh to scaffold VPN access.
	ScaffoldVPNEnv = "SCAFFOLD_VPN"
	// vpnEdgeCapability marks an add-cluster.sh that reads it.
	vpnEdgeCapability = "# scaffold-capability: vpn-edge-v1"
	// VPNSharedNetworkTypeKey is the network the shared VPN address comes
	// from. The EIp refuses a change once it exists.
	VPNSharedNetworkTypeKey = "VPN_SHARED_NETWORK_TYPE"
	// VPNAdvertisedHostKey is an optional host name carried in Shared
	// profiles in place of the address.
	VPNAdvertisedHostKey = "VPN_ADVERTISED_HOST"
	// defaultEIPNetworkTypeKey is the installation's default EIp network.
	defaultEIPNetworkTypeKey = "DEFAULT_EIP_NETWORK_TYPE"
	// vpnEdgeLayerFileName is the Flux layer add-cluster.sh writes.
	vpnEdgeLayerFileName = "vpn-edge.yaml"
	// vpnInstallationKind is the only kind that runs the managed SSH access
	// runtime VPN uses.
	vpnInstallationKind = "kube-dc"
)

// vpnHostNameRegex is a lower-case host name or an IPv4 address. Flux writes
// the value into the kube-dc HelmRelease as text, so nothing else may pass.
var vpnHostNameRegex = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?(\.[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?)*$`)

// vpnKeys are the configuration keys that mean something only with --vpn.
var vpnKeys = []string{VPNSharedNetworkTypeKey, VPNAdvertisedHostKey}

// validateVPN is the cobra-time half of the VPN contract. VPN uses the managed
// SSH access runtime, so the combinations that leave managed SSH out are
// refused here, before a plan is shown; add-cluster.sh refuses them again.
func validateVPN(o *InitOptions) []string {
	var errs []string
	if !o.VPN {
		for _, k := range vpnKeys {
			if _, ok := o.Sets[k]; ok {
				errs = append(errs, "--set "+k+" needs --vpn: without it nothing reads the key")
			}
		}
		return errs
	}
	if o.NoKubeVirt {
		errs = append(errs, "--vpn cannot be combined with --no-kubevirt: VPN uses the managed SSH access runtime, which an installation without VMs does not run")
	}
	if kind := strings.TrimSpace(o.InstallationKind); kind != "" && kind != vpnInstallationKind {
		errs = append(errs, fmt.Sprintf("--vpn needs --installation-kind=%s: VPN uses the managed SSH access runtime, which installation kind %s does not run", vpnInstallationKind, kind))
	}
	if v, ok := o.Sets[VPNSharedNetworkTypeKey]; ok {
		switch {
		case v != "public" && v != "cloud":
			errs = append(errs, fmt.Sprintf("--set %s=%q must be public or cloud", VPNSharedNetworkTypeKey, v))
		case v == "public" && !hasPublicNetwork(o):
			// The EIp would never get an address, and its network type cannot
			// change afterwards.
			errs = append(errs, fmt.Sprintf("--set %s=public needs a public external network, and preset %s installs none (no public network layer, and EXT_NET_TYPE is not public); use cloud, or a preset with the public network", VPNSharedNetworkTypeKey, o.Preset))
		}
	}
	if v, ok := o.Sets[VPNAdvertisedHostKey]; ok && v != "" && !vpnHostNameRegex.MatchString(v) {
		errs = append(errs, fmt.Sprintf("--set %s=%q must be a host name such as vpn.example.com or an IPv4 address, with no port", VPNAdvertisedHostKey, v))
	}
	return errs
}

// hasPublicNetwork reports whether the installation will have an external
// network of type public: the first external network is public, or the preset
// installs the public network layer. The custom preset lists that layer
// without requiring its keys, so there EXT_PUBLIC_CIDR decides. An unknown
// preset is another check's refusal, so it counts as having one here.
func hasPublicNetwork(o *InitOptions) bool {
	spec, ok := SpecFor(o.Preset)
	if !ok {
		return true
	}
	value := func(key string) string {
		if v, set := o.Sets[key]; set {
			return strings.TrimSpace(v)
		}
		return strings.TrimSpace(spec.Defaults[key])
	}
	if value("EXT_NET_TYPE") == "public" {
		return true
	}
	if o.Preset == PresetCustom {
		return value("EXT_PUBLIC_CIDR") != ""
	}
	return slices.Contains(spec.Kustomizations, "infra-public-network")
}

// vpnScaffold hands --vpn to add-cluster.sh. A starter that cannot read it is
// refused before any file is written: the installation would come up without
// VPN and without a word about it.
func vpnScaffold(fleetRepo string, env map[string]string) error {
	body, err := os.ReadFile(filepath.Join(fleetRepo, "bootstrap", "add-cluster.sh"))
	if err != nil {
		return fmt.Errorf("scaffold: --vpn: read add-cluster.sh: %w", err)
	}
	if !strings.Contains(string(body), vpnEdgeCapability) {
		return fmt.Errorf("scaffold: --vpn needs a fleet or starter revision with vpn-edge-v1 support (platform/vpn-edge): this add-cluster.sh does not scaffold VPN access")
	}
	env[ScaffoldVPNEnv] = "true"
	return nil
}

// setVPNSharedNetworkType makes the shared VPN address come from the
// installation's default EIp network: public where the installation has a
// public network, cloud where every external address is private. add-cluster.sh
// writes the key before the preset and --set values are known, so it is set
// here, after they are merged. An operator --set wins.
func setVPNSharedNetworkType(env *config.Env, sets map[string]string) {
	if _, overridden := sets[VPNSharedNetworkTypeKey]; overridden {
		return
	}
	if t := strings.TrimSpace(envGet(env, defaultEIPNetworkTypeKey)); t == "public" || t == "cloud" {
		env.Set(VPNSharedNetworkTypeKey, t)
	}
}

// ErrVPNChangeOnResume is returned when --vpn is asked of an overlay that was
// scaffolded without it.
var ErrVPNChangeOnResume = errors.New("init: --vpn cannot be added on a resume")

// CheckVPNOnResume refuses a resume that asks for VPN on an overlay scaffolded
// without it. A resume writes nothing, so the request would be dropped and the
// installation would come up without VPN while its plan says otherwise.
func CheckVPNOnResume(fleetRepo, clusterName string, requested bool) error {
	if !requested {
		return nil
	}
	layer := filepath.Join(fleetRepo, "clusters", clusterName, vpnEdgeLayerFileName)
	if _, err := os.Stat(layer); err == nil {
		return nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("%w: cannot read clusters/%s/%s (%v)", ErrVPNChangeOnResume, clusterName, vpnEdgeLayerFileName, err)
	}
	return fmt.Errorf("%w: clusters/%s already exists without %s, and a resume writes nothing. Turn VPN on for an installed cluster as a day-2 change (kube-dc docs/platform/vpn.md, \"An installation that exists\"), or re-run without --vpn to finish the resume",
		ErrVPNChangeOnResume, clusterName, vpnEdgeLayerFileName)
}
