import {VpnInstallDiagram} from '@site/src/components/Diagram/VpnDiagrams';

# Enable VPN access

Use this guide to offer VPN to Organizations during installation or to add it to an existing management cluster. VPN is **off by default**. You can offer Shared gateways on a platform address, Dedicated gateways on tenant addresses, or both. With VPN enabled, standard installations include [private tenant console access](vpn-console.md) by default.

<VpnInstallDiagram />

## Before you begin

Use the `kube-dc` CLI, Fleet starter, CRDs, chart, manager, gateway image and console from compatible releases. For a new installation, run `kube-dc bootstrap init --help` and check that it lists `--vpn` before you prepare the overlay. Run the checks below with the management cluster's kubeconfig. The examples use `dc1` as the cluster name and `$HOME/fleet-dc1` as its Fleet repository. Substitute your own values.

| Requirement | What to check |
| --- | --- |
| Access runtime | The installation uses `--installation-kind=kube-dc`, KubeVirt, OpenBao and [managed SSH](managed-vm-ssh.md). VPN uses the access sidecar and directory journal. The installer refuses `--vpn` with `--no-kubevirt` or `cloudsigma`. |
| Fleet starter | Check `bootstrap/add-cluster.sh` for both `scaffold-capability: vpn-edge-v1` and `scaffold-capability: vpn-console-auto-v1`. The original v0.9.40-rc3 bundle predates automatic console access and per-gateway DNS. Use a matching bundle with both markers and a `VPNGateway` CRD that includes `spec.dnsServers`. |
| Network ranges | Confirm the Kubernetes Service CIDR. Keep the VPN link and client pools disjoint from each other, Project, Pod, Service, external and client-side networks. Projects on the same gateway must have distinct ranges. |
| Nodes | The gateway needs `/dev/net/tun` and `NET_ADMIN`. OpenVPN also needs `MKNOD`. Allow 50 millicores and 64 MiB of requests per gateway pod. A Shared rollout needs room for a replacement pod. Dedicated gateways need two eligible nodes. |
| OpenVPN | The controller's OpenBao policy must be at generation 8 or later. [Check the VPN certificate authority](vpn.md#openvpn-certificates) before offering this client. |

