---
title: Schedule a cron job in the console
description: Create a CronJob from the template in the Kube-DC console, add an image and a command, and test it with Run now.
sidebar_position: 77
wrapperClassName: tutorial-page
---

# Schedule a cron job in the console

This tutorial is for a Project member who wants to run a command on a
schedule. After you read it, you can create a CronJob in the console and test
it without waiting for the schedule.

The **Create CronJob** form gives you a YAML template with a schedule. You add
an image and the command to run. **Run now** starts one run outside the
schedule. On kube-dc.cloud, that run was completed about twenty seconds after
the click, and its log showed the output of the command.

## Before you start

You need the following:

- A Project.
- An image that has your command. This example uses `busybox:1.36` and
  `echo`.

## Create the cron job

1. In the console, open your Project and go to **Jobs**.
2. Click **Create CronJob**.
3. Enter a name for the cron job, for example `reels-report`.

   ![The Create CronJob dialog with the name reels-report](../../images/tutorials/schedule-cron-job-1-name.jpg)

4. Click **Edit full YAML**. The template has the schedule `0 2 * * *`, every
   night at 02:00. Change it if you need another time.

   ![The YAML template with the schedule 0 2 * * * and concurrencyPolicy Forbid](../../images/tutorials/schedule-cron-job-2-template.jpg)

5. Scroll to the container, set `image`, and add a `command` line:

   ```yaml
   containers:
     - name: app
       image: busybox:1.36
       command: ["echo", "report sent"]
   ```

   ![The container with the image busybox:1.36 and the command echo report sent](../../images/tutorials/schedule-cron-job-3-command.jpg)

6. Click **Validate with Kubernetes**. The check changes nothing and reports
   "Validation passed. No resource was changed."

   ![The message Validation passed. No resource was changed.](../../images/tutorials/schedule-cron-job-4-validate.jpg)

7. Click **Create CronJob**. The cron job shows under **Scheduled** with the
   status Scheduled.

   ![The Scheduled list shows reels-report with the schedule 0 2 * * * and the status Scheduled](../../images/tutorials/schedule-cron-job-5-scheduled.jpg)

## Test the cron job

1. Open the **Actions** menu of the row and click **Run now**.

   ![The Actions menu of the cron job with View YAML, Edit YAML, Run now, Suspend, and Delete](../../images/tutorials/schedule-cron-job-6-run-now.jpg)

2. Confirm the run. The run shows under **Runs**.
3. Filter by the name of the cron job and wait for 1/1.

   ![The Runs list shows reels-report-manual-tp7ci2 with completions 1/1](../../images/tutorials/schedule-cron-job-7-run.jpg)

4. Click the run. The details show Completed, 1/1, and the pod as Succeeded.

   ![The run details show Completed, Completions 1/1, and the pod Succeeded](../../images/tutorials/schedule-cron-job-8-details.jpg)

5. Click the log button next to the pod. The log shows `report sent`.

   ![The pod log shows report sent](../../images/tutorials/schedule-cron-job-9-log.jpg)

## The complete CronJob

The created cron job has this YAML:

```yaml
apiVersion: batch/v1
kind: CronJob
metadata:
  name: reels-report
  namespace: <organization>-<project>
spec:
  schedule: 0 2 * * *
  concurrencyPolicy: Forbid
  jobTemplate:
    spec:
      backoffLimit: 0
      ttlSecondsAfterFinished: 86400
      template:
        spec:
          containers:
            - name: app
              image: busybox:1.36
              command: ["echo", "report sent"]
              resources:
                requests:
                  cpu: 100m
                  memory: 128Mi
                limits:
                  cpu: 500m
                  memory: 256Mi
          restartPolicy: Never
```

The namespace `<organization>-<project>` is the Kubernetes name of your
Project.

This table explains the defaults of the template:

| Field | Value | Meaning |
|---|---|---|
| `schedule` | `0 2 * * *` | Every night at 02:00 |
| `concurrencyPolicy` | `Forbid` | A run is skipped while the previous run is still in progress |
| `backoffLimit` | `0` | A failed run is not retried |
| `ttlSecondsAfterFinished` | `86400` | A finished run is removed after one day |

## Resource use

A cron job uses nothing while it waits. Each run is a pod. With this template,
a run requests 0.1 CPU and 128 MiB of memory from your pool while it runs.
After the run finishes, it uses nothing. Runs use the quota of the Project and
are billed like other pods.

## Troubleshooting

Use these checks when the cron job does not work:

- **"Specify a schedule, and a name and image for every container of the job
  template."**: the `image` of the template is empty until you fill it in.
- **The job runs at the wrong hour**: the schedule has no time zone of its own,
  so the time zone of the cluster applies. Add `timeZone` under `spec`, for
  example `timeZone: Europe/Berlin`.
- **The run failed and did not retry**: the template has `backoffLimit: 0`.
  Increase it if your command is safe to run again.
- **You need to pause the job**: open the **Actions** menu and click
  **Suspend**. No runs start while the job is suspended.
- **You need a database migration before each release**: put it in the
  release command of the app, not in a cron job.

## Clean up

1. Open the **Actions** menu of the cron job and click **Delete**.
2. Type its name to confirm. Kube-DC deletes its runs with it.

## Related pages

- [Schedule a nightly job from chat](../ai-agents/agent-nightly-job.md)
- [Run a background worker next to your web app](background-worker.md)
- [Jobs and CronJobs compared](../kubernetes-tips/jobs-vs-cronjobs.md)
- [App jobs and workers](../../app-jobs-and-workers.md)
