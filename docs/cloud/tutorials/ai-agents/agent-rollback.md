---
title: Roll back a bad deploy from chat
description: Ask an AI agent connected to Kube-DC to find why an app is down and roll it back to the last working version. The platform asks you to type the app name before the rollback.
sidebar_position: 13
wrapperClassName: tutorial-page
---

# Roll back a bad deploy from chat

This tutorial is for a Project member who uses an AI agent, such as Claude
Code, with the Kube-DC MCP server. After you read it, you can ask the agent to
find why an app is down and return it to the last working version.

The agent reads the app's status and events, finds the cause, and calls the
`rollback` tool. Before anything changes, the platform asks you to type the
app name. On kube-dc.cloud, the app was ready again 46 seconds after the
message.

To connect the agent first, see
[Connect Claude Code to your Project](../get-started/connect-claude-code.md).

## Ask the agent

Send a message like this one:

```text
I just deployed reels-shop and now it's down. Find out why, roll it back to the last working version and confirm it's healthy. Reply in two short lines.
```

The agent finds the cause. In this example, the new version points at an
image tag that does not exist, so the pod stays in `ImagePullBackOff`.

## Confirm the rollback

A rollback changes what runs, so the `rollback` tool asks you, not the agent.
The prompt reads "Roll reels-shop back from revision 3 to revision 2" and asks
you to type the name.

1. Type the app name, for example `reels-shop`.
2. Select **Accept**.

To stop the rollback, select **Decline** or press Esc. Nothing changes.

![The confirmation prompt asks to roll reels-shop back from revision 3 to revision 2 and to type its name](../../images/tutorials/agent-rollback-1-confirm.jpg)

## Check the result

The agent waits for the rollout and reports the result. In this example, the
app runs revision 2 again, with 1 of 1 pods ready and no restarts.

![The agent reports that the image tag v2 did not exist and that reels-shop runs revision 2 with 1 of 1 pods ready](../../images/tutorials/agent-rollback-2-rolled-back.jpg)

## Rollback behavior

The `rollback` tool works as follows:

- **Deployment**: the tool returns to the previous revision, as
  `kubectl rollout undo` does.
- **Application**: the tool returns to an earlier release and pins the app to
  it. New builds deploy only after you resume.
- **Database**: a rollback does not undo database migrations.

The `rollout_status` tool shows the current revision or release.

## Related tutorials

- [Agent limits and confirmations](agent-confirmations-limits.md)
- [Restart a stuck app from chat](agent-restart-app.md)
- [Roll back a deploy in one click](../apps/rollback-one-click.md)
