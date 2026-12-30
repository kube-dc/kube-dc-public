import {
  ManagedClusterLoadBalancerDiagram,
  ManagedClusterStorageDiagram,
} from '@site/src/components/Diagram/CloudFlowDiagrams';

# Manage a Managed Cluster

After your Managed Cluster is running, you can deploy workloads, expose Services, use persistent storage, scale worker pools, tune the kube-scheduler, and manage its lifecycle.

## Get the kubeconfig

For workstation access, download the generated external kubeconfig. It already
contains the supported external API endpoint; do not rewrite the server field:

```bash
kubectl get secret dev-cp-admin-kubeconfig-external -n acme-production \
  -o jsonpath='{.data.admin\.conf}' | base64 -d > /tmp/dev-kubeconfig

kubectl --kubeconfig=/tmp/dev-kubeconfig get nodes
```

In the console, click **Kubeconfig** on the cluster detail page, then click
**Download** in the **Cluster kubeconfig** dialog. The console returns the
external kubeconfig when it exists. If the external Secret does not exist, the
API endpoint is private. To enable external API exposure, open the **Network**
tab, click **Configure** in the **API connectivity** card, select **Enable
public HTTPS API endpoint**, and click **Apply**. As an alternative, connect through an
operator-approved private network path.

## Restrict public Kubernetes API clients

Qualified ProjectInternal clusters accept `spec.publicAPIAllowedCIDRs` on the
platform `KdcCluster`. This list restricts the public API endpoint and preserves
the separate private worker transport:

```yaml
spec:
  network:
    controlPlaneEndpointMode: ProjectInternal
  publicApiEndpoint: true
  publicAPIAllowedCIDRs:
    - 198.51.100.7/32
```

This excerpt is not a complete cluster definition. Choose ProjectInternal at
creation and provide the installation's measured worker MTU. For an existing
cluster, keep its current endpoint mode; that mode is immutable. New clusters are open by default. Removing the field or
setting `[]` requests unrestricted public API access. Restrictive lists are
rejected for External topology because its public API and worker transport are
shared. Do not restrict that shared transport with an unrelated annotation.

For a cluster with the **Project internal** endpoint mode, the **Allowed
client IPv4 CIDRs** field is in the **Configure
API exposure** dialog. To open it, click **Configure** in the **API
connectivity** card of the **Network** tab. The field is read-only until the
operator qualifies the matching backend and controllers. The **Cluster status**
card of the **Overview** tab separates **Requested public API client access**
from **Public API source-policy enforcement**. Verify access using the real CA and cluster credentials
from allowed and denied client addresses. Use the installation's measured working
worker MTU; source filtering does not repair an incorrect network MTU.

For REST exposure updates, omitting `publicAPIAllowedCIDRs` preserves the current
list. Sending `[]` explicitly clears it. Disabling public API exposure remains a
separate operation. Services deployed inside this Managed Cluster have their
own exposure policy, described below.

## Expose a Service with a LoadBalancer

When you create a `Service` of type `LoadBalancer` inside your Managed Cluster, the Cloud Controller Manager (CCM) provisions a real LoadBalancer service in the platform cluster, giving your application an external IP.

### How LoadBalancer Services work

<details data-github-only>
<summary>Diagram source for GitHub</summary>

```
┌──── Managed Cluster ────┐        ┌──── Platform Cluster ─────────────┐
│  Cluster: dev           │        │  Project: production              │
│  Service (LoadBalancer) │───────▶│  Backing namespace:               │
│  my-app:3000            │  CCM   │  acme-production                  │
│                         │        │  Service + external IP            │
└─────────────────────────┘        └───────────────────────────────────┘
```

</details>

<ManagedClusterLoadBalancerDiagram />

1. You create a `Service` of type `LoadBalancer` in the Managed Cluster
2. The per-cluster CCM in the Project's backing namespace watches the Managed Cluster Service
3. A corresponding LoadBalancer Service is created in the Project's backing namespace on the platform cluster
4. An external IP is allocated and reported back to the Managed Cluster service

The CCM copies the platform's exposure annotations from the Managed Cluster
Service to the platform-side Service, so the exposure methods from the
[Service exposure](service-exposure.md) guide also work from inside a Managed
Cluster, including an HTTPS route on the shared Gateway with a certificate.
These annotations are copied:

- `service.nlb.kube-dc.com/`: `expose-route`, `route-hostname`, `route-port`,
  `route-redirect-to`, `https-redirect`, `tls-issuer`, `tls-issuer-kind`,
  `tls-secret`, `bind-on-eip`, `bind-on-default-gw-eip`, `create-gateway-backend`
- `network.kube-dc.com/`: `allowed-cidrs`, `external-network-type`

Other annotations are not copied. A change to a copied annotation on an existing
Managed Cluster Service is applied to the platform-side Service, except
`external-network-type`: the network is chosen when the Service is created, so
delete and recreate the Service to change it.

:::warning[Source allow-lists on HTTPS routes]
A source allow-list (`network.kube-dc.com/allowed-cidrs`) on an HTTPS route
(`expose-route`) from a Managed Cluster is not supported yet: the route stays
`Waiting`. Publish the route without an allow-list.
:::

