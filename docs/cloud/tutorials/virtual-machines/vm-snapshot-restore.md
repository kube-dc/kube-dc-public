---
title: Snapshot and restore a VM disk
description: Create a snapshot of a VM disk in the Kube-DC console and restore it to a separate disk that you can attach to a VM.
sidebar_position: 53
wrapperClassName: tutorial-page
---

# Snapshot and restore a VM disk

This tutorial is for a Project member who wants a point-in-time copy of a VM
disk. After you read it, you can create a snapshot of a disk and restore it to
a separate disk.

The restored disk has the same size and storage class as the source. You can
attach it to a VM to recover files. A [managed SSH root snapshot](../../managed-vm-ssh.md#snapshot-the-root-disk)
supports data recovery only. You cannot reuse it as a managed boot disk.

On kube-dc.cloud, the snapshot of a 10 GiB
Ubuntu root disk was ready in about 15 seconds. The restored disk was bound
about 10 seconds after the click on restore.

## Before you start

The disk must use a storage class that supports snapshots, such as `rbd-vm`. A
VM root disk on node-local storage (`local-path`) has no snapshot action. If you
want snapshots, select `rbd-vm` when you create the VM.

## Create the snapshot

1. In the console, open **Block storage** > **Volumes**.
2. Find the disk of the VM. The boot disk is usually named `<vm>-root`, where `<vm>` is the name of the VM. With [managed SSH](../../managed-vm-ssh.md), it is named `kdc-vm-ssh-root-<VM UID>`. If you replaced the boot disk before, or are not sure, open the VM and see which disk it uses in **Disks**.
3. Open **Actions** for the disk and select **Create snapshot**.
4. Enter a name for the snapshot.
5. Optional: select a snapshot class. To use the default class, leave the field blank.

   ![The Create VolumeSnapshot form with the name, the source volume, and the snapshot class](../../images/tutorials/vm-snapshot-restore-1-create.jpg)

6. Save the snapshot. It shows as `Ready` in **Volume Snapshots**.

   ![Volume Snapshots shows reels-snap-2 as Ready, with 10 GiB and the class rbd-vm](../../images/tutorials/vm-snapshot-restore-2-ready.jpg)

A snapshot of the disk of a running VM is like the disk after a power cut. For
a clean copy, stop the VM first.

## Restore to a separate volume

1. Open **Volume Snapshots**.
2. Open **Actions** for the snapshot and select **Restore to new volume**. The form fills in the YAML with the name `<snapshot>-restored` and the same size and class.
3. Optional: change the name.
4. Click **Restore volume**.

   ![The Restore snapshot form with a PersistentVolumeClaim that uses the snapshot as its source](../../images/tutorials/vm-snapshot-restore-3-restore.jpg)

In **Volumes**, the restored disk shows as `Bound`.

![Volumes shows reels-snap-2-restored with 10 GiB as Bound](../../images/tutorials/vm-snapshot-restore-4-restored.jpg)

## Use the restored disk

First open the VM and check **Access**. If it shows **Managed SSH enabled**, you
can get files back but you cannot replace the boot disk.

### Get files back

This works for every VM.

1. Open the VM, then **Disks** > **Add disk** > **Attach an existing disk**.
2. In a Linux guest, run `lsblk` before and after you attach the disk. The new
   line is the restored disk. In Windows, use **Disk Management**.
3. In Linux, mount it by its device name and read-only, for example
   `sudo mount -o ro /dev/sdb1 /mnt`. Do not mount by UUID or label: the
   restored disk has the same ones as the original. For an XFS disk, use
   `-o ro,nouuid`.
4. Copy what you need, unmount the disk and detach it.

### Roll back a VM without managed SSH

You can start this kind of VM from a restored copy of its **boot disk**.
Everything written to the boot disk after the snapshot is missing on the copy.
Other disks of the VM keep their current data.

You need `kubectl` access to the Project and permission to edit the VM.

:::warning Windows VMs
A Windows VM can keep TPM and EFI data outside its boot disk. That data is not
rolled back, so Windows might not start from the restored disk. If the disk uses
BitLocker, have the recovery key ready before you start.
:::

1. Stop the VM.
2. Open the VM manifest: `kubectl -n PROJECT_NAMESPACE edit vm VM_NAME`.
3. In `spec.template.spec.volumes`, find the boot disk. Point it at the restored
   disk and keep the `name` that is already there:

   ```yaml
   - name: root-volume
     persistentVolumeClaim:
       claimName: RESTORED_DISK_NAME
   ```

   If the entry has `dataVolume`, note its `dataVolume.name` and replace that
   part with `persistentVolumeClaim`. If it already has `persistentVolumeClaim`, change
   only `claimName`.
4. If the entry had `dataVolume`, look in `spec.dataVolumeTemplates` for the item
   whose `metadata.name` is the `dataVolume.name` you noted. Remove that item. Keep the items of other
   disks. If none are left, remove `dataVolumeTemplates`.
5. Save the manifest, start the VM and check your data.

The old boot disk stays in **Volumes**, but it can still belong to the VM. If you
delete the VM, the old disk can be deleted with it. A disk you restored as
described here is separate and is not deleted with the VM. To check, look at
`metadata.ownerReferences` of the PersistentVolumeClaim and its DataVolume.

## Related tutorials

- [Add and resize a VM disk without downtime](vm-disk-add-resize.md)
- [Snapshot and restore a VM from chat](../ai-agents/agent-vm-snapshot.md)
- [Backups and snapshots](../../backups-snapshots.md)
