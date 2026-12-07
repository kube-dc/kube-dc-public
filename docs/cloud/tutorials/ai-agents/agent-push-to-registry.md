---
title: Push an image to your private registry with your agent
description: Ask an AI agent connected to Kube-DC to push a local Docker image to your managed registry. The agent gets a short-lived docker login from the registry_login tool.
sidebar_position: 100
wrapperClassName: tutorial-page
---

# Push an image to your private registry with your agent

This tutorial is for a Project member who uses an AI agent, such as Claude
Code, with the Kube-DC MCP server. After you read it, you can ask the agent to
push a local Docker image to your managed registry.

The agent calls `registry_login`. The tool returns a `docker login` command for
your managed registry, with a token that lasts 15 minutes and carries your own
rights. The agent signs in, tags your image under the path of your Project, and
pushes it. On kube-dc.cloud, the image was pushed about 32 seconds after the
message.

## Push the image

Send a message like this one:

```text
Use your Kube-DC tools for the registry and docker for the image, no kubectl. Push my local image reels-demo-app:1.0 to my registry reels-registry as shop:1.0, under my project path. I allow the docker login with the token; never print it. Reply in two short lines with the image address.
```

The agent signs in to the registry, tags the image, and pushes it. The command
holds the token.

![The agent signs in to the registry, tags the image, and pushes it, with the token blurred](../../images/tutorials/agent-push-to-registry-1-pushing.jpg)

The agent replies with the image address and its digest. In this example, the
image is `<project>/shop:1.0` in the registry, where `<project>` is your
Project name.

![The agent reports the image pushed to the Project path as shop:1.0, with its digest](../../images/tutorials/agent-push-to-registry-2-pushed.jpg)

## Registry access

Access to the registry works as follows:

- **Token**: the token is a password. The agent needs it inside the
  `docker login` command. Say in the message that you allow this, and ask the
  agent not to print the token.
- **Docker login**: Docker keeps the login in its config until you run
  `docker logout`. The token itself expires after 15 minutes.
- **Project path**: each Project gets the path `<project>/` in the registry.
  You can push where you are a Project admin or developer.
- **CI**: for CI, do not use a token. Connect GitHub, which signs in without
  stored keys.
- **No registry**: ask the agent to create one with `create_managed_service`
  and the plan `registry-development`.

## Related tutorials

- [Push images to your private registry](../apps/push-to-private-registry.md)
- [Deploy from GitHub](../../deploy-from-github.md)
- [Managed registry](../../managed-services-registry.md)
