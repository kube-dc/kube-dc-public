# Networking Decision Guide

| Requirement | Recommended path |
|---|---|
| HTTP or HTTPS hostname | Gateway route with the `expose-service` skill |
| TLS passthrough with a valid backend certificate | Gateway TLSRoute |
| Arbitrary TCP or UDP ports | EIP-backed LoadBalancer Service |
| Private access from a laptop to Project workloads | [Connect through VPN](../../docs/cloud/vpn.md) when offered. Check [Project access](../../docs/cloud/vpn-management.md) before publishing any workload. |
| Direct one-to-one access to a VM interface | FIP |
| Managed service from a workstation without VPN | Use the family's supported exposure method and plan entitlement; see [PostgreSQL external access](../../docs/cloud/postgresql-external-access.md) |
| Internal application-to-service traffic | Read the endpoint from the `ServiceBinding` Secret |
| Whole Project VPC to approved corporate/datacenter prefixes | Organization-authorized Routed Network |
| Selected workloads directly on a physical L2 segment | Datacenter VLAN |

## EIP or FIP?

| Aspect | EIP with LoadBalancer | FIP |
|---|---|---|
| Target | Service selector | One internal IP or VM interface |
| Exposed traffic | Declared Service ports | Direct one-to-one NAT |
| Load balancing | Yes | No |
| Typical use | Applications, TCP/UDP services, databases | VM administration or all-port direct access |

Standard Project roles do not grant pod port-forward, so port-forward is not a
tenant database or VM access method.

## Public or Cloud Address?

- `public` is internet-routable subject to firewall and provider policy.
- `cloud` is reachable only from networks configured by the provider.

Pool availability is installation-specific. A cloud Project can request a
public EIP only when the provider exposes that pool and Organization quota is
available.

## Routed Network or Datacenter VLAN?

| Aspect | Routed Network | Datacenter VLAN |
|---|---|---|
| Scope | Whole Project VPC | Selected pod/VM interfaces |
| Layer | L3, platform-managed BGP | L2 physical segment |
| Tenant supplies routing policy | Never | Not applicable |
| Default Internet route | Unchanged | Unchanged |
| Typical need | Corporate services reachable by route | Storage/appliance requiring direct adjacency |

A Routed Network imports only platform-approved destination prefixes and
exports only the controller-derived Project VPC CIDR. It does not connect
Projects to one another and does not permit a default route.
