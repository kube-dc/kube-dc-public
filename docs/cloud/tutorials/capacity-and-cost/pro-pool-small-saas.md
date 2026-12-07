---
title: What fits in a Pro Pool
description: A Kube-DC Pro Pool costs €49 a month for 8 vCPU, 24 GB of memory, and 160 GB of NVMe storage. This page shows one example split for a small SaaS.
sidebar_position: 33
wrapperClassName: tutorial-page
---

# What fits in a Pro Pool

This page is for anyone who plans a small SaaS on kube-dc.cloud. After you
read it, you can check whether your own stack fits in a Pro Pool.

A Pro Pool costs €49 a month for 8 vCPU, 24 GB of memory, and 160 GB of NVMe
storage. The example on this page fits two web containers, two API
containers, a background worker, a PostgreSQL database with 8 GB of memory, a
cache, and a small staging copy. It leaves 0.5 vCPU and 3 GB of memory free.
Prices as of November 2026, excluding VAT.

## Check whether your stack fits

1. Start from the pool: 8 vCPU, 24 GB of memory, and 160 GB of NVMe storage.
2. List every workload with its CPU limit, memory limit, and disk. Count the
   staging copy as well.
3. Add up each column.
4. Compare each sum with the pool.
5. Keep some memory free for deploys. A rolling update runs the old and the
   new container side by side for a moment.

![The Pro Pool at €49 a month holds 8 vCPU, 24 GB of memory, and 160 GB of NVMe disk](../../images/tutorials/pro-pool-small-saas-1-pool.jpg)

## Example split

The sizes in this example are limits for one small SaaS. Your sizes differ.
The table shows the split:

| Workload | Count | CPU | Memory | Disk |
|---|---|---|---|---|
| Web container (0.5 CPU, 1 GB) | 2 | 1 | 2 GB | None |
| API container (1 CPU, 2 GB) | 2 | 2 | 4 GB | None |
| Background worker | 1 | 1 | 2 GB | None |
| PostgreSQL | 1 | 2 | 8 GB | 80 GB |
| Cache | 1 | 0.5 | 1 GB | None |
| Staging copy (web, API, small database) | 1 | 1 | 4 GB | 20 GB |
| **Used** | All | **7.5 of 8** | **21 of 24 GB** | **100 of 160 GB** |
| **Free** | None | 0.5 | 3 GB | 60 GB |

![The Pro Pool filled with two web containers, two API containers, a worker, PostgreSQL, a cache, and a staging copy uses 7.5 of 8 vCPU and 21 of 24 GB](../../images/tutorials/pro-pool-small-saas-2-stack.jpg)

HTTPS addresses, traffic, and 100 GB of object storage come with the pool.
They do not count in the sums.

![HTTPS addresses, 100 GB of object storage, and traffic are included in the pool](../../images/tutorials/pro-pool-small-saas-3-also-in-the-pool.jpg)

## What the Pro Pool includes

The Pro Pool includes these resources:

| Plan | What it includes |
|---|---|
| Pro Pool, €49 a month | 8 vCPU, 24 GB memory, 160 GB NVMe, 100 GB object storage, 1 IPv4, no traffic charges |

## When the stack does not fit

These are the common causes and what to do:

- **A deploy fails although the stack fits**: a rolling update needs room for
  one extra container. Leave memory free, as the example does.
- **The database runs out of disk before the pool runs out of CPU**: storage
  counts separately. The 160 GB of NVMe storage is for all volumes together.
- **The pool is full**: add a Turbo add-on or move to the Scale Pool. Turbo
  x1 costs €9 a month for 2 vCPU, 4 GB of memory, and 20 GB of NVMe storage
  more. The Scale Pool costs €99 a month for 16 vCPU, 56 GB of memory, and
  320 GB of NVMe storage.

## Related tutorials

- [What fits in a Dev Pool](what-fits-in-dev-pool.md)
- [One big VM or ten small containers](one-vm-or-ten-containers.md)
- [What fits in a Scale Pool](scale-pool-whole-platform.md)
- [Turbo add-on or a bigger pool](turbo-or-bigger-pool.md)
