---
title: Resize or downgrade your pool
description: Change the size of a Kube-DC Fixed Price pool at any time. Add a Turbo package for a little more, or switch to another plan. A downgrade works only when your usage fits the smaller quota.
sidebar_position: 155
wrapperClassName: tutorial-page
---

# Resize or downgrade your pool

This tutorial is for an Organization admin on a Fixed Price plan. After you
read it, you can make your pool bigger with an add-on, switch to another pool,
and prepare a downgrade.

You make all changes under **Manage organization** > **Billing & quotas**. You
can change the size at any time.

## Pools and add-ons

The pools and the Turbo add-ons have these sizes:

| Plan | Price per month | vCPU | RAM | NVMe |
|---|---|---|---|---|
| Dev Pool | €19 | 4 | 8 GB | 60 GB |
| Pro Pool | €49 | 8 | 24 GB | 160 GB |
| Scale Pool | €99 | 16 | 56 GB | 320 GB |
| Turbo x1 (add-on) | +€9 | +2 | +4 GB | +20 GB |
| Turbo x2 (add-on) | +€16 | +4 | +8 GB | +40 GB |

Prices exclude VAT. Prices as of November 2026.

![The three pools with their prices and sizes](../../images/tutorials/resize-or-downgrade-pool-1-pools.jpg)

## Add a Turbo package

To get a little more capacity, select **Add-ons** > **Add capacity** on a
**Turbo** package. Add-ons stack.

![The Turbo add-ons, which stack](../../images/tutorials/resize-or-downgrade-pool-2-turbo.jpg)

## Switch to another pool

1. Open **Plans**.
2. Select the pool and click **Review plan change**.
3. Click **Confirm plan**.

The quota of the pool applies after the billing provider confirms the change.
The checkout shows the proration.

## Downgrade

Before a downgrade, the console checks that your current usage fits the target
pool. The message "usage exceeds target plan" blocks the change. The removal of
an add-on works the same way.

![A downgrade is blocked while usage exceeds the target plan](../../images/tutorials/resize-or-downgrade-pool-3-downgrade.jpg)

To prepare a downgrade, follow these steps:

1. Check **Resource usage** on **Billing & quotas**. You can also ask your agent, see [Ask your agent what uses your pool](../ai-agents/agent-what-uses-my-pool.md).
2. Scale down or delete what you do not need. See [Scale down at night](../capacity-and-cost/scale-down-at-night.md).
3. Click **Review plan change** and select the smaller pool.

## Pay as you go

An Organization on pay as you go has no pool to resize. You pay for what you
allocate, within the safety limits on the **Resource limits** tab.

## Related tutorials

- [Turbo add-on or a bigger pool](../capacity-and-cost/turbo-or-bigger-pool.md)
- [What you can test in the 14-day free trial](free-trial-14-days.md)
- [Billing and usage](../../billing-usage.md)
