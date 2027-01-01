# Qualify a tenant security update

Use a verified Starter artifact and a separate review for each installation.
An RKE2 host update, an overlay network change and a new default applied to
tenant pods each have a different failure boundary. Schedule them separately.

## Choose a release and check ownership

1. Select the product release and verify the Starter OCI digest through the
   normal installer workflow. Keep the resolved artifact digest, product
   release, CLI version, Fleet commit and prior site revision together. Check
   the target's minimum CLI version before replacing shared files.
2. In a Starter containing the review tools, inspect
   `bootstrap/component-lock.json`. Its pins come from `bootstrap/release-pins.env`.
   The declarations index includes dormant overlays. Compare the selected
   Helm chart, rendered resources, active image digests, operator versions,
   generated resources and host versions with the live installation. A chart
   may select more images than appear in the source files.
3. Run this command from the verified **target** Starter. The cluster argument
   is the path under `clusters/` in the installed repository.

   ```bash
   python3 scripts/review_fleet_upgrade.py --target . --site /path/to/installed-fleet --cluster region/site
   ```

   Exit 0 means the compared inputs match. Exit 3 requires review. Exit 2
   means invalid or incomplete inputs. The command only reads files. The
   manifest checks detect drift after extraction. They cannot authenticate
   an artifact supplied by an untrusted source.
4. For a Starter-managed site, use the normal shared-tree upgrade workflow
   and review site pins separately. Inspect all other sites listed before
   merging a shared change. For an independently managed Fleet repository,
   keep its layout, controller ownership and disabled features. Map target
   pins onto the actual sources in a site branch. Without a trusted baseline
   every difference needs owner review. Keep a custom network build with its
   own chart, image repository, tag, digest and NAT image until that exact
   combination passes acceptance.
5. For a new installation, render the generated site and assert the resulting
   versions. Confirm exactly one owner installs the system upgrade controller
   and its CRD. The generated stack must contain no active upgrade Plan.

## Continuously review patches

Schedule the following read-only check on an operator runner with a dedicated
management kubeconfig and read access to nodes and the relevant system pods.

```bash
python3 scripts/cloud_patch_watch.py --kubeconfig /path/to/management-config
```

Exit 1 requests patch or branch review. Exit 2 means the check was incomplete.
The tool compares selected runtime tags with public stable GitHub releases.
Review vendor advisories, supported branches, fixed builds and image digests
separately. Include OS, kernel, firmware, container runtime, KubeVirt, CDI,
CNI, DNS, policy engine, identity, storage, managed control planes and
service operators in the release review. A matching version does not prove a
system safe. Never use the newest tag from the feed as an automatic rollout.

## Qualify the exact target

- Check the active image digests of the platform manager and managed
  Kubernetes controller, the installed chart, admission bindings and
  namespace selectors. During a staged upgrade these components can run
  different versions. Check the user of each running datastore process
  separately from the manager's security context.
- Test restrictive admission on the workload template, Pod, init containers
  and ephemeral debug containers. Verify non-root execution, disabled
  privilege escalation, dropped capabilities and the effective seccomp
  profile. Test network capability restrictions separately. Confirm that
  an authorized tenant can request a Floating IP and a LoadBalancer without
  OVN credentials, then check the resulting network bindings.
- Baseline project readiness, application probes, VMI and launcher identities,
  mounted volumes, database replication, certificate status, node pressure,
  Helm and Flux conditions, OVN port bindings, gateways and NAT rules.
  Verify recovery before changing versions. Keep the encrypted etcd snapshot
  and server token off the control-plane node. Verify the storage recovery
  procedure separately. An etcd snapshot does not contain volume data.
- Follow the [management cluster upgrade guide](upgrading-management-cluster.md).
  Pause after **each** host. Test a new login and an authenticated request,
  database failover recovery, VMs, DNS, workload reads and writes and the
  actual Helm release states. Check for repeated installer jobs even when the
  upgrade Plan reports completion. A single control-plane installation needs
  an explicit management outage window.
