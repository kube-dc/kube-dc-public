---
title: Find why an app is slow from its logs
description: Ask an AI agent connected to Kube-DC why an app is slow. The agent reads the logs of two apps, follows the slow call from one to the other, and names the slow step.
sidebar_position: 67
wrapperClassName: tutorial-page
---

# Find why an app is slow from its logs

This tutorial is for a Project member who uses an AI agent, such as Claude
Code, with the Kube-DC MCP server. After you read it, you can ask the agent
to find the slow step of an app from its logs, without changes to the
Project.

The agent reads the logs of the app, follows the slow call into the next
service, and reads that log too. On kube-dc.cloud, the answer came 36 seconds
after the message, and nothing changed.

## Before you start

You need the following:

- An agent connected to your Project. See
  [Connect Claude Code to your Project](../get-started/connect-claude-code.md).
- An app that writes into its log how long each step takes. The agent can
  only find what the logs say.

This example uses a demo shop with a slow step built in. The app
`reels-checkout` calls `reels-payments`, and payments waits about 3 seconds
on every charge.

## Ask why the app is slow

In your message, name the app, say what users see, and say that nothing may
change. Send a message like this one:

```text
Customers say checkout is slow. The app is reels-checkout. Read its
logs, follow the trail, and tell me why. Change nothing. Answer in
exactly three short lines and nothing else: how slow, which step,
and where to look next.
```

![The message that asks why checkout is slow, typed into Claude Code](../../images/tutorials/agent-why-is-checkout-slow-1-prompt.jpg)

The agent calls the tools of the Project three times. It then writes "Follow
the trail into payments" and calls the tools two more times.

![After three tool calls, the agent writes Follow the trail into payments and calls the tools again](../../images/tutorials/agent-why-is-checkout-slow-2-trail.jpg)

## Read the answer

In this example, the agent answers with these facts:

- **How slow**: every `POST /checkout` takes 2.6–3.2 s, about 2.9 s on
  average. All of them succeed with status 200. A cart lookup needs about
  15 ms, and email needs about 6 ms.
- **Which step**: the `fraud-check` of `reels-payments` takes about 2.6–3.0 s
  of each call. Auth takes about 4 ms. In this demo pod, the fraud check is a
  hard-coded `time.sleep(2.6 + random()*0.4)`, not a call to a real service.
- **Where to look next**: the inline Python command in the spec of the
  `reels-payments` Deployment.

![The agent says how slow checkout is, names the fraud check in payments, and points at the Deployment](../../images/tutorials/agent-why-is-checkout-slow-3-answer.jpg)

The agent went one step further than the logs. It read the Deployment and
found the `time.sleep` in the demo code. In a real app, the last line points
at a real dependency instead.

## Check the logs yourself

In the console, open the **Project console** and read the same logs:

```bash
kubectl logs deploy/reels-checkout --tail=8
kubectl logs deploy/reels-payments --tail=4
```

The logs show the same result:

```text
/checkout 200 2892ms (cart=9ms payments=2877ms email=6ms)
/checkout 200 3026ms (cart=16ms payments=3003ms email=6ms)

POST /charge 200 2830ms (auth=5ms fraud-check=2825ms)
POST /charge 200 2974ms (auth=4ms fraud-check=2970ms)
```

![The checkout log shows about 3 seconds per request, almost all in payments, and the payments log shows almost all of it in the fraud check](../../images/tutorials/agent-why-is-checkout-slow-4-logs.jpg)

## Resources used

Reading logs uses nothing from your pool. The demo shop is two small pods.
Each pod requests 50m CPU and 64 MiB of memory.

## Common problems

The following problems can occur:

- **The answer is a guess.** The logs do not say how long each step took. Log
  the duration of every outgoing call, as the demo does (`payments=2877ms`),
  and ask again.
- **The agent stops at the first app.** Say "follow the trail" in the
  message, or name the second service yourself.
- **The pod restarted and the lines you need are gone.** The logs of the
  previous container are still there. See
  [Read the log of a crashed container](../kubernetes-tips/kubectl-logs-previous.md).
- **You do not want to rely on "change nothing".** Connect the agent to the
  read-only address of the Project. It then has no tools that change
  anything. See [Give an agent read-only access](agent-read-only-mode.md).

## Related tutorials

- [Find and fix a failing pod from chat](agent-debug-pod.md)
- [Give an agent read-only access](agent-read-only-mode.md)
- [Check what is unhealthy from chat](agent-whats-unhealthy.md)
