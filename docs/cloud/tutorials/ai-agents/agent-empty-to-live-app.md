---
title: Go from an empty Project to a live app in one conversation
description: Three prompts to an AI agent connected to Kube-DC create a Project, a managed PostgreSQL, and an app on HTTPS that reads the database credentials.
sidebar_position: 121
wrapperClassName: tutorial-page
---

# Go from an empty Project to a live app in one conversation

This tutorial is for an Organization Admin who uses an AI agent, such as Claude
Code, with the Kube-DC MCP server. After you read it, you can go from an empty
Project to a live app with a database in one conversation.

You send three prompts in a row. The first creates a Project. The second
creates a managed PostgreSQL and deploys an app on HTTPS that reads the
database credentials. The third checks the page. On kube-dc.cloud, the Project
was ready in about half a minute. The database and the app were ready about
seven minutes later.

## Before you start

You need the following:

- Claude Code connected to your Organization through the Kube-DC MCP server.
  See [Connect Claude Code to your Project](../get-started/connect-claude-code.md).
- Organization Admin access, to create Projects.
- An app image that reads a database from environment variables. This example
  uses the public demo `ghcr.io/kube-dc/reels-demo-app`. It reads
  `DATABASE_URL` and shows whether it can connect.

## Create the Project

Send a message like this one:

```text
Use only your Kube-DC tools, no kubectl; one curl is fine at the end. I am starting a side project. Create a new empty project called reels-launch and wait until it is ready. Reply in one line.
```

The agent creates the Project and waits until it is ready.

![Claude Code reports the empty Project reels-launch as created and ready, with the network 10.1.92.0/22](../../images/tutorials/agent-empty-to-live-app-1-project.jpg)

## Create the database and the app

Send a message like this one:

```text
In reels-launch, create a development PostgreSQL called launch-db (deleting it later should delete its data; I accept the price). Then deploy ghcr.io/kube-dc/reels-demo-app:<tag> as launch-app on port 8080, reading the database credentials from its Secret, with an HTTPS address. Wait until both are ready. Never print passwords.
```

Replace `<tag>` with a tag of the image.

The agent creates the database, deploys the app, and checks the HTTPS address.

![Claude Code reports launch-db ready, launch-app deployed and reading launch-db-owner, and an HTTPS check that returned 200](../../images/tutorials/agent-empty-to-live-app-2-stack.jpg)

## Check the page

Send a message like this one:

```text
Open the app address with curl and tell me in two lines what the page says and the URL.
```

![The page reads Hello from Kube-DC.cloud, version 1.0, Connected: PostgreSQL 17.11](../../images/tutorials/agent-empty-to-live-app-3-page.jpg)

## Check the result

On kube-dc.cloud, the steps took the following times:

| Step | Result |
|---|---|
| Project ready | About 34 seconds after the prompt |
| Database and app ready | About 7 minutes, most of it for the database |
| Page | `Hello from Kube-DC.cloud` and `Connected: PostgreSQL 17.11` |

The page opens at `https://launch-app-<organization>-reels-launch.<domain>`,
where `<organization>` is your Organization name and `<domain>` is the domain
of your installation.

The app reads its credentials from the Secret of the database,
`launch-db-owner`. The `uri` key becomes `DATABASE_URL`. The agent prints no
secret values.

## Plan usage

The Project shares the pool of your Organization. The database uses the
development plan: 500m CPU, 1 GiB of memory, and 10 GiB of storage. The app pod
also uses the pool. No public IP is used.

## Troubleshooting

The common problems are these:

- **The agent wants to use kubectl**: say "use only your Kube-DC tools" so it
  stays on the MCP server and your permissions.
- **The database is not ready for minutes**: this is normal. The agent waits
  for it.

## Clean up

To delete the Project in the console, go to **Manage organization →
Projects → reels-launch** and click **Delete project**.

## Related tutorials

- [Create a Project for a client from chat](../get-started/agent-client-project.md)
- [Deploy an app with a database and HTTPS from chat](agent-app-db-https.md)
- [Your Project is its own network](../networking/project-own-network.md)
