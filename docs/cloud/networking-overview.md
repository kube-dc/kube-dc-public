import FloatingIpToVmDiagram from '@site/src/components/Diagram/FloatingIpToVmDiagram';
import RoutedNetworkDiagram from '@site/src/components/Diagram/RoutedNetworkDiagram';
import {
  GatewayIngressDiagram,
  LoadBalancerIngressDiagram,
  OutboundTrafficDiagram,
} from '@site/src/components/Diagram/CloudFlowDiagrams';
import {ExposureDecisionDiagram} from '@site/src/components/Diagram/CloudTopologyDiagrams';

# How networking works

This page explains how Kube-DC networking works: how your Project connects to
the internet, how traffic flows, and which tools expose your services.

## Key concepts

| Resource | What It Does |
|----------|-------------|
| [**VPN gateway**](vpn.md) | Connect your device to permitted private Project resources. [Organization administrators control access](vpn-management.md). |
| **VPC** | Isolated virtual network for your Project. Every VM and pod gets a private IP here |
| **Subnet** | Private IP range chosen for the Project when it is created |
| **EIP** (External IP) | Cloud-internal or public address used by a Project gateway or LoadBalancer Service |
| **FIP** (Floating IP) | One-to-one NAT mapping from an external address to a VM or another selected internal IP |
| **LoadBalancer** | Kubernetes Service that routes external traffic to pods or VMs through an EIP |
| **Gateway Route** | HTTP or HTTPS route through the shared Envoy Gateway; the platform issues HTTPS certificates |
| **Routed Network** | Organization-authorized L3 routes from the whole Project VPC to approved external destinations; Internet remains unchanged |

---

## Project network types

A Project selects the address pool for its default gateway when it is created. Both network types keep workloads on private Project addresses and use source NAT (SNAT) for outbound traffic. The choice does not, by itself, expose a workload.

### Cloud network (`egressNetworkType: cloud`)

- The default gateway receives an internal cloud address.
- Internet-bound traffic continues through platform upstream networking.
- The gateway address is not directly reachable from the public internet.
- Use a Gateway Route, or allocate a public EIP or FIP when your provider and quota allow it.

### Public network (`egressNetworkType: public`)

- The default gateway receives an internet-routable address.
- Outbound traffic is SNATed to that address.
- Inbound traffic still requires an explicit Gateway Route, LoadBalancer Service, or FIP and remains subject to platform and workload policy.

### Comparison

| Feature | Cloud | Public |
|---------|-------|--------|
| **Default gateway address** | Cloud-internal | Internet-routable |
| **Outbound internet through SNAT** | Yes | Yes |
| **Gateway Routes** | Supported | Supported |
| **LoadBalancer Services and FIPs** | Subject to provider configuration and quota | Subject to provider configuration and quota |

---

## How traffic flows

### Outbound (VM/Pod → internet)

<details data-github-only>
<summary>Diagram source for GitHub</summary>

```
VM/Pod (10.0.0.x)  →  Project Router  →  SNAT via EIP  →  Internet
```

</details>

<OutboundTrafficDiagram />

Every Project has a default EIP for outbound SNAT. Internet access remains subject to platform egress policy and upstream availability.

### Routed network (Project VPC → approved remote network)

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

An Organization-authorized attachment applies to the whole Project VPC. Only
approved destinations use the managed BGP path; ordinary Internet traffic
continues through the existing Project gateway.

### Inbound through Gateway route (HTTPS)

<details data-github-only>
<summary>Diagram source for GitHub</summary>

```
Client  →  DNS (*.<configured-base-domain>)  →  Envoy Gateway (shared IP, port 443)
        →  TLS termination (certificate issued by the platform)
        →  HTTPRoute matches hostname
        →  Backend Service  →  Pod
```

</details>

<GatewayIngressDiagram />

One shared Envoy Gateway handles HTTPS traffic. By default, each Service receives a hostname in the form `<service>-<workload-namespace>.<base-domain>`. The platform issues the HTTPS certificate; see [Service exposure](service-exposure.md).

Each exposed Service reports whether its hostname is served, in the annotation `service.nlb.kube-dc.com/route-state`:

- `Published`: the hostname is served.
- `Waiting`, with a reason such as `Certificate` or `ListenerSlot`: the platform publishes it by itself when the reason clears.
- `Refused`, with a reason such as `HostnameTaken`, `HostnameLimit` or `DomainNotVerified`: you need to change something, for example choose another hostname or verify your domain.

