---
title: Managed Kubernetes clusters
slug: managed-kubernetes
sidebar_label: Managed Kubernetes
hide_title: true
description: Hosted Kubernetes control planes, worker pools, autoscaling, upgrades, access and data protection on Kube-DC.
---

import DatasheetFigure from '@site/src/components/DatasheetFigure';
import {ManagedClusterTopologyDiagram} from '@site/src/components/Diagram/CloudTopologyDiagrams';
import {ManagedKubernetesSizingDiagram, ManagedKubernetesUpgradeDiagram} from '@site/src/components/Diagram/DatasheetDiagrams';

# Managed Kubernetes clusters

**Each team gets its own Kubernetes API. Your platform team operates the
control planes.**

Departments, faculties, or customers can provision tenant-administered
Kubernetes clusters from their projects. Kube-DC runs the control planes.
Tenant administrators manage their clusters' workloads, upgrades, and access.

## Architecture

A managed cluster has two parts:

- **The hosted control plane** runs as managed pods on the platform cluster.
  It includes the API server, controller manager, and scheduler, with a
  dedicated PKI for each cluster. Control planes use a platform-internal
  network that has no route from tenant networks. Tenants reach only the API
  endpoints published for their clusters.
- **Worker pools** run as virtual machines in the tenant project's VPC, beside
  the project's other workloads. Workers join the control plane when the
  cluster is created and when a pool scales up.

Clusters can share the platform datastore or use a **dedicated etcd
datastore**. A dedicated datastore uses three replicas by default and keeps the
cluster state on its own instance. The platform manages certificate rotation.

<details data-github-only>
<summary>Diagram source for GitHub</summary>

```mermaid
flowchart LR
  subgraph PLAT["Platform services — run by your platform team"]
    CP["Hosted control plane pods<br/>API · controller-manager · scheduler<br/>per-cluster PKI"]
    ETCD[("Dedicated etcd<br/>3 replicas by default")]
    CP --- ETCD
  end
  subgraph PRJ["Tenant project VPC"]
    W["Worker pool VMs"]
    OTHER["Project's other workloads<br/>apps · VMs · databases"]
  end
  CP === W
  T["Tenant kubectl / CI"] -- "in-VPC endpoint" --> CP
  P["Public clients"] -- "optional operator-configured<br/>HTTPS endpoint" --> CP
```

</details>

<ManagedClusterTopologyDiagram />

## Provisioning

A cluster is one manifest (or a console form):

```yaml
apiVersion: k8s.kube-dc.com/v1alpha1
kind: KdcCluster
metadata:
  name: analytics
  namespace: acme-data-platform
spec:
  version: v1.36.1
  controlPlane:
    replicas: 1            # 2+ = multi-replica topology; availability depends on deployment
  dataStore:
    dedicated: true        # own etcd instance for this cluster
  network:
    serviceCIDR: 10.96.0.0/16
    podCIDR: 10.244.0.0/16
  workers:
    - name: general
      replicas: 3
      cpuCores: 4
      memory: 8Gi
      diskSize: 30Gi
```

From this resource, the platform provisions the control plane, datastore,
worker VMs, cluster PKI, and kubeconfigs, then joins the workers. Deleting the
`KdcCluster` removes the cluster. Backup objects follow the configured bucket
and retention policy.

## Endpoints and access

- **Private by default.** The cluster API is reachable from the owning
  project's VPC.
- **Public HTTPS when requested.** An annotation publishes the API at a
  stable hostname through the platform gateway, DNS, and certificate issuer.
  The API server certificate is reissued with the public name.
- **Kubeconfigs stored as Kubernetes Secrets.** The owning project receives an
  admin kubeconfig for the in-VPC endpoint and, when enabled, an external
  kubeconfig for the public endpoint. Tenants and CI systems can retrieve them
  through the console, CLI, or `kubectl`.
- **Independent break-glass credentials.** The admin kubeconfig does not rely
  on platform SSO. Access still requires an available endpoint, network path,
  and control plane.

## Worker pools

- Configure CPU, memory, disk, OS image, and replica count for each pool. A
  cluster can have several pools for different workloads.
- Prepared, versioned worker images are matched to the Kubernetes version.
- **Per-pool autoscaling** uses `minReplicas` and `maxReplicas` bounds, plus a
  maximum change per scaling event.
- Rolling operations honor PodDisruptionBudgets during drains, up to the
  configured drain timeout.

<DatasheetFigure
  alt="Cluster overview with readiness, API endpoint, kubeconfig download, infrastructure and control-plane usage"
  caption="Use the cluster overview to check readiness and control-plane usage or download the cluster kubeconfig."
  src={require('./img/S-03.png').default}
