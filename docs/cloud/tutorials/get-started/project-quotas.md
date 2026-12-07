---
title: Set a quota for one Project
description: Give a Kube-DC Project its own CPU and memory ceiling. Kubernetes then refuses any pod that requests more than the limit.
sidebar_position: 146
wrapperClassName: tutorial-page
---

# Set a quota for one Project

This tutorial is for an Organization admin. After you read it, you can set a
CPU and memory ceiling on one Project and check that the ceiling works.

Projects share the pool of your Organization unless you give one a ceiling.
Kubernetes enforces the limit. On kube-dc.cloud, with 1 CPU and 1 GiB set, a
pod that requested 2 CPU was refused, and a pod that requested 500m started.

## Before you start

You need Organization admin access.

## Set the limits

1. Select **Manage organization** > **Projects**.
2. Select the Project.
3. Open **Quotas** and click **Edit limits**.
4. Set **CPU** to `1`.
5. Set **Memory** to `1Gi`. Include the unit, because `8` alone means 8 bytes.
6. Click **Save limits**. The Project shows `0 cores / 1 core` and `0 GiB / 1 GiB`.

   ![The Project usage after the save shows CPU requests 0 of 1 core and memory 0 of 1 GiB](../../images/tutorials/project-quotas-1-limits.jpg)

## Test the limit

Create a pod that requests `cpu: "2"`. Kubernetes refuses it:

```text
Error from server (Forbidden): ... pods "reels-big" is forbidden: exceeded quota: project-quota,
requested: requests.cpu=2, used: requests.cpu=0, limited: requests.cpu=1
```

Create a pod that requests `500m`. Kubernetes creates it and prints
`pod/reels-small created`.

![The pod that requests 2 CPU is refused with exceeded quota, and the pod that requests 500m is created](../../images/tutorials/project-quotas-2-refused.jpg)

## How Project limits work

Project limits work as follows:

- **Requests**: the limits count requests, which is what pods reserve. They do not count live usage.
- **Deployments**: a Deployment over the limit does not fail on `apply`. Its pods are not created, and the ReplicaSet shows the quota error in its events.
- **No ceiling**: **Use organization pool** on the same tab removes the ceiling.
- **Units**: always type a unit for memory. The value `8` means 8 bytes.

## Related tutorials

- [Split dev and prod into two Projects](split-dev-and-prod.md)
- [Ask your agent what uses your pool](../ai-agents/agent-what-uses-my-pool.md)
- [How quotas work](../capacity-and-cost/how-quotas-work.md)
