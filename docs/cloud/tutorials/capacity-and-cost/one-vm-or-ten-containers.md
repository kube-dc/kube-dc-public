---
title: One big VM or ten small containers
description: A Kube-DC Dev Pool costs €19 a month whether you run one 4 vCPU VM or ten small containers in it. This page shows how to check what fits.
sidebar_position: 21
wrapperClassName: tutorial-page
---

# One big VM or ten small containers

This page is for anyone who chooses between VMs and containers on
kube-dc.cloud. After you read it, you can check whether your setup fits in a
pool and what it costs.

A Dev Pool costs €19 a month for 4 vCPU, 8 GB of memory, and 60 GB of NVMe
storage. You can spend it on one VM or on ten containers, and the price stays
the same. Prices as of November 2026, excluding VAT.

## Check whether your setup fits

1. Add up what your workloads need: vCPU, memory, and disk. Count a VM and a
   container the same way.
2. Compare the sum with the pool. A Dev Pool has 4 vCPU, 8 GB of memory, and
   60 GB of NVMe storage.
3. Check storage separately. Each volume counts against the 60 GB of
   storage.

If the sum fits, the price is €19 a month.

![One Ubuntu VM with 4 vCPU and 6 GB of memory fits inside a Dev Pool of 4 vCPU and 8 GB for €19 a month](../../images/tutorials/one-vm-or-ten-containers-1-one-vm.jpg)

![Ten containers of 0.4 CPU and 0.8 GB each fit inside the same Dev Pool for €19 a month](../../images/tutorials/one-vm-or-ten-containers-2-ten-containers.jpg)

## Two ways to use the same pool

The table shows two ways to use the same Dev Pool:

| Use | CPU | Memory | Price |
|---|---|---|---|
| One Ubuntu VM | 4 vCPU | 6 GB | €19 a month |
| Ten containers of 0.4 CPU and 0.8 GB each | 4 vCPU | 8 GB | €19 a month |

The one-VM example comes from the pricing section of
[kube-dc.cloud](https://kube-dc.cloud). It leaves 2 GB of the pool free for
other workloads. The ten-container split is arithmetic: ten times 0.4 CPU and
0.8 GB equals the pool.

## What the Dev Pool includes

The Dev Pool includes these resources:

| Plan | What it includes |
|---|---|
| Dev Pool, €19 a month | 4 vCPU, 8 GB memory, 60 GB NVMe, 20 GB object storage, 1 IPv4, no traffic charges |

## When the pool is full

To get more room, add a Turbo add-on or move to a larger pool. Turbo x1 costs
€9 a month for 2 vCPU, 4 GB of memory, and 20 GB of NVMe storage more.

## Related tutorials

- [What fits in a Dev Pool](what-fits-in-dev-pool.md)
- [Turbo add-on or a bigger pool](turbo-or-bigger-pool.md)
- [How quotas work](how-quotas-work.md)
- [Billing and usage](../../billing-usage.md)
