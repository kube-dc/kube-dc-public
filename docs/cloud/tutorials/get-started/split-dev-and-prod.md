---
title: Split dev and prod into two Projects
description: Create one Project for dev and one for prod in the same Organization. Each gets its own private network range, namespace, and members, and you can set a ceiling on prod.
sidebar_position: 134
wrapperClassName: tutorial-page
---

# Split dev and prod into two Projects

This tutorial is for an Organization Admin. After you read it, you can create
separate Projects for dev and prod and set a resource ceiling on prod.

Each Project gets its own private network range, its own namespace, and its own
members. Both Projects still share the pool of your Organization. On
kube-dc.cloud, both Projects were **Ready** in under a minute.

## Before you start

You need Organization Admin access, which shows as **Manage organization** in
the console.

## Create the Projects

1. Select **Manage organization** > **Projects**.
2. Click **Create project**.
3. Enter the name `demo-dev`. A name has 2 to 15 lowercase letters, numbers, or hyphens.
4. Keep the suggested CIDR block.
5. Keep the **Cloud** egress network, the private Project network.
6. Click **Create project**.

   ![The Create project dialog with the name, the suggested CIDR block, and the egress network](../../images/tutorials/split-dev-and-prod-1-create.jpg)

7. Repeat these steps for `demo-prod`.

Both Projects show **Ready** in about a minute.

![The Project list shows demo-dev and demo-prod, each with its own CIDR block](../../images/tutorials/split-dev-and-prod-2-two-projects.jpg)

## Set a ceiling on prod

1. Open `demo-prod`.
2. Open **Quotas** and click **Edit limits**.
3. Set **CPU** to `4`.
4. Set **Memory** to `8Gi`. Include the unit, because `8` alone means 8 bytes.
5. Click **Save limits**.

   ![The Edit project limits dialog with CPU 4 and Memory 8Gi](../../images/tutorials/split-dev-and-prod-3-limits.jpg)

The Project usage shows the limits:

![The Project usage shows CPU requests 0 of 4 cores and memory 0 of 8 GiB](../../images/tutorials/split-dev-and-prod-4-saved.jpg)

## Add the members

Invite developers to `demo-dev`. Invite to `demo-prod` only the few people who
deploy to production. See
[Give a teammate a role in one Project](invite-teammate-project-role.md).

## Result

The two Projects differ as follows:

| Property | demo-dev | demo-prod |
|---|---|---|
| Network | 10.1.92.0/22 | 10.1.96.0/22 |
| Namespace | `<organization>-demo-dev` | `<organization>-demo-prod` |
| Limits | Organization pool | 4 cores, 8 GiB |
| Ready | Under 1 minute | Under 1 minute |

In the namespace, `<organization>` is the name of your Organization.

## Troubleshooting

The following problems can occur:

- **The Project stays NotReady**: if you used the name of a Project deleted moments before, it waits out a namespace reuse cooldown. The cooldown shows on its **Overview** under **Conditions**. Select another name or wait.
- **The memory limit shows "0.01 KiB"**: you typed a number without a unit. Use `8Gi`.

## Clean up

To delete a Project, follow these steps:

1. Select **Manage organization** > **Projects**.
2. Select the Project.
3. Click **Delete project**.
4. Type the Project name to confirm.

## Related tutorials

- [Your Project is its own network](../networking/project-own-network.md)
- [Create a Project for a client from chat](agent-client-project.md)
- [Set a quota for one Project](project-quotas.md)
- [Namespaces and Projects](namespaces-and-projects.md)
