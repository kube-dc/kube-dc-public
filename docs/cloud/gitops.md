import {GitOpsProjectMappingDiagram} from '@site/src/components/Diagram/CloudTopologyDiagrams';

# GitOps

GitOps works with Kube-DC, but the controller must run in the right place.

A Project is a governed workload environment on the shared platform, backed by
one Kubernetes namespace. It cannot install the CRDs, webhooks, ClusterRoles, or additional namespaces required by Argo CD or
Flux. Do not bootstrap either controller inside a Project.

If your installation offers Project syncs, use the built-in workflow below. You can also use an external delivery path.

| Where the controller runs | What it manages | Use when |
|---------------------------|-----------------|----------|
| External CI or GitOps platform | One or more Kube-DC Projects through Project-scoped credentials | You already operate a central delivery platform |
| A Kube-DC Managed Cluster | That cluster, and optionally registered external targets | You need Argo CD or Flux inside Kube-DC |
| Manual CI reconciliation | One Project with `kubectl diff/apply` or Helm | You need a small, auditable delivery path without another controller |

## Project syncs on enabled installations

On Kube-DC Cloud, active customer Projects get GitOps automatically.
Open **GitOps** → **Project syncs** as a Project admin. Choose **New sync**,
then connect a publicly reachable Git server over HTTPS or SSH. Cloud
supports up to three syncs per Project. The default profile accepts
ConfigMaps, stateless Deployments and internal Services. Creating a Project
does not give the platform access to a repository or start a deployment.

Other installations can enable the feature and choose their own connection
methods and capacity limits. Each sync belongs to one Project and follows one Git repository, exact branch and non-root folder. The platform operates Flux for you. You can keep several Projects in one repository.

```text
org/
  projectA/
    kustomization.yaml
    app.yaml
  projectB/
    settings.yaml
```

The example uses the optional internal Application profile for Project A. The default profile can use an internal Service and a stateless Deployment in that directory. The example maps `org/projectA` to the payments Project and `org/projectB` to reports. Choose the destination in the console. Directory names do not route deployments. Review repository access first. Repository credentials can cover the whole repository. GitLab sign-in can also grant read access to other repositories visible to your account. A branch writer can change every Project that follows that branch. Use protected branches, required reviewers and CODEOWNERS. Use separate repositories if the teams must have separate read or write access.

### Explore live infrastructure

Open **Overview** → **Infrastructure map** for your Project. You can explore resources without a Git connection. The map uses the same Project permissions and inventory as search. Select **Pod activity** to see Pod creation history. In a Project with GitOps enabled, you can also open **GitOps** → **Live infrastructure**.

1. In **Overview**, expand a group, then use the arrow beside a resource to see its children. Each group or branch previews six resources. Choose **Show all** for up to 50 siblings or **Filter in List** for larger sets. Counts flag problems and work in progress even while a branch is closed.
2. Follow an Application through its Deployment and ReplicaSet to a Pod. Expand a virtual machine to see linked snapshots. On a Kubernetes cluster with a dedicated datastore, expand the etcd StatefulSet to see its Pods and mounted volume claims.
3. Filter by name, kind, or status to see matching objects and their parent paths. Select an object to inspect its status, relationships, and link to its resource page. For example, search for a Pod and check which ReplicaSet created it.
4. Switch to **List** for group filters, page numbers, and bulk selection. The list shows 25 objects per page.

Select **Changing**, **Warnings**, or **Differs from Git** to narrow the map. A summary can flag a problem on an owner even if the affected child is folded. Select the summary to inspect the affected resource. In an Application's health grid, each square represents a visible descendant. Hover over a square or use the arrow keys to identify it. Select it to inspect the resource. The Application overview also shows the grid when you can see linked children.

With **Highlight links** on, hover or focus a resource to highlight its linked rows and groups. Select it to keep links visible when you move away. Choose **Show linked resources** to find dependencies inside collapsed groups. For example, an external IP can lead through a floating IP to a VM. A ConfigMap can point back to the Deployment using it. Hover over a shortened name or open the details to read it in full.

