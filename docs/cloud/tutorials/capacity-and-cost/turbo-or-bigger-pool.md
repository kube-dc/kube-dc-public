---
title: Turbo add-on or a bigger pool
description: Compare the monthly price of a Kube-DC Dev Pool with Turbo add-ons and the Pro Pool. Turbo costs less for more CPU, and the Pro Pool costs less for more memory.
sidebar_position: 63
wrapperClassName: tutorial-page
---

# Turbo add-on or a bigger pool

This page is for anyone whose Dev Pool is too small. After you
read it, you can choose between a Turbo add-on and the Pro Pool.

:::note Check your plan’s Turbo allowance
The combinations below illustrate prices on an installation that allows
these purchases. Your provider can limit Turbo units per organization.
Count each x1 as one unit and each x2 as two. With a one-unit Dev limit,
only Dev plus a single x1 is available on that plan.
:::

The answer depends on what you run out of. A Dev Pool (€19 a month) with a
Turbo x2 add-on (€16) costs €35 for 8 vCPU and 16 GB of memory. The Pro Pool
costs €49 for the same 8 vCPU, but with 24 GB of memory. For more CPU, Turbo
costs €14 less. For 24 GB of memory, the Pro Pool costs less: two Turbo x2 on
a Dev Pool cost €51.

Prices as of November 2026, per month, excluding VAT. Add-ons apply to the
whole Organization, and they stack up to your provider’s limit. To change add-ons or the plan, you need the Organization admin.

## Choose the cheaper setup

1. In the console, open **Manage organization**, then **Billing & quotas**.
2. Read **Resource usage** to find what is full: CPU, memory, or storage.
3. Write down what you need: vCPU, GB of memory, and GB of NVMe storage.
4. Compare the setups that cover it.

   ![The setups compared are the Dev Pool for €19, Dev with Turbo x1 for €28, Dev with Turbo x2 for €35, and the Pro Pool for €49](../../images/tutorials/turbo-or-bigger-pool-1-setups.jpg)

5. Pick the cheaper setup.

   ![For 8 vCPU, Dev with Turbo x2 for €35 costs less. For 24 GB of memory, the Pro Pool for €49 costs less](../../images/tutorials/turbo-or-bigger-pool-2-verdict.jpg)

## Add a Turbo add-on

1. In **Billing & quotas**, open the **Add-ons** tab.
2. Click **Add capacity** on the package.

If the quota does not grow, wait for the billing provider to confirm the
purchase. Then refresh **Billing & quotas**.

For a short burst, add a Turbo and remove it when the work is done. To
remove it, click **Remove one** on the **Add-ons** tab. First check that your
usage fits the smaller quota.

## Setup prices

The table compares the setups:

| Setup | Per month | vCPU | Memory | NVMe |
|---|---|---|---|---|
| Dev Pool | €19 | 4 | 8 GB | 60 GB |
| Dev + Turbo x1 | €28 | 6 | 12 GB | 80 GB |
| Dev + Turbo x2 | €35 | 8 | 16 GB | 100 GB |
| Dev + Turbo x2 + Turbo x1 | €44 | 10 | 20 GB | 120 GB |
| Dev + 2 × Turbo x2 | €51 | 12 | 24 GB | 140 GB |
| Pro Pool | €49 | 8 | 24 GB | 160 GB |

Turbo x1 costs €9 a month for 2 vCPU, 4 GB of memory, and 20 GB of NVMe
storage. Turbo x2 costs €16 for 4 vCPU, 8 GB of memory, and 40 GB of NVMe
storage.

Do not compare only CPU and memory. The Pro Pool also has 100 GB of object
storage, where the Dev Pool has 20 GB. It also has 160 GB of NVMe storage.

The prices come from the pricing section of
[kube-dc.cloud](https://kube-dc.cloud).

## Related tutorials

- [What happens when you hit the ceiling](when-you-hit-the-ceiling.md)
- [How quotas work](how-quotas-work.md)
- [What fits in a Pro Pool](pro-pool-small-saas.md)
- [Billing and usage](../../billing-usage.md#add-ons)
