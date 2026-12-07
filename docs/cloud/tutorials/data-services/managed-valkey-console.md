---
title: Create a managed Valkey cache in the console
description: Create a managed Valkey cache, compatible with Redis, on the Dev plan in the Kube-DC console. Its password is in a Kubernetes Secret, and only your Project can reach its address.
sidebar_position: 20
wrapperClassName: tutorial-page
---

# Create a managed Valkey cache in the console

This tutorial is for a Project member who needs a Redis-compatible cache.
After you read it, you can create a managed Valkey service in the Kube-DC
console and connect to it from your Project.

Valkey is compatible with Redis. You pick Valkey from the managed services
catalog, choose the Dev plan, name the service, and deploy it. On
kube-dc.cloud, the service was ready about two and a half minutes after
**Deploy**.

You need a Project with free CPU, memory, and storage in your plan for
0.25 vCPU, 512 MiB of memory, and 2 GiB of storage.

## Choose the size

1. In the console, open your Project.
2. In the managed services catalog, click **Valkey**. The **New managed
   service** dialog opens at step 2, **Size**.
3. Click the **Dev** card. The card states: 0.25 vCPU · 512 MiB, adjustable;
   backups daily at 02:00 UTC, 7-day retention; can hibernate to save cost.
4. Keep the default version, `8.1.4`.
5. Click **Continue**.

![The Size step for Valkey shows the Dev card with 0.25 vCPU and 512 MiB, the Production card marked Recommended, and version 8.1.4](../../images/tutorials/managed-valkey-console-1-size.jpg)

## Name the service and set access

1. Enter a **Service name**, for example `reels-cache`.
2. Under **Deliver credentials to**, keep **Kubernetes Secret**. The Secret
   is named `<name>-default`, here `reels-cache-default`. The console states
   that it is "mounted as env, rotates in place".
3. Under **Reachability**, keep **Project only**. The service runs inside the
   network of your Project.
4. Check the summary: Valkey 8.1.4, tier Dev, 0.25 vCPU · 512 MiB, 2 GiB
   storage, single instance, backups 7 days, network project only.
5. Click **Deploy reels-cache**.

![The Name and access step shows the service name reels-cache, the Secret reels-cache-default, Project only reachability, and the Deploy reels-cache button](../../images/tutorials/managed-valkey-console-2-name-and-access.jpg)

## Wait until the service is ready

To follow the status, open **Managed services**. The status goes from
**Provisioning** to **Ready**. On kube-dc.cloud, this took about two and a
half minutes.

![The Managed services list shows reels-cache with Valkey 8.1.4 Provisioning on the Dev tier, next to other services in the same Project](../../images/tutorials/managed-valkey-console-3-services-list.jpg)

## Connect to the cache

When the service is **Ready**, click its name. The **Connect** card shows the
host, the Secret, and examples for **valkey-cli**, **Node**, **Python**,
**Go**, and **.env**.

![The Connect card of the Ready Valkey service shows the valkey-cli tab, the Secret reels-cache-default, the host reels-cache-cache on port 6379, TLS required, and a passed probe](../../images/tutorials/managed-valkey-console-4-connect.jpg)

The **valkey-cli** example on the **Connect** card reads as follows:

```bash
# credentials come from Secret reels-cache-default, mounted as env
valkey-cli -h reels-cache-cache.<namespace>.svc -p 6379 --tls --user "$VALKEY_USER" --pass "$VALKEY_PASSWORD"
```

In this example, `<namespace>` is `<organization>-<project>`.

Run the command from inside your Project, for example from a pod that has
the Secret mounted as environment variables. With **Project only**
reachability, the address does not work from your laptop.

## Service properties

The finished service has these properties:

- **Engine**: Valkey 8.1.4, tier **Dev**, single instance.
- **Password**: in the Kubernetes Secret `reels-cache-default` in your
  Project.
- **Address**: `<name>-cache.<namespace>.svc:6379`, here
  `reels-cache-cache.<namespace>.svc:6379`, inside your Project only.
- **TLS**: required. The CA certificate is in a Secret named on the
  **Connect** card.
- **Backups**: daily at 02:00 UTC, kept 7 days. On kube-dc.cloud, the first
  backup started right after the service was **Ready**.

## What the service uses from your plan

The service uses these resources:

| Resource | Amount |
|---|---|
| CPU | 0.25 vCPU |
| Memory | 512 MiB |
| Storage | 2 GiB |
| Public IPv4 | 0 |

The console states: "CPU, memory and storage are per data member. On Kube-DC
PAYG, resource cost changes with size and member count; the management fee
applies once per service within its published plan."

## Related tutorials

- [Create a managed PostgreSQL database in the console](managed-postgresql-console.md)
- [Requests and limits](../kubernetes-tips/requests-vs-limits.md)
- [Put an app on HTTPS without a public IP](../networking/https-hostname-no-public-ip.md)
- [Valkey](../../managed-services-valkey.md)
