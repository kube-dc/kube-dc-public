import {
  EnvoyGatewayDiagram,
  OvnLogicalNetworkDiagram,
  PhysicalNetworkDiagram,
} from '@site/src/components/Diagram/NetworkingArchitectureDiagrams';
import RoutedNetworkDiagram from '@site/src/components/Diagram/RoutedNetworkDiagram';

# Networking architecture

Kube-DC uses Kube-OVN for Project VPCs and external-address routing, Multus for additional interfaces, and Envoy Gateway for HTTP, HTTPS, and gRPC exposure.

## Quick navigation

| Section | Description |
|---------|-------------|
| [Network types](#external-network-types) | Cloud networks and public networks |
| [Physical network layer](#physical-network-layer) | VLANs and provider bridges |
| [OVN Architecture](#ovn-logical-network) | VPCs, subnets, routers |
| [Service exposure](#service-exposure) | LoadBalancers, Gateway Routes |
| [Datacenter VLAN attachment](#attach-a-project-to-a-datacenter-vlan) | How to put a Project on a datacenter VLAN |
| [Envoy Gateway](#envoy-gateway) | HTTP/HTTPS/gRPC routing |

---

## External network types

Kube-DC supports two external network types. Their CIDRs, VLANs, gateways, and
provider interfaces are installation-specific.

| Type | Default logical name | Address reachability | Typical use |
|---|---|---|---|
| **Cloud** | `ext-cloud` | Private datacenter or cloud fabric; normally not internet-routable from outside | Project gateways, private EIPs, private LoadBalancer Services |
| **Public** | `ext-public` | Internet-routable when the datacenter routes the pool | Public EIPs, FIPs, and LoadBalancer Services |

A Cloud address can still provide outbound internet access through the
datacenter gateway and Project SNAT. A Public address is not automatically safe
or exposed: routing, firewall policy, quota, and the workload listener still
apply.

:::note Example addresses
Examples in this guide use documentation ranges such as `198.51.100.0/24` and
sample private space. Replace them with the ranges configured in your Fleet
overlay. They are not Kube-DC defaults.
:::

## Physical network layer

Provider networks attach Kube-OVN to datacenter Layer 2 or routed segments.
Depending on the installation, a provider network can use a VLAN on a shared
trunk, a dedicated interface, or an existing OVS bridge.

<details data-github-only>
<summary>Diagram source for GitHub</summary>

```mermaid
flowchart LR
  accTitle: External provider network types
  accDescr: Optional private and public provider segments connect through Kube-OVN provider networks to external IP resources and Project workloads.
  Cloud[Optional private provider segment] --> Provider[Kube-OVN ProviderNetwork]
  Public[Optional public provider segment] --> Provider
  Provider --> OVS[OVS bridge on eligible nodes]
  OVS --> OVN[OVN logical routers]
```

</details>

<PhysicalNetworkDiagram />

The operator must ensure that every eligible node receives the expected VLANs
or routed segments. Kube-OVN and OVS own the logical attachment; do not assume a
Linux VLAN subinterface with a particular name will exist.

## OVN logical network

The management VPC hosts platform networking. Each Project receives a separate
VPC and workload subnet.

<details data-github-only>
<summary>Diagram source for GitHub</summary>

```mermaid
flowchart TB
  accTitle: Management and Project network isolation
  accDescr: The management VPC hosts platform services, while each Project has a separate VPC and workload subnet connected through controlled routing and egress.
  subgraph Management["Management VPC"]
    Platform[Platform Pods and Services]
    Cloud[ext-cloud, when configured]
    Public[ext-public, when configured]
  end

  subgraph Project["Project VPC"]
    Subnet[Project workload subnet<br/>spec.cidrBlock]
    Router[Project logical router]
    Workloads[Pods and VMs]
  end

  Workloads --> Subnet --> Router
  Router -->|default EIp and SNAT| Cloud
  Router -.->|optional public EIp, FIp, or Service| Public
```

</details>

<OvnLogicalNetworkDiagram />

The Project's `spec.cidrBlock` sets the workload subnet. It is optional. When
the creator omits it, the Project controller allocates the next free block from
the platform's Project CIDR pool and records it in `spec.cidrBlock`. For the pool
settings, see [Project lifecycle and resources](project-resources.md#project-cidr-allocation).
The Project's immutable `spec.egressNetworkType` selects the external network
used by its default gateway.

### Policy routing for secondary external networks

When a workload uses an EIP from a different external network than its
Project's default, Kube-DC programs source-based OVN logical-router policies so
reply traffic returns through the matching gateway. This is required for FIPs
and LoadBalancer Services on secondary provider networks.

The policy priorities are an implementation detail. Inspect the Project VPC and
the owning EIP or Service status when troubleshooting; do not reproduce these
routes manually.

## Service exposure

Choose an exposure method by protocol and reachability:

| Method | Protocols | Address behavior | Use when |
|---|---|---|---|
| Gateway route | HTTP, HTTPS, gRPC, and supported TLS routes | Shares the configured Envoy Gateway listener and hostname | The application has a hostname-based protocol and should use Gateway API routing or managed TLS |
| LoadBalancer Service | TCP or UDP | Uses the Project default EIP or a named EIP and an OVN load balancer | The application needs a direct port or non-HTTP protocol |
| FIP | IP protocols supported by the OVN NAT path | Maps one EIP to a VM interface or explicit internal IP | A single workload needs a stable 1:1 NAT address |

A Cloud address is reachable only through the configured private provider
network. A Public address is internet-routable only when the datacenter routes
the pool and applicable firewalls allow the traffic. The diagrams and resource
status cannot establish external reachability on their own.

### EIP resources

An `EIp` reserves an address from either the `cloud` or `public` external
network:

```yaml
apiVersion: kube-dc.com/v1
kind: EIp
metadata:
  name: application-address
  namespace: acme-production
spec:
  externalNetworkType: cloud
```

Omitting `externalNetworkType` uses the platform's configured EIP default. Set
it explicitly in operator examples when the network choice matters.

### FIP resources

A `FIp` creates 1:1 NAT from an EIP to either an explicit internal address or a
selected VM interface. The target retains its internal IP.

```yaml
apiVersion: kube-dc.com/v1
kind: FIp
metadata:
  name: application-fip
  namespace: acme-production
spec:
  ipAddress: 10.40.0.20
  eip: application-address
```

Use `vmTarget` instead of `ipAddress` when the controller should resolve a
KubeVirt VM interface.

### LoadBalancer Services

Kube-DC's Service controller binds a `type: LoadBalancer` Service to an EIP and
Kube-OVN programs the OVN load balancer. Select the address with one of these
annotations:

- `service.nlb.kube-dc.com/bind-on-default-gw-eip: "true"` uses the Project
  gateway EIP;
- `service.nlb.kube-dc.com/bind-on-eip: "<name>"` uses a named EIP.

The controller also maintains a companion `<service>-ext` headless Service and
Endpoints object for a stable cluster DNS name. That DNS record tracks the
external IP; it does **not** create cross-Project routing or authorize traffic.
The source Project still needs a reachable provider-network path and applicable
router-policy allow rules.

## Project network provisioning

When a Project is created:

1. the creator supplies `spec.egressNetworkType` and, optionally,
   `spec.cidrBlock`; when `spec.cidrBlock` is empty, the controller allocates
   a free block from the Project CIDR pool and writes it to the spec;
2. the controller creates a VPC, workload subnet, and default
   NetworkAttachmentDefinition;
3. the controller allocates the default gateway EIP and programs outbound SNAT;
4. VPC DNS and enabled ingress/egress router policies reconcile.

Project VPC CIDRs may overlap because the VPCs are separate. Choose
non-overlapping ranges when Projects may later be routed together, attached to
a shared underlay, or connected to the same external network.

```yaml
apiVersion: kube-dc.com/v1
kind: Project
metadata:
  name: production
  namespace: acme
spec:
  cidrBlock: 10.40.0.0/20
  egressNetworkType: cloud
```

A `public` Project additionally requires `allow_public_projects` and a
configured public external network. Creating an arbitrary namespace does not
run this workflow.

## Overlay and underlay networks

The default Project network is a Kube-OVN overlay VPC. It is independent of the
physical VLAN layout and supplies the Project's primary interface and default
route.

An underlay attachment connects an additional workload interface to a physical
broadcast domain. The physical network, address plan, and node cabling become
part of the isolation boundary. The Project's VPC policies do not isolate
traffic carried on that secondary underlay interface.

### Attach a Project to a datacenter VLAN

An operator declares a physical `FabricSegment` and allocates it to an
Organization. An Organization administrator can then bind the allocation to a
Project. Kube-DC publishes a generated NetworkAttachmentDefinition after the
segment and eligible nodes are ready.

- **Operators:** [Datacenter VLAN attachment](tenant-vlan-attachment.md)
- **Users:** [Datacenter VLANs](/cloud/datacenter-vlans)

### Attach a Project VPC to a routed network

A Routed Network gives the whole Project VPC destination-specific reachability
to approved external prefixes. Kube-DC operates redundant routing gateways and
BGP; the Project's normal Internet path remains separate.

<details data-github-only>
<summary>Diagram source for GitHub</summary>

```mermaid
flowchart LR
  W["Pods + VMs"] --> VPC["Project VPC router"]
  VPC --> GW["Two managed routing gateways"]
  GW <-->|"eBGP · Project CIDR + approved imports"| EDGE["External router / firewall"]
  EDGE --> REMOTE["Approved remote network<br/>198.51.100.0/24"]
  VPC -. "other destinations" .-> DEFAULT["Existing default gateway"] --> INTERNET["Internet · SNAT unchanged"]
```

</details>

<RoutedNetworkDiagram />

- **Operators:** [Routed networks](routed-networks.md)
- **Users:** [Routed networks](/cloud/routed-networks)

## Network security

- A dedicated Kube-OVN VPC and workload subnet provide the primary Project
  network boundary.
- Optional ingress and egress logical-router policies restrict traffic on
  shared cloud and public external networks.
- Kubernetes NetworkPolicy can provide additional application-level Pod
  controls, but no standard Project Role grants NetworkPolicy authoring.
- Datacenter VLAN attachments inherit the isolation and visibility of the
  physical segment.

See the [Security model](security-model.md) for router-policy behavior,
allowlists, admission controls, and residual risk.
For per-endpoint client IPv4 restrictions, see
[Qualify exposure source policies](exposure-source-policy.md).

## Envoy Gateway

Envoy Gateway provides hostname-based HTTP, HTTPS, gRPC, and supported TLS
routing for Services. Fleet and the chart own the Gateway, listener addresses,
routes for platform services, and certificate configuration.

<details data-github-only>
<summary>Diagram source for GitHub</summary>

```mermaid
flowchart LR
  accTitle: Envoy Gateway request flow
  accDescr: A client reaches an Envoy Gateway listener, which matches a Gateway API route and forwards the request through a Kubernetes Service to a Project workload.
  Client[Client] -->|DNS and reachable provider path| Listener[Envoy Gateway listener]
  Listener -->|hostname and route match| Route[Gateway API route]
  Route --> Service[Kubernetes Service]
  Service --> Workload[Project workload]
```

</details>

<EnvoyGatewayDiagram />

A Service can request a generated route through Kube-DC's supported annotations,
including `service.nlb.kube-dc.com/expose-route` and an optional custom route
hostname. The route controller publishes status on the Service. Verify DNS,
certificate readiness, Gateway route status, backend health, and external
routing separately.

### Where tenant hostnames get their listener

An HTTPS exposure and a restricted TLS passthrough exposure each need a
listener of their own. HTTP and unrestricted TLS passthrough share the
platform's listeners. The Gateway API allows at most 64 listeners on one
Gateway and 64 in one ListenerSet, so where the manager puts tenant listeners
decides how many hostnames the installation can serve.

The choice is `listenerPlacement` in ConfigMap `kube-dc-exposure-state`, in
the manager's namespace (`kube-dc` by default):

| `listenerPlacement` | Where a new tenant listener goes | What limits tenants |
|---|---|---|
| `gateway` | On Gateway `eg` in `envoy-gateway-system`, next to the platform listeners | The 64 listeners of the Gateway, shared by the platform and every tenant, and, once claims are authoritative, the custom hostname limit of each organization |
| `listenerset` | In a tenant ListenerSet named `t-1`, `t-2`, and so on, in `envoy-gateway-system`, attached to Gateway `eg`. Organizations share these sets; each listener records its organization. The manager creates the next set when one is full and deletes a set it empties | The custom hostname limit of each organization (below), once claims are authoritative |

```bash
kubectl -n kube-dc get configmap kube-dc-exposure-state -o yaml
kubectl -n envoy-gateway-system get listenersets
```

The manager writes `listenerPlacement: gateway` when it starts on an
installation that has neither the ConfigMap nor any tenant ListenerSet or
tenant hostname claim. If the ConfigMap is missing on an installation that has them,
is malformed, or cannot be read, the manager does not guess: published hostnames keep
serving, new listeners wait, and `KubeDcExposureStateUnknown` fires until you
restore the ConfigMap.

ListenerSet placement needs:

- Envoy Gateway v1.10.0 or later, with the Gateway API CRD bundle v1.6.1,
  which serves `ListenerSet`;
- Gateway `eg` accepting ListenerSets from its own namespace. Without this,
  every tenant set reads `Accepted=False` (`NotAllowed`):

  ```yaml
  spec:
    allowedListeners:
      namespaces:
        from: Same
  ```

- in the fleet repository, `EXPOSURE_LISTENER_PLACEMENT=listenerset` in the
  installation's `cluster-config.env`. The fleet never writes the manager's
  ConfigMap; this key records the placement you set there, and the fleet's
  `scripts/check_platform_listeners.py` refuses it while the installation's
  Envoy Gateway is older than v1.10.0.

With `listenerset`, an organization gets its new listeners in tenant sets
unless one of its unrestricted HTTPS exposures already has a listener on the
Gateway. Such an organization keeps its listeners, and gets new ones, on the
Gateway until you migrate it. Organizations migrate one at a time, and each
published hostname keeps serving while it moves. The one exception is
restricted TLS passthrough, whose allowed clients can lose service for a few
seconds during the hand-over; see
[Qualify exposure source policies](exposure-source-policy.md#restricted-exposures-in-tenant-listenersets).

What tenants see is the same in both placements: each exposed Service carries
`service.nlb.kube-dc.com/route-state` with `Published`, `Waiting` or
`Refused` and a reason. A hostname that has no listener yet reads `Waiting`,
reason `ListenerSlot`, and is retried every minute. The tenant reasons are
listed in [Service exposure](/cloud/service-exposure#check-whether-a-hostname-is-published).
`KubeDcExposureHostnamesWaiting` fires when a hostname has waited 10 minutes
for anything but its certificate.

### Hostname claims

Once claims are authoritative, each published hostname has one
cluster-scoped `HostnameClaim`, named `hc-`
and 40 hexadecimal characters of the hostname's SHA-256, so two owners can
never hold the same name. A claim records the kind of name (`Platform`,
`Technical` for a name under a platform domain, `Custom` for a customer's
name), the owning Service or platform object, the organization and, for a
customer name, its registrable domain (its zone). Overlapping customer names
and wildcards in one zone are refused through that zone. Only the manager
writes claims. Tenants cannot read them, which is why the manager copies the
state to the Service.

```bash
kubectl get hostnameclaims
kubectl get hostnameclaims -o wide   # adds the zone and the listener's parent
```

The manager also claims every name the platform serves itself: the fleet's
listeners, the reserved labels such as `login` and `console`, and routes it
does not manage. `KubeDcPlatformHostnameClaimConflict` fires when such a name
overlaps a tenant's claim. Neither claim is changed; decide with the tenant
which one keeps the name.

Claims become the authority when the installation state reads `claims:
authoritative`. The manager writes that value itself at the end of the claims
cutover, which an operator starts; never set it by hand. Until then the
hostname reservations on the Gateway decide, and no custom hostnames are
counted.

### Custom hostname limit per organization

Once claims are authoritative, every `Custom` claim counts toward its
organization's limit. Names under the platform domain don't count. At the
limit a new customer hostname is refused (`Refused`, reason `HostnameLimit`,
event `GatewayHostnameLimit`) and retried every minute. Published hostnames
are never taken away, also when you lower the limit below what an
organization uses.

The limit is, in this order:

1. `spec.exposure.customHostnameLimit` on the Organization (0 to 10,000);
2. otherwise the installation default, chart value
   `manager.exposureCustomHostnamesDefault` (default 64, at most 10,000).

Setting, changing or clearing `spec.exposure` needs the `allocate` verb on the
Organization, which organization admins don't have. To raise one
organization's limit:

```bash
kubectl patch organization acme -n acme --type merge \
  -p '{"spec":{"exposure":{"customHostnameLimit":200}}}'
kubectl get organization acme -n acme \
  -o jsonpath='{.status.quotaUsage.customHostnames}'
# {"hard":"200","used":"57"}
```

The Organization controller writes `status.quotaUsage.customHostnames`; `used`
stays empty until claims are authoritative. The count itself is kept in
ConfigMap `exposure-org-<id>` in the manager's namespace, labelled
`kube-dc.com/organization=<name>`. Don't edit it by hand.

### Upgrading an installation that already serves tenant hostnames

An installation that already publishes tenant hostnames moves to
authoritative hostname claims first, and to ListenerSet placement after that.
Each switch is a planned upgrade step with its own checks, and published
hostnames keep serving throughout, except the brief restricted TLS
passthrough hand-over noted above.

The move to hostname claims is made with a bridge build: one of the v0.9.26
manager builds that still read the hostname reservations earlier releases kept
as annotations on the Gateway. The fleet check lists them by tag
(`CLAIMS_BRIDGE_BUILDS` in `scripts/check_platform_listeners.py`). Every later
manager, later v0.9.26 builds included, has no reservation code, so upgrade in
this order:

1. Upgrade an older installation to a bridge build.
2. Move it to authoritative hostname claims and set `EXPOSURE_MIN_MANAGER`
   in its `cluster-config.env`.
3. Upgrade to a later manager. Once claims are authoritative it removes the
   old reservation annotations from the Gateway by itself.

A later manager on an installation that has not made the move publishes no new
hostname (hostnames already published keep serving), keeps the finalizer of a
deleted exposed Service until the move is made, and reports the event
`HostnameClaimsBridgeRequired` on the Gateway. The fleet check refuses such a
manager while `EXPOSURE_MIN_MANAGER` is unset or below v0.9.26.

A new installation needs none of this: when it has no reservation annotation
and no tenant route yet, the manager records its claims as authoritative by
itself shortly after it starts. Set `EXPOSURE_MIN_MANAGER=v0.9.26` in its
`cluster-config.env` to match.

### How the listener is reached

Envoy runs as a Deployment on the **host network**, one replica per node labelled
`kube-dc.com/ingress` (required anti-affinity, so two replicas cannot share a node), and
binds those nodes' `:80` and `:443` directly. Because the packet arrives at the node rather
than being forwarded through the Service, Envoy receives the **real client address**, which is
what per-client rate limits, source allowlists and honest audit logs depend on.

Binding privileged ports means the `envoy` container runs as UID 0. It keeps the rest of
the generated hardening (`drop: [ALL]` plus `NET_BIND_SERVICE`, no privilege escalation,
seccomp `RuntimeDefault`), and the shutdown-manager sidecar stays non-root without the
capability. A capability alone is not sufficient here: a non-root process under
`NoNewPrivs` never gets an added capability into its effective set, and Kubernetes exposes
no way to set ambient capabilities, so a non-root Envoy starts, reports `Ready`, and fails
to bind every listener.

:::caution Host-bind changes what a NetworkPolicy sees
Because Envoy is on the host network, everything it proxies to an upstream arrives with a
**node IP** as its source, not a pod IP in `envoy-gateway-system`. A NetworkPolicy that
admits Envoy with

```yaml
- namespaceSelector:
    matchLabels:
      kubernetes.io/metadata.name: envoy-gateway-system
```

therefore **can never match**, because the CNI cannot map a node IP back to a pod namespace.
The policy fails closed, and the only symptom is a 503 from whatever sits behind it.

A blocked upstream of this kind can stop a managed cluster's control plane. For example, if
the KMS plugin cannot reach OpenBao, the apiserver's `kms-providers` readiness check fails
(`livez` returns 200, `readyz` returns 500). The tenant control plane stays NotReady while its
worker VMs keep running.

Such a policy needs an **address peer** for the ingress nodes, which is what
`INGRESS_HOST_CIDR` supplies:

```yaml
- ipBlock:
    cidr: "${INGRESS_HOST_CIDR}"    # subnet carrying the ingress nodes' upstream source
```

There is no tidier option on this platform. `NetworkPolicyPeer` cannot reference nodes, and
the pinned Kube-OVN version skips hostNetwork pods when building selected ports, so a
`podSelector` on Envoy cannot work either. The alternatives are giving up hostNetwork, adding
a non-hostNetwork proxy hop, or SNATing Envoy's upstreams into a controlled range.

**Do not derive that CIDR from the node's LAN prefix.** A node's recorded CIDR can be a
public range while the ingress nodes egress from private management addresses. A derived
value then admits a prefix that contains none of the real sources. Set `INGRESS_HOST_CIDR`
from the addresses the ingress nodes actually egress with. Then run
`scripts/frontdoor-check.sh preflight` in the fleet repository to confirm containment.

`INGRESS_HOST_CIDR` has **no default**. A placeholder such as `127.0.0.1/32` is
syntactically valid and passes every render and validation gate, but admits nothing.
:::

**Which address** reaches those nodes is a separate, per-cluster choice.
`INGRESS_ADDRESS_LAYER`:

| Layer | Address | Service shape |
|---|---|---|
| `metallb-l2` / `metallb-bgp` (recommended) | a MetalLB VIP, announced only from a node holding a **ready** Envoy | `LoadBalancer`, `loadBalancerClass: metallb`, `externalTrafficPolicy: Local`, `externalIPs` cleared |
| `none` | the ingress nodes' own addresses through wildcard DNS | `ClusterIP` retaining `externalIPs` |

Health-gated announcement is the practical difference: on a MetalLB layer the address moves
to another already-serving node during a node loss or a rolling update, so the front door
stays up. On `none` the address belongs to one node and cannot move.

Both shapes come from two shared components (`gateway-config/components/host-bind` and,
for a VIP, `gateway-config/components/address-metallb`) rather than per-cluster
`EnvoyProxy` edits. Envoy Gateway itself does not make a private Cloud address reachable
from the internet.

## Related documentation

- [VPN gateway architecture and operations](vpn.md#how-it-fits-together)
- [Direct and VPN paths to the tenant console](vpn-console.md)

- [Service exposure](/cloud/service-exposure) - How to expose services
- [Virtual Machines](/cloud/creating-vm) - VM networking
- [User & Group Management](/cloud/team-management) - RBAC for network resources
