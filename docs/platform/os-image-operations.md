---
title: OS-image operations
description: How OS images and golden images are mirrored, produced, distributed, gated, and promoted, for Linux and for Windows.
---

import {OsImageOperationsDiagram} from '@site/src/components/Diagram/PlatformTopologyDiagrams';

# OS-image operations: canonical operator guide

This is the operator-facing guide to how a tenant gets a working VM disk. It covers
both halves of the system and both producers. The S3 mirror machinery itself
(discovery adapters, refresh/gc CronJobs, bucket layout) is documented separately in
[Managing OS images](managing-os-images.md); this page is about the pipeline that turns
those images into something a tenant can boot in seconds.

## The two halves, and why both exist

**The mirror** copies upstream OS images into the platform's own S3 bucket (`cdi-os-images`) on a
schedule and rebuilds the catalog the UI dropdown reads. It exists so that creating a VM
never depends on quay.io or a distro mirror being up, so restricted and air-gapped
installs work at all.

**The goldens** turn those images into **ready-to-clone snapshots** on compatible CSI storage. Creating a
VM is then not a download: it is a snapshot clone, near-instant, costing almost no space
until the guest starts writing.

You need both. The mirror alone still leaves every VM creation waiting on a multi-GiB
disk write. The goldens alone leave you depending on the internet to rebuild them.

<details data-github-only>
<summary>Image preparation and promotion</summary>

```text
Linux cloud image → CDI import → block conversion ─────────┐
                                                          ├→ Ready snapshot
Windows ISO → Setup and Sysprep → verify → export → import ┘
Ready snapshot → test a clone → promote → Project snapshot → VM root disk
```

</details>

<OsImageOperationsDiagram />

## The golden contract: the one thing that must not drift

A golden is a **Ready `VolumeSnapshot`** carrying:

