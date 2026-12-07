---
title: Run WordPress with a managed database
description: Run WordPress with a managed MariaDB from two manifests. A ServiceBinding delivers the database credentials to a Secret, and WordPress runs as an Application with a volume and an HTTPS address.
sidebar_position: 116
wrapperClassName: tutorial-page
---

# Run WordPress with a managed database

This tutorial is for a Project member who wants to run WordPress. After you
read it, you can run WordPress with a managed MariaDB database from two
manifests.

The first manifest creates a managed MariaDB and a ServiceBinding. The
ServiceBinding delivers the owner credentials of the database to a Secret.
The second manifest runs WordPress as an Application that reads that Secret,
keeps its files on a volume, and gets an HTTPS address. On kube-dc.cloud, the
database was Ready about 7.5 minutes after `kubectl apply`. WordPress was
Ready 40 seconds after its own apply.

For the full guide, with the WP-CLI install job and file backups, see
[Deploy a full WordPress stack](../../deploy-wordpress-stack.md).

## Before you start

You need the following:

- A Project with room for the database and WordPress:
  - Database: 500m CPU, 1 GiB of memory, and 10 GiB of storage.
  - WordPress: 1 CPU, 768 MiB of memory, and a 10 GiB volume.
- `kubectl` for the Project: open your Project and click
  **Open project console**.

Give the database a name that is different from the name of the app. This
example uses `reels-wp-db` and `reels-wp`.

## Create the database

1. Save the database and its binding as `db.yaml`:

   ```yaml
   apiVersion: services.kube-dc.com/v1alpha1
   kind: ManagedService
   metadata:
     name: reels-wp-db
   spec:
     classRef: {name: mariadb}
     planRef: {name: mariadb-development}
     placement: {mode: ProviderShared}
     connectivity: {classRef: {name: tenant-native}}
     compute: {cpu: 500m, memory: 1Gi}
     storage: {size: 10Gi}
     parameters: {database: wordpress}
     deletionPolicy: Delete
   ---
   apiVersion: services.kube-dc.com/v1alpha1
   kind: ServiceBinding
   metadata:
     name: reels-wp-db-password
   spec:
     serviceRef: {name: reels-wp-db}
     role: owner
     consumer: {kind: ServiceAccount, name: default}
     delivery: {secretName: reels-wp-db-password}
   ```

2. Apply the file with this command:

   ```bash
   kubectl apply -f db.yaml
   ```

   ![kubectl apply reports that the managedservice reels-wp-db and the servicebinding reels-wp-db-password are created](../../images/tutorials/wordpress-step-by-step-1-database.jpg)

3. Wait until the database is Ready.

   ![The Project console shows that the database is ready](../../images/tutorials/wordpress-step-by-step-2-db-ready.jpg)

## Deploy WordPress

1. Save the WordPress Application as `wp.yaml`:

   ```yaml
   apiVersion: apps.kube-dc.com/v1alpha1
   kind: Application
   metadata:
     name: reels-wp
   spec:
     source:
       image: {reference: "wordpress:6.8-apache"}
     run:
       port: 80
       healthPath: /wp-includes/images/blank.gif
       resources: {cpu: "1", memory: 768Mi}
       volume: {path: /var/www/html, size: 10Gi, storageClass: rbd-vm}
       env:
         - {name: WORDPRESS_DB_HOST, secretKeyRef: {name: reels-wp-db-password, key: host}}
         - {name: WORDPRESS_DB_USER, secretKeyRef: {name: reels-wp-db-password, key: username}}
         - {name: WORDPRESS_DB_PASSWORD, secretKeyRef: {name: reels-wp-db-password, key: password}}
         - {name: WORDPRESS_DB_NAME, secretKeyRef: {name: reels-wp-db-password, key: database}}
         - name: WORDPRESS_CONFIG_EXTRA
           value: "define('MYSQL_CLIENT_FLAGS', MYSQLI_CLIENT_SSL | MYSQLI_CLIENT_SSL_DONT_VERIFY_SERVER_CERT);"
     deletionPolicy: {volume: Delete}
   ```

   The managed MariaDB accepts TLS connections only. `WORDPRESS_CONFIG_EXTRA`
   makes WordPress connect with TLS.

2. Apply the file, wait for the app, and print its address:

   ```bash
   kubectl apply -f wp.yaml
   kubectl wait --for=condition=Ready app/reels-wp --timeout=10m
   kubectl get app reels-wp -o jsonpath='{.status.url}'; echo
   ```

   The address has the form `https://reels-wp-<organization>-<project>.<domain>`.
   `<organization>` and `<project>` are the names of your Organization and
   Project, and `<domain>` is the domain of your Kube-DC installation. The
   address uses HTTPS and no public IP.

   ![kubectl wait reports that the condition is met for reels-wp, and the URL of the app follows](../../images/tutorials/wordpress-step-by-step-3-app-ready.jpg)

## Finish the setup at once

The address opens the setup screen of WordPress. Until you finish the setup,
anyone who opens the address can finish it. Finish it immediately, or install
WordPress without the screen with WP-CLI in a Job. See
[Deploy a full WordPress stack](../../deploy-wordpress-stack.md#step-3-install-wordpress).

![The WordPress setup screen on the HTTPS address of the app](../../images/tutorials/wordpress-step-by-step-4-setup.jpg)

## Resource use

The stack uses these resources from your pool:

- **Database**: 500m CPU, 1 GiB of memory, and 10 GiB of storage.
- **WordPress**: 1 CPU, 768 MiB of memory, and a 10 GiB volume.
- **Public IPv4**: none.

The platform backs up the database every day.

## Clean up

To delete the app and the database, run these commands:

```bash
kubectl delete app reels-wp
kubectl annotate managedservice reels-wp-db services.kube-dc.com/confirm-delete=reels-wp-db
kubectl delete managedservice reels-wp-db
```

## Related pages

- [Deploy WordPress with a managed database from chat](../ai-agents/agent-wordpress.md)
- [Create a managed MariaDB database in the console](../data-services/managed-mariadb-console.md)
- [Restore a database backup in the console](../data-services/restore-database-backup-console.md)
- [Deploy a full WordPress stack](../../deploy-wordpress-stack.md)
