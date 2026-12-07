---
title: Create a managed MariaDB database in the console
description: Create a managed MariaDB database, for apps that use MySQL, on the Dev plan in the Kube-DC console. Its password is in a Kubernetes Secret, and only your Project can reach its address.
sidebar_position: 59
wrapperClassName: tutorial-page
---

# Create a managed MariaDB database in the console

This tutorial is for a Project member who needs a MySQL-compatible database.
After you read it, you can create a managed MariaDB service in the Kube-DC
console and find its address and credentials.

MariaDB uses the MySQL protocol, so apps and clients written for MySQL
usually work with it. You pick MariaDB from the managed services catalog,
choose the Dev plan, name the service, and deploy it. On kube-dc.cloud, the
service was ready about six minutes after **Deploy**.

You need a Project with free CPU, memory, and storage in your plan for
0.5 vCPU, 1 GiB of memory, and 10 GiB of storage.

## Choose the size

1. In the console, open your Project.
2. In the managed services catalog, click **MariaDB**. The **New managed
   service** dialog opens at step 2, **Size**.
3. Click the **Dev** card. The card states: 0.5 vCPU · 1 GiB, adjustable;
   backups daily at 02:00 UTC, 7-day retention; storage expandable to 50 GiB.
4. Click **Continue**.

![The Size step for MariaDB 11.8.9 shows the Dev card with 0.5 vCPU and 1 GiB, the Production card marked Recommended, and the HA card](../../images/tutorials/managed-mariadb-console-1-size.jpg)

## Name the service and set access

1. Enter a **Service name**, for example `reels-store-db`.
2. Under **Deliver credentials to**, keep **Kubernetes Secret**. The Secret
   is named `<name>-owner`, here `reels-store-db-owner`. The console states
   that it is "mounted as env, rotates in place".
3. Under **Reachability**, keep **Project only**. The service runs inside the
   network of your Project.
4. Check the summary: MariaDB 11.8.9, tier Dev, 0.5 vCPU · 1 GiB, 10 GiB
   storage, single instance, backups 7 days, network project only.
5. Click **Deploy reels-store-db**.

![The Name and access step shows the service name reels-store-db, the Secret reels-store-db-owner, Project only reachability, and the Deploy reels-store-db button](../../images/tutorials/managed-mariadb-console-2-name-and-access.jpg)

## Wait until the service is ready

To follow the status, open **Managed services**. The status goes from
**Provisioning** to **Ready**. On kube-dc.cloud, this took about six minutes.
Until then, the **Connect** card states that no endpoint is reported yet.

![The Managed services list shows reels-store-db with MariaDB 11.8.9 Provisioning, next to another MariaDB service that is Ready](../../images/tutorials/managed-mariadb-console-3-services-list.jpg)

## Find the address and credentials

When the service is **Ready**, click its name. The **Connect** card shows the
address, the Secret that holds the credentials, and a **.env** tab.

![The Connect card of the Ready MariaDB service shows the Secret reels-store-db-owner, the address on port 3306, TLS required, and a passed probe](../../images/tutorials/managed-mariadb-console-4-connect.jpg)

Connect from inside your Project, for example from a pod. With **Project
only** reachability, the address does not work from your laptop. TLS is
required, so turn on TLS in your client.

The service page also has actions to resize compute, expand storage online,
back up, and rotate credentials.

## Service properties

The finished service has these properties:

- **Engine**: MariaDB 11.8.9, tier **Dev**, single instance.
- **Credentials**: in the Kubernetes Secret `reels-store-db-owner` in your
  Project.
- **Address**: `<name>.<namespace>.svc:3306`, here
  `reels-store-db.<namespace>.svc:3306`, inside your Project only.
  `<namespace>` is `<organization>-<project>`.
- **TLS**: required. The CA certificate is in a Secret named on the
  **Connect** card.
- **Backups**: daily at 02:00 UTC, kept 7 days. On kube-dc.cloud, the first
  backup ran right after the service was **Ready**.

## What the service uses from your plan

The service uses these resources:

| Resource | Amount |
|---|---|
| CPU | 0.5 vCPU |
| Memory | 1 GiB |
| Storage | 10 GiB |
| Public IPv4 | 0 |

## Related tutorials

- [Create a managed PostgreSQL database in the console](managed-postgresql-console.md)
- [Restore a database backup in the console](restore-database-backup-console.md)
- [Deploy WordPress with a managed database from chat](../ai-agents/agent-wordpress.md)
- [MySQL and MariaDB](../../managed-services-mysql-mariadb.md)