Hostnames outside the platform domain, such as `shop.example.com`, count toward your organization's custom hostname limit (64 by default; the operator can set another limit per organization). The Organization's `status.quotaUsage.customHostnames` shows how many are used. See [Check whether a hostname is published](service-exposure.md#check-whether-a-hostname-is-published) and [Custom hostname limit](service-exposure.md#custom-hostname-limit).

### Inbound through EIP + LoadBalancer

<details data-github-only>
<summary>Diagram source for GitHub</summary>

```
Client  →  EIP (dedicated IP, any port)  →  OVN LoadBalancer  →  Pod/VM
```

</details>

<LoadBalancerIngressDiagram />

The EIP is bound to a LoadBalancer Service and supports any declared TCP or UDP service port.

### Inbound through floating IP

<details data-github-only>
<summary>Diagram source for GitHub</summary>

```
Client  →  External IP  →  1:1 NAT  →  VM internal IP (all ports)
```

</details>

A FIP maps an external address to a VM or selected internal IP. Reachability remains subject to platform controls and the guest or workload firewall.

The Floating IP belongs to Project `production` in Organization `acme`. Its
resource is stored in the Project's `acme-production` backing namespace, while
the public address remains mapped at the platform edge rather than configured
inside the guest.

<details data-github-only>
<summary>Diagram source for GitHub</summary>

```mermaid
flowchart LR
  accTitle: Floating IP to virtual machine relationship
  accDescr: External traffic reaches Floating IP ubuntu-fip, which maps example public address 203.0.113.10 bidirectionally to private address 10.0.0.153 on VM ubuntu through one-to-one NAT across all ports.
  External[External network]
  subgraph Organization[Organization: acme]
    subgraph Project[Project: production · backing namespace acme-production]
      FIP[FIP ubuntu-fip<br/>203.0.113.10 · PUBLIC]
      VM[VM ubuntu<br/>10.0.0.153 · vpc_net_0]
      FIP <-->|1:1 NAT · all ports| VM
    end
  end
  External <--> FIP
```

</details>

<FloatingIpToVmDiagram />

---

## Network MTU

Project networks use an encapsulated overlay, so the usable MTU inside a Project is smaller than the 1500 bytes you may expect. The default is **1400 bytes**, and your provider can set another value. Kube-DC configures your VMs and Pods with the value of your installation: a VM's interface gets it over DHCP, and Pods get it from the network plugin.

Before you hard-code an MTU in a runtime setting, check the workload interface with `ip link show` and use the value it reports.

**The exception is software that assumes 1500 and does not inherit the MTU from its host. Docker is the most common case.** If you install Docker inside a VM, Docker creates its default bridge with an MTU of 1500. Containers on that bridge then send packets too large for the 1400 network, and those packets are silently dropped.

This produces a distinctive failure: **small requests succeed, large transfers hang and then fail.**

```
# Succeeds: a small response fits
RUN curl -v https://github.com/example/repo

# Fails: bulk data does not
RUN git clone --depth 1 https://github.com/example/repo /src
  error: RPC failed; curl 56 Recv failure: Connection reset by peer
  fatal: expected flush after ref listing
```

It looks like a broken network, but connectivity is fine. Only the oversized packets are lost. `docker pull`, `apt-get`, and `npm install` can fail the same way.

### Which side is at fault?

Run the failing command **directly on the VM**, outside Docker:

| Result | Cause | Fix |
|--------|-------|-----|
| Works on the VM, fails in Docker | Docker's container MTU | See [Fix: set Docker's MTU](#fix-set-dockers-mtu) |
| Fails on the VM too | The VM's own interface | Run `ip link show`. It must report `mtu 1400` |

### Fix: set Docker's MTU

Create or edit `/etc/docker/daemon.json` inside the VM:

```json
{
  "mtu": 1400
}
```

Then restart Docker:

```bash
sudo systemctl restart docker
```

Verify a container now gets the right MTU:

```bash
# Should print 1400. Before the fix it prints 1500.
docker run --rm alpine ip link show eth0

# The VM itself should already show 1400
ip link show
```

If you build with BuildKit or `docker buildx`, recreate the builder after you change the daemon config, so that it picks up the new MTU. As an alternative, build with `--network=host`, so that the build steps use the VM's interface directly.

Other container runtimes take the same setting: Podman uses `mtu` in its network config, and standalone containerd/CNI sets it in the bridge plugin config.

## Manage networking in the console

To manage the network resources of a Project, select **Networking** in the section rail. The **Networking** page has five tabs:

![The Networking page of a Project, with the External IPs tab open and the Create External IP button](images/network-mgmt.png)

- **External IPs**: lists the EIPs of the Project with their **External IP**, **Ownership**, **Owners**, **Network**, and **Status**. To allocate an EIP, click **Create External IP**.
- **Floating IPs**: lists the FIPs and their targets. To map an address to a VM, click **Create Floating IP**.
- **Load Balancers**: lists the exposed Services of the Project with their external addresses. To expose a Service, click **Create Load Balancer**.
- **Datacenter VLANs**: lists the VLANs assigned to the Project, with the pod and VM attachment snippets. See [Datacenter VLANs](datacenter-vlans.md).
- **Routed Networks**: lists the routed networks that the Organization attached to the Project. See [Routed networks](routed-networks.md).

Organization administrators assign VLANs and routed networks on the **Datacenter VLANs** and **Routed networks** pages of **Manage organization**.

---

## Which method should I use?

<details data-github-only>
<summary>Diagram source for GitHub</summary>

```
What are you exposing?
│
├── Web app or API?
│   └── Use Gateway Route (expose-route: https)
│       → Automatic hostname and TLS
│
├── VM with direct SSH/RDP access?
│   └── Use Floating IP (FIP)
│       → Dedicated IP, all ports, 1:1 NAT
│
├── Custom TCP/UDP service, including gRPC?
│   └── Use EIP + LoadBalancer
│       → Dedicated IP, any protocol, specific ports
│
└── Multiple services on one IP?
    └── Use default gateway EIP + LoadBalancer
        → Shared IP, different ports per service
```

</details>

<ExposureDecisionDiagram />

| Method | Protocols | TLS | IP Type | Best For |
|--------|-----------|-----|---------|----------|
| **Gateway Route** | HTTP, HTTPS, TLS passthrough | Automatic for HTTPS, issued by the platform | Shared | Web apps, APIs |
| **Floating IP** | All TCP/UDP (all ports) | None | Dedicated | VM direct access |
| **EIP + LoadBalancer** | Any TCP/UDP | Application handles | Dedicated or shared | Custom services |

---

## Next steps

- [Routed networks](routed-networks.md): Connect a whole Project VPC to approved corporate or datacenter destinations
- [External and floating IPs](public-floating-ips.md): Create and manage EIPs and FIPs
- [VPC and private networking](private-networking.md): Understand project isolation and subnets
- [Datacenter VLANs](datacenter-vlans.md): Put workloads on a physical network segment to reach your own hardware
- [Service exposure](service-exposure.md): Complete reference for all exposure methods with examples
