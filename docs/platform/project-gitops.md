# Operate Project GitOps

Project GitOps is available on Kube-DC Cloud. Both charts default to off
for other installations. Read [the tenant workflow](/cloud/gitops)
before configuring access.

## Choose the enrollment mode

The static pilot uses an explicit list of Project and namespace UID pairs.
The installation instructions below describe that mode. New sites can
choose automatic enrollment **only with a qualified release**. Look for
`project-gitops` in the Starter product release record and follow the
included instructions in `bootstrap/project-gitops/README.md`. A release
without the entry cannot use the installer. Existing pilots require a
separate migration with a pause, credential cleanup and fresh approval.

For automatic enrollment, start in preview with one Organization UID.
The manager and coordinator must both have self-service enabled. Configure
`projectGitOps.entitlement` on the platform with `organizationUIDs` or
`projectUIDs`. Select `all: true` only after sizing and qualifying the site.
`excludedProjectUIDs` takes precedence. Leave the static pins empty.
For older namespaces without a creation marker, an operator can record
`entitlement.reviewedNamespaces[namespace]` as the exact
`organizationUID/projectUID/namespaceUID` after verifying ownership against
the Project status, the manager's namespace UID annotation and the live
namespace. Never add a creation marker retroactively. A conflicting marker
fails closed. The exception expires with any identity change. A replacement
namespace requires its own enrollment and consent.

The elected manager checks membership every 30 seconds. It provisions
a Project-specific credential mount under the Organization in OpenBao.
The coordinator watches enrolled namespaces and verifies current rights,
Project identity and readiness before use. Enrollment changes have a
separate generation per Project. The execution epoch applies to the
entire site. A Project admin must still connect a read-only repository,
inspect a preview and approve the selected revision before first apply.

Keep the directory manager, coordinator and policies running during
withdrawal. Check the directory for pending cleanup and investigate any
remaining writer or revoked credential. For a full removal, set
`projectGitOps.entitlement.drain: true` and wait for `data.drained` on
the private `project-gitops-directory` ConfigMap. Verify the absence of
writers and credentials before removing the components. Retained workloads
may still incur charges. Keep the Fleet watch exclusion while any tenant
Flux resources remain.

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
   A namespace that predates the creation marker can keep preview access
   with `legacyPreview: true` on that Project entry. First verify the
   Project's namespace UID in status and its manager-owned UID annotation
   against the live namespace. Keep the original creation metadata intact.
   A missing marker requires both matching UID pairs in the enrollment
   ConfigMap. An empty or conflicting marker denies access. Legacy
   Projects remain preview-only even when other Projects execute.
