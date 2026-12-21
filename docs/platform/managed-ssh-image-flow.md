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

A managed SSH VM starts from a prepared root disk: a vendor cloud image with the managed SSH guest agent of your Kube-DC release installed and tested. This page follows such a disk from the vendor download to the root disk of a VM. It explains what each stage creates, where it lives and how to check it. To set the feature up, see [Set up managed SSH](managed-vm-ssh.md). For space usage and cleanup, see [Managed SSH image storage](managed-ssh-image-storage.md).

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
2. **Build.** The `vm-ssh-site-images` CronJob in `kube-dc` runs every day at 01:30 UTC on a KVM node. It builds a family again only when that family's inputs have changed.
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

1. **Check.** It computes an input key from the vendor image checksum, the guest package checksum, the recipe and test versions, the qga-bake image digest and the publishing target. If the selected or pending entry has the same key and its disk is still in the bucket, the job reuses that entry and builds nothing.
2. **Bake.** It downloads the vendor image, from `VENDOR_MIRROR` when set, installs the guest package and seals the disk.
3. **Test.** It boots two clones of the disk under KVM. The managed login test gives a clone a larger disk and checks that the root partition and its filesystem grow. It also opens a named SSH session and writes a file in the user's home directory. Fedora and AlmaLinux run the test with SELinux enforcing. If a test fails, that disk is not published.
4. **Publish.** It uploads the qcow2 disk and its `manifest.json` to `<family>/managed-ssh/sha256/<disk sha256>/` in the bucket, then pushes the ContainerDisk copy when a registry is configured. Then it records the new entry in `pending.json` in the selection ConfigMap. That record protects the entry from collection while it is imported.
5. **Import.** It creates the candidate DataVolume, with the bucket URL and checksum as its source, and a VolumeSnapshot of the PVC. Candidate names are a hash of the inputs, so the same build always gets the same name. The job waits until the DataVolume has succeeded and the snapshot reports `readyToUse: true`.
6. **Select.** When every family is ready or has kept its previous image, the job writes the new record to `managed-ssh-images.json` and moves the old one to `previous.json`.

The job protects the current selection:

- A family that fails at any step keeps its previous image.
- The job never selects a set that drops a family the current selection offers.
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

1. The manager reads the selection and, for each eligible Project, records every selected image in the Project's `VMSSHProjectImageCatalog` named `vm-ssh-images`. A Project is eligible when its Organization is in `backend.vmSSH.pilotOrganizations` and its namespace was created for the Project. With `projectCatalog.mode: off`, the manager builds no catalogs.
2. For each image, it creates a pre-provisioned VolumeSnapshotContent, `kdc-vm-ssh-mirror-<id>`. The content is cluster-scoped, has the Retain deletion policy and uses the candidate snapshot's handle. It then binds a VolumeSnapshot, `kdc-vm-ssh-source-<id>`, to that content in the Project namespace.
3. The catalog entry becomes **Active**. When a newer generation is selected, the entry turns **Retained**: new VMs no longer get it, but VMs created from it keep working. The manager removes a Retained entry and its mirror after 30 days. An emergency block makes an entry **Blocked**. It is offered again only after it is qualified again.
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
  Selected --> Superseded[Superseded: rollback record, catalog 30 days]
  Superseded --> Unused[Unused: nothing names it, 7-day grace]
  Unused --> Collected[Collected: candidate, then bucket copy]
```

</details>

<ManagedSshGenerationLifecycleDiagram />

Each build of the selected families is a **generation**. A generation goes through these states:

- **Pending.** Built, published and imported, listed in `pending.json`, not yet selected.
- **Selected.** Listed in `managed-ssh-images.json`. New VMs clone it.
- **Superseded.** A newer generation is selected. This one stays in `previous.json` as the rollback target, and Project catalogs keep its entries as Retained for 30 days.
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
