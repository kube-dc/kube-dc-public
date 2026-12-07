---
title: Fix ImagePullBackOff
description: ImagePullBackOff means that Kubernetes could not download the image. The waiting message of the pod names one of three usual causes.
sidebar_position: 144
wrapperClassName: tutorial-page
---

# Fix ImagePullBackOff

This tutorial is for a Project member whose pod is in `ImagePullBackOff`.
After you read it, you can find which of three usual causes stops the
download, and fix it.

`ImagePullBackOff` means that Kubernetes could not download the image. The
waiting message of the pod names the cause:

| Message contains | Cause | Fix |
|---|---|---|
| `not found` | The tag or the image does not exist, usually because of a typo | Fix the tag |
| `failed to authorize` | The image is private, and the pod has no pull secret | Add `imagePullSecrets` |
| `no such host` | The registry name is wrong or not reachable | Correct the registry address |

The pod retries on its own. After you fix the cause, it starts without being
recreated. For a typo, update the Deployment.

## Read the message

Run these commands:

```bash
kubectl get pods
kubectl get pod <pod> -o jsonpath='{..waiting.message}'
```

Replace `<pod>` with the name of the pod. To print only the key phrase, run
this command:

```bash
kubectl get pod <pod> -o jsonpath='{..waiting.message}' \
  | grep -oE '(not found|failed to authorize|no such host)' | head -1
```

## Fix a tag that does not exist

The message contains `not found`. Check the tag in your registry, and pin an
existing tag or digest.

![A tag that does not exist gives the message not found](../../images/tutorials/imagepullbackoff-three-causes-1-not-found.jpg)

## Fix a private image without credentials

The message contains `failed to authorize`. Create a registry Secret:

```bash
kubectl create secret docker-registry ghcr-pull --docker-server=ghcr.io \
  --docker-username=<user> --docker-password=<read-only-token>
```

Replace `<user>` with your registry user name and `<read-only-token>` with a
token that can read the image. Then add `imagePullSecrets: [{name: ghcr-pull}]`
to the pod spec.

A [managed registry](../../managed-services-registry.md) on Kube-DC needs no
stored token.

![A private image without credentials gives the message failed to authorize](../../images/tutorials/imagepullbackoff-three-causes-2-authorize.jpg)

## Fix a wrong registry name

The message contains `no such host`. Fix the registry name, for example
`ghcr.io`, `docker.io`, or the host of your registry.

![A registry host that does not resolve gives the message no such host](../../images/tutorials/imagepullbackoff-three-causes-3-no-host.jpg)

## Related tutorials

- [Find why a pod keeps crashing](debug-crashing-pod.md)
- [Find and fix a failing pod from chat](../ai-agents/agent-debug-pod.md)
- [Push images to your private registry](../apps/push-to-private-registry.md)
