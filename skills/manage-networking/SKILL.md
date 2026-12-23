---
name: manage-networking
description: Manage Kube-DC Project networking, VPN gateways and device access with WireGuard or OpenVPN, EIp and FIp resources, Service exposure and Routed Network attachments.
---

## Prerequisites for Project networking changes

- The target Project is Ready.
- Know its backing namespace: `{organization}-{project}`.
- Check Organization public IPv4 quota before requesting a public address.
- For address allocation, confirm the provider offers the requested `public` or `cloud` pool.
- For a Routed Network, confirm the platform has allocated it to the
  Organization and the caller is an Organization administrator.

Before requesting a new public address, use `check-quota` to check both quota and
physical pool capacity. Kube-DC reserves the last external address: at least two
reported available addresses are needed before requesting one EIP. An authorized
operator checks the selected subnet; a tenant must not bypass the guard or alter
subnet RBAC. Deleting a FIP releases an address only when its EIP allocation is
also released. Budget any new Project router address separately.

## Concepts

- **Project VPC**: the isolated network created with the Project. Its default
  Multus network is `{backing-namespace}/default`.
- **EIp**: an address allocated from an external pool. Bind it to one or more
  LoadBalancer Services that expose selected ports.
- **FIp**: one-to-one NAT to an internal IP or VM interface. It exposes the
  target directly and does not load-balance.
- **Routed Network**: L3 reachability from the entire Project VPC to an explicit
  external-prefix allowlist. The platform manages BGP and the Project Internet
  default route remains unchanged.
- **Datacenter VLAN**: a separate L2 interface on selected workloads. Use the
  `manage-networking` platform documentation when direct segment attachment,
  rather than whole-Project routing, is required.

| Need | Use |
|---|---|
| HTTP/HTTPS hostname | Gateway route via the `expose-service` skill |
| Selected TCP/UDP ports | LoadBalancer on the Project gateway address (`bind-on-default-gw-eip`); a dedicated EIP only on request |
| Direct access to one VM interface | FIP with `vmTarget` |
| Private access from a device to a Service, database or VM | Use a VPN gateway when offered. Check the user’s effective access to the Project. |
| External PostgreSQL access through a LoadBalancer | `spec.parameters.expose.type: loadbalancer` (PostgreSQL only; plan entitlement plus IPv4 quota) |
| Whole Project reaches approved corporate prefixes | Routed Network attachment |

## Connect through VPN

- For an existing user, check **Account → VPN → Reaches** or, on a compatible CLI, `kube-dc vpn gateways`. A person can use an existing gateway without allocating an address or changing Project roles.
- For team access, check **Manage organization → Networking → VPN → Gateways**. A Shared gateway belongs to one Organization. The platform shares its endpoint IP across Organizations on different ports. A Dedicated gateway has its own EIp. Its address Project still needs an attachment for workload access.
- To extend an existing gateway, review who would qualify first. An Organization administrator can expand it, select **Attach Project** and choose a Project in that Organization with a distinct network range. Check **Project access** after attachment.
- Check the gateway policy for each Project. A role-based gateway admits members with qualifying roles. Changing group roles can grant other Project permissions. A named grant requires active Project membership. Check all applicable grants, including group grants, for broader access. Delegated Project administrators can manage grants for their own Project on participating gateways.
- Have the user download one profile per device. Keep keys and profiles private. On Apple devices, **Keep device DNS** preserves independent public name resolution. **Use VPN DNS** resolves permitted Service names and routes the tenant console through the gateway when enabled. Console sign-in and permissions still apply.
- Check the handshake and an authorized destination. For a missing network, replace the WireGuard profile or reconnect OpenVPN. Routes alone grant no access. Revoking a device invalidates its profile. To remove future eligibility, review the user's grants and group membership.

### Verify a gateway or attachment

