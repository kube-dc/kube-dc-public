---
title: How managed SSH images reach a VM
description: The path of a managed SSH image from the vendor download to a VM's root disk, what each stage creates, and how to follow an image through it.
---

import {
  ManagedSshGenerationLifecycleDiagram,
  ManagedSshImageOverviewDiagram,
  ManagedSshProjectMirrorDiagram,
  ManagedSshSiteJobDiagram,
} from '@site/src/components/Diagram/ManagedSshImageDiagrams';

# How managed SSH images reach a VM

Kube-DC starts with a vendor cloud image, installs its managed SSH guest agent, then tests and publishes the disk. When a tenant creates a managed VM, the platform clones the approved disk and enrolls the first administrator. It doesn't build a new image for each VM.

A regular catalog entry or prepared snapshot can exist without a managed SSH image. For Gentoo, the managed builder installs the SSH and QEMU guest agents. A Project offers managed SSH once the approved image has an active catalog entry. Mirroring the regular Gentoo disk alone leaves that step outstanding.

## Manage images in Admin

As a platform superadmin, open **Platform administration → Compute → OS images → Managed SSH**. Start with the family row, then check the target Project. The page separates three decisions.

| Question | Where to look |
| --- | --- |
| Can this installation build the family? | A compatible local builder reports its supported families. For a missing family, check the pinned builder's sources, compatible guest package and boot and login tests. Adding a new distribution requires a qualified builder release. |
| Which disk will the site offer? | **Selected** identifies a family in the current release. **Agent / tests** describes that disk. **Last build** shows when a disk was built and the latest attempt, which can fail while an older tested disk stays selected. A dash means no build time was reported. |
| Has the Project received it? | Enter the **Project namespace** and choose **Check Project**. **Active** means the Project catalog has an active entry for that family. **Retained** preserves an older entry. **Preparing** means the catalog isn't ready. Check [Organization scope and catalog mode](managed-vm-ssh.md#enable-managed-ssh) and verify the wizard as a Project member before promising access. |

### Change the site offer

**All actions apply across the installation.** Checking a Project only filters the information you see. Changing a managed image leaves existing VM disks, user accounts and ordinary OS images in place.

1. Check the selected release, the schedule and the latest site job. Review the affected families in the confirmation dialog, then choose **Queue request**.
2. Wait for the next full run of `vm-ssh-site-images`. The builder checks one request against the release and policy you reviewed. The request takes the place of that run's routine build.
3. Refresh the page. **Queued** means the builder hasn't recorded a decision yet. **Applied** confirms the change. **Rejected** means the request no longer fits the release or policy. **Failed** means the builder couldn't qualify the change. For either problem, check the job logs and the selected release before retrying.
4. After the manager reconciles, check the Project again. A successful job alone doesn't confirm tenant access.

| Action | What the builder does |
| --- | --- |
| **Enable** | Builds and tests a supported, unselected family. A retired family rejoins routine builds only after it qualifies. |
| **Rebuild** | Builds and tests the selected family again even with unchanged inputs. A failure leaves the selected release in place. |
| **Retire** | Removes the family from new managed VM offers and subsequent routine builds. At least one family must remain. |
| **Roll back release** | Checks the previous release and its candidate snapshots, then restores the entire previous family set and retirement policy. This pauses routine builds for the current builder digest. |
| **Resume builds** | Lifts the rollback hold. The following routine run can select new images. Changing the builder digest also ends the hold. |

### When controls are unavailable

