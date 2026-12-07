---
title: Make a staging copy of production from one prompt
description: Ask an AI agent connected to Kube-DC to restore the latest production backup into a new database and deploy the same image next to it. Production does not change.
sidebar_position: 136
wrapperClassName: tutorial-page
---

# Make a staging copy of production from one prompt

This tutorial is for a Project member who uses an AI agent, such as Claude
Code, with the Kube-DC MCP server. After you read it, you can make a staging
copy of a production app and its PostgreSQL database with one prompt.

In this example, production runs as the app `reels-prod-app` with the managed
PostgreSQL `reels-prod-db`. The agent restores the latest backup into a new
database, `reels-stg-db`. It deploys the same image as `reels-stg-app` on its
own HTTPS address, with the credentials of the new database. Then it confirms
that production did not change. On kube-dc.cloud, this took about 7 minutes.

## Before you start

You need the following:

- Claude Code connected to your Project through the Kube-DC MCP server. See
  [Connect Claude Code to your Project](../get-started/connect-claude-code.md).
- A production database with at least one completed backup. See
  [Back up a database before a risky change](agent-backup-before-change.md).

## Ask for the staging copy

Send a message like this one:

```text
Use only your Kube-DC tools, no kubectl or other shell commands; one curl per address at the end is fine. Make a staging copy of production (reels-prod-app with its database reels-prod-db): restore the latest reels-prod-db backup into a new database reels-stg-db (deleting it later should delete its data; I accept the price), and deploy the same image as reels-stg-app on its own HTTPS address, reading reels-stg-db's credentials. Production must not change. Wait until staging is ready, then curl both addresses and answer in three short lines. Never print passwords.
```

The agent restores the backup while production keeps running.

![The agent restores the backup into reels-stg-db while production keeps running](../../images/tutorials/agent-staging-copy-1-restoring.jpg)

The agent then checks both addresses. In this example, production answers with
HTTP 200 on the same image and release 1. Staging answers with HTTP 200 on its
own address, restored from the 17:57 backup.

![Production is unchanged with HTTP 200, the same image, and release 1, and staging is live on its own address with HTTP 200](../../images/tutorials/agent-staging-copy-2-result.jpg)

## Check the result

The agent performs these steps:

| Step | Result |
|---|---|
| Restore the latest backup into `reels-stg-db` | A separate managed service. The production database is untouched. |
| Deletion policy | The restored service defaults to **Retain**. The agent sets **Delete**, as asked. |
| Credentials | The agent adds an owner binding, so the app gets `reels-stg-db-owner`. |
| `reels-stg-app` | Same image, own HTTPS address, and no public IP |
| Total time on kube-dc.cloud | About 7 minutes |

## Clean up

Delete the staging app and database when you are done. You pay only while they
run. With `deletionPolicy: Delete`, the database also needs the confirmation
annotation. To delete both, run these commands:

```bash
kubectl delete app reels-stg-app
kubectl annotate managedservice reels-stg-db services.kube-dc.com/confirm-delete=reels-stg-db
kubectl delete managedservice reels-stg-db
```

## Related tutorials

- [Restore a database backup from chat](agent-restore-backup.md)
- [Back up a database before a risky change](agent-backup-before-change.md)
- [Get a preview address for every pull request](../apps/pr-previews.md)
