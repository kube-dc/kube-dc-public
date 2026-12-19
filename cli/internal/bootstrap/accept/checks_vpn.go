package accept

import (
	"context"
	"fmt"
	"net"
	"sort"
	"strings"
)

// The platform's VPN edge, as `kube-dc bootstrap init --vpn` scaffolds it
// (fleet platform/vpn-edge): the internal Organization and its one Project,
// and the EIp every Shared gateway takes a port on.
const (
	vpnEdgeKustomization = "vpn-edge"
	vpnEdgeOrganization  = "platform-vpn"
	vpnEdgeProject       = "edge"
	vpnEdgeNamespace     = vpnEdgeOrganization + "-" + vpnEdgeProject
	vpnSharedEIP         = "vpn-shared"
	vpnAdvertisedHostKey = "VPN_ADVERTISED_HOST"
	vpnNetworkTypeKey    = "VPN_SHARED_NETWORK_TYPE"
	// vpnSharedPorts is the chart default of vpn.shared.portRange.
	vpnSharedPorts = "51820-52819"
	// vpnWildcardProbe is a label no operator creates. A wildcard record
	// answers for it as it does for any other name under the same parent.
	vpnWildcardProbe = "kube-dc-accept-no-such-name"
)

// checkVPNSharedAddress verifies what no convergence signal says in one place:
// that Shared VPN gateways have an address to hand out, and that the name the
// profiles carry leads to it.
//
// Flux reports the two vpn-edge Kustomizations Ready on the same facts, but it
// cannot see the name. An installation's wildcard record answers for every
// name under the domain with the front door's address, so vpn.<domain> looks
// resolvable while it sends every device to the wrong address; the tunnel then
// never comes up, with nothing failing on the cluster.
//
// A name that does not resolve, or that has the address among other answers,
// fails the verdict. A name that leads to another address is reported as a
// failure that leaves the verdict alone: a firewall that translates the
// address gives the same picture, and this check cannot see one.
func checkVPNSharedAddress(ctx context.Context, o Options) Check {
	const name = "vpn/shared-address"
	layers, err := o.K8s.ListResourceObjects(ctx, "kustomize.toolkit.fluxcd.io", "v1", "kustomizations", "flux-system")
	if err != nil {
		return Check{Name: name, Outcome: Skipped,
			Detail: fmt.Sprintf("cannot list Flux Kustomizations: %v", err)}
	}
	if namespacedObject(layers, "flux-system", vpnEdgeKustomization) == nil {
		return Check{Name: name, Outcome: Skipped,
			Detail: "VPN access is not set up by the installer (no " + vpnEdgeKustomization + " Kustomization); expected without --vpn"}
	}

	projects, err := o.K8s.ListResourceObjects(ctx, "kube-dc.com", "v1", "projects", vpnEdgeOrganization)
	if err != nil {
		return Check{Name: name, Required: true, Outcome: Skipped,
			Detail: fmt.Sprintf("cannot list Projects in %s: %v", vpnEdgeOrganization, err)}
	}
	project := namespacedObject(projects, vpnEdgeOrganization, vpnEdgeProject)
	edge := vpnEdgeOrganization + "/" + vpnEdgeProject
	if project == nil {
		return Check{Name: name, Required: true, Outcome: Fail,
			Detail: "the VPN edge Project " + edge + " does not exist: Shared VPN gateways have no address",
			Fix:    "flux get kustomization " + vpnEdgeKustomization + " -n flux-system; kubectl -n " + vpnEdgeOrganization + " get organization,project",
		}
	}
	if !nestedBool(project, "status", "ready") {
		return Check{Name: name, Required: true, Outcome: Fail,
			Detail: "the VPN edge Project " + edge + " is not Ready: Shared VPN gateways have no address",
			Fix:    "kubectl -n " + vpnEdgeOrganization + " get project " + vpnEdgeProject + " -o yaml (status.conditions names the step that failed)",
		}
	}

	eips, err := o.K8s.ListResourceObjects(ctx, "kube-dc.com", "v1", "eips", vpnEdgeNamespace)
	if err != nil {
		return Check{Name: name, Required: true, Outcome: Skipped,
			Detail: fmt.Sprintf("cannot list EIps in %s: %v", vpnEdgeNamespace, err)}
	}
	eip := namespacedObject(eips, vpnEdgeNamespace, vpnSharedEIP)
	if eip == nil {
		return Check{Name: name, Required: true, Outcome: Fail,
			Detail: "the shared VPN address (EIp " + vpnEdgeNamespace + "/" + vpnSharedEIP + ") does not exist",
			Fix:    "flux get kustomization vpn-edge-address -n flux-system",
		}
	}
	network := nestedString(eip, "spec", "externalNetworkType")
	address := nestedString(eip, "status", "ipAddress")
	// The EIp refuses a change of its network, so an edit of the key leaves
	// the address on the old network and the vpn-edge-address layer failing
	// to apply. Said before the address checks: the address is not the one
	// the configuration asks for.
	if declared, _ := o.K8s.GetConfigMapData(ctx, "flux-system", "cluster-config", vpnNetworkTypeKey); strings.TrimSpace(declared) != "" && strings.TrimSpace(declared) != network {
		return Check{Name: name, Required: true, Outcome: Fail,
			Detail: fmt.Sprintf("%s=%s, and the shared VPN address (EIp %s/%s) is on the %s network: the network of an EIp that exists cannot change",
				vpnNetworkTypeKey, strings.TrimSpace(declared), vpnEdgeNamespace, vpnSharedEIP, network),
			Fix: "set " + vpnNetworkTypeKey + "=" + network + " in cluster-config.env to keep the address; or, to move it, " +
				"kubectl -n " + vpnEdgeNamespace + " delete eip " + vpnSharedEIP + " (Flux makes it again on the new network; the address changes, so every Shared profile must be issued again)",
		}
	}
	if address == "" {
		return Check{Name: name, Required: true, Outcome: Fail,
			Detail: fmt.Sprintf("the shared VPN address (EIp %s/%s, %s network) has no address yet", vpnEdgeNamespace, vpnSharedEIP, network),
			Fix: "kubectl -n " + vpnEdgeNamespace + " describe eip " + vpnSharedEIP + " — the " + network + " address pool may be empty" + vpnPoolNeed(network) + "; " +
				"free an address or widen the pool (the network type of an existing EIp cannot change)",
		}
	}

	reach := "open UDP " + vpnSharedPorts + " to it"
	if network != "public" {
		reach = "it is a private address: a firewall must forward UDP " + vpnSharedPorts + " to it for devices outside"
	}
	host, _ := o.K8s.GetConfigMapData(ctx, "flux-system", "cluster-config", vpnAdvertisedHostKey)
	host = strings.TrimSpace(host)
	if host == "" {
		return Check{Name: name, Required: true, Outcome: Pass,
			Detail: fmt.Sprintf("shared VPN address %s (%s network); Shared profiles carry the address; %s", address, network, reach)}
	}
	if net.ParseIP(host) != nil {
		return Check{Name: name, Required: true, Outcome: Pass,
			Detail: fmt.Sprintf("shared VPN address %s (%s network); Shared profiles carry %s; %s", address, network, host, reach)}
	}
	lookup := o.lookupHost
	if lookup == nil {
		lookup = net.DefaultResolver.LookupHost
	}
	lookupCtx, cancel := context.WithTimeout(ctx, o.HTTPTimeout)
	defer cancel()
	answers, err := lookup(lookupCtx, host)
	if err != nil || len(answers) == 0 {
		return Check{Name: name, Required: true, Outcome: Fail,
			Detail: fmt.Sprintf("%s=%s does not resolve (%v): every Shared profile names it", vpnAdvertisedHostKey, host, err),
			Fix:    vpnHostFix(host, address, network, false),
		}
	}
	sort.Strings(answers)
	resolved := strings.Join(answers, ", ")
	if len(answers) == 1 && answers[0] == address {
		return Check{Name: name, Required: true, Outcome: Pass,
			Detail: fmt.Sprintf("shared VPN address %s (%s network); Shared profiles carry %s, which resolves to it; %s", address, network, host, reach)}
	}
	// A name that leads elsewhere is right in one case only: a firewall at
	// that address forwards the VPN ports to the shared address. This check
	// cannot see a firewall, so it reports and leaves the verdict alone.
	wildcard := ""
	if _, parent, ok := strings.Cut(host, "."); ok {
		probe := vpnWildcardProbe + "." + parent
		if other, probeErr := lookup(lookupCtx, probe); probeErr == nil && len(other) > 0 {
			sort.Strings(other)
			if strings.Join(other, ", ") == resolved {
				wildcard = fmt.Sprintf("; %s, a name nobody created, gets the same answer, so the wildcard record *.%s is probably answering for it", probe, parent)
			}
		}
	}
	if network != "public" {
		return Check{Name: name, Required: true, Outcome: Pass,
			Detail: fmt.Sprintf("shared VPN address %s (%s network); Shared profiles carry %s (%s), not checked against the address: it must be the firewall that forwards the ports%s; %s",
				address, network, host, resolved, wildcard, reach)}
	}
	for _, a := range answers {
		if a == address {
			return Check{Name: name, Required: true, Outcome: Fail,
				Detail: fmt.Sprintf("%s=%s resolves to %s: devices that get an answer other than the shared VPN address %s dial the wrong address", vpnAdvertisedHostKey, host, resolved, address),
				Fix:    "remove every DNS answer for " + host + " but the A record " + address + " (an AAAA record counts: the shared address is IPv4 only)",
			}
		}
	}
	return Check{Name: name, Outcome: Fail,
		Detail: fmt.Sprintf("%s=%s resolves to %s, not to the shared VPN address %s%s. Right only if a firewall at %s forwards UDP %s to %s; otherwise devices with a Shared profile dial the wrong address",
			vpnAdvertisedHostKey, host, resolved, address, wildcard, resolved, vpnSharedPorts, address),
		Fix: vpnHostFix(host, address, network, true),
	}
}

