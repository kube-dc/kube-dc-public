import {
  ExposureConflictDiagram,
  ExposureDecisionDiagram,
} from '@site/src/components/Diagram/CloudTopologyDiagrams';

# Service exposure guide

This guide explains how to expose workloads in a Kube-DC Project. Choose the
method by protocol and reachability: use a Gateway route for hostname-based web
traffic, a LoadBalancer Service for selected TCP or UDP ports, and a Floating IP
for direct access to a VM. Both Project network types support these methods.

> **Managed Clusters**: every annotation below also works on
> `LoadBalancer` Services **inside** a Managed Cluster. The cloud
> controller manager copies them to the platform cluster at Service creation
> time. See [Cluster management](cluster-management.md#expose-a-service-with-a-loadbalancer)
> for the Managed Cluster specifics (hostname pinning, public-IP quota).

## Quick reference

| Need | Recommended method | Result |
|------|--------------------|--------|
| HTTP or HTTPS hostname | Gateway route: ClusterIP Service + `expose-route` | Shared gateway, DNS name, optional automatic TLS, no EIP |
| Selected TCP or UDP ports | LoadBalancer Service + EIP | Address and ports dedicated to the Service |
| Direct VM access | Floating IP | One-to-one NAT to the VM |

### Restrict client addresses

For a direct EIP-backed LoadBalancer Service in a Kube-DC Project, set
`spec.loadBalancerSourceRanges` to IPv4 CIDRs allowed to connect. Omit the
field or set `[]` to add no source restriction. Use `/32` for one client
address and account for any client NAT.

```yaml
apiVersion: v1
kind: Service
metadata:
  name: private-api
spec:
  type: LoadBalancer
  loadBalancerSourceRanges:
    - 198.51.100.7/32
  selector:
    app: private-api
  ports:
    - port: 443
      targetPort: 8443
```

This filters the Service's external TCP/UDP ports on installations qualified
for Kube-DC source-range enforcement. Test from one allowed and one denied
source.

A restriction applies to the whole address, so two side effects follow when the
EIP is shared, for example with the Project gateway EIP or another Service:

- A restricted port is reserved for the Service. If a Pod's outbound traffic
  leaves the EIP from that same port, it can only reach allowed addresses.
- With a restricted TCP port, fragmented TCP packets from addresses outside
  the list are dropped for every port of the EIP. Ordinary TCP traffic isn't
  fragmented, so this rarely matters.

Use a dedicated EIP when either case matters. For a Gateway route, set its
separate JSON annotation:

```yaml
metadata:
  annotations:
    service.nlb.kube-dc.com/expose-route: "https"
    network.kube-dc.com/allowed-cidrs: '["198.51.100.7/32"]'
```

Gateway filtering requires qualified source-IP preservation, Envoy policies and
attachment admission. Service source ranges alone do not restrict the shared
Gateway. When a Gateway Service also has a LoadBalancer, its nonempty native
list must match the restrictive annotation and both exposure paths must be
qualified. Gateway-only Services created in the console and controller-managed
route-only Services use ClusterIP and allocate no EIP. Editing an existing
Gateway LoadBalancer retains its Service type and EIP binding. Its client list
requires both Gateway and direct enforcement before you can change it in the
console. Routes on the shared Gateway are created by the platform from Service
annotations; Project roles can read them but not write them.

HTTPS and restricted TLS passthrough each get a listener of their own on the
shared Gateway. HTTP and unrestricted TLS passthrough share the platform's
listeners. A new listener can have to wait: the Service then reads `Waiting`
with reason `ListenerSlot` and is published by itself once a listener is ready.
Hostnames that are already published are not affected. Each Service reports
whether its hostname is published; see
[Check whether a hostname is published](#check-whether-a-hostname-is-published).
Hostnames outside the platform domain count toward your organization's
[custom hostname limit](#custom-hostname-limit).

Hostnames are exclusive across HTTP, HTTPS, and TLS passthrough on the shared
Gateway. An exact name conflicts with an overlapping wildcard. The controller
retains your Service's hostname while its certificate or source policy is
pending, including transitions between open and restricted access. Removing
exposure releases the name after the controller confirms route and listener
withdrawal. A conflicting Gateway route stays unpublished: the Service reads
`Refused` with reason `HostnameTaken`, gets a `GatewayHostnameConflict` event,
and is retried every 10 seconds. After the other owner releases the hostname,
the next retry can publish your route.

A qualified Floating IP uses `spec.allowedCIDRs`; see
[External and floating IPs](public-floating-ips.md#restrict-floating-ip-clients).
Every list accepts at most 32 IPv4 CIDRs. Bare addresses, IPv6, malformed lists
and invalid entries alongside `/0` are rejected. `[]`, omission and `/0` request
unrestricted IPv4 access; they do not bypass other access controls.

To set the list in the console, open **Networking** > **Load Balancers**,
select **Create Load Balancer**, and enter **Allowed client IPv4 CIDRs** in the
**Reach** step. You can change the list later: open the LoadBalancer, select
**Edit**, and return to **Reach**. Empty creation leaves access open; clearing
an existing list requests open access. Leaving the field untouched preserves it.

The console enables these controls only for operator-qualified methods and
separates requested access from controller enforcement evidence. An allocated
IP or a saved manifest does not prove protection. If a LoadBalancer Service also
uses `expose-route`, **Applied** requires current controller acknowledgments for
both its direct address and Gateway route. A missing or stale acknowledgment
keeps the report **Pending**. A Service inside a managed
Kubernetes cluster uses that cluster's LoadBalancer provider; check its support
before relying on the same field there.

> **Note**: Both network types support EIPs and LoadBalancers. The difference is where EIPs are allocated from.

## Project network types

Every installation supports the `cloud` type. The `public` Project type is
available only when the provider enables it; otherwise the dashboard hides it
and the API rejects it. When both are offered, choose an `egressNetworkType`:

```yaml
apiVersion: kube-dc.com/v1
kind: Project
metadata:
  name: production
  namespace: acme
spec:
  egressNetworkType: cloud  # or "public"
```

This creates Project `production` in Organization `acme`. Kubernetes stores that Project's workload resources in the backing namespace `acme-production`.

### Cloud network (`egressNetworkType: cloud`)

- **Default EIPs** allocated from the cloud address pool
- Outbound traffic is SNATed through the Project gateway EIP
- **Can create public EIPs** by specifying `externalNetworkType: public` when the provider exposes that pool and quota is available
- **Gateway Routes** provide easy HTTPS exposure with auto-certificates
- Supports VMs, pods, and all workload types
- **Best for**: Web applications, APIs, microservices, and internal platform connectivity
- **Cost**: Provider- and plan-dependent

### Public network (`egressNetworkType: public`)

- **Default EIPs** allocated from the configured public address pool
- Outbound traffic is SNATed through the Project gateway EIP
- The default gateway EIP is allocated from the public address pool
- Supports any TCP/UDP protocol
- Supports VMs, pods, and all workload types
- **Best for**: Game servers, custom protocols, direct IP requirements
- **Cost**: Provider- and plan-dependent; public address quota still applies

### Feature comparison

| Feature | Cloud Project | Public Project |
|---------|---------------|----------------|
| **Default EIP source** | Configured cloud address pool | Configured public address pool |
| **Can get public EIPs** | When the provider exposes the pool and quota is available | Yes by default, subject to quota |
| **Can use Gateway Routes** | Yes | Yes |
| **Can use EIP + LB** | Yes | Yes |
| **Can run VMs** | Yes | Yes |
| **Can run Pods** | Yes | Yes |

---

## Part 1: Gateway routes

Use Gateway routes for hostname-based HTTP, HTTPS, or TLS passthrough in either
Project network type.

### All Service annotations reference

#### Gateway route annotations

| Annotation | Description | Example Values |
|------------|-------------|----------------|
| `expose-route` | Enable Gateway route | `http`, `https`, `tls-passthrough` |
| `pool-probe-path` | Application readiness path for HTTP and HTTPS Gateway pool moves | `/healthz` |
| `route-hostname` | Custom hostname (optional) | `api.example.com` |
| `route-port` | Target port (optional) | `8080`, `50051` |
| `tls-issuer` | Your own cert-manager Issuer (dns01, CA, self-signed, or HTTP-01 through your own ingress); default is the platform issuer | `my-dns01-issuer` |
| `tls-secret` | User-provided TLS secret | `my-tls-secret` |

#### EIP/LoadBalancer annotations

| Annotation | Description | Example Values |
|------------|-------------|----------------|
| `bind-on-default-gw-eip` | Use project's default EIP | `"true"` |
| `bind-on-eip` | Use a specific EIP by name | `my-eip` |
| `autodelete` | Delete the Service if it remains without endpoints; advanced recovery behavior, not EIP lifecycle | `"true"` |
| `create-gateway-backend` | Create Envoy Gateway backend | `"true"` |

> **Note**: Prefix is `service.nlb.kube-dc.com/`

:::warning
`autodelete` does not manage EIP cleanup. It can delete the Service when the
Service remains without endpoints. Leave it unset for normal workload
lifecycle.
:::

#### Network type annotation

| Annotation | Description | Example Values |
|------------|-------------|----------------|
| `network.kube-dc.com/external-network-type` | EIP type for auto-created EIP (set at creation, immutable) | `cloud`, `public` |

> **Tip**: Use this on a LoadBalancer service to get a public EIP in a cloud project:
> ```yaml
> annotations:
>   network.kube-dc.com/external-network-type: "public"
> ```

> **Set this when you create the Service. You cannot change it afterwards.**
> The annotation chooses which external network the Service's address is
> allocated from, and an external IP keeps the type it was allocated with for
> life. Editing the annotation on a Service that already has an address is
> rejected, so you get a clear error instead of a change that appears to work
> and does nothing.
>
> To move a workload to a different external network, create a second Service
> with the annotation you want, cut traffic over to its address, then delete the
> old one. In that order the workload always has a reachable address.
> deleting first would release the old IP before the new one is serving.

#### Status annotations (read-only)

| Annotation | Description |
|------------|-------------|
| `route-hostname-status` | Assigned hostname (set by controller) |
| `route-state` | Whether the hostname is published (`Published`, `Waiting` or `Refused`) and why; see [Check whether a hostname is published](#check-whether-a-hostname-is-published) |

> **Note**: All annotations use prefix `service.nlb.kube-dc.com/`

### Gateway route annotations (details)

Add these annotations to a `ClusterIP` Service. The platform publishes it on
the shared Gateway with a hostname (and, for `https`, a certificate) and
allocates **no EIP**. A `LoadBalancer` Service with the same annotations is
published too, but it also gets its own EIP; use one only when the Service
needs selected TCP or UDP ports as well (see Part 2).

#### Choose a readiness path for Gateway pool moves

When an operator moves your organization, the platform checks the Service hostname
through each Gateway before updating DNS. For HTTP and HTTPS routes it normally
sends `HEAD /` and retries with `GET /` if the response could be a Gateway error.
If your application returns an error at the root, set
`service.nlb.kube-dc.com/pool-probe-path: "/healthz"` on the Service. Use a
path on the same host that answers an unauthenticated GET with a 2xx or 3xx
status. The probe preserves the hostname and verifies the HTTPS certificate.
Your existing source IP restrictions apply during the move.

#### Multi-port Services

When using `expose-route`, the gateway routes traffic to a **single port** on
your Service. By default this is the first port in `spec.ports`. For every
multi-port Service, set `route-port` explicitly so a manifest reorder cannot
silently change the routed backend.

If your application listens on a non-standard port, use the `route-port` annotation to specify which port the gateway should target:

```yaml
annotations:
  service.nlb.kube-dc.com/expose-route: "https"
  service.nlb.kube-dc.com/route-port: "8080"
```

> **Note**: This applies to all route types (`http`, `https`, `tls-passthrough`). The gateway terminates TLS (for `https`) or passes it through (for `tls-passthrough`), then forwards traffic to the selected port on your service.

#### Route type comparison

| Route Type | Port | TLS | App Serves | Use Case |
|------------|------|-----|------------|----------|
| `http` | 80 | None | HTTP | Plain HTTP traffic |
| `https` | 443 | Gateway terminates | HTTP | Recommended for web traffic; automatic TLS |
| `tls-passthrough` | 443 | App terminates | HTTPS | End-to-end encryption |

### Example: HTTPS web application (recommended)

The simplest way to expose a web app with automatic TLS:

The platform issues the certificate. You don't need to create an Issuer.

#### Step 1: Deploy your application

```yaml
apiVersion: apps/v1
kind: Deployment
metadata:
  name: my-app
  namespace: acme-production
spec:
  replicas: 2
  selector:
    matchLabels:
      app: my-app
  template:
    metadata:
      labels:
        app: my-app
    spec:
      containers:
      - name: app
        image: nginx:alpine
        ports:
        - containerPort: 80
```

#### Step 2: Create a ClusterIP Service with an HTTPS route

```yaml
apiVersion: v1
kind: Service
metadata:
  name: my-app
  namespace: acme-production
  annotations:
    # Expose over HTTPS with an auto-provisioned certificate
    service.nlb.kube-dc.com/expose-route: "https"
spec:
  type: ClusterIP
  selector:
    app: my-app
  ports:
  - port: 80
    targetPort: 80
```

#### Step 3: Verify and access

```bash
# Check assigned hostname
kubectl get svc my-app -n acme-production -o jsonpath='{.metadata.annotations.service\.nlb\.kube-dc\.com/route-hostname-status}'
# Output: my-app-acme-production.example.com

# Check certificate status
kubectl get certificate -n acme-production
kubectl get challenge -n acme-production

# Test access
curl https://my-app-acme-production.example.com
```

For HTTPS routes, hostname status is set after the certificate and route are ready. This can take a few minutes. If the command returns an empty value, read the Service's route state; it says whether the hostname waits or is refused, and why:

```bash
kubectl get svc my-app -n acme-production \
  -o jsonpath='{.metadata.annotations.service\.nlb\.kube-dc\.com/route-state}'
# Output: {"state":"Waiting","reason":"Certificate","hostname":"my-app-acme-production.example.com","since":"2026-11-29T10:28:29Z"}
```

See [Check whether a hostname is published](#check-whether-a-hostname-is-published) for every state and reason.

To redirect plain HTTP requests to HTTPS, add
`service.nlb.kube-dc.com/https-redirect: "true"` (HTTPS routes only).
Applications that build absolute URLs, such as WordPress, should honour the
`X-Forwarded-Proto: https` header the Gateway sends.

### Example: Plain HTTP

For non-TLS HTTP traffic:

```yaml
apiVersion: v1
kind: Service
metadata:
  name: my-app
  namespace: acme-production
  annotations:
    service.nlb.kube-dc.com/expose-route: "http"
spec:
  type: ClusterIP
  selector:
    app: my-app
  ports:
  - port: 80
    targetPort: 80
```

Open `http://my-app-acme-production.example.com`.

### Example: TLS passthrough (Kubernetes API)

For services that handle their own TLS (like Kubernetes control planes):

```yaml
apiVersion: v1
kind: Service
metadata:
  name: cluster-api
  namespace: acme-production
  annotations:
    service.nlb.kube-dc.com/expose-route: "tls-passthrough"
spec:
  type: ClusterIP
  selector:
    app: kube-apiserver
  ports:
  - port: 6443
    targetPort: 6443
```

The Gateway listens publicly on port 443 and forwards to Service port 6443:
`https://cluster-api-acme-production.example.com`.

:::caution Configure backend TLS first
TLS passthrough does not issue a certificate or terminate TLS. The `TLSRoute`
selects a backend from the SNI hostname in the client's initial TLS handshake.
The client must therefore connect by the published hostname, and the backend
must present a certificate whose SANs include that hostname. For this example,
add `cluster-api-acme-production.example.com` to the API server certificate
before exposing it. Use a dedicated LoadBalancer address when the protocol does
not start with a TLS handshake or the backend certificate cannot cover the
Gateway hostname.
:::

### Example: Custom hostname

Override the auto-generated hostname. A Service answers on one hostname, so
the custom one **replaces** `<service>-<project>.<domain>`: the old name stops
working once the change is saved.

1. Point DNS at the platform first: a CNAME record from your hostname to the
   Service's current hostname (for a domain apex, A records to the gateway
   address). Turn off any CDN proxying (for example Cloudflare "proxied").
2. Then set the hostname, in the console (**Networking**, the service's
   exposure) or with `deploy_app domain` in an AI app. Both refuse a hostname
   that does not resolve to the gateway yet and say which record to add. A name
   under the platform domain needs no record.
3. The certificate is issued within 1 to 3 minutes; until then browsers warn.

To switch back, clear the hostname: the Service returns to its platform
hostname (a few minutes of certificate errors if the custom certificate was
already issued).

#### Verified domains

Where the platform operator requires it (a platform setting; the console
shows **Organization → Domains** only then), a hostname of your own must be
under a domain your organization has verified. An organization admin adds the
domain in the console (**Organization → Domains**) and publishes the TXT
record shown there:

```text
_kube-dc.example.com  TXT  "kube-dc-verify=<organization>-<token>"
```

The platform checks it every minute. Once verified, every Service of the
organization may use `example.com` and any name under it (`shop.example.com`,
`api.eu.example.com`). The same object in YAML, in the organization namespace:

```yaml
apiVersion: kube-dc.com/v1
kind: VerifiedDomain
metadata:
  name: example-com
  namespace: <organization>
spec:
  domain: example.com
```

With a wildcard record (`*.example.com` pointing at the platform), no
Service under the domain needs a DNS record of its own; an organization admin
can also make the domain the default for new apps (see
[Many apps under one domain](applications.md#many-apps-under-one-domain)).

`kubectl get verifieddomain -n <organization>` shows the record to add
(`status.recordName`, `status.recordValue`) and `status.verified`. Hostnames
your Services already used when the requirement was turned on keep working
without a record. A hostname that is not covered is not published: the
Service reads `Refused` with reason `DomainNotVerified` and gets a
`GatewayHostnameUnverified` event. Once the domain is verified the route
appears within a minute. Removing a domain, or the TXT record, never takes down
a route already published.

```yaml
apiVersion: v1
kind: Service
metadata:
  name: my-app
  namespace: acme-production
  annotations:
    service.nlb.kube-dc.com/expose-route: "https"
    service.nlb.kube-dc.com/route-hostname: "api.mycompany.com"
spec:
  type: ClusterIP
  selector:
    app: my-app
  ports:
  - port: 80
    targetPort: 80
```

**Note**: You must configure DNS to point `api.mycompany.com` to the Gateway IP.

An individually served custom hostname counts toward your organization's
[custom hostname limit](#custom-hostname-limit).

#### Share one wildcard certificate across Services

In **Organization → Domains**, open a verified domain and select **Wildcard HTTPS**.
This option covers a single DNS label such as `shop.example.com` or
`api.example.com`. A deeper name such as `api.eu.example.com` keeps its
individual certificate. Services still need their own HTTPS exposure and
hostname. Point the wildcard DNS record at your installation's Gateway.

Choose one certificate source:

- **Renew automatically using DNS delegation**. Save the settings, then publish
  the CNAME shown in the domain's wildcard HTTPS status. Keep this one-hop
  delegation in place for renewal. The installation must support delegated issuance.
- **Use an uploaded TLS Secret**. Select a Project namespace in your organization
  and a TLS Secret whose certificate names only `*.example.com`. Replace the
  Secret with a valid certificate and matching private key before expiry.

To serve `example.com` too, enable the apex option and point its DNS record
at the Gateway. Uploaded mode requires a separate Secret whose certificate
names only `example.com`.

Check the domain's reported certificate expiry, listener readiness and covered
hostname count. When you select **Off**, the domain lists Services waiting for
individual listeners and any additional hostname quota they require. Overlapping
listeners can temporarily disable HTTP/2 during migration. gRPC requires HTTP/2.

### Check whether a hostname is published

The platform writes the state of each Gateway route on its Service, in the
read-only annotation `service.nlb.kube-dc.com/route-state`:

```bash
kubectl get svc my-app -n acme-production \
  -o jsonpath='{.metadata.annotations.service\.nlb\.kube-dc\.com/route-state}'
```

```json
{"state":"Refused","reason":"HostnameLimit","hostname":"api.mycompany.com","since":"2026-11-29T10:28:29Z"}
```

| Field | Meaning |
|-------|---------|
| `state` | `Published`, `Waiting` or `Refused` |
| `reason` | Why the hostname is not published; absent for `Published` |
| `hostname` | The hostname the Service asks for |
| `since` | When the state, reason or hostname last changed (UTC) |

- **Published**: the hostname is served.
- **Waiting**: the platform publishes the hostname by itself once the reason
  clears. You don't need to change anything.
- **Refused**: the hostname stays unpublished until something changes: you
  pick another hostname, verify the domain, or free a custom hostname. For
  every reason except `PlatformName` the platform keeps checking, so the
  hostname is published once the cause is gone.

A waiting or refused hostname never takes down a hostname that is already
published, on this Service or any other. The exception is a change to a
restricted exposure: a new client address allow-list, or a hostname or route
type change on restricted TLS passthrough, withdraws the route while the new
setting is put in force (`Waiting`, `Policy`).

| State | Reason | What it means | What to do |
|-------|--------|---------------|------------|
| `Waiting` | `Certificate` | The certificate for the hostname is being issued. A new certificate can also wait its turn: the platform can pace the orders it sends to the public certificate authority, and renewals of certificates close to expiry are never held. | Usually nothing. For a custom hostname, check that its DNS record points at the platform. |
| `Waiting` | `CertificateIssuer` | The certificate issuer is missing or reports that it is unavailable. | Ask your platform operator to check the issuer. The hostname publishes automatically after the certificate is ready. |
| `Waiting` | `CertificateIssuer` | The platform cannot issue a certificate for the hostname yet: the certificate issuer it uses is missing or not working. Waiting alone does not clear it; the platform operator is alerted, and the hostname is published by itself once they fix the issuer. | Ask your operator if it stays. If you named your own issuer with `service.nlb.kube-dc.com/tls-issuer`, check that it exists in your project. |
| `Waiting` | `Policy` | The client address allow-list (`network.kube-dc.com/allowed-cidrs`) is being put in force. The route forwards no traffic until it is. | Wait. Ask your operator if it stays for more than a few minutes. |
| `Waiting` | `ListenerSlot` | The hostname has no listener on the shared Gateway yet. Publication is retried every minute. | Wait. Ask your operator if it stays for more than a few minutes. |
| `Waiting` | `WildcardListener` | The platform's shared listener for this domain is not ready yet. Reserved for platform domains with a shared listener; you may never see it. | Wait. |
| `Refused` | `HostnameTaken` | Another Service, another organization or the platform holds this hostname, or a wildcard that overlaps it. Retried every 10 seconds. | Choose another hostname, or remove the other exposure if it is yours. |
| `Refused` | `HostnameLimit` | Your organization uses all of its custom hostnames. Retried every minute. | Remove a custom hostname you no longer need, or ask your operator to raise the limit. |
| `Refused` | `DomainNotVerified` | The hostname is under no domain your organization has verified. Retried every minute. | Verify the domain; see [Verified domains](#verified-domains). |
| `Refused` | `PlatformName` | The platform reserves this name for itself, for example `login` or `console` under the platform domain. | Choose another hostname. |

The Service's events say the same. A waiting hostname gets a
`GatewayHostnamePending` event whose message starts with the reason, for
example `Certificate: ...`. Refusals get `GatewayHostnameConflict`
(`HostnameTaken`), `GatewayHostnameLimit`, `GatewayHostnameUnverified` or
`GatewayHostnameReserved` (`PlatformName`):

```bash
kubectl describe svc my-app -n acme-production
```

If the annotation is missing on a new Service, the platform has not finished
its first pass over it yet; check the events. A
`GatewayHostnameNotClaimable` event means the platform cannot record the
hostname for this Service. It is retried every minute. Ask your operator if it
stays.

### Custom hostname limit

Each organization can publish a limited number of custom hostnames. A custom
hostname is any name outside the platform domain, such as `api.mycompany.com`.
Generated names (`<service>-<project-namespace>.<platform-domain>`) and other
names under the platform domain don't count. Each individually served custom hostname consumes one entry.
A serving organization wildcard consumes one entry and its optional apex
consumes one more. Services covered by either listener use no individual
entry. During release, check `status.wholeDomain.remaining.additionalCount`
for the additional entries your Services need.

The default limit is 64 custom hostnames per organization. Your operator can
set another limit for your organization. Read the count and the limit from the
Organization:

```bash
kubectl get organization acme -n acme \
  -o jsonpath='{.status.quotaUsage.customHostnames}'
# Output: {"hard":"64","used":"3"}
```

`hard` is the limit and `used` is the number of custom hostnames counted. If
`used` is missing, the platform doesn't count custom hostnames yet, and no
limit applies.

When the organization is at its limit:

- A new custom hostname that needs its own entry is refused (`Refused`, reason `HostnameLimit`). It is
  retried every minute and published as soon as a count is free or the limit
  is raised.
- Moving a published Service to another individually served custom hostname needs a free count
  too, because the new name is taken before the old one is released. At the
  limit the change is refused and the old hostname keeps serving.
- Hostnames that are already published keep working, also if the limit is
  later lowered below what the organization uses.

An individual entry is freed when the Service stops using that hostname: you remove the
`route-hostname` annotation or `expose-route`, change the hostname, or delete
the Service.

### Example: User-Provided Certificate

Use your own TLS certificate instead of auto-provisioning:

```bash
# First, create your TLS secret
kubectl create secret tls my-tls-secret \
  --cert=path/to/tls.crt \
  --key=path/to/tls.key \
  -n acme-production
```

```yaml
apiVersion: v1
kind: Service
metadata:
  name: my-app
  namespace: acme-production
  annotations:
    service.nlb.kube-dc.com/expose-route: "https"
    service.nlb.kube-dc.com/tls-secret: "my-tls-secret"
    service.nlb.kube-dc.com/route-hostname: "secure.mycompany.com"
spec:
  type: ClusterIP
  selector:
    app: my-app
  ports:
  - port: 80
    targetPort: 80
```

The certificate in `my-tls-secret` must include `secure.mycompany.com` in its
SANs and chain to a CA trusted by your clients.

### gRPC

The `expose-route` annotation creates an `HTTPRoute`, even when a Service port sets `appProtocol: kubernetes.io/h2c`. It does not create a `GRPCRoute` or configure an HTTP/2 backend. To expose gRPC, use a dedicated LoadBalancer Service with an EIP. See [Part 2: EIP-based exposure](#part-2-eip-based-exposure-both-project-types).

---

## Part 2: EIP-based exposure (both Project types)

Both cloud and public projects can use EIPs and LoadBalancer services.

### Default EIP allocation

| Project Type | Default EIP Source | Can Request |
|--------------|-------------------|-------------|
| Cloud | Configured cloud address pool | `cloud`; `public` when the provider exposes that pool and quota is available |
| Public | Configured public address pool | `public`; other types depend on provider configuration and quota |

> **When to use an EIP, and when to use a Gateway Route:**
> - Use **Gateway Routes** for HTTP/HTTPS/TLS passthrough (automatic TLS for HTTPS)
> - Use **EIPs** for gRPC and other TCP/UDP protocols, VMs, or when you need a dedicated IP

## How EIPs work

External IPs (EIPs) provide addresses for your Project from a provider-configured external network.

### Default Gateway EIP

Every Project automatically gets a default EIP (`default-gw`) for outbound
SNAT. A LoadBalancer Service uses it only when you set
`bind-on-default-gw-eip: "true"`; otherwise the platform can allocate a
Service-specific EIP.

### Create an extra EIP

For services that need dedicated IPs:

```yaml
apiVersion: kube-dc.com/v1
kind: EIp
metadata:
  name: web-server-eip
  namespace: acme-production
spec:
  externalNetworkType: public  # or "cloud"
```

**EIP Types:**

| `externalNetworkType` | Description | Use Case |
|-----------------------|-------------|----------|
| `cloud` | Address from the cloud network | Internal platform connectivity and outbound SNAT |
| `public` | Dedicated public IP | Direct access, static IP, VMs |

> **Tip**: When your provider offers public addresses to cloud Projects, request a public EIP for workloads that need a dedicated internet-routable IP.

## LoadBalancer Service annotations

| Annotation | Description |
|------------|-------------|
| `service.nlb.kube-dc.com/bind-on-default-gw-eip: "true"` | Use project's default EIP |
| `service.nlb.kube-dc.com/bind-on-eip: "eip-name"` | Use a specific EIP |

## Example: Web server on default EIP

```yaml
apiVersion: v1
kind: Service
metadata:
  name: nginx-lb
  namespace: acme-production
  annotations:
    service.nlb.kube-dc.com/bind-on-default-gw-eip: "true"
spec:
  type: LoadBalancer
  selector:
    app: nginx
  ports:
  - name: http
    port: 80
    targetPort: 80
  - name: https
    port: 443
    targetPort: 443
```

## Example: Service on dedicated EIP

```yaml
# Step 1: Create dedicated EIP
apiVersion: kube-dc.com/v1
kind: EIp
metadata:
  name: api-eip
  namespace: acme-production
spec:
  externalNetworkType: public
---
# Step 2: Bind service to the EIP
apiVersion: v1
kind: Service
metadata:
  name: api-lb
  namespace: acme-production
  annotations:
    service.nlb.kube-dc.com/bind-on-eip: "api-eip"
spec:
  type: LoadBalancer
  selector:
    app: api-server
  ports:
  - port: 443
    targetPort: 443
```

## Example: VM SSH access

Expose SSH access to a virtual machine:

```yaml
apiVersion: v1
kind: Service
metadata:
  name: vm-ssh
  namespace: acme-production
  annotations:
    service.nlb.kube-dc.com/bind-on-default-gw-eip: "true"
spec:
  type: LoadBalancer
  selector:
    vm.kubevirt.io/name: my-vm  # Target VM name
  ports:
  - name: ssh
    port: 2222      # External port
    targetPort: 22  # Internal SSH port
```

## Floating IPs (FIPs)

Floating IPs map an internal IP directly to an EIP, providing 1:1 NAT. For detailed FIP management, see [External and floating IPs](public-floating-ips.md).

### When to use FIPs

- Direct IP mapping for VMs
- Whole-VM exposure across many ports
- Protocols that are awkward to model as individual Service ports

### Create a FIP for a VM

Use `vmTarget` to point a FIP at a VM. The controller reads the named interface address from the running VirtualMachineInstance status, so the VM must be running and that interface must report an IP:

```yaml
apiVersion: kube-dc.com/v1
kind: FIp
metadata:
  name: vm-fip
  namespace: acme-production
spec:
  externalNetworkType: public
  vmTarget:
    vmName: ubuntu
    interfaceName: vpc_net_0
```

### Important limitation: FIP and LoadBalancer conflicts

**A pod/VM cannot simultaneously serve as:**
1. A target for a **public FIP**
2. A backend for a **cloud-network LoadBalancer** service

This is because public FIPs create source-based policy routes that redirect ALL outbound traffic from that IP to the public gateway, breaking cloud-network services.

**Example conflict:**

<details data-github-only>
<summary>Diagram source for GitHub</summary>

```
Pod IP: 10.0.0.30
├── Public FIP → Routes all traffic to public gateway (198.51.100.1)
└── Cloud LoadBalancer → Expects traffic via cloud gateway (100.65.0.1) ❌ BROKEN
```

</details>

<ExposureConflictDiagram />

**Workarounds:**
- Use separate pods for FIP targets and cloud-service backends
- Use the same network type for both (all public or all cloud)
- Choose one exposure method per pod

---

## Part 3: Choosing the right approach

### Decision tree

<details data-github-only>
<summary>Diagram source for GitHub</summary>

```
┌─────────────────────────────────────────────────────────────┐
│                  What are you exposing?                     │
└─────────────────────────────────────────────────────────────┘
                            │
            ┌───────────────┼───────────────┐
            ▼               ▼               ▼
      Web App/API      VM Direct       Custom Protocol
            │           Access              │
            │               │               │
            ▼               ▼               ▼
   ┌─────────────┐   ┌───────────┐   ┌───────────────┐
   │ Any Project │   │Any Project│   │  Any Project  │
   │expose-route │   │  EIP+FIP  │   │   EIP + LB    │
   │   : https   │   │(public IP)│   │  (any proto)  │
   └─────────────┘   └───────────┘   └───────────────┘
```

</details>

<ExposureDecisionDiagram />

### Comparison table

| Feature | Gateway route (any Project) | EIP + LoadBalancer (any Project) |
|---------|------------------------|----------------------------|
| **IP Address** | Shared Gateway IP | Dedicated per EIP |
| **Protocols** | HTTP, HTTPS, TLS passthrough | Any TCP/UDP |
| **TLS Termination** | Gateway (auto-cert) | Application |
| **Cost** | Provider- and plan-dependent | Provider- and plan-dependent |
| **Setup** | Simple annotation | EIP + Service config |
| **DNS** | Auto hostname | Manual |
| **Best For** | Web apps, APIs | VMs, game servers |

---

## Part 4: Advanced topics

### Envoy Gateway backend

Use the `create-gateway-backend` annotation on a **LoadBalancer** Service to
register an Envoy Gateway Backend for advanced routing scenarios. Prefer
`expose-route` unless you are also managing the route yourself.

```yaml
apiVersion: v1
kind: Service
metadata:
  name: my-backend
  namespace: acme-production
  annotations:
    service.nlb.kube-dc.com/create-gateway-backend: "true"
spec:
  type: LoadBalancer
  selector:
    app: my-app
  ports:
  - port: 8080
    targetPort: 8080
```

This creates an Envoy Gateway `Backend` resource, enabling:
- Cross-namespace routing from Gateway
- Custom backend policies
- Advanced load balancing configurations


### Namespace-scoped Ingress controller

For advanced HTTP routing beyond Gateway capabilities, deploy a dedicated ingress-nginx:

This chart creates namespace-scoped Roles and RoleBindings, so installation
requires the Project `admin` role. A `developer` can operate supported workload
resources but cannot install this RBAC. Render and validate the chart against
the server before installing it.
```yaml
# ingress-values.yaml
controller:
  ingressClassResource:
    enabled: false
  scope:
    enabled: true
    namespace: acme-production
  admissionWebhooks:
    enabled: false
  service:
    annotations:
      service.nlb.kube-dc.com/bind-on-default-gw-eip: "true"
rbac:
  create: true
  scope: true
defaultBackend:
  enabled: false
```

```bash
helm install ingress ingress-nginx/ingress-nginx \
  --namespace acme-production \
  --values ingress-values.yaml
```

---

## Troubleshooting

### Gateway routes

```bash
# Check route hostname was assigned
kubectl get svc my-app -o yaml | grep route-hostname-status

# Check whether the hostname is published, waits or is refused, and why
kubectl get svc my-app -n acme-production \
  -o jsonpath='{.metadata.annotations.service\.nlb\.kube-dc\.com/route-state}'
kubectl describe svc my-app -n acme-production

# Check certificate status
kubectl get certificate -n acme-production
kubectl describe certificate my-app-tls -n acme-production

# Check HTTPRoute created
kubectl get httproute -n acme-production

```

The platform Gateway and controller run outside your Project permissions. If
the Project resources above are healthy but the route still fails, provide the
Service name and Project name to support.

### EIP and LoadBalancer

```bash
# Check EIP status
kubectl get eip -n acme-production
kubectl describe eip my-eip -n acme-production

# Check LoadBalancer external IP
kubectl get svc -n acme-production

# Check service events
kubectl describe svc my-lb -n acme-production
```

### Common issues

| Issue | Cause | Solution |
|-------|-------|----------|
| No hostname assigned | Missing `expose-route` annotation | Add annotation |
| Hostname status empty for HTTPS | Certificate is still pending (`route-state` reads `Waiting`, `Certificate`) | Check `kubectl get certificate,challenge -n acme-production` |
| `route-state` reads `Waiting` | The platform publishes the hostname by itself once the reason clears | See [the reasons](#check-whether-a-hostname-is-published); ask your operator if it stays |
| `route-state` reads `Refused` | Hostname held by another owner, organization at its custom hostname limit, domain not verified, or a reserved platform name | Act on the reason; see [the reasons](#check-whether-a-hostname-is-published) |
| Certificate not ready | ACME challenge pending, DNS not pointing at the Gateway, or quota prevents solver pod creation | Check DNS for custom hostnames and make sure the project has free CPU/memory for cert-manager HTTP-01 solver pods |
| 503 error | Backend not ready | Check pod status |
| EIP pending | No available IPs | Check subnet capacity |
| Connection timeout | DNS not configured | Point DNS to Gateway/EIP |
| Cloud LB stopped working after FIP created | FIP policy route conflict | Use separate pods or delete FIP (see [limitation](#important-limitation-fip-and-loadbalancer-conflicts)) |

---

## Summary

| Need | Resource or annotation | Result |
|------|------------------------|--------|
| Automatic HTTPS | ClusterIP + `expose-route: https` | Gateway terminates TLS and assigns a hostname |
| Plain HTTP | ClusterIP + `expose-route: http` | Gateway serves HTTP |
| End-to-end TLS | ClusterIP + `expose-route: tls-passthrough` | Application terminates TLS; public listener is 443 |
| Reuse Project gateway EIP | LoadBalancer + `bind-on-default-gw-eip: "true"` | Selected ports share the gateway address |
| Use a selected EIP | LoadBalancer + `bind-on-eip: "name"` | Selected ports use that address |
| Direct VM mapping | `FIp` | One-to-one NAT to the VM |
