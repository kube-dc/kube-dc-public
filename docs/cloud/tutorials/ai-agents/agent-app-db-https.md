---
title: Deploy an app with a database and HTTPS from chat
description: Ask an AI agent connected to Kube-DC for an app with a managed PostgreSQL database and an HTTPS address in one message. The agent never reads the database password.
sidebar_position: 37
wrapperClassName: tutorial-page
---

# Deploy an app with a database and HTTPS from chat

This tutorial is for a Project member who uses an AI agent, such as Claude
Code, with the Kube-DC MCP server. After you read it, you can ask the agent
for an app, a managed PostgreSQL database, and an HTTPS address in one
message.

The example app is Miniflux, a feed reader. On kube-dc.cloud, the agent
answered 7 minutes 8 seconds after the message. Most of that time was the
creation of the database.

## Before you start

You need the following:

- An agent connected to your Project. See
  [Connect Claude Code to your Project](../get-started/connect-claude-code.md).
- Room in your plan for one small database and one pod. If you are not sure,
  ask the agent first. See
  [Check what is left in your pool from chat](agent-whats-left-in-pool.md).

## Ask for the app

In your message, name the image and the port, and say what the app needs from
the database. Also say what you want back. Send a message like this one:

```text
Deploy Miniflux, a feed reader, as reels-rss: image miniflux/miniflux:latest, port 8080, with a new managed PostgreSQL database (development plan; delete its data when the database is deleted) and an HTTPS address. Use a plain Deployment: it reads DATABASE_URL, needs RUN_MIGRATIONS=1 and the database CA mounted as a file (PGSSLROOTCERT). Go ahead without a quote. Wait until the page is live, then answer in three short lines: the URL, the database, and where the password is.
```

![The message to deploy Miniflux with a managed PostgreSQL database and an HTTPS address, typed into Claude Code](../../images/tutorials/agent-app-db-https-1-prompt.jpg)

## Wait for the database

The agent creates the managed database and waits until it is ready. On
kube-dc.cloud, this took a little under six minutes.

![The agent waits for the managed database to be created](../../images/tutorials/agent-app-db-https-2-database-creating.jpg)

## Deploy the app

The agent deploys the app. The database credentials stay in the Secret
`<name>-owner`, where `<name>` is the database name. The Deployment only
references them. In this example,
the Deployment contains this part:

```yaml
env:
  - name: DATABASE_URL
    valueFrom:
      secretKeyRef: { name: reels-rss-db-owner, key: uri }
  - name: RUN_MIGRATIONS
    value: "1"
  - name: PGSSLROOTCERT
    value: /db-ca/ca.crt
volumeMounts:
  - { name: db-ca, mountPath: /db-ca, readOnly: true }
# ...
volumes:
  - name: db-ca
    secret:
      secretName: reels-rss-db-owner
      items: [{ key: ca.crt, path: ca.crt }]
```

## Publish the app over HTTPS

The agent publishes the app through the shared gateway. It creates a
ClusterIP Service with the annotation
`service.nlb.kube-dc.com/expose-route: https`. The platform gives the Service
a hostname and a certificate. The agent waits for the certificate, then
answers.

![The agent answers with the URL, the database, and the Secret that holds the password](../../images/tutorials/agent-app-db-https-3-answer.jpg)

## Check the result

In this example, the agent reports the following:

- **URL**: `https://reels-rss-<organization>-<project>.<domain>`. It
  returns 200, and `/healthcheck` returns OK.
- **Database**: managed PostgreSQL 17 `reels-rss-db` on the development plan,
  with the database `miniflux`. Its data is deleted with it. All 135
  migrations are applied.
- **Password**: in the Secret `reels-rss-db-owner`, key `password`, in the
  namespace of the Project. The agent did not read or print it.

In the URL, `<organization>` and `<project>` are the names of your
Organization and Project. `<domain>` is the domain of your Kube-DC
installation, for example `kube-dc.cloud`.

The agent also reports that nobody can sign in to Miniflux yet, because no
admin account exists. To create one, set `CREATE_ADMIN=1` with
`ADMIN_USERNAME` and `ADMIN_PASSWORD` on the Deployment.

The address answers over HTTPS with a certificate that the platform issued:

![The Miniflux sign-in page on its HTTPS address](../../images/tutorials/agent-app-db-https-4-live-page.jpg)

## Resources used

The app and the database use the following from your plan:

- **Database**: on the development plan, 0.5 CPU, 1 GiB of memory, and
  10 GiB of storage.
- **App**: one pod. It sets no requests or limits, so the defaults of the
  Project apply. In this example, the limit is 500m CPU and 512 MiB of
  memory. See [Requests and limits](../kubernetes-tips/requests-vs-limits.md).
- **Public IPv4**: none. The hostname goes through the shared gateway.

## Common problems

The following problems can occur:

- **The app cannot verify the database certificate.** The connection string
  in the Secret uses `sslmode=verify-full`. The platform's CA signs the
  certificate. Mount the `ca.crt` key of the Secret as a file and point
  `PGSSLROOTCERT` at it, as the example Deployment does. To get a mounted
  file, ask for a plain Deployment, as the example message does.
- **The agent stops and asks you to confirm a price.** A new database is a
  paid resource, so the agent asks first. The words "Go ahead without a
  quote" answer this in advance. To see the quote, leave them out.
- **The answer comes before the page is live.** The certificate takes a
  minute or two. Ask the agent to wait until the page is live, as the example
  message does.
- **The agent asks to read the Secret.** It does not need to, because the
  Deployment references the Secret by name and key.
- **You delete the database later.** With "delete its data when the database
  is deleted", the storage is deleted too. To keep the data, leave that out.

## Related tutorials

- [Create a PostgreSQL database from chat](agent-create-postgres.md)
- [Put an app on HTTPS without a public IP](../networking/https-hostname-no-public-ip.md)
- [Add environment variables and secrets to an app](../apps/app-env-and-secrets.md)
- [Deploy WordPress with a managed database from chat](agent-wordpress.md)