| Key | Kind | Meaning |
|---|---|---|
| `kube-dc.com/golden-os` | label | OS family id (also accepted as the `os-family-id` annotation) |
| `kube-dc.com/os-family-id` | annotation | canonical family id, matches the chart catalog entry |
| `kube-dc.com/os-name` | annotation | display name on the Admin → OS Images page |
| `kube-dc.com/golden-mode` | label/annotation | `Block` (RWX-Block, live-migratable) or `Filesystem` (default; assumed if absent) |
| `kube-dc.com/golden-active` | label | Blue/green selector. See [Promotion](#promotion-through-the-golden-active-label-legacy) |
| `kube-dc.com/clone-min-size` | annotation | stamped by the per-project seeder; the floor a clone PVC must request |

They live in `golden-images` (Filesystem) and `golden-images-block` (Block).

`ui/backend/controllers/goldenImages.js` is a *pure transform* over exactly this. It has
no idea how any golden was produced. That separation is the design: **producers vary
enormously; the contract does not.** A Windows golden built by a two-hour VM installation
and a Debian golden built by a five-minute `qemu-img convert` appear identically in the
UI and the create-VM flow, and neither required a line of UI change.

If you add a producer, produce this. Do not extend the contract to describe your
producer.

## Prepare a Block catalog release

On a supported Ceph and KubeVirt installation, the installer prepares Block/RWX
roots from the sources in the Fleet starter. To add a candidate to an existing
installation, run this command from your Fleet checkout and review the changes.

```bash
kube-dc bootstrap vm-goldens TARGET --family FAMILY
```

Replace `TARGET` with the Fleet target and `FAMILY` with its catalog family ID.
Omit `--family` to prepare every family with a source in the Fleet checkout.
Flux waits for each checksum-verified HTTPS or digest-pinned OCI import to bind
its Block/RWX PVC before taking a retained snapshot. Boot a disposable clone
and verify the guest access method before changing the selection.

Use [a selection](#promotion-prefer-a-goldenimageselection) to make that
prepared image the default for new VMs. Managed SSH requires a guest image and
Project approval qualified for managed enrollment.

## Linux conversion pipeline

Distros publish *cloud images*: already installed, already generalised. The pipeline only
changes format and snapshots them. Three chained Flux Kustomizations over
`platform/rbd-vm-block/incluster/`, with a per-cluster overlay choosing which OSes:

```
import    CDI DataVolume from a digest-pinned containerdisk   wait:true
convert   Block PVC + privileged qemu-img Job                 dependsOn import
snapshot  VolumeSnapshot                                      dependsOn convert
```

Adding an OS is three files in `clusters/<cluster>/rbd-vm-block/{import,convert,snapshot}`.
Distribution is a *rebuild per cluster* from immutable inputs. Nothing large crosses a
network boundary, and every cluster converges on an equivalent result.

## Enable prepared images on a CSI StorageClass

An installation can designate a single StorageClass for prepared images. Set
`storage.kube-dc.com/prepared-images: "true"` and
`storage.kube-dc.com/snapshot-class: <volume-snapshot-class>` on that class. Both
classes must use the same CSI driver. The CSI driver must support restoring a
PVC from a pre-provisioned snapshot that references an existing snapshot handle.
Existing Ceph installations can continue to use the implicit `rbd-vm` setup.

For a Linux Filesystem image, use CDI to import a generalized cloud image over
HTTPS to a PVC on the selected class. After the DataVolume succeeds, snapshot
that PVC into `golden-images` using the configured snapshot class and apply the
golden labels above. Keep the source disk and snapshot while projects use the
image. The project controller publishes retained snapshot aliases and marks each
alias with the restore StorageClass.

In **Create virtual machine**, select the operating system and **Prepared snapshot
image**. The console restores the root PVC from the ready snapshot and applies
the new VM's cloud-init configuration and project SSH key on first boot. The
root disk must be at least the snapshot restore size. Test a fresh boot and SSH
session in a project before promoting a new source image.

## Producer 2: Windows (bake)

Microsoft does not publish a cloud image. There is only an installer ISO, so the
bake manufactures the equivalent: boot a VM, run Setup unattended, install the guest agent,
OpenSSH and cloudbase-init, then `sysprep /generalize /oobe /shutdown`.

```
remaster  rebuild the ISO with efisys_noprompt.bin        hack/windows/automated/remaster-noprompt-iso.yaml
bake      VM installs Windows unattended, then sysprep    hack/windows/automated/build-vm.yaml
verify    check the stopped build disk before export      hack/windows/automated/verify-seal.sh
export    compressed qcow2 -> image bucket                hack/windows/automated/export-golden.yaml
```

### Run it

Use a restricted build namespace and a workstation with `jq`. The build
requires the OS mirror's bucket credentials. Only allow trusted builders to
run workloads in this namespace. Refresh the copy after credential rotation.

```bash
# 0. Prepare a dedicated build namespace. The export Job reads both
#    a Secret and a ConfigMap. Copy only its inputs, without owner references.
kubectl create namespace golden-images-build --dry-run=client -o yaml | kubectl apply -f -
kubectl -n kube-dc get secret cdi-os-images -o json \
  | jq -e 'select(.data.AWS_ACCESS_KEY_ID and .data.AWS_SECRET_ACCESS_KEY)
    | {apiVersion, kind, metadata: {name: "cdi-os-images"},
       data: (.data | {AWS_ACCESS_KEY_ID, AWS_SECRET_ACCESS_KEY})}' \
  | kubectl -n golden-images-build apply --server-side -f -
kubectl -n kube-dc get configmap cdi-os-images -o json \
  | jq -e 'select(.data.BUCKET_HOST and .data.BUCKET_PORT and .data.BUCKET_NAME)
    | {apiVersion, kind, metadata: {name: "cdi-os-images"},
       data: (.data | {BUCKET_HOST, BUCKET_PORT, BUCKET_NAME})}' \
  | kubectl -n golden-images-build apply --server-side -f -

# 1. remaster the ISO once per ISO revision: creates its own namespace, reads S3
kubectl apply -f hack/windows/automated/remaster-noprompt-iso.yaml
kubectl -n golden-images-build logs -f job/win11-iso-remaster

# 2. per-build answer file (carries a build-time password, so never commit it)
export WIN_BUILD_ADMIN_PASSWORD='...'
envsubst < hack/windows/automated/autounattend.xml > /tmp/autounattend.xml
kubectl -n golden-images-build create secret generic win11-sysprep \
  --from-file=autounattend.xml=/tmp/autounattend.xml

# 3. bake (~2h20m on SSD-backed Ceph)
kubectl apply -f hack/windows/automated/build-vm.yaml

# 4. after the build VM shuts down, check the seal and export the disk
hack/windows/automated/verify-seal.sh && kubectl apply -f hack/windows/automated/export-golden.yaml
```

Add `--from-literal=apply-updates.enabled=1` to the sysprep Secret for the monthly
refresh build; it is deliberately absent otherwise.

### Bake on fast storage only

On SSD/NVMe-backed Ceph the bake takes **~2h20m** (~90m WIM apply,
~25m specialize, ~20m in-guest bootstrap). On an HDD-backed cluster the same bake ran at
roughly **1% per 40 minutes**: days, not hours, because a Windows install is
small-random-write heavy.

**Bake where storage is fast; distribute the artifact everywhere else.** A cluster on
spinning disks is a golden *consumer*, not a producer.

### Verify a seal: "Stopped" is not "sealed"

A VM reporting `Running` and `Ready` tells you nothing about whether the build is alive,
and a VM that reached `Stopped` may have died with `C:\BUILD_FAILED` on disk. Verify
offline, with the VM halted:

```bash
# mount the Windows partition (offset from `fdisk -l` on disk.img; sector*512)
mount -t ntfs-3g -o ro,force,loop,offset=$((1312768*512)) /golden/disk.img /mnt/w
```

Four assertions, all of which must hold:

- the partition begins with an **NTFS** signature, not `-FVE-FS-` (BitLocker)
- `C:\BUILD_FAILED` is **absent**
- `C:\kube-dc-bootstrap.ps1` is **absent**. The reboot-resume task must not ship
- `C:\bootstrap.log` ends on the `sysprep /generalize /oobe /shutdown` line

While a bake is running, the console is the only honest progress signal;
`hack/windows/automated/classify-screen.py` classifies a VNC screenshot as
`setup` / `firmware` / `bootprompt` so you can tell "installing" from "wedged in the edk2
boot manager" without reading it yourself.

## Distribution

Measured: a sealed Windows golden holds ~7.7 GiB of real data on a 62.6 GiB virtual disk
and compresses to a **6.35 GiB** qcow2. Import on a receiving cluster takes ~15 minutes.

| Route | Verdict |
|---|---|
| Rebuild per cluster | Fine for Linux. For Windows it needs the ISO on every cluster, ~2.5h, and fast storage |
| Containerdisk in the zot depot | **Rejected.** A ~23 GiB blob defeated the zot S3 driver |
| **qcow2 in the image bucket, imported by CDI** | **Use this.** Proven cross-cluster, ~6 GiB, minutes |

On the receiving cluster, import the versioned image in `golden-images` using
the installation's authorized distribution source. Keep any source credential
in that namespace. The console uses the promoted project snapshot for each
tenant root disk.

```yaml
apiVersion: cdi.kubevirt.io/v1beta1
kind: DataVolume
metadata:
  name: windows-11-golden-<date>
  namespace: golden-images
  labels: { kube-dc.com/golden-os: windows-11-golden }
spec:
  source:
    http:
      url: "https://images.example.com/windows/11/BUILD_ID/windows11-x64-golden.qcow2"
      checksum: "sha256:DIGEST"
  storage:
    accessModes: [ReadWriteMany]
    volumeMode: Block
    storageClassName: rbd-vm
    resources: { requests: { storage: 75Gi } }
```

Replace the sample URL with the immutable import URL and `DIGEST` with the
SHA-256 printed by the export job. Then snapshot that PVC with the golden contract labels. Name goldens **versioned**
(`golden-windows-11-golden-<date>`) so a candidate can sit beside the incumbent.
`<date>` is the build date.

> **BYOL.** The Windows golden carries **no `<ProductKey>`**. It is an unactivated
> Enterprise Evaluation install, and cloudbase-init lets a tenant apply their own licence.
> Never publish an activated, volume-licensed, KMS-configured or key-bearing image to the
> anonymously readable bucket.
>
> **The `private/` prefix is NOT that protection.** It is a naming convention and
> nothing more. An anonymous `GET` of
> `private/windows/11/<date>/windows11-x64-golden.qcow2` returns the full object.
> The bucket is public-read throughout, so exporting a licensed image "to the
> private prefix" publishes it to the world. Licensed media needs a
> bucket whose policy actually denies anonymous reads, imported with a CDI
> `secretRef`. Beware that a Rook OBC drops a hand-applied bucket policy on
> reconcile.

## Gating

After the build VM shuts down, run `hack/windows/automated/verify-seal.sh` on the build PVC.
It checks the bake marker and the Windows Setup state before you export the disk.
Then restore and validate the candidate in a Project namespace. Run the gate from
a machine with `kubectl`, `virtctl`, Python 3, OpenSSH, FreeRDP 3, Xvfb, and `xauth`.

```bash
EXPECTED_VOLUME_MODE=Block MEM=8Gi ./hack/windows/automated/validate-clone.sh \
  <project-namespace> <block-snapshot-name> 45
```

- **Run it in a project namespace.** `golden-images` enforces PodSecurity `baseline` and
  KubeVirt needs `privileged`; do not relax a Flux-managed system namespace to force it.
- **`MEM` must be ≥ 8Gi** (the catalog `minMemory`). A failure below that is
  inconclusive, not a regression.
- **Allow time for Windows Setup and Cloudbase-Init to restart the VM.** The
  gate checks the restored claim's storage profile, SSH login and hostname, and an
  authenticated RDP desktop with the per-VM password from the guest agent.
  The SSH and RDP connections use local forwards through the Kubernetes API.
- **Use `KEEP=1`** to retain the fixture for diagnostics. The default deletes
  the VM, root claim, and both test Secrets on exit.

To gate a candidate that the seeder has not selected, publish it into the project
namespace the way the seeder does: a cluster-scoped pre-provisioned
`VolumeSnapshotContent` (`deletionPolicy: Retain`) pointing at the same `snapshotHandle`,
plus a namespaced `VolumeSnapshot` bound to it.

## Promotion: prefer a GoldenImageSelection

`GoldenImageSelection` names the one golden a family serves. It exists because the
`kube-dc.com/golden-active` label **cannot express a promotion atomically**. For what
each intermediate state does, see
[Promotion through the golden-active label (legacy)](#promotion-through-the-golden-active-label-legacy). One object per
(family, mode) makes promotion a single reviewed write, and makes "which image is this
cluster serving?" answerable from Git rather than from labels somebody has to remember
to move in the right order.

```yaml
apiVersion: kube-dc.com/v1
kind: GoldenImageSelection
metadata:
  name: windows-11-golden-filesystem
  namespace: golden-images
spec:
  family: windows-11-golden          # matches kube-dc.com/golden-os on the snapshots
  mode: Filesystem                   # Filesystem or Block: Kubernetes' volumeMode spelling
  snapshotName: golden-windows-11-20260828-f0dea74da9c5
  releaseDigest: "sha256:f0dea74da9c54ba4728b2f4841316490cadd66b7ab1ed10de46549d457eb5018"
```

Create the selection pointing at the current snapshot before staging its replacement.
Keep selection objects in `golden-images` for both modes. A `Block` selection
points to a snapshot in `golden-images-block`. Commit the new versioned
DataVolume and VolumeSnapshot, test the candidate, then update `snapshotName`
and `releaseDigest` together in a separate commit. Keep the previous import and
snapshot so you can restore the previous pair to roll back.

For a Block canary, set `kube-dc.com/catalog-project-namespace` on the
selection to the exact Project namespace. Open **Create virtual machine** in
that Project and confirm the prepared image defaults to Block/RWX. Verify
the catalog in a second Project before removing the annotation to expand the
rollout.

**It fails closed.** A family whose selection names a missing or unready snapshot is
**skipped**, not served from a sibling. Skipping is safe, because projects already
seeded keep the copy they have. Falling back is the silent wrong-image seeding the type
exists to prevent. Two selections naming different snapshots for one family are
reported and the family held, never resolved by guessing.

**Adoption is optional and order-independent.** A cluster with no CRD and no selections
behaves exactly as before, on the label path, so the manager and the CRD can roll out in
either order without breaking golden seeding.

> `mode` is spelled `Filesystem`/`Block`. It is compared case-insensitively, but a
> selection whose family or mode matches nothing governs nothing, which looks
> identical to having no selection at all. Check `status.ready` rather than assuming.

## Promotion through the golden-active label (legacy)

Without a GoldenImageSelection, goldens are selected by `kube-dc.com/golden-active`.
Exactly one per family may carry `"true"`. The Project controller reports more than one
as a conflict, and sorts an active golden ahead of the rest.

With **two goldens in a family and neither active**, selection falls back to list order
rather than intent. That is safe (the incumbent keeps serving) but it is ambiguous, and it
is the reason the label exists. Set it deliberately, only after the gate passes.

**Neither intermediate state is safe, and no ordering makes one safe.** The two
intermediate states behave like this:

- **Zero active.** The sort is stable, so with nothing labeled it preserves *API list
  order*, which is not a selection contract. Projects seed from whichever sibling the API
  returned first, and **no error is raised**. Silent and arbitrary.
- **Two active.** The controller records a conflict error, but seeding still proceeds
  against an arbitrary one of the two. Seeding does not fail for the whole family.

So the two states differ in whether anyone is told, not in whether the right image is
chosen. Run the two commands back to back, then verify each project resolved to the
handle you intended rather than assuming the sequence protected you.

> A GoldenImageSelection avoids both states: it is a single Git-owned pointer per
> (family, mode) naming the chosen snapshot, so promotion is one write with no
> intermediate state. See [Promotion: prefer a GoldenImageSelection](#promotion-prefer-a-goldenimageselection).

```bash
# 1. stand down the incumbent (the family is briefly unlabeled: arbitrary AND silent; keep this window short)
kubectl -n golden-images label volumesnapshot golden-windows-11-golden-<old-date> \
  kube-dc.com/golden-active- --ignore-not-found

# 2. promote the candidate
kubectl -n golden-images label volumesnapshot golden-windows-11-golden-<date> \
  kube-dc.com/golden-active=true
```

Rollback is the same two commands with the names swapped, in the same order: remove, then add.
Projects pick the change up on the next Project resync (15 min).

## Disk sizing: three links, and all three are required

A tenant who asks for a 200 GB Windows VM used to receive the bake size. Not
approximately: **exactly** the golden's size, on every cluster. The request was real at
the storage layer and invisible inside the guest.

Tenant VMs are native rbd **CoW restores** from a golden VolumeSnapshot, in
`Filesystem` volume mode. The restore honours the requested PVC size, but the
`disk.img` *inside* that PVC is whatever the golden had. Three separate things must
line up before a customer sees their disk, and if any one is missing the guest
silently keeps the bake size, which is exactly why this went unnoticed for so long:
each piece looks healthy on its own.

| # | Link | Where it lives | Failure signature |
|---|------|----------------|-------------------|
| 1 | The image is grown to fill its PVC | KubeVirt `ExpandDisks` feature gate | Guest disk equals the golden's size, whatever the PVC says |
| 2 | Nothing sits after `C:` on the disk | The bake removes the WinRE partition (v13+) | `Get-PartitionSupportedSize -DriveLetter C` reports `SizeMax == current` |
| 3 | The filesystem is extended into the space | cloudbase-init `ExtendVolumesPlugin` | Disk is large, `C:` is not, free space is unallocated |

**Link 1, `ExpandDisks`.** Must be in the KubeVirt CR's feature gates
(`platform/kubevirt/kubevirt-cr.yaml`). virt-launcher then expands the image before the
VM starts, and says so:

```
pre-start expansion of image /var/run/kubevirt-private/vmi-disks/rootdisk/disk.img
  to size 98767470592
```

That log line is the quickest way to confirm the gate is doing its job.

**Link 2, the WinRE partition.** Windows Setup appends a ~600 MB Recovery partition at
the END of the disk, *after* `C:`, even though the answer file only asks for
EFI + MSR + C:(Extend). Windows cannot extend a partition past a following one, so that
600 MB in the wrong place strands every byte beyond it, permanently, on every clone.
The bake runs `reagentc /disable` (moving WinRE into `C:\Windows\System32\Recovery`,
so this costs the recovery *image*, not the recovery *feature*) and deletes the
partition before sysprep.

**Link 3, `ExtendVolumesPlugin`.** Already in the golden's plugin list, in both the
unattend and service passes, with `volumes_to_extend` unset so it extends every volume.

For example, a v13 golden cloned into a 100Gi PVC reports these sizes:

```
golden C:      66.6 GB
guest  C:      98.1 GB      <- after all three links
```

> **local-path caveat.** That provisioner does not enforce PVC size, so with
> `ExpandDisks` on, a guest can grow its image toward a request the node cannot
> satisfy. The image is sparse (nothing is allocated up front) and the ceiling is what
> the customer asked for, but a guest that grows can still fill the node disk. Watch
> it on local-path-backed VMs specifically.

## Operational traps

Every one of these cost real time and none is discoverable from the symptom.

**A completed pod still holds its PVCs.** A finished Job or a stopped inspection pod keeps
its volumes attached, and the DataVolume you recreate comes back with an *empty phase* and
`ErrResourceMarkedForDeletion`. Delete the pod or Job, not just the DataVolume.

**Windows installer ISOs are ISO9660+UDF hybrids.** `xorriso -extract` reads only the
ISO9660 side and silently yields a 135-byte stub. Loop-mount them.

**Removing the boot prompt changes boot order semantics.** The "Press any key" timeout was
what let the machine fall through to the disk after Setup's first reboot. With a no-prompt
ISO the CD boots unconditionally, so the **disk must be `bootOrder: 1`** or Setup
reinstalls for ever, visible only as the percentage going *down*.

**Windows 11 24H2 encrypts the OS volume during OOBE** on any machine with a TPM and
Secure Boot, which every build VM has. The result is a golden sealed to the build
machine's TPM. `PreventDeviceEncryption` in the `specialize` pass prevents it; the seal
gate refuses to publish an encrypted volume.

**Do not blocklist an RBD client to clear a stale lock.** krbd shares a client session per
node, so blocklisting cuts RBD mapping for every workload on that node
(`rbd: map failed: (108)`). Remove the entry with `ceph osd blocklist rm` if you already
did it.

**Failed bakes leave 68Gi images behind.** On a small cluster they fill the OSD, Ceph
marks all pools full, and then released PVs *cannot* self-delete, because freeing an RBD image
needs metadata writes that the full flag blocks. Break the deadlock by raising
`full-ratio` to 0.97, deleting the released PVs, then **restoring 0.95/0.90 in the same
session**.