For HTTPS, see [Expose a Service with an HTTPS Gateway route](#expose-a-service-with-an-https-gateway-route).

### Example: Expose a web application

Inside your Managed Cluster, create a LoadBalancer service:

```yaml
apiVersion: v1
kind: Service
metadata:
  name: my-app-lb
  namespace: default
  annotations:
    network.kube-dc.com/external-network-type: "public"
spec:
  type: LoadBalancer
  ports:
    - name: http
      port: 80
      targetPort: 8080
      protocol: TCP
  selector:
    app: my-app
```

```bash
kubectl --kubeconfig=/tmp/dev-kubeconfig apply -f service.yaml
```

### Service annotations

| Annotation | Value | Description |
|------------|-------|-------------|
| `network.kube-dc.com/external-network-type` | `public` | Allocate a public IP for the service |
| `network.kube-dc.com/external-network-type` | `cloud` | Use a cloud-internal IP (default) |

### Verify the Service

```bash
# Check the service in the Managed Cluster
kubectl --kubeconfig=/tmp/dev-kubeconfig get svc my-app-lb

# Example output:
# NAME        TYPE           CLUSTER-IP     EXTERNAL-IP    PORT(S)        AGE
# my-app-lb   LoadBalancer   10.96.201.161  100.65.0.169   80:30092/TCP   5m
```

The `EXTERNAL-IP` is reachable outside the Managed Cluster, but it is not
always internet-routable. A cloud address is reachable only from configured
platform networks; a public address is reachable from the internet.

### Worked example

A Langfuse deployment exposed with a LoadBalancer Service in a real Managed Cluster:

```bash
$ kubectl --kubeconfig=/tmp/dev-kubeconfig get svc langfuse-web-lb -n langfuse
NAME             TYPE           CLUSTER-IP      EXTERNAL-IP    PORT(S)          AGE
langfuse-web-lb  LoadBalancer   10.96.201.161   100.65.0.169   3000:30092/TCP   15d
```

The sample `100.65.0.169` address is from the cloud network and is not
internet-routable. To request a public address, set
`network.kube-dc.com/external-network-type: public` when you first create the
Service. The resulting public address is shown in `EXTERNAL-IP`. Direct
cross-Project access to cloud addresses is blocked by default.

:::note[Public IPs count against your Organization quota]
Public EIPs are limited per Organization by your plan. If the quota is
exhausted, the Managed Cluster Service stays at `EXTERNAL-IP: <pending>` for ever, and
the quota error may not appear inside the Managed Cluster. Check the
**Public IPv4** usage on the **Billing & quotas** page of your Organization and
the platform-side Service status before exposing
services with `external-network-type: public`. Cloud IPs (the default)
are not quota-limited.
:::

### Project-Internal VIPs (private LoadBalancer)

The preceding CCM path allocates a cloud or a public IP on the platform side. A
Managed Cluster can also expose a Service on a **project-internal
VIP**: a stable private address inside your Project's VPC. It consumes no
external IP and no quota, and it is reachable from everything in the same
Project, which includes VMs, platform pods, and other Managed Clusters, but never from
outside the Project.

Request one by setting the pool label **and** the load-balancer class:

```yaml
apiVersion: v1
kind: Service
metadata:
  name: my-app-internal
  namespace: default
  labels:
    network.kube-dc.com/lb-pool: project
spec:
  type: LoadBalancer
  loadBalancerClass: kube-dc.com/project
  ports:
    - name: http
      port: 80
      targetPort: 8080
      protocol: TCP
  selector:
    app: my-app
```

The Service receives a VIP from the cluster's delegated block (a `/28`, 16
addresses, from the project's private VIP range):

```bash
$ kubectl --kubeconfig=/tmp/dev-kubeconfig get svc my-app-internal
NAME              TYPE           CLUSTER-IP     EXTERNAL-IP    PORT(S)        AGE
my-app-internal   LoadBalancer   10.96.11.197   10.242.0.208   80:31902/TCP   10s
```

How it works: the address is assigned inside your Managed Cluster, and the
platform realizes it as a VPC load-balancer rule on the Project network. The
VIP answers from anywhere in the Project without occupying an address in your
Project subnet.

Notes and limits:

- **Both markers are required.** The `network.kube-dc.com/lb-pool: project`
  label and `loadBalancerClass: kube-dc.com/project` must be set when the
  Service is created. A Service without them takes the CCM path above.
- **Nothing to enable.** Every Managed Cluster gets its VIP capacity
  automatically when it is created. There is no request to make and no
  setting to turn on.
- **Capacity is 16 VIPs per block**, and each cluster starts with one block.
  Need more? Raise `spec.loadBalancer.blocks` on the KdcCluster (up to 8).
- **KubeVirt-backed clusters only.** Clusters running on an external
  infrastructure provider (such as CloudSigma) expose LoadBalancers through
  that provider's own path instead, described above.
- `externalTrafficPolicy: Local`, SCTP, and client source-IP preservation
  are not supported on this path. Traffic arrives source-NATed, as it does
  for NodePort services.

## Expose a Service with an HTTPS Gateway route

For web applications, the simplest exposure method is a **Gateway route**: one
annotation gives you HTTPS with an automatically provisioned Let's Encrypt
certificate, served by the platform cluster's Envoy Gateway. This works from
inside Managed Clusters because the CCM propagates the annotations.

The platform issues the certificate; you don't need to create an Issuer.

### Step 1: Annotate a LoadBalancer service in the Managed Cluster

```yaml
apiVersion: v1
kind: Service
metadata:
  name: my-app
  namespace: default
  annotations:
    service.nlb.kube-dc.com/expose-route: "https"
    service.nlb.kube-dc.com/route-hostname: "my-app-acme-production.example.com"
spec:
  type: LoadBalancer
  selector:
    app: my-app
  ports:
  - port: 80
    targetPort: 80
```

:::tip[Always pin `route-hostname`]
Without `route-hostname`, the hostname is auto-generated from the
management-side service name (a UID-derived hash like
`af3d76ff…-acme-production.example.com`). It is hard to read **and it
changes** if the Managed Cluster Service is ever deleted and recreated. Set an
explicit hostname under the cluster's wildcard domain (or your own domain
with DNS pointed at the Gateway).
:::

### Step 2: Verify

```bash
# Certificate + route are created in the Project's backing namespace
kubectl get certificate,httproute -n acme-production

# After ~1-2 minutes:
curl https://my-app-acme-production.example.com
```

