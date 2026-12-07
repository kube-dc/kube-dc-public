---
title: What you can test in the 14-day free trial
description: Kube-DC Fixed Price plans come with 14 days free. Even the smallest Dev Pool fits a WordPress site with a managed database, an Ubuntu VM, an app from GitHub on HTTPS, and an S3 bucket at the same time.
sidebar_position: 141
wrapperClassName: tutorial-page
---

# What you can test in the 14-day free trial

This page is for a person who evaluates kube-dc.cloud. After you read it, you
know what the free trial includes and what fits into the smallest pool at the
same time.

Fixed Price plans on kube-dc.cloud are free for 14 days. The site states "card
required, not charged" and "cancel anytime". Traffic in and out is never
billed, so load tests cost nothing extra.

## The Dev Pool

The Dev Pool is the smallest Fixed Price plan:

| Resource | Dev Pool |
|---|---|
| vCPU | 4 |
| Memory | 8 GB |
| NVMe disk | 60 GB |
| Object storage | 20 GB |
| Public IPv4 | 1 |
| Price after the trial | €19/month excluding VAT |

Prices as of November 2026. VAT is added at checkout where applicable. Fourteen
days of a Dev Pool is about €9 of capacity.

![The Dev Pool with 4 vCPU, 8 GB of memory, 60 GB NVMe, 20 GB of object storage, and 1 IPv4 address](../../images/tutorials/free-trial-14-days-1-dev-pool.jpg)

## What fits at once

The following workloads fit in a Dev Pool at the same time. The sizes are
measured on kube-dc.cloud:

| Test | Size | How-to |
|---|---|---|
| WordPress with managed MariaDB | About 1.5 vCPU, 1.8 GiB, and 20 GB | [Run WordPress with a managed database](../apps/wordpress-step-by-step.md) |
| Ubuntu VM | 1 vCPU, 1 GiB, and 19 GB | [Create an Ubuntu VM in the console](../virtual-machines/ubuntu-vm-quickstart.md) |
| App from GitHub on HTTPS | About 0.25 vCPU and 256 MiB | [Deploy an app from GitHub with HTTPS](../apps/deploy-from-github.md) |
| S3 bucket | Up to 20 GB | [Create an S3 bucket and access keys](../data-services/s3-bucket-quickstart.md) |

![The workloads that fit at once in a Dev Pool](../../images/tutorials/free-trial-14-days-2-what-fits.jpg)

Together, these workloads use about 3 vCPU, 3 GiB of memory, and 40 GB of
storage. That leaves room to spare. For more capacity during the trial, select
a Pro Pool or a Scale Pool instead.

## Trial terms

The trial has these terms:

- **Card**: a card is required but not charged during the 14 days. You can cancel at any time.
- **Traffic**: there are no traffic charges, in or out.
- **VAT**: prices exclude VAT. VAT is added at checkout where applicable.

## Related tutorials

- [What fits in a Dev Pool](../capacity-and-cost/what-fits-in-dev-pool.md)
- [Resize or downgrade your pool](resize-or-downgrade-pool.md)
- [Billing and usage](../../billing-usage.md)
