---
title: Check what is left in your pool from chat
description: Ask an AI agent connected to Kube-DC how much CPU, memory, storage, and public IP capacity is used and free, and whether a new VM still fits.
sidebar_position: 28
wrapperClassName: tutorial-page
---

# Check what is left in your pool from chat

This tutorial is for a Project member who uses an AI agent, such as Claude
Code, with the Kube-DC MCP server. After you read it, you can ask the agent
how much of your pool is free, and whether a workload fits before you create
it.

The agent reads the quota and changes nothing. On kube-dc.cloud, the agent
read the quota with one tool call and answered in about 10 seconds.

## Before you start

Connect the agent to your Project. See
[Connect Claude Code to your Project](../get-started/connect-claude-code.md).
This question only reads, so the read-only address also works. See
[Give an agent read-only access](agent-read-only-mode.md).

## Ask what is used and free

Send a message like this one:

```text
How much of my pool is left? CPU, memory, storage and public IPs: used and free. Answer in five short lines.
```

The agent reads the quota of the Project and of the Organization. In this
example, the agent reports these totals for the Organization:

| Resource | Used | Free |
|---|---|---|
| CPU | 19.4 of 40 cores | 20.6 cores |
| Memory | 71.2 of 120 GiB | 48.8 GiB |
| Storage | 408 of 900 GiB | 492 GiB |
| Public IPv4 | 4 of 6 | 2 |

The agent also says whose numbers these are. The Project has no limits of its
own. It uses 1.26 CPU, 1.9 GiB of memory, 15 GiB of storage, and no public IPs.
Your numbers follow your plan.

![The agent reports CPU 19.4 of 40 cores used, memory 71.2 of 120 GiB, storage 408 of 900 GiB, and public IPv4 4 of 6](../../images/tutorials/agent-whats-left-in-pool-1-quota.jpg)

## Ask whether a workload fits

Before you create something, ask whether it fits. Send a message like this
one:

```text
Would a VM with 4 CPUs and 8 GB of memory still fit? One line. Do not create it.
```

In this example, the agent answers that the VM fits. 4 CPUs and 8 GB are
within the 20.6 free cores and 48.8 free GiB. They are also under the per-VM
limit of 16 CPUs and 56 GiB. The agent adds that the VM disk counts against
the 492 GiB of free storage.

![The agent answers that a VM with 4 CPUs and 8 GB fits within the free capacity and the per-VM limit, and that its disk counts against storage](../../images/tutorials/agent-whats-left-in-pool-2-fits.jpg)

Reading the quota creates no resource and uses nothing from your plan.

## Common problems

The following problems can occur:

- **The numbers are for the whole Organization.** The pool belongs to the
  Organization, and its Projects share it. Ask about one Project to see what
  that Project uses.
- **The agent asks you to sign in.** The MCP server needs authentication
  first. Type `/mcp`, select the server, and select **Authenticate**.
- **The workload fits, but the VM does not start.** Free quota is not the
  only check. One VM or container cannot be larger than the plan's limit for
  a single workload. Its disk also counts against storage. Ask the agent to
  check those limits too, as the example message does.

## Related tutorials

- [What fits in a Dev Pool](../capacity-and-cost/what-fits-in-dev-pool.md)
- [How quotas work](../capacity-and-cost/how-quotas-work.md)
- [Create a VM with a floating IP from chat](agent-vm-floating-ip.md)
