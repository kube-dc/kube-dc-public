---
title: Restore a database backup in the console
description: Restore a retained backup of a managed PostgreSQL database into a new service from the Kube-DC console, also after the original database is deleted. Then create a login and check the rows.
sidebar_position: 65
wrapperClassName: tutorial-page
---

# Restore a database backup in the console

This tutorial is for a Project member who needs data back from a managed
database backup. After you read it, you can restore a backup into a new
service, create a login for it, and check the data.

You open **Managed services**, find the backup under **Project backups**, and
choose **Restore as new service**. The backup becomes a new managed database
with its own name and fresh credentials. This works also after the original
database is deleted. On kube-dc.cloud, the new PostgreSQL service was ready
5 minutes 25 seconds after **Start restore**.

You need these items:

- A Project with a retained backup of a managed database. The example uses a
  backup of `reels-orders-db`, a PostgreSQL 17.11 service on the development
  plan. The service was deleted after the backup.
- Free CPU, memory, and storage in your plan for the new service. In this
  example, 0.5 vCPU, 1 GiB of memory, and 10 GiB of storage.

## Find the backup

1. In the console, open your Project and go to **Managed services**. Under
   the list of services is **Project backups**: "Restore retained backups,
   including backups from deleted services."
2. Find the row of the backup.
3. Open **Actions** at the right end of the row.
4. Choose **Restore as new service**.

In a narrow window, the **Actions** column can be cut off. Widen the window,
or move to the button with the Tab key and press Enter.

![The Project backups table under Managed services lists each retained backup with its source service, backup ID, and engine, and highlights the reels-orders-db row](../../images/tutorials/restore-database-backup-console-1-backups.jpg)

## Set the target

In step 1, **Target**, the dialog fills in the fields from the source:

- **New service name**: `<source>-restored`, here `reels-orders-db-restored`.
- **Plan**: `postgresql-development · 17.11`.
- **Resources**: 500m CPU, 1Gi memory, and 10Gi storage.

1. Optional: change the name, plan, or resources.
2. Click **Review restore**.

![The Target step shows the name reels-orders-db-restored, the plan postgresql-development 17.11, the resources, and a note that the restore creates a separate service with fresh credentials and Retain deletion policy](../../images/tutorials/restore-database-backup-console-2-target.jpg)

## Start the restore

In step 2, **Review**, you choose the recovery point:

1. To restore the latest point, leave **Recovery time** empty. To restore the
   database as it was at a given second, enter a time inside the **Verified
   window** under the field.
2. Under **When**, keep the default start time.
3. Click **Start restore**.

![The Review step shows the restore from reels-orders-db into reels-orders-db-restored, the optional Recovery time field, the verified window, and the Start restore button](../../images/tutorials/restore-database-backup-console-3-review.jpg)

The dialog stays open and follows the restore operation: **Submitted**, then
**Running** with the phase of the new service, then **Succeeded**.

![The dialog shows "Restore operation: Running" with the restore target in phase Provisioning and the link Open restored service](../../images/tutorials/restore-database-backup-console-4-running.jpg)

The new service can show **Degraded** for under a minute during the restore.
It then goes back to **Provisioning**. Wait until the operation shows
**Succeeded** or **Failed**.

![The dialog shows "Succeeded. restored into reels-orders-db-restored"](../../images/tutorials/restore-database-backup-console-5-succeeded.jpg)

Click **Close**. The list shows the new service with the status **Ready**.

![The Managed services list shows reels-orders-db-restored with PostgreSQL 17.11 Ready, and Project backups already has a first backup of the restored service](../../images/tutorials/restore-database-backup-console-6-ready.jpg)

## Create a login

A restored service gets fresh credentials, and it starts without a Secret.
You can create access on the service page under **Users & access**. You can
also apply a ServiceBinding with the UID of the restored service.

1. In the Project terminal, read the UID of the restored service:

   ```bash
   kubectl get managedservice reels-orders-db-restored -o jsonpath='{.metadata.uid}'
   ```

