import {VpnConsoleDiagram} from '@site/src/components/Diagram/VpnDiagrams';

# Set up console access through VPN

Enabling VPN on a standard installation also enables private tenant console access. Both Shared and Dedicated gateways support it. Users keep their normal HTTPS URL, sign-in and permissions. You can leave direct tenant access and the platform admin entry point in place.

<VpnConsoleDiagram />

## Before you begin

- [Enable VPN](installation-vpn.md) and [verify Project access](vpn.md#verify) with a test device. Use a chart with `vpn.privateConsole` and compatible manager, access sidecar and gateway releases.
- Identify the exact tenant console, Keycloak and backend hostnames. Verify the existing HTTPS certificates and direct sign-in. The example uses `console.example.com`, `login.example.com` and `backend.example.com`.
- Confirm that Envoy Gateway is installed and the cluster's network policy implementation enforces ingress rules. Check that the existing certificate ReferenceGrants permit the Gateway namespace to use the intended certificates. If you use a private CA, client devices need to trust it.
- Plan the first connection. If the tenant console is inaccessible before connecting, an Organization administrator can [issue the first profile](/cloud/vpn-management#give-someone-a-profile). OpenVPN sign-in at connect also requires pre-tunnel access to the identity provider and callback. Keep an independent operator access path.

## How the private path works

When an active peer uses VPN DNS, the gateway returns its own tunnel IPv4 address for the three exact names. It returns no alternative IPv6 or HTTPS address hints for those names. Other requests still follow the [tunnel DNS policy](vpn.md#tunnel-dns-upstream).

The manager allocates one `/26` from `vpn.clientPool` per gateway. The first usable address is the gateway and tunnel DNS server. For example, a gateway assigned `172.29.0.64/26` uses `172.29.0.65`. A client might get `172.29.0.67`. Use the gateway address from the profile for tests. It is independent of the upstream resolvers.

The device already has a route to the gateway. On TCP 443 the gateway checks the active peer and relays the TLS connection through its platform interface to one fixed Service, `vpn-console.envoy-gateway-system.svc:443`. The destination must be inside the configured Service CIDR. The private HTTPS listener holds the certificates. Tenants cannot select the upstream.

This path adds no internet default route, general route into the platform network, Kubernetes API endpoint or admin listener. The setting applies to all participating gateways on the installation. Turning it on doesn't restrict the existing public listener.

## Install the private listener

### Chart-managed listener

With `vpn.enabled: true`, the default `vpn.privateConsole: auto` installs the listener and enables its three hostnames in VPN DNS. This also applies on upgrade. The chart skips the listener when VPN is off, the installation lacks any of the three hostnames, or `vpn.consoleHosts` already points at a Fleet-managed listener. On a standard installation, [verify the listener](#verify-the-listener-before-switching-dns) and [test both paths](#verify-both-paths). No additional manifests are needed.

To keep direct access only, explicitly set `vpn.privateConsole: disabled` and leave `vpn.consoleHosts` empty. To stage the rollout before activation, merge this setting into the `kube-dc` HelmRelease before enabling VPN or upgrading.

```yaml
vpn:
  privateConsole: prepare
```

Apply the change. The chart creates the ClusterIP listener, policy and three routes while gateways continue to use their existing DNS. It reads `frontend.gateway.hostname`, the HTTPS origin in `manager.keycloakSecret.url` and `backend.gateway.hostname`. It uses the release namespace and Service ports, the configured VPN namespace, and the standard certificates and Keycloak Service listed below. Check the certificate ReferenceGrants before switching traffic.

Continue with [listener verification](#verify-the-listener-before-switching-dns). Skip the standalone manifests.

### Externally managed listener

If Fleet already manages `vpn-console` or you need other certificates, namespaces or paths, keep the existing `vpn.consoleHosts` with the standalone listener. For a new external listener, set `vpn.privateConsole: disabled` before installing it and add `vpn.consoleHosts` only after verification. A single owner must manage these resources.

The following example assumes a Fleet repository with `flux-system` as its Flux source, a `cluster-config` ConfigMap and the standard namespaces. Replace `dc1` with your cluster name. Review the files before committing.

| Download | Save in the Fleet repository | Purpose |
| --- | --- | --- |
| [Private HTTPS listener](/examples/vpn/console.yaml) | `platform/vpn-console/console.yaml` | Dedicated EnvoyProxy, GatewayClass, NetworkPolicy, Gateway and three HTTPRoutes. |
| [Component resources](/examples/vpn/kustomization.yaml) | `platform/vpn-console/kustomization.yaml` | Includes the listener manifest. |
| [Flux Kustomization](/examples/vpn/vpn-console.yaml) | `clusters/dc1/vpn-console.yaml` | Applies the component after the platform and substitutes the installation's names. |

1. Check `DOMAIN` and `KEYCLOAK_HOSTNAME` in `clusters/dc1/cluster-config.env`. The example derives `console.${DOMAIN}` and `backend.${DOMAIN}` and uses `${KEYCLOAK_HOSTNAME}` as supplied. If your installation uses other names, update both listener and route hostnames, certificates and the chart setting below.
2. Check the Service and Secret references against your site.

   | Listener | Upstream in the example | Paths | TLS Secret |
   | --- | --- | --- | --- |
   | Console | `kube-dc-frontend:8080` in `kube-dc` | `/`, including the console's API proxy | `kube-dc-frontend-tls` |
   | Login | `keycloak:80` in `keycloak` | `/realms`, `/resources`, `/.well-known` | `${KEYCLOAK_HOSTNAME}-tls` |
   | Backend | `kube-dc-backend:8080` in `kube-dc` | `/api/ui/v1`, `/api/project-console`, `/api/vpn` | `kube-dc-backend-tls` |

3. Check that the NetworkPolicy selects the dedicated proxy pods and admits only generated VPN pods in `kube-dc-vpn`. Adjust the namespace selector for a custom `vpn.namespace`. Check for other policies that allow broader ingress. Keep the listener Service type `ClusterIP`.
4. Add `- vpn-console.yaml` to the existing `resources` in `clusters/dc1/kustomization.yaml`. Commit and push this change first. Keep `vpn.consoleHosts` empty while you verify the listener.

## Verify the listener before switching DNS

Run the following checks on the management cluster.

```bash
kubectl -n flux-system get kustomization vpn-console
kubectl -n envoy-gateway-system describe gateway.gateway.networking.k8s.io vpn-console
kubectl -n envoy-gateway-system get service vpn-console
kubectl -n kube-dc describe httproute vpn-console-console vpn-console-backend
kubectl -n keycloak describe httproute vpn-console-login
```

Confirm that the Gateway is programmed, each listener has one attached route, and the routes report `Accepted=True` and `ResolvedRefs=True`. The Service should have a cluster IP and no external address.

Test TLS without changing public DNS. In one terminal, open a local port forward.

```bash
kubectl -n envoy-gateway-system port-forward service/vpn-console 18463:443
```

In another terminal, substitute your hostnames and an existing test realm for `acme`. The connection override preserves the requested hostname and TLS verification.

```bash
curl --noproxy '*' --connect-to '::127.0.0.1:18463' -sS -o /dev/null \
  -w '%{http_code}\n' https://console.example.com/runtime-config.json
curl --noproxy '*' --connect-to '::127.0.0.1:18463' -sS -o /dev/null \
  -w '%{http_code}\n' https://login.example.com/realms/acme/.well-known/openid-configuration
curl --noproxy '*' --connect-to '::127.0.0.1:18463' -sS -o /dev/null \
  -w '%{http_code}\n' https://backend.example.com/api/ui/v1/vpn/orgs/acme/gateways
```

Expect `200`, `200` and `401`. The unauthenticated request must still require credentials. Resolve any certificate error before continuing. Stop the port forward with Ctrl+C. This checks the listener. The device test below checks the actual VPN path.

## Enable the three names

For a **chart-managed listener** already in `auto` mode, skip this step. For a staged rollout, change `vpn.privateConsole` from `prepare` to `enabled`. The chart uses the same three hostnames for DNS and HTTPS.

For an **externally managed listener**, merge this list into the existing `vpn` values on the `kube-dc` HelmRelease. Keep the order **console, login, backend**. Use three distinct DNS names without schemes, ports or paths.

```yaml
vpn:
  consoleHosts:
    - console.example.com
    - login.example.com
    - backend.example.com
```

Commit and push the overlay. The chart passes `VPN_CONSOLE_HOSTS` to the manager and backend access sidecar. The manager replaces gateway pods. Allow for client reconnections. Wait for old replicas to terminate before testing.

```bash
kubectl -n kube-dc rollout status deployment/kube-dc-manager
kubectl -n kube-dc rollout status deployment/kube-dc-backend
kubectl -n kube-dc-vpn get deployments,pods
```

## Verify both paths

1. From outside the installation, [connect a test device](/cloud/vpn#open-the-console-through-the-vpn) using **Use VPN DNS**. Check **Latest handshake** for WireGuard.
2. Query the tunnel resolver. Replace `172.29.0.1` with the gateway address from the profile and replace the example hostnames.

   ```bash
   dig +short @172.29.0.1 console.example.com A
   dig +short @172.29.0.1 login.example.com A
   dig +short @172.29.0.1 backend.example.com A
   ```

   Expect the gateway's tunnel address for all three. Check that the admin hostname doesn't receive this override.

3. Open a fresh browser session, sign in at the normal tenant console URL and load **Account → VPN**. Check the remote addresses for console and login in the browser's network tools. If they use the direct address, check for cached DNS, an existing connection or an independent browser resolver.
4. Confirm that the account can still reach only authorized Projects. Test a public website. Then disconnect and repeat direct tenant and admin access checks from a network that permits them. A WireGuard profile with **Keep device DNS** should also follow the normal direct path.
5. Revoke the test devices and remove temporary access.

If the DNS answer is correct but HTTPS fails, check the Service address against `vpn.serviceCIDR`, gateway pod readiness, proxy selectors, ingress policies and certificate references. If the browser signs in but a resource is denied, compare the account's permissions on the direct path before changing VPN policy.

## Roll back the optional path

For a chart-managed listener, set `vpn.privateConsole: prepare` first. Wait for gateway replacement, verify direct access and Project connectivity, then set `vpn.privateConsole: disabled` to remove the listener.

For an externally managed listener, set `vpn.privateConsole: disabled` and `vpn.consoleHosts: []` together in the Fleet values first. This prevents the chart from trying to take over the Fleet listener. Wait for gateway replacement and verify direct access and Project connectivity. Then remove the `vpn-console.yaml` entry from the cluster overlay if you want Flux to prune the private listener. Keep any shared certificates and ReferenceGrants needed by normal ingress. The VPN edge and tenant gateways can remain enabled.
