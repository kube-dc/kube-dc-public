# Operate Project GitOps

Project GitOps is an opt-in alpha. Both charts default to off. This runbook
covers preparation and controlled testing. General availability requires a
separate release decision. Read [the tenant workflow](/cloud/gitops)
before enrolling a Project.

## Installation order

1. Confirm the Kubernetes and Flux CRDs and admission features on a disposable
   copy of the target distribution. The reference lab uses Kubernetes 1.36.2
   and Flux 2.10.2. Verify supported releases and security fixes before pinning
   a site. Render the Fleet watch exclusion for source and kustomize controllers
   with `--watch-label-selector=!gitops.kube-dc.com/shard`. Check the installed
   arguments after upgrade, restart and bootstrap. Restrict privileged Fleet
   references to the dedicated control namespace independently.
2. Install the additive CRDs from the matching platform release. Reserve a
   namespace such as `kdc-project-sync`. Exclude tenants, inherited grants,
   other controllers and generic workloads. Check RoleBindings, group
   memberships, token issuers, impersonation, Secret access, logs, network
   access and any aggregate roles. A watch selector alone grants no isolation.
3. Stage the platform role templates, Project count quota and native admission
   policies with `projectGitOps.enabled`, the matching `controlNamespace` and
   quota from one to three. Confirm these are effective before accepting
   drafts. The standard Project admin role needs the explicit connect verb.
   The console adapter requires the existing console API single replica,
   Recreate and no autoscaling. Verify the backend's trusted CA bundle for
   the control service. Keep any public enrollment closed during installation.
   Preview requires the admission CA. The ProjectSync webhook verifies both
   UIDs using current API reads. The platform admission policies deny drafts
   until the enrollment ConfigMap and a matching initialized count quota
   are present. Deletion remains available during an outage.
4. Use the separate `project-gitops` Helm chart in the reserved namespace.
   Configure an immutable controller image, site ID, fixed callback URL,
   explicit network endpoints and the approved Projects. Each entry contains
   `organization`, `project`, `projectUID` and `namespaceUID`. Verify the
   Project's Ready state, namespace attestation and owning Organization. Do
   not reuse pins after a namespace or Project has been replaced.
5. Start with `enabled: true` and `execution: false`. Preview uses the
   controller and isolated renderer. Exercise access, tenant boundaries,
   rejected inputs, sign-in and preview. Use separate GitHub App credentials.
   The App requires metadata, contents and Actions variables read access.
   Configure the exact callback `https://console.example.test/api/ui/v1/gitops/callback`
   on the origin serving the console. The host-only session cookie must reach
   the callback on that origin. The optional JSON push endpoint ends in
   `/api/ui/v1/gitops/events`. Keep callback queries, tokens, sessions and
   request bodies out of logs. The webhook is a signed wakeup. Polling is
   authoritative. Use one controller replica. Restarting it cancels pending
   browser connections.
6. For an authorized execution test, first verify the conditions below on
   the specific site. Supply the verified registry and trust settings. Only
   after review set `fleetQualified: true` and `execution: true`. Increment
   `executionEpoch` to a new positive integer each time execution is enabled.
   Keep the last value on disable. A replaced enrollment ConfigMap requires
   new grants even when the number is unchanged. Enabling execution
   installs the private Flux pair and writer webhook. Test the webhook and
   native controls together before granting access to tenants. Leave
   `applications` off until the platform Application controller and its
   generated child policy have passed integration tests.

## Required infrastructure

| Input | Requirements |
|---|---|
| `project-gitops-tls` | `tls.crt` and `tls.key` for `project-gitops.<control>.svc`. The API server and the backend must trust the chain. Set `admissionCABundle` to base64 PEM. |
| `renderer-tls`, `renderer-client` | Renderer service certificate and key for `renderer.<control>.svc`, plus `client-ca.crt`. Issue the controller its own client certificate and key and `ca.crt`. Use dedicated trust roots. The renderer has no service account token or egress. |
| `gitops-github` | `GITHUB_APP_ID`, `private-key.pem`, `GITHUB_CLIENT_ID`, `GITHUB_CLIENT_SECRET` and optionally a random `GITOPS_WEBHOOK_SECRET` of at least 32 bytes. Grant access only to selected repositories. |
| `artifact-publisher`, `artifact-reader` | Write credentials `REGISTRY_USER`, `REGISTRY_PASSWORD` for one private repository. Use a distinct read-only dockerconfigjson Secret for source-controller. Keep authentication challenges on the registry origin. |
| `registry-ca`, `artifact-signer`, `artifact-verification` | Registry `ca.crt`, an ECDSA P-256 private key in `tls.key`, and the corresponding public key in `cosign.pub`. Only the publisher needs signing material. Rotate by trusting both public keys first and re-signing active bundles before retiring the old key. |
| Workload identities | SPIFFE CSI socket at `/identity/agent.sock`. Issue exact `spiffe://<trustDomain>/ns/<control>/sa/source-controller` and `.../sa/kustomize-controller` identities. Prove denial to an unrelated client. |
| Networking | Use enforced NetworkPolicy, explicit API, DNS, registry and proxy host CIDRs, and a filtering CONNECT proxy allowing only GitHub API and OAuth endpoints. Set `admissionSourceCIDRs` to the observed API-server source addresses. Verify ingress separately from the outbound `apiCIDR`, service NAT and private CA behavior on the target CNI. Restrict all other access to control services. |
| Registry lifecycle | Encrypt private objects and backups. Exclude current and staged digests and their signature tags from garbage collection. Configure and verify cleanup of unreferenced artifacts within 24 hours before enrollment. This requires registry-side tooling. |

