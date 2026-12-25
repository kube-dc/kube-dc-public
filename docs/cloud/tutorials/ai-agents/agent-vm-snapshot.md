---
title: Snapshot and restore a VM from chat
description: Ask an AI agent connected to Kube-DC for a clean snapshot of a VM before an update, and later restore it to a new disk that it attaches to the running VM.
sidebar_position: 55
wrapperClassName: tutorial-page
---

# Snapshot and restore a VM from chat

This tutorial is for a Project member who uses an AI agent, such as Claude
Code, with the Kube-DC MCP server. After you read it, you can ask the agent
to snapshot a VM disk before an update and to get your files back from it.

The agent uses these tools:

- `vm_power` to stop and start the VM.
- `create_snapshot` to snapshot its disk.
- `restore_snapshot` to restore the snapshot to a new disk.
- `attach_disk` to attach the new disk to the VM.

On kube-dc.cloud, the clean snapshot took about 55 seconds from the message,
including the VM stop. The restore and the hot plug into the running VM took
about 25 seconds.

To connect the agent first, see
[Connect Claude Code to your Project](../get-started/connect-claude-code.md).

## Make a clean snapshot

A snapshot of a running VM is like a disk after a power cut. If you stop the
VM first, you get a clean copy. Send a message like this one:

```text
Before I update reels-snap-vm, take a clean snapshot of its disk: stop the VM, snapshot its root disk as reels-before, then start it again. Reply in one line.
```

The agent stops the VM, makes the snapshot `reels-before`, and starts the VM
again.

![The agent reports that the VM stopped, the snapshot reels-before is ready, and the VM started again](../../images/tutorials/agent-vm-snapshot-1-snapshot.jpg)

The agent can report that the VM is still starting after several checks. In
that case, check that the VM is up before you update it.

## Get your files back

Send a message like this one:

```text
The update broke my files. Restore reels-before to a new disk called reels-before-copy and attach it to reels-snap-vm, so I can copy my files back. Reply in one line.
```

The agent restores the snapshot to the disk `reels-before-copy` and attaches
it to the running VM.

![The agent reports that reels-before-copy is restored and hot-plugged into the running VM](../../images/tutorials/agent-vm-snapshot-2-restored.jpg)

Inside the VM, the restored disk appears as a new SCSI disk. Mount it, for
example with this command:

```bash
sudo mount -o ro /dev/sdb1 /mnt
```

Then copy what you need. The original disk does not change.

## Snapshot requirements

Snapshots work as follows:

- **Storage**: a snapshot needs a disk on the `rbd-vm` storage class (Ceph).
  A root disk on node-local storage cannot have snapshots.
- For a **[managed SSH root snapshot](../../managed-vm-ssh.md#snapshot-the-root-disk)**,
  attach the restored disk as a data disk to recover files. You cannot reuse
  it as a managed boot disk.
- For a **VM without managed SSH**, you can also
  [start the VM from the restored disk](../virtual-machines/vm-snapshot-restore.md#roll-back-a-vm-without-managed-ssh).

## Related tutorials

- [Snapshot and restore a VM disk](../virtual-machines/vm-snapshot-restore.md)
- [Attach a bigger disk to a VM from chat](agent-bigger-disk.md)
