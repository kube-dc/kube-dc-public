---
title: Push images to your private registry
description: Sign in to a managed container registry with the Kube-DC CLI, push an image under the path of your Project, and pull it back.
sidebar_position: 101
wrapperClassName: tutorial-page
---

# Push images to your private registry

This tutorial is for a Project member who builds container images. After you
read it, you can push an image to a managed container registry in Kube-DC and
pull it back.

Sign Docker in, then tag and push the image under your
Project path. Your sign-in gives Docker your own rights for 15 minutes.

## Create a registry

1. Open **Managed services**.
2. Select **New**, then **Container registry**.
3. Select the plan `registry-development`.

An AI agent can also create the registry with the `create_managed_service`
tool and the same plan.

Wait for the registry to report Ready. The host on **Overview** can
include a port. Addresses vary by registry version and Project.

## Sign in to the registry

Configure a [Docker credential store](https://docs.docker.com/reference/cli/docker/login/#credential-stores).
Without one Docker may save a password in its configuration file.

Check `kube-dc registry login --help`. Choose the method your versions support.

- If the command is missing, as in CLI `v0.9.40-rc3`, use **docker login**
  in **Push and pull** on the registry page. The displayed command contains
  a password. Keep it out of chat, recordings and shell history.
- If the command is available, sign in with `kube-dc login` and select
  the Project with `kube-dc use`. Newer consoles show the CLI command
  in **Push and pull**. For a registry named `reels-registry` in your
  current Project, you can run the following command.

```bash
kube-dc registry login reels-registry
```

Set `REG` to the hostname in the sign-in command or CLI confirmation.
Use only the hostname, without `https://` or `:443`. For example, if
**Overview** shows `images-acme-dev.example.com:443`, use
`REG=images-acme-dev.example.com`. Check that the host matches the
registry you selected.
When you finish, run `docker logout "$REG"` to remove the stored login.

## Tag and push the image

Each Project gets the path `<project>/` in the registry. A push outside this
path is denied. In these commands, `$REG` holds the registry address and
`<project>` is the name of your Project:

```bash
docker tag reels-demo-app:1.0 $REG/<project>/shop:1.0
docker push $REG/<project>/shop:1.0
```

Docker pushes all layers and prints the image digest.

![Docker reports all layers as Pushed, with the image digest](../../images/tutorials/push-to-private-registry-3-push.jpg)

## Pull the image back

To pull the image, run this command:

```bash
docker pull $REG/<project>/shop:1.0
```

![Docker reports Downloaded newer image](../../images/tutorials/push-to-private-registry-4-pull.jpg)

## Registry rights

The rights to push and pull follow your role:

- **Project admins and developers**: push and pull under `<project>/`.
- **Other Project members**: pull only.
- **Organization admins**: push and pull under the path of every Project.

For CI, do not store a token. Connect GitHub (**Applications** >
**Connect GitHub**), which signs in without a stored key.

Apps in your Project pull from the registry with no setup. Kube-DC keeps the
pull Secret up to date.

## Related pages

- [Deploy an app from GitHub with HTTPS](deploy-from-github.md)
- [Push an image to your private registry with your agent](../ai-agents/agent-push-to-registry.md)
- [Fix ImagePullBackOff](../kubernetes-tips/imagepullbackoff-three-causes.md)
- [Container registry](../../managed-services-registry.md)
