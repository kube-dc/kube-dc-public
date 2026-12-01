package formspec

import (
	"fmt"
	"strings"

	"github.com/shalb/kube-dc/cli/internal/bootstrap/clusterinit"
)

// Kind says how a field is edited.
type Kind int

const (
	// KindText is free text.
	KindText Kind = iota
	// KindSelect is one of Options.
	KindSelect
	// KindToggle is "yes" or "no".
	KindToggle
	// KindRadio is one of Options, each shown with its description.
	KindRadio
)

// Option is one allowed value of a select or radio field.
type Option struct {
	// Value is what Get returns and Set takes.
	Value string
	// Label is what a person reads. Empty means Value.
	Label string
	// Description explains the choice.
	Description string
}

// Field is one value of the form, with everything about it that is not
// presentation.
type Field struct {
	// ID is stable: "<section>.<name>", see SectionID. It never changes with
	// a label.
	ID string
	// Section is the title of the section the field is shown in.
	Section string
	// Label and Desc are the field's name and one line of help.
	Label, Desc string
	Kind        Kind
	// Options are the allowed values of a select or radio field, in order.
	Options []Option
	// Required means an empty value is an error.
	Required bool
	// Advanced means the field has a safe default and can stay folded away.
	Advanced bool
	// ConfigKey is the settings-file key the field writes, when it writes
	// exactly one.
	ConfigKey string
	// Host names the node of a per-host row ("Interface · node"). A host list
	// carries the same value; see Host.
	Host string

	// Get returns the value. A toggle returns "yes" or "no".
	Get func(*State) string
	// Set stores a value. An error means the State refused it and did not
	// change; a value that only fails Validate is stored.
	Set func(*State, string) error
	// Validate checks a non-empty value. Nil accepts any.
	Validate func(string) error
	// Visible says whether the field applies. Nil means always.
	Visible func(*State) bool
}

// IsVisible reports whether f applies to s.
func (f Field) IsVisible(s *State) bool { return f.Visible == nil || f.Visible(s) }

// OptionValues are the values of f's options, in order.
func (f Field) OptionValues() []string {
	values := make([]string, len(f.Options))
	for i, o := range f.Options {
		values[i] = o.Value
	}
	return values
}

// Labelled reports whether any option has a label of its own.
func (f Field) Labelled() bool {
	for _, o := range f.Options {
		if o.Label != "" {
			return true
		}
	}
	return false
}

// SectionID is the stable ID of a section title: the title in lower case.
func SectionID(title string) string { return strings.ToLower(title) }

func values(vs ...string) []Option {
	out := make([]Option, len(vs))
	for i, v := range vs {
		out[i] = Option{Value: v}
	}
	return out
}

func boolStr(b bool) string {
	if b {
		return "yes"
	}
	return "no"
}

// with attaches a Visible predicate.
func (f Field) with(vis func(*State) bool) Field { f.Visible = vis; return f }

// key attaches the settings-file key the field writes.
func (f Field) key(k string) Field { f.ConfigKey = k; return f }

func assign(set func(*State, string)) func(*State, string) error {
	return func(s *State, v string) error { set(s, v); return nil }
}

func txt(id, sec, label, desc string, req bool, get func(*State) string, set func(*State, string), val func(string) error) Field {
	return Field{ID: id, Section: sec, Label: label, Desc: desc, Kind: KindText, Required: req, Get: get, Set: assign(set), Validate: val}
}

func sel(id, sec, label, desc string, opts []string, get func(*State) string, set func(*State, string)) Field {
	return Field{ID: id, Section: sec, Label: label, Desc: desc, Kind: KindSelect, Options: values(opts...), Get: get, Set: assign(set)}
}

func toggle(id, sec, label, desc string, get func(*State) bool, set func(*State, bool)) Field {
	return Field{ID: id, Section: sec, Label: label, Desc: desc, Kind: KindToggle,
		Get: func(s *State) string { return boolStr(get(s)) },
		Set: func(s *State, v string) error { set(s, v == "yes"); return nil }}
}

