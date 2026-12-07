---
title: Jobs and CronJobs compared
description: A Job runs a container once, until it finishes. A CronJob creates a new Job on a schedule.
sidebar_position: 120
wrapperClassName: tutorial-page
---

# Jobs and CronJobs compared

This tutorial is for a Project member who runs batch work. After you read it,
you can run a task once with a Job and on a schedule with a CronJob.

- **Job**: runs a container once, until it finishes. For example, a report, a
  migration, or a backup.
- **CronJob**: creates a new Job on a schedule, written like a crontab line.

## Prerequisites

You need `kubectl` for your Project. In the console, open your Project and
click **Open project console**.

## Run a Job once

Run these commands:

```bash
kubectl create job reels-report --image=busybox:1.36 -- echo 'report done'
kubectl wait job/reels-report --for=condition=complete
kubectl logs job/reels-report
```

The Job completes, and its log reads `report done`.

![The Job reels-report is created, the condition is met, and the log reads report done](../../images/tutorials/jobs-vs-cronjobs-1-job.jpg)

## Create a CronJob

This CronJob runs every minute:

```bash
kubectl create cronjob reels-tick --image=busybox:1.36 \
  --schedule='*/1 * * * *' -- date
```

## List the Jobs

After a few minutes, list the Jobs that the CronJob created:

```bash
kubectl get jobs | grep -e NAME -e report -e tick | awk '{print $1, $2}'
```

On kube-dc.cloud, two minutes later, the CronJob had created two completed
Jobs:

```text
NAME STATUS
reels-report Complete
reels-tick-29931561 Complete
reels-tick-29931562 Complete
```

![reels-report, reels-tick-29931561, and reels-tick-29931562 are Complete](../../images/tutorials/jobs-vs-cronjobs-2-jobs.jpg)

## Job and CronJob comparison

The following table compares the two objects:

| Property | Job | CronJob |
|---|---|---|
| Runs | Once, until it succeeds (with retries) | A new Job on each schedule tick |
| Good for | Migrations, one-off reports, backfills | Nightly reports, cleanups, backups |
| Keeps | Its pod and log until you delete it or its TTL ends | The last few Jobs (3 successful and 1 failed by default) |

## Plan usage

The pod of a Job uses CPU and memory from your pool only while it runs. A
finished Job uses nothing.

## Troubleshooting

These are the usual problems:

- **The CronJob never runs**: the schedule is in UTC. `kubectl get cronjob`
  shows `LAST SCHEDULE`.
- **Runs pile up**: set `concurrencyPolicy: Forbid`, so that a new run does
  not start while the previous run is still running.
- **Old Jobs clutter the list**: set `ttlSecondsAfterFinished` on the Job
  template.

## Clean up

Delete the CronJob and the Job:

```bash
kubectl delete cronjob reels-tick
kubectl delete job reels-report
```

## Related tutorials

- [Schedule a cron job in the console](../apps/schedule-cron-job.md)
- [Schedule a nightly job from chat](../ai-agents/agent-nightly-job.md)
- [Run a database migration from chat](../ai-agents/agent-database-migration.md)
