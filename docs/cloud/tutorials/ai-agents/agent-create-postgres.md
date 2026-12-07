---
title: Create a PostgreSQL database from chat
description: Ask an AI agent connected to Kube-DC to create a managed PostgreSQL database on the development plan, wait until it is ready, and tell you how an app connects to it.
sidebar_position: 4
wrapperClassName: tutorial-page
---

# Create a PostgreSQL database from chat

This tutorial is for a Project member who uses an AI agent, such as Claude
Code, with the Kube-DC MCP server. After you read it, you can ask the agent
for a managed PostgreSQL database and learn how an app connects to it.

The agent picks the plan, creates a managed service, and waits until it is
ready. On kube-dc.cloud, the agent reported the database ready 5 minutes 42
seconds after the message.

## Before you start

You need the following:

- An agent connected to your Project at the full Project address, not the
  read-only address. Creating a database is a change. See
  [Connect Claude Code to your Project](../get-started/connect-claude-code.md).
- Free resources in your plan for 0.5 vCPU, 1 GiB of memory, and 10 GiB of
  storage.

## Ask for the database

In your message, give the name, the plan, and what happens to the data when
the database is deleted. Send a message like this one:

```text
Create a new, separate small PostgreSQL database called reels-db in my project, next to the existing ones. Development plan; if it is deleted later, delete its data too. Show me the plan and the price if there is one; if no quote is available, go ahead without it, I accept that. Then create it and wait until it is ready.
```

Use your own name. To keep the data after the database is deleted, leave out
the part about deleting the data.

![Claude Code with the prompt to create a separate small PostgreSQL database called reels-db on the development plan](../../images/tutorials/agent-create-postgres-1-prompt.jpg)

## Wait for the database

The agent checks what already exists, asks for a price quote, and creates the
service. In this example, it finds an existing PostgreSQL service, `reels-pg`,
and leaves it as it is. No quote comes back, so the agent continues, as the
message allows. Then it waits in the background until the database is ready.

![The agent notes that reels-pg already exists, reports that no price quote came back, and waits for background work](../../images/tutorials/agent-create-postgres-2-creating.jpg)

## Read the report

The agent reports the result. In this example, the report contains these
facts:

- **Status**: `reels-db` is **Ready**.
- **Plan**: `postgresql-development`, a single PostgreSQL 17.11 node with
  0.5 CPU, 1 GiB of memory, and 10 GiB of storage. It is not highly
  available, so it suits development and low-traffic use.
- **Deletion policy**: `Delete`, so its data and storage go with it.
- **Endpoints**: a read-write address and a read-only address on port 5432.
  They are reachable only inside the cluster.

![The agent reports reels-db Ready on the postgresql-development plan with deletion policy Delete and two endpoints on port 5432](../../images/tutorials/agent-create-postgres-3-ready.jpg)

## Ask how an app connects

Send a message like this one:

```text
How does an app in my project connect to it? Two short lines, no secret values.
```

The agent tells you to point the app at the read-write address and to load the
login from the Secret `reels-db-owner` as environment variables. The address
has this form:

```text
<service>-rw.<organization>-<project>.svc:5432
```

In this address, `<service>` is the generated service name, and
`<organization>-<project>` is the namespace of your Project. For read-only
queries, use the `-ro` host instead.

![The agent answers to point the app at the read-write endpoint on port 5432 and to load the login from the Secret reels-db-owner](../../images/tutorials/agent-create-postgres-4-how-to-connect.jpg)

## Result

You get the following:

- A managed PostgreSQL 17.11 database on the `postgresql-development` plan,
  with the status **Ready**.
- The login in the Kubernetes Secret `<name>-owner`, here `reels-db-owner`.
- A read-write address and a read-only address on port 5432, reachable only
  inside your Project. The host name is generated. Copy it from the agent's
  answer or from the service's **Connect** card in the console.

The database uses these resources from your plan:

| Resource | Amount |
|---|---|
| CPU | 0.5 vCPU |
| Memory | 1 GiB |
| Storage | 10 GiB |
| Public IPv4 | 0 |

## Common problems

The following problems can occur:

- **The agent shows no price.** The agent continues without a quote only if
  your message allows it. The console says: "Storage is assigned during
  placement. You can order without an upfront quote. Measured usage and any
  management fee are billed at your organization's rates." If you do not want
  an order without a quote, say so in the message.
- **You cannot connect from your computer.** The address works only inside
  your Project. Connect from a pod in the Project.

## Related tutorials

- [Give an agent read-only access](agent-read-only-mode.md)
- [Find and fix a failing pod from chat](agent-debug-pod.md)
- [Create a managed PostgreSQL database in the console](../data-services/managed-postgresql-console.md)
