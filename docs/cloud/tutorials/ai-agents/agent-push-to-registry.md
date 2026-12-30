---
title: Push an image to your private registry with your agent
description: Check that the hosted tool supports local CLI sign-in before asking an AI agent to push a Docker image to a managed registry.
sidebar_position: 100
wrapperClassName: tutorial-page
---

# Push an image to your private registry with your agent

This tutorial is for a Project member who uses an AI agent, such as Claude
Code, with the Kube-DC MCP server. After you read it, you can ask the agent to
push a local Docker image to your managed registry.

Sign in to the Kube-DC CLI on the machine with Docker. Select the same
Organization and Project that the agent uses. Check that
`kube-dc registry login --help` works. Ask your operator to confirm that
the hosted `registry_login` tool returns only a local CLI command. The
`v0.9.40-rc3` CLI lacks the command and older backends can return a
password to the AI app. If either check fails or you are unsure, use
the [manual tutorial](../apps/push-to-private-registry.md) without the agent.

## Push the image

Send a message like this one.

```text
Use registry_login to find the local kube-dc registry login command for reels-registry. Check the Project and registry host. Use that CLI command and Docker to push my local reels-demo-app:1.0 image as shop:1.0 under my Project path. Stop if a password is required in chat. Report the image address and digest.
```

The agent can run the command if it has access to your machine. Otherwise,
run it in your terminal. With a backend that supports local CLI sign-in,
the hosted tool checks the registry and returns the CLI command. The
local CLI then sends the password directly to Docker.

The agent replies with the image address and its digest. In this example, the
image is `<project>/shop:1.0` in the registry, where `<project>` is your
Project name.

![The agent reports the image pushed to the Project path as shop:1.0, with its digest](../../images/tutorials/agent-push-to-registry-2-pushed.jpg)

## Registry access

- Access expires after 15 minutes. Configure a Docker credential helper
  and run `docker logout <host>` to remove the stored login.
- Project admins and developers can push under `<project>/`.
- For CI, connect GitHub to sign in without a stored key.
- To create a registry, use `create_managed_service` with the
  `registry-development` plan.

## Related tutorials

- [Push images to your private registry](../apps/push-to-private-registry.md)
- [Deploy from GitHub](../../deploy-from-github.md)
- [Managed registry](../../managed-services-registry.md)
