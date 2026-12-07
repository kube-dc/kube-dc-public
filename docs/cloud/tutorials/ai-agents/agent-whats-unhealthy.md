---
title: Check what is unhealthy from chat
description: Ask an AI agent connected to Kube-DC for a short health report of the apps, databases, and VMs in your Project.
sidebar_position: 19
wrapperClassName: tutorial-page
---

# Check what is unhealthy from chat

This tutorial is for a Project member who uses an AI agent, such as Claude
Code, with the Kube-DC MCP server. After you read it, you can ask the agent
what runs in your Project and whether anything is unhealthy.

The agent reads pods, services, and databases, and changes nothing. On
kube-dc.cloud, the agent called the Kube-DC tools six times and answered in
13 seconds.

## Before you start

Connect the agent to your Project. See
[Connect Claude Code to your Project](../get-started/connect-claude-code.md).
This question only reads, so the read-only address also works. See
[Give an agent read-only access](agent-read-only-mode.md).

## Ask for a health report

Send a message like this one:

```text
What is running in my project, and is anything unhealthy? Answer in five short lines.
```

![The agent gives a five-line health report: WordPress running, wp-db Ready, reels-checkout in CrashLoopBackOff](../../images/tutorials/agent-whats-unhealthy-1-answer.jpg)

## Read the report

In this example, the agent reports the following:

- **WordPress**: the `wordpress` pod runs with 0 restarts. The pods
  `wp-db-metrics` and `cm-acme-http-solver` run too. The second one is the
  helper for the certificate challenge.
- **Database**: `wp-db` is a managed MariaDB on the development plan and
  reports Ready. Its nightly backup job finished at 02:00 on that day.
- **Unhealthy**: `reels-checkout` is in `CrashLoopBackOff` after 4 restarts.
  Its last crash logged `FATAL: DATABASE_URL is not set`.
- **Likely cause**: the Deployment does not give that container a
  `DATABASE_URL` environment variable. It also runs the plain `busybox:1.36`
  image, so its configuration may be unfinished.
- **Not running**: the Project has no VMs and no Applications. Everything runs
  as plain Deployments.

The agent then offers to read the `reels-checkout` manifest. To continue, send
a follow-up message like this one:

```text
yes, check the reels-checkout manifest
```

## Common problems

The following problems can occur:

- **The answer is long.** Ask for a fixed number of short lines, as the
  example message does.
- **The agent asks you to sign in.** The MCP server needs authentication
  first. Type `/mcp`, select the server, and select **Authenticate**.
- **You want the agent to fix what it found.** Use the full Project address,
  not the read-only one, and ask for the fix. See
  [Find and fix a failing pod from chat](agent-debug-pod.md).

## Related tutorials

- [Find and fix a failing pod from chat](agent-debug-pod.md)
- [Give an agent read-only access](agent-read-only-mode.md)
- [Three prompts to save for on-call](agent-oncall-prompts.md)
