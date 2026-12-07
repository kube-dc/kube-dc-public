---
title: Schedule a nightly job from chat
description: Ask an AI agent connected to Kube-DC for a job that runs every night at 02:00 in your time zone, plus one test run.
sidebar_position: 61
wrapperClassName: tutorial-page
---

# Schedule a nightly job from chat

This tutorial is for a Project member who uses an AI agent, such as Claude
Code, with the Kube-DC MCP server. After you read it, you can ask the agent
for a cron job with your schedule and time zone, and test it at once.

The agent creates the cron job, starts one test run, waits for it, and reads
its output. On kube-dc.cloud, the answer came 42 seconds after the message.

## Before you start

You need the following:

- An agent connected to your Project. See
  [Connect Claude Code to your Project](../get-started/connect-claude-code.md).
- A container image that has your command. In this example, the image is
  `busybox`, and the command prints one line.
- A little free CPU and memory in your pool. Each run is a pod.

## Ask for the job

In your message, name the job, the time, the time zone, the image, and the
command. Ask for one test run, and tell the agent to wait for it before it
reads the output. Send a message like this one:

```text
Schedule a nightly job named reels-nightly-report: every night at
02:00, Berlin time, it runs the busybox image and prints one line,
"Nightly report" with the date. Then start one run now, wait about
twenty seconds for it to finish, and read its output. Answer in
exactly three short lines and nothing else: the schedule, the state
of the test run, and its output.
```

![The message that asks for a nightly job at 02:00 Berlin time and one test run, typed into Claude Code](../../images/tutorials/agent-nightly-job-1-prompt.jpg)

The agent creates the cron job, starts one run, and waits for it to finish.

![The agent made two tool calls and waits twenty seconds for the test run](../../images/tutorials/agent-nightly-job-2-working.jpg)

## Read the answer

In this example, the agent answers with these lines:

```text
Schedule: 0 2 * * * (02:00 nightly, Europe/Berlin)
Test run: succeeded
Output: Nightly report Sat Nov 28 03:48:24 UTC 2026
```

![The agent shows the schedule, the successful test run, and its output](../../images/tutorials/agent-nightly-job-3-answer.jpg)

The schedule `0 2 * * *` is a cron expression: minute 0, hour 2, every day.
The job stores the time zone. So 02:00 stays 02:00 in Berlin in summer and in
winter.

## Check the job in the console

1. Open **Jobs**. The cron job is under **Scheduled**, with its schedule.
2. Go to **Runs**.
3. Type the job name in the filter. The test run shows 1/1 and Completed.

Each nightly run appears in the same list.

![The Jobs page shows reels-nightly-report under Scheduled with the schedule 0 2 * * * and the status Scheduled](../../images/tutorials/agent-nightly-job-4-scheduled.jpg)

![Under Runs, reels-nightly-report-test shows 1/1 and Completed](../../images/tutorials/agent-nightly-job-5-runs.jpg)

## Resources used

The job uses nothing while it waits for the next run. Each run is a pod. While
it runs, it uses CPU and memory from your pool, like any other pod.

## Common problems

The following problems can occur:

- **The job runs at the wrong hour.** A schedule without a time zone uses
  UTC. Name your time zone in the message, as the example does.
- **The agent says that the run has no output.** It read the run before the
  pod finished. Ask it to wait for the run first, as the example message does.
- **A run does not start.** A run needs free CPU and memory in your pool. See
  [How quotas work](../capacity-and-cost/how-quotas-work.md).
- **You want to pause the job.** On the **Jobs** page, **Suspend** pauses the
  schedule and **Resume** turns it back on.
- **You want to remove the job.** Ask the agent to delete the cron job. It
  asks you to confirm first.

## Related tutorials

- [Schedule a cron job in the console](../apps/schedule-cron-job.md)
- [Jobs and CronJobs compared](../kubernetes-tips/jobs-vs-cronjobs.md)
- [Run a database migration from chat](agent-database-migration.md)
- [Release commands, workers, and cron jobs](../../app-jobs-and-workers.md)
