---
title: Add and resize a VM disk without downtime
description: Add a data disk to a running VM in the Kube-DC console and grow it later. The VM does not restart in either step.
sidebar_position: 50
wrapperClassName: tutorial-page
---

# Add and resize a VM disk without downtime

This tutorial is for a Project member who needs more storage in a virtual
machine. After you read it, you can add a data disk to a running VM, grow it
later, and use it in the guest.

With hot plug on, the VM does not restart. On kube-dc.cloud, the guest saw the
added disk in about half a minute, and the larger size in under a minute.

## Before you start

You need the following:

- A Project with a running VM. See [Create an Ubuntu VM in the console](ubuntu-vm-quickstart.md).
- Free storage in your plan for the disk.

## Add the disk

1. In the console, open **Virtual machines** and click your VM.
2. Open the **Disks** tab. A VM starts with one disk, its boot disk.

   ![The Disks tab of reels-vm shows one boot disk, reels-vm-root, with 20 GiB](../../images/tutorials/vm-disk-add-resize-1-disks-tab.jpg)

3. Click **Add disk** and enter these values:
   - **Disk name**: a name that you have not used before in this Project.
   - **Capacity (GiB)**: `10`.
   - **Storage class**: `rbd-vm`. A disk of this class can grow later. The default class, `local-path`, cannot grow.
   - **Access and volume mode**: `ReadWriteOnce · Block`. The guest then sees the full size. With `Filesystem`, the guest sees a little less, 9.2G for 10 GiB.
   - **Use hot plug (SCSI)**: keep it selected.

   ![The Add a disk dialog with reels-disk, 10 GiB, rbd-vm, ReadWriteOnce Block, and hot plug selected](../../images/tutorials/vm-disk-add-resize-2-add-disk.jpg)

4. Click **Add disk**. The row starts as `Pending`.
5. Open the **Console** tab and click **SSH terminal**.
6. List the disks:

   ```bash
   lsblk -dn -e7 -o NAME,SIZE
   ```

   The disk shows as `sda` with `10G`.

   ![The SSH terminal where lsblk shows the added disk sda with 10G](../../images/tutorials/vm-disk-add-resize-3-new-disk.jpg)

## Format and mount the disk

An added disk is empty. Format it and mount it once:

```bash
sudo mkfs.ext4 /dev/sda
sudo mkdir -p /data
sudo mount /dev/sda /data
```

## Grow the disk

1. Go back to the **Disks** tab.
2. In the row of the disk, click **Expand**.
3. Type the new size, for example `20`.
4. Click **Expand disk**. A volume can only grow.

   ![The Expand reels-disk dialog with a new capacity of 20 GiB](../../images/tutorials/vm-disk-add-resize-4-expand.jpg)

5. Run `lsblk` again. The disk shows `20G`, and `uptime -p` shows that the VM did not restart.

   ![The SSH terminal shows that sda grew from 10G to 20G and that the uptime is 2 hours](../../images/tutorials/vm-disk-add-resize-5-grown.jpg)

6. If the disk already has a filesystem, grow the filesystem too. This works while the disk is mounted:

   ```bash
   sudo resize2fs /dev/sda
   ```

The terminal shows both sizes and the uptime:

```console
ubuntu@reels-vm:~$ lsblk -dn -e7 -o NAME,SIZE
sda   10G
vda 18.9G
vdb    1M
ubuntu@reels-vm:~$ lsblk -dn -e7 -o NAME,SIZE
sda   20G
vda 18.9G
vdb    1M
ubuntu@reels-vm:~$ uptime -p
up 2 hours, 4 minutes
```

The **Disks** tab shows both disks:

![The Disks tab shows reels-vm-root with 20 GiB and reels-disk with 20 GiB, both Succeeded](../../images/tutorials/vm-disk-add-resize-6-disks-after.jpg)

## Resources used from your plan

The size of the disk counts against the storage of your plan: 10 GiB at first,
and 20 GiB after the expansion. Hot plug and expansion cost nothing extra.

## Troubleshooting

The following problems can occur:

- **The row stays `Pending`, or shows the old size**: the table does not refresh by itself. Open another tab of the VM and come back.
- **Expand fails**: the storage class must allow expansion. The classes `rbd-vm`, `rbd-vm-nvme`, and `ceph-block` allow it. The class `local-path` does not.
- **`/data` is empty after a restart**: a `mount` lasts until the next boot. Add the disk to `/etc/fstab` by its UUID, which `sudo blkid /dev/sda` shows.
- **Delete is unavailable**: you cannot delete a disk from a running VM. Click **Detach**, which keeps the disk and its data. Then delete the volume under **Storage** > **Volumes**.

## Related tutorials

- [Snapshot and restore a VM disk](vm-snapshot-restore.md)
- [SSH into a VM from the browser](vm-ssh-from-browser.md)
- [Attach a bigger disk to a VM from chat](../ai-agents/agent-bigger-disk.md)
- [Block storage](../../block-storage.md)
