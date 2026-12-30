---
title: OS-image operations
description: How OS images and golden images are mirrored, produced, distributed, gated, and promoted, for Linux and for Windows.
---

import {OsImageOperationsDiagram} from '@site/src/components/Diagram/PlatformTopologyDiagrams';

# OS-image operations

Open **Platform administration → Compute → OS images** to compare the
sources for each operating system. Start with **Overview**. To verify
what a particular tenant can use, open **Create virtual machine** in the
target Project and check [Image source](/cloud/creating-vm#choose-the-image-and-compute).

## Read the OS inventory

A *golden* is a prepared disk snapshot that Kube-DC can clone for a VM.
A family can have multiple snapshots and a separate managed SSH image.
The counts on the page measure different things.

| View | What it counts or shows | What to check |
|---|---|---|
| **Overview** | One row per OS family ID across the reported sources, excluding retained-only history | Compare the regular disk sources with the managed SSH release. |
| **[Managed SSH](managed-ssh-image-flow.md#manage-images-in-admin)** | Selected release, guest agent, test results, schedule and Project catalog state | Check a Project by namespace. On compatible installations, queue a family change or a site-wide rollback. |
| **Catalog** | OS families in the mirror catalog, including source locations and checksums | **Listed** means a catalog record exists. A catalog import writes a new disk for the VM. The tenant list can also include snapshot-only images supplied by the installation. |
| **Block selections** | Regular Block snapshots named by `GoldenImageSelection` objects | Check the source state, selection name, and scope. **Project only** names the Project namespace. A site selection can have a Project override. |
| **Other snapshots** | Other labeled or scheduled golden snapshots, including older Block and legacy Filesystem images | **Retained** marks an older scheduled import. Check dependencies before removing a snapshot. |
| **Converter jobs** | Jobs in `golden-images-block` from the legacy conversion workflow | A completed job records a conversion. Check **Block selections** for publication. The managed SSH builder runs separately. |

**Ready** describes the source snapshot. It doesn't establish that the Project
mirror exists or that the VM can live migrate. **Pending** means the snapshot
isn't ready. For **Missing**, **Deleting**, or **Error**, inspect the named
source. For **Mismatch**, compare the volume mode, family, and release
digest with the selection. For **Conflict**, check for duplicate selections within
one family and scope. **Unknown** means a read failed or the backend didn't
report that inventory.

### Check managed SSH separately

**In release** means the family appears in the site's selected managed SSH
manifest. **No entry** means the selected manifest omits it. **No release**
means the site has no managed release ConfigMap. Check Project eligibility
and approval before promising managed access.

The site builder installs and tests the guest agent on a pinned vendor image.
The manager reads `managed-ssh-images.json` from the
`vm-ssh-image-candidates/vm-ssh-managed-images` ConfigMap and publishes
eligible images to Project catalogs. A regular **Prepared snapshot image**
can boot even when the Project lacks an **Approved managed snapshot**.
See [How managed SSH images reach a VM](managed-ssh-image-flow.md).

For example, Ubuntu can have both images. With **Enable managed SSH**
selected, the wizard uses the approved managed disk. Clear the checkbox
to inspect the regular sources. For Gentoo, the managed build includes the SSH
agent and QEMU guest agent. Check the managed image and its Project
catalog entry separately from the regular Block snapshot.

## Bootstrap VM images

1. On a KubeVirt installation, check [prepared VM storage](vm-storage-tiers.md#select-the-prepared-vm-storage-class).
   Use Ceph or a qualified external CSI driver that supports shared Block
   restores. For a local-only installation, keep catalog imports available.
2. Run your usual `kube-dc bootstrap init` with `--dry-run`,
   `--vm-storage-mode=auto`, and `--managed-ssh-images=auto`. Check the
   plan before applying it. The two options control separate image paths.
3. For regular images, check which Block families the Fleet starter
   supplies. Use `--vm-golden-block` to restrict the set. For named SSH
   access, verify the managed image prerequisites and follow
   [Set up managed SSH](managed-vm-ssh.md). An automatic plan can skip
   managed image preparation when prerequisites are missing.
4. After reconciliation, check the selection and release in Admin. In a
   test Project, verify each intended image source, boot a disposable VM,
   and confirm the intended login. For a Project-only selection, check a
   second Project to confirm the scope.

### Decide which snapshots to keep

Use **Block** for prepared disks on compatible storage. The VM uses a disk
device directly. **Filesystem** stores a virtual disk file on a volume.
It remains a compatibility path for older installations. Both can use
`rbd-vm`, so check the volume mode as well as the storage class.

You can omit Filesystem goldens on a fresh installation when all required
prepared images have verified Block replacements. Keep the **Catalog**
import path for independent imports and local disks. Before retiring
older snapshots or converter jobs, verify replacement coverage in every
affected Project, including snapshot-only operating systems. Check clone
dependencies and rollback requirements with the storage operator. Changing
the default doesn't convert existing VM disks. Keep the `golden-images`
namespace because it also holds Block selections.

## Prepare regular golden images

The diagram shows the regular image path. For a per-VM import, see
[Manage OS images](managing-os-images.md).

<details data-github-only>
<summary>Image preparation and promotion</summary>

```text
Linux cloud image → CDI import → Block volume ─────────────┐
                                                          ├→ Ready snapshot
Windows ISO → Setup and Sysprep → verify → export → import ┘
Ready snapshot → test a clone → promote → Project snapshot → VM root disk
```

</details>

<OsImageOperationsDiagram />

## Identify golden snapshots

A versioned Block selection points to a candidate in `golden-images-block`.
The source carries the `kube-dc.com/golden-candidate-family` label and
`kube-dc.com/golden-release-digest` annotation. The Project mirror has a
`kdc-golden-release-` name. The manager also recognizes regular snapshots
with these labels and annotations.

| Key | Kind | Meaning |
|---|---|---|
| `kube-dc.com/golden-os` | label | OS family id (also accepted as the `os-family-id` annotation) |
| `kube-dc.com/os-family-id` | annotation | canonical family id, matches the chart catalog entry |
| `kube-dc.com/os-name` | annotation | display name on the Admin → OS Images page |
| `kube-dc.com/golden-mode` | label/annotation | `Block` for a block device or `Filesystem` for a disk file. Older snapshots can omit the mode and default to Filesystem. |
| `kube-dc.com/golden-active` | label | Blue/green selector. See [Promotion](#promotion-through-the-golden-active-label-legacy) |
| `kube-dc.com/clone-min-size` | annotation | stamped by the per-project seeder; the floor a clone PVC must request |

The regular source namespaces are `golden-images` for Filesystem and
`golden-images-block` for Block. For scheduled imports, the platform follows
the DataImportCron's DataSource to identify the current snapshot.

## Prepare a Block catalog release

On a KubeVirt installation with qualified storage, the installer prepares Block/RWX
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

Use [a selection](#promotion-prefer-a-goldenimageselection) to publish the
regular prepared image. Verify the default in the target Project. Managed SSH requires a guest image and
Project approval qualified for managed enrollment.

## Linux conversion pipeline

Older installations use three chained Flux Kustomizations under
`platform/rbd-vm-block/incluster/`. The **Converter jobs** tab shows the
conversion step. For new images, use [a Block catalog release](#prepare-a-block-catalog-release).

```
import    CDI DataVolume from a digest-pinned containerdisk   wait:true
convert   Block PVC + privileged qemu-img Job                 dependsOn import
snapshot  VolumeSnapshot                                      dependsOn convert
```

The per-cluster overlay specifies which operating systems to convert.

## Enable prepared images on a CSI StorageClass

An installation can designate a single StorageClass for prepared images. Set
`storage.kube-dc.com/prepared-images: "true"` and
`storage.kube-dc.com/snapshot-class: <volume-snapshot-class>` on that class. Both
classes must use the same CSI driver. The CSI driver must support restoring a
PVC from a pre-provisioned snapshot that references an existing snapshot handle.
Existing Ceph installations can continue to use the implicit `rbd-vm` setup.

If an older installation still requires a Linux Filesystem image, use CDI to import a generalized cloud image over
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

Microsoft publishes an installer ISO, not a cloud image.
`hack/windows/automated/bake.sh` makes the image from it, without anyone at a console:
it installs Windows in a build VM, adds the virtio drivers, the guest agent, OpenSSH and
cloudbase-init, seals the disk with Sysprep, checks the seal, and exports a compressed
qcow2 to the image bucket.

| `--version` | Image | Evaluation period of each VM |
|---|---|---|
| `11` | Windows 11 Enterprise | 90 days |
| `2022` | Windows Server 2022 Standard with Desktop Experience | 180 days |
| `2025` | Windows Server 2025 Standard with Desktop Experience | 180 days |

All three come from Microsoft's public evaluation ISOs and contain no product key. Every
installation bakes its own copies from Microsoft's media, or replicates images it is
entitled to (see [Bring it to a cluster](#bring-a-windows-image-to-a-cluster)). For what
tenants have to do about licences, see
[Licensing model](windows-vm-setup.md#licensing-model-bring-your-own-license).

### Bake it

The cluster needs KubeVirt, CDI, the `cdi-os-images` bucket (Secret and ConfigMap in
`kube-dc`), a storage class with Filesystem volumes on SSD or NVMe and about 150 GiB
free on it during the bake, and outbound HTTPS to Microsoft and fedorapeople.org. The
machine that runs the script needs `kubectl` with cluster-admin, `envsubst`, `curl`,
`sha256sum` and `xorriso`.

```bash
hack/windows/automated/bake.sh --version 11   --storage-class <fast-class> --updates --cleanup
hack/windows/automated/bake.sh --version 2022 --storage-class <fast-class> --updates --cleanup
hack/windows/automated/bake.sh --version 2025 --storage-class <fast-class> --updates --cleanup
```

- `--updates` installs the current Windows updates in the build VM before the seal.
  Without it the image has the state of Microsoft's ISO, which can be more than a year
  old. Repeat the bake every month to keep new VMs up to date.
- `--replace` deletes the build VM and disk of an earlier bake that is still there.
- `--cleanup` deletes the build VM and its disk after a successful export.
- `--media-only` only stages the installer media in the bucket.

The script copies the bucket credentials into the namespace `golden-images-build` and
stages the evaluation ISO and virtio-win 0.1.302 in the bucket when they are missing,
each checked against a pinned SHA-256. When Microsoft publishes a new ISO revision, the
media step fails on the digest: review the new ISO, then run again with
`WIN_ISO_SHA256=<digest>`. On NVMe disks a bake takes about 25 minutes, updates one to
three hours more, and the export 5 to 20 minutes. The script follows the guest's
`C:\bootstrap.log` and stops at a `FATAL` line, leaving the build VM running for
inspection. It ends by printing the DataVolume and VolumeSnapshot pair for the release
with its checksum.

The files it uses, all in `hack/windows/automated`:

```
build-iso.sh                  assets ISO: installers and the in-guest scripts
remaster-noprompt-iso.yaml    installer ISO that starts without a key press
autounattend.xml              answer file for Windows Setup
build-vm.yaml                 build VM and its disks
bootstrap.ps1                 everything that happens in the guest, up to Sysprep
apply-updates.ps1             one pass of Windows updates
verify-seal.sh                the disk proves that the bake sealed
export-golden.yaml            compressed qcow2 -> image bucket
validate-clone.sh             gate: two clones, SSH, RDP and licence checks
```

`build-iso.sh` packs the scripts and the checksummed cloudbase-init and Win32-OpenSSH
installers into an ISO in the image bucket, which the build VM gets as a CD. A script
change needs no container image push. Object names (`win11-*`, `ws2022-*`, `ws2025-*`)
and bucket keys (`windows/11/`, `windows/server-<year>/`) follow the release, so bakes of
different releases do not share state.

### Bake on fast storage only

A Windows installation writes many small random blocks. On an HDD-backed cluster it ran
at roughly **1% per 40 minutes**: days, not hours. Bake where storage is fast and
distribute the image from there. A cluster on spinning disks is a golden *consumer*, not
a producer.

### Verify a seal: "Stopped" is not "sealed"

A VM that reached `Stopped` may have died with `C:\BUILD_FAILED` on its disk.
`verify-seal.sh`, which `bake.sh` runs for you, reads the stopped disk. All of this must
hold:

- the Windows partition is **NTFS**, not BitLocker (`-FVE-FS-`)
- `C:\BUILD_FAILED` is absent, `C:\BUILD_OK` has the current marker, and Windows Setup
  recorded that the image is generalized
- `C:\kube-dc-bootstrap.ps1` is absent, and `C:\bootstrap.log` ends on the Sysprep line
- the task that starts the evaluation period of a clone is there
- with `--updates`, `C:\bootstrap.log` says that Windows is up to date, and to which build
- no SSH host keys and no managed SSH state of the build VM are in the image

While Setup runs, the console is the only honest progress signal.
`classify-screen.py` classifies a VNC screenshot as `setup`, `firmware` or `bootprompt`,
so you can tell "installing" from "wedged in the edk2 boot manager".

### What the image contains

- **Drivers.** Besides the drivers Setup loads, the bake stages vioscsi (disks attached
  to a running VM sit on virtio-SCSI), viofs (managed SSH reads its settings through it),
  fwcfg, viogpudo, pvpanic and vioinput, from the folder of the release on the virtio-win
  ISO (`w11`, `2k22` or `2k25`).
- **OpenSSH.** The bake installs Win32-OpenSSH on every release and opens port 22 on all
  profiles, because the NIC of a VM is Public. Server 2025 ships its own OpenSSH with a
  rule for the Private profile only, and Server 2022 ships none.
- **Password.** KubeVirt alone sets the `kube-dc` password, from the
  `<vm>-console-credentials` Secret. cloudbase-init runs no `SetUserPasswordPlugin`, and
  the bake patches its cloud-config `users` handler so it leaves the password of an
  existing account alone. Either would replace the tenant's password with a random one
  seconds after KubeVirt set it.
- **Administrator.** A first-boot hook in `SetupComplete.cmd` disables the built-in
  Administrator (generalize leaves it blank and must-change) and sets the SAN policy to
  OnlineAll.
- **Disks.** The scheduled task `kube-dc disks` (startup and every minute) brings
  attached disks online, formats a disk as NTFS only when its first and last MiB are
  zero, and extends the last volume of a disk that grew. A clone grows C: to the size
  the tenant picks.
- **Evaluation period.** The scheduled task `kube-dc evaluation` activates the evaluation
  online when a clone starts for the first time, and then deletes itself. Windows also
  does this by itself, but only once a day, and the restart at the end of the set-up can
  interrupt it. Until the evaluation is activated, Windows shuts the VM down every hour.
  A new VM therefore needs HTTPS to Microsoft.
- **Managed SSH.** The image contains the service for managed SSH, `kube-dc-vm-ssh`. It
  stops by itself in a VM that does not use managed SSH. See
  [Offer a Windows image with managed SSH](#offer-a-windows-image-with-managed-ssh).
  `bake.sh` takes the program out of the image builder
  that the CronJob `kube-dc/vm-ssh-site-images` runs, the same version the managed Linux
  images get. The bake stops at step 3 when that builder is too old to have the program,
  or when the installation has managed SSH images but does not build them. Then set
  `VM_SSH_GUEST_EXE=<file>`, or `VM_SSH_GUEST_EXE=none` to bake without the service.
  Without managed SSH the image has no such service.

| | Windows 11 | Windows Server 2022 and 2025 |
|---|---|---|
| Firmware | EFI with Secure Boot, SMM and TPM, which Windows 11 requires | EFI without Secure Boot, no SMM, no TPM |
| Build disk | 64 GiB | 40 GiB |
| Catalog family | `windows-11-golden` | `windows-server-2022`, `windows-server-2025` |
| Smallest VM | 2 vCPU, 8 GiB, 70 GB disk | 2 vCPU, 8 GiB, 45 GB disk |

### Bring a Windows image to a cluster

The steps are the same for all releases. `<family>` is the catalog family.

1. **Get the release into the cluster's bucket.** Either bake it there with `bake.sh`,
   or copy a release you are entitled to with `replicate-golden.yaml` (source URL, key
   and SHA-256 from the exporting cluster's `EXPORT_OK` line). Do not point a cluster at
   another cluster's bucket.
2. **Import it.** Commit the pair the script printed to the cluster's Fleet: the
   DataVolume in `golden-images-block` on the RWX Block class and the VolumeSnapshot on
   the retained snapshot class, both labelled `kube-dc.com/golden-os: <family>` and
   `kube-dc.com/golden-mode: Block`. Use a URL the CDI importer can reach. Keep the
   `checksum`.
3. **Run the gate** (see [Gating](#gating)), or create a VM in the console and check a
   remote desktop logon with the typed password, SSH, and an attached disk.
4. **Select it as a canary.** Create the `GoldenImageSelection` `<family>-block` (family
   `<family>`, mode `Block`, `snapshotName` of the new snapshot) with
   `kube-dc.com/catalog-project-namespace` set to one Project. Check the catalog there,
   then remove the annotation to serve every Project. The manager re-seeds Projects on
   its next sync, about every 15 minutes.
5. **Roll forward and back.** For a new release, add a new pair beside the current one,
   gate it, then change `snapshotName`. Keep the previous pair until no clone depends
   on it.

### Offer a Windows image with managed SSH

With managed SSH, each person signs in to the Windows VM with an account of their own
(see [Use managed SSH on a VM](/cloud/managed-vm-ssh#windows-vms)). The installation must
[build its managed SSH images](managed-vm-ssh.md#prepare-the-guest-images) itself. The
daily job does not bake Windows. It offers the file that you baked and tested.

Do this only with an image without a product key, as `bake.sh` makes it. The job reads the
file without a password, so everybody who knows the address can download it, and it offers
the image to every Project with managed SSH. An image from licensed media belongs only into
the Project of its owner. See
[Licensing model](windows-vm-setup.md#licensing-model-bring-your-own-license).

1. **Check the release.** The release notes of your Kube-DC version must list managed SSH
   for Windows. An older manager would start the image as a Linux VM.
2. **Bake the image and run the [gate](#gating).** At its end, `bake.sh` prints the entry
   for step 4. It prints none for an image without the managed SSH service. Use the
   scripts and the image builder of Kube-DC 0.9.41 or later. In an image from older
   scripts, a VM with managed SSH refuses the Project key. Bake such an image again. VMs
   without managed SSH are not affected.
3. **Let the job read your file.** Do this once per cluster. Add the patch to
   `spec.patches` of the Flux Kustomization `vm-ssh-site-images` in the cluster's Fleet
   configuration. Without it the job ignores the file and offers no Windows image.

   ```yaml
   - target: {kind: CronJob, name: vm-ssh-site-images}
     patch: |-
       apiVersion: batch/v1
       kind: CronJob
       metadata: {name: vm-ssh-site-images, namespace: kube-dc}
       spec:
         jobTemplate:
           spec:
             template:
               spec:
                 containers:
                   - name: build
                     env:
                       - {name: VM_SSH_SITE_SOURCES, value: /etc/kube-dc-site-sources/site-sources.json}
                     volumeMounts:
                       - {name: site-sources, mountPath: /etc/kube-dc-site-sources, readOnly: true}
                 volumes:
                   - name: site-sources
                     configMap: {name: vm-ssh-site-sources, optional: true}
   ```

4. **Name the image.** Put the entry into the ConfigMap `vm-ssh-site-sources` in the
   cluster's Fleet configuration. The families are `windows-11`, `windows-server-2022`
   and `windows-server-2025`. `bootTest` states that the gate has passed.

   ```yaml
   apiVersion: v1
   kind: ConfigMap
   metadata:
     name: vm-ssh-site-sources
     namespace: kube-dc
   data:
     site-sources.json: |
       {"schemaVersion": 1, "families": {
         "windows-server-2025": {
           "catalogOS": "Windows Server 2025 Standard (Evaluation)",
           "login": "kube-dc", "firmware": "efi", "minimumGiB": 40,
           "url": "https://images.example.com/windows/server-2025/releases/DATE/sha256/DIGEST/windows-server-2025-x64-golden.qcow2",
           "sha256": "DIGEST", "sizeBytes": 7389563392,
           "bootTest": "two-clone-kvm-passed"
         }
       }}
   ```

5. **Run the job.** It checks that the bucket serves the file, imports it and selects it
   together with the Linux images. The daily run does the same. From then on, everybody
   who can create a managed VM in this installation can choose the image.

   ```bash
   kubectl -n kube-dc create job --from=cronjob/vm-ssh-site-images vm-ssh-site-images-windows
   kubectl -n kube-dc logs -f job/vm-ssh-site-images-windows
   ```

6. **Sign in once.** As an ordinary developer, create a VM from the image with managed SSH.
   Sign in from the browser with your own account and with the Project key, and from a
   terminal with a personal key. Withdraw the access and check that the session ends.
   Then add `"runtimeTest": "managed-login-kvm-passed"` to the entry.
   Until you do, Admin shows the image as not tested, and an administrator cannot return
   to a release that contains it from Admin.

If you have a test installation, do all steps there first. Then copy the file to the
production cluster's bucket with `replicate-golden.yaml` and name it there with
`runtimeTest` from the start, so that no user gets an image that nobody has signed in to.

For a new bake, replace `url`, `sha256` and `sizeBytes`, and leave `runtimeTest` out until
step 6 has passed again. VMs that exist already keep their disks.

- **Keep the file in the bucket** while the selected or the previous release names it. The
  job's clean-up does not touch Windows files, so delete replaced ones yourself.
- **To stop offering an image,** remove its entry. For the last one, leave
  `"families": {}`. Do not delete the ConfigMap or the patch while an image is offered: the
  job then stops with an error, so that a lost file never takes an image out of the catalog.
- **Before you go back to a manager without Windows support,** remove the entries and run
  the job.
- **To put the disks of these VMs on faster storage,** set
  `backend.vmSSH.projectCatalog.windowsStorageClass` in the values of the platform release.
  The class needs the CSI driver of the images, `Immediate` binding and the `Delete` reclaim
  policy, and Projects must be able to choose it for VM boot disks. With Ceph it may use
  another pool of the same cluster. Existing VMs keep their disks. If the class does not
  exist or does not qualify, the manager logs it and new disks stay on the class of the
  images. If a plan limits the storage of that class, the limit counts for these disks: a
  Project without room there cannot create a Windows VM.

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

> **BYOL.** The Windows goldens carry **no `<ProductKey>`** and are not activated. Each VM
> starts its own evaluation period (see
> [Licensing model](windows-vm-setup.md#licensing-model-bring-your-own-license)).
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

Before you select a Windows image, run the gate. It starts two clones of the snapshot,
one after the other, and checks each of them. Run it from a machine with `kubectl`,
`virtctl`, Python 3, OpenSSH, FreeRDP 3, Xvfb, and `xauth`.

```bash
EXPECTED_VOLUME_MODE=Block MEM=8Gi ./hack/windows/automated/validate-clone.sh \
  golden-images-build <block-snapshot-name> 45
```

The last argument is the time limit for each clone, in minutes. Set
`GATE_PROFILE=server` for Windows Server.

- **Run it in `golden-images-build`.** The gate reaches the VM through the Kubernetes
  API, and KubeVirt's API server is not connected to a Project's own network, so in a
  Project it waits for an answer until it gives up. `golden-images` enforces PodSecurity
  `baseline` and KubeVirt needs `privileged`; do not relax a Flux-managed system
  namespace to force it.
- **`MEM` must be ≥ 8Gi** (the catalog `minMemory`). A failure below that is
  inconclusive, not a regression.
- **Allow time for Windows Setup and Cloudbase-Init to restart the VM.** The
  gate checks the restored claim's storage profile, SSH login and hostname, that the
  clone has started its evaluation period, and an authenticated RDP desktop with the
  per-VM password from the guest agent. The second clone must have another SSH host key
  than the first.
  The SSH and RDP connections use local forwards through the Kubernetes API.
- **Use `KEEP=1`** to retain the fixtures for diagnostics. The default deletes
  each VM, its root claim, and both test Secrets.

The snapshot has to be in the same namespace as the clone. The simplest way is to apply
the pair that `bake.sh` printed once more with the namespace `golden-images-build`, and
to delete that copy after the gate. Give the copy a snapshot class with
`deletionPolicy: Delete`; with a retaining class the deleted copy's snapshot stays in the
storage. To test the snapshot that you already imported,
publish it there the way the seeder publishes images to Projects: a cluster-scoped
pre-provisioned `VolumeSnapshotContent` (`deletionPolicy: Retain`) pointing at the same
`snapshotHandle`, plus a namespaced `VolumeSnapshot` bound to it. Such a snapshot does
not report its size, so give it the annotation `kube-dc.com/clone-min-size` with the size
of the imported disk, for example `40Gi`.

In both cases the `VolumeSnapshot` needs the label `kube-dc.com/golden-mode: Block`. The
clones use the storage class `rbd-vm`; set `STORAGE_CLASS` if the installation has
another one.

## Promotion: prefer a GoldenImageSelection

`GoldenImageSelection` names the one golden a family serves. It exists because the
`kube-dc.com/golden-active` label **cannot express a promotion atomically**. For what
each intermediate state does, see
[Promotion through the golden-active label (legacy)](#promotion-through-the-golden-active-label-legacy). One object per
(family, mode, scope) makes promotion a single reviewed write, and makes "which image is this
cluster serving?" answerable from Git rather than from labels somebody has to remember
to move in the right order.

```yaml
apiVersion: kube-dc.com/v1
kind: GoldenImageSelection
metadata:
  name: windows-11-golden-block
  namespace: golden-images
spec:
  family: windows-11-golden
  mode: Block
  snapshotName: catalog-windows-11-golden-f0dea74da9c54ba4
  releaseDigest: "sha256:f0dea74da9c54ba4728b2f4841316490cadd66b7ab1ed10de46549d457eb5018"
```

Create the selection pointing at the current snapshot before staging its replacement.
Keep selection objects in `golden-images` for both modes. A `Block` selection
points to a snapshot in `golden-images-block`. Commit the new versioned
DataVolume and VolumeSnapshot, test the candidate, then update `snapshotName`
and `releaseDigest` together in a separate commit. Keep the previous import and
snapshot so you can restore the previous pair to roll back.

For a Block canary, set `kube-dc.com/catalog-project-namespace` on the
selection to the exact Project namespace. In that Project it overrides the
family's unscoped selection; other Projects keep the unscoped one. Open **Create virtual machine** in
that Project and confirm the prepared image defaults to Block/RWX. Verify
the catalog in a second Project before removing the annotation to expand the
rollout.

**An image can put its disks on another storage class.** New VM disks normally use
the installation's prepared-image class. To place the disks of one image elsewhere,
for example Windows on a faster pool, set `kube-dc.com/clone-storage-class` on its
selection:

```yaml
metadata:
  annotations:
    kube-dc.com/clone-storage-class: rbd-vm-nvme
```

The class must use the CSI driver of the image, and Projects must be able to choose it
for VM boot disks. With Ceph it may use another pool of the same cluster. Projects show
the new class after their next sync, within 15 minutes. Existing VMs keep their disks. If
the class does not exist or uses another driver, the manager logs the reason on every
Project sync and new disks stay on the prepared-image class.

A clone reads everything it has not written yet from its image. If the image stays on
the slower pool, the first boot of a new VM waits for that pool. To avoid that, import a
Block image into the class that its clones use:

1. Copy the DataVolume that `kube-dc bootstrap vm-goldens` generated for the image. Give
   it a new name, change only `storageClassName`, and wait until its phase is `Succeeded`.
2. Then copy the generated VolumeSnapshot. Give it a new name and set
   `persistentVolumeClaimName` to the new DataVolume's name. Do not create the snapshot
   earlier: it would contain an unfinished image.
3. When the snapshot is ready, select it and keep the annotation.

If you remove the annotation later, new disks go back to the prepared-image class.

The setting belongs to one selection object. Set it on the
Filesystem and on the Block selection if the family has both, repeat it on a
Project-scoped canary selection, and keep it when you replace a selection. Managed SSH
images do not follow it; for Windows they have
[their own setting](#offer-a-windows-image-with-managed-ssh).

**`releaseDigest` is optional and never blocks seeding.** Platform administrators own
these images; the digest is a record of what was imported. A Block snapshot built by
the regular catalog pipeline carries matching release metadata
(`kube-dc.com/golden-candidate-family`, `kube-dc.com/golden-release-digest`, a
retained snapshot of the original import), and Projects get a versioned release
mirror of it. Any other snapshot named by the selection, such as one you imported
and labelled with `kube-dc.com/golden-os`, is seeded as a regular golden. The manager
logs once why the digest was not used. Seeding needs only a ready snapshot in the
selected volume mode on the prepared-image CSI driver; the snapshot class may be any
class of that driver.

**It fails closed.** A family whose selection names a missing or unready snapshot is
**skipped**, not served from a sibling; for a Block selection the manager reports a missing
or deleting snapshot on every Project sync. Skipping is safe, because projects already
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