- For a **Fleet retired** family, change the explicit retirement policy in Fleet first. For example, `--retire-family debian-12` keeps Debian 12 out of new managed offers even when the builder supports it.
- A [Fleet-selected release](managed-vm-ssh.md#prepare-the-guest-images) is managed through Fleet. Older installations can also show the release without controls.
- For local builds, pin a compatible `VM_SSH_SITE_IMAGE` in Fleet and let a full run finish. Upgrade the platform before the builder: an older manager ignores image settings it doesn't know, such as EFI boot, and VMs from such an image don't start. A new builder digest can rebuild every enabled family once. Check [storage capacity](managed-ssh-image-storage.md) first. The builder reports its supported families and results in `site-admin.json` in the selection ConfigMap. Admin queues a request in `site-request.json`. Only the builder selects the disks.
- If the page stays read-only, check that the scheduled builder, retirement policy and storage classes match its report, the schedule is active, and no build or request is in progress. The backend must be able to read the schedule and jobs and patch the named selection ConfigMap. Keep the view read-only where policy restricts writes.
- Manage the schedule, storage profile, vendor sources and builder version in Fleet. For initial setup, see [Set up managed SSH](managed-vm-ssh.md).

## Update the guest agent

Use **Platform administration → Compute → OS images → Managed SSH → Agents on existing VMs** to review enrolled VMs. **Images for new VMs** controls the root disks that the wizard offers. Rebuilding an image leaves running disks alone. A separate rollout can install the approved `kube-dc-vm-ssh` package on an existing disk without using the Project SSH key. This rollout covers only the managed SSH agent. Maintain the guest OS and QEMU guest agent separately.

The rollout covers VMs that install DEB or RPM packages: Debian, Ubuntu, AlmaLinux, Oracle Linux, CentOS Stream, Fedora, and openSUSE Leap. Alpine, Gentoo, and Windows VMs keep the agent of the image they were created from.

### Read the inventory

| Column | What to check |
| --- | --- |
| Installed package | The running guest reports its native package version and agent binary version. The package version includes the build number. |
| Selected package | The version in the selected image for the reported family. **Image only** means the release lacks metadata required for delivery to existing VMs. |
| Version | **Outdated** means an older comparable package. **Package mismatch** calls for a package identity check. A missing, stale, or offline report gives no evidence of the installed version. |
| Update | Review the latest phase, attempt, hold deadline, and failure reason. A previous attempt can refer to a different package. Select **Refresh agents** to fetch fresh reports. |

**Fleet mode** shows the configuration of the backend's SSH service. **Rollout scope** is an additional limit. Neither guarantees an offer. The service also verifies the enrollment, package, admission rules, network reachability, and rollout budget. If the inventory is empty, check whether you have managed VMs. If versions are missing, check the reporting mode, guest connectivity, and enrollment before treating a VM as outdated.

### Find shared Project key references

Select **Project key referenced** to find running managed VMs whose instance configuration names the default shared public key. Admin reads the credential reference without reading the Secret. A reference does not prove that login works. VMs still enrolling, migrating, or awaiting recovery need their own inventory. Stopped VMs, retained keys on persistent disks, manually added keys, and classic VMs need separate checks. Before retiring a shared key, verify named access and a separate recovery login for each VM.

### Start with one Organization

1. Install matching VMSSHAccess CRDs, manager, backend, and consoles. Use a qualified builder that publishes each native package with its version, size, SHA-256 digest, security floor, and direct HTTPS download URL. Protect the image selection and its publishers as code that can run as root. If Flux owns the selection, set `backend.vmSSH.guestUpdates.fluxSelection` to `true` and restrict writes to the Fleet repository.
2. Set `backend.vmSSH.guestUpdates.mode` to `report` in the installation values. The default `"off"` stops new reports and offers. Reporting records a guest's applied policy and package without scheduling installations. Verify the initial inventory and the target change alerts.
3. Test an upgrade on a disposable VM for each package family. Verify package download, a fresh named login, an existing session, a hold, retry behavior, and recovery after a failed installation. After a failed installation, the guest returns to the package that an earlier update installed. The first update of a VM has no such package, so keep a working recovery path. Use the following values for a pilot and replace `example` with the approved Organization name.

   ```yaml
   backend:
     vmSSH:
       guestUpdates:
         mode: canary
         canaryOrganizations: [example]
         maxConcurrent: 1
         bootstrap:
           qgaOrganizations: []
           maxConcurrent: 1
   ```

4. Refresh the inventory. Check the reported package against the selected version and verify **Succeeded** and a fresh named login. Confirm that another Organization received no offer. Investigate **Needs attention** and **Missing report** before expanding.
5. To expand, add qualified Organizations to the canary list. Set `mode: "on"` and clear `canaryOrganizations` only after all eligible Organizations have approval. Leave the bootstrap list empty unless you separately approved the one-time installation below.

### Control a rollout

- **Pause offers** suspends new offers and bootstrap attempts. An accepted installation can finish. A pause preserves reporting and SSH access.
- **Limit rollout** restricts new offers to one Organization in the Fleet policy. Switching from paused to an Organization starts offers there.
- **Resume Fleet rollout** removes the extra restriction. With `"on"`, this can cover every eligible Organization, including VMs hidden by table filters.

Review the scope and release in the confirmation dialog. If either changes, refresh and review again. The controls require a superadmin and the named rollout ConfigMap. They cannot select a package, override a tenant hold, enable bootstrap, or increase concurrency. A missing or unreadable control stops new offers. Preserve the `vm-ssh-guest-rollout` ConfigMap in `vm-ssh-image-candidates`. If you delete it, a later Helm reconciliation can recreate it with Fleet scope and lift a pause. To keep offers disabled during recovery, set Fleet to `report` before replacing a lost control. Fleet retains control of explicit downgrade pins and attempt-specific retries. Check the most recent attempt before approving either. Rolling back an image selection alone does not downgrade installed packages.

### Handle older guests and holds

The self-updater downloads the approved native package over the authenticated guest connection, checks its size, digest, architecture, name, and version, and runs the native installer as root. A guest that cannot self-update needs separate verification. The one-time bootstrap uses QEMU guest agent commands as root and has its own Organization list and concurrency limit. It supports qualified amd64 Debian 12 and 13 and Ubuntu 24.04 and 26.04 guests with a matching selected package. Keep RPM bootstrap disabled. A missing report alone never authorizes installation.

Tenants can [defer an agent update](/cloud/managed-vm-ssh#check-or-defer-an-agent-update). Review the hold expiry in Admin and the security notice in VM Events. Keep the platform-managed SSH configuration intact. Use the VM's recovery channel if package verification, installation, or rollback fails. Confirm the installed version in the guest and test a fresh named login before resuming.

## The whole path

<details data-github-only>
<summary>Diagram source for GitHub</summary>

```mermaid
flowchart TD
  accTitle: How a managed SSH image reaches a VM
  accDescr: The site job bakes and tests the disk, uploads it to the image bucket, imports it as a candidate and selects it. The manager creates a mirror in each Project, and a VM's root disk is a clone of the mirror.
  Inputs[Inputs: vendor image, guest package] --> Job[Site job vm-ssh-site-images]
  Job -->|upload| Bucket[Image bucket cdi-os-images]
  Bucket -->|CDI import| Candidate[Candidate: Block PVC + retained snapshot]
  Job -->|select| Selection[Selection ConfigMap vm-ssh-managed-images]
  Selection -->|read| Manager[Manager: Project catalogs]
  Manager -->|create| Mirror[Project mirror snapshot]
  Candidate -.->|same Ceph snapshot| Mirror
  Mirror --> Root[Root disk: copy-on-write clone]
  Root --> VM[Managed VM]
```

</details>

<ManagedSshImageOverviewDiagram />

1. **Inputs.** For each OS family, the qga-bake image pins a vendor cloud image and the guest package (`.deb` or `.rpm`) of the Kube-DC release. Available families depend on the pinned build image. Examples include Debian 12, Debian 13, Ubuntu 22.04, Ubuntu 24.04, Ubuntu 26.04, AlmaLinux 9, AlmaLinux 10, Oracle Linux 9, Oracle Linux 10 and Fedora 45.
2. **Build.** The `vm-ssh-site-images` CronJob in `kube-dc` runs on a KVM node. The default schedule is 01:30 daily in the controller's time zone. Admin shows the configured schedule.
3. **Store.** The job uploads each new disk to the `cdi-os-images` bucket. When the registry depot is installed, it also pushes a ContainerDisk copy to the depot.
4. **Import.** CDI downloads the disk from the bucket into a **candidate** in the `vm-ssh-image-candidates` namespace. A candidate is a Block, ReadWriteMany PVC on the prepared VM class (`rbd-vm` by default), plus a VolumeSnapshot on a snapshot class with the Retain deletion policy (`rbd-vm-golden` by default).
5. **Select.** The job writes the new set of images into the ConfigMap `vm-ssh-image-candidates/vm-ssh-managed-images`. The manager uses only the selected record in it, `managed-ssh-images.json`.
6. **Mirror.** For every eligible Project, the manager adds the selected images to the Project's image catalog and creates a mirror snapshot in the Project's namespace.
7. **Clone.** When a user creates a managed SSH VM, its root disk is restored from the mirror. Ceph makes a copy-on-write clone of the candidate's snapshot. The VM boots and enrolls, and its access becomes **managed**.

## What the site job does in a run

<details data-github-only>
<summary>Diagram source for GitHub</summary>

```mermaid
flowchart LR
  accTitle: What the site job does for each family
  accDescr: The job checks the input key and reuses an unchanged image, or bakes, tests, publishes and imports a new one, then selects the set.
  Check[Check: input key, same = reuse] --> Bake[Bake: vendor image + guest package]
  Bake --> Test[Test: two KVM clones, login test]
  Test --> Publish[Publish: bucket qcow2, registry copy]
  Publish --> Import[Import: Block PVC + snapshot]
  Import --> Select[Select: ConfigMap record]
```

</details>

<ManagedSshSiteJobDiagram />

For each family, the job goes through these steps:

1. **Check.** It computes an input key from the vendor image checksum, the guest package checksum, the recipe and test versions, the qga-bake image digest and the publishing target. On a routine run, if the selected or pending entry has the same key and its disk is still in the bucket, the job reuses that entry and builds nothing.
2. **Bake.** It downloads the vendor image, from `VENDOR_MIRROR` when set, installs the guest package and seals the disk. Some vendors delete old files. If a file is gone or has changed, the job looks for a copy with the same checksum on Docker Hub. It needs `auth.docker.io`, `registry-1.docker.io` and the storage host that the registry names, currently `production.cloudfront.docker.com`. If it finds none, the family keeps its previous image.
3. **Test.** It boots two clones of the disk under KVM. The managed login test gives a clone a larger disk and checks that the root partition and its filesystem grow. It also opens a named SSH session and writes a file in the user's home directory. Fedora and AlmaLinux run the test with SELinux enforcing. If a test fails, that disk is not published.
4. **Publish.** It uploads the qcow2 disk and its `manifest.json` to `<family>/managed-ssh/sha256/<disk sha256>/` in the bucket, then pushes the ContainerDisk copy when a registry is configured. Then it records the new entry in `pending.json` in the selection ConfigMap. That record protects the entry from collection while it is imported.
5. **Import.** It creates the candidate DataVolume, with the bucket URL and checksum as its source, and a VolumeSnapshot of the PVC. Candidate names are a hash of the inputs, so the same build always gets the same name. The job waits until the DataVolume has succeeded and the snapshot reports `readyToUse: true`.
6. **Select.** When every family is ready or has kept its previous image, the job writes the new record to `managed-ssh-images.json` and moves the old one to `previous.json`.

Windows disks take a shorter way. The job neither bakes nor tests them, and pushes no ContainerDisk copy. It offers a file that you baked, tested and named yourself: it checks that the bucket serves it, then imports and selects it. [Offer a Windows image with managed SSH](os-image-operations.md#offer-a-windows-image-with-managed-ssh)

The job protects the current selection:

- A family that fails at any step keeps its previous image.
- A failed build cannot retire a family. Removing an offer requires an explicit retirement or a release change. An image that you named yourself also leaves the catalog when you remove its entry.
- A build never overwrites a selection that changed while it ran.
- The job never uses a candidate that the manager is collecting.

## How an image reaches a Project

<details data-github-only>
<summary>Diagram source for GitHub</summary>

```mermaid
flowchart LR
  accTitle: How a candidate snapshot becomes a VM root disk in a Project
  accDescr: The manager creates a cluster-scoped mirror content with the candidate snapshot's handle and binds a mirror snapshot to it in the Project. A VM's root disk restores from the mirror.
  subgraph Candidates[namespace vm-ssh-image-candidates]
    Disk[Candidate disk: Block PVC, rbd-vm] --> Snap[Candidate snapshot: retained, rbd-vm-golden]
  end
  Snap -->|handle| Content[Mirror content: cluster-scoped, Retain]
  subgraph Project[Project namespace]
    Mirror[Mirror snapshot kdc-vm-ssh-source-*] -->|restore| Root[Root disk kdc-vm-ssh-root-*]
    Root -->|boot| VM[Managed VM]
  end
  Content -->|bound| Mirror
```

</details>

<ManagedSshProjectMirrorDiagram />

A VM's disk claim can restore only from a VolumeSnapshot in its own namespace, so each Project gets its own mirror of the candidate snapshot. Mirrors copy no data:

1. The manager reads the selection and, for each eligible Project, records every selected image in the Project's `VMSSHProjectImageCatalog` named `vm-ssh-images`. The Organization must be in scope under `backend.vmSSH.organizations` and the manager must verify the Project namespace. With `projectCatalog.mode: off`, the manager builds no catalogs.
2. For each image, it creates a pre-provisioned VolumeSnapshotContent, `kdc-vm-ssh-mirror-<id>`. The content is cluster-scoped, has the Retain deletion policy and uses the candidate snapshot's handle. It then binds a VolumeSnapshot, `kdc-vm-ssh-source-<id>`, to that content in the Project namespace.
3. The catalog entry becomes **Active**. When a newer generation is selected, the entry turns **Retained**: new VMs no longer get it, but VMs created from it keep working. The manager removes a Retained entry and its mirror after the retention time, 30 days unless `backend.vmSSH.projectCatalog.retentionDays` sets another. An emergency block makes an entry **Blocked**. It is offered again only after it is qualified again. A Project holds at most 96 images. When a new one finds no room, the image replaced longest ago leaves earlier.
4. In `dynamic` mode, the VM wizard and the hosted MCP tool offer the Active images. On a create, the managed SSH service creates the VM with a root disk claim `kdc-vm-ssh-root-<VM UID>` whose data source is the mirror snapshot.
5. The CSI driver restores the claim as a Ceph clone of the candidate snapshot. The VM boots, its guest agent enrolls through `backend.vmSSH.ephemeralCreateOrigin`, and its VMSSHAccess reaches **managed**. The VMSSHAccess status then records the guest agent version the VM reports.

Because every VM is a clone of the same Ceph snapshot, a generation uses space on Ceph once. Each VM stores only the blocks it changes. Ceph keeps a snapshot's blocks while any clone of it exists, so a VM never depends on the candidate, the mirror or the catalog entry after it is created.

## The life of a generation

<details data-github-only>
<summary>Diagram source for GitHub</summary>

```mermaid
flowchart LR
  accTitle: The life of a managed SSH image generation
  accDescr: A generation goes from pending to selected, then superseded, then unused for a grace period, then collected.
  Pending[Pending: built, imported, not selected] --> Selected[Selected: new VMs clone it]
  Selected --> Superseded[Superseded: rollback record, in Project catalogs for the retention time]
  Superseded --> Unused[Unused: nothing names it, 7-day grace]
  Unused --> Collected[Collected: candidate, then bucket copy]
```

</details>

<ManagedSshGenerationLifecycleDiagram />

Each build of the selected families is a **generation**. A generation goes through these states:

- **Pending.** Built, published and imported, listed in `pending.json`, not yet selected.
- **Selected.** Listed in `managed-ssh-images.json`. New VMs clone it.
- **Superseded.** A newer generation is selected. This one stays in `previous.json` as the rollback target, and Project catalogs keep its entries as Retained for the retention time, 30 days by default.
- **Unused.** No record, catalog entry, mirror, snapshot content or hold names it any longer. The manager records the time in the `security.kube-dc.com/vm-ssh-candidate-unused-since` annotation and starts a grace period of 7 days by default.
- **Collected.** After the grace period, the manager deletes the candidate. A later run of the site job removes the generation's directory from the bucket. Collection runs in `report` mode by default, which logs these decisions and deletes nothing. [Collecting old generations](managed-ssh-image-storage.md#collecting-old-generations)

## Roll back to the previous images

To return every family to the previous record, run the rollback job:

```sh
kubectl -n kube-dc create job --from=cronjob/vm-ssh-site-images-rollback rollback-now
```

The job swaps `managed-ssh-images.json` and `previous.json`. It also sets the hold annotation `security.kube-dc.com/vm-ssh-site-hold` on the ConfigMap to the current qga-bake image. While the hold is set, the daily job builds nothing with that image, and the collectors delete nothing. A new qga-bake image or the removal of the annotation resumes builds. The manager updates the Project catalogs, and VMs already created are not affected.

## Images selected in Fleet instead of built

An installation can select a reviewed release in Fleet instead of building its own images, with `kube-dc bootstrap managed-ssh-images`. Flux then applies the candidates and the selection ConfigMap, and the site job does not run. From the selection onward, the path is the same: the manager mirrors the images into Projects, and VMs clone them. Candidates that Flux applies carry Flux labels, and the collector never deletes them.

## Follow an image through the stages

| Stage | What to check | Command |
| --- | --- | --- |
| Build | The last run and its log | `kubectl -n kube-dc get jobs \| grep vm-ssh-site-images` and `kubectl -n kube-dc logs job/JOB_NAME` |
| Store | The disk of each selected image | `kubectl -n vm-ssh-image-candidates get configmap vm-ssh-managed-images -o jsonpath='{.data.managed-ssh-images\.json}' \| jq -r '.images[] \| "\(.family) \(.source.http.url)"'` |
| Import | Candidates, their claims and snapshots | `kubectl -n vm-ssh-image-candidates get datavolumes,pvc,volumesnapshots` |
| Select | The selected build | `kubectl -n vm-ssh-image-candidates get configmap vm-ssh-managed-images -o jsonpath='{.metadata.annotations}'` |
| Mirror | A Project's catalog and its mirrors | `kubectl -n PROJECT_NAMESPACE get vmsshprojectimagecatalog vm-ssh-images -o yaml` and `kubectl -n PROJECT_NAMESPACE get volumesnapshots` |
| Clone | A VM's root disk and its source | `kubectl -n PROJECT_NAMESPACE get pvc -o custom-columns=NAME:.metadata.name,SOURCE:.spec.dataSource.name` |
| Collect | What the manager keeps and why | `kubectl -n kube-dc logs deploy/kube-dc-manager \| grep -i candidate` |
