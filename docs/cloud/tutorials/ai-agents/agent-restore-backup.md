---
title: Restore a database backup from chat
description: Ask an AI agent connected to Kube-DC to restore a backup of a managed PostgreSQL database into a new database and count the rows. The original database does not change.
sidebar_position: 46
wrapperClassName: tutorial-page
---

# Restore a database backup from chat

This tutorial is for a Project member who uses an AI agent, such as Claude
Code, with the Kube-DC MCP server. After you read it, you can ask the agent
to restore a backup into a new database and prove that the data is there.

The agent restores the backup into a new managed database and waits until it
is ready. Then it creates a login and counts the rows with a one-off job. The
original database does not change. On kube-dc.cloud, this took 9 minutes.

## Before you start

You need the following:

- An agent connected to your Project. See
  [Connect Claude Code to your Project](../get-started/connect-claude-code.md).
- A managed PostgreSQL database with a completed backup. In this example, the
  database is `reels-orders-db` on the development plan. Its manual backup
  comes from
  [Back up a database before a risky change](agent-backup-before-change.md).
- Room in your pool for a second database while the copy exists.

## Ask for the restore

In your message, name the database, the new name, and the proof you want. Send
a message like this one:

```text
Restore yesterday's manual backup of my database reels-orders-db
into a new database, reels-orders-copy. Go ahead without a quote.
Wait until it is ready. A restored database has no login secret
yet: create a ServiceBinding reels-orders-copy-owner with the owner
role, like the one reels-orders-db has. Then count the rows in its
orders table with a one-off job. Answer in three short lines: the
new database, the backup you restored, and the row count.
```

![The message that asks to restore the backup into a new database, typed into Claude Code](../../images/tutorials/agent-restore-backup-1-prompt.jpg)

## Wait for the restore

The agent finds the backup and starts the restore. A restore creates a new
service, so it takes a few minutes. On kube-dc.cloud, the copy was ready about
six minutes after the message.

![The restore is in progress and the agent keeps waiting](../../images/tutorials/agent-restore-backup-2-waiting.jpg)

A restored database starts without a login. The agent creates a
ServiceBinding with the owner role, and the platform writes the Secret
`reels-orders-copy-owner`.

Then the agent counts the rows with a one-off job. The connection checks the
database certificate, so the job mounts `ca.crt` from the same Secret.

## Read the answer

In this example, the agent answers with these facts:

- **New database**: `reels-orders-copy`, PostgreSQL 17.11, Ready, with the
  ServiceBinding `reels-orders-copy-owner` (role `owner`) and its login
  secret.
- **Backup restored**: the only manual backup of `reels-orders-db`, completed
  on 2026-11-27 at 17:27 UTC.
- **Row count**: the `orders` table has 3 rows. A one-off job counted them
  over a TLS connection with full certificate checks.

![The agent names the new database, the backup, and the row count](../../images/tutorials/agent-restore-backup-3-answer.jpg)

## Check the copy in the console

1. Go to **Managed services**.
2. Open `reels-orders-copy`. The copy is Ready and has its own Secret.

![The console shows reels-orders-copy Ready, with the Secret reels-orders-copy-owner](../../images/tutorials/agent-restore-backup-4-console.jpg)

## Resources used

The restore uses the following from your plan:

- **Copy**: a second database on the development plan, with 0.5 CPU, 1 GiB of
  memory, and 10 GiB of storage. It uses them while you keep it.
- **One-off job**: a pod for some seconds.

## Common problems

The following problems can occur:

- **The restored database has no login.** It is a new service, and it starts
  with no Secret. Ask the agent to create a ServiceBinding with the owner
  role, as the example message does. You can also create access in the
  console under **Users & access**. See
  [After a restore](../../postgresql-credentials.md#after-a-restore).
- **The job cannot verify the database certificate.** The connection string
  in the Secret uses `sslmode=verify-full`. Mount the `ca.crt` key of the
  Secret as a file and point `PGSSLROOTCERT` at it.
- **The copy stays after you delete it.** By default, a restored service
  keeps its data on delete. When you no longer need the copy, set its
  deletion policy to delete.
- **Your app still uses the old database.** A restore does not replace the
  original. Point your app at the new Secret when you are sure that the copy
  is the one you want.

## Related tutorials

- [Back up a database before a risky change](agent-backup-before-change.md)
- [Restore a database backup in the console](../data-services/restore-database-backup-console.md)
- [Back up and restore managed services](../../managed-services-backup-restore.md)
