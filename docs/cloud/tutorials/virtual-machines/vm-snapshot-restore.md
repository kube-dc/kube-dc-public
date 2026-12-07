---
title: Snapshot and restore a VM disk
description: Create a snapshot of a VM disk in the Kube-DC console and restore it to a separate disk that you can attach to a VM or boot from.
sidebar_position: 53
wrapperClassName: tutorial-page
---

# Snapshot and restore a VM disk

This tutorial is for a Project member who wants a point-in-time copy of a VM
disk. After you read it, you can create a snapshot of a disk and restore it to
a separate disk.

The restored disk has the same size and storage class as the source. You can
attach it to a VM or boot from it. On kube-dc.cloud, the snapshot of a 10 GiB
Ubuntu root disk was ready in about 15 seconds. The restored disk was bound
about 10 seconds after the click on restore.

## Before you start

The disk must use a storage class that supports snapshots, such as `rbd-vm`. A
VM root disk on node-local storage (`local-path`) has no snapshot action. If you
want snapshots, select `rbd-vm` when you create the VM.

## Create the snapshot

1. In the console, open **Block storage** > **Volumes**.
2. Find the disk of the VM. The boot disk is named `<vm>-root`, where `<vm>` is the name of the VM.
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

You can use the restored disk in two ways:

- **Get files back**: open the VM, then **Disks** > **Add disk** > **Attach an existing disk**. Mount the disk in the guest and copy what you need.
- **Roll the whole VM back**: stop the VM and boot it from the restored disk.

## Related tutorials

- [Add and resize a VM disk without downtime](vm-disk-add-resize.md)
- [Snapshot and restore a VM from chat](../ai-agents/agent-vm-snapshot.md)
- [Backups and snapshots](../../backups-snapshots.md)
