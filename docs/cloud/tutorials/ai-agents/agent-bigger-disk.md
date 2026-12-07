---
title: Attach a bigger disk to a VM from chat
description: Ask an AI agent connected to Kube-DC for a bigger data disk on a running VM. The agent creates the disk on replicated storage and hot-plugs it without a restart.
sidebar_position: 64
wrapperClassName: tutorial-page
---

# Attach a bigger disk to a VM from chat

This tutorial is for a Project member who uses an AI agent, such as Claude
Code, with the Kube-DC MCP server. After you read it, you can ask the agent
to add a disk to a running VM without a restart.

The agent creates the disk on replicated storage, hot-plugs it into the VM,
and checks until it is attached. On kube-dc.cloud, the answer came 54 seconds
after the message.

## Before you start

You need the following:

- An agent connected to your Project. See
  [Connect Claude Code to your Project](../get-started/connect-claude-code.md).
- A running VM. In this example, the VM is `reels-vm`, Ubuntu 24.04, with one
  10 GiB data disk, `reels-notes`.
- Free storage in your pool for the new disk. This example uses 40 GiB.

## Ask for the disk

In your message, name the VM, the size, and the name of the new disk. Say that
the VM must keep running. Send a message like this one:

```text
My VM reels-vm has a 10 GB data disk, reels-notes, and I need more
room. Create a 40 GB disk named reels-media on replicated storage
and attach it to the VM while it runs. Do not restart the VM. Wait
until the disk is attached. Answer in exactly three short lines and
nothing else: the new disk, where its data is stored, and whether
the VM restarted.
```

![The message that asks for a 40 GB disk attached to the running VM, typed into Claude Code](../../images/tutorials/agent-bigger-disk-1-prompt.jpg)

The agent picks a replicated storage class, here `rbd-vm`, and creates the
disk. It requests a hot plug, then checks the VM until the disk is attached.

![The disk is created, the hot plug is requested, and the agent keeps checking](../../images/tutorials/agent-bigger-disk-2-working.jpg)

## Read the answer

In this example, the agent answers with these facts:

- **New disk**: `reels-media`, 40 GB, hot-plugged into `reels-vm` and
  attached.
- **Storage**: `rbd-vm`, a replicated Ceph storage class, the same class as
  `reels-notes`.
- **Restarted**: no. `reels-vm` stayed Running the whole time.

![The agent names the new disk and its storage class, and says that the VM did not restart](../../images/tutorials/agent-bigger-disk-3-answer.jpg)

## Check the disk in the console

1. Go to **Virtual machines**.
2. Open `reels-vm`.
3. Open the **Disks** tab. The new disk is in the list next to the old one.

![The Disks tab lists reels-media with 40 GiB next to reels-notes with 10 GiB](../../images/tutorials/agent-bigger-disk-4-disks-tab.jpg)

## Check the disk in the guest

1. Open **Console**, then **SSH terminal**.
2. List the disks and show the uptime:

   ```bash
   lsblk -dn -e7 -o NAME,SIZE
   uptime -p
   ```

In this example, the output is the following:

```text
sda   10G
sdb 36.8G
vda 18.9G
vdb    1M
up 4 hours, 41 minutes
```

The new disk is `sdb`. The uptime shows that the VM was up the whole time.

![The SSH terminal shows the new disk sdb in the lsblk output and an uptime of 4 hours, 41 minutes](../../images/tutorials/agent-bigger-disk-5-guest.jpg)

## Format and mount the disk

The new disk is empty. Use the device name that `lsblk` shows for it. To
format and mount the disk, run these commands:

```bash
sudo mkfs.ext4 /dev/sdb
sudo mkdir -p /media-data
sudo mount /dev/sdb /media-data
```

## Resources used

The new disk uses 40 GiB of storage from your pool while it exists, attached
or not. It uses no extra CPU or memory.

## Common problems

The following problems can occur:

- **The guest shows less space than you asked for.** In this example, the
  40 GiB disk appears as 36.8G in the guest. The agent created it in
  Filesystem volume mode. In this mode, the VM disk is a file on the volume,
  and the file system of the volume uses part of the space. A disk in Block
  mode shows its full size, as the 10 GiB disk does.
- **The old data is not on the new disk.** A new disk is empty. Copy the
  files inside the VM. Detach the old disk when you no longer need it.
- **The mount is gone after a reboot.** A `mount` lasts until the next boot.
  To keep it, add the disk to `/etc/fstab` by its UUID.
- **You only need the same disk to be bigger.** You can also grow a disk in
  place. See
  [Add and resize a VM disk without downtime](../virtual-machines/vm-disk-add-resize.md).
- **You did not say where to store the disk.** The default storage class can
  be node-local, and such a disk lives on one server. Say "replicated
  storage" in the message, as the example does.

## Related tutorials

- [Add and resize a VM disk without downtime](../virtual-machines/vm-disk-add-resize.md)
- [SSH into a VM from the browser](../virtual-machines/vm-ssh-from-browser.md)
- [Snapshot and restore a VM from chat](agent-vm-snapshot.md)
