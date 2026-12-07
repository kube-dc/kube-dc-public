---
title: What happens when you hit the ceiling
description: When a Kube-DC Fixed Price pool is full, Kube-DC refuses the next pod or VM. What runs keeps running, and the invoice stays the same. This page shows three ways out.
sidebar_position: 57
wrapperClassName: tutorial-page
---

# What happens when you hit the ceiling

This page is for anyone whose Fixed Price pool is full. After you read it,
you can find the full resource and choose a way to get more room.

A Fixed Price pool (Dev, Pro, or Scale) has a hard limit. When the pool is
full, Kube-DC refuses the next pod or VM with an `exceeded quota: plan-quota`
error. Everything that already runs keeps running. The invoice stays the
same, and there is no overage charge. Pay As You Go bills by use instead.

You have three ways out:

- Delete what you do not use.
- Add a Turbo add-on.
- Move to a bigger pool.

Prices as of November 2026, excluding VAT. To change add-ons or the plan, you
need the Organization admin.

## Find what is full

1. Read the error. It names the counter that is full:

   ```text
   Error from server (Forbidden): pods "api" is forbidden: exceeded quota: plan-quota,
   requested: requests.cpu=500m, used: requests.cpu=8, limited: requests.cpu=8
   ```

   ![The next pod or VM is refused with exceeded quota: plan-quota](../../images/tutorials/when-you-hit-the-ceiling-1-refused.jpg)

2. In the console, open **Manage organization**, then **Billing & quotas**.
3. Read **Resource usage**. It shows which resource is at its limit.

To read the usage with kubectl instead, run this command:

```bash
kubectl get organization <organization> -n <organization> -o jsonpath='{.status.quotaUsage}' | jq .
```

In this command, `<organization>` is the name of your Organization.

## Check what still runs

Nothing stops when the pool is full. Running apps and VMs keep running.

![Running apps and VMs keep running, and the invoice stays at the same fixed price](../../images/tutorials/when-you-hit-the-ceiling-2-keeps-running.jpg)

## Choose a way out

Pick one of these ways out:

- **Delete**: remove pods, VMs, or volumes that you do not use. You can also
  lower the requests and limits that are far higher than real use.
- **Add a Turbo add-on**: on the **Add-ons** tab of **Billing & quotas**,
  click **Add capacity** on the package. Add-ons stack.
- **Move to a bigger pool**: change the plan of your Organization.

![The three ways out are to delete, to add Turbo x1 for €9 more, or to move to the Pro Pool for €49](../../images/tutorials/when-you-hit-the-ceiling-3-ways-out.jpg)

The table compares the ways out:

| Way out | Price a month | What you get |
|---|---|---|
| Delete what you do not use | €0 | The quota it held |
| Turbo x1 | +€9 | +2 vCPU, +4 GB memory, +20 GB NVMe |
| Turbo x2 | +€16 | +4 vCPU, +8 GB memory, +40 GB NVMe |
| Pro Pool (from Dev, €19) | €49 | 8 vCPU, 24 GB memory, 160 GB NVMe |
| Scale Pool | €99 | 16 vCPU, 56 GB memory, 320 GB NVMe |

A full pool does not change the price of the plan.

## Common problems with a full pool

These are the common problems and what to do:

- **A pod is refused although CPU use is low**: the quota counts requests
  and limits, not real use. See [How quotas work](how-quotas-work.md).
- **A rollout hangs when the pool is full**: a rolling update starts the
  new pod before it stops the old one. It needs free quota for one more pod.
  Free some quota, or first scale the Deployment down by one.
- **You removed an add-on and usage is higher than the quota**: the workloads keep
  running. Nothing new starts until usage is lower than the quota again.
- **One Project takes the whole pool**: set a limit for each Project. Open
  **Manage organization**, then **Projects**, **Quotas**, and **Edit
  limits**.

## Related tutorials

- [How quotas work](how-quotas-work.md)
- [Turbo add-on or a bigger pool](turbo-or-bigger-pool.md)
- [Ask your agent what uses your pool](../ai-agents/agent-what-uses-my-pool.md)
- [Billing and usage](../../billing-usage.md#when-workloads-are-rejected)
