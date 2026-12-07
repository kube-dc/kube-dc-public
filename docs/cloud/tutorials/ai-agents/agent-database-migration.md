---
title: Run a database migration from chat
description: Ask an AI agent connected to Kube-DC to run one SQL migration against a managed PostgreSQL database as a job. The job reads the connection from the database Secret, so the password stays out of the chat.
sidebar_position: 79
wrapperClassName: tutorial-page
---

# Run a database migration from chat

This tutorial is for a Project member who uses an AI agent, such as Claude
Code, with the Kube-DC MCP server. After you read it, you can ask the agent
to run a one-off SQL migration against a managed database.

The agent starts a job that runs your SQL with `psql`, waits for it, and
reads its log. The job takes the host, the user, and the password from the
Secret of the database. The password never appears in the chat. On
kube-dc.cloud, the answer came in under a minute.

## Before you start

You need the following:

- An agent connected to your Project. See
  [Connect Claude Code to your Project](../get-started/connect-claude-code.md).
- A managed PostgreSQL database in the Project. In this example, the database
  is `reels-crm-db`, with a table `customers` (`id`, `name`, `email`). See
  [Create a managed PostgreSQL database in the console](../data-services/managed-postgresql-console.md).
- The name of the Secret of the database. For a managed database, it is
  `<name>-owner`, where `<name>` is the database name. In this example, it is
  `reels-crm-db-owner`, with the keys `host`, `port`, `dbname`, `username`,
  and `password`.
- A little free CPU and memory in your pool. The job is one pod.

## Ask for the migration

In your message, name the database, the change, the job, and the image. Name
the Secret and its keys, and tell the agent not to read it. Ask it to list
the columns after the change, so that the log proves the result. Send a
message like this one:

```text
The customers table in the managed database reels-crm-db needs a new
text column, phone. Run that migration once, as a job named
reels-crm-migrate: the postgres:17-alpine image with psql. Take the
connection from the secret reels-crm-db-owner (keys host, port, dbname,
username, password), so the password stays out of this chat; do not
read the secret. In the same job, list the columns of the table after
the change. Wait for it to finish and read its log. Answer in exactly
three short lines and nothing else: the job and its state, the SQL it
ran, and the columns now.
```

![The message that asks for a one-off migration job that adds a phone column, typed into Claude Code](../../images/tutorials/agent-database-migration-1-prompt.jpg)

The agent starts the job and checks its state until it finishes.

![The job reels-crm-migrate runs, and the agent checks its state](../../images/tutorials/agent-database-migration-2-working.jpg)

## Read the answer

In this example, the agent answers with these lines:

```text
Job reels-crm-migrate: succeeded (finished 2026-11-28 08:28:07 UTC)
SQL: ALTER TABLE customers ADD COLUMN IF NOT EXISTS phone text;
Columns now: id integer, name text, email text, phone text
```

![The agent shows that the job succeeded, the ALTER TABLE statement, and the four columns](../../images/tutorials/agent-database-migration-3-answer.jpg)

The agent sends the platform the image `postgres:17-alpine`, a `psql`
command, and five variables. The variables are `PGHOST`, `PGPORT`,
`PGDATABASE`, `PGUSER`, and `PGPASSWORD`. Each one points at one key of the
Secret `reels-crm-db-owner`. The values are filled in inside the pod, and the
agent never receives them.

With `IF NOT EXISTS`, the statement is safe to run twice. A second run changes
nothing.

## Check the job in the console

1. Open **Jobs**.
2. Under **Runs**, type the job name in the filter. The run shows 1/1 and
   Completed.
3. Open the run. It shows the image and its pod, with the status Succeeded.
4. Open the log of the pod. It shows the statement, the reply of PostgreSQL,
   and the columns after the change.

![Under Runs, reels-crm-migrate shows 1/1 and Completed](../../images/tutorials/agent-database-migration-4-run.jpg)

![The run details show completions 1/1, the image postgres:17-alpine, and one pod Succeeded](../../images/tutorials/agent-database-migration-5-details.jpg)

![The pod log shows ALTER TABLE customers ADD COLUMN IF NOT EXISTS phone text, then the four columns](../../images/tutorials/agent-database-migration-6-log.jpg)

## Resources used

The job is one pod. It uses CPU and memory from your pool while it runs, a
few seconds in this example, and nothing after. The platform removes a
finished job a day later, so you do not need to clean up.

## Common problems

The following problems can occur:

- **The agent reads the log too early.** A new job first pulls its image. Ask
  the agent to wait for the job to finish, as the example message does.
- **The job fails with a connection error.** Check the name and the keys of
  the Secret. Ask the agent to list the secrets of the Project. It gets key
  names only, never values.
- **You want the migration on every deploy, not once.** Use the release
  command of the app. It runs once with each new version, before that version
  gets traffic. See
  [Release commands, workers, and cron jobs](../../app-jobs-and-workers.md).
- **The change is risky.** Back up the database first. See
  [Back up a database before a risky change](agent-backup-before-change.md).

## Related tutorials

- [Schedule a nightly job from chat](agent-nightly-job.md)
- [Back up a database before a risky change](agent-backup-before-change.md)
- [Add a secret to an app without pasting it in chat](agent-secret-no-paste.md)