The alpha controller currently holds both GitHub and signing credentials.
Keep these scoped to the site. Review separate broker and signer identities
and key custody before a production rollout. No tenant or Flux pod needs a
GitHub credential.

## Select transport options

Schedule the plane on workers separate from API servers. The chart excludes
nodes labelled as control-plane, master or etcd. Check node roles independently
and repeat the test after changes to scheduling or CNI. Kubernetes
[NetworkPolicy permits traffic to the pod's own node](https://kubernetes.io/docs/concepts/services-networking/network-policies/).
A node with a local API server can defeat an API egress denial. Verify that
neither renderer nor proxy can reach the API. Never grant them service account
tokens. For DNS translated before policy evaluation, `dnsPods: true` also
allows port 53 to `k8s-app: kube-dns` in `kube-system`.

Set `certManager.enabled: true` and `certManager.clusterIssuer` to an approved
internal ClusterIssuer to issue the coordinator service certificate. The
backend trust bundle and `admissionCABundle` must match that issuer. Only
trusted operators may request certificates for those service identities.
The chart creates a private renderer CA and a namespaced Issuer for the
two renderer leaves. Keep issuance and access to the CA key restricted.
The chart maps the renderer Secret's `ca.crt` to `client-ca.crt`.
New TLS handshakes reload the leaf keys after
[cert-manager renewal](https://cert-manager.io/docs/usage/certificate/).
Plan root replacement separately with an overlap period, updated trust
bundles and controlled restarts. Never mount a CA signing key into a pod.

To use the built-in IPv4 CONNECT proxy, set `githubProxy.enabled: true`,
leave `proxyURL` and `proxyCIDR` empty and supply `githubProxy.cidrs`.
Review the public IPv4 prefixes in the `web` and `api` sections of
[GitHub metadata](https://api.github.com/meta) and monitor
[changes to those ranges](https://docs.github.com/en/authentication/keeping-your-account-and-data-secure/about-githubs-ip-addresses).
The proxy admits only `github.com:443` and `api.github.com:443`, checks each
resolved address, and leaves certificate verification with the coordinator.
It caps concurrency at 16 tunnels and closes idle tunnels after a minute.
It requests 10m CPU and 32 MiB memory and has limits of 250m and 96 MiB.
Check reachability after prefix changes. Do not broaden egress on failure.

## Check capacity and failures

The alpha permits at most eight connected syncs per site, three per Project,
and 100 desired and 100 retained objects per sync. The controller estimates
worst-interval recurring reads per GitHub installation, limits enrollment
to 2,250 estimated requests per hour and rate-limits provider reads at 3,500
per hour. Actual usage varies with directory depth, changes, retries and
callbacks. Begin with a single small sync. Do not extrapolate the one-object
measurements to full manifests.

A suspended request ends after invalid input, an ownership conflict or a
limit refusal. Retry transient errors at most twice after the original
attempt. The status records the deadline and attempt count across a restart.
A new manual request has its own per-sync budget. A healthy observation
lists that sync's private claims once and reads each workload directly.
A stalled rollout with 100 objects waits at least 50 seconds between scheduled
observations. Admission always rechecks the individual claim.

To save GitHub requests during approval and signature verification, the
coordinator holds up to eight validated plans in memory, one per sync, for
at most two minutes of reuse. The cache key includes grant identity and
generation, source, target UIDs, policy profile and selected tree. A hit
still requires live ownership checks and the same promotion checks. The
coordinator drops a plan after staging and sweeps expired entries every 30
seconds. Account for up to about 16 MiB of serialized plans plus Go and
rendering overhead. Never use a memory dump as a support attachment.

Each of the four execution pods requests 50m CPU, 96 MiB of memory and
64 MiB of ephemeral storage. Each is capped at one CPU, 384 MiB of memory
and 512 MiB of ephemeral storage. This excludes the API server, identity
issuer, registry, proxy, renderer client traffic and customer workloads.

Check public status first. Correlate the sync UID with its private grant,
execution, Flux inventory and API audit events. Inspect only the metadata
and bounded conditions required for the incident. Verify the source
signature, digest and actual writer identity. A failed quota check can
leave a partially applied set. Keep the last known inventory and investigate
before retrying. Never bypass verification or relax admission to recover.

## Stop and rollback

Pause each sync or revoke its grant. Check the execution permit is closed
and both the impersonation and target RoleBindings are absent. If the
controller is unavailable, block the private writer identities first,
stop the tenant pair, verify denial, then restore the controller to finish
cleanup. Inspect pending records after a crash. A five-minute permit is an
upper bound on new writes under a lost authorization renewal. In-flight
requests can finish. For a committed create with no recorded UID, cleanup
keeps the reservation for up to two minutes while the object is absent.
It checks again using a direct API read, verifies the ownership marker,
Flux labels and approved projection, and uses UID and resourceVersion
preconditions to detach. Verify that the site's maximum admitted write
duration fits this drain window before enabling execution. Check live
UIDs and billing independently.

The Project manager sets `kube-dc.com/project-deleting` before draining
workloads. Both admission and the coordinator stop authorizing writes at
that point. If namespaced access disappears, the sweeper checks the
namespace UID using a separate read. A missing namespace or replacement
UID allows cleanup of the private state. A permissions error alone keeps
the records for investigation. Keep the name-scoped namespace read grant
until cleanup has finished.

Disconnect while the cleanup controller, role grants and admission policies
are still running. Confirm the original workload UIDs remain and their
management labels are gone. Verify the private records, writers and Flux
objects have drained before removing a Project from the chart or disabling
execution. Keep CRDs, the namespace reservation and Fleet exclusions until
all private objects are gone. Deleting a CRD is destructive.
