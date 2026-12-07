---
title: Find and fix a failing pod from chat
description: Ask an AI agent connected to Kube-DC why a pod is crash looping, then let it add the missing setting and check the new pod.
sidebar_position: 7
wrapperClassName: tutorial-page
---

# Find and fix a failing pod from chat

This tutorial is for a Project member who uses an AI agent, such as Claude
Code, with the Kube-DC MCP server. After you read it, you can ask the agent
why a pod fails and let it apply the fix.

Every step runs with the permissions of your own user. On kube-dc.cloud, the
diagnosis took 31 seconds and the fix took 50 seconds.

## Before you start

You need the following:

- An agent connected to your Project at the full Project address, not the
  read-only address. The fix changes the Deployment. See
  [Connect Claude Code to your Project](../get-started/connect-claude-code.md).
- A pod that keeps failing. In this example, it belongs to the
  `reels-checkout` Deployment.

## Ask why the pod fails

Send a message like this one:

```text
Why is the reels-checkout pod failing? Answer in three short lines.
```

The agent reads the pod status and the log of the container that crashed. In
this example, the pod is in `CrashLoopBackOff`. The app container exits with
code 1 a few seconds after it starts. The startup script stops with this log
line:

```text
FATAL: DATABASE_URL is not set
```

The container spec defines no environment variables.

![The agent reports that reels-checkout is in CrashLoopBackOff because the startup script stops with FATAL: DATABASE_URL is not set](../../images/tutorials/agent-debug-pod-1-diagnosis.jpg)

## Ask for the fix

In your message, say what to change and what must stay the same. Send a
message like this one:

```text
Fix it: add DATABASE_URL=mysql://shop@wp-db:3306/shop to the deployment and keep the rest of its spec unchanged. Then check the pod is running. Keep it short.
```

Use your own variable name and value.

## Check the result

The agent updates the Deployment, waits for the new pod, and reads its log.
In this example, the agent reports the following:

- **Change**: `DATABASE_URL` is added to the app container. The rest of the
  spec is the same. The change creates revision 5.
- **Check**: the new pod is Running and ready with 0 restarts. The old
  crashing pods are gone.

![The agent reports DATABASE_URL added to the app container, revision 5, and the new pod Running and ready with 0 restarts](../../images/tutorials/agent-debug-pod-2-fixed.jpg)

The log line shows only that the variable is set. It does not show that the
database is reachable. To check that, send a follow-up message like this
one:

```text
check that wp-db is reachable from the pod
```

## Common problems

The following problems can occur:

- **The agent says it cannot change anything.** The agent is connected to
  the read-only address, which ends in `/read_only` and has only tools that
  read. Add the server with the full Project address.
- **The agent reports a failed tool call.** Read its summary of what changed.
  You can also check the Deployment with
  `kubectl get deploy <deployment> -o yaml`.
- **The pod still restarts after the fix.** The first cause can hide a second
  one. Ask again why the pod fails, or read
  `kubectl logs deploy/<deployment> --previous` yourself.

In these commands, `<deployment>` is the name of your Deployment.

## Related tutorials

- [Find why a pod keeps crashing](../kubernetes-tips/debug-crashing-pod.md)
- [Give an agent read-only access](agent-read-only-mode.md)
- [Check what is unhealthy from chat](agent-whats-unhealthy.md)