**Managed** and **Drifted** reflect the current Project sync inventory. **Unverified** means the console cannot confirm the current state. **Unmanaged** marks a review candidate outside visible sync inventories. The checkbox indicates you can select it for review. Review still checks the live resource and permissions. A dependency alone does not grant Git control.

Overview shows visible relationships. A shared volume can appear under **Storage** with several users in its details. Snapshots without a visible source stay in **Snapshots**. A child can appear at the top level if you can't read its parent. Expanding a resource leaves its controller and Git ownership unchanged.

**Live** means the console receives change notifications for common resource kinds. The console groups rapid changes and requests a fresh inventory using your permissions. It also checks once a minute while the tab is visible. **Auto · 1m** means the console is relying on periodic checks. **Refresh** requests a new observation. **Partial inventory** means a list was unavailable or reached its limit. Check the resource's own page before concluding that it is missing. The view covers the indexed infrastructure kinds you can read. It excludes Secrets. Progress indicators respect your device's reduced motion setting.

### Trace connections and compare with Git

1. Select **Graph**. If the Project has syncs, select one to trace its repository, folder and inventory. Select a resource to follow owners, children and dependencies. **Back to graph** returns to the project view.
2. Select **Networking** to trace external addresses, Gateway routes, Ingress backends and Service selectors. Choose **External access** to hide internal connections. The graph previews up to four Pods matching every selector term. Select the Service to inspect more targets.
3. In an enrolled Project, open **GitOps** → **Git and live**. Select a sync, then a state count to filter the table. Select an object to compare its reported sync state and live status. **Live only** shows review candidates outside all visible sync inventories. An object with a reused name needs a matching identifier before the map links it to an inventory entry.
4. Check **Sync activity** and the checked and applied revisions. A preview describes proposed changes. **Unverified** means the console cannot confirm the current state. The map keeps file contents and manifest values private.

A Service can accept HTTPS through a Gateway while its Kubernetes type remains `ClusterIP`. Select the hostname beside the Application to follow the route to its Service and matching Pods. **Published** is the Service controller's report for the current hostname. **Waiting** and **Refused** describe requests the controller has yet to publish.

A direct LoadBalancer shows its assigned IP or hostname and TCP or UDP listeners. A Service can have both paths. Select an entry to see the ports and any configured source restriction. **No visible targets** means the map found no matching Pods you can see. Choose **View in Networking** to check the [Service exposure](service-exposure.md) and backend readiness. The graph describes configuration. It does not measure requests or prove external reachability.

Active reconciliation can undo edits to fields controlled by Git. To keep a change, update the source in your repository and review the commit. If you have write access, **Reconcile now** requests a check of the selected sync as a whole. It can apply other changes from the same folder. **Pause** stops reconciliation and leaves existing resources running. Review and approve activation in **Project syncs**.

### Move existing resources to Git

You need Project admin access, read access to the selected objects, a local Git checkout and permission to push a review branch. To complete the handoff, the Project must allow execution, a workload editor must have Kubernetes patch access, and a Project admin must approve the preview. The repository connection stays read-only.

You can export simple public ConfigMaps, restricted stateless Deployments and internal ClusterIP Services. Select each Deployment with its referenced ConfigMaps and Services. The selector must use a single `app` label. Check whether other workloads use those ConfigMaps or selectors. They can be affected by future commits. Leave managed services, clusters, Secrets, operator-owned objects and unsupported workloads under their current management.