// namespacedObject returns the object of that namespace and name, or nil. The
// namespace is compared even after a namespaced list: a tenant may own a
// Project or an EIp of the same name.
func namespacedObject(objs []map[string]any, namespace, name string) map[string]any {
	for _, o := range objs {
		if nestedString(o, "metadata", "namespace") == namespace && nestedString(o, "metadata", "name") == name {
			return o
		}
	}
	return nil
}

// vpnPoolNeed says what the edge needs from a network other than the cloud
// one, where the edge Project's own gateway lives. The shared address is the
// address of the Project's router there, and the manager attaches a Project
// to a network only while that leaves the pool one address in reserve.
func vpnPoolNeed(network string) string {
	if network == "cloud" {
		return ""
	}
	return " (it needs two free addresses there: the shared address takes one, the pool keeps one in reserve)"
}

// vpnHostFix is the DNS record the advertised host needs. resolves says the
// name has an answer already, which a translating firewall can make right; a
// name with no answer needs a record in every case.
func vpnHostFix(host, address, network string, resolves bool) string {
	if network != "public" {
		return "add a DNS record for " + host + " that points at the firewall forwarding UDP " + vpnSharedPorts + " to " + address +
			", or empty " + vpnAdvertisedHostKey + " in cluster-config.env"
	}
	fix := "add one A record " + host + " -> " + address + " (the installation's wildcard record points at the front door, so a name under the domain needs its own record), " +
		"or empty " + vpnAdvertisedHostKey + " in cluster-config.env so profiles carry the address"
	if resolves {
		return "unless a firewall translates the address: " + fix
	}
	return fix
}
