---
title: Move a Docker Compose app to Kube-DC with your agent
description: Ask an AI agent connected to Kube-DC to move a Docker Compose app. The database becomes a managed PostgreSQL, and the web service becomes an app on HTTPS.
sidebar_position: 127
wrapperClassName: tutorial-page
---

# Move a Docker Compose app to Kube-DC with your agent

This tutorial is for a Project member who uses an AI agent, such as Claude
Code, with the Kube-DC MCP server. After you read it, you can move an app from
a `docker-compose.yml` file to Kube-DC with one prompt.

The agent maps the database service to a managed PostgreSQL and the web service
to an app on HTTPS. The app reads `DATABASE_URL` from the Secret of the
database, with the database CA mounted for TLS. On kube-dc.cloud, both were
ready about 6.5 minutes after the prompt.

## Before you start

You need the following:

- Claude Code connected to your Project through the Kube-DC MCP server. See
  [Connect Claude Code to your Project](../get-started/connect-claude-code.md).
- The compose file in the folder where you run Claude Code.
- Images that the agent can pull from a registry. This example uses
  `ghcr.io/kube-dc/reels-demo-app`.

## Compose file

This example uses the following compose file, with the password in the file:

```yaml
services:
  web:
    image: ghcr.io/kube-dc/reels-demo-app:<tag>
    ports: ["8080:8080"]
    environment:
      DATABASE_URL: postgres://app:secret@db:5432/app
    depends_on: [db]
  db:
    image: postgres:17
    environment:
      POSTGRES_USER: app
      POSTGRES_PASSWORD: secret
      POSTGRES_DB: app
    volumes: [dbdata:/var/lib/postgresql/data]
volumes:
  dbdata: {}
```

In the file, `<tag>` is a tag of the image.

![The docker-compose.yml file has the services web and db, with the password in the file](../../images/tutorials/agent-compose-to-kube-dc-1-compose.jpg)

## Ask the agent

Send a message like this one:

```text
Use only your Kube-DC tools, no kubectl, docker or other shell commands; reading files and one curl at the end are fine. Move the app in docker-compose.yml to Kube-DC: run the database as a development managed PostgreSQL called reels-compose-db (deleting it later should delete its data; I accept the price), and the web service as an app called reels-compose-web on HTTPS, reading the database credentials from the database Secret instead of the password in the file. Wait until both are ready. Never print passwords. Then curl the address and finish with three short lines: what you mapped to what, and what the page says.
```

The agent ends with a summary. In this example, the page reads
`Connected: PostgreSQL 17.11`.

![The summary of the agent maps db to a managed PostgreSQL and web to an app on HTTPS with DATABASE_URL from the Secret, and the page is connected to PostgreSQL 17.11](../../images/tutorials/agent-compose-to-kube-dc-2-mapped.jpg)

## Compose to Kube-DC mapping

The agent maps the compose file as follows:

| Compose | Kube-DC |
|---|---|
| `db` (`postgres:17`, volume, password in the file) | Managed PostgreSQL `reels-compose-db`, development plan, with backups by the platform |
| `web` (`ports: 8080`) | App `reels-compose-web` on `https://reels-compose-web-<organization>-<project>.<domain>`, with no public IP |
| `DATABASE_URL` with the password | The `uri` key of the Secret `reels-compose-db-owner`, plus the database CA for TLS |

In the address, `<organization>` and `<project>` are your Organization and
Project names, and `<domain>` is the domain of your installation.

## Troubleshooting

The common problems are these:

- **The agent uses `docker` or `kubectl`**: say "use only your Kube-DC tools"
  in the prompt.
- **Services call each other by Compose name, such as `db:5432`**: the agent
  replaces those names with the address of the managed service from its Secret.
  Other names become Services in the Project.
- **The move takes minutes**: the managed database and the HTTPS certificate
  account for most of the time.

## Clean up

Ask the agent to delete the app and the database. To delete them with kubectl,
run these commands:

```bash
kubectl delete app reels-compose-web
kubectl annotate managedservice reels-compose-db services.kube-dc.com/confirm-delete=reels-compose-db
kubectl delete managedservice reels-compose-db
```

## Related tutorials

- [Go from an empty Project to a live app in one conversation](agent-empty-to-live-app.md)
- [Deploy an app with a database and HTTPS from chat](agent-app-db-https.md)