2. Apply a ServiceBinding like this one:

   ```yaml
   apiVersion: services.kube-dc.com/v1alpha1
   kind: ServiceBinding
   metadata:
     name: reels-orders-db-restored-owner
   spec:
     serviceRef:
       name: reels-orders-db-restored
     serviceUID: <service-uid>
     role: owner
     consumer:
       kind: ServiceAccount
       name: default
       namespace: <organization>-<project>
     delivery:
       mode: DataPlaneLocalSecret
       secretName: reels-orders-db-restored-owner
   ```

   In this manifest:

   - `<service-uid>` is the UID from the previous step.
   - `<organization>-<project>` is the namespace of your Project.

The platform writes the Secret `reels-orders-db-restored-owner` some seconds
later. The service shows **Provisioning** for about a minute while it applies
the new login. Then it shows **Ready** again. The service page then has the
**Connect** card with this Secret.

![The page of reels-orders-db-restored shows Ready, PostgreSQL 17.11, Dev, the resources, and the Connect card with the Secret, TLS required, and the host](../../images/tutorials/restore-database-backup-console-7-service.jpg)

For more about logins after a restore, see
[PostgreSQL credentials](../../postgresql-credentials.md#after-a-restore).

## Check the data

Check the data with a one-off Job. The Job reads the connection string and
the CA certificate from the Secret, so it never prints the password.

1. Apply this Job:

   ```yaml
   apiVersion: batch/v1
   kind: Job
   metadata:
     name: reels-orders-db-restored-check
   spec:
     backoffLimit: 0
     template:
       spec:
         restartPolicy: Never
         containers:
           - name: job
             image: postgres:17-alpine
             command:
               - sh
               - -c
               - printf '%s' "$CA" > /tmp/ca.crt && PGSSLROOTCERT=/tmp/ca.crt psql "$URI" -c 'select * from orders order by 1'
             env:
               - name: URI
                 valueFrom: { secretKeyRef: { name: reels-orders-db-restored-owner, key: uri } }
               - name: CA
                 valueFrom: { secretKeyRef: { name: reels-orders-db-restored-owner, key: ca.crt } }
   ```

2. Read the output of the Job:

   ```bash
   kubectl logs job/reels-orders-db-restored-check
   ```

   In this example, the `orders` table has all 3 rows.

![The Project terminal shows the check Job log with the orders table and three rows: Anna 42.50, Marek 19.00, and Lena 73.20](../../images/tutorials/restore-database-backup-console-8-rows.jpg)

The connection string in the Secret checks the server certificate. If the Job
cannot verify it, write `ca.crt` from the Secret to a file and point
`PGSSLROOTCERT` at it, as the Job does.

## Restore behavior

A restore works as follows:

- **New service**: the restore creates a service with its own name, its own
  UID, and fresh credentials. It keeps the application database and its
  owner from the source.
- **Source and backup**: the restore does not change them. You can restore
  the same backup again.
- **Original database**: a restore never replaces it. Point your app at the
  new Secret after you confirm that the copy is the one you want.
- **Deletion policy**: the restored service starts with **Retain**, so it
  keeps its data when you delete it. To remove a copy for good, delete its
  bindings, set the deletion policy to **Delete**, and then delete the
  service.
- **Backups**: the restored service takes a first backup of its own right
  away.

## What the restore uses from your plan

The restored service uses these resources:

| Resource | Amount |
|---|---|
| CPU | 0.5 vCPU |
| Memory | 1 GiB |
| Storage | 10 GiB |
| Public IPv4 | 0 |

The restored service counts as one more service of its plan in the Project.
The check Job uses a pod for some seconds.

## Related tutorials

- [Back up a database before a risky change](../ai-agents/agent-backup-before-change.md)
- [Restore a database backup from chat](../ai-agents/agent-restore-backup.md)
- [Create a managed PostgreSQL database in the console](managed-postgresql-console.md)
- [Back up and restore managed services](../../managed-services-backup-restore.md)
