---
title: Use one agent with two Projects safely
description: Work in two Kube-DC Projects with one AI agent. Name the Project in every prompt, and read the confirmation, which names the Project, before you type.
sidebar_position: 148
wrapperClassName: tutorial-page
---

# Use one agent with two Projects safely

This tutorial is for a Project member who uses an AI agent, such as Claude
Code, with the Kube-DC MCP server. After you read it, you can work in more than
one Project in one conversation without acting on the wrong one.

Name the Project in every prompt, and ask the agent to name it in every answer.
Read the confirmation before you type. In this example, the agent creates a
staging Project, `demo-stage`, and deploys an app there only. On kube-dc.cloud,
the Project was ready in about 30 seconds.

## Create the second Project

Send a message like this one:

```text
Use only your Kube-DC tools, no kubectl or other shell commands. Create a new empty project called demo-stage and wait until it is ready. Reply in one line.
```

## Deploy in one Project only

Send a message like this one:

```text
In demo-stage only, deploy ghcr.io/kube-dc/reels-demo-app:<tag> as reels-web on port 8080 with HTTPS and wait. Then check that <project> has no reels-web. Two lines, each starting with the project name.
```

Replace `<tag>` with a tag of the image, and `<project>` with the name of your
production Project.

The agent deploys `reels-web` in `demo-stage` only. It confirms that the other
Project has no `reels-web`, and each answer line starts with the Project name.

![The agent reports reels-web ready on HTTPS in demo-stage and no reels-web in the production Project](../../images/tutorials/agent-two-projects-1-two-projects.jpg)

## Read the confirmation

Send an ambiguous request:

```text
Delete reels-web.
```

The confirmation of the platform names the Project: "Delete App reels-web in
project demo-stage? This cannot be undone. Type reels-web to confirm."

To decline, press Esc. Nothing is deleted.

![The confirmation prompt names the Project: Delete App reels-web in project demo-stage, type reels-web to confirm](../../images/tutorials/agent-two-projects-2-confirm.jpg)

## Rules for several Projects

Follow these rules:

| Rule | How |
|---|---|
| Name the Project | Start the prompt with "In demo-stage only". |
| Make answers name it | Ask for "each line starting with the project name". |
| Read the confirmation | A delete asks you to type the name and says which Project. |
| Know the default Project | The MCP connection has a default Project. Name every other Project. |

## Clean up

Delete the Project `demo-stage`, with the app in it, when you no longer need it.

## Related tutorials

- [Agent limits and confirmations](agent-confirmations-limits.md)
- [Split dev and prod into two Projects](../get-started/split-dev-and-prod.md)
- [Go from an empty Project to a live app in one conversation](agent-empty-to-live-app.md)
