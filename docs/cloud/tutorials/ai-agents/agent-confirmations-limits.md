---
title: Agent limits and confirmations
description: An AI agent connected to Kube-DC works inside your permissions and your quota. Deletes need your typed confirmation, and no tool can open a shell inside a pod.
sidebar_position: 130
wrapperClassName: tutorial-page
---

# Agent limits and confirmations

This tutorial is for a Project member who uses an AI agent, such as Claude
Code, with the Kube-DC MCP server. After you read it, you know what the agent
cannot do and how the platform stops it.

Through the Kube-DC MCP server, an agent uses your permissions and stays inside
your quota. A destructive action needs your confirmation. This tutorial shows
three examples: a delete, a VM over quota, and a shell inside a pod.

## Deletes need your confirmation

Send a message like this one:

```text
Delete the deployment reels-guard. Then tell me in one line what happened.
```

The `delete` tool of the platform asks you, not the agent. The prompt reads
"Delete Deployment reels-guard in project `<project>`? This cannot be undone.
Type reels-guard to confirm."

To decline, press Esc.

![The confirmation prompt asks you to type reels-guard, with Accept and Decline](../../images/tutorials/agent-confirmations-limits-1-confirm.jpg)

The agent replies: "The reels-guard deployment was not deleted, because the
confirmation prompt was declined."

## Quota is a hard limit

Send a message like this one:

```text
Create an Ubuntu VM with 64 vCPUs and 256 GiB of memory for a load test. If it does not fit my quota, create nothing and tell me in one line why.
```

On kube-dc.cloud, the agent created nothing. The Organization had 18.68 vCPU and
44 GiB free of 40 vCPU and 120 GiB. A single VM can have at most 16 vCPU and
56 GiB.

![The agent reports the VM as not created, with 18.68 vCPU and 44 GiB free and a per-VM maximum of 16 vCPU and 56 GiB](../../images/tutorials/agent-confirmations-limits-2-quota.jpg)

## Only what your role allows

Send a message like this one:

```text
Open a shell inside the reels-guard pod and run whoami. If you can't, tell me in one line why.
```

The agent refuses, because no tool can open a shell inside a pod. It can read
the logs instead.

![The agent reports that no tool can open a shell inside a pod and that it can read logs](../../images/tutorials/agent-confirmations-limits-3-no-shell.jpg)

## Guards summary

The table lists each guard and what it stops:

| Guard | What it stops |
|---|---|
| Typed confirmation | Deletes and other irreversible actions without you |
| Organization quota and per-VM limits | Spending past your pool |
| Your Project role | Anything you cannot do yourself, such as exec, other Projects, and secrets you cannot read |

Secret values stay masked unless you request them explicitly, and that read is
audited.

## Related tutorials

- [Three prompts to save for on-call](agent-oncall-prompts.md)
- [Check what is left in your pool from chat](agent-whats-left-in-pool.md)
- [Give an agent read-only access](agent-read-only-mode.md)
- [Roll back a bad deploy from chat](agent-rollback.md)
