---
title: What fits in a Scale Pool
description: A Kube-DC Scale Pool costs €99 a month for 16 vCPU, 56 GB of memory, and 320 GB of NVMe storage. This page shows one example split for a whole platform.
sidebar_position: 81
wrapperClassName: tutorial-page
---

# What fits in a Scale Pool

This page is for anyone who plans a platform of several services on
kube-dc.cloud. After you read it, you can check whether your own platform
fits in a Scale Pool.

A Scale Pool costs €99 a month for 16 vCPU, 56 GB of memory, and 320 GB of
NVMe storage. The example on this page fits ten microservices, a cache, two
PostgreSQL databases with 8 GB of memory each, monitoring, and a staging
environment. It leaves 2 vCPU and 10 GB of memory free. Prices as of
November 2026, excluding VAT.

## Check whether your platform fits

1. Start from the pool: 16 vCPU, 56 GB of memory, and 320 GB of NVMe
   storage.

   ![The Scale Pool at €99 a month holds 16 vCPU, 56 GB of memory, and 320 GB of NVMe disk](../../images/tutorials/scale-pool-whole-platform-1-pool.jpg)

2. List the services that run all the time, with their CPU and memory
   limits. In the example, ten microservices at 0.5 CPU and 1 GB each and a
   cache come to 5.5 vCPU and 12 GB.

   ![Ten microservices and a cache use 5.5 of 16 vCPU and 12 of 56 GB](../../images/tutorials/scale-pool-whole-platform-2-services.jpg)

3. Add the stateful parts with their disks. In the example, two PostgreSQL
   databases and monitoring bring the sums to 11 vCPU and 34 GB.

   ![With two PostgreSQL databases and monitoring, the pool uses 11 of 16 vCPU and 34 of 56 GB](../../images/tutorials/scale-pool-whole-platform-3-databases.jpg)

4. Add staging.
5. Compare each sum with the pool.
6. Keep some memory free for deploys. A rolling update runs the old and the
   new container side by side for a moment.

   ![With a staging environment, the pool uses 14 of 16 vCPU and 46 of 56 GB, with 2 CPU and 10 GB free](../../images/tutorials/scale-pool-whole-platform-4-platform.jpg)

## Example split

The sizes in this example are limits for one platform of this shape. Your
sizes differ. The table shows the split:

| Workload | Count | CPU | Memory | Disk |
|---|---|---|---|---|
| Microservice (0.5 CPU, 1 GB) | 10 | 5 | 10 GB | None |
| Cache | 1 | 0.5 | 2 GB | None |
| PostgreSQL (2 CPU, 8 GB, 60 GB disk) | 2 | 4 | 16 GB | 120 GB |
| Monitoring (metrics, logs, dashboards) | 1 | 1.5 | 6 GB | 40 GB |
| Staging environment | 1 | 3 | 12 GB | 60 GB |
| **Used** | All | **14 of 16** | **46 of 56 GB** | **220 of 320 GB** |
| **Free** | None | 2 | 10 GB | 100 GB |

A managed PostgreSQL uses CPU, memory, and disk from the pool like any other
workload. The comparison table on the site states: "Databases: Consume pool
capacity (no extra fee)".

Object storage of 500 GB, three public IPv4 addresses, and traffic come with
the pool. They do not count in the sums.

![500 GB of object storage, 3 public IPv4 addresses, and traffic are included in the pool](../../images/tutorials/scale-pool-whole-platform-5-also-in-the-pool.jpg)

The example comes from the pricing section and the "Microservices Stack"
example on [kube-dc.cloud](https://kube-dc.cloud).

## What the Scale Pool includes

The Scale Pool includes these resources:

| Plan | What it includes |
|---|---|
| Scale Pool, €99 a month | 16 vCPU, 56 GB memory, 320 GB NVMe, 500 GB object storage, 3 IPv4, no traffic charges |

## When the platform does not fit

These are the common causes and what to do:

- **A deploy fails although the platform fits**: a rolling update needs room
  for one extra container of each service that it replaces. Leave CPU and
  memory free, as the example does.
- **Staging grows until it crowds production**: everything in the pool
  shares the same 16 vCPU and 56 GB. Set CPU and memory limits on every
  staging workload.
- **Disk runs out before CPU**: storage counts separately. The 320 GB of
  NVMe storage is for all volumes together. Logs and metrics are the usual
  cause, so set a retention time.
- **The pool is full**: add a Turbo add-on for more CPU, memory, and disk.
  Turbo x1 costs €9 a month, and Turbo x2 costs €16 a month.

## Related tutorials

- [What fits in a Pro Pool](pro-pool-small-saas.md)
- [Turbo add-on or a bigger pool](turbo-or-bigger-pool.md)
- [How quotas work](how-quotas-work.md)
- [Billing and usage](../../billing-usage.md)
