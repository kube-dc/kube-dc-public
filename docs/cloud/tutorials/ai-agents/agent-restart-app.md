---
title: Restart a stuck app from chat
description: Ask an AI agent connected to Kube-DC to restart an app and watch the rollout. The platform asks you to type the app name before the restart.
sidebar_position: 76
wrapperClassName: tutorial-page
---

# Restart a stuck app from chat

This tutorial is for a Project member who uses an AI agent, such as Claude
Code, with the Kube-DC MCP server. After you read it, you can ask the agent to
restart an app and follow the rollout until every pod is new and ready.

The agent calls the `restart` tool. The tool replaces every pod of the app one
by one with the same image and settings, as `kubectl rollout restart` does.
Before anything changes, the platform asks you to type the app name. On
kube-dc.cloud, both new pods of `reels-api` were ready about 35 seconds after
the confirmation.

To connect the agent first, see
[Connect Claude Code to your Project](../get-started/connect-claude-code.md).

## Ask the agent

Send a message like this one:

```text
reels-api is stuck and not answering. Restart it, watch the rollout until every pod is new and ready, and reply in two short lines.
```

## Confirm the restart

A restart replaces running pods, so the `restart` tool asks you, not the
agent. The prompt reads "Restart every pod of reels-api in project
`<project>`?" and asks you to type the name.

1. Type the app name, for example `reels-api`.
2. Select **Accept**.

To stop the restart, select **Decline** or press Esc. Nothing changes.

![The confirmation prompt asks to restart every pod of reels-api and to type its name](../../images/tutorials/agent-restart-app-1-confirm.jpg)

## Watch the rollout

The agent follows the new pods as they start and reports when all of them are
ready. In this example, both new pods run and are ready, no old pods are left,
and the pods have 0 restarts.

![The agent reports that both new pods of reels-api are running and ready, with no old pods left and 0 restarts](../../images/tutorials/agent-restart-app-2-restarted.jpg)

## Restart behavior

A restart works as follows:

- **Image and settings**: a restart keeps them. If a bad release makes the app
  stuck, roll it back instead. See
  [Roll back a bad deploy from chat](agent-rollback.md).
- **Health of the app**: the agent reports pods that are ready. It does not
  check that the app answers requests. To check this, ask the agent to call
  the app's address or to read its logs.

## Related tutorials

- [Roll back a bad deploy from chat](agent-rollback.md)
- [Agent limits and confirmations](agent-confirmations-limits.md)
