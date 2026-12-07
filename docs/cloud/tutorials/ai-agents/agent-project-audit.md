---
title: Audit a Project with your agent
description: A read-only audit prompt for an AI agent connected to Kube-DC finds public IPs in use, workloads that keep restarting, and disks that nothing uses.
sidebar_position: 151
wrapperClassName: tutorial-page
---

# Audit a Project with your agent

This tutorial is for a Project member who uses an AI agent, such as Claude
Code, with the Kube-DC MCP server. After you read it, you can run a monthly
audit of your Project with one prompt.

The audit checks three things that cost money or hide trouble: public IPs,
workloads that keep restarting, and disks that nothing uses. It is read-only,
with one line per finding and a suggested fix. On kube-dc.cloud, the audit took
about 20 seconds.

## Run the audit

Send a message like this one:

```text
Use only your Kube-DC tools, no kubectl or other shell commands, and change nothing. Audit my project: how many public IPs it uses, and, among resources named reels-*, anything restarting and any disk no pod uses. One line per finding with a suggested fix, at most four lines.
```

To audit the whole Project, remove the "named reels-*" scope.

![The findings show 0 public IPs in use, reels-flaky crashing repeatedly, and reels-old-disk unused](../../images/tutorials/agent-project-audit-1-findings.jpg)

## Check the findings

In this example, the agent reports the following:

| Check | Found | Suggested fix |
|---|---|---|
| Public IPs | 0 in use | None |
| Restarts | reels-flaky: 4 restarts, exit code 1 after about 20 s | Read the previous log, fix it, or scale it to 0 |
| Unused disks | reels-old-disk, 5 GB | Create a snapshot, then delete it |

## Audit tips

Use these tips:

- **Read first**: act on the findings in a separate prompt. Deletes ask you to
  confirm.
- **Make it monthly**: leftover disks are the most common silent cost.

## Related tutorials

- [Ask your agent what uses your pool](agent-what-uses-my-pool.md)
- [Clean up unused resources safely with your agent](agent-clean-up-unused.md)
- [Find why a pod keeps crashing](../kubernetes-tips/debug-crashing-pod.md)
