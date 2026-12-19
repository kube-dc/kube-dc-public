# VM storage tiers & live migration (operator guide)

Kube-DC offers three storage tiers for KubeVirt VM root disks. This page is for
**cluster operators**: how to choose a tier, how to enable the Ceph-RBD tiers on a
cluster, and how live migration works. For end-user VM creation see
[Creating a VM](/cloud/creating-vm); for the golden-image mirror see
[Managing OS Images](/platform/managing-os-images); for how Kube-DC decides which class
may serve which disk see [Storage classes](/platform/storage-classes).

## The three tiers

| Tier | StorageClass / mode | Best for | Trade-off |
|---|---|---|---|
| **Local disk** | `local-path` (Filesystem, RWO) | Single-node and write-sensitive VMs | Node-local storage with fast durable writes |
| **Shared Filesystem** | `rbd-vm` (Filesystem, RWO) | Fast boot from an existing Filesystem golden | Shared storage with single-writer access |
| **Shared Block** | `rbd-vm` (Block, RWX) | Default root for a qualified catalog image | Shared storage supports live migration when the VM and nodes meet the migration requirements |

**`rbd-vm` is an HA / mobility tier, not a universal performance tier.** On a
representative NVMe node, synchronous 4k fio showed rbd-vm durable writes ≈ **64×
slower** than a node-local disk: single-digit milliseconds against about 100µs. Reads and streaming
throughput are competitive. If the workload depends on low write latency, select
**Local disk** where the installation offers it.

## Create a VM from the catalog

When the selected OS has a qualified Project snapshot and the storage class
supports Block/RWX, the console selects that prepared image and restores its
root as a Block PVC with `ReadWriteMany` access. Other available image sources
include Filesystem snapshots, an image URL, and an existing PVC. Review the
selected storage class and generated root disk before creating the VM. Existing
VMs keep the PVCs they already use.