- Before a network change, check removed schema fields and existing enum
  values. Back up the OVN databases. Include controller restarts, DNS
  replacement and an entire project reconciliation interval in the test.
  Monitor DNS and an application continuously. Check both the northbound
  logical switch port and the bound southbound port against the assigned
  MAC and addresses. Include bridge, masquerade, managed services and both
  resolver NICs. Verify guest connectivity, external ingress and return
  paths independently.
- Use two controlled organizations with overlapping project CIDRs. Confirm
  each tenant can use its own service before and after the other-tenant check
  on the same host and across hosts. Check realm-scoped access, anonymous
  rejection, sibling authorization and scoped DNS. A timeout alone cannot
  establish isolation.
- Record the actual target digests, source commits, topology, test results,
  observed interruptions and recovery evidence. Hold promotion if any
  control disappears on reconciliation, supported workload fails, backup
  cannot be verified or the site's disruption budget is exceeded.

## Qualify monitoring on an existing installation

For a 0.9.41 target, use the matching published CLI and Starter and the
release's upgrade guide. Read `bootstrap/wiring/telemetry.md` in the
verified Starter. Copying shared files leaves each site's monitoring
selection in place. Check the actual selection again after reconciliation.

1. Before an upgrade, record where each Project writes metrics and logs.
   Keep the installed tenant format. Verify existing ownership if names
   identify tenants. Save the active release, access assignments, folders
   and dashboards. Restore an export in a separate database before cutover.
2. Use a disposable Project and an approved staff account. Record a known
   dashboard, a recent metric and a log entry. Check ingestion, billing
   freshness and platform notification delivery. Repeat these observations
   after each change. Keep Project alerts paused during the migration.
3. Verify administrator sign-in and Project access before moving readers.
   Qualify the store connections next. Then replace superseded network
   allowances and check the effective policies. Reapplying an older policy
   can restore access because Kubernetes adds the permissions of policies
   selecting the same Pod.
4. Test delivery in an approved rehearsal using a dedicated mailbox.
   Confirm silence, expiry, firing after logout and resolution. A relay
   accepting a message and the recipient seeing it are separate checks.
   Keep mail credentials in platform settings when using platform email.
5. If any observation fails, keep alert settings closed. Restore the last
   verified release and configuration together. Check sign-in, data and
   delivery again. Keep the site on hold until the release owner accepts
   the complete isolation, recovery and delivery records for that site.

## Upgrade controllers with existing Managed Clusters

Review each site separately. A controller update can restart the management
autoscaler and replace guest API Pods even if Helm shows only two changed
Deployments. Keep host, network, chart and storage changes in separate
maintenance plans unless their combined effects have been rehearsed.

1. Record the management cluster UID, each guest UID, worker readiness and
   lease renewal, DNS availability, load balancer addresses, volume bindings
   and datastore member identities. Record pre-existing failures. Verify
   the live and proposed Helm renders including Fleet post-renderers.