1. In **Live infrastructure**, select up to 100 objects and choose **Export to Git**. Enter a new directory outside other syncs, such as `org/projectA`. Choose **Read selected resources**. If the review rejects any resource, remove it and any dependent resources or correct the live configuration before retrying.
2. Review every proposed file. The patch adds one YAML file per resource and a `kustomization.yaml`. It omits status, server identifiers and allocated network addresses. A ConfigMap can still contain private values that automated checks miss. If you see any, stop and remove the ConfigMap from the selection.
3. Confirm the review and download the patch. In a clean checkout of the intended base branch, verify the remote and run the first command block at the repository root. Inspect the staged changes. Run the second block to commit and push a new `review/project-…` branch with your Git credentials. Open a pull request and merge it after review.
4. [Connect a new paused sync](#connect-and-activate) to the merged branch and folder. An ownership conflict is expected for existing objects. Return to **Live infrastructure**, select the same resources and repeat the review with the same folder. On **Publish**, choose the paused sync under **Authorize existing objects**. Skip the branch commands this time.
5. Verify the repository, branch, Project and Kubernetes context. The workload editor runs the generated `kubectl` commands. Each command checks the UID and resource version before adding `gitops.kube-dc.com/adopt` for this sync. If a command fails, earlier marks may remain. Refresh and review again. To withdraw an unused mark, verify the object and remove that label with your Kubernetes client.
6. In **Project syncs**, choose **Preview**. Verify the revision and the full inventory. **Every intended object must say Adopt.** If the preview shows **Create**, a different set of names or an unexpected revision, stop and check the folder and live resources. Approve activation only after the inventory matches.
7. Confirm that the same resources remain in the Project and that the revision becomes **Healthy**. Use pull requests for future changes. [Track the rollout](#track-a-rollout) after each merge.

Handoff preserves existing selectors. The first accepted configuration must match the live objects. Put new resources and configuration changes in later commits. The controller rejects an attempt to redirect an adopted Service or replace a missing adopted object. Pausing stops reconciliation. Disconnecting leaves workloads running and charges can continue.


### Connect and activate

1. Open the destination Project, choose **GitOps** and **New sync**. Choose an available connection method. Connecting an Application is a separate operation.
   - For **GitHub App**, install the site's GitOps App on the repository and sign in as a repository administrator.
   - For **GitLab sign-in**, check the displayed server and sign in as a Maintainer or Owner. Use a dedicated account with limited memberships.
   - For **HTTPS credentials**, choose the Git host, repository and branch, enter the Git username and a read-only token or password, then choose **Verify repository**.
   - For **SSH deploy key**, register a dedicated public key for read-only access on that repository. Choose the repository and branch, choose the matching unencrypted private key file and choose **Verify repository**. For a server without a platform pin, verify its SSH host key with the server administrator and enter it when prompted. Keep your personal SSH key separate.
2. Select the repository, exact branch, directory and check interval. The default is five minutes. Review the source and create the paused sync. The sign-in window expires after ten minutes. If a draft already exists, choose **Connect repository** on its card.
3. Review the commit and the inventory. Check the files in Git, including images, resource requests, labels and ports. Preview lists planned objects. Quota, admission and runtime checks can still fail during activation.
4. Choose **Approve and activate** where execution is enabled. Later changes on that branch apply automatically. If the folder changed while you were reviewing, request a fresh preview. A newer commit outside the folder can advance the checked revision without redeploying anything.

A Project admin can connect and control syncs. Developers with read access can inspect revisions and activity. A Git-only contributor needs repository access and the ordinary pull request workflow. Keep credentials, private keys and secret values out of the folder.

The picker keeps GitLab and direct credentials in memory for up to ten minutes. Authorization stores them in Project-specific OpenBao storage. To rotate access, pause the sync, revoke its connection and reconnect. Remove old tokens and deploy keys or revoke OAuth access at the Git server too.

### Track a rollout

Open **GitOps** → **Project syncs** in the destination Project. You need read access to the sync. To inspect a Deployment and its children, you also need permission to read the Deployment and list ReplicaSets and Pods in that Project.

1. Find your sync and compare the revisions. **Checked** shows the branch commit that GitOps inspected. **Applied** shows the commit that reached the Project. **Last healthy** shows the most recent commit that passed the resource checks. A commit outside the selected folder can advance **Checked** alone.
2. Select **Graph** to follow the folder through the ProjectSync to its resources. Select **List** to scan the entire inventory. The preview shows planned changes. After activation, a sync can show **Applied** while **Resource health** still shows **Progressing**.
3. Select a Deployment to check its ready, updated and available replicas. Expand **ReplicaSets and Pods** to find a Pod that still needs attention. If the Deployment reports a failed rollout, correct the configuration in Git and push the fix to the tracked branch.
4. Open **Activity** to review recent state changes. Confirm that **Applied** and **Last healthy** show the expected revision and **Resource health** shows **Healthy**.

The console refreshes automatically. **Refresh** reads the latest reported state. **Reconcile** asks GitOps to check Git again. If the status is **Stale** or **Unknown**, wait for a successful check before relying on the inventory.

**Drifted** means the live configuration differs from the managed configuration. **Retained resources** remain in the Project after you remove them from Git. A healthy Service has a cluster IP. Test application traffic separately.

### Declare the draft with IaC

Apply this document in the target Project with a Project admin context. Replace the sample repository and namespace. Store the draft outside the reconciled directory.

```yaml
apiVersion: gitops.kube-dc.com/v1alpha1
kind: ProjectSync
metadata:
  name: reports
  namespace: acme-reports
spec:
  source:
    repository: acme/iac
    branch: main
    path: org/projectB
  interval: 5m
  suspend: true
```

The example uses the GitHub App. For other servers, add `server: git.example.test` and `method: gitlab`, `method: https` or `method: ssh` inside `spec.source`. Set `repository` to the exact path such as `acme/team/iac`, without a URL, credentials or `.git` suffix. A Project admin authorizes the paused draft in the console. Use small IaC repositories because these methods fetch a shallow snapshot of the repository, including changes outside the selected folder.

Preview-only installations reject activation, including through the Kubernetes API. When activation becomes available, request a new preview and review it before approving.

The admin must confirm repository access in the console. Use the same source in the draft and the confirmation. To manage activation in IaC, review the checked revision and inventory, then set `spec.approvedPreview` to the exact `status.preview` fingerprint and `spec.suspend` to false in the same update. Do not have a second tool continually overwrite those fields. To move to a new source, pause first, remove the approval, edit the source and connect again.

```bash
kubectl -n acme-reports get projectsyncs.gitops.kube-dc.com reports -o yaml
kube-dc gitops status -n acme-reports reports
kube-dc gitops wait -n acme-reports reports --revision "$(git rev-parse HEAD)" --timeout 15m
```

Use the merge commit on the tracked branch for a revision wait. A timeout does not cancel reconciliation. Check the current commit if a later push superseded your change.

### Files and recovery

Use plain YAML or a local Kustomization. The initial profile accepts string ConfigMaps, restricted stateless Deployments, internal ClusterIP Services that select a Deployment from the same sync, and internal image Applications where enabled. New workload selectors are scoped to this sync. Keep them out of external selectors. The profile rejects Secrets, RBAC, direct Flux configuration, other namespaces, remote bases, symlinks, executable files, nested syncs and empty directories. Use unique names. Existing objects need an [explicit handoff](#move-existing-resources-to-git). An Application's generated children always stay with its controller.

The source limits are 250 files and 5 MiB. The result can contain up to 100 objects, 256 KiB each and 2 MiB total. The installation can restrict enrollment further. Deployments need explicit CPU and memory requests and limits, an unprivileged pod configuration and disabled token automount.

- **Reconcile** checks the branch again. **Pause** stops new writes. The last deployed resources keep running. To resume, request a new **Preview** and choose **Approve and activate**. The CLI equivalent is `kube-dc gitops resume -n acme-reports reports --preview <fingerprint>` after reviewing the new fingerprint.
- **Revoke** withdraws the repository grant. Reconnect and review a new preview to resume.
- Removing a file retains its deployed object. Pause and choose **Release** to remove management from a retained object. Up to 100 retained objects are tracked per sync.
- **Disconnect** removes the sync. Cleanup is asynchronous. Check that management has ended before editing or deleting retained workloads. They keep using quota and may incur charges until you remove them separately.
- A failed apply can leave a partial update. Inspect the resource states, correct or revert the Git commit and reconcile again. A Git revert cannot restore deleted external data. An invalid or empty tree never requests bulk deletion.

## Pattern 1: External controller to a Project

Configure the external controller with a credential scoped to the target
Project. Do not let the tool bootstrap a cluster-admin account or create
cluster-scoped resources on the Kube-DC platform cluster.

Keep each target explicit:

<details data-github-only>
<summary>Diagram source for GitHub</summary>

```text
delivery-platform
├── Project development  -> backing namespace acme-development
├── Project staging      -> backing namespace acme-staging
└── Project production   -> backing namespace acme-production
```

</details>

<GitOpsProjectMappingDiagram />

The Project kubeconfig sets the namespace, but manifests should still declare
the intended Project backing namespace. A delivery job must fail if a manifest targets
another namespace or includes a cluster-scoped object.

:::warning Credentials for automation
The interactive `kube-dc login` credential is a user session, not a permanent
CI secret. Use a machine identity or a ServiceAccount token instead, as below. Scope it
to one Project, store it in the CI secret store, and rotate it regularly.
:::

### Mint an automation credential

Create a ServiceAccount in your Project namespace, give it only the rights the
pipeline needs, and mint a short-lived token for it. A Project admin can do all
three; no platform administrator is involved.

```bash
# 1. the identity your pipeline will act as
kubectl -n <project-namespace> create serviceaccount ci-deploy

# 2. exactly the rights it needs. This example deploys, and reads nothing secret.
kubectl -n <project-namespace> create role ci-deploy \
  --verb=get,list,watch,create,update,patch \
  --resource=deployments.apps,services,persistentvolumeclaims
kubectl -n <project-namespace> create rolebinding ci-deploy \
  --role=ci-deploy --serviceaccount=<project-namespace>:ci-deploy

# 3. the credential itself
kubectl -n <project-namespace> create token ci-deploy --duration=24h
```

Add `delete` if your tool prunes, and every kind your manifests contain
(ConfigMaps, HorizontalPodAutoscalers, `applications.apps.kube-dc.com`…). A
Role cannot grant more than you hold yourself, so `patch` on Ingresses or Jobs
is refused (see the checklist below). `helm upgrade` also needs Secrets, where
Helm keeps its releases. To give the pipeline a whole Project role instead,
bind `developer`:
`kubectl -n <project-namespace> create rolebinding ci-deploy --role=developer --serviceaccount=<project-namespace>:ci-deploy`.

Put the token in your CI secret store and build a kubeconfig around it, or pass it
as a bearer token. Copy the API server address and its CA from your own
Project kubeconfig, and keep the CA in the pipeline's connection settings:
`kubectl config view --minify --raw --flatten -o jsonpath='{.clusters[0].cluster}'`
prints both, with the CA as `certificate-authority-data`.

**Tokens expire.** `create token` issues a bound, time-limited credential. A
ServiceAccount has no permanent one, by design. Choose a duration your rotation can keep up with, and
re-mint before it lapses. A pipeline cannot re-mint its own token, so rotation is a
Project-admin action (or a job running under a longer-lived credential).

An Organization administrator can instead create a
[machine identity](machine-identities.md): a client ID and secret that fetch
short-lived tokens for as long as the secret is not rotated, in the
Organization groups you choose. For GitHub Actions it needs no secret at all:
the workflow signs in with its own OIDC token
([GitHub Actions without a secret](machine-identities.md#github-actions-without-a-secret)).

```bash
kube-dc machine-identities create ci --group <organization-group>
kube-dc machine-identities kubeconfig ci -n <project-namespace> --out ci.kubeconfig
```

That kubeconfig runs `kube-dc machine-identities token`, so the `kube-dc` CLI
must be installed where it is used. Use the ServiceAccount token above when
you are a Project admin without Organization rights, or when the tool only
takes a bearer token.

:::note Why a Secret does not work
Creating a `kubernetes.io/service-account-token` Secret is refused. That older
mechanism produces a credential that never expires, and it is filled for whichever
account holds the named ServiceAccount at the moment the controller reaches it,
so a Secret created against a name that is later taken over by a platform-managed
account would be filled with *that* account's credential. `create token` has no
such ambiguity: it names the account, and the token is bound and short-lived.

For the same reason, the platform refuses tokens for its own managed
ServiceAccounts, the accounts behind managed databases and other managed
services. Those carry the
`services.kube-dc.com/managed-by` label and are minted only by the platform.
:::

## Pattern 2: GitOps in a Managed Cluster

A [Managed Cluster](provisioning-cluster.md) has its own Kubernetes API, so its
administrator can install Argo CD, Flux, CRDs, and cluster-wide RBAC using the
tool's official installation instructions.

Install the controller with the Managed Cluster kubeconfig (see
[Get the kubeconfig](cluster-management.md#get-the-kubeconfig)), not the
parent Project kubeconfig. The controller can then manage namespaces and applications
inside that cluster. Registering an external Project as another target remains
a separate security decision and requires Project-scoped credentials.

## Pattern 3: Reconcile from CI

For a small deployment, a CI job can render, review, and apply Project-scoped
manifests without a resident controller:

```bash
helm template my-app ./chart -f environments/production.yaml > rendered.yaml

# kubectl diff uses exit 1 for expected differences and >1 for errors.
set +e
kubectl diff -f rendered.yaml
diff_status=$?
set -e
if [ "$diff_status" -gt 1 ]; then
  exit "$diff_status"
fi

kubectl apply -f rendered.yaml
kubectl rollout status deployment/my-app --timeout=5m
```

Use a fixed Project context. Treat `kubectl diff` exit code `1` as a normal
change preview; stop on values greater than `1`, and on rendering, apply, or
rollout errors.
For higher assurance, promote the same image digest and rendered configuration
between environments rather than rebuilding them.

For an Application, apply its manifest and wait for the app, not for a
Deployment. Wait until its `Ready` condition describes the spec you applied:

```bash
kubectl apply -f app.yaml
gen=$(kubectl get app my-app -o jsonpath='{.metadata.generation}')
kubectl wait app/my-app --timeout=15m \
  --for=jsonpath="{.status.conditions[?(@.type=='Ready')].observedGeneration}=$gen"
kubectl wait app/my-app --timeout=15m --for=condition=Ready
```

`kube-dc app wait` does the same for a person signed in with `kube-dc login`;
it does not use a machine identity's or a ServiceAccount's kubeconfig.

## Applications and managed services in Git

An [Application](applications.md) and a [managed service](managed-services.md)
are namespaced resources of the Project, so Argo CD, Flux or a pipeline
applies them like any other manifest. A Kube-DC `Application`
(`apps.kube-dc.com/v1alpha1`) is not an Argo CD `Application`.

- **Rights.** The credential needs `applications.apps.kube-dc.com` with
  `get,list,watch,create,update,patch`, and `delete` if the tool prunes. It
  needs no rights on Deployments or Services: the platform creates them. The
  example Role above does not include this; add it, or bind the
  ServiceAccount to the Project's `developer` Role.
- **Do not manage what the Application owns.** Keep these out of Git and give
  your own manifests other names: the Deployment, Service and autoscaler
  named after the app, `<app>-previous`, the volume claim `<app>-data`, the
  app's release and scheduled jobs, and previews `<app>-pr-<n>` with their
  databases. A name that is already taken blocks that object: for the
  Deployment, Service, autoscaler or volume claim the app reports
  `NameInUse`; for `<app>-previous`, its `WarmPrevious` condition reports
  `WarmRefused`.
- **Status is the platform's.** The platform writes `status`, its own
  finalizers (`apps.kube-dc.com/...`) and one annotation
  (`apps.kube-dc.com/resolve-requested-at`). It does not rewrite `spec`, so
  the manifest in Git stays equal to the live one. Do not remove those
  finalizers.
- **One place for changes.** The console, `kube-dc app` and AI apps change
  the same `spec` (a pause is `spec.suspend`, a rollback is
  `spec.release.pin`). When Git owns the Application, make those changes in
  Git, or your tool may undo them.
- **Builds.** An Application from a container image is fully described in
  Git: a new version is a commit that changes `source.image.reference`. An
  Application from GitHub is built by the platform on every push to its
  branch, with no pipeline and no cluster credential in CI; the commit that
  runs is in `status.deployed.commit`, not in Git. To gate deploys on your
  own tests, set `build.automatic: false` and let CI ask for the build: an
  `ApplicationBuild` with `spec.applicationRef.name` and the tested
  40-character `spec.commit` (the credential also needs `create` on
  `applicationbuilds.apps.kube-dc.com`). `kube-dc app rebuild <app> --commit
  <sha>` does the same for a signed-in person. Do not also deploy the same
  app from a workflow: both would deploy every push.
- **Managed services.** Keep `deletionProtection: true` in Git until you mean
  to delete the service. Leave `serviceUID` out of a `ServiceBinding`
  applied together with its service (see
  [Connect applications](postgresql-connect.md)). The Secret a binding
  delivers is made by the platform: keep it out of Git.

## Repository structure

Keep reusable configuration separate from environment ownership:

```text
apps/
└── payments/
    ├── base/
    └── overlays/
        ├── development/
        ├── staging/
        └── production/
```

A Project overlay should contain only resources supported in a Project. Put
operators, CRDs, namespaces, and cluster add-ons in a Managed Cluster repository.

## Project compatibility checklist

Before enabling reconciliation, confirm that the rendered output:

- targets exactly one Project backing namespace
- contains no `Namespace`, CRD, ClusterRole, ClusterRoleBinding, admission
  webhook configuration, or StorageClass objects
- contains no ResourceQuota, LimitRange, ServiceMonitor or
  `kubernetes.io/service-account-token` Secret
- contains no HTTPRoute, GRPCRoute or TLSRoute: publish a Service with the
  `service.nlb.kube-dc.com/expose-route` annotation instead (see
  [Service exposure](service-exposure.md))
- does not need to change an Ingress, Job, PodDisruptionBudget, cert-manager
  Issuer or Certificate, or ObjectBucketClaim in place: a Project can create
  and delete these but not patch them. Server-side apply (Flux, Terraform,
  `kubectl apply --server-side`) is refused for them even on first creation;
  use client-side apply, and delete and create again to change one
- uses no name that an Application owns (see above)
- does not require `kubectl exec`, `attach` or `port-forward`
- disables chart-managed NetworkPolicies
- declares realistic CPU, memory, and storage requests
- keeps Secret values in a secret manager, not Git
- waits for rollout health before promotion

Use `helm template` or the tool's dry-run mode in CI to enforce this check.

## Rollback and recovery

Git gives you the desired-state history, not a data backup. Reverting a commit
can restore Kubernetes configuration, but it does not roll back a database,
object bucket, or persistent volume. Pair GitOps with the service-specific
recovery plan in [Data protection and recovery](backups-snapshots.md).

An Application keeps its own numbered releases. Roll one back with
`spec.release.pin` in Git (see [Roll back an application](rollback.md));
reverting the Git commit of an Application built from GitHub does not change
the commit that runs.

## Troubleshooting

**The controller cannot create a resource**

Check whether the chart contains a cluster-scoped resource or a resource that
is read-only in Projects. Move that workload to a Managed Cluster or disable
the unsupported chart component.

**"cannot patch resource" on an Ingress, Job, PodDisruptionBudget, Certificate or ObjectBucketClaim**

A Project can create and delete these kinds but not change them. Delete the
object and let the tool create it again, and do not use server-side apply for
them.

**The controller tries to manage every namespace**

The target credential or controller configuration is too broad. Restrict its
namespace scope to the Project and rotate any credential that had wider access.

**The deployment is healthy but the application is unreachable**

The address comes from the Service your tool applies. For a Service with the
`service.nlb.kube-dc.com/expose-route` annotation, the platform makes the
route and writes the hostname to
`service.nlb.kube-dc.com/route-hostname-status`; for `https` it also issues
a certificate, unless you supply a TLS Secret. For a `LoadBalancer`
Service, the address is in `status.loadBalancer.ingress`. Leave what the
platform writes out of Git. `network.kube-dc.com/external-network-type`
cannot change while the Service stays a `LoadBalancer` that the platform
gives an address, even before the address exists. It can change when the
Service binds to a named EIP or the Project gateway address, whose network
type it then takes. See
[Service exposure](service-exposure.md).

## Next steps

- [Projects](kubernetes-projects.md)
- [Managed Clusters](provisioning-cluster.md)
- [Security restrictions](security-restrictions.md)
- [Service exposure](service-exposure.md)
- [Ways to deploy](deploy-options.md)
- [Manage applications](applications.md)
- [Managed services](managed-services.md)
- [Machine identities](machine-identities.md)
