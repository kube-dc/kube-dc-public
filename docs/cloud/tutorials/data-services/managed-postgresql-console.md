---
title: Create a managed PostgreSQL database in the console
description: Create a managed PostgreSQL database on the Dev plan in the Kube-DC console. Its login is in a Kubernetes Secret, and only your Project can reach its address.
sidebar_position: 14
wrapperClassName: tutorial-page
---

# Create a managed PostgreSQL database in the console

This tutorial is for a Project member who needs a PostgreSQL database. After
you read it, you can create a managed PostgreSQL service in the Kube-DC
console and connect to it from your Project.

You pick PostgreSQL from the managed services catalog, choose the Dev plan,
name the service, and deploy it. On kube-dc.cloud, the service was ready
about five minutes after **Deploy**.

You need a Project with free CPU, memory, and storage in your plan for
0.5 vCPU, 1 GiB of memory, and 10 GiB of storage.

## Choose the size

1. In the console, open your Project.
2. In the managed services catalog, click **PostgreSQL**. The **New managed
   service** dialog opens at step 2, **Size**.
3. Click the **Dev** card. The card states: 0.5 vCPU · 1 GiB, adjustable;
   backups daily at 02:00 UTC, 7-day retention, point-in-time recovery; can
   hibernate to save cost.
4. Keep the default version, `17.11`.
5. Click **Continue**.

![The Size step shows the Dev card with 0.5 vCPU and 1 GiB, the Production card marked Recommended, and version 17.11](../../images/tutorials/managed-postgresql-console-1-size.jpg)

## Name the service and set access

1. Enter a **Service name**, for example `reels-pg`.
2. Under **Deliver credentials to**, keep **Kubernetes Secret**. The Secret
   is named `<name>-owner`, here `reels-pg-owner`. The console states that it
   is "mounted as env, rotates in place".
3. Under **Reachability**, keep **Project only**. The service runs inside the
   network of your Project.
4. Check the summary: PostgreSQL 17.11, tier Dev, 0.5 vCPU · 1 GiB, 10 GiB
   storage, single instance, backups PITR · 7 days, network project only.
5. Click **Deploy reels-pg**.

![The Name and access step shows the service name reels-pg, the Secret reels-pg-owner, Project only reachability, and the Deploy reels-pg button](../../images/tutorials/managed-postgresql-console-2-name-and-access.jpg)

## Wait until the service is ready

The service page opens with the status **Pending**. Endpoints and
credentials appear after the engine reports **Ready**.

![The service page of reels-pg shows status Pending, and the Connect card states that no endpoint is reported yet](../../images/tutorials/managed-postgresql-console-3-pending.jpg)

To follow the status, open **Managed services**. The status goes from
**Pending** to **Placing**, then **Provisioning**, then **Ready**. On
kube-dc.cloud, this took about five minutes.

![The Managed services list shows reels-pg with PostgreSQL 17.11 Pending on the Dev tier, next to a Ready MariaDB service](../../images/tutorials/managed-postgresql-console-4-services-list.jpg)

## Connect to the database

When the service is **Ready**, click its name. The **Connect** card shows the
host, the Secret, and example code for **psql**, **Node**, **Python**,
**Go**, and **.env**. To switch between the two addresses, select
**read-write** or **read-only**.

![The Connect card of the Ready service shows the psql tab, read-write selected, the Secret reels-pg-owner, TLS required, and a passed probe](../../images/tutorials/managed-postgresql-console-5-connect.jpg)

The **psql** example on the **Connect** card reads as follows, with the host
replaced by placeholders:

```bash
# credentials come from Secret reels-pg-owner, mounted as env
export PGUSER=$(kubectl get secret reels-pg-owner -o jsonpath='{.data.username}' | base64 -d)
export PGPASSWORD=$(kubectl get secret reels-pg-owner -o jsonpath='{.data.password}' | base64 -d)

psql "postgresql://$PGUSER:$PGPASSWORD@<service>-rw.<namespace>.svc:5432/app?sslmode=verify-full&sslrootcert=$PGSSLROOTCERT"
```

In this example:

- `<service>` is the service name, for example `reels-pg`.
- `<namespace>` is `<organization>-<project>`.

Run the command from inside your Project, for example from a pod. With
**Project only** reachability, the address does not work from your laptop.

## Service properties

The finished service has these properties:

- **Engine**: PostgreSQL 17.11, tier **Dev**, single instance.
- **Login**: in the Kubernetes Secret `reels-pg-owner` in your Project.
- **Addresses**: one read-write and one read-only address on port 5432,
  inside your Project only. The host name is generated. Copy it from the
  **Connect** card.
- **TLS**: required. The CA certificate is in a Secret named on the
  **Connect** card.
- **Backups**: PITR, daily at 02:00 UTC, kept 7 days.

## What the service uses from your plan

The service uses these resources:

| Resource | Amount |
|---|---|
| CPU | 0.5 vCPU |
| Memory | 1 GiB |
| Storage | 10 GiB |
| Public IPv4 | 0 |

The console states: "CPU, memory and storage are per data member. On Kube-DC
PAYG, resource cost changes with size and member count; the management fee
applies once per service within its published plan."

## Related tutorials

- [Restore a database backup in the console](restore-database-backup-console.md)
- [Create a managed MariaDB database in the console](managed-mariadb-console.md)
- [Create a PostgreSQL database from chat](../ai-agents/agent-create-postgres.md)
- [PostgreSQL](../../postgresql.md)
