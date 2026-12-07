---
title: What fits in a Dev Pool
description: Three example workloads that fit in the Kube-DC Dev Pool of 4 vCPU, 8 GB of memory, and 60 GB of NVMe storage for €19 a month.
sidebar_position: 3
wrapperClassName: tutorial-page
---

# What fits in a Dev Pool

This page is for anyone who plans what to run on kube-dc.cloud. After you
read it, you can estimate whether your workloads fit in a Dev Pool.

A Dev Pool costs €19 a month and gives you 4 vCPU, 8 GB of memory, and 60 GB
of NVMe storage. It fits a full-stack app with PostgreSQL and Redis, one big
Ubuntu VM, or a two-node Kubernetes cluster. The price does not change with
the number of objects that you create. Prices as of November 2026.

The numbers on this page come from the pricing section of
[kube-dc.cloud](https://kube-dc.cloud). Memory is the resource that runs out
first in these examples, so the tables count memory.

## Dev Pool resources

The Dev Pool includes these resources:

| Resource | Amount |
|---|---|
| vCPU | 4 |
| Memory | 8 GB |
| NVMe storage | 60 GB |
| Object storage | 20 GB |
| Dedicated IPv4 | 1 |
| Traffic | Unlimited on a 1 Gbit/s connection |
| Price | €19 per month, 14 days free |

To see the examples, open the pricing section of
[kube-dc.cloud](https://kube-dc.cloud). The **Dev Pool** card opens on
**Full-stack app**.

## Full-stack app example

The **Full-stack app** example uses memory as follows:

| Workload | Memory |
|---|---|
| App × 3 | 1.5 GB |
| Worker | 0.5 GB |
| Managed PostgreSQL | 2 GB |
| Redis | 0.5 GB |
| Free | 3.5 GB |

Ingress, the TLS certificate, and the load balancer use no memory from the
pool.

![The Dev Pool example holds three app containers, a worker, managed PostgreSQL, and Redis, with 3.5 GB free](../../images/tutorials/what-fits-in-dev-pool-1-full-stack-app.jpg)

## One big VM example

To see this example, click **One big VM**. It uses memory as follows:

| Workload | Memory |
|---|---|
| Ubuntu VM, 4 vCPU | 6 GB |
| Sidecar container | 0.5 GB |
| Free | 1.5 GB |

A single VM can use the whole pool. There is no smaller limit for each
object.

![The Dev Pool example holds one Ubuntu VM with 4 vCPU and 6 GB and a 0.5 GB sidecar container, with 1.5 GB free](../../images/tutorials/what-fits-in-dev-pool-2-one-big-vm.jpg)

## Learning Kubernetes example

To see this example, click **Learning Kubernetes**. It uses memory as
follows:

| Workload | Memory |
|---|---|
| Worker 1 | 3 GB |
| Worker 2 | 3 GB |
| Free | 2 GB |

The worker nodes of a Managed Cluster reserve the CPU and memory that they
request. An S3 bucket next to them uses no memory.

![The Dev Pool example holds two Managed Cluster workers of 3 GB each, with 2 GB free](../../images/tutorials/what-fits-in-dev-pool-3-learning-kubernetes.jpg)

## Memory use by example

Each of the three examples fits in the same €19 pool. Kube-DC bills the
capacity of the pool, never the number of objects. Your base price stays
fixed until you change your plan or add capacity.

The table compares the three examples:

| Example | Memory used | Memory free |
|---|---|---|
| Full-stack app | 4.5 GB | 3.5 GB |
| One big VM | 6.5 GB | 1.5 GB |
| Learning Kubernetes | 6 GB | 2 GB |

To see everything that the pool includes, scroll down to the **Dev Pool**
card.

![The Dev Pool card shows €19 a month, 4 vCPU, 8 GB RAM, 60 GB NVMe, 20 GB object storage, 1 dedicated IPv4, and unlimited 1 Gbit/s traffic](../../images/tutorials/what-fits-in-dev-pool-4-dev-pool.jpg)

## When a workload does not fit

These are the common causes and what to do:

- **The pool is full**: move to a larger pool or add capacity. Either one
  changes the monthly price. For example, the Pro Pool costs €49 a month for
  8 vCPU, 24 GB of memory, and 160 GB of NVMe storage.
- **A workload does not fit although usage is low**: the pool counts what
  workloads request, not what they use. See
  [Requests and limits](../kubernetes-tips/requests-vs-limits.md).
- **A workload is not scheduled although the pool has room**: scheduling
  also depends on the available cluster capacity.

## Related tutorials

- [One big VM or ten small containers](one-vm-or-ten-containers.md)
- [What fits in a Pro Pool](pro-pool-small-saas.md)
- [How quotas work](how-quotas-work.md)
- [Billing and usage](../../billing-usage.md)
