---
title: Back up a database before a risky change
description: Ask an AI agent connected to Kube-DC to back up a managed PostgreSQL database before a migration. The agent waits until the backup completes and tells you until when you can restore it.
sidebar_position: 43
wrapperClassName: tutorial-page
---

# Back up a database before a risky change

This tutorial is for a Project member who uses an AI agent, such as Claude
Code, with the Kube-DC MCP server. After you read it, you can ask the agent
for a manual backup of a managed database before you change it.

The agent requests the backup, waits until it completes, and answers with its
name, its completion time, and the end of its recovery window. On
kube-dc.cloud, this took 1 minute 26 seconds.

## Before you start

You need the following:

- An agent connected to your Project. See
  [Connect Claude Code to your Project](../get-started/connect-claude-code.md).
- A managed PostgreSQL database in the Project. In this example, the database
  is `reels-orders-db` on the development plan. See
  [Create a managed PostgreSQL database in the console](../data-services/managed-postgresql-console.md).

## Ask for the backup

In your message, name the database and say what you want back. Send a
message like this one:

```text
I am about to run a risky migration on my database reels-orders-db.
Back it up first. Wait until the backup is complete, then answer in
three short lines: the backup, when it completed, and until when I
can restore it.
```

![The message that asks for a backup before a risky migration, typed into Claude Code](../../images/tutorials/agent-backup-before-change-1-prompt.jpg)

The agent requests the backup. A new backup does not appear in the list at
once, so the agent waits a minute and checks again.

## Read the answer

In this example, the agent answers with these facts:

- **Backup**: a manual backup of `reels-orders-db` with the status
  `Completed`.
- **Completed**: 2026-11-27 17:27:08 UTC.
- **Restorable until**: 2026-12-04 17:27:08 UTC. A restore creates a new
  service.

![The agent names the backup, its completion time, and the date until which it can be restored](../../images/tutorials/agent-backup-before-change-2-answer.jpg)

## Check the backup in the console

1. Go to **Managed services**.
2. Open `reels-orders-db`.
3. Open the **Backups** tab. The backup is in the history with the origin
   **Manual** and the status **Completed**.
4. Open the row of the backup. The row shows the recovery window.

![The Backup history lists a Manual backup with the status Completed](../../images/tutorials/agent-backup-before-change-3-backup-history.jpg)

![The opened backup row shows its recovery window](../../images/tutorials/agent-backup-before-change-4-recovery-window.jpg)

After the check, run your migration.

## Backup retention

On the development plan, the platform keeps a manual backup for 7 days, as it
does the scheduled backups. The development plan also makes a scheduled
backup every day at 02:00 UTC.

## Common problems

The following problems can occur:

- **The backup is not in the list.** It appears after some seconds. Ask the
  agent to wait until the status is `Completed`.
- **The Backups tab says "Restore: the plan does not offer this action".**
  This is the console restore into the same service, which the development
  plan does not offer. A restore from chat creates a new service from the
  backup, and that works on the development plan. See
  [Restore a database backup from chat](agent-restore-backup.md).
- **The restored service has other credentials.** It is a new service.
  Create access for it under **Users & access**, and point your app at the
  new Secret.
- **The backup does not have your latest changes.** A backup holds the data up
  to the moment it was made. Changes after that are not in a service restored
  from it. Make the backup right before the migration.

## Related tutorials

- [Restore a database backup from chat](agent-restore-backup.md)
- [Create a PostgreSQL database from chat](agent-create-postgres.md)
- [Create a managed PostgreSQL database in the console](../data-services/managed-postgresql-console.md)
- [Back up and restore managed services](../../managed-services-backup-restore.md)
