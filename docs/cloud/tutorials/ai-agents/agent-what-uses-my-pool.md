---
title: Ask your agent what uses your pool
description: Ask an AI agent connected to Kube-DC to compare what your workloads reserve with what they use. The answer shows which workload to shrink and how much that frees.
sidebar_position: 139
wrapperClassName: tutorial-page
---

# Ask your agent what uses your pool

This tutorial is for a Project member who uses an AI agent, such as Claude
Code, with the Kube-DC MCP server. After you read it, you can find which
workloads reserve more of your pool than they use.

Your pool is filled by what workloads reserve (their requests), not by what
they use. The useful question is the gap between the two. On kube-dc.cloud, the
agent compared the reservations and usage of three workloads in about 25
seconds, without changing anything.

## Ask the agent

Send a message like this one:

```text
Use only your Kube-DC tools, no kubectl or other shell commands, and change nothing. My team owns reels-web, reels-worker and reels-cache; ignore everything else. Explain what of ours takes room in my pool: what each one reserves against what it actually uses, which one I could shrink, and by how much. At most five short lines.
```

![The answer shows that the worker reserves 2 CPU and 4 GiB and uses almost nothing, and suggests about 250m and 512 Mi to free about 1.75 CPU and 3.5 GiB](../../images/tutorials/agent-what-uses-my-pool-1-answer.jpg)

## Check the result

In this example, the agent reports the following:

| Workload | Reserves | Uses at that moment |
|---|---|---|
| reels-worker | 2 CPU, 4 GiB | 0 CPU, about 10 MiB |
| reels-cache | 0.25 CPU, 512 MiB | 0 CPU, about 10 MiB |
| reels-web (2 replicas) | 0.2 CPU, 256 MiB | About 0 CPU, about 22 MiB |

The agent finds that reels-cache and reels-web are already small. It suggests
that you shrink reels-worker to about 250m and 512 Mi, with limits to match.
This frees about 1.75 CPU and 3.5 GiB. The agent also warns you to check the
usage while a job runs.

## Prompt tips

Use these tips:

- **Ask for reservations against usage**: quotas count requests. Real usage
  tells you what is safe to cut.
- **Check more than one moment**: check during peak load, or while a job runs,
  before you shrink a workload.
- **Say "change nothing"**: make the change in a separate, deliberate prompt.

## Related tutorials

- [Check what is left in your pool from chat](agent-whats-left-in-pool.md)
- [Scale down at night](../capacity-and-cost/scale-down-at-night.md)
- [Right-size a workload](../capacity-and-cost/right-size-a-workload.md)