- VPN is off by default. For platform enablement follow [installation and upgrade](https://docs.kube-dc.com/platform/installation-vpn). Shared gateways offer WireGuard by default. If the operator enables Shared OpenVPN, check the assigned UDP and TCP ports in the gateway endpoint. Each transport has its own port on the shared IP.
- Review `VPNGateway.spec.exposure.dedicated` before creation. The address Project (`projectRef`) and optional existing address (`eipRef`) are immutable. Plan a replacement gateway and new profiles if either reference must change.
- On a `VPNGateway`, use `spec.ports` for platform ports and `spec.endpoint.host` and `spec.endpoint.ports` for the client-facing IPv4 address or DNS name and translated ports. Both port objects use `wireguard`, `openvpnUDP`, and `openvpnTCP` for enabled transports. Check the Shared range first. Configure external forwarding separately using `status.endpoint.serviceHost` and `servicePorts`.
- Treat `spec.mtu` and `spec.mss` as byte limits. Keep MSS at least 40 below MTU. OpenVPN selects the first mutually supported entry in `spec.openvpn.dataCiphers`. CBC uses one matching `spec.openvpn.auth` per gateway. GCM and ChaCha20 authenticate their own data. Keep the default authenticated ciphers unless a client requires a different policy. After a change, wait for the observed generation and Ready condition, confirm forwarding, and replace affected profiles.
- Check the Ready condition and the controller-assigned `ProjectVPNAttachment.status.link.interface`. Diagnose a missing or pending link from the attachment conditions. Leave status and gateway networking to the controller.
- For `spec.openvpn.ssoAtConnect: true`, use a compatible client such as OpenVPN Connect. Verify HTTPS access to the identity provider and backend callback before connecting. Confirm that the gateway trusts the issuer and the device owner can approve their own connection.
- The platform sets `VPNDevice.spec.certificateSerial` once for an OpenVPN profile and maintains `VPNPeer.owner` for the owner check. Use device revocation and issue a replacement for a lost profile. Never edit device or peer records to change ownership or grant access.

See [connect a device](https://docs.kube-dc.com/cloud/vpn),
[manage access](https://docs.kube-dc.com/cloud/vpn-management) and
[gateway examples](https://github.com/kube-dc/kube-dc-public/tree/main/examples/vpn).

## Create an EIP

```yaml
apiVersion: kube-dc.com/v1
kind: EIp
metadata:
  name: "{eip-name}"
  namespace: "{backing-namespace}"
spec:
  externalNetworkType: public # or cloud
```

Bind it to a LoadBalancer Service with:

```yaml
metadata:
  annotations:
    service.nlb.kube-dc.com/bind-on-eip: "{eip-name}"
```

`externalNetworkType` is immutable after allocation.

## Create a Floating IP for a VM

```yaml
apiVersion: kube-dc.com/v1
kind: FIp
metadata:
  name: "{fip-name}"
  namespace: "{backing-namespace}"
spec:
  externalNetworkType: public
  vmTarget:
    vmName: "{vm-name}"
    interfaceName: default
```

When `externalNetworkType` is set, the FIP controller creates and owns its
required EIP. Do not create a second EIP for the same FIP. Alternatively, an
advanced manifest can reference an existing EIP with `spec.eip`, but
`spec.eip` and `spec.externalNetworkType` are mutually exclusive.

A qualified installation supports `FIp.spec.allowedCIDRs`, up to 32 IPv4 CIDRs.
The controller gate is disabled by default and rejects new restrictive intent
while unavailable. Omission, `[]` and `/0` request open IPv4 access; invalid
entries never clear protection. Confirm the provider has qualified the actual
public/cloud pool, target topology, return traffic and lifecycle before use.

Wait for a current-generation Ready condition plus `sourcePolicySpecHash` and
`sourcePolicyRevision`, then verify allowed and denied source traffic. A generic
Ready boolean or stored schema field does not prove protection. Restricted FIPs
need an exclusive EIP and a target in the owning Project; a router interface
address cannot be the restricted DNAT address. Preserve FIP/LoadBalancer target
conflict rules. Billing quota addons do not expand a full physical routed pool.

## Inspect Status

```bash
# EIP readiness and allocated address

For WireGuard or OpenVPN, use [Manage VPN](../manage-vpn/SKILL.md) for gateway settings, router forwarding, Project access and profile changes. Hosted MCP exposes it at `kube-dc://skill/manage-vpn`.
kubectl get eip {eip-name} -n {backing-namespace} \
  -o jsonpath='{.status.ready}{"\t"}{.status.ipAddress}{"\n"}'

# FIP readiness, external address, and resolved target
kubectl get fip {fip-name} -n {backing-namespace} \
  -o jsonpath='{.status.ready}{"\t"}{.status.externalIP}{"\t"}{.status.resolvedTargetIP}{"\n"}'

kubectl describe eip {eip-name} -n {backing-namespace}
kubectl describe fip {fip-name} -n {backing-namespace}
```

A Ready EIP has a non-empty `.status.ipAddress`. A Ready FIP has non-empty
`.status.externalIP` and `.status.resolvedTargetIP`.

## Network Types

- `public`: internet-routable subject to firewall and provider policy.
- `cloud`: not internet-routable; reachable only from configured cloud or
  platform networks.

A Project's `egressNetworkType` chooses its default gateway address pool. It
does not by itself prevent a cloud Project from requesting a public EIP when
the provider enables that pool and quota is available.

## Attach a Routed Network

Prefer the filtered console at **Organization → Networks → Routed Networks** to
discover allocations and attach/detach Projects. BGP peers, ASNs, authentication,
imports, and exports are platform-owned and must never be inferred or authored.

When the caller already knows the allocated handle, create the namespaced
request from `routed-network-attachment-template.yaml`:

```yaml
apiVersion: kube-dc.com/v1
kind: ProjectRouteAttachment
metadata:
  name: "{attachment-name}"
  namespace: "{backing-namespace}"
spec:
  allocationRef: "{routed-network-allocation}"
  direction: routed-egress
```

Organization administrators receive only `create` and `delete`; they do not
receive cluster-wide discovery or `update`/`patch`. Admission verifies that the
allocation and Project belong to the caller's Organization and rechecks every
prefix collision.

View tenant-safe health at **Project → Network → Routed Networks**. Confirm:

- `Internet gateway: unchanged`;
- `BGP is managed by your Organization`;
- `These routes are available to this Project only`; and
- status is `Ready`, or `Degraded` with at least one ready replica.

To detach a known request:

```bash
kubectl delete projectrouteattachment {attachment-name} \
  -n {backing-namespace}
```

Deletion drains managed gateways and retains the destination drop until the
transport is gone. Do not force-remove the finalizer.

## Safety

- Never infer address-pool availability from the network type alone.
- A public FIP target cannot also be a cloud LoadBalancer backend.
- Prefer Service exposure when only selected ports should be reachable.
- Use an FIP only when direct one-to-one access is intended.
- A Routed Network is not Internet exposure and never accepts `0.0.0.0/0`.
- Never edit a `ProjectRoutingGateway`, FRR ConfigMap/Secret, gateway Deployment,
  routing-link Subnet/NAD, or VPC route. They are controller-owned security
  assets and admission should deny the mutation.
- Routed Networks are `routed-egress` in v1: Project-initiated flows and replies
  only. They do not peer Projects or make a Project transit.
- Delete unused public addresses to release quota.