// Fields is the form's field set, in display order: section order and the
// order within each section. The number of "Ceph node N" rows follows the
// first state given (one more than its entries, three without a state).
//
// This is the plain form. A front end that discovers hosts shows the guided
// form instead: HostFields, GuidedNetwork and GuidedStorage replace parts of
// it, and GuidedForm lists the result.
func Fields(states ...*State) []Field {
	isPublic := func(s *State) bool { return clusterinit.PresetHasPublicNetwork(clusterinit.Preset(s.Preset)) }
	// A VIP layer is what makes the MetalLB detail fields meaningful; under
	// "none" MetalLB is not installed at all, so showing them would invite the
	// incoherent config the validator refuses.
	isVIPLayer := func(s *State) bool {
		return s.IngressAddressLayer == "metallb-l2" || s.IngressAddressLayer == "metallb-bgp"
	}
	// isL2 must consider the LAYER, not just the mode: under "none" no MetalLB
	// is installed, so requiring an L2 interface asked for a value that has no
	// consumer and blocked Apply on a perfectly valid no-VIP install.
	isL2 := func(s *State) bool {
		if !isVIPLayer(s) {
			return false
		}
		return s.MetalLBMode == "" || s.MetalLBMode == "l2"
	}
	isBGP := func(s *State) bool { return s.MetalLBMode == "bgp" }
	osIs := func(mode string) func(*State) bool {
		return func(s *State) bool { return s.OSMode == mode }
	}
	isNewRepo := func(s *State) bool { return s.FleetMode == string(clusterinit.FleetNewRepo) }
	isAdopt := func(s *State) bool { return s.Mode == string(clusterinit.ModeAdopt) }
	gpuConfigured := func(s *State) bool { return s.GPUPlatform != string(clusterinit.GPUPlatformDisabled) }
	gpuEnabled := func(s *State) bool { return s.GPUPlatform == string(clusterinit.GPUPlatformEnabled) }
	hamiSelected := func(s *State) bool { return gpuEnabled(s) && strings.Contains(s.GPUNodeModes, "=pod-hami") }
	vgpuSelected := func(s *State) bool { return gpuEnabled(s) && strings.Contains(s.GPUNodeModes, "=vm-vgpu") }
	set := func(k string) string { return k } // an o.Sets key, for ConfigKey

	fields := []Field{
		// --- Basics ---
		txt("basics.name", "Basics", "Cluster name", "lowercase; nested allowed (eu/dc1)", true,
			func(s *State) string { return s.Name }, func(s *State, v string) { s.Name = v }, clusterinit.ValidateClusterNameField).key("CLUSTER_NAME"),
		txt("basics.domain", "Basics", "Domain", "bare FQDN, e.g. kdc.example.com", true,
			func(s *State) string { return s.Domain }, func(s *State, v string) { s.Domain = v }, clusterinit.ValidateDomainField).key("DOMAIN"),
		txt("basics.node-ip", "Basics", "Node external IP", "public IP the wildcard DNS points at", true,
			func(s *State) string { return s.NodeIP }, func(s *State, v string) { s.NodeIP = v }, clusterinit.ValidateNodeIPField).key("NODE_EXTERNAL_IP"),
		txt("basics.ssh-host", "Basics", "SSH host", "user@host — enables NAT detection (empty if the node has its public IP bound)", false,
			func(s *State) string { return s.SSHHost }, func(s *State, v string) { s.SSHHost = v }, nil).key(clusterinit.KeySSHHost),
		txt("basics.email", "Basics", "Operator email", "cert-manager / Let's Encrypt", true,
			func(s *State) string { return s.Email }, func(s *State, v string) { s.Email = v }, clusterinit.ValidateEmailField).key("EMAIL"),
		sel("basics.installation-kind", "Basics", "Installation kind", "kube-dc or CloudSigma; CloudSigma keeps managed services off", []string{"kube-dc", "cloudsigma"},
			func(s *State) string { return s.InstallationKind }, func(s *State, v string) { s.InstallationKind = v }).key(clusterinit.InitPrefix + "INSTALLATION_KIND"),
		sel("basics.mode", "Basics", "Mode", "install (fresh) / adopt (existing overlay) / resume", []string{"install", "adopt", "resume"},
			func(s *State) string { return s.Mode }, func(s *State, v string) { s.Mode = v }).key(clusterinit.KeyMode),

		// --- Fleet ---
		sel("fleet.fleet-mode", "Fleet", "Fleet mode", "how the CLI relates to the fleet repo", []string{"existing-fleet", "new-repo", "existing-repo"},
			func(s *State) string { return s.FleetMode }, func(s *State, v string) { s.FleetMode = v }).key(clusterinit.KeyFleetMode),
		txt("fleet.repo", "Fleet", "Fleet repo path", "local checkout (empty = $KUBE_DC_FLEET / ~/.kube-dc/fleet)", false,
			func(s *State) string { return s.Repo }, func(s *State, v string) { s.Repo = v }, nil).key(clusterinit.KeyRepo),
		sel("fleet.provider", "Fleet", "Git provider", "provider for credentials and Flux bootstrap", []string{"github", "gitlab"},
			func(s *State) string { return s.Provider }, func(s *State, v string) { s.Provider = v }).key(clusterinit.KeyProvider),
		txt("fleet.provider-host", "Fleet", "Git provider host", "Optional hostname and HTTPS port for a private Git service. TLS verification stays enabled.", false,
			func(s *State) string { return s.ProviderHost }, func(s *State, v string) { s.ProviderHost = v },
			func(v string) error {
				_, err := clusterinit.ResolveProviderHost(clusterinit.ProviderGitLab, v)
				return err
			}).key(clusterinit.KeyProviderHost),
		txt("fleet.owner", "Fleet", "Owner / group", "token resolves via gh/glab auth", false,
			func(s *State) string { return s.Owner }, func(s *State, v string) { s.Owner = v }, nil).with(isNewRepo).key(clusterinit.KeyGitHubOwner),
		txt("fleet.repo-name", "Fleet", "Repo name", "new fleet repo name", false,
			func(s *State) string { return s.RepoName }, func(s *State, v string) { s.RepoName = v }, nil).with(isNewRepo).key(clusterinit.KeyGitHubRepo),

		// --- Network ---
		sel("network.preset", "Network", "Preset", "network topology", []string{"cloud-vlan", "cloud+public-vlan", "internal-only", "custom"},
			func(s *State) string { return s.Preset }, func(s *State, v string) { s.Preset = v }).key(clusterinit.KeyPreset),
		txt("network.net-vlan-id", "Network", "EXT_NET_VLAN_ID", "provider VLAN id (0 if none)", false,
			func(s *State) string { return s.NetVLANID }, func(s *State, v string) { s.NetVLANID = v }, nil).key(set("EXT_NET_VLAN_ID")),
		txt("network.net-interface", "Network", "EXT_NET_INTERFACE", "default trunk NIC, e.g. bond0 / enp1s0", false,
			func(s *State) string { return s.NetInterface }, func(s *State, v string) { s.NetInterface = v }, nil).key(set("EXT_NET_INTERFACE")),
		txt("network.node-nics", "Network", "Per-node NIC overrides", "NODE=IFACE comma list, e.g. master-3=eno1", false,
			func(s *State) string { return s.NodeNICs }, func(s *State, v string) { s.NodeNICs = v }, nil).key(clusterinit.KeyNodeNICs),
		txt("network.kube-ovn-master-nodes", "Network", "KUBE_OVN_MASTER_NODES", "control-plane INTERNAL IP(s), comma-separated — required; OVN_DB_IPS is derived", true,
			func(s *State) string { return s.KubeOVNMasterNodes }, func(s *State, v string) { s.KubeOVNMasterNodes = v }, nil).key(set("KUBE_OVN_MASTER_NODES")),
		txt("network.gw-nodes", "Network", "Gateway nodes", "KUBE_OVN_GW_NODES — OVN external-gateway node names, comma-separated (empty = default)", false,
			func(s *State) string { return s.GWNodes }, func(s *State, v string) { s.GWNodes = v }, nil).key(set("KUBE_OVN_GW_NODES")),
		txt("network.ingress-nodes", "Network", "Ingress nodes", "which machines bind :80/:443 — comma-separated (EMPTY IS RECOMMENDED: the gateway nodes are used, the only set that can announce a VIP)", false,
			func(s *State) string { return s.IngressNodes }, func(s *State, v string) { s.IngressNodes = v }, nil).key(clusterinit.KeyIngressNodes),
		txt("network.gw-type", "Network", "Gateway type", "KUBE_OVN_GW_TYPE — centralized | distributed (empty = fleet default)", false,
			func(s *State) string { return s.GWType }, func(s *State, v string) { s.GWType = v }, nil).key(set("KUBE_OVN_GW_TYPE")),
		txt("network.pub-vlan-id", "Network", "EXT_PUBLIC_VLAN_ID", "public VLAN id", false,
			func(s *State) string { return s.PubVLANID }, func(s *State, v string) { s.PubVLANID = v }, nil).with(isPublic).key(set("EXT_PUBLIC_VLAN_ID")),
		txt("network.pub-cidr", "Network", "EXT_PUBLIC_CIDR", "e.g. 203.0.113.48/29", false,
			func(s *State) string { return s.PubCIDR }, func(s *State, v string) { s.PubCIDR = v }, nil).with(isPublic).key(set("EXT_PUBLIC_CIDR")),
		txt("network.pub-gateway", "Network", "EXT_PUBLIC_GATEWAY", "public gateway IP", false,
			func(s *State) string { return s.PubGateway }, func(s *State, v string) { s.PubGateway = v }, nil).with(isPublic).key(set("EXT_PUBLIC_GATEWAY")),
		txt("network.pub-exclude-1", "Network", "EXT_PUBLIC_EXCLUDE_IPS_1", "reserved IP or start..end range", true,
			func(s *State) string { return s.PubExclude1 }, func(s *State, v string) { s.PubExclude1 = v }, nil).with(isPublic).key(set("EXT_PUBLIC_EXCLUDE_IPS_1")),
		txt("network.pub-exclude-2", "Network", "EXT_PUBLIC_EXCLUDE_IPS_2", "second reserved IP or start..end range", true,
			func(s *State) string { return s.PubExclude2 }, func(s *State, v string) { s.PubExclude2 = v }, nil).with(isPublic).key(set("EXT_PUBLIC_EXCLUDE_IPS_2")),
		// THE front-door question. Asked before the VIP details, because the
		// answer decides whether those details apply at all.
		sel("network.ingress-address-layer", "Network", "Front door", "who owns the address users dial: none = the ingress nodes' own IPs (no MetalLB); metallb-l2 = floating VIP via ARP; metallb-bgp = floating VIP via BGP",
			[]string{"none", "metallb-l2", "metallb-bgp"},
			func(s *State) string { return s.IngressAddressLayer },
			func(s *State, v string) { s.IngressAddressLayer = v }).key("INGRESS_ADDRESS_LAYER"),
		sel("network.metallb-mode", "Network", "MetalLB mode", "L2 ARP/GARP or BGP routed announcement", []string{"l2", "bgp"},
			func(s *State) string { return s.MetalLBMode }, func(s *State, v string) { s.MetalLBMode = v }).with(isVIPLayer).key(set("METALLB_MODE")),
		txt("network.metallb-vip", "Network", "MetalLB VIP", "dedicated IPv4 address for the Envoy front door", true,
			func(s *State) string { return s.MetalLBVIP }, func(s *State, v string) { s.MetalLBVIP = v }, nil).with(isVIPLayer).key(set("METALLB_FLOATING_IP")),
		txt("network.metallb-interface", "Network", "MetalLB L2 interface", "node NIC/bridge carrying the VIP segment", true,
			func(s *State) string { return s.MetalLBInterface }, func(s *State, v string) { s.MetalLBInterface = v }, nil).with(isL2).key(set("METALLB_INTERFACE")),
		txt("network.metallb-local-asn", "Network", "BGP local ASN", "METALLB_BGP_LOCAL_ASN", true,
			func(s *State) string { return s.MetalLBLocalASN }, func(s *State, v string) { s.MetalLBLocalASN = v }, nil).with(isBGP).key(set("METALLB_BGP_LOCAL_ASN")),
		txt("network.metallb-peer-asn", "Network", "BGP peer ASN", "METALLB_BGP_PEER_ASN", true,
			func(s *State) string { return s.MetalLBPeerASN }, func(s *State, v string) { s.MetalLBPeerASN = v }, nil).with(isBGP).key(set("METALLB_BGP_PEER_ASN")),
		txt("network.metallb-peer-address", "Network", "BGP peer address", "router IPv4 address reachable from speakers", true,
			func(s *State) string { return s.MetalLBPeerAddress }, func(s *State, v string) { s.MetalLBPeerAddress = v }, nil).with(isBGP).key(set("METALLB_BGP_PEER_ADDRESS")),
		txt("network.metallb-peer-port", "Network", "BGP peer port", "empty = MetalLB default 179", false,
			func(s *State) string { return s.MetalLBPeerPort }, func(s *State, v string) { s.MetalLBPeerPort = v }, nil).with(isBGP).key(set("METALLB_BGP_PEER_PORT")),
		txt("network.metallb-hold-time", "Network", "BGP hold time", "empty = default; otherwise 0 or 3..65535 whole seconds", false,
			func(s *State) string { return s.MetalLBHoldTime }, func(s *State, v string) { s.MetalLBHoldTime = v }, nil).with(isBGP).key(set("METALLB_BGP_HOLD_TIME")),

		// --- Certificates ---
		// These inputs have no State field of their own: they are the same
		// environment keys the "Environment settings" editor writes, so Apply,
		// --save-config and the equivalent-flags line treat them identically.
		Field{ID: "certificates.tls-mode", Section: "Certificates", Label: "TLS mode", Desc: "acme = HTTP-01 via the Gateway (public DNS and port 80); acme-dns01-* = DNS-01 for private or VPN-only clusters; byo-wildcard = your own *.<domain> certificate",
			Kind:    KindSelect,
			Options: values(clusterinit.TLSModeACME, clusterinit.TLSModeACMEDNS01Route53, clusterinit.TLSModeACMEDNS01Cloudflare, clusterinit.TLSModeBYOWildcard),
			Get:     func(s *State) string { return s.TLSMode() },
			Set:     assign(func(s *State, v string) { s.SetTLSMode(v) })},
		txt("certificates.tls-cert", "Certificates", "Wildcard certificate file", "PEM chain for *.<domain>; committed SOPS-encrypted", true,
			retainedGet(KeyTLSCert), retainedSet(KeyTLSCert), ValidateCredentialFile).with(tlsModeIs(clusterinit.TLSModeBYOWildcard)).key(KeyTLSCert),
		txt("certificates.tls-key", "Certificates", "Wildcard key file", "PEM private key for that certificate; committed SOPS-encrypted", true,
			retainedGet(KeyTLSKey), retainedSet(KeyTLSKey), ValidateCredentialFile).with(tlsModeIs(clusterinit.TLSModeBYOWildcard)).key(KeyTLSKey),
		txt("certificates.trusted-ca-bundle", "Certificates", "Private CA bundle file", "PEM CA that signed a certificate browsers and Pods do not already trust (empty = public CA)", false,
			retainedGet(KeyTrustedCA), retainedSet(KeyTrustedCA), ValidateCredentialFile).key(KeyTrustedCA),
		txt("certificates.dns01-route53-zone-id", "Certificates", "Route53 hosted zone ID", "Z…; the DNS-01 solver writes challenge records here", true,
			retainedGet(KeyRoute53Zone), retainedSet(KeyRoute53Zone), nil).with(tlsModeIs(clusterinit.TLSModeACMEDNS01Route53)).key(KeyRoute53Zone),
		txt("certificates.dns01-route53-region", "Certificates", "Route53 region", "empty = us-east-1", false,
			retainedGet(KeyRoute53Region), retainedSet(KeyRoute53Region), nil).with(tlsModeIs(clusterinit.TLSModeACMEDNS01Route53)).key(KeyRoute53Region),
		txt("certificates.dns01-route53-access-key-id", "Certificates", "Route53 access key ID", "IAM key limited to that zone", true,
			retainedGet(KeyRoute53AccessKey), retainedSet(KeyRoute53AccessKey), nil).with(tlsModeIs(clusterinit.TLSModeACMEDNS01Route53)).key(KeyRoute53AccessKey),
		txt("certificates.dns01-route53-secret-key-file", "Certificates", "Route53 secret key file", "file holding the secret key (or set KUBE_DC_DNS01_ROUTE53_SECRET_KEY)", false,
			retainedGet(KeyRoute53SecretFile), retainedSet(KeyRoute53SecretFile), ValidateCredentialFile).with(tlsModeIs(clusterinit.TLSModeACMEDNS01Route53)).key(KeyRoute53SecretFile),
		txt("certificates.dns01-cloudflare-zone", "Certificates", "Cloudflare zone", "apex zone the token is scoped to; with acme, setting it adds DNS-01 for the wildcard only", false,
			retainedGet(KeyCloudflareZone), retainedSet(KeyCloudflareZone), nil).with(cloudflareRows).key(KeyCloudflareZone),
		txt("certificates.dns01-cloudflare-api-token-file", "Certificates", "Cloudflare API token file", "file holding a Zone:DNS:Edit token (or set KUBE_DC_DNS01_CLOUDFLARE_API_TOKEN)", false,
			retainedGet(KeyCloudflareTokenFile), retainedSet(KeyCloudflareTokenFile), ValidateCredentialFile).with(cloudflareRows).key(KeyCloudflareTokenFile),

		// --- Object storage ---
		sel("storage.os-mode", "Storage", "Object storage", "Required for metrics, logs, tenant buckets, and backups. Inspect hosts to choose a layout.", []string{"rook-ceph-multi-node", "rook-ceph-local", "rook-ceph-pvc"},
			func(s *State) string { return s.OSMode }, func(s *State, v string) { s.OSMode = v }).key("OBJECT_STORAGE_MODE"),
		txt("storage.osd-node", "Storage", "OSD node", "node hosting the OSD", false,
			func(s *State) string { return s.OSDNode }, func(s *State, v string) { s.OSDNode = v }, clusterinit.ValidateK8sNodeNameField).with(osIs("rook-ceph-local")).key("CEPH_LOCAL_OSD_NODE"),
		txt("storage.osd-size-gb", "Storage", "Backing file size (GiB)", "Only for file-backed storage. A raw disk needs no backing file.", false,
			func(s *State) string { return s.OSDSizeGB }, func(s *State, v string) { s.OSDSizeGB = v }, validateOptionalInt).with(osIs("rook-ceph-local")).key("CEPH_LOCAL_OSD_SIZE_GB"),
		txt("storage.osd-device", "Storage", "OSD device", "A checked raw disk, or loop0 for an evaluation backing file.", false,
			func(s *State) string { return s.OSDDevice }, func(s *State, v string) { s.OSDDevice = v }, clusterinit.ValidateDeviceNameField).with(osIs("rook-ceph-local")).key("CEPH_LOCAL_OSD_DEVICE"),
		txt("storage.ceph-mon-nodes", "Storage", "Monitor nodes", "Comma-separated host names. Empty uses the storage topology default.", false,
			func(s *State) string { return s.CephMonNodes }, func(s *State, v string) { s.CephMonNodes = v }, nil).with(osIs("rook-ceph-multi-node")).key(set("CEPH_MON_NODES")),
		txt("storage.storage-class", "Storage", "StorageClass", "backing SC for OSD PVCs", false,
			func(s *State) string { return s.StorageClass }, func(s *State, v string) { s.StorageClass = v }, clusterinit.ValidateStorageClassField).with(osIs("rook-ceph-pvc")).key("CEPH_OSD_STORAGE_CLASS"),
		txt("storage.ceph-osd-count", "Storage", "OSD count", "number of PVC-backed OSDs (empty = fleet default)", false,
			func(s *State) string { return s.CephOSDCount }, func(s *State, v string) { s.CephOSDCount = v }, validateOptionalInt).with(osIs("rook-ceph-pvc")).key("CEPH_OSD_COUNT"),
		txt("storage.ceph-osd-volume-size", "Storage", "OSD volume size (GB)", "size of each PVC-backed OSD (empty = fleet default)", false,
			func(s *State) string { return s.CephOSDVolumeSize }, func(s *State, v string) { s.CephOSDVolumeSize = v }, validateOptionalInt).with(osIs("rook-ceph-pvc")).key("CEPH_OSD_VOLUME_SIZE_GB"),
		txt("storage.ceph-replication-size", "Storage", "Data copies", "Default: one on a single storage server, two on two or more servers.", false,
			func(s *State) string { return s.StorageReplication() }, func(s *State, v string) { s.CephReplicationSize = v }, validateOptionalInt).with(func(s *State) bool {
			return s.OSMode == string(clusterinit.RookCephMultiNode) || s.OSMode == string(clusterinit.RookCephPVC)
		}).key(set("CEPH_REPLICATION_SIZE")),
		toggle("storage.disabled-consent", "Storage", "Object storage DISABLED consent", "REQUIRED to proceed with disabled (no metrics/logs storage)",
			func(s *State) bool { return s.DisabledConsent }, func(s *State, v bool) { s.DisabledConsent = v }).with(osIs("disabled")),
		sel("storage.managed-services", "Storage", "Managed services", "auto enables the selected release catalog when storage and budget qualify", []string{"auto", "on", "off"},
			func(s *State) string { return s.ManagedServicesMode }, func(s *State, v string) { s.ManagedServicesMode = v }).key(clusterinit.InitPrefix + "MANAGED_SERVICES"),
		txt("storage.services-database-class", "Storage", "Services database class", "optional expandable block StorageClass; derived when possible", false,
			func(s *State) string { return s.ServicesDatabaseClass }, func(s *State, v string) { s.ServicesDatabaseClass = v }, nil).key(clusterinit.InitPrefix + "SERVICES_DATABASE_CLASS"),
		txt("storage.services-storage-budget", "Storage", "Services storage budget", "optional bounded quantity, e.g. 100Gi", false,
			func(s *State) string { return s.ServicesStorageBudget }, func(s *State, v string) { s.ServicesStorageBudget = v }, nil).key(clusterinit.InitPrefix + "SERVICES_STORAGE_BUDGET"),
		txt("storage.services-ha-storage-class", "Storage", "Services HA local class", "optional local-path class; requires at least three hosts", false,
			func(s *State) string { return s.ServicesHAStorageClass }, func(s *State, v string) { s.ServicesHAStorageClass = v }, nil).key(clusterinit.InitPrefix + "SERVICES_HA_STORAGE_CLASS"),
		txt("storage.services-ha-storage-budget", "Storage", "Services HA logical budget", "allocation quantity, e.g. 128Gi; does not limit the directory", false,
			func(s *State) string { return s.ServicesHAStorageBudget }, func(s *State, v string) { s.ServicesHAStorageBudget = v }, nil).key(clusterinit.InitPrefix + "SERVICES_HA_STORAGE_BUDGET"),
		txt("storage.services-egress-probes", "Storage", "Services egress probes", "comma-separated HTTPS URLs of stable public endpoints; default ghcr.io, Docker Hub, Google", false,
			func(s *State) string { return s.ServicesEgressProbes }, func(s *State, v string) { s.ServicesEgressProbes = v }, nil).key(clusterinit.KeyServicesEgressProbes),

		sel("storage.vm-storage-mode", "Storage", "VM root disk", "Auto prepares Block images with KubeVirt on Ceph or a qualified external CSI profile",
			[]string{"auto", "local", "shared-rbd", "shared-rbd-live-migration"},
			func(s *State) string { return s.VMStorageMode }, func(s *State, v string) { s.VMStorageMode = v }).with(func(s *State) bool {
			return s.preparedVMStorageAvailable()
		}).key(clusterinit.KeyVMStorageMode),

		// --- Accelerators ---
		sel("accelerators.gpu-platform", "Accelerators", "GPU platform", "disabled / inventory only / install products", []string{"disabled", "detect-only", "enabled"},
			func(s *State) string { return s.GPUPlatform }, func(s *State, v string) { s.GPUPlatform = v }),
		sel("accelerators.gpu-driver-source", "Accelerators", "Driver source", "GPU Operator or an already managed host driver", []string{"gpu-operator", "preinstalled"},
			func(s *State) string { return s.GPUDriverSource }, func(s *State, v string) { s.GPUDriverSource = v }).with(gpuConfigured).key("GPU_DRIVER_SOURCE"),
		txt("accelerators.gpu-operator-version", "Accelerators", "GPU Operator version", "qualified chart pin", false,
			func(s *State) string { return s.GPUOperatorVersion }, func(s *State, v string) { s.GPUOperatorVersion = v }, nil).with(func(s *State) bool { return gpuConfigured(s) && s.GPUDriverSource == "gpu-operator" }).key("GPU_OPERATOR_VERSION"),
		txt("accelerators.nvidia-driver-version", "Accelerators", "NVIDIA driver version", "qualified branch; upgrades require a canary", false,
			func(s *State) string { return s.NVIDIADriverVersion }, func(s *State, v string) { s.NVIDIADriverVersion = v }, nil).with(gpuConfigured).key("NVIDIA_DRIVER_VERSION"),
		txt("accelerators.nvidia-toolkit-version", "Accelerators", "Toolkit version", "qualified container-toolkit pin", false,
			func(s *State) string { return s.NVIDIAToolkitVersion }, func(s *State, v string) { s.NVIDIAToolkitVersion = v }, nil).with(gpuConfigured).key("NVIDIA_TOOLKIT_VERSION"),
		txt("accelerators.gpu-node-modes", "Accelerators", "Node mode assignments", "NODE is also the default ~/.ssh/config alias; CLI --gpu-ssh-host-map overrides it", false,
			func(s *State) string { return s.GPUNodeModes }, func(s *State, v string) { s.GPUNodeModes = v }, validateGPUNodeModesField).with(gpuEnabled),
		txt("accelerators.gpu-profiles", "Accelerators", "Enabled profile IDs", "stable IDs, comma-separated; no PCI/resource names", false,
			func(s *State) string { return s.GPUProfiles }, func(s *State, v string) { s.GPUProfiles = v }, nil).with(gpuEnabled),
		toggle("accelerators.hami-enabled", "Accelerators", "Shared GPU runtime", "required when any node uses pod-hami",
			func(s *State) bool { return s.HAMiEnabled }, func(s *State, v bool) { s.HAMiEnabled = v }).with(hamiSelected),
		txt("accelerators.hami-version", "Accelerators", "Shared GPU version", "qualified runtime chart pin", false,
			func(s *State) string { return s.HAMiVersion }, func(s *State, v string) { s.HAMiVersion = v }, nil).with(hamiSelected),
		txt("accelerators.hami-scheduler-version", "Accelerators", "Scheduler version", "must match the cluster Kubernetes minor", false,
			func(s *State) string { return s.HAMiSchedulerVersion }, func(s *State, v string) { s.HAMiSchedulerVersion = v }, nil).with(hamiSelected),
		toggle("accelerators.vgpu-secret-ready", "Accelerators", "vGPU secrets ready", "readiness only; license/private registry values stay encrypted in SOPS",
			func(s *State) bool { return s.VGPUSecretReady }, func(s *State, v bool) { s.VGPUSecretReady = v }).with(vgpuSelected).key(clusterinit.KeyVGPUSecretReady),
		toggle("accelerators.allow-unassigned-gpus", "Accelerators", "Allow unassigned GPUs", "required for detect-only; creates no product or entitlement",
			func(s *State) bool { return s.AllowUnassignedGPUs }, func(s *State, v bool) { s.AllowUnassignedGPUs = v }).with(func(s *State) bool { return s.GPUPlatform == "detect-only" }).key(clusterinit.KeyGPUAllowUnassigned),

		// --- Adopt (only in adopt mode) ---
		toggle("adopt.allow-unpinned-adopt", "Adopt", "Bypass version-pin gate", "RISKY — proceed unpinned (default: pin first)",
			func(s *State) bool { return s.AllowUnpinnedAdopt }, func(s *State, v bool) { s.AllowUnpinnedAdopt = v }).with(isAdopt).key(clusterinit.KeyAllowUnpin),

		// --- Gates ---
		toggle("gates.allow-dns-not-ready", "Gates", "Allow DNS not ready", "proceed even if wildcard DNS isn't wired (certs stay Pending)",
			func(s *State) bool { return s.AllowDNSNotReady }, func(s *State, v bool) { s.AllowDNSNotReady = v }).key(clusterinit.KeyAllowDNS),
		toggle("gates.allow-no-kubevirt-eligible", "Gates", "Allow node without /dev/kvm", "proceed when no node exposes /dev/kvm (nested/cloud VMs); VM workloads (KubeVirt / managed-K8s) won't schedule until one does",
			func(s *State) bool { return s.AllowNoKubevirtEligible }, func(s *State, v bool) { s.AllowNoKubevirtEligible = v }).key(clusterinit.KeyAllowNoKVM),
	}
	count := 3
	if len(states) > 0 && states[0] != nil {
		count = max(1, min(clusterinit.MaxCephSlots, len(states[0].CephNodes)+1))
	}
	var mappings []Field
	for i := 0; i < count; i++ {
		index := i
		mappings = append(mappings, txt(fmt.Sprintf("storage.ceph-node-%d", index+1), "Storage", fmt.Sprintf("Ceph node %d", index+1), "NODE=DEVICE; leave empty to exclude this node", false, func(s *State) string {
			if index >= len(s.CephNodes) {
				return ""
			}
			return s.CephNodes[index]
		}, func(s *State, v string) {
			for len(s.CephNodes) <= index {
				s.CephNodes = append(s.CephNodes, "")
			}
			s.CephNodes[index] = v
		}, clusterinit.ValidateNodeDevicePairField).with(osIs("rook-ceph-multi-node")))
	}
	for i, f := range fields {
		if f.Section == "Storage" && f.Label == "Monitor nodes" {
			fields = append(fields[:i], append(mappings, fields[i:]...)...)
			break
		}
	}
	return fields
}

func validateGPUNodeModesField(s string) error {
	_, err := clusterinit.ParseGPUNodeModes([]string{s})
	return err
}