2. Run `scripts/manager_preflight.py` from the target Starter against the
   verified images. Select the actual provider. Resolve any
   [encryption conflict](managed-k8s-etcd-encryption.md#review-an-encryption-conflict-before-an-upgrade)
   before approval. An API restart approval cannot override this check.
3. Restore a current backup for every guest in isolation. Verify quorum,
   a test write on the restored copy and the recovery procedure for each
   replica count. A controller-only recovery receipt is limited to the
   recorded site, images, members and snapshots. Stop if the datastore
   template or membership would change. Legacy members running as UID 0
   require a separate offline storage migration before in-place recovery.
4. Review the exact list of potential API replacements. Verify owner
   references, surge capacity, a zero unavailable budget and placement.
   Approve only the reviewed deployments with `--approve-api-rollout`.
   Keep the previous image digests and Fleet revision available for rollback.
5. Probe the normal client route with authenticated fresh and persistent
   connections. Use a client on the right network for private addresses.
   A port forward to a single API Pod cannot verify endpoint continuity.
   If a guest loses service, pause further sites and investigate before
   reverting the affected controller pins. Never revert a datastore by
   changing the controller image.
6. Verify controller versions, leader leases and Service reconciliation.
   Wait for every guest API revision and its endpoints to settle. Compare
   worker leases, DNS, storage and load balancers with the baseline. Verify
   on-demand backups and isolated restores, then check the next scheduled
   run independently. Remove temporary probes and recovery volumes.

## Check one host at a time

The Starter includes `scripts/upgrade_health.py`. Use a trusted copy from the
verified release for both Starter and independently maintained Fleet sites.
Run it outside the cluster being serviced. The Kubernetes calls are read-only.
The site supplies a separate, trusted probe executable. Use only a probe you
have reviewed, since it receives the caller's environment and kubeconfig.

1. Run `inspect` for a diagnostic inventory. Keep the output private. It
   contains object names. Resolve the storage and service issues it reports.
   Verify backups, expected disruption and restore access separately.
2. Evacuate the selected node. Record any intentionally stopped guests and
   their recovery checks separately. A stopped guest has no running VMI to
   compare. Select a single node in the reviewed upgrade Plan.
3. Run `before` with that node name and the exact reviewed RKE2 version.
   Use a new private record path outside the Fleet repository. A successful
   check creates the record without overwriting an existing file.
4. Only after a successful preflight, apply the reviewed one-host Plan.
   Keep external availability monitoring running through the entire change.
   Restore planned services and verify guest data. Run `after` with the same
   probe and record. A clean result is one condition for the next host.

```bash
python3 scripts/upgrade_health.py inspect --kubeconfig "$MGMT_CONFIG"
python3 scripts/upgrade_health.py before --kubeconfig "$MGMT_CONFIG" \
  --record "$PRIVATE_RECORD" --probe "$SITE_PROBE" --node "$NODE" --version "$RKE2_VERSION"
# Perform the separately reviewed maintenance step only after all checks pass.
python3 scripts/upgrade_health.py after --kubeconfig "$MGMT_CONFIG" \
  --record "$PRIVATE_RECORD" --probe "$SITE_PROBE"
```

The probe runs without arguments and receives `KUBECONFIG`. It must exit
zero within 90 seconds only after a fresh login, an authenticated backend
read, a project DNS lookup with the expected answer and a successful service
request. Include a guest check, a test data read and write and replication
checks appropriate to the site. Use dedicated test identities and workloads.
Keep diagnostics in the site's protected logs. The tool discards probe output.
Do not place tokens or passwords in commands or records.

For sites with a public QCOW2 image mirror, pass the same
`--mirror-url "$PUBLIC_IMAGE_URL"` to each command. Pick a stable, known
image served directly over HTTPS. The check requests bytes 0 through 31,
verifies the range, length and QCOW2 signature and compares the sample,
URL, total size and ETag across checks. It rejects redirects, credentials
and query strings. The record stores a digest. A successful range read
cannot establish the integrity of the full image. Continue monitoring the
URL during changes, and verify image checksums separately.

Both maintenance checks require two healthy samples at least 60 seconds
apart. They check the API, nodes, storage attachments, controllers, running
VMs, projects, organizations, DNS, Flux and installed operators. They check
Rook Ceph health and reconciliation, explicit single-copy Rook block and
object pool settings,
CloudNativePG instance readiness, OpenBao seal state and
leadership, certificates and RKE2 Helm installer activity where installed.
The post-check compares the cluster UID, node versions, tracked workload
identities, attached volumes, resolver templates and probe digest with the
record. A new installer Job during the upgrade is expected. A changing Job
UID between settle samples blocks progress. Already deleting managed services
are excluded from the initial set. Loss of a previously ready service blocks.
A single-copy local store requires separate maintenance and recovery planning.
Check the actual pool placement and remaining space before changing replication.
Do not infer redundancy from a Ready storage operator.

The checks require permission to read these resources across namespaces and
list CRDs. Exit 1 means a failed health check. Exit 2 means incomplete input
or execution. Stop on any nonzero exit. An empty or partial inventory, stale
operator status, two successful samples or a successful upgrade Job cannot
establish uninterrupted application availability. Keep site-specific tests
and ongoing monitoring in the release decision. The tool never starts the
next Plan.

## Qualify storage credentials and recovery

For installations using Rook, follow the version-matched
[CephX migration guide](https://rook.io/docs/rook/v1.19/Storage-Configuration/Advanced/cephx-key-rotation/).
Keep old keys active during migration. Inventory the actual storage
clients, including any external consumers and CephFS mounts. Confirm
kernel and CSI support on every eligible worker. A new key in a Secret
alone says nothing about credentials held by existing mounts.

1. Before rotation, test a file restore on separate storage. Use a disposable
   claim, write and sync a known sample, take a snapshot, then restore to a
   different claim. Compare checksums on another worker. Write to the restored
   copy and confirm the source remains unchanged. Repeat after key retirement.
2. Follow the site evacuation plan for clients using the old generation.
   On kernel RBD sites, match attachments to node device mappings and image
   watchers, then correlate client IDs with authenticated monitor sessions.
   Identify remaining sessions even if the mount inventory is clean.
   A plugin restart cannot migrate a kernel mount that still uses the old key.
3. Before retiring a prior generation, require the intended client generation
   on all mounts, no unexplained sessions, tested recovery and an independent
   copy of important data. Never copy a site's key generation to another
   installation. Retain the previous generation again before the next rotation.
4. Only restrict allowed ciphers after verifying every entity and rotating
   key type, including service keys. Verify the effective monitor settings,
   data access and provisioning again. Keep key material out of reports.
5. Exercise the management snapshot separately. Use the version-matched
   [etcd restore tool](https://etcd.io/docs/v3.6/op-guide/recovery/) on an
   isolated data directory. Verify the restored revision and key count.
   A full recovery exercise also needs the correct server token and a test
   of the restored control plane, volumes and object data.

## Maintain the public OS image bucket

Only for sites where **every** object in the dedicated `cdi-os-images`
bucket is intended for anonymous reads, the Fleet Kustomization targeting
`./platform/cdi-os-mirror` can add the following field under `spec`.

```yaml
components:
  - ./components/policy-recovery
```

This switches the existing policy job to a two-minute check. It uses
the existing bucket credentials and needs no Kubernetes token. It only
recreates a missing GetObject policy. An existing policy, including one
denying access, is preserved. Alert separately on failed Jobs and anonymous
range reads. A reset can interrupt downloads until recovery runs. Avoid
concurrent policy writers. Before making the bucket private, suspend the
Job in Fleet, wait for any active Job to finish and change the catalog
and access policy together. Removing the component alone restores the
base job that periodically overwrites the policy. Keep tenant buckets,
licensed images and private files out of this workflow. A path prefix
does not make a file private.

## Opt in project controls

These options require the corresponding manager and chart release. Verify
the site uses the dual-network attachment webhook, the OVN steering guard,
native validating admission policies and Kyverno `policies.kyverno.io/v1`
mutation support. Use **exact** project namespace names. All lists default
to empty.

| Fleet input | Effect |
|---|---|
| `TENANT_WORKLOAD_WARN_PROJECTS` | Warn and audit container security violations in selected projects. |
| `TENANT_WORKLOAD_ENFORCE_PROJECTS` | Deny and audit those violations. A project can appear in only one workload list. |
| `TENANT_SECCOMP_WARN_PROJECTS` | Require the other restrictive settings while warning on missing RuntimeDefault. |
| `TENANT_NETWORK_CAPABILITY_PROJECTS` | Forbid NET_ADMIN and NET_RAW additions and require DROP ALL or an explicit NET_RAW drop. |
| `KUBE_DC_APP_RUNTIME_PROFILES` | JSON object keyed by project namespace or namespace/application, with uid, gid and optional userNamespaces. |
| `TENANT_ALLOW_CONTROLLER_BUILDS` | Opt into the pinned, controller-created rootless builder exception after qualification. |
| `OVN_DATABASE_IPV4` | Comma-separated node and Service IPv4 destinations for the project router database guard. |
| `TENANT_PORT_SECURITY_PROJECTS` | List such as `["example-lab"]`. Stamp primary and project OVN port security on new pod creation and protect those annotations on updates. |
| `VPC_DNS_SECURE_PROJECTS` | Exact list for DNS admission and reconciliation. Migrate one resolver at a time. |
| `VPC_DNS_SECURE_IMAGE` | Digest-pinned resolver image for the selected projects. |
| `VPC_DNS_IMAGE` | Controller-wide source for all project resolvers. Changing this can replace every resolver. Keep unchanged until the site passes the controller restart test. |

For existing interfaces, first check whether the installed Kube-OVN build
supports applying port security to a running pod. Test one ordinary workload
and one supported VM with verified single-source MAC and IP addresses.
Inspect both OVN databases before and after the change. Verify the actual
guest address and confirm each interface is bound and up. An annotation
alone is insufficient. Where live updates do not converge, schedule a
controlled replacement and retest. Check admission separately for future
pod creations and ensure an update cannot remove the protection.

The policy targets the standard project attachment. Qualify custom networks,
additional VM interfaces and secondary addresses separately. Verify exception
ownership for VPNs and other network administrators. Keep privileged builders
outside tenant projects. Test Restricted admission against ordinary workloads
before enforcing it. Check VM launchers separately.

### Require explicit container security settings

Start with warnings. Exercise deployments, Jobs, scheduled tasks, database
backups and restores, VM launch and recovery. Migrate each image to a
nonzero UID with permissions for its writable paths. An example pod spec
for an application that needs no special capabilities follows.

```yaml
securityContext:
  runAsNonRoot: true
  runAsUser: 65532
  seccompProfile:
    type: RuntimeDefault
containers:
  - name: app
    image: registry.example.org/app:v1
    securityContext:
      allowPrivilegeEscalation: false
      capabilities:
        drop: ["ALL"]
```

These policies check new pods, debug container updates and common workload
templates on creation and update. They include init containers. The effective
seccomp profile must be RuntimeDefault. Only NET_BIND_SERVICE may be added.
Workloads cannot request privileged mode, host paths or host namespaces.
Keep the existing baseline and project policies enabled. These extra checks
cover selected controls from the
[Kubernetes Pod Security Standards](https://kubernetes.io/docs/concepts/security/pod-security-standards/).

The sole launcher exception on creation requires the exact
`system:serviceaccount:kubevirt:kubevirt-controller` caller, the launcher
label and a controlling `kubevirt.io/v1` VirtualMachineInstance owner.
Test a different KubeVirt installation in warning mode first. There are
no automatic VPN, builder or managed-service exceptions. Separate special
workloads and restrict who can deploy them before opting a project into
enforcement. Templates that already violate the rules can be blocked on
their next update, and existing pods can be blocked on recreation. Move
the project back to warnings in Fleet if legitimate workloads are affected.
Verify replacement pods and failed controllers again.

### Migrate Applications to non-root and user namespaces

Serving, release and warm Application containers default to UID and GID
1000, even when `apps.runtimeProfiles` is empty. This changes existing
deployments during reconciliation. Before upgrading the manager, inventory
the current identities and test each image with its actual volume permissions.
Supply a profile for images that require another nonzero identity, such as 101.
Rebuild images that require UID 0. Keep the qualified rollback image available.

Select exact Application keys after testing each image. The operator owns
these settings. A project key covers every Application in the namespace,
including previews. A more specific namespace/application key takes precedence.
Check a new preview separately if only the parent has an exact entry.

```yaml
apps:
  runtimeProfiles:
    acme-web/shop:
      uid: 1000
      gid: 1000
      userNamespaces: true
tenantWorkloadSecurity:
  networkProjects: ["acme-web", "acme-archives"]
  enforceProjects: ["acme-web"]
  seccompWarnProjects: ["acme-archives"]
```

The controller requires a UID and GID between 1 and 65535. It disables
automatic service account token mounts and service links and sets the
application container to non-root, RuntimeDefault, no privilege escalation
and drop ALL. It reasserts the profile when rendering a pin or warm copy.
Release command pods inherit the profile. A profile change can roll the
Deployment. Test secret files, release commands, writable paths and
rollback images first. An Application with a persistent claim can use
Recreate and require downtime. Keep claim group ownership compatible.

The optional user namespace sets `hostUsers: false`. Kubernetes documents
[beta support in 1.35](https://v1-35.docs.kubernetes.io/docs/concepts/workloads/pods/user-namespaces/)
and [stable support starting with 1.36](https://kubernetes.io/docs/concepts/workloads/pods/user-namespaces/).
Test the actual runtime on every eligible kernel and storage class. Include
projected volumes, a disposable claim, remounting on another worker and
application-level checks. Require independent UID mappings, the expected
container UID, zero effective capabilities and a ready endpoint. Keep
user namespaces and non-root admission independent. A user namespace
still shares the kernel. Do not blanket-mutate operator-managed databases,
VM launchers or build pods.

For project admission, choose one of warning, interim or enforcement.
The interim list rejects privileged or UID 0 ordinary containers and
requires all the other listed settings except the explicit RuntimeDefault
profile. The full rule continues to warn on missing profiles. Check init
and ephemeral containers and scheduled backups as well as running pods.
After correcting the backup templates, run a new backup and restore, then
move the project into enforcement. Network restrictions are independent.
A controller-created launcher can still need a separately qualified
capability profile for a new network binding.

When building Applications on site, first qualify an isolated builder.
The optional controller build exception requires an enabled Application
controller and builds, a digest-pinned image, an authenticated controller
request, a controlling ApplicationBuild owner and the expected non-root
builder shape. BuildKit and its optional Railpack init container require
UID/GID 1000 and `runAsNonRoot`. Railpack drops all capabilities. BuildKit
still uses SETUID, SETGID, privilege escalation and unconfined AppArmor
and seccomp profiles. Keep untrusted builds off shared application and
management nodes until the build environment has its own isolation.
This exception does not cover arbitrary runners. The
ordinary host restrictions and the network policy remain in effect.

### Protect the OVN management database

The platform manager reads its own OVN connection configuration for
load balancers and floating IP policy. Tenants request these services
through the namespaced API. Ordinary pods require neither network
administration capabilities nor the manager's credentials.

Inventory the node and Service IPv4 addresses of the northbound and
southbound databases. Set `manager.ovnDatabaseIPv4` to a comma-separated
list of those addresses. The manager adds a project router drop for TCP
6641 and 6642 at priority 32760 on creation and reconciliation. The rule
preserves the service and floating IP reroutes. Reserve that priority,
check address overlap and verify both OVN databases. An empty setting
leaves an existing guard in place. Add new destinations before moving a
database endpoint, then remove retired addresses only after verification.

This guard covers routed IPv4 traffic to the configured addresses and
standard ports. Check infrastructure security group egress and any
direct attachments, other ports, IPv6 and alternate gateways separately.
Require host-side listener filtering and authenticated OVN transport for
defense in depth. Verify private traffic denial and permitted FIP and
load-balancer traffic from their intended client networks after each
change. Measure time to first working connection after address allocation.
Consult the controller and OVN transport runbook in the platform source tree (`cicd/kube-ovn/README.md`)
for the tested versions, certificate lifecycle and startup checks.

### Test cloud load balancers and floating IPs

For selector-backed Services explicitly marked
`network.kube-dc.com/external-network-type: cloud`, the manager checks
the ready EIP, populated backends, OVN ownership and switch and router
attachments before first publication. It rechecks after at least three
seconds. Existing ingress addresses and selectorless gateways retain
their lifecycle. These checks cannot prove reachability from an upstream
gateway. Exercise new and recycled addresses from outside the VPC.

On a dedicated, single-uplink project router, inspect the entire set of
NAT and LB addresses before qualifying OVN's
[`nat-addresses=router` option](https://www.ovn.org/support/dist-docs/ovn-nb.5.html)
on the external router-facing **switch** port. Record the original setting
and verify the resulting southbound advertisements against the assigned
addresses and gateway MAC. A router can announce all its load balancer
addresses. Keep this option off shared or mixed external attachments.
Remove it before adding another external network and recheck after port
replacement. The manager does not enable this option automatically.

The release operator can run the following audit against a reviewed
cluster and project. Use the recorded UIDs from the installation inventory.
Pause project topology changes while qualifying this setting. The helper
uses the local socket in the trusted central pod and needs administrative
access. It rejects extra uplinks, additional subnets, foreign rows and
unverified allocations. It expects Kube-DC's `ext-cloud` naming convention.

```sh
python3 cicd/release/cloud_gateway.py --kubeconfig "$KUBECONFIG" \
  --cluster-uid "$KUBE_SYSTEM_UID" --namespace "$PROJECT_NAMESPACE" \
  --namespace-uid "$PROJECT_NAMESPACE_UID"
```

Repeat with `--apply` to enable and mark the exact switch port. Use
`--remove` to revert a setting owned by this namespace. Record the
project, verified addresses, port identity and rollback in the Fleet
upgrade record. This is a one-time operator action. It does not watch
later changes to the VPC. Do not opt in projects where another uplink
can be added outside this maintenance procedure.

Enable `manager.cloudFIPHairpin` only after a project qualification.
The feature adds an owner-scoped, portless VIP to the project's default
switch after a matching router NAT exists. It applies to explicit IPv4
targets of unrestricted cloud FIPs in the project default subnet. Public
IPs, VM targets, restricted sources and other subnets are outside this
qualification. Verify the gateway, another pod and the target itself.
Check the VIP disappears before releasing the EIP. To roll back, turn
the flag off with the new manager still installed and verify that
`fip.kube-dc.com/local-vip` finalizers and their rows have drained before
downgrading. Keep normal FIP and Service lifecycle controllers running.

### Migrate a project resolver

Install the matching manager and chart with all project lists empty first. Confirm
that the manager can read the `ovn-default` subnet, its admission service
has healthy endpoints and a trusted serving certificate, and the cluster
supports webhook match conditions. Test one project on the site's actual
Kube-OVN build. Require a stored `VpcDns.spec.corefile` referencing the
project-specific ConfigMap, a standard single CoreDNS container and the
standard `default/ovn-nad` attachment with an IPv4 gateway. Builds that prune
`spec.corefile` need a compatible upgrade before opting in.

Add only that project to `VPC_DNS_SECURE_PROJECTS`. Reconciliation updates
the existing resolver. The webhook intercepts creates and updates of exactly
`kube-system/vpc-dns-<project-namespace>` before a controller rewrite can
start another rollout. It pins the digest, restores both OVN port settings
and the secondary default route, requires the scoped Corefile, and runs as
UID and GID 65532 with a read-only root filesystem, runtime default seccomp,
no privilege escalation and only the port-bind capability. The rollout
keeps one surge slot, zero unavailable replicas and at least 15 seconds of
readiness. Confirm capacity for the surge and test DNS directly. A Ready
pod alone cannot confirm DNS answers.

An unavailable manager or gateway lookup, a stale selector or an unexpected
template can block updates for the selected resolver. During new project
creation the first shared template may be rejected while the scoped one is
being prepared. Confirm that the project reaches Ready, the scoped template
rolls out and direct DNS works. For a controller upgrade, check all selected
resolvers after the rewrite, both OVN databases and the service data path.

To revert, remove the project from the affected allowlist in Fleet and wait
for the webhook and manager configuration to converge. Restore the last
compatible pins and template. Replace only the intended workloads and
verify the scoped Corefile, DNS and actual port bindings again. Removing
an entry alone does not revert existing templates or ports.
