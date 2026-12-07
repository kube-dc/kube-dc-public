---
title: Create a managed ClickHouse database in the console
description: Create a managed ClickHouse service on the Dev plan in the Kube-DC console, then run an analytics query over HTTPS from the Project terminal.
sidebar_position: 62
wrapperClassName: tutorial-page
---

# Create a managed ClickHouse database in the console

This tutorial is for a Project member who needs an analytics database. After
you read it, you can create a managed ClickHouse service in the Kube-DC
console and query it over HTTPS.

You pick ClickHouse from the managed services catalog, choose the Dev plan,
name the service, and deploy it. TLS is required, the password is in a
Kubernetes Secret, and only your Project can reach the address. On
kube-dc.cloud, the service was ready 4 minutes 45 seconds after **Deploy**.

You need a Project with free CPU, memory, and storage in your plan for
0.5 vCPU, 2 GiB of memory, and 10 GiB of storage.

## Choose the size

1. In the console, open your Project.
2. In the managed services catalog, click **ClickHouse**. The **New managed
   service** dialog opens at step 2, **Size**.
3. Click the **Dev** card. The card states: 0.5 vCPU · 2 GiB, adjustable;
   backups daily at 02:00 UTC, 7-day retention; storage expandable to 50 GiB.
4. Click **Continue**.

![The Size step for ClickHouse 25.8.2 shows the Dev card with 0.5 vCPU and 2 GiB, the Production card marked Recommended, and the HA card](../../images/tutorials/managed-clickhouse-console-1-size.jpg)

## Name the service and set access

1. Enter a **Service name**, for example `reels-analytics`.
2. Under **Deliver credentials to**, keep **Kubernetes Secret**. The Secret
   is named `<name>-owner`, here `reels-analytics-owner`.
3. Under **Reachability**, keep **Project only**. Kube-DC allocates no public
   address.
4. Check the summary: ClickHouse 25.8.2, tier Dev, 0.5 vCPU · 2 GiB, 10 GiB
   storage, single replica, backups 7 days, network project only.
5. Click **Deploy reels-analytics**.

![The Name and access step shows Project only reachability, the summary with ClickHouse 25.8.2, the Secret reels-analytics-owner, and the Deploy reels-analytics button](../../images/tutorials/managed-clickhouse-console-2-name-and-access.jpg)

## Wait until the service is ready

To follow the status, open **Managed services**. The status goes from
**Provisioning** to **Ready**. Until then, the **Connect** card states that
no endpoint is reported yet.

![The Managed services list shows reels-analytics with ClickHouse 25.8.2 Provisioning, next to a MariaDB service that is Ready](../../images/tutorials/managed-clickhouse-console-3-services-list.jpg)

## Open the connection details

When the service is **Ready**, click its name. The **Connect** card has tabs
with ready-made commands: **clickhouse-client**, **HTTPS**, **Python**,
**Go**, and **.env**. It also names the host, the Secret with the
credentials, and the Secret with the CA certificate.

![The clickhouse-client tab of the Connect card shows the Secret reels-analytics-owner, TLS required, the host on port 9440, and a passed probe](../../images/tutorials/managed-clickhouse-console-4-connect.jpg)

![The HTTPS tab of the Connect card shows a curl command that reads the user and password from the Secret and trusts the service CA](../../images/tutorials/managed-clickhouse-console-5-connect-https.jpg)

## Run a query over HTTPS

Connect from inside your Project, for example from the Project terminal in
the console. With **Project only** reachability, the address does not work
from your laptop.

1. Open the Project terminal in the console.
2. Read the login, the HTTPS address, and the CA certificate from the Secret
   into variables. The commands do not print the password:

   ```bash
   g(){ kubectl get secret reels-analytics-owner -o jsonpath="{.data.$1}" | base64 -d; }
   export CH_USER=$(g username) CH_PASSWORD=$(g password) CH_URL=$(g httpsUrl)
   g 'ca\.crt' > ca.crt
   ```

3. Run a query over HTTPS. This example reads a test table `events` with
   five million rows:

   ```bash
   curl -s --cacert ca.crt \
    -u "$CH_USER:$CH_PASSWORD" "$CH_URL" -d "
   SELECT country, count() AS orders,
    round(sum(amount)) AS revenue
   FROM events GROUP BY country
   ORDER BY revenue DESC
   FORMAT PrettyCompact"
   ```

   The result lists the orders and the revenue for each country.

![The Project terminal shows the curl query and its result: five countries with one million orders each and the revenue for each country](../../images/tutorials/managed-clickhouse-console-6-query.jpg)

If `curl` reports that the certificate is not trusted, pass the CA file with
`--cacert`, as in the example.

## Service properties

The finished service has these properties:

- **Engine**: ClickHouse 25.8.2, tier **Dev**, single replica.
- **Credentials**: in the Kubernetes Secret `reels-analytics-owner` in your
  Project. Its keys include `username`, `password`, `host`, `port`,
  `httpsUrl`, `database`, and `ca.crt`.
- **Ports**: two TLS ports, inside your Project only. Port 9440 is for the
  native protocol (`clickhouse-client`), and port 8443 is for HTTPS. The
  service accepts TLS only.
- **Database**: the default database is `app`.
- **Backups**: daily at 02:00 UTC, kept 7 days. On kube-dc.cloud, the first
  backup started right after the service was **Ready**.

## What the service uses from your plan

The service uses these resources:

| Resource | Amount |
|---|---|
| CPU | 0.5 vCPU |
| Memory | 2 GiB |
| Storage | 10 GiB |
| Public IPv4 | 0 |

## Related tutorials

- [Create a managed PostgreSQL database in the console](managed-postgresql-console.md)
- [Create a managed MariaDB database in the console](managed-mariadb-console.md)
- [Open a shell for your Project in the browser](../get-started/project-shell-in-browser.md)
- [ClickHouse](../../managed-services-clickhouse.md)
