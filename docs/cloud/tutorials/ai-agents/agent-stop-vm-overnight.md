---
title: Stop a VM overnight from chat to free your pool
description: Ask an AI agent connected to Kube-DC to stop a VM for the night and start it again in the morning. The CPU and memory of the VM go back to your pool, and its disk stays.
sidebar_position: 106
wrapperClassName: tutorial-page
---

# Stop a VM overnight from chat to free your pool

This tutorial is for a Project member who uses an AI agent, such as Claude
Code, with the Kube-DC MCP server. After you read it, you can ask the agent to
stop a VM for the night and start it again in the morning.

The agent calls `vm_power` with `stop`. The VM shuts down, and its CPU and
memory go back to your pool. Its disk stays. On kube-dc.cloud, stopping a VM
with 2 vCPU and 4 GiB freed 2.01 CPU and 4.31 GiB of memory. The next morning,
the VM was running on the same private address about a minute after the
request.

## Before you start

You need the following:

- Claude Code connected to your Project as an MCP server. See
  [Connect Claude Code to your Project](../get-started/connect-claude-code.md).
- A VM that you can stop. Everything that runs inside the VM stops too.

## Stop the VM

1. In the evening, send a message like this one:

   ```text
   Use only your Kube-DC tools, no kubectl or other shell commands. It is the end of the day: stop my VM reels-night-vm, wait until it is stopped, and tell me in two lines how much CPU and memory of my project that frees. Its disk stays.
   ```

   ![Claude Code with the request to stop reels-night-vm for the night](../../images/tutorials/agent-stop-vm-overnight-1-prompt.jpg)

2. Read how much the agent freed.

   ![Claude Code reports reels-night-vm stopped with its disk kept, CPU usage from 2.77 to 0.76 and memory from 5.685Gi to 1.375Gi](../../images/tutorials/agent-stop-vm-overnight-2-freed.jpg)

## Start the VM

1. In the morning, send a message like this one:

   ```text
   Good morning. Start reels-night-vm again and tell me in one line when it is running.
   ```

2. Check the VM. It runs again on the same address.

   ![The VM page shows reels-night-vm Running with 2 vCPU, 4 GiB, and the private address 10.2.0.237](../../images/tutorials/agent-stop-vm-overnight-3-running.jpg)

## Check the result

On kube-dc.cloud, the Project usage changed as follows:

| State | CPU used by the Project | Memory used by the Project | Storage |
|---|---|---|---|
| VM running | 2.77 | 5.685 GiB | 35 GiB |
| VM stopped | 0.76 | 1.375 GiB | 35 GiB |

The freed amount is a bit more than the 2 vCPU and 4 GiB of the VM, because the
pod that runs the VM also stops. In the morning, the last check of the agent
reported the VM as still starting. A few minutes later, the platform reported
it ready.

## Plan usage

A stopped VM uses no CPU or memory from your pool. It uses only its disk, and a
floating IP if it has one. On a Fixed Price pool, the freed capacity is
available for other work. On pay as you go, CPU and memory are billed by the
hour, so the stopped hours cost only the disk.

## Troubleshooting

The common problems are these:

- **Something must keep running**: stopping a VM stops everything in it,
  including timers and background jobs. Move those to containers or jobs first.
- **The address changes**: on kube-dc.cloud, the VM came back on the same
  private address. For a fixed address from outside, use a floating IP.
- **You want it automatic**: this tutorial stops and starts the VM on request.
  Ask the agent each evening and morning, or use the **Stop** and **Start**
  buttons in the console.

## Related tutorials

- [Right-size a workload](../capacity-and-cost/right-size-a-workload.md)
- [Open the VNC console of a VM](../virtual-machines/vm-vnc-console.md)
- [Check what is left in your pool from chat](agent-whats-left-in-pool.md)
