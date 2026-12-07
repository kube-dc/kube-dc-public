---
title: Deploy a cron health check with your agent
description: Ask an AI agent connected to Kube-DC to create a CronJob that checks a site every 5 minutes and fails unless the site answers with HTTP 200 in time.
sidebar_position: 145
wrapperClassName: tutorial-page
---

# Deploy a cron health check with your agent

This tutorial is for a Project member who uses an AI agent, such as Claude
Code, with the Kube-DC MCP server. After you read it, you can set up a health
check for a site with one prompt.

The agent creates a CronJob that runs every 5 minutes and requests the site.
The job fails unless it gets HTTP 200 within 5 seconds, and it prints the
status and the time. On kube-dc.cloud, the agent ran the check once at the
start, and it returned `status=200 time=2.67s`.

## Ask for the health check

Send a message like this one:

```text
Use only your Kube-DC tools, no kubectl or other shell commands. Create a health check called reels-healthcheck that runs every 5 minutes: it requests https://kube-dc.cloud and fails unless it gets HTTP 200 within 5 seconds, printing the status and the time it took. Use a small public image and tiny resources. Then run it once now and tell me in three short lines: the schedule, the result of the run, and where I see failures.
```

![The agent reports a schedule of every 5 minutes with curlimages/curl at 50m CPU and 32Mi, a first run with status=200 in 2.67 s, and failures shown as failed jobs with HEALTHCHECK FAILED in the log](../../images/tutorials/agent-cron-health-check-1-answer.jpg)

## Check the result

In this example, the agent creates the health check as follows:

| Item | Value |
|---|---|
| Schedule | `*/5 * * * *` (UTC) |
| Image and resources | `curlimages/curl:8.10.1`, 50m CPU, 32 MiB |
| First run | `status=200 time=2.67s` |
| On failure | The Job is marked failed. The log shows `HEALTHCHECK FAILED` with the status and the time. |

## Alerts for failures

A failed job does not page anyone by itself. Ask the agent to add a
notification step when the check fails, such as a webhook to Slack or your
on-call tool. You can also watch failed jobs from your monitoring.

## Clean up

Ask the agent to delete `reels-healthcheck`. To delete it with kubectl, run this
command:

```bash
kubectl delete cronjob reels-healthcheck
```

## Related tutorials

- [Schedule a nightly job from chat](agent-nightly-job.md)
- [Jobs and CronJobs compared](../kubernetes-tips/jobs-vs-cronjobs.md)
- [Schedule a cron job in the console](../apps/schedule-cron-job.md)
