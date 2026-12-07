---
title: Deploy WordPress with a managed database from chat
description: Ask an AI agent connected to Kube-DC for WordPress with a managed MariaDB database, a volume for uploads, and an HTTPS address in one message.
sidebar_position: 52
wrapperClassName: tutorial-page
---

# Deploy WordPress with a managed database from chat

This tutorial is for a Project member who uses an AI agent, such as Claude
Code, with the Kube-DC MCP server. After you read it, you can ask the agent
for a WordPress site with a managed database and an HTTPS address in one
message.

The agent reads the platform's WordPress guide, creates the database, and
deploys WordPress with the database Secret. Then it runs the installer. On
kube-dc.cloud, the agent answered 13 minutes 48 seconds after the message.
About eight of those minutes were the creation of the database.

## Before you start

You need the following:

- An agent connected to your Project. See
  [Connect Claude Code to your Project](../get-started/connect-claude-code.md).
- Room in your plan for one small database, one pod, and two 10 GiB volumes.
  If you are not sure, ask the agent first. See
  [Check what is left in your pool from chat](agent-whats-left-in-pool.md).

## Ask for WordPress

In your message, say what you want around WordPress: a database, a volume,
and an address. Also say how to name things and what you want back. Send a
message like this one:

```text
Deploy WordPress as reels-blog with a new managed MariaDB database, reels-blog-db (development plan; delete its data when the database is deleted), a volume for uploads and an HTTPS address. Follow the platform WordPress guide and name everything reels-blog-something. Go ahead without a quote. Wait until the page is live, then answer in three short lines: the URL, the database, and where the password is.
```

![The message that asks for WordPress with a managed MariaDB database, typed into Claude Code](../../images/tutorials/agent-wordpress-1-prompt.jpg)

## Wait for the database

The agent reads two guides that the MCP server includes,
`kube-dc://guide/wordpress` and `kube-dc://guide/web-stack`. Then it creates
the managed database. While it waits, it creates the uploads volume and a
Secret for the admin password. On kube-dc.cloud, the database was ready
8 minutes 10 seconds after the message.

![The agent waits for the managed database to be created](../../images/tutorials/agent-wordpress-2-database-creating.jpg)

## Deploy WordPress

The agent deploys WordPress. The database credentials stay in the Secret
`<name>-owner`, where `<name>` is the database name. The Deployment only
references them. In this example,
the Deployment contains this part:

```yaml
image: wordpress:6.8-apache
env:
  - name: WORDPRESS_DB_HOST
    valueFrom:
      secretKeyRef: { name: reels-blog-db-owner, key: host }
  - name: WORDPRESS_DB_USER
    valueFrom:
      secretKeyRef: { name: reels-blog-db-owner, key: username }
  - name: WORDPRESS_DB_PASSWORD
    valueFrom:
      secretKeyRef: { name: reels-blog-db-owner, key: password }
  - name: WORDPRESS_DB_NAME
    valueFrom:
      secretKeyRef: { name: reels-blog-db-owner, key: database }
volumeMounts:
  - { name: content, mountPath: /var/www/html }
```

The agent also sets `WORDPRESS_CONFIG_EXTRA`. With it, WordPress connects to
the database over TLS and treats requests from the gateway as HTTPS.

## Publish WordPress over HTTPS

The agent publishes WordPress through the shared gateway. It creates a
ClusterIP Service with the annotation
`service.nlb.kube-dc.com/expose-route: https`. The platform gives the Service
a hostname and a certificate.

![The database is ready, and the app and the HTTPS Service are deployed](../../images/tutorials/agent-wordpress-3-deployed.jpg)

## Run the installer

The agent runs the WordPress installer as a one-off job with the `run_job`
tool. The site then has a title and an admin account before anyone else opens
the install page. In this example, the first run ran out of PHP memory. The
agent passed a higher memory limit to `php` directly, and the third run
finished.

![The agent runs the installer again with a higher PHP memory limit](../../images/tutorials/agent-wordpress-4-installer-retry.jpg)

## Check the result

In this example, the agent reports the following:

- **URL**: `https://reels-blog-<organization>-<project>.<domain>` is
  live over HTTPS. The home page and the login page load.
- **Database**: `reels-blog-db`, a managed MariaDB on the development plan.
  Its data is deleted when the database is deleted.
- **Password**: the admin login (user `admin`) is in the Secret
  `reels-blog-admin`, key `password`. The database password is in the Secret
  `reels-blog-db-owner`.

In the URL, `<organization>` and `<project>` are the names of your
Organization and Project. `<domain>` is the domain of your Kube-DC
installation, for example `kube-dc.cloud`.

![The agent answers with the URL, the database, and the Secrets that hold the passwords](../../images/tutorials/agent-wordpress-5-answer.jpg)

The address answers over HTTPS with a certificate that the platform issued:

![The WordPress home page on its HTTPS address](../../images/tutorials/agent-wordpress-6-live-page.jpg)

The login page is there too. The answer names the Secret that holds the admin
password, not the password.

![The WordPress login page](../../images/tutorials/agent-wordpress-7-login-page.jpg)

## Resources used

The site uses the following from your plan:

- **Database**: managed MariaDB 11.8 on the development plan, with one
  instance and 10 GiB of storage.
- **WordPress**: one pod. It requests 200m CPU and 256 MiB of memory, with
  limits of 1 CPU and 512 MiB.
- **Volume**: 10 GiB for `/var/www/html`, which holds themes, plugins, and
  uploads.
- **Public IPv4**: none. The hostname goes through the shared gateway.

## Common problems

The following problems can occur:

- **The agent stops and asks you to confirm a price.** A new database is a
  paid resource, so the agent asks first. The words "Go ahead without a
  quote" answer this in advance. To see the quote, leave them out.
- **The install page is open to anyone until the installer runs.** A fresh
  WordPress lets the first visitor create the admin account. Ask the agent to
  run the installer, or open the address yourself right away and finish the
  setup.
- **The installer job fails with a PHP memory error.** Ask the agent to pass
  a higher memory limit to `php` directly. The failed jobs stay in the
  Project. Ask the agent to delete them.
- **The answer comes before the page is live.** The certificate takes a
  minute or two. Ask the agent to wait until the page is live, as the example
  message does.
- **You delete the database later.** With "delete its data when the database
  is deleted", the storage is deleted too. To keep the data, leave that out.

## Related tutorials

- [Deploy an app with a database and HTTPS from chat](agent-app-db-https.md)
- [Run WordPress with a managed database](../apps/wordpress-step-by-step.md)
- [Put an app on HTTPS without a public IP](../networking/https-hostname-no-public-ip.md)
- [Back up a database before a risky change](agent-backup-before-change.md)
