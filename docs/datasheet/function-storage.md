---
title: Storage and object storage
slug: storage
hide_title: true
description: Built-in S3 buckets and operator-defined volume classes for containers and virtual machines.
---

import {StorageServiceDiagram} from '@site/src/components/Diagram/DatasheetDiagrams';

# Storage and object storage

Kube-DC installs Rook Ceph for S3-compatible storage. The platform team
chooses the disks or volumes that back the store and the storage classes
tenants can use for workloads. A Project can use an S3 bucket and a VM
disk backed by different storage systems.

## Block storage

Tenants request volumes with PersistentVolumeClaims. The storage class
determines where the data lives. Ceph RBD provides shared block storage.
Node-local volumes stay on one server. An external CSI driver can supply
volumes from a storage array. Expansion depends on the class and driver.

## Shared (read-write-many) storage

- **Shared files.** Several Pods can mount the same directory when the
  provider offers a ReadWriteMany filesystem class.
- **VM disks.** A compatible ReadWriteMany Block volume allows two hosts
  to access the disk during migration. The VM must also satisfy the
  compute and network requirements for live migration.

## S3-compatible object storage

An `ObjectBucketClaim` provisions a Project bucket. The workload takes
its access keys from a Secret and its bucket name and connection settings
from a ConfigMap. The platform also uses dedicated buckets for monitoring
and backups. Operators choose whether to expose an HTTPS endpoint.

<details data-github-only>
<summary>Diagram source for GitHub</summary>

```mermaid
flowchart TB
  ROOK["Rook Ceph<br/>Raw disks or Block PVCs"] --> OBC["ObjectBucketClaim<br/>ceph-bucket"]
  OBC --> S3["S3 buckets<br/>System data, files and backups"]
  CSI["Volume storage<br/>RBD, local disks or external CSI"] --> PVC["PersistentVolumeClaim<br/>Class and access mode"]
  PVC --> DISKS["Workload volumes<br/>Pod filesystems and VM disks"]
```

</details>

<StorageServiceDiagram />

## Snapshots, clones and images

A compatible CSI driver and snapshot class let tenants capture a volume
and restore it into a new claim. Prepared OS images can speed up VM
provisioning. Clone methods and restore times depend on the storage backend.

## Capacity and quota

Plan bucket capacity and volume capacity separately. Organization plans
can limit object storage. Project volume requests consume storage quota
even when the filesystem is nearly empty. If both use the same physical
pool, allow space for replication, growth and recovery.

## Data protection posture

| Risk | Protection | Owner |
|---|---|---|
| Disk or host failure | Replicas across the configured failure domains | Platform team |
| Unwanted changes | Volume snapshots or application backups, with tested restores | Tenant and platform team |
| Loss of a storage system or site | Independent copies outside that failure domain | Backup team |

## Responsibilities

| Concern | Your platform team | Tenant |
|---|---|---|
| Disks, tiers, replication, failure domains | Chooses the storage layout | — |
| Storage classes and quotas | Defines classes and limits | Uses storage within quota |
| Volume/bucket provisioning | Provisions resources through controllers | Requests volumes and buckets |
| Snapshots and clones | Provides supported classes and APIs | Initiates snapshots and clones |
| Backup of application data | Provides storage and snapshot APIs | Runs backups and tests restores |

---