Issuance typically completes in one to two minutes. `http` and
`tls-passthrough` route types work the same way. The annotations a Managed
Cluster Service can use are listed under
[How LoadBalancer Services work](#how-loadbalancer-services-work); the
[Service exposure](service-exposure.md) guide describes each of them.

## Persistent storage (KubeVirt CSI)

For a KubeVirt-backed Managed Cluster with KubeVirt CSI enabled, the node driver runs in the Managed Cluster and the infrastructure-side CSI controller creates DataVolumes in the Project's backing namespace. This gives Managed Cluster workloads persistent block storage backed by the platform cluster.

### How KubeVirt CSI works

<details data-github-only>
<summary>Diagram source for GitHub</summary>

```
┌──── Managed Cluster ────┐        ┌──── Platform Cluster ─────────────┐
│                         │        │  Project: production              │
│  PVC: my-data (5Gi)     │───────▶│  DataVolume → PVC (5Gi)           │
│  StorageClass: kubevirt │  CSI   │  StorageClass: local-path         │
│                         │        │  (hotplugged to worker VM)        │
└─────────────────────────┘        └───────────────────────────────────┘
```

</details>

<ManagedClusterStorageDiagram />

1. You create a PVC in the Managed Cluster using the `kubevirt` StorageClass
2. The infrastructure-side CSI controller in the Project's backing namespace creates a DataVolume on the platform cluster
3. The DataVolume is hotplugged to the worker VM where the pod is scheduled
4. The volume is mounted into the pod as a regular block device

### Example: Create a PersistentVolumeClaim

```yaml
apiVersion: v1
kind: PersistentVolumeClaim
metadata:
  name: postgres-data
  namespace: default
spec:
  accessModes:
    - ReadWriteOnce
  resources:
    requests:
      storage: 10Gi
  storageClassName: kubevirt
```

The `kubevirt` StorageClass is automatically created when KubeVirt CSI is enabled. It is set as the default StorageClass, so you can omit `storageClassName` if you prefer.

### Verify storage

```bash
# Check PVCs in the Managed Cluster
kubectl --kubeconfig=/tmp/dev-kubeconfig get pvc -n langfuse

# Example output:
# NAME                    STATUS   VOLUME       CAPACITY   ACCESS MODES   STORAGECLASS   AGE
# clickhouse-pvc          Bound    pvc-c09...   10Gi       RWO            kubevirt       15d
# langfuse-postgres-pvc   Bound    pvc-377...   5Gi        RWO            kubevirt       15d
```

Each PVC in the Managed Cluster corresponds to a DataVolume and PVC in the Project's backing namespace on the platform cluster:

```bash
# Corresponding PVCs in the Project's backing namespace
kubectl get pvc -n acme-production | grep pvc-c09
pvc-c09c6404-63ac-4ebc-9aab-671b4583b599   Bound   pvc-2d6bb...   11362347344   RWO   local-path   15d
```

### StorageClass parameters

The default `kubevirt` StorageClass uses the following configuration:

| Parameter | Value | Description |
|-----------|-------|-------------|
| `provisioner` | `csi.kubevirt.io` | KubeVirt CSI driver |
| `bus` | `scsi` | Disk bus type for hotplug |
| `infraStorageClassName` | `local-path` | Storage class used on the platform cluster |

### Access modes

| Tenant PVC request | Supported | Notes |
|--------------------|-----------|-------|
| `ReadWriteOnce` (Filesystem) | Yes | The standard case. Volumes survive pod restarts and can be detached from one worker VM and hotplugged to another. With the default node-local infra storage, reattaching to a **different** worker only works when both worker VMs run on the same hypervisor host (see the [troubleshooting note](#pod-stuck-after-rescheduling-to-another-worker) below); a replicated infra class like Ceph RBD removes this restriction. |
| `ReadWriteOnce` (Block) | Yes | Raw block device inside the pod. |
| `ReadWriteMany` (Filesystem) | No | Rejected by the CSI driver (`non-block volume with RWX access mode is not supported`). Hotplugged disks cannot be safely filesystem-mounted on two VMs at once. For shared filesystems, run an in-cluster NFS/SeaweedFS on top of RWO volumes, or use S3 object storage. |
| `ReadWriteMany` (Block) | ⚠️ Advanced | Supported by the driver when the infra storage class supports RWX Block (Ceph RBD). Only for cluster-aware software that coordinates raw block access. Availability depends on the platform, so ask your operator. |

### Additional storage classes

You can create additional Managed Cluster StorageClasses that map to any storage class
offered to your Project on the platform cluster (for example replicated
Ceph RBD instead of node-local storage):

```yaml
apiVersion: storage.k8s.io/v1
kind: StorageClass
metadata:
  name: kubevirt-rbd
provisioner: csi.kubevirt.io
parameters:
  bus: scsi
  infraStorageClassName: rbd-vm   # storage class on the platform cluster
reclaimPolicy: Delete
allowVolumeExpansion: true
```

Choose an infrastructure storage class from the **Disk storage class** list of
the **Create managed cluster** sheet, or one that your provider documents. StorageClasses are cluster-scoped and are not
listable with a Project kubeconfig.

## Scale the worker pool

### Scale with kubectl

Use a **JSON patch targeting only the replica count**:

```bash
# Scale the first worker pool to 5 replicas
kubectl patch kdccluster dev -n acme-production --type=json \
  -p '[{"op":"replace","path":"/spec/workers/0/replicas","value":5}]'
```

:::danger[Never scale with a merge patch on `spec.workers`]
`spec.workers` is a **list**. A merge patch like
`--type merge -p '{"spec":{"workers":[{"name":"workers","replicas":5}]}}'`
**replaces the whole list**, silently wiping `cpuCores`, `memory`,
`diskSize` and `image` from your pool spec. New workers would then be
created with default sizing instead of yours. Always use a JSON patch
(`--type=json`) for single-field changes, or apply a full manifest that
includes every field of every pool.
:::

### Add a worker pool

Append a pool with JSON Patch so every existing pool, including optional
autoscaling, labels, taints, drain, and network settings, remains unchanged:

```bash
kubectl patch kdccluster dev -n acme-production --type=json -p '[
  {"op":"add","path":"/spec/workers/-","value":{
    "name":"highmem-pool",
    "replicas":2,
    "cpuCores":4,
    "memory":"16Gi",
    "diskSize":"30Gi",
    "image":"docker.io/shalb/ubuntu-2404-container-disk:v1.36.1",
    "architecture":"amd64",
    "infrastructureProvider":"kubevirt",
    "storageType":"datavolume"
  }}
]'
```

Provisioning time varies with image import, quota, and node readiness. Watch the
`KdcCluster` status instead of relying on a fixed duration.

### Scale to zero

A worker pool can reach zero only while another pool has Ready workers. This
guard prevents the last available worker pool from being stopped:

```bash
kubectl patch kdccluster dev -n acme-production --type=json \
  -p '[{"op":"replace","path":"/spec/workers/0/replicas","value":0}]'
```

The control plane remains accessible. Scale the pool back up before removing or
stopping the other Ready pool.

### Autoscale a worker pool

Instead of scaling by hand, a pool can add nodes on its own when workloads
do not fit. The model is the same as an EKS node group: `replicas` is still
the desired node count, and the platform moves it between `minReplicas` and
`maxReplicas`.

In the console, open the **Workers** tab of the cluster and turn on the switch
in the **Autoscaling** column of the pool. For all settings, select **Configure
autoscaling** in the actions menu of the pool. The dialog has **Enable
autoscaling**, **Autoscaling mode**, **Minimum workers**, and **Maximum
workers**. You can also use kubectl:

```bash
kubectl patch kdccluster dev -n acme-production --type=json -p '[
  {"op":"add","path":"/spec/workers/0/autoscaling",
   "value":{"enabled":true,"minReplicas":2,"maxReplicas":8}}
]'
```

:::note[`replicas` must be inside the bounds]
While autoscaling is enabled, `replicas` has to be within
`[minReplicas, maxReplicas]`. If the pool's current count is outside the
bounds you are setting, change both in the same patch. The console adjusts
the desired replicas into the bounds.
:::

**What causes a node to be added:** a pod is `Pending` because the scheduler
could not place it, and that pod's CPU/memory requests would fit on a new
node of this pool. The autoscaler ignores pods a new node cannot help. A pod waiting
on a PersistentVolumeClaim, a pod requesting more resources than one node of
this pool provides, or a pod pinned by node affinity elsewhere.

**In the default mode, nodes are only added, never removed.** To shrink a
pool, lower `replicas` or `maxReplicas` yourself, or switch the pool to
full autoscaling, below.

#### Remove idle nodes (full autoscaling)

Set `mode: ClusterAutoscaler` to hand the pool's node count entirely to the
platform. It still adds nodes for pending pods, and additionally **removes a
node** after it has been idle for the stabilization window. Pods are drained
safely (respecting PodDisruptionBudgets) before the node is deleted. In the
console, select **Cluster Autoscaler · scale up and down** in the **Autoscaling
mode** list of the **Configure autoscaling** dialog. Set
`behavior.scaleDown.enabled: true` in the YAML editor of the same dialog.

```bash
kubectl patch kdccluster dev -n acme-production --type=json -p '[
  {"op":"add","path":"/spec/workers/0/autoscaling",
   "value":{"enabled":true,"mode":"ClusterAutoscaler",
            "minReplicas":2,"maxReplicas":8,
            "behavior":{"scaleDown":{"enabled":true,
                                     "stabilizationWindowSeconds":600}}}}
]'
```

Things to know in this mode:

- **The node count is platform-managed.** Do not set `replicas` by hand. The
  platform owns it and will move it between the bounds. The console disables
  **Scale workers** for such pools.
- **`minReplicas` must be at least 1.** Scale-to-zero is not available.
- **Scale-down is per pool, and OFF until you ask for it.** Selecting this mode
  does not by itself remove anything: `behavior.scaleDown.enabled` must be set
  to `true`. Left false, or with the block omitted, the pool is grow-only. It
  still ADDS nodes for pending pods, which is what distinguishes this from
  pinning `minReplicas = maxReplicas`, where nothing moves in either direction.
  One pool can shrink while a sibling never does.
- `behavior.scaleDown.stabilizationWindowSeconds` is how long a node must sit
  below the threshold before removal (default 10 minutes);
  `behavior.scaleDown.utilizationThreshold` is that threshold as a percentage
  (default 50); `cooldownSeconds` sets the quiet period after a scale-up before
  any removal is considered.
- **"Idle" means requests, not live load.** A node qualifies when the CPU and
  memory *reserved by its pods* fall below the threshold, so a node running at
  5% CPU whose pods reserve 80% of it is not removable.

**Scale-up tuning does not apply in this mode.** `metrics[]` and
`behavior.scaleUp` are read only by `mode: Builtin`. Under
`ClusterAutoscaler`, nodes are added when pods cannot be scheduled. Upstream
has no utilisation trigger and no per-step cap, so the stabilization window,
`maxNodesPerStep` and the scale-up cooldown below are ignored here. Use
`mode: Builtin` if you want CPU/memory-driven scale-up.

Under `mode: Builtin`, scale-ups are deliberately unhurried: demand must
persist for about two minutes, at most two nodes are added per step, and there
is a cooldown of five minutes between steps. Tune per pool if needed:

```yaml
autoscaling:
  enabled: true
  minReplicas: 2
  maxReplicas: 8
  behavior:
    scaleUp:
      stabilizationWindowSeconds: 120
      maxNodesPerStep: 2
      cooldownSeconds: 300
```

#### Why didn't my pool grow?

In the console, expand the pool row in the **Workers** tab. **Last decision**
shows the latest scaling reason, and **Scaling blocked** shows a limit when one
applies. From kubectl:

```bash
kubectl get kdccluster dev -n acme-production \
  -o jsonpath='{.status.workerPools[0].autoscaling}'
```

```json
{
  "mode": "PendingPods",
  "minReplicas": 2,
  "maxReplicas": 8,
  "lastScaleTime": "2026-07-31T13:49:24Z",
  "lastScaleReason": "3 unschedulable pod(s) fit this pool; +1 node(s)",
  "limitedBy": ""
}
```

`limitedBy` is empty when nothing is holding the pool back. Otherwise:

| `limitedBy` | What it means |
|---|---|
| `Max` | The pool is at `maxReplicas`. Raise it to allow more nodes. |
| `Quota` | Your Organization or Project quota would be exceeded. |
| `Placement` | The infrastructure could not place another node right now. |
| `RollingUpdate` | An upgrade or rollout is in progress; scaling resumes afterwards. |

## Tune the kube-scheduler

Each Managed Cluster runs its own kube-scheduler. Its settings decide which
node a new Pod lands on. Use `spec.scheduler` to change how it ranks nodes. For
example, you can give more weight to nodes that already hold a Pod's images
(ImageLocality), pack Pods onto fewer nodes instead of spreading them, turn
score plugins off, or add more scheduler profiles. Pods that are already
running stay where they are.

Scheduler settings need a cluster managed through Cluster API
(`spec.enableClusterAPI: true`). Without `spec.scheduler`, the platform passes
no scheduler configuration to the control plane.

### How a change is applied

The platform does not put new settings on the control plane straight away:

1. It runs the cluster's own kube-scheduler image, with the control plane's
   feature gates, on the settings in a short check outside the cluster. The
   state is `Checking`.
2. If kube-scheduler can build its configuration from them, the control
   plane rolls out with the new settings (`Applying`), then reports `Applied`.
3. If kube-scheduler refuses them, the state is `Rejected` and the message
   gives kube-scheduler's reason. The cluster keeps the scheduler it runs.

During a Kubernetes upgrade, the settings are checked again with the new
version first. The control plane upgrade waits up to 5 minutes for that check.
If the new version refuses the settings, or the check takes longer, the
upgrade goes ahead with the Kubernetes defaults, and the status says why. Fix
the settings, and they are checked again. While the check runs, worker pools
stay on the control plane's current Kubernetes version (and the cluster
autoscaler on its matching image); other worker pool changes, such as a new
node image, can still roll out.

The check depends on the kube-scheduler image and the control plane's feature
gates as well as the settings. When either changes without a version upgrade,
the settings come off at once and are checked again: the control plane rolls
out without them, and rolls out a second time with them once they pass. In
between, Pods that name another profile in `spec.schedulerName` stay
`Pending`, and the default profile places Pods with the Kubernetes defaults.
Settings the control plane now refuses stay off until you fix them.

### Change the settings in the console

1. Open the cluster detail page and select the **Configuration** tab.
2. In the **Scheduler settings** card, click **Edit**.
3. In **Fields**, set the score plugin weights, turn plugins on or off, pick
   the **NodeResourcesFit scoring** strategy (spread or bin-pack), and set the
   share of nodes to score. Leave a weight empty for the Kubernetes default.
4. Use **YAML** for more profiles, plugins turned off everywhere
   (`multiPoint`), and plugin arguments. Field edits keep everything else in
   the YAML.
5. Click **Apply**. The card shows the state and, when the settings are
   refused, kube-scheduler's reason.

**Remove settings** followed by **Apply** removes all scheduler
settings, including extra profiles.

### Change the settings with kubectl

This example gives ImageLocality weight 10 in the default profile, packs Pods
onto the most used nodes, and adds a `batch` profile that skips ImageLocality:

```yaml
spec:
  scheduler:
    profiles:
      - schedulerName: default-scheduler
        plugins:
          score:
            enabled:
              - name: ImageLocality
                weight: 10
        pluginConfig:
          - name: NodeResourcesFit
            args:
              scoringStrategy:
                type: MostAllocated
      - schedulerName: batch
        plugins:
          multiPoint:
            disabled:
              - name: ImageLocality
```

Save it as `scheduler.yaml` and apply it as a merge patch. A merge patch
replaces the whole `profiles` list: include every profile the cluster
already has (with its plugins and arguments), or Pods that name a profile
you left out stay Pending.

```bash
kubectl patch kdccluster dev -n acme-production --type=merge --patch-file scheduler.yaml
kubectl get kdccluster dev -n acme-production \
  -o jsonpath='{.metadata.generation} {.status.conditions[?(@.type=="SchedulerConfigured")].observedGeneration}{"\n"}{.status.scheduler}{"\n"}'
```

The state describes your change only once the `SchedulerConfigured`
condition's `observedGeneration` (the second number) has reached the
cluster's `metadata.generation` (the first). Until then it still shows the
outcome of the previous settings.

Pods choose a profile with `spec.schedulerName`; Pods without it use
`default-scheduler`. To remove the settings:

```bash
kubectl patch kdccluster dev -n acme-production --type=merge -p '{"spec":{"scheduler":null}}'
```

The `SchedulerConfigured` condition is removed as soon as the removal
starts, so the `observedGeneration` check above does not apply to it. While
the control plane rolls out without the settings the state is `Default`;
the removal is done when `status.scheduler` is gone as well:

```bash
kubectl get kdccluster dev -n acme-production -o jsonpath='{.spec.scheduler}{"|"}{.status.scheduler}{"\n"}'
```

prints only `|` once it is done.

### What you can set

| Field | Allowed values |
|---|---|
| `profiles` | 1 to 5 profiles. One must be `default-scheduler`. Names are lowercase DNS labels. |
| `percentageOfNodesToScore` | 0 to 100. 0 lets kube-scheduler choose by cluster size. |
| `plugins.score.enabled` | `ImageLocality`, `InterPodAffinity`, `NodeAffinity`, `NodeResourcesBalancedAllocation`, `NodeResourcesFit`, `PodTopologySpread`, `TaintToleration`, each with `weight` 1 to 100. |
| `plugins.score.disabled` | The same plugins, or `*` for all of them. A plugin cannot be both enabled and disabled. |
| `plugins.multiPoint.disabled` | Turns a plugin off at every extension point: `DefaultPreemption`, `ImageLocality`, `InterPodAffinity`, `NodeResourcesBalancedAllocation`, `PodTopologySpread`. A plugin turned off here cannot be enabled in `score`. |
| `pluginConfig` | Up to 6 entries with `args` for `DefaultPreemption`, `InterPodAffinity`, `NodeAffinity`, `NodeResourcesBalancedAllocation`, `NodeResourcesFit`, `PodTopologySpread`, in the kube-scheduler `v1` format. Binding timeouts (`VolumeBinding`, `DynamicResources`) stay with the platform. On Kubernetes 1.35 with the `DRAExtendedResource` feature gate on, `NodeResourcesBalancedAllocation` may not list an extended resource such as `nvidia.com/gpu` (kube-scheduler 1.35 crashes scoring Pods with it; fixed in 1.36): such settings are `Rejected`, unless that profile turns `NodeResourcesBalancedAllocation` off everywhere (`plugins.multiPoint.disabled`). |

`NodeResourcesFit` `ignoredResources` and `ignoredResourceGroups` are refused:
they would let Pods land on nodes without the resources they request.

### Scheduler states

| State | Meaning |
|---|---|
| `Checking` | kube-scheduler is being started with the settings. |
| `Applying` | The settings passed; the control plane rolls out with them. |
| `Applied` | kube-scheduler runs the settings. |
| `Rejected` | kube-scheduler refused the settings; the message says why. The cluster keeps what it runs, unless that is refused too (after an upgrade or a feature gate change), in which case it runs the Kubernetes defaults. |
| `Waiting` | The platform waits before it can go on: the check could not run yet or did not finish, the control plane is rolling out or has no available replica, or an update was refused for a while. The message says which; the platform retries. |
| `Invalid` | The settings cannot be turned into a kube-scheduler configuration; the message says why. |
| `Unsupported` | This cluster cannot take scheduler settings. |
| `Default` | The settings were removed; the control plane rolls out without the platform's scheduler configuration. |

## Upgrade the Kubernetes version

When you upgrade the control plane and worker images together, the platform
updates the control plane first and then rolls out the worker images. Plan a maintenance window: application
availability depends on replicas, disruption budgets, spare capacity, and
storage topology.

### Choose a supported version

The table below is an example catalog and can age between documentation
releases. The **Kubernetes version** list of the console is the source of
truth. Choose the exact worker image paired with the target control-plane
version.

| Version | Worker Image | Status |
|---------|-------------|--------|
| v1.37.2 | `docker.io/shalb/ubuntu-2604-container-disk:v1.37.2` | Latest |
| v1.36.6 | `docker.io/shalb/ubuntu-2604-container-disk:v1.36.6` | Supported |
| v1.36.1 | `docker.io/shalb/ubuntu-2404-container-disk:v1.36.1` | Supported |
| v1.35.0 | `docker.io/shalb/ubuntu-2404-container-disk:v1.35.2` | Supported |
| v1.34.0 | `quay.io/capk/ubuntu-2404-container-disk:v1.34.1` | Supported |

### Upgrade in the console

When an upgrade is available, the cluster detail page shows an **Upgrade to vX.Y.Z** link next to the version in the header. Otherwise, the header shows **Up to date**.

![The header of the cluster detail page, with the current version and the Upgrade to vX.Y.Z link](images/k8s-upgrade.png)

To upgrade a cluster:

1. Open the cluster detail page.
2. Click **Upgrade to vX.Y.Z**. The **Upgrade Kubernetes** dialog shows the current version, the target version, and the worker image.
3. Click **Apply**. The platform upgrades the control plane, then rolls the worker images.

You can also select **Upgrade Kubernetes** in the actions menu of the cluster. The phase changes during the upgrade and returns to `Ready` after it completes.

### Upgrade with kubectl

**Step 1: Check current version**

```bash
kubectl get kdccluster dev -n acme-production
# NAME   VERSION   PHASE   ENDPOINT   DATASTORE   AGE
# dev    v1.34.0   Ready   ...        dev-etcd    29d
```

**Step 2: Upgrade version and worker image**

Check `status.workerPools[].observedVersion` and the node versions first.
A pool can trail the control plane by up to two minor versions and can
never run a newer version. Bring a pool that is two minors behind closer
before moving the control plane up a minor.

The examples below assume unpinned KubeVirt pools. Recheck pool order
before applying the patch. For a single pool, change `spec.version` and
the worker image together.

```bash
kubectl patch kdccluster dev -n acme-production --type=json -p '[
  {"op":"replace","path":"/spec/version","value":"v1.35.0"},
  {"op":"replace","path":"/spec/workers/0/image","value":"docker.io/shalb/ubuntu-2404-container-disk:v1.35.2"}
]'
```

For two unpinned pools that should both move to the new version, use this patch.

```bash
kubectl patch kdccluster dev -n acme-production --type=json -p '[
  {"op":"replace","path":"/spec/version","value":"v1.35.0"},
  {"op":"replace","path":"/spec/workers/0/image","value":"docker.io/shalb/ubuntu-2404-container-disk:v1.35.2"},
  {"op":"replace","path":"/spec/workers/1/image","value":"docker.io/shalb/ubuntu-2404-container-disk:v1.35.2"}
]'
```

Changing only `spec.version` leaves existing workers on their current
version. To upgrade a pool with its own `spec.workers[].version`, change
that field and its paired image together. Verify each pool against its
intended version, which may differ from the control plane. The worker
image may also have a different patch version from the control plane.

Changing only the image of an unpinned pool targets the current
control-plane version. Use its matching image. For an intermediate
minor, set the pool's version and paired image together. For example,
to move held v1.35 workers to v1.36 under a v1.37 control plane, set
the pool version to a supported v1.36 release and select its exact
catalog image.

**Step 3: Monitor the upgrade**

The platform first reconciles the control plane, then replaces workers with the
catalog-paired image. Completion time depends on image pulls, node readiness,
workload disruption constraints, and available Project quota.

```bash
# Watch cluster status
kubectl get kdccluster dev -n acme-production -w

# Watch worker-pool rollout through the Project-visible resource
kubectl get machinedeployments -n acme-production -w
```

During the worker rollout, old and new Machines can coexist. Keep enough quota
for surge capacity and verify application replicas and disruption budgets;
single-replica or node-local workloads can be interrupted.

**Step 4: Verify the upgrade**

```bash
# Check cluster version
kubectl get kdccluster dev -n acme-production
# NAME   VERSION   PHASE   ...
# dev    v1.35.0   Ready   ...

# Check node versions inside the Managed Cluster
kubectl --kubeconfig=/tmp/dev-kubeconfig get nodes -o wide
# NAME                    STATUS   VERSION   CONTAINER-RUNTIME
# dev-workers-xxx-yyy     Ready    v1.35.2   containerd://2.2.2
```

### Important notes

- **Sequential minor versions only**: You must upgrade one minor version at a time (for example, v1.34 → v1.35). Skipping versions is not supported.
- **No downgrades**: Kubernetes version downgrades are not supported. The system will reject any attempt to lower the version.
- **Rolling replacement**: A new worker is created before an old worker is removed. Keep multiple application replicas, suitable disruption budgets, and enough spare quota; the platform does not guarantee uninterrupted workloads.
- **Worker images** must match the version you want each pool to run.

### Automatic patch updates

Where supported, set the KdcCluster annotation
`k8s.kube-dc.com/auto-patch: "true"` to opt into automatic rollouts of
the latest catalog patch within your current minor. Check first that
GitOps allows the controller to change the version and worker images.
A reverted patch may be skipped on later checks.

The cluster must be Ready, use Cluster API and have settled KubeVirt pools.
Each image must match its catalog entry. For a pinned pool use its own
version. For an unpinned pool use the current control-plane version. A
mismatch in any pool blocks automatic updates. The controller changes
the control plane and unpinned pool images. Check the annotation
`k8s.kube-dc.com/auto-patch-last` and verify the node versions.
Remove the opt-in to stop future automatic updates.

### Public issuer for workload identity

If your provider supports workload identity federation, the annotation
`k8s.kube-dc.com/public-oidc-issuer: "true"` on the KdcCluster publishes
the discovery document and public keys. Plan an API server rollout.
The issuer changes for new service account tokens, so check dependent
workloads before enabling or disabling this feature. When the route is
ready, the controller records the issuer in
`k8s.kube-dc.com/public-oidc-issuer-url`. Check the hostname and TLS
trust before configuring a relying party. Leave that URL annotation under
controller management.

## Delete a cluster

### Delete in the console

To delete a cluster:

1. Select **Delete cluster** in the actions menu of the cluster. The **Delete managed cluster** dialog opens.
2. To keep a final backup, leave **Save a final etcd snapshot before deleting**
   selected, click **Take final snapshot**, and wait for **Backup job completed.**
3. Optional: to delete without a final snapshot, clear **Save a final etcd
   snapshot before deleting**.
4. In the confirmation field, type the cluster name.
5. Click **Delete cluster**.

While **Save a final etcd snapshot before deleting** is selected, the console
does not delete the cluster until the snapshot completes.

The **Delete cluster** card of the **Backups** tab opens the same dialog.

### Delete with kubectl

```bash
kubectl delete kdccluster dev -n acme-production
```

Deletion is fully automated. The controller removes resources in the correct order:

1. Worker nodes (MachineDeployments, VMs)
2. Control plane (TenantControlPlane)
3. Cluster API resources
4. CCM deployment
5. Services and EIPs
6. Dedicated datastore (if applicable)

:::warning
Deleting a cluster is irreversible. All workloads, services, and data inside the cluster will be permanently removed. Back up any important data before deleting.
:::

## Troubleshooting


### Cluster stuck in provisioning

```bash
# Check events in the Project backing namespace
kubectl get events -n acme-production --sort-by='.lastTimestamp' | tail -20

# Check KdcCluster status
kubectl describe kdccluster dev -n acme-production

# Check control plane pods
kubectl get pods -n acme-production -l kamaji.clastix.io/name=dev-cp
```

### Workers not joining

```bash
# Check MachineDeployment status
kubectl get machinedeployments -n acme-production


# Check worker VM status
kubectl get vmi -n acme-production
```

### Service not getting external IP

```bash
# Verify CCM is running
kubectl get deploy -n acme-production -l k8s-app=kccm-dev

# Check CCM logs
kubectl logs -n acme-production -l k8s-app=kccm-dev

# Verify the service annotation in Managed Cluster
kubectl --kubeconfig=/tmp/dev-kubeconfig get svc my-app-lb -o yaml | grep -A2 annotations
```

### Gateway route returns 503 after about 10 seconds

The route and certificate are fine, but the request reaches the Managed
Cluster's worker nodes and nothing answers. The platform forwards the request
to the Service's NodePort on your workers; when no pod is ready behind the
Service, the connection is dropped rather than refused, so the Gateway waits
for its 10-second connect timeout and answers `503`.

Check the Service inside the Managed Cluster:

```bash
# Must list at least one ready pod address
kubectl --kubeconfig=/tmp/dev-kubeconfig get endpointslices \
  -l kubernetes.io/service-name=my-app

# The pods must be Running and Ready, and carry the Service's selector labels
kubectl --kubeconfig=/tmp/dev-kubeconfig get pods -l app=my-app -o wide

# targetPort must be the port the container actually listens on
kubectl --kubeconfig=/tmp/dev-kubeconfig get svc my-app -o jsonpath='{.spec.ports}'
```

Common causes:

- the selector does not match the pods' labels, or the pods are not Ready;
- `targetPort` is not the container's listening port;
- `externalTrafficPolicy: Local` on a Service whose pods do not run on every
  worker (requests that land on a worker without a local pod are dropped);
- a `NetworkPolicy` or Cilium policy that only admits traffic from inside the
  Managed Cluster. Gateway traffic arrives from outside it, so allow ingress
  to the pods from outside the cluster.

### PVC stuck in Pending

```bash
# Check the CSI controller logs on the platform cluster
kubectl logs -n acme-production -l app=kubevirt-csi-driver --all-containers

# Check the DataVolume import on the platform cluster
kubectl get dv -n acme-production

# Check the CSI node daemonset in the Managed Cluster
kubectl --kubeconfig=/tmp/dev-kubeconfig get pods -n kubevirt-csi-driver

# Verify StorageClass exists in Managed Cluster
kubectl --kubeconfig=/tmp/dev-kubeconfig get storageclass
```

A PVC requesting `ReadWriteMany` with Filesystem mode stays `Pending` with the
event `non-block volume with RWX access mode is not supported`. This is by
design, see [Access modes](#access-modes).

### Pod stuck in ContainerCreating (`couldn't find device by serial id`)

Volume hotplug into a worker VM is **batched per VM**: while any pending
volume on the same worker cannot finish provisioning (for example a stuck
DataVolume import), KubeVirt waits before attaching the other volumes to that
VM too. Already-bound volumes then fail to mount with `couldn't find device by
serial id` until the broken sibling is resolved.

Fix the failing PVC first (check `kubectl get dv -n acme-production` on the
platform cluster for `ImportInProgress` with restarts), or delete it. The
healthy volumes can attach when the controller retries.

### Pod stuck after rescheduling to another worker

With the default `kubevirt` StorageClass, the backing disk lives on
**node-local storage of the hypervisor host** where it was first provisioned.
If your pod is later rescheduled to a worker VM running on a *different*
hypervisor host, the volume cannot follow: on the platform cluster the
hotplug helper pod reports
`didn't match PersistentVolume's node affinity`, and inside the Managed
Cluster the pod hangs in `ContainerCreating` with
`couldn't find device by serial id`.

Identify the worker on the disk's original hypervisor host. Leave that
known-good worker schedulable, cordon every other candidate, and wait for the
replacement Pod to become Ready there before restoring normal scheduling:

```bash
# Do not include <known-good-worker> in this list.
kubectl --kubeconfig=/tmp/dev-kubeconfig cordon <other-worker-1> <other-worker-2>
kubectl --kubeconfig=/tmp/dev-kubeconfig delete pod <stuck-pod>
kubectl --kubeconfig=/tmp/dev-kubeconfig get pods -l app=<label> -w -o wide

# After the replacement is Ready on <known-good-worker>:
kubectl --kubeconfig=/tmp/dev-kubeconfig uncordon <other-worker-1> <other-worker-2>
```

For workloads that must survive rescheduling to any worker, use a Managed Cluster
StorageClass backed by replicated storage (see
[Additional storage classes](#additional-storage-classes)) if your platform
offers one.

## End-to-end Example: WordPress

A complete stateful application, with MariaDB and WordPress on persistent volumes,
exposed over HTTPS through the platform cluster's Gateway. Apply inside the
Managed Cluster (the platform issues the HTTPS certificate, as in
[Expose a Service with an HTTPS Gateway Route](#expose-a-service-with-an-https-gateway-route)).
Create the namespace and generate unique database
credentials before applying the workload manifest:

```bash
kubectl --kubeconfig=/tmp/dev-kubeconfig create namespace wordpress
kubectl --kubeconfig=/tmp/dev-kubeconfig -n wordpress create secret generic mariadb-auth \
  --from-literal=root-password="$(openssl rand -base64 24)" \
  --from-literal=password="$(openssl rand -base64 24)"
```

Save the remaining resources as `wordpress.yaml`:

```yaml
apiVersion: v1
kind: PersistentVolumeClaim
metadata:
  name: mariadb-data
  namespace: wordpress
spec:
  accessModes: ["ReadWriteOnce"]
  resources:
    requests:
      storage: 5Gi
---
apiVersion: v1
kind: PersistentVolumeClaim
metadata:
  name: wordpress-data
  namespace: wordpress
spec:
  accessModes: ["ReadWriteOnce"]
  resources:
    requests:
      storage: 5Gi
---
apiVersion: apps/v1
kind: Deployment
metadata:
  name: mariadb
  namespace: wordpress
spec:
  replicas: 1
  strategy:
    type: Recreate
  selector:
    matchLabels:
      app: mariadb
  template:
    metadata:
      labels:
        app: mariadb
    spec:
      containers:
      - name: mariadb
        image: mariadb:11.4
        env:
        - name: MARIADB_ROOT_PASSWORD
          valueFrom: {secretKeyRef: {name: mariadb-auth, key: root-password}}
        - name: MARIADB_DATABASE
          value: wordpress
        - name: MARIADB_USER
          value: wordpress
        - name: MARIADB_PASSWORD
          valueFrom: {secretKeyRef: {name: mariadb-auth, key: password}}
        ports:
        - containerPort: 3306
        volumeMounts:
        - name: data
          mountPath: /var/lib/mysql
      volumes:
      - name: data
        persistentVolumeClaim:
          claimName: mariadb-data
---
apiVersion: v1
kind: Service
metadata:
  name: mariadb
  namespace: wordpress
spec:
  selector:
    app: mariadb
  ports:
  - port: 3306
---
apiVersion: apps/v1
kind: Deployment
metadata:
  name: wordpress
  namespace: wordpress
spec:
  replicas: 1
  strategy:
    type: Recreate
  selector:
    matchLabels:
      app: wordpress
  template:
    metadata:
      labels:
        app: wordpress
    spec:
      containers:
      - name: wordpress
        image: wordpress:6-apache
        env:
        - name: WORDPRESS_DB_HOST
          value: mariadb.wordpress.svc.cluster.local
        - name: WORDPRESS_DB_NAME
          value: wordpress
        - name: WORDPRESS_DB_USER
          value: wordpress
        - name: WORDPRESS_DB_PASSWORD
          valueFrom: {secretKeyRef: {name: mariadb-auth, key: password}}
        ports:
        - containerPort: 80
        volumeMounts:
        - name: data
          mountPath: /var/www/html
      volumes:
      - name: data
        persistentVolumeClaim:
          claimName: wordpress-data
---
apiVersion: v1
kind: Service
metadata:
  name: wordpress
  namespace: wordpress
  annotations:
    service.nlb.kube-dc.com/expose-route: "https"
    service.nlb.kube-dc.com/route-hostname: "wordpress-acme-production.example.com"
spec:
  type: LoadBalancer
  selector:
    app: wordpress
  ports:
  - port: 80
    targetPort: 80
```

```bash
kubectl --kubeconfig=/tmp/dev-kubeconfig apply -f wordpress.yaml
```

Wait for the PVCs, worker-disk attachments, certificate, and HTTPRoute to
report Ready before opening the configured hostname. Data survives Pod
restarts; for rescheduling across workers, read the
[placement caveat](#pod-stuck-after-rescheduling-to-another-worker) of the
default storage class.

## Quick reference

| Operation | Command |
|-----------|---------|
| List clusters | `kubectl get kdccluster -n acme-production` |
| Get cluster details | `kubectl describe kdccluster dev -n acme-production` |
| Get kubeconfig | `kubectl get secret dev-cp-admin-kubeconfig-external -n acme-production -o jsonpath='{.data.admin\.conf}' \| base64 -d` (see [Get the kubeconfig](#get-the-kubeconfig)) |
| Check endpoint | `kubectl get kdccluster dev -n acme-production -o jsonpath='{.status.endpoint}'` |
| Scale workers | `kubectl patch kdccluster dev -n acme-production --type=json -p '[{"op":"replace","path":"/spec/workers/0/replicas","value":5}]'` |
| Enable autoscaling | `kubectl patch kdccluster dev -n acme-production --type=json -p '[{"op":"add","path":"/spec/workers/0/autoscaling","value":{"enabled":true,"minReplicas":2,"maxReplicas":8}}]'` |
| Enable autoscaling with node removal | `kubectl patch kdccluster dev -n acme-production --type=json -p '[{"op":"add","path":"/spec/workers/0/autoscaling","value":{"enabled":true,"mode":"ClusterAutoscaler","minReplicas":2,"maxReplicas":8,"behavior":{"scaleDown":{"enabled":true}}}}]'` |
| Check autoscaling state | `kubectl get kdccluster dev -n acme-production -o jsonpath='{.status.workerPools[0].autoscaling}'` |
| Delete cluster | `kubectl delete kdccluster dev -n acme-production` |
| Check datastore | `kubectl get kdcclusterdatastores -n acme-production` |

## Next steps

- [Provisioning a Cluster](provisioning-cluster.md)
- [Service exposure](service-exposure.md): More on networking and service exposure
- [Block storage](block-storage.md): Additional storage options
