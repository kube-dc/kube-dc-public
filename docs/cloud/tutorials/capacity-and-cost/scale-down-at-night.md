---
title: Scale down at night
description: On Kube-DC pay as you go, a staging environment of 4 vCPU and 8 GiB costs about €71 a month always on and about €26 when it runs 12 hours on working days. Two CronJobs scale it down and up.
sidebar_position: 129
wrapperClassName: tutorial-page
---

# Scale down at night

This tutorial is for a Project member who pays for staging that sits idle at
night. After you read it, you can scale Deployments to zero at night and back
in the morning with two CronJobs.

On pay as you go, compute is priced per hour: €0.020 per vCPU-hour and
€0.0022 per GiB-hour. A staging environment of 4 vCPU and 8 GiB costs
€0.0976 an hour. Prices as of November 2026, excluding VAT.

## Savings

The table compares a month always on with a month of working hours only:

| Schedule | Hours | Cost per month |
|---|---|---|
| Always on | 730 | €71.25 |
| Working hours only (12 h × 22 days) | 264 | €25.77 |

Working hours only save €45.48 a month, or 64%.

![Always on costs €71.25, working hours only cost €25.77, and the saving is €45.48](../../images/tutorials/scale-down-at-night-1-savings.jpg)

Only compute stops. Volumes, backups, and object storage keep their charges.
For example, a 20 GiB Ceph volume costs €1.80 for 730 hours. Managed
databases have their own plans. Keep them running, or size them down.

On a Fixed Price pool, the invoice does not change. The freed CPU and memory
are available to your other Projects at night.

## Scale down on a schedule

A CronJob in the Project runs `kubectl scale` with a ServiceAccount that can
scale Deployments.

1. Create a CronJob that scales all Deployments to zero at 20:00 on working
   days:

   ```yaml
   apiVersion: batch/v1
   kind: CronJob
   metadata: {name: staging-sleep}
   spec:
     schedule: "0 20 * * 1-5"          # 20:00 on working days
     timeZone: Europe/Berlin
     jobTemplate:
       spec:
         template:
           spec:
             serviceAccountName: scaler
             restartPolicy: Never
             containers:
             - name: scale
               image: bitnami/kubectl:1.33
               command: ["kubectl", "scale", "deploy", "--all", "--replicas=0"]
   ```

2. Create a second CronJob with the schedule `0 8 * * 1-5` and
   `--replicas=1`, or your usual replica count.
3. Give the ServiceAccount `scaler` a Role that can `get`, `list`, and
   `patch` `deployments/scale`.

![The schedule sets replicas to 0 at 20:00 and to 1 at 08:00](../../images/tutorials/scale-down-at-night-2-cronjob.jpg)

To stop virtual machines overnight, see
[Stop a VM overnight from chat to free your pool](../ai-agents/agent-stop-vm-overnight.md).

## Related tutorials

- [Schedule a nightly job from chat](../ai-agents/agent-nightly-job.md)
- [Schedule a cron job in the console](../apps/schedule-cron-job.md)
- [Jobs and CronJobs compared](../kubernetes-tips/jobs-vs-cronjobs.md)
- [Billing and usage](../../billing-usage.md)