5. Start with `enabled: true` and `execution: false`. Preview uses the
   controller and isolated renderer. Exercise access, tenant boundaries,
   rejected inputs, sign-in and preview. Configure [GitLab or direct credentials](#optional-gitlab-and-direct-credentials)
   where needed. When GitHub is enabled, use separate GitHub App credentials.
   The App requires metadata, contents and Actions variables read access.
   Configure the exact callback `https://console.example.test/api/ui/v1/gitops/callback`
   on the origin serving the console. The host-only session cookie must reach
   the callback on that origin. The optional JSON push endpoint ends in
   `/api/ui/v1/gitops/events`. Keep callback queries, tokens, sessions and
   request bodies out of logs. The webhook is a signed wakeup. Polling is
   authoritative. Use one controller replica. Restarting it cancels pending
   browser connections.
6. For an authorized execution test, first verify the conditions below on
   the specific site. Supply the verified registry and trust settings. Keep
   execution disabled while upgrading the platform admission policy first,
   then the matching coordinator image, chart and console. Verify existing
   previews and the deny-all writer policy. Never use an older site-wide
   coordinator for a mixed installation.
7. Only after review set `fleetQualified: true` and `execution: true` at the
   site and set `execution: true` on each approved `projects[]` entry. The
   default for an omitted Project option is preview only. Select one to
   eight attested Projects. The admission policy and coordinator compare
   the selection to each Project UID and namespace UID. The chart grants
   workload patch and writer binding rights only in selected namespaces.
   Other Projects retain previews and do not receive signed push wakeups.
8. Increment `executionEpoch` to a new positive integer on enable and on
   any change to the selected Projects or their pins. The epoch is shared.
   Pause all active syncs before the change. Disconnect departing syncs
   and verify cleanup while the old role bindings still exist. Generate
   and approve a fresh preview for every sync that will execute after the
   change. Previews outside the selection cannot authorize a write. Keep
   the last epoch on disable. Replacing the enrollment ConfigMap requires
   new grants even when the number is unchanged. Enabling execution
   installs the private Flux pair and writer webhook. Test the webhook and
   native controls together before granting access to tenants. Leave
   `applications` off until the platform Application controller and its
   generated child policy have passed integration tests.

### Change the repository or workload profile

Grants bind to the installation UID and Application setting. The current
release uses a separate direct Git profile so enabling the GitHub App on a
direct-only installation preserves HTTPS and SSH grants. Older releases
can bind all methods to the App ID. In automatic mode the directory UID
and Project generation also bind each grant. Before switching profiles, inventory all
grants, confirm that owners can reconnect, pause the syncs and verify that
their writers have stopped. Rehearse reauthorization, preview, approval
and rollback in a disposable Project first. Preserve existing workload
UIDs and check their ownership before resuming.

## Optional GitLab and direct credentials

Qualify each transport on the target installation. Start with a preview
and test execution in an isolated Project. Existing GitHub App sources omit `server` and `method`.
For an installation without GitHub, set `githubApp: false` and
`githubProxy.enabled: false` in the Project GitOps chart. Keep the existing
`callbackURL` on the console origin, even then. The coordinator derives the
separate GitLab URL from it.

### Enroll a Project

1. Enable the platform's per-Organization OpenBao integration and Kubernetes
   auth at `auth/k8s-host`. Check for uses of the reserved `_kdc_gitops/`
   prefix across KV mounts. Generation 9 explicitly denies the provisioning
   manager direct data and metadata operations there. Refresh the installed
   policy with `kube-dc bootstrap openbao setup-controller-auth <cluster> --repo <fleet-repo> --refresh-policy`.
   Check the installed policy and the `kube-dc.com/openbao-policy-generation`
   annotation on `openbao/service/openbao`. Editing the annotation alone
   leaves older permissions in effect.
2. Select the live Project UID from the enrollment in `projects`. Add it to
   the platform chart. Set `gitLabOrigin` only for GitLab OAuth. Use the
   canonical HTTPS origin including any non-default port, without a path
   or trailing slash.

```yaml
# charts/kube-dc
projectGitOps:
  enabled: true
  controlNamespace: kdc-project-sync
  repositoryProjectUIDs:
    - "12345678-1234-1234-1234-123456789abc"
  gitLabOrigin: https://git.example.test
```

3. For GitLab sign-in, register one **public** application on a root-mounted
   [self-managed GitLab instance](https://docs.gitlab.com/integration/oauth_provider/).
   Turn off Confidential, select only `read_api` and `read_repository`,
   and register exactly `https://console.example.test/api/ui/v1/gitops/gitlab/callback`
   with the real tenant console origin. Configure the public application
   ID below. The [authorization code flow with PKCE](https://docs.gitlab.com/api/oauth2/)
   uses S256, one-use state and a browser proof. There is no client secret
   setting. Protect callback queries and login bodies from logs, traces and
   session recording.
4. Add approved Git peers to the Project GitOps chart. This fragment
   supplements the normal UID, admission, TLS and image settings. Replace
   the documentation addresses and placeholders. Omit both SSH fields
   until you verify the server public key through a trusted channel.

```yaml
# charts/project-gitops
execution: false
callbackURL: https://console.example.test/api/ui/v1/gitops/callback
repositoryAccess:
  baoServerName: bao.example.test
  manageBaoIngress: false
  servers:
    - host: git.example.test
      ip: 192.0.2.7
      httpsPort: 443
      gitLabClientID: public-application-id
      sshPort: 22
      sshHostKey: "ssh-ed25519 <base64-host-public-key>"
      projects:
        "12345678-1234-1234-1234-123456789abc":
          - acme/team/iac
```

A Project UID in the server map enables GitLab discovery if the server
has a client ID. Discovery considers the first 300 active membership results
with at least Maintainer access. The coordinator checks the user, role,
repository and namespace IDs and current path again during authorization.
GitLab's user token can read more repositories than the selected sync.
Use a dedicated account with narrow membership or an individual deploy key
where this matters.

The repository list restricts **direct** access only. Use an empty list for
OAuth alone. Omit `gitLabClientID` for a direct-only host. Up to 16 servers
can provide HTTPS Basic and SSH under the `git` account. Keep the serialized
server list below 96 KiB. Each needs a stable
IPv4 address and supports the Git upload-pack protocol at `/group/repo.git`.
Use host-relative paths without the suffix, including any subgroups.
Never put deploy keys, passwords, user tokens or a GitLab client secret in
Helm, Git, an Application, a ProjectSync or the tenant SecretStore.

### Self-service clone URLs

Enable `repositoryAccess.publicGit` for selected Project UIDs to let their
admins connect a publicly reachable Git service. Repository visibility
may be public or private. Each Project still needs its own enrollment,
quota, OpenBao mount and explicit authorization. This setting grants no
workload permissions. An empty Project list switches it off.

```yaml
repositoryAccess:
  baoServerName: bao.example.test
  publicGit:
    projectUIDs:
      - "12345678-1234-1234-1234-123456789abc"
    excludedDomains: [cloud.example.com]
    excludedCIDRs: [203.0.113.32/28]
    knownHosts: {}
```

Replace the example addresses. Include all public infrastructure ranges
and DNS domains used for cluster management and internal services.
Optionally set `knownHosts` to a map of approved DNS names to verified
SSH host public keys. Configured `servers` retain their separate repository
lists, ports and trust settings. Self-service access cannot override them.

1. Open **GitOps → New sync**. Choose **HTTPS credentials** and enter
   `https://git.example.com/group/project.git`. Enter a read-only username
   and token, or select **Read a public repository without credentials**.
   Failed authentication never falls back to anonymous access.
2. For SSH choose **SSH deploy key**. Enter `git@git.example.com:group/project.git`
   or `ssh://git@git.example.com/group/project.git`. If prompted, paste the
   server public key in OpenSSH format (key type and base64 data) from a
   verified provider source. Upload a separate, unencrypted, read-only
   deploy key. Never send the server's private key.
3. Check the displayed host and branch before verification. Select a folder
   and review the draft before granting access. For an IaC draft set
   `source.server` to the DNS name, `source.method` to `https` or `ssh` and
   `source.repository` to the host-relative path without `.git`. Keep
   credentials out of the manifest. Revoke before changing server trust.

A dedicated tokenless egress pod accepts DNS-name connections only from
the coordinator. It resolves absolute names for each connection, rejects
mixed or excluded IPv4 answers and dials a checked numeric address.
The reader validates TLS or the SSH host key end to end. Only TCP 443
and 22 are supported. A private CA, private routing or a custom port
requires an operator-configured server. Require an enforcing CNI and
verify the site's exclusions before enabling this option. The pod requests
10m CPU and 32 MiB memory. The regular Git pack and render limits apply.

### Trust, storage and cleanup

For configured servers the coordinator dials the pinned Git IP and port directly, verifies TLS
against the host name and rejects redirects. SSH verifies the pinned server
key. The GitHub proxy is independent. Use `servers[].ca` and `baoCA` for
private CA bundles in PEM. The OpenBao service is
`openbao-active.openbao.svc:8210` with TLS verified against `baoServerName`.
For a direct connection, enable the OpenBao TLS listener first, use
`openbao-active.openbao.svc` as the server name and supply the internal
issuer's public CA in `baoCA`. Never copy the server key to the coordinator.
For deployments terminating TLS at an existing Envoy Gateway, set
`repositoryAccess.baoGateway` to an object with its `service`, `namespace`,
Gateway `name` and HTTPS `targetPort`. The client dials Service port 443
with the OpenBao hostname for SNI and routing. This mode replaces direct
OpenBao egress. Leave `manageBaoIngress` off for gateway deployments.
If the gateway uses host networking, verify TLS from the coordinator's
network on every backend. Some CNIs require a separate egress policy
for the exact host addresses and HTTPS port. Scope it to the coordinator
and review the addresses whenever the Gateway endpoints change.
For native TLS allow only the coordinator pods. Enable `manageBaoIngress` only when there
is already an OpenBao ingress allowlist covering its other clients. A first
NetworkPolicy could otherwise isolate those pods. Verify service translation
and both directions of the network policy on the target CNI.

The manager provisions a dedicated `kube-dc-git-<ProjectUID>`
[KV v2 mount](https://openbao.org/docs/apis/secret/kv/kv-v2/) inside the
Organization namespace. The coordinator uses its projected
`kube-dc-project-gitops` audience token to obtain short-lived per-Project
leases. The role permits individual data reads and writes plus metadata
deletion for cleanup. The provisioning manager remains privileged over
mounts and policy configuration. A compromised coordinator could access
credentials across enrolled Projects. Protect both identities and backups.

The picker holds credentials in memory for up to ten minutes. Authorization
first creates a disabled private grant, then stores a single KV version
with compare-and-set and finally activates the grant. Kubernetes stores
a random reference. The coordinator refreshes GitLab tokens using version
checks. If refresh succeeds at GitLab but persistence fails, reconnect.
Credentials are bound to the grant and server trust settings. Revoke and
reconnect when changing a pin or rotating a credential.

Revocation disables the grant before deleting all versions. Failed storage
cleanup stays queued. Disconnect and confirm cleanup before removing server
settings, Project enrollment or coordinator access. Project deletion also
retires its owned mount. Revoke tokens, OAuth access and deploy keys at the
provider separately. Removing local credentials does not invalidate external
copies or historical backups.

### Resource limits and acceptance

Suspended syncs require a manual **Preview** after a push. Active GitLab
and direct sources poll branches. A changed commit anywhere in the
repository can trigger a depth-one fetch and another reconciliation. Directory
browsing also fetches a snapshot. Use small IaC repositories. Each coordinator
runs one reader subprocess at a time with an 18-second budget including
queueing. The 112 MiB Go memory target is soft. The pod limit also covers
the parent. The reader bounds the pack to 12 MiB, 12,000 objects, 24 MiB
of inflated data including delta results and 5 MiB per object. The selected
folder still has the 250-file and 5 MiB total limits. Symlinks, submodules
and executable files in that folder fail closed.

Before enabling a site, exercise GitLab sign-in, token rotation, SSH and
HTTPS against disposable repositories. Check invalid CAs and SSH pins,
cross-Project denial, loss of membership, replay, quota and pack limits.
Inspect request logs and tenant objects for credential exposure. Disconnect
during an OpenBao outage, restore it, confirm cleanup and repeat with a
deleted and re-created Project. Verify existing GitHub callbacks separately.

## Required infrastructure

| Input | Requirements |
|---|---|
| `project-gitops-tls` | `tls.crt` and `tls.key` for `project-gitops.<control>.svc`. The API server and the backend must trust the chain. Set `admissionCABundle` to base64 PEM. |
| `renderer-tls`, `renderer-client` | Renderer service certificate and key for `renderer.<control>.svc`, plus `client-ca.crt`. Issue the controller its own client certificate and key and `ca.crt`. Use dedicated trust roots. The renderer has no service account token or egress. |
| `gitops-github` when GitHub is enabled | `GITHUB_APP_ID`, `private-key.pem`, `GITHUB_CLIENT_ID`, `GITHUB_CLIENT_SECRET` and optionally a random `GITOPS_WEBHOOK_SECRET` of at least 32 bytes. Grant access only to selected repositories. |
| `artifact-publisher`, `artifact-reader` | Write credentials `REGISTRY_USER`, `REGISTRY_PASSWORD` for one private repository. Use a distinct read-only dockerconfigjson Secret for source-controller. Keep authentication challenges on the registry origin. |
| `registry-ca`, `artifact-signer`, `artifact-verification` | Registry `ca.crt` trusted only by the publishing client and the Flux source. Supply the complete CA chain for the registry host. Use an ECDSA P-256 private key in `tls.key`, and the corresponding public key in `cosign.pub`. Only the publisher needs signing material. Add a second [`.pub` key](https://fluxcd.io/flux/components/source/ocirepositories/#cosign), rotate the publisher and re-sign all active and staged bundles before retiring the old key. Verify both old and new artifacts during overlap. |
| Workload identities | SPIFFE CSI socket at `/identity/agent.sock`. Issue exact `spiffe://<trustDomain>/ns/<control>/sa/source-controller` and `.../sa/kustomize-controller` identities. Prove denial to an unrelated client. |
| Networking | Use enforced NetworkPolicy, explicit API, DNS, registry and proxy host CIDRs, and, for the GitHub App, a filtering CONNECT proxy allowing only GitHub API and OAuth endpoints. Set `admissionSourceCIDRs` to the observed API-server source addresses. Verify ingress separately from the outbound `apiCIDR`, service NAT and private CA behavior on the target CNI. Restrict all other access to control services. |
| Registry lifecycle | Encrypt private objects and backups. Exclude current and staged digests and their signature tags from garbage collection. Configure and verify cleanup of unreferenced artifacts within 24 hours before enrollment. This requires registry-side tooling. |

The alpha controller currently holds both GitHub and signing credentials.
Keep these scoped to the site. Review separate broker and signer identities
and key custody before a production rollout. No tenant or Flux pod needs a
GitHub credential.

## Select transport options

For a multi-server API, put the first backend host in `apiCIDR` and up to
seven others in `additionalAPICIDRs`. Use a separate IPv4 /32 or IPv6 /128
per host. All use `apiPort`. Verify post-translation destinations and test
each endpoint when API servers change. Configure the inbound webhook
sources separately in `admissionSourceCIDRs`.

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

Automatic enrollment allows up to 100 Projects on a site and ten per
Organization. It starts with 16 connected syncs and eight assigned writers.
Operators can configure the limits up to 300 after measuring site capacity.
One Organization can use up to one quarter of each limit, rounded up and
capped at 30. A writer consumes capacity until it closes. Projects waiting
for space do not displace existing members. Check the directory metrics
and provider usage before expanding access. A preview load test does not
establish how many active workloads a site can sustain.

The static pilot allows up to 64 enrolled Projects. Enrollment by itself reserves no
sync slots. The site still allows up to 16 connected syncs in total.
At most eight Projects may execute. Their connected syncs reserve up to
eight slots in total, including paused grants. Preview-only Projects do
not use these slots. Before selecting Projects count their existing grants.
The controller checks the limits at consent and again at initial activation.
Excess grants must be revoked or disconnected before activation.

In both modes each Project allows up to three syncs. Each sync allows 100 desired and 100
retained objects. For execution the controller estimates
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

For a planned rollback, pause each sync or revoke its grant. Disconnect
the syncs whose Projects will lose execution rights, preserving workloads.
Check the execution permit is closed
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