/>

<DatasheetFigure
  alt="Two worker pools with replica counts, resource requests and per-pool autoscaling controls"
  caption="The Workers tab shows node readiness, usage and scaling controls for each pool."
  src={require('./img/S-04.png').default}
/>

## Control-plane and etcd right-sizing

Kube-DC adjusts tenant control-plane resources within configured bounds and
available platform capacity. VerticalPodAutoscalers are enabled by default for
control-plane pods and etcd members:

- Resource targets follow observed load between configured floors and
  ceilings. Small clusters stay small, while growing clusters receive more API
  server and etcd capacity.
- Scaling is quorum-aware by design: recommendations are applied in-place
  where possible, and etcd resizing respects member quorum.
  Single-replica datastores use a conservative initial-assignment mode.

<details data-github-only>
<summary>Diagram source for GitHub</summary>

```mermaid
flowchart LR
  M["Usage metrics"] --> VPA["Vertical autoscaler<br/>floors ≤ target ≤ ceilings"]
  VPA -- "in-place resize<br/>where possible" --> CP["Control-plane pods"]
  VPA -- "quorum-aware" --> E[("etcd members")]
```

</details>

<ManagedKubernetesSizingDiagram />

## Upgrades

Upgrades are staged and tenant-controlled:

1. The tenant (or platform team, by arrangement) sets the target version.
2. The **control plane upgrades first**, without replacing worker nodes.
3. **Worker pools roll in steps** — new nodes join, old nodes drain and
   leave, pool by pool, with PodDisruptionBudgets honored during drains.

The control plane and workers move separately. Tenants can pause after a
stage, validate the cluster, and continue. Supported version skew follows
upstream Kubernetes policy.

<details data-github-only>
<summary>Diagram source for GitHub</summary>

```mermaid
flowchart LR
  T["Tenant sets<br/>target version"] --> CPU["Control plane<br/>upgrades first"] --> P1["Worker pools roll in steps —<br/>join · drain · leave"] --> V["Tenant validates —<br/>pause or continue"]
```

</details>

<ManagedKubernetesUpgradeDiagram />

## Snapshots and restore

- **Scheduled etcd snapshots** are enabled automatically when the
  project's backup bucket exists (daily by default; schedule and
  retention configurable per cluster), written to the project's
  S3-compatible storage.
- **On-demand snapshots** at any time — from the console or by triggering
  the snapshot job.
- **Optional envelope encryption** of snapshots with a tenant-scoped key
  reference; without it, snapshots are stored unencrypted.
- **Self-service restore**: pick a snapshot, trigger the restore, and the
  control plane returns with the cluster's API state rolled back to the
  snapshot. The tenant API is unavailable during restore.

Scope and current limits, stated plainly:

- Etcd snapshots protect **Kubernetes API state**; they do not protect
  PersistentVolume contents — protect application data through its owning
  service (database backups, volume snapshots, object storage).
- The controller can restore a single-member or highly available etcd
  datastore. For a multi-member restore it rebuilds each member from the
  same snapshot. The manual recovery procedure covers one member only.

## Isolation and security

- Control planes run on a platform-internal network with no route from
  tenant networks; workers and workloads live in the tenant project's VPC.
- Each cluster has its own PKI — certificates are per-cluster, rotated by
  the platform.
- Inside their cluster, tenants hold full cluster-admin: their own RBAC,
  CRDs, operators and admission configuration, independent of the
  platform's project roles.
- The cluster inherits the project's network boundary: reaching a
  cluster's workloads from outside happens only through the exposure the
  tenant configures (LoadBalancer services, HTTPS routes).

## Observability

When the observability stack is enabled, managed-cluster control-plane logs and
events appear in the owning organization's Grafana. Tenants can inspect their
API servers and controllers, while the platform team monitors all control
planes centrally. The operator defines coverage and retention.

## Responsibilities

| Concern | Your platform team (via Kube-DC) | Tenant |
|---|---|---|
| Control-plane operation, PKI, datastore | Operates the control plane and datastore | — |
| Control-plane/etcd sizing | Sets limits for automatic sizing | — |
| Worker pool sizing and autoscaling bounds | — | Sets pool sizes and scaling limits |
| Kubernetes version and upgrade timing | Runs staged upgrades | Chooses a supported version and timing |
| Etcd snapshots | Runs scheduled snapshots | Sets policy and starts backups and restores |
| Workloads, in-cluster RBAC, CRDs, operators | — | Manages cluster workloads and access |
| Application data protection | — | Configures backups for each service |
| Network exposure of cluster workloads | Provides EIPs and routes | Configures exposure |

---
