---
title: Scale up for a launch and back from chat
description: Ask an AI agent connected to Kube-DC to check that your pool has room, scale a Deployment up for a launch, and scale it back afterward.
sidebar_position: 142
wrapperClassName: tutorial-page
---

# Scale up for a launch and back from chat

This tutorial is for a Project member who uses an AI agent, such as Claude
Code, with the Kube-DC MCP server. After you read it, you can scale a
Deployment up for a launch and back down with two prompts.

Before the launch, ask the agent to check that the pool has room and to scale
up. After the launch, ask it to scale back. On kube-dc.cloud, `reels-shop` went
from 1 to 4 replicas, all ready in under a minute.

## Scale up

Send a message like this one:

```text
Use only your Kube-DC tools, no kubectl or other shell commands. We launch in an hour. Check my pool has room, then scale the deployment reels-shop from 1 to 4 replicas and wait until all 4 are ready. Reply in two short lines: the room left and the replica count.
```

In this example, the 3 added pods use about 0.3 CPU and 0.4 GiB. The pool
still has 19.13 of 40 CPU and 45 of 120 GiB free.

![The agent reports 19.13 of 40 CPU and 45 of 120 GiB left, about 0.3 CPU and 0.4 GiB for the 3 added pods, and 4/4 ready](../../images/tutorials/agent-scale-for-launch-1-scaled-up.jpg)

## Scale back

Send a message like this one:

```text
The launch is over. Scale reels-shop back to 1 replica, wait, and reply in one line.
```

The Deployment returns to 1 ready replica. The extra pods shut down after their
grace period of 30 seconds.

![The agent reports 1 ready replica, with the extra pods shutting down](../../images/tutorials/agent-scale-for-launch-2-scaled-down.jpg)

## Check the result

On kube-dc.cloud, the replicas changed as follows:

| Stage | Replicas | Time |
|---|---|---|
| Before | 1 | None |
| Launch | 4/4 ready | About 45 s |
| After | 1 ready | About 30 s, plus 30 s of grace for the old pods |

## Scaling tips

Use these tips:

- **Ask for the room first**: a scale-up that does not fit your quota leaves
  pods Pending.
- **Know what you pay**: on pay as you go, the extra replicas cost only while
  they run. On a Fixed Price pool, they use spare room.
- **Automate a regular peak**: a HorizontalPodAutoscaler or a scheduled scale
  does this without a prompt. See
  [Scale down at night](../capacity-and-cost/scale-down-at-night.md).

## Related tutorials

- [Ask your agent what uses your pool](agent-what-uses-my-pool.md)
- [Check what is left in your pool from chat](agent-whats-left-in-pool.md)
- [Autoscale an app](../apps/autoscale-app.md)
