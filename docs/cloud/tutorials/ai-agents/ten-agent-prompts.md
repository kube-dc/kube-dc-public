---
title: Ten agent prompts worth saving
description: Ten prompts for an AI agent connected to Kube-DC, for on-call, shipping, testing, scaling, and cost. Each one links to a tutorial with the full prompt and its result.
sidebar_position: 154
wrapperClassName: tutorial-page
---

# Ten agent prompts worth saving

This page is for a Project member who uses an AI agent, such as Claude Code,
with the Kube-DC MCP server. After you read it, you have ten prompts for
everyday operations and a link to the full version of each.

Each prompt was tested on kube-dc.cloud with Claude Code connected through the
Kube-DC MCP server. Each link gives the exact prompt and its result.

![The ten prompts on one screen](../../images/tutorials/ten-agent-prompts-1-all-ten.jpg)

## The prompts

The table gives a short form of each prompt:

| Number | Prompt (short form) | When | Tutorial |
|---|---|---|---|
| 1 | *"Is anything of ours unhealthy right now?"* | On call | [Three prompts to save for on-call](agent-oncall-prompts.md) |
| 2 | *"What changed in the last hour?"* | On call | [Three prompts to save for on-call](agent-oncall-prompts.md) |
| 3 | *"How much room is left in my pool?"* | Capacity | [Three prompts to save for on-call](agent-oncall-prompts.md) |
| 4 | *"Why is this pod failing?"* | Debugging | [Find and fix a failing pod from chat](agent-debug-pod.md) |
| 5 | *"Deploy this repo and give me the URL."* | Shipping | [Deploy from GitHub](../../deploy-from-github.md) |
| 6 | *"Back up the database before I change it."* | Safety | [Back up a database before a risky change](agent-backup-before-change.md) |
| 7 | *"Make a staging copy of production."* | Testing | [Make a staging copy of production from one prompt](agent-staging-copy.md) |
| 8 | *"What reserves room but sits idle?"* | Cost | [Ask your agent what uses your pool](agent-what-uses-my-pool.md) |
| 9 | *"Scale up for the launch, then back."* | Traffic | [Scale up for a launch and back from chat](agent-scale-for-launch.md) |
| 10 | *"Audit: public IPs, restarts, unused disks."* | Monthly | [Audit a Project with your agent](agent-project-audit.md) |

## Habits that make them work

Use these habits:

- Start with "Use only your Kube-DC tools", so the agent stays on your
  permissions.
- Add "change nothing" to every prompt that must be read-only.
- Name the Project and the resources, and ask for short answers.
- Expect a confirmation: deletes and other irreversible steps ask you to
  confirm. See [Agent limits and confirmations](agent-confirmations-limits.md).

## Related tutorials

- [Connect Claude Code to your Project](../get-started/connect-claude-code.md)
- [Agent limits and confirmations](agent-confirmations-limits.md)
