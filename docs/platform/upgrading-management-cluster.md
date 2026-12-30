# Upgrade a management cluster (RKE2)

This guide describes how to upgrade the Kubernetes version of a Kube-DC
**management cluster** (the RKE2 cluster that runs the controllers, KubeVirt,
Kube-OVN, Keycloak, and tenant workloads) using Rancher's
[system-upgrade-controller](https://github.com/rancher/system-upgrade-controller)
(SUC).

It is written to be cluster-agnostic. Substitute your own node names and target
versions.

See also [Qualify a tenant security update](tenant-security-upgrades.md) for Fleet ownership, testing and promotion.

## Why SUC

SUC turns a node-by-node RKE2 upgrade into a declarative `Plan`: you label the
nodes, set a target version, and the controller cordons, drains, upgrades, and
uncordons each node in a controlled, serialized order. This replaces error-prone manual
`curl … | INSTALL_RKE2_VERSION=… sh` runs and keeps the fleet consistent.

## Hard constraints: read these first

| Constraint | What it means for you |
|---|---|
| **No minor-version skipping** | Kubernetes does not support jumping the control plane more than one minor at a time. Upgrade **one minor per pass** (for example, `1.35 → 1.36`, then `1.36 → 1.37`), not straight to the target. |
| **Drain before rke2 restarts** | No KubeVirt VM may run on a node while rke2 restarts on it. Every Plan on this page drains the node first. See [KubeVirt VMs and the drain rule](#kubevirt-vms-and-the-drain-rule). |
| **No downgrade** | RKE2 cannot be rolled back. If a pass breaks the API server or CNI, there is no easy recovery. **Validate every pass before the next.** |
| **CNI / KubeVirt support windows** | Kube-OVN and KubeVirt are each certified against a range of Kubernetes versions. Before targeting a brand-new minor, confirm your installed Kube-OVN and KubeVirt versions support it. Don't outrun your data-plane. |
| **Single control-plane** | A single server restart interrupts the whole management API. Allow several minutes for image pulls, datastore recovery and controller restarts. Measure readiness and login recovery before proceeding. |

> **Picking a target.** Use the RKE2 **`stable`** channel, not `latest`
> (which is bleeding edge). Check current versions at
> [update.rke2.io/v1-release/channels](https://update.rke2.io/v1-release/channels).

## Pre-flight checklist

Run these before you start. They prevent the most common mid-upgrade stalls:

- **Node disk headroom.** Each upgrade pulls the new RKE2 release (~1–2 GiB) onto
  every node. Ensure each node has comfortable free space; a node near its disk
  limit can trip `DiskPressure`, which evicts pods and **blocks the upgrade job
  from scheduling**. Storage-dense nodes (large `local-path` PVCs) are the usual
  offenders.
- **`max-pods` consistency.** A node that is at its `max-pods` cap cannot
  schedule the SUC upgrade pod (`FailedScheduling … Too many pods`). Confirm
  every node has the same, adequate `max-pods` (Kube-DC's bootstrap sets it by
  memory tier; nodes installed by older tooling may be on the default 110).
- **Eviction thresholds.** Never set a disk-eviction threshold *tighter* than a
  node's free space, so on a legitimately full node it triggers
  `DiskPressure` immediately. Match RKE2's default (`nodefs.available<5%`) or
  looser on storage-dense nodes.
- **OpenBao re-seal.** OpenBao seals on every pod restart. If a node hosting the
  OpenBao pod is upgraded (or the pod reschedules), **OpenBao will need to be
  unsealed again**. Have your unseal procedure ready.
- **Recovery.** Save and verify an encrypted off-node copy of the etcd
  snapshot and matching server token. Check [RKE2 backup and restore](https://docs.rke2.io/datastore/backup_restore),
  OpenBao recovery, storage redundancy, volume attachments and application
  backups. Record the initial health and identities of workloads and VMs.

## Procedure

### 1. Install the controller (once per cluster)

The fleet starter ships the controller as the shared component
`infrastructure/system-upgrade-controller/`. Its kustomization applies only
the controller and the `Plan` CRD. Newer scaffolds already include
`infra-system-upgrade`. Check the generated infrastructure and the live
controller first. Existing installations with only the CRD need a controller.
Keep a single owner and use the explicit drain procedure below. Do not apply
the bundled `plans/rke2-upgrade-plans.yaml` directly. Older copies select
multiple nodes and omit the drain step.

If your site has no owner for the controller, use the following procedure.
Create `clusters/<name>/system-upgrade.yaml` with this Flux `Kustomization`:

```yaml
apiVersion: kustomize.toolkit.fluxcd.io/v1
kind: Kustomization
metadata:
  name: infra-system-upgrade
  namespace: flux-system
spec:
  dependsOn:
    - name: infra-cni
  interval: 30m
  retryInterval: 5m
  timeout: 5m
  path: ./infrastructure/system-upgrade-controller
  prune: true
  sourceRef:
    kind: GitRepository
    name: flux-system
```

`<name>` is your cluster name. Add `system-upgrade.yaml` to the `resources:`
list in `clusters/<name>/kustomization.yaml`, then commit and push. After Flux
reconciles, the controller runs in the `system-upgrade` namespace. It does
nothing until a `Plan` exists.

> Keep the **controller** in GitOps, but apply the **upgrade `Plan`s by hand**.
> A GitOps-managed Plan would re-apply on every reconcile and could re-run.

### 2. Select a node

```bash
kubectl -n system-upgrade get plans -o yaml
kubectl get nodes -L rke2-upgrade,kubernetes.io/hostname,node-role.kubernetes.io/control-plane
```

Check the node role and the exact `kubernetes.io/hostname` label. Confirm that
only the intended node has that hostname. The examples identify servers by
the presence of `node-role.kubernetes.io/control-plane`. If your cluster uses
other labels, adjust the selectors and verify the resulting membership.

Check existing upgrade Plans and node labels before you opt in. Stop if
another Plan could select the node, if another operator owns a Plan with
the same name, or if the node has an opt-out label. Evacuate guest VMs and
verify their storage. Arrange a controlled shutdown for VMs that cannot
live migrate.

### 3. Apply one Plan for one node

There are two Plans, one for the control plane (`rke2-server`) and one for workers
(`rke2-agent`). The agent Plan's `prepare` step blocks until the server Plan
finishes, so the control plane always upgrades first. Both use
`concurrency: 1` (one node at a time), and both drain each node before the
upgrade. The example starts from `v1.35.9+rke2r1` and targets 1.36.
Choose a patch release you have qualified for your installation.
Use 1.35.12, 1.36.8, 1.37.4 or later: earlier releases of these minors have two
known vulnerabilities,
[CVE-2026-126533](https://github.com/kubernetes/kubernetes/issues/144790) and
[CVE-2026-124275](https://github.com/kubernetes/kubernetes/issues/144789).

Save the Plans as `rke2-upgrade-plans.yaml`:

```yaml
apiVersion: upgrade.cattle.io/v1
kind: Plan
metadata: { name: rke2-server, namespace: system-upgrade }
spec:
  concurrency: 1
  cordon: true
  drain: { ignoreDaemonSets: true, deleteEmptydirData: false, force: false }
  nodeSelector:
    matchLabels:
      kubernetes.io/hostname: REPLACE_WITH_ONE_NODE
    matchExpressions:
      - { key: rke2-upgrade, operator: In, values: ["true"] }
      - { key: node-role.kubernetes.io/control-plane, operator: Exists }
  serviceAccountName: system-upgrade
  tolerations: [ { operator: Exists } ]
  upgrade: { image: rancher/rke2-upgrade }
  version: v1.36.8+rke2r1           # <-- next minor, not the final target
---
apiVersion: upgrade.cattle.io/v1
kind: Plan
metadata: { name: rke2-agent, namespace: system-upgrade }
spec:
  concurrency: 1
  cordon: true
  drain: { ignoreDaemonSets: true, deleteEmptydirData: false, force: false }
  nodeSelector:
    matchLabels:
      kubernetes.io/hostname: REPLACE_WITH_ONE_NODE
    matchExpressions:
      - { key: rke2-upgrade, operator: In, values: ["true"] }
      - { key: node-role.kubernetes.io/control-plane, operator: DoesNotExist }
  serviceAccountName: system-upgrade
  tolerations: [ { operator: Exists } ]
  prepare: { args: ["prepare", "rke2-server"], image: rancher/rke2-upgrade }
  upgrade: { image: rancher/rke2-upgrade }
  version: v1.36.8+rke2r1
```

Copy only the Plan for the selected role into `selected-node.yaml`. Replace
`REPLACE_WITH_ONE_NODE` with that node's hostname label and set the reviewed
target version. Upgrade one server at a time and complete all servers before
starting agents. Leave the completed server Plan in place while you upgrade
the agents.

1. Set `NODE` to the Kubernetes Node object name. Check that the hostname
   label is unique and the expected role is present. Use the first selector
   for a server and the second for an agent. Only the intended selector
   should return a node, and it must return exactly `$NODE`.

   ```bash
   HOST_LABEL=$(kubectl get node "$NODE" -o 'jsonpath={.metadata.labels.kubernetes\.io/hostname}')
   kubectl get nodes -l "kubernetes.io/hostname=$HOST_LABEL,node-role.kubernetes.io/control-plane"
   kubectl get nodes -l "kubernetes.io/hostname=$HOST_LABEL,"'!node-role.kubernetes.io/control-plane'
   ```

2. Complete [VM evacuation](#kubevirt-vms-and-the-drain-rule) and run the
   [one-host preflight](tenant-security-upgrades.md#check-one-host-at-a-time)
   with `--node "$NODE"` and the target version from the Plan. Keep the
   private record and start continuous external monitoring. Stop if a
   recovery, application or health check fails.

3. Verify that the node has no `rke2-upgrade` label. Run the server dry run
   and review the diff. Exit code 1 from `kubectl diff` indicates differences.
   Resolve any error or unexpected change before you continue.

   ```bash
   kubectl get node "$NODE" -L rke2-upgrade
   kubectl apply --dry-run=server -f selected-node.yaml
   kubectl diff -f selected-node.yaml
   ```

4. Apply the single-node Plan and check the stored selector, drain settings
   and version. Confirm that no other Plan can select the node.

   ```bash
   kubectl apply -f selected-node.yaml
   kubectl -n system-upgrade get plans -o yaml
   ```

5. Opt in the selected node to start the upgrade.

   ```bash
   kubectl label node "$NODE" rke2-upgrade=true
   ```

### 4. Watch the pass

```bash
kubectl -n system-upgrade get plans
kubectl -n system-upgrade get jobs,pods
kubectl get nodes -o wide        # kubeletVersion flips per node as each finishes
```

Nodes cycle `Ready,SchedulingDisabled` → `NotReady` (brief) → `Ready`. The
drain runs while the node is `SchedulingDisabled`. A drain waits while a
PodDisruptionBudget refuses an eviction. Pods with local data or without
a controller can cause the drain to fail immediately. Inspect the upgrade
Pod's drain logs. Review each blocking workload with its owner and
protect local data before eviction. Use the eviction API so disruption
budgets still apply. Keep `force` and `deleteEmptydirData` set to `false`.

To abandon a blocked drain, remove the opt-in label from that node. Confirm
the upgrade step has yet to start before cancelling the matching Job.
Wait until retries stop and verify host health. Uncordon the node only if
it was schedulable before the pass. The controller uncordons the node after
a successful Job.

### 5. Validate before each additional node or version

```bash
kubectl get nodes                                   # all Ready, selected node at target
kubectl -n kube-system get pods | grep -E 'kube-ovn|ovs|multus'   # CNI healthy
kubectl get vmi -A                                  # VMs Running again
kubectl get pods -A | grep -vE 'Running|Completed'  # nothing stuck
```

Run the [post-upgrade check](tenant-security-upgrades.md#check-one-host-at-a-time)
with the original record and site probe. Check the actual Helm releases and
installer Job creation times in
`kube-system`. Confirm a fresh login, an authenticated workload request, DNS,
database replication, VM and volume health. Concurrency one limits parallel
jobs. It does not wait for applications to recover. Repeat with the next
hostname only after those checks pass. Finish the current minor on every
node before selecting the next minor.

Remove the opt-in label you added after each successful pass.

```bash
kubectl label node "$NODE" rke2-upgrade-
```

After the last node passes the checks, remove only the Plans you created.

```bash
kubectl -n system-upgrade delete plan rke2-server rke2-agent
```

## KubeVirt VMs and the drain rule

Drain a node before rke2 restarts on it, so that no KubeVirt VM runs there.
This rule is mandatory. Do not remove the `drain:` field from the Plans.
Restarting rke2 under running VMs can terminate QEMU. It can also race the CSI
node plugin into unmapping an RBD device under a live mount, and the node can
wedge hours later. For the failure signature and the recovery, see
[Base install with kube-dc commands only](private-ca-enterprise-install.md#1-base-install-with-kube-dc-commands-only)
in the enterprise install guide.

Evacuate every guest before you opt in the node. The
[upgrade controller's drain arguments](https://github.com/rancher/system-upgrade-controller/blob/v0.19.2/pkg/upgrade/job/job.go#L345-L352)
leave `emptyDir` data and unmanaged Pods for operator review with these
settings. A running VM launcher can block the drain.

1. For a live-migratable VM, have an authorized operator initiate migration.
   Verify the VM is running on another node and its volumes and network are
   healthy. Check [CPU headroom and storage](vm-storage-tiers.md) first.
2. For every other guest, agree on downtime with its owner and perform a
   controlled shutdown. Prevent automatic restarts on the selected node.
3. Check that no VM instance remains on the node before applying the Plan.
   Repeat the check immediately before you opt in. If the inventory changes,
   repeat preflight.
4. After the upgrade, verify node and storage readiness before restarting
   stopped guests. A node-local disk stays on its original host.

## If a node's upgrade job won't schedule

Symptom: the node stays on the old version and
`kubectl -n system-upgrade get pods` shows the apply pod `Pending` or `Evicted`.

- `FailedScheduling … Too many pods` → the node is at its `max-pods` cap. Raise
  `max-pods` (kubelet arg) and restart the agent, or free a slot.
- `Pod was rejected … DiskPressure` → the node is out of disk. Free space (image
  prune helps only marginally if the bulk is PVC data) and/or relax the disk
  eviction threshold to no tighter than current free space.
- A previous attempt left a **Failed Job** that SUC is backing off from. Delete
  the stale Job so the controller recreates it:
  `kubectl -n system-upgrade delete job <apply-…-job>`.

## Post-upgrade

- Confirm all nodes report the target version and are `Ready`.
- Re-check CNI, KubeVirt VMs, and every operator pod.
- **Re-unseal OpenBao** if its pod restarted.
- The OIDC-webhook API-server flag lives in `/etc/rancher/rke2/config.yaml` and
  survives the binary swap, and no re-cutover is needed.


## Repeating runtime-class installer jobs

If the Helm history for `rke2-runtimeclasses` reports incompatible
`forceConflicts` and client-side apply, inspect the generated install Job,
the installed HelmChartConfig CRD and any existing site override. Where the
Job uses `SERVER_SIDE=false` and `FORCE_CONFLICTS=true`, merge the following
settings into the site's configuration for that chart. Check for consumers
of the runtime classes and preserve any existing values. Explicit retry
avoids an automatic reinstall on a later failure.

```yaml
apiVersion: helm.cattle.io/v1
kind: HelmChartConfig
metadata:
  name: rke2-runtimeclasses
  namespace: kube-system
spec:
  failurePolicy: retry
  forceConflicts: false
```

Confirm the Helm release is deployed, the expected runtime classes exist
and the completed Job remains stable. Reassess the override on the next
RKE2 release. See the [Helm controller field reference](https://github.com/k3s-io/helm-controller/blob/master/doc/helmchart.md).