For capacity planning, reserve one `/26` client range per gateway and a `/29` link for every gateway and every Project attachment. Check [the pool defaults and an example](vpn.md#chart-values).

## Choose the endpoint

The installer creates an internal Organization named `platform-vpn` and a Project named `edge`. The Project has no tenant workloads. Its external IP resource (EIp), `vpn-shared`, serves Shared gateways across Organizations. Each gateway gets a separate port for each enabled transport.

| Who needs access | `VPN_SHARED_NETWORK_TYPE` | `VPN_ADVERTISED_HOST` | Network setup |
| --- | --- | --- | --- |
| Internet clients, directly | `public` | Empty for the EIp, or a dedicated DNS name | Route the public EIp and permit the Shared ports. |
| Company network only | `cloud` | Usually empty | Route the private EIp from client networks. |
| Internet clients via a forwarding firewall | `cloud` | Firewall address or DNS name | Forward the Shared range or translate individual ports to the private EIp. |

The network type is fixed when the EIp is created. If you omit the override, the installer follows `DEFAULT_EIP_NETWORK_TYPE`. The `public` choice requires a declared public network. For a fresh public attachment, have **two free addresses** in the pool. The shared EIp uses the router's address and the allocator keeps one in reserve. Earlier allocator versions can consume an additional address. See [address planning](networking-external.md#how-many-addresses-a-project-takes).

### Open the client ports

| Destination | Allow from client networks |
| --- | --- |
| Shared EIp | UDP `51820–52819` by default. Allow TCP over the same range if you offer Shared OpenVPN over TCP. Use your actual `vpn.shared.portRange` if customized. |
| Dedicated EIp | By default, UDP `51820` for WireGuard and UDP or TCP `1194` for OpenVPN. Open any custom platform ports instead when configured. |

Shared gateways inherit `vpn.shared.advertisedHost` when configured. Dedicated gateways default to their EIp.

If a router sits in front of the platform, choose how it forwards traffic.

- **One rule for the Shared range.** Preserve port numbers across the range and point the advertised hostname at the router.
- **Individual rules per gateway.** Open the advertised ports on the router and forward them to the platform ports on the EIp. See the [port forwarding example](vpn.md#forward-ports-on-an-external-router).

Test each enabled transport from outside the router before distributing profiles.

### Set up DNS for the endpoint

An empty advertised host puts the address in the profile. For a stable hostname, create an explicit A record for `vpn.example.com` pointing to the EIp or forwarding firewall. Enter the hostname without a scheme or port. The installation’s wildcard record typically points to the HTTPS entry point and can silently send VPN traffic to the wrong address.

The endpoint name must resolve **before** the tunnel connects. If people use the same profile inside and outside the company network, check the advertised port from both locations. With matching port numbers, internal DNS can return the private EIp and public DNS can return the firewall address. With port translation, internal clients also need a route through a router that translates the port. For example, a profile that uses TCP `443` cannot reach a gateway listening on TCP `52002` through a DNS change alone.

## A new installation

1. Follow [Phase 3 of the installation guide](installation-guide.md#33-run-kube-dc-bootstrap-init). Add `--vpn` to your complete `kube-dc bootstrap init` command. To override the network and advertise a firewall name, include these arguments.

   ```text
   --vpn
   --set VPN_SHARED_NETWORK_TYPE=cloud
   --set VPN_ADVERTISED_HOST=vpn.example.com
   ```

   For a direct public endpoint, use `--set VPN_SHARED_NETWORK_TYPE=public` and omit the host override to start with the assigned IP. In a saved input file, the switch is `KUBE_DC_INIT_VPN=true`.

2. Run the full command with `--dry-run`. Check the planned network, advertised host, `vpn-edge.yaml` and VPN values on the `kube-dc` HelmRelease. Confirm that `SVC_CIDR` matches the API server's Service range.
3. Apply the reviewed plan following the installation guide. After Flux reconciles, [verify the installation](#verify-the-installation).

The generated overlay already includes both Flux resources described below. If a previous run created an overlay without VPN, finish the resume without `--vpn` and follow the existing-installation procedure. Resume cannot add the missing resources.

## An installation that exists

Make the changes in the target cluster’s Fleet overlay. The examples assume the default namespaces and Flux source. Review existing settings and merge any existing `vpn` values instead of replacing them.

1. Check for name conflicts. In a site without a VPN edge, both commands should return no matching objects.

   ```bash
   kubectl get organization -A --field-selector metadata.name=platform-vpn
   kubectl get namespace platform-vpn platform-vpn-edge --ignore-not-found
   ```

   If either name is in use, identify the owner before proceeding. Reuse an existing platform edge only after verifying its ownership and configuration. Never reuse a tenant's Organization for the platform edge.

2. Check that the release's CRDs are installed. For a Dedicated-only installation you can skip steps 3 and 4 and omit `shared` in step 5.

   ```bash
   kubectl get crd vpngateways.kube-dc.com projectvpnattachments.kube-dc.com \
     vpnaccessgrants.security.kube-dc.com vpndevices.security.kube-dc.com \
     vpnpeersets.security.kube-dc.com
   ```

3. Copy `platform/vpn-edge/` from the matching Fleet starter if it's missing. Set the following keys in `clusters/dc1/cluster-config.env`. This example uses a direct public address.

   ```dotenv
   VPN_SHARED_NETWORK_TYPE=public
   VPN_ADVERTISED_HOST=
   ```

4. Save the [VPN edge Flux resources](/examples/vpn/vpn-edge.yaml) as `clusters/dc1/vpn-edge.yaml`. Add `- vpn-edge.yaml` to the existing `resources` list in `clusters/dc1/kustomization.yaml`. The `vpn-edge` resource waits for the Project to become ready. Then `vpn-edge-address` waits for the EIp. Both use `prune: false` to protect the shared endpoint.

5. In `clusters/dc1/platform.yaml`, append this operation to the existing JSON patch for the `kube-dc` HelmRelease. Flux fills the variables from `cluster-config`. If there's already a `/spec/values/vpn` operation, edit that operation.

   ```yaml
   - op: add
     path: /spec/values/vpn
     value:
       enabled: true
       serviceCIDR: ${SVC_CIDR}
       shared:
         edgeProject: platform-vpn/edge
         advertisedHost: "${VPN_ADVERTISED_HOST}"
   ```

6. Review [Organization scope and limits](vpn.md#chart-values) before committing. For a pilot, add `organizations: [acme]` alongside `enabled`, using your pilot Organization’s name. Commit and push the overlay to the Fleet source. Wait for Flux to apply it.

## Console access and custom DNS

Review the `vpn` values in the same HelmRelease before applying the overlay.

- The starter sets `privateConsole: auto`. [Verify the private listener](vpn-console.md#verify-the-listener-before-switching-dns) and test the console using VPN DNS. For a staged rollout use `prepare` followed by `enabled`. To opt out set `disabled`. Sites with a Fleet listener keep their existing `consoleHosts` configuration.
- To change the default resolver or offer per-gateway choices, [configure DNS upstreams](vpn.md#tunnel-dns-upstream) with `dnsUpstream` and `allowedDNSServers`. To allow manual entry of private resolvers outside Kube-DC, set `privateDNSOrganizations` and `privateDNSExcludedCIDRs`. A public answer can work when clients already have a direct path. A private console needs its own HTTPS route.

## Verify the installation

For Shared gateways, run the following checks after the management cluster settles.

```bash
kubectl -n flux-system get kustomizations vpn-edge vpn-edge-address
kubectl -n platform-vpn get project edge
kubectl -n platform-vpn-edge get eip vpn-shared \
  -o custom-columns='NETWORK:.spec.externalNetworkType,ADDRESS:.status.ipAddress'
kube-dc bootstrap accept dc1
```

Both Kustomizations should be ready. The address should be populated on the intended network. Flux retries the edge every two minutes while the manager starts. The internal Project is labeled `kube-dc.com/internal: vpn-edge`. The manager waits for Fleet to create its EIp.

Check the `vpn/shared-address` result. A missing edge layer skips that check, as expected for Dedicated-only setups. A missing address, wrong network or unresolvable advertised name needs attention. If the public hostname resolves to the EIp **and** another address, remove the extra answers. A hostname pointing elsewhere can indicate a forwarding firewall or an unintended wildcard. Confirm the path from an outside client even if the overall verdict passes.

For either gateway type, [verify Organization readiness and run an access test](vpn.md#verify). A successful installation check alone doesn't test UDP, a device handshake or Project isolation.

## What's next

- [Operate VPN gateways](vpn.md) to manage Organization eligibility, capacity, OpenVPN, upgrades and recovery.
- [Offer the tenant console through VPN](vpn-console.md) while keeping direct access.
- Give Organization administrators the [gateway setup guide](/cloud/vpn-management) and members the [connection guide](/cloud/vpn).
