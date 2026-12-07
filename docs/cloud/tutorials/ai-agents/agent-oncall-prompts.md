---
title: Three prompts to save for on-call
description: Three read-only prompts for an AI agent connected to Kube-DC find what is unhealthy, what changed in the last hour, and how much room is left in your pool.
sidebar_position: 124
wrapperClassName: tutorial-page
---

# Three prompts to save for on-call

This tutorial is for an on-call engineer who uses an AI agent, such as Claude
Code, with the Kube-DC MCP server. After you read it, you can find the state of
your workloads in about a minute when you are paged.

The three prompts ask what is unhealthy, what changed in the last hour, and how
much room is left. All three are read-only. On kube-dc.cloud, the three answers
together arrived in about a minute.

## Before you start

You need the following:

- Claude Code connected to your Project through the Kube-DC MCP server. See
  [Connect Claude Code to your Project](../get-started/connect-claude-code.md).
- A Project role that can read workloads. These prompts change nothing.

## Ask about health

Send a message like this one:

```text
Use only your Kube-DC tools, no kubectl or other shell commands, and change nothing. My team owns the workloads named reels-api and reels-worker; ignore everything else. Is anything of ours unhealthy right now? Answer in at most three short lines, one per problem, or "all healthy".
```

In this example, the agent finds that `reels-worker` cannot pull its image,
because the tag `v2-typo` does not exist. `reels-api` is healthy.

![The agent reports reels-worker as down with ImagePullBackOff because the image tag does not exist, and reels-api as healthy](../../images/tutorials/agent-oncall-prompts-1-health.jpg)

## Ask what changed

Send a message like this one:

```text
For those two, what changed in the last hour (new releases, restarts, warnings)? At most three short lines.
```

In this example, both workloads were deployed at 14:13. The worker has failed
to pull its image since about 14:15.

![The agent reports both workloads first deployed at 14:13 and reels-worker failing to pull since about 14:15](../../images/tutorials/agent-oncall-prompts-2-changes.jpg)

## Ask how much room is left

Send a message like this one:

```text
How much room is left in my pool for CPU, memory and storage? One line.
```

![The agent reports 30.26 of 64 CPU, 44.27 of 120 GiB memory, and 433.93 of 900 GiB storage left in the Organization pool](../../images/tutorials/agent-oncall-prompts-3-room.jpg)

## Check the result

On kube-dc.cloud, the prompts gave these answers:

| Prompt | Answer | Time |
|---|---|---|
| Health | Worker: ImagePullBackOff, tag `v2-typo` not found. API: 1/1 ready. | About 13 s |
| Changes | Both deployed at 14:13, revision 1. Worker failing since 14:15 (4 pull attempts). | About 11 s |
| Room | 30.26/64 CPU, 44.27/120 GiB memory, and 433.93/900 GiB storage free | About 4 s |

## Prompt tips

Use these tips:

- **Name what you own**: in a shared Project, list your workloads so the answer
  is about them.
- **Say "change nothing"**: the agent then only reads. Make a fix in a
  separate, deliberate prompt. See
  [Roll back a deploy in one click](../apps/rollback-one-click.md).
- **Keep answers short**: "one line per problem" makes the answers readable on
  a phone.

## Related tutorials

- [Find and fix a failing pod from chat](agent-debug-pod.md)
- [Find why an app is slow from its logs](agent-why-is-checkout-slow.md)
- [Check what is left in your pool from chat](agent-whats-left-in-pool.md)
- [Ten agent prompts worth saving](ten-agent-prompts.md)
