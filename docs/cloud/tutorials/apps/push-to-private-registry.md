---
title: Push images to your private registry
description: Sign in to a managed container registry with a short-lived token from the console, push an image under the path of your Project, and pull it back.
sidebar_position: 101
wrapperClassName: tutorial-page
---

# Push images to your private registry

This tutorial is for a Project member who builds container images. After you
read it, you can push an image to a managed container registry in Kube-DC and
pull it back.

You open the page of the registry and click **docker login**. Then you run the
command that it gives you, and you tag and push the image under the path of
your Project. The token lasts 15 minutes and carries your own rights. On
kube-dc.cloud, an image with 8 layers pushed in about 12 seconds and pulled
back. A push outside the path of the Project was denied.

## Create a registry

1. Open **Managed services**.
2. Select **New**, then **Container registry**.
3. Select the plan `registry-development`.

An AI agent can also create the registry with the `create_managed_service`
tool and the same plan.

The registry gets its own HTTPS address,
`<name>-<organization>-<project>.<domain>`:

- `<name>`: the name of the registry.
- `<organization>` and `<project>`: the names of your Organization and Project.
- `<domain>`: the domain of your Kube-DC installation, for example `kube-dc.cloud`.

## Sign in to the registry

On the page of the registry, open **Push and pull** and select
**docker login**. The console shows a command like this one:

```bash
echo '<token>' | docker login <registry-address> --username kube-dc --password-stdin
```

- `<token>`: the token that the console gives you. It lasts 15 minutes.
- `<registry-address>`: the address of the registry.

![The Push and pull card shows a docker login command with a 15-minute token, blurred](../../images/tutorials/push-to-private-registry-1-docker-login.jpg)

The token is a password. Paste it, but do not save it. You can pass it to the
terminal in a variable, so that it does not show on the screen. Docker reports
`Login Succeeded`.

![The terminal shows Login Succeeded](../../images/tutorials/push-to-private-registry-2-login.jpg)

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
