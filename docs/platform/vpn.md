import {VpnForwardingDiagram, VpnPolicyDiagram} from '@site/src/components/Diagram/VpnDiagrams';

# Operate VPN access

Use this guide to control which Organizations can offer VPN, verify the running gateways, and diagnose access or capacity problems. For initial setup, see [Enable VPN access](installation-vpn.md). For tenant tasks, see [Manage VPN gateways and access](/cloud/vpn-management).

## How it fits together

<VpnPolicyDiagram />

- The **manager** creates one Deployment per gateway in `kube-dc-vpn`. Each gateway has an interface on its endpoint network and a separate link into each attached Project. A Shared gateway runs one replica. A Dedicated gateway runs two on different nodes.
- The **access service** runs in the backend's `vm-ssh` sidecar. It reads membership changes from the directory journal, evaluates devices and Project policy, and writes a `VPNPeerSet` for each gateway.
- The **gateway agent** applies the peer set to the tunnels, DNS and packet filters. A client can initiate connections only to allowed destinations. A route on the client doesn't authorize traffic. Removing a member or revoking a device normally takes effect within seconds.
- The **shared address** belongs to the platform's internal edge Project. A port selects one Organization's gateway. Organizations have separate keys and access rules. [See the Shared gateway example](/cloud/vpn-management#how-shared-gateways-work).

## Turn it on

<span id="prerequisites" />

[Check prerequisites and network ranges](installation-vpn.md#before-you-begin). Then choose the procedure for your installation.

### A new installation

Use `kube-dc bootstrap init` with `--vpn`. [Plan the address, DNS and client ports](installation-vpn.md#choose-the-endpoint) before the first apply.

### An installation that exists

Follow the [existing installation procedure](installation-vpn.md#an-installation-that-exists). It includes the Flux resources, HelmRelease patch and verification steps. You can't add `--vpn` by resuming an existing install.

### The edge Project and the shared address

The internal edge is `platform-vpn/edge`. Fleet manages the `vpn-shared` EIp in namespace `platform-vpn-edge`. Review the endpoint whenever you change routing.

- <span id="a-name-for-the-shared-address" />[Set up an explicit DNS record](installation-vpn.md#set-up-dns-for-the-endpoint) for the address or firewall.
- <span id="behind-a-firewall" />[Forward the client ports](installation-vpn.md#open-the-client-ports) without changing their numbers.
- <span id="in-house-installations" />[Choose a private endpoint](installation-vpn.md#choose-the-endpoint) for company networks.

## Chart values

Make changes in the cluster's Fleet patch for the `kube-dc` HelmRelease. The following example offers VPN to two Organizations. Replace the names and Service CIDR with your installation's values. Preserve any other VPN settings in the overlay.

```yaml
vpn:
  enabled: true
  organizations: [acme, birch]
  serviceCIDR: 10.101.0.0/16
  shared:
    edgeProject: platform-vpn/edge
    portRange: 51820-52819
    advertisedHost: vpn.example.com
  limits:
    gatewaysPerOrganization: 4
    attachmentsPerGateway: 16
    sharedDevicesPerOrganization: 5
```

| Key under `vpn` | Chart default | Operator decision |
| --- | --- | --- |
| `enabled` | `false` | Set `true` explicitly. The chart requires managed SSH and a Service CIDR. Explicit `auto` enables VPN only when both conditions hold. |
| `organizations` | `all` | Use an allowlist of tenant Organization names for a limited rollout. |
| `namespace` | `kube-dc-vpn` | Namespace for gateway pods and peer sets. Match the private console NetworkPolicy if you change it. |
| `engines` / `sharedEngines` | `[wireguard, openvpn]` / `[wireguard]` | To offer Shared OpenVPN, include it in both lists. Permit TCP in the Shared port range if clients use it. |
| `shared.edgeProject` | Empty | `platform-vpn/edge` for the installed edge. Empty offers Dedicated gateways only. |
| `shared.portRange` | `51820-52819` | Reserve one port for each Shared gateway, engine and transport combination. |
| `shared.advertisedHost` | Empty | Empty uses the EIp. [Plan DNS and forwarding](installation-vpn.md#set-up-dns-for-the-endpoint) before distributing profiles. |
| `linkPool` / `clientPool` | `100.67.0.0/16` / `172.29.0.0/16` | Budget one `/29` for each gateway's edge link, one `/29` per Project attachment and one `/26` per gateway for devices. Check for overlap before extending either pool. |
| `serviceCIDR` | Empty | Match the Kubernetes Service IPv4 range. This range is routed into the tunnel and filtered at the gateway. |
| `limits` | Values shown above | The Shared device limit counts active devices across the Organization's Shared gateways. Each gateway also enforces its per-person limit. [Raise it](#raise-the-shared-device-limit) on a private installation. |
| `sleepAfter` | `720h` | Use at least `10m`, or `0` to disable sleep. |
| `dnsUpstream` | `[]` | Use the pod resolver or [set up to four resolvers](#tunnel-dns-upstream). |
| `allowedDNSServers` | `[]` | [Offer approved upstreams](#tunnel-dns-upstream) to Organization admins. |
| `privateDNSOrganizations` | `[]` | Organizations whose administrators can enter their own private IPv4 resolvers. |
| `privateDNSExcludedCIDRs` | `[]` | Node and infrastructure networks to protect. Required when enabling manual entry. |
| `privateConsole` | `auto` | VPN installs and uses the [private console listener](vpn-console.md) on standard installations. Use `disabled` to opt out or `prepare` to verify the listener first. |
| `consoleHosts` | `[]` | Three names for an externally managed listener only. |
| `gatewayImage` | Release-pinned image | Use a compatible gateway, manager and access sidecar. |

For example, one Shared WireGuard gateway with three attached Projects uses four `/29` links, one `/26` client range and one UDP port. Adding a person consumes a device slot for each new profile, without allocating a new Project link or port.

### Raise the Shared device limit

The default of 5 active devices per Organization suits a public cloud. A private installation usually needs more: every person uses one device for each computer or profile. Set the limit in the cluster's Fleet patch:

```yaml
vpn:
  limits:
    sharedDevicesPerOrganization: 60
```

The limit applies to every Organization with VPN and counts all its Shared gateways together. One gateway has 61 tunnel addresses. For more devices, add another gateway and raise the limit accordingly.

The change restarts the manager only. Gateways keep running, connected devices stay connected and existing profiles stay valid. The console shows the new limit when the gateway status updates.

### Forward ports on an external router

Use `spec.ports` for the platform Service and `spec.endpoint` for the address and ports in client profiles. These overrides work on Shared and Dedicated gateways. The EIp stays on the platform. You manage the router, firewall, and public DNS.

<VpnForwardingDiagram />

This manifest matches the [advanced settings in the console](/cloud/vpn-management#change-connection-settings). It requires both engines on Shared gateways and three free ports in the configured range. Replace `acme` with the Organization namespace and `vpn.example.com` with the router's DNS name. Use the actual ports from your installation. Omit `mtu` and `mss` for automatic sizing.

```yaml
apiVersion: kube-dc.com/v1
kind: VPNGateway
metadata:
  name: team
  namespace: acme
spec:
  engines: [wireguard, openvpn]
  exposure:
    type: Shared
  ports:
    wireguard: 52000
    openvpnUDP: 52001
    openvpnTCP: 52002
  endpoint:
    host: vpn.example.com
    ports:
      wireguard: 51820
      openvpnUDP: 1194
      openvpnTCP: 443
  openvpn:
    transports: [udp, tcp]
    dataCiphers: [AES-256-GCM, CHACHA20-POLY1305, AES-128-GCM]
  mtu: 1200
  mss: 1160
```

1. Inspect the endpoint. Client profiles use `host` and `ports`. The console shows `serviceHost` and `servicePorts` under **Forward to**.

   ```bash
   kubectl -n acme get vpngateway team -o jsonpath='{.status.endpoint}'
   ```

2. Forward UDP `51820` to UDP `52000`, UDP `1194` to UDP `52001`, and TCP `443` to TCP `52002` on `serviceHost`. Keep the transport the same. A port on the router can fall outside the Shared range.
3. Wait for **Ready** and test the advertised endpoint from an outside network. Check each transport separately. A conflicting Shared port reservation leaves the existing Service in place. Choose a free port or remove the request for automatic allocation.

When you set `spec.openvpn.dataCiphers` in YAML, list the preferred ciphers first. OpenVPN selects the first entry that the client also supports. The console applies its own order when you change the selected ciphers, placing CBC last.

For OpenVPN clients that require CBC, append `AES-256-CBC` or `AES-128-CBC` to `spec.openvpn.dataCiphers`. Set `spec.openvpn.auth` to `SHA256` (the CBC default), `SHA384`, or `SHA512`. Verify that the client supports negotiation of the chosen algorithms.

Changing cipher, hash, MTU, or MSS settings rolls the gateway pods. The gateway caps MTU at the size its links support and clamps TCP MSS in both directions. Allow for reconnects. After changing connection details, [replace affected profiles](/cloud/vpn#replace-a-profile-after-a-gateway-change).

### Manage Organization eligibility

Check the effective conditions on the target Organization. These commands use the Organization `acme`, its Project `backend` and the gateway `team`. Replace those names throughout.

```bash
kubectl -n acme get organization acme \
  -o jsonpath='{range .status.conditions[*]}{.type}{"\t"}{.status}{"\t"}{.reason}{"\n"}{end}'
```

Check `VMSSHReady`, `VMSSHOpenBaoReady` and `VPNReady`. A true `VPNReady` with reason `NoSharedAddress` allows only Dedicated gateways. For OpenVPN also check `VPNOpenBaoReady`.

To exclude one Organization, set `metadata.annotations["security.kube-dc.com/vpn"]` to `"disabled"` on its Organization resource through the system that manages it. Remove the annotation to restore eligibility. For a permanent allowlist, manage `vpn.organizations` in Fleet.

**Excluding a running Organization interrupts connections.** The manager stops refused gateways. Check for `OptedOut` or `OutOfScope`, zero serving replicas and inactive sessions. After restoring eligibility, review registrations and verify access again. For a lost device, use [device revocation](/cloud/vpn-management#cut-someone-off) instead.

## Verify

1. Confirm the [installation checks](installation-vpn.md#verify-the-installation). Have the Organization administrator [create a gateway and attach a Project](/cloud/vpn-management#create-a-gateway).
2. Inspect the gateway and the attachment in their respective namespaces.

   ```bash
   kubectl get vpngateways -A
   kubectl -n acme describe vpngateway team
   kubectl -n acme-backend describe projectvpnattachment team
   kubectl -n kube-dc-vpn get deployments,pods -o wide
   kubectl -n kube-dc-vpn get vpnpeersets
   ```

   Expect a ready gateway with an endpoint host and ports, a ready attachment, a peer set and the expected number of ready replicas. Check `PolicyValid`, `EndpointReady`, `WorkloadReady` and `AccessReady` separately if one is missing.

3. Test with a member who can reach one attached Project and has no access to a second test Project. Use the same type of external network your users have. [Connect a fresh device](/cloud/vpn#connect), test a known Service by IP and by name with VPN DNS, then check a public website.
4. Confirm that the second test Service is unavailable by IP and name. If the private console path is enabled, [verify both HTTPS paths](vpn-console.md#verify-both-paths).
5. Revoke the test device. Confirm that it cannot reconnect and that the device slot becomes available. Remove temporary grants and test accounts.

## Update a gateway through the API

An Organization administrator can read `GET /api/manage-organization/vpn` on the backend and find the gateway in `data.gateways`. Send its `resourceVersion` and `editVersion` with the changed fields to `PATCH /api/manage-organization/vpn/gateways/{name}`. A status update can change `resourceVersion` while the settings stay the same. Supplying both versions lets the backend handle that case. On HTTP 409, read the gateway again and review the current settings before applying any changes.

Wait for `status.observedGeneration` to match `generation` and `status.phase` to show `Ready`. Check [client profiles and forwarding rules](/cloud/vpn-management#apply-changes-to-an-existing-gateway) after a connection change. If sessions continue to drop with a stable generation, compare the disconnect times with gateway pod restarts, session records and client logs. Keep private keys and profiles out of support requests.

## Troubleshoot a gateway

| Symptom or reason | Check and action |
| --- | --- |
| `PlatformConfigInvalid` or `AddressOverlap` | Inspect the manager's configuration and the attachment conditions. Compare client, link, Service and Project ranges. Separate overlapping Projects onto different gateways. An older attachment keeps its place. |
| `NoSharedAddress` or `EIpPending` | Check `shared.edgeProject`, both edge Kustomizations, the EIp's network and available addresses. If Fleet declares the shared address, the manager waits for it. |
| `WorkloadReady=False` or `RolloutStuck` | Inspect pod events, image pulls, tunnel device permissions and spare node capacity. Shared rollouts keep the old pod until the replacement is ready. Dedicated rollouts may take one replica down. |
| `AccessReady=False` or `PeerSetPending` | Check the backend's `vm-ssh` sidecar, Organization readiness, directory synchronization and the gateway’s peer set. |
| `LinkPoolExhausted` or `ClientPoolExhausted` | Review gateways, attachments and allocated subnets. Plan a non-overlapping extension of the affected pool. |
| `PortsExhausted` | Review Shared port allocations. Before widening the range, update the firewall. A Dedicated gateway can use its own EIp instead. |
| No handshake | Compare the profile's gateway and tunnel address with **Account → VPN**. Check sleep, expiry, advertised DNS, firewall and UDP reachability. An endpoint can be reused by a different gateway. |
| Handshake succeeds, Project fails | Compare the ready attachment, **Project access**, the member's **Reaches** and the actual destination. Check grant targets and [missing profile routes](/cloud/vpn#update-a-profile-after-a-project-is-attached). |
| Registration refused | Check profile permission, per-person limits and all Shared registrations in the Organization. Revoke obsolete devices after confirming their owners, or [raise the Shared device limit](#raise-the-shared-device-limit). |
| `OpenVPNCredentialsPending` | Check [OpenVPN certificates](#openvpn-certificates). WireGuard doesn't require the OpenVPN CA. |

A pending address or invalid platform configuration can leave the last serving workload in place. Check running pods and active sessions before concluding that access has ended.

## Sleeping gateways

After `vpn.sleepAfter` without a connection, new device or wake request, the manager scales a Shared gateway to zero. It retains the address, port, Service, access list and registrations. A sleeping gateway has `kube_dc_vpn_gateway_sleeping=1` and `kube_dc_vpn_gateway_ready=0`. Exclude sleeping gateways from unavailable-gateway alerts.

The manager checks pod activity on port 9100 before sleeping. If it can't read activity, the gateway stays awake. Review `status.lastActivity`. An administrator can choose **Wake gateway**, or an existing member can use **Account → VPN → Wake**. Registration also wakes the gateway. Allow about a minute for the pods to return. Setting `sleepAfter` to `0` wakes all sleeping gateways. Dedicated gateways never sleep.

## Tunnel DNS upstream

The gateway resolves Service and virtual machine names from the Projects and targets each device can use. VM names use the addresses Kube-OVN assigned on the Project network, never addresses a guest reports, and need its `keep-vm-ip` setting (on by default). The manager writes them to the `vg-…-vm-names` ConfigMap in the VPN namespace, up to 3,000 names per gateway. It logs an error when attached Projects hold more. The gateway has no access to VM objects. It also forwards public names for active peers because some clients send all DNS queries through the tunnel. It filters private answers and protects cluster names, single labels and private reverse lookups. The [private console names](vpn-console.md) are an explicit local exception.

If cluster DNS returns internal addresses for public sites, choose trusted resolvers that return reachable answers. Set `vpn.dnsUpstream` to a list of up to four IP addresses or `IP:port` values. Changing it replaces pods on gateways that use the installation default. Compare a permitted Service, a denied test Service and a public name after the rollout. For Apple clients, document the [device DNS option](/cloud/vpn#wireguard-dns).

To let Organization admins choose resolvers per gateway, set `vpn.allowedDNSServers`. This list is independent of `vpn.dnsUpstream`. The example offers two choices and leaves the default unchanged.

```yaml
vpn:
  allowedDNSServers: ["9.9.9.9", "1.1.1.1"]
```

Offer only resolvers suitable for **all participating Organizations**, reachable from gateway pods over UDP and TCP port 53. Check the resolver ACL against the actual gateway pod or egress source. Each resolver can see forwarded queries. A resolver specific to an isolated Project is unsuitable for a site-wide list. An empty list offers no preset servers.

To let specific Organizations use internal DNS servers outside Kube-DC, set both of the following values. Replace the example with the actual Organization names and all node, management and other protected infrastructure networks. Keep manual entry off for Organizations that should only use presets.

```yaml
vpn:
  privateDNSOrganizations: ["acme"]
  privateDNSExcludedCIDRs: ["10.60.0.0/16", "192.168.20.0/24"]
```

Admins in these Organizations can enter RFC1918 addresses on port 53. The platform also excludes the Service and VPN pools. The API checks all current Kube-OVN subnets, including other Projects, before it saves a manual address. The manager repeats this check on reconciliation. If a new subnet overlaps a manual resolver, change the resolver or restore site DNS to recover the gateway. Explicit site presets remain available even inside excluded networks.

Verify that gateway pods can reach the resolver through the platform network. Forwarded queries come from the gateway or its egress address. This setting adds no routes for clients and preserves private answer filtering.

An Organization admin can select up to four distinct IPv4 addresses under [Custom DNS servers](/cloud/vpn-management#change-connection-settings). The gateway tries them in order on transport failures. A DNS refusal counts as an answer. The ordered list replaces the default entirely. Filtering and private console routing stay in effect. Changing a selection replaces that gateway’s pods and can briefly disconnect users. Existing profiles with VPN DNS retain their gateway address.

Before retiring a server, inspect `kubectl get vpngateways -A -o custom-columns='ORG:.metadata.namespace,NAME:.metadata.name,DNS:.spec.dnsServers'` and migrate affected gateways. Admission rejects unapproved selections. If a configured address loses approval, the manager stops that gateway with `InvalidDNSServers` until its list is corrected or cleared.

## OpenVPN certificates

The manager provisions a VPN certificate authority (CA) in each Organization's OpenBao namespace. Inspect the `VPNOpenBaoReady` reason before taking action.

| Reason | What to do |
| --- | --- |
| `Provisioned` | Continue with an OpenVPN profile test. |
| `OpenBaoPolicyBehind` | Refresh the controller policy for the installation as described below. |
| `CAMountForeign` | Stop and establish ownership of `kube-dc-vpn-ca`. An earlier Organization with the same name owns the CA. Preserve recovery material and follow the condition's instructions only after confirming the old mount can be retired. |
| `ProvisioningFailed` | Inspect the manager log for `OpenBao VPN CA provisioning failed`. The manager retries every two minutes. |

For a policy below generation 8, use a matching CLI and your controlled OpenBao root-token procedure. The example uses cluster `dc1` and its Fleet checkout.

```bash
kube-dc bootstrap openbao setup-controller-auth dc1 \
  --repo "$HOME/fleet-dc1" --refresh-policy
```

Refresh once for the installation. Keep credentials out of Git and logs. Verify that `VPNOpenBaoReady` returns to `True` with `Provisioned` before issuing profiles.

## Sign-in at connect (OpenVPN)

With `spec.openvpn.ssoAtConnect: true`, OpenVPN holds the connection until the device owner signs in through a [compatible client](/cloud/vpn#connect). A renegotiation within 12 hours needs no new sign-in. WireGuard doesn't use this flow.

- Clients need HTTPS access to Keycloak and the backend callback **before** the tunnel opens. A console reachable only inside this same tunnel cannot supply that initial sign-in.
- Check the backend public URL (`BACKEND_PUBLIC_URL`, chart `backend_url`), the Keycloak URL and the gateway's issuer URL. The gateway must reach the realm's signing keys and trust its certificate. The gateway image trusts public CAs. A private issuer outside that trust store prevents approval.
- The backend needs access to the gateway pods on TCP 9100. Keep this port internal. A gateway holds up to 256 sign-ins for five minutes each.

## Session records

With `platformEvents.enabled`, the recorder polls running gateway pods on port 9100 every 30 seconds. It emits `VPNSessionStarted` and `VPNSessionEnded` to the Organization’s feed and [event webhooks](/cloud/event-webhooks#vpn-session-events). The events include identity, device, public source and tunnel addresses, Projects, timestamps and traffic totals. Limit access and retention accordingly.

Only Organization administrators can read these session events through the platform API. An unreachable pod alone doesn't end a session record. Deleting the gateway or stopping all its pods does. With platform events off, look for `session start` and `session end` in the gateway logs.

Monitor these signals alongside gateway conditions.

| Metric | What to investigate |
| --- | --- |
| `kube_dc_vpn_gateway_ready_replicas`, `kube_dc_vpn_gateway_attachments` | Lost redundancy or unexpected attachment changes. |
| `kube_dc_vpn_gateway_sessions`, `kube_dc_vpn_gateway_peers` | Active sessions compared with configured devices. |
| `kube_dc_vpn_gateway_apply_errors_total` | Failures applying the latest peer rules. |
| `kube_dc_vpn_gateway_dns_queries_total` | Rising `forward_failed`, `forward_busy` or `refused_answer` counts. |
| `kube_dc_vpn_gateway_sso_total` | Browser approval, unsupported clients or a different person attempting to sign in. |

## GitOps

For tenant-managed declarations, enroll one ServiceAccount per Organization in a namespace controlled exclusively by platform operators.

```yaml
vpn:
  gitOpsWriters:
    - organization: acme
      serviceAccountNamespace: flux-system
      serviceAccountName: vpn-acme
```

Create the ServiceAccount. Set `spec.serviceAccountName: vpn-acme` on the Flux Kustomization in that namespace. The chart binds the writer role for `VPNGateway`, `ProjectVPNAttachment` and `VPNAccessGrant`. Admission restricts gateways to the Organization namespace and attachments and grants to its Project namespaces. The role omits `list` and `watch`.

Keep `vpn.gitOpsWriterNamespaces` restricted to operator-controlled namespaces, by default `[flux-system]`. Anyone who can mint a token for the ServiceAccount can change this Organization's VPN declarations.

Start with the [Shared and Dedicated gateway examples](https://github.com/kube-dc/kube-dc-public/tree/main/examples/vpn). An attachment has the same name as its gateway. Prefer directory group IDs in Git. A person grant is tied to the current Project membership generation, which the access service supplies. The optional `vpn.kube-dc.com/recipient-name` annotation provides a display label. Keep device keys and profiles out of Git.

## Notes for upgrades

- Upgrade CRDs, chart, manager, access sidecar, console and gateway image as a compatible set. Keep Fleet image digests aligned with their tags. Older access-sidecar permissions can produce `PlatformNotReady` or `Unavailable` during OpenVPN registration. Wait for the gateway ConfigMap if the API reports `GatewayNotReady`.
- Before enabling OpenVPN sign-in, verify every running gateway image supports it. An older image can ignore the sign-in requirement. Verify the owner challenge with a test profile.
- Gateway image changes restart the pods. Wait for the new replicas and the old pods to terminate. Recheck a real client connection. Older WireGuard downloads without an MTU can stall on large transfers. Gateways predating `v0.9.37-main.20261214.5` can block public DNS.
- For a configuration regression, restore the last compatible Fleet values and image digests. Check that the restored release enforces the same access and sign-in policy before admitting clients.

### Move or retire a gateway

For a Shared address move, provision and verify the replacement edge first. Change `vpn.shared.edgeProject` in Fleet. Verify the new endpoint and ports on each gateway before retiring the old EIp. Changing `VPN_SHARED_NETWORK_TYPE` alone can't move an existing EIp. If the profile host or port changes, issue new profiles. An unchanged DNS name can avoid replacements when the port and keys stay the same.

To retire VPN, coordinate removal of tenant grants, attachments and gateways while the controllers are running. Remove any GitOps declarations that would recreate them. Confirm device revocation and cleanup of workloads and endpoints before setting `vpn.enabled: false`. The edge layers have pruning disabled. Review the retained Organization, Project and shared EIp separately before releasing an address.

## Offer the tenant console through the VPN

Follow [Set up console access through VPN](vpn-console.md) to check the default private listener, verify sign-in alongside direct access and switch off the private path independently.
