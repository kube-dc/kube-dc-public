---
title: Host ten client sites in one pool
description: One Kube-DC Pro Pool at €49 a month holds ten small WordPress sites, each with its own small MariaDB database and its own HTTPS address.
sidebar_position: 135
wrapperClassName: tutorial-page
---

# Host ten client sites in one pool

This page is for an agency that hosts small WordPress sites for its clients.
After you read it, you can check whether ten client sites fit in one Pro
Pool.

One Pro Pool costs €49 a month for 8 vCPU, 24 GB of memory, 160 GB of NVMe
storage, and 100 GB of object storage. It holds ten small sites, each with its
own small MariaDB database and its own HTTPS address. Your team runs the
sites. Managed database backups are part of the platform. Prices as of
November 2026, excluding VAT.

## Pool use

Each site uses a WordPress container and a small MariaDB. The table shows the
sizes and the sum for ten sites:

| Per site | CPU | Memory | Disk |
|---|---|---|---|
| WordPress container | 0.25 vCPU | 768 MiB | 5 GB |
| Small MariaDB | 0.5 vCPU | 1 GiB | 5 GB |
| **10 sites** | **7.5 of 8** | **17.5 of 24 GB** | **100 of 160 GB** |

![Ten sites use 7.5 of 8 vCPU, 17.5 of 24 GB of memory, and 100 of 160 GB of disk](../../images/tutorials/agency-10-sites-one-pool-2-fit.jpg)

Each site gets its own hostname and certificate through the shared gateway.
No site needs its own public IP address. Traffic is not billed.

Busy sites need more than 0.25 vCPU. To add room, use a Scale Pool or a Turbo
add-on.

## Set up each site

To set up the sites, use one of these ways:

- Follow [Run WordPress with a managed database](../apps/wordpress-step-by-step.md)
  once for each client, with names for that client.
- Put each client in its own Project. See
  [Split dev and prod into two Projects](../get-started/split-dev-and-prod.md).

## Related tutorials

- [What fits in a Pro Pool](pro-pool-small-saas.md)
- [Turbo add-on or a bigger pool](turbo-or-bigger-pool.md)
- [Deploy WordPress with a managed database from chat](../ai-agents/agent-wordpress.md)
- [Create a Project for a client from chat](../get-started/agent-client-project.md)
