---
title: How quotas work
description: Your Kube-DC plan is one pool of CPU and memory for the whole Organization. Every container has a request and a limit, and both count against the pool.
sidebar_position: 51
wrapperClassName: tutorial-page
---

# How quotas work

This page is for anyone who runs workloads on a Fixed Price pool. After you
read it, you can see where your pool goes and why a workload is refused.

Your plan is one pool of CPU and memory. Every Project in your Organization
shares it. The Dev Pool has 4 vCPU and 8 GB of memory for €19 a month.
Prices as of November 2026, excluding VAT.

Every container has two numbers:

- **Request**: what the container reserves.
- **Limit**: the most that the container can use.

Both count. The sum of all requests must fit the pool, and the sum of all
limits must fit the pool too. A container without values gets the defaults of
your plan.

Your provider sets the ratio between limits and requests for each plan. In
the Dev, Pro, and Scale pools, the ratio is 1.0: limits and requests share
the same pool size. The **Billing & quotas** page shows the effective quota
of your Organization.

![The Dev Pool costs €19 a month and holds 4 vCPU and 8 GB of memory for every Project](../../images/tutorials/how-quotas-work-1-pool.jpg)

## See where your pool goes

1. In the console, open **Manage organization**, then **Billing & quotas**.
2. Read **Resource usage**. It shows CPU, memory, storage, and pods, used and
   total.
3. To read the request and the limit of each container, run this command:

   ```bash
   kubectl get pods -o custom-columns=POD:.metadata.name,REQ:.spec.containers[*].resources.requests.cpu,LIM:.spec.containers[*].resources.limits.cpu
   ```

   ![One container has a request of 0.25 CPU that it reserves and a limit of 0.5 CPU at most](../../images/tutorials/how-quotas-work-2-container.jpg)

4. Add up the requests and the limits. Both sums must fit the pool.

   ![In an example Dev Pool, all requests use 2.5 of 4 vCPU and all limits use 3.5 of 4 vCPU](../../images/tutorials/how-quotas-work-3-both-counted.jpg)

5. To read the defaults for a container without values, run this command:

   ```bash
   kubectl get limitrange default-resource-limits -o yaml
   ```

6. Lower the limits that are far higher than real use.

The container sizes in the images are an example, not a measurement.

## Limits fill the pool

The limit of each container decides how many containers fit. In a 4 vCPU
pool, limits of 2 CPU allow two containers. Limits of 0.5 CPU allow eight.

![The same Dev Pool holds two containers with a 2 CPU limit, or eight with a 0.5 CPU limit](../../images/tutorials/how-quotas-work-4-limits-fill-the-pool.jpg)

## Quota counters

The quota uses these counters:

| Counter | What it adds up | Must fit |
|---|---|---|
| `requests.cpu`, `requests.memory` | What every container reserves | The pool |
| `limits.cpu`, `limits.memory` | The most every container can use | The pool (ratio 1.0) |
| `requests.storage` | The size of every volume | The storage of the pool |
| `pods` | Running pods | The pod count of the plan |

This page does not use anything from your plan. The Dev Pool costs €19 a
month, the Pro Pool €49, and the Scale Pool €99.

## Common quota problems

These are the common problems and what to do:

- **`exceeded quota: plan-quota`**: the pool is used up for that counter.
  Delete what you do not use, or lower requests or limits. You can also add a
  Turbo add-on or move to a bigger pool.
- **A pod is refused although CPU use is low**: the quota counts requests
  and limits, not real use. Lower the limit of containers that never reach
  it.
- **One Project takes the whole pool**: set a limit for each Project. Open
  **Manage organization**, then **Projects**, **Quotas**, and **Edit
  limits**.
- **The quota is a little larger than the plan**: the platform adds a small
  overhead for each Project and room for the helper pod of a VM.

## Related tutorials

- [Requests and limits](../kubernetes-tips/requests-vs-limits.md)
- [What happens when you hit the ceiling](when-you-hit-the-ceiling.md)
- [What fits in a Dev Pool](what-fits-in-dev-pool.md)
- [Billing and usage](../../billing-usage.md)