When **Enable live migration** is available, selecting it also sets
`evictionStrategy: LiveMigrate` and pins a CPU model shared by the nodes in the
migration pool. [Creating a VM](/cloud/creating-vm#root-disk-storage).

**Descriptive labels (non-authoritative).** Rendered VMs and their root PVC/DataVolume
carry `kube-dc.com/vm-profile` (`default` | `shared-rbd` | `instant-clone` |
`migratable`) and `kube-dc.com/storage-tier` (`<class>` | `rbd-vm-fs` | `rbd-vm-block`)
so the choice is greppable in `kubectl`. **Nothing depends on them.** The spec fields
(accessModes/volumeMode/storageClassName, evictionStrategy, cpu.model) are the source
of truth, and KubeVirt computes `LiveMigratable` from those, not from a label. Editing
or dropping a label does not change VM behaviour.

## Select the prepared VM storage class

The RBD tiers require healthy Rook storage, a Ready `CephBlockPool`, the RBD CSI
driver, and a snapshot controller. The installer prepares catalog candidates on
eligible Ceph and KubeVirt installations. To prepare an existing installation,
run `kube-dc bootstrap --repo "$PWD" vm-goldens TARGET` in a Fleet checkout and review the
generated changes before applying them.

### Use a qualified external CSI class

On a running installation, follow [Move prepared VM images](move-prepared-images.md).
For a new installation, choose one prepared VM storage class. Mark the chosen
StorageClass with `storage.kube-dc.com/prepared-images: "true"` and set its
`storage.kube-dc.com/snapshot-class` annotation to the matching `Retain`
VolumeSnapshotClass. Give the class a `storage.kube-dc.com/tier` label and
include `rwx-block` in `storage.kube-dc.com/capabilities`. Set the binding mode
to `Immediate` and the volume reclaim policy to `Delete`. Both classes must
use the same CSI driver. CDI must advertise Block/RWX in the StorageProfile
for that StorageClass.

Set these values in the target's `cluster-config.env` or pass each one as a
`--set NAME=VALUE` option to `kube-dc bootstrap init`.

```dotenv
VM_PREPARED_STORAGE_CLASS=fc-storage
VM_PREPARED_SNAPSHOT_CLASS=fc-retain
VM_PREPARED_CSI_DRIVER=CSI_DRIVER
VM_PREPARED_FLUX_DEPENDENCY=fc-storage
```

Use the names and exact driver from your installation. The Flux dependency
owns the external storage resources. If it is absent from the target, supply
its component under `platform/vm-prepared-storage/FLUX_DEPENDENCY` in your
Fleet checkout. The `vm-goldens` and `managed-ssh-images` upgrade commands use
the same configured storage. CDI imports the same sealed artifacts on that
class and takes retained snapshots with the matching snapshot class.

Before selecting an external profile for tenants, verify a CDI import and two
independent Block/RWX restores on the actual driver and array. Boot a VM from
each restore, verify the guest has independent data and host keys, and check
Managed SSH enrollment on a supported image. Enable live migration after a
VM migrates between the intended hosts with its boot disk attached.
[Storage class metadata](storage-classes.md) · [Image promotion](os-image-operations.md)

### 1. The `rbd-vm` StorageClass + FS instant-clone

Wire the `rbd-vm` component as its own Flux Kustomization (it is intentionally
excluded from the shared platform path so clusters opt in). The http golden images
resolve their S3 host from the cluster config, so the Kustomization **must** enable
`postBuild.substituteFrom` the cluster-config ConfigMap. After you apply it, the platform's
per-project seeder makes each project a same-namespace snapshot of every golden, and
VM creation from a matching OS becomes a ~1s copy-on-write clone.

### 2. Prepare and select a Block golden

The current pipeline imports a checksum-pinned HTTPS image or an OCI digest
into a CDI Block/RWX volume and takes a retained snapshot after the import
succeeds. Boot a disposable clone and verify its guest access before adding a
`GoldenImageSelection` that names the exact OS family and snapshot. The
release digest is optional: it gives Projects a versioned mirror when the
snapshot carries matching release metadata, and never blocks seeding. Add the `kube-dc.com/catalog-project-namespace` annotation to restrict
the selection to one canary Project.

For an image update, build a new versioned snapshot and qualify it before
updating the selection. Keep the previous snapshot available for pending
restores and rollback. [Managing OS images](/platform/managing-os-images).

## Live migration

When a VM's root is RWX-Block and the cluster has a **migration pool**, the VM is
live-migratable. Its `VirtualMachineInstance` reports `LiveMigratable: True`, and
`StorageLiveMigratable: True`.

### Migration pools (the CPU constraint)

You **cannot live-migrate a VM across incompatible CPUs** (for example, AMD ↔ Intel). A
*migration pool* is a set of **≥2 schedulable, Ready, un-cordoned nodes of the same
vendor** that share a CPU model. The platform derives pools from the KubeVirt
node-labeller and the UI enables the **Enable live migration** checkbox (under Shared
RBD) only when a pool exists **and** a Block golden exists for the selected OS.
Migratable VMs are pinned to the pool's CPU model, so they land on, and stay within,
that pool.

On a mixed cluster (say 1 AMD node + 2 Intel nodes) there is exactly one pool (the two
Intel nodes); the lone AMD node can host VMs but they aren't migratable.

### Triggers and prerequisites

- The UI sets `evictionStrategy: LiveMigrate` on migratable VMs, so a node drain
  live-migrates them automatically. To trigger manually, create a
  `VirtualMachineInstanceMigration` referencing the VMI.
- :::warning CPU headroom
  Live migration **temporarily runs two copies** of the VM (source + target
  `virt-launcher` pods) while memory is copied. The project needs **free CPU quota ≥
  the VM's CPU** or the migration is rejected (`migrationRejectedByResourceQuota`) and
  sits Pending with no target pod. Keep headroom, or migrate smaller VMs first.
  :::
- Storage: a large golden clone needs matching free **storage** quota. A ~75Gi
  Windows golden needs ~75–80Gi free before the clone will provision.

### Verify the result

```bash
# Is the VM migratable?
kubectl get vmi <name> -n <project> \
  -o jsonpath='{range .status.conditions[*]}{.type}={.status} {end}'
# LiveMigratable=True StorageLiveMigratable=True → good

# Migrate it
kubectl apply -f - <<EOF
apiVersion: kubevirt.io/v1
kind: VirtualMachineInstanceMigration
metadata: { name: <name>-m, namespace: <project> }
spec: { vmiName: <name> }
EOF
kubectl get vmim <name>-m -n <project> -o jsonpath='{.status.phase}{"\n"}'  # Succeeded
```
