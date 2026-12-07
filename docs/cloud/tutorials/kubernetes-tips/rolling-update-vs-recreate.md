---
title: Rolling update and recreate compared
description: The strategy of a Deployment decides how its pods are replaced. RollingUpdate starts new pods while the old ones serve. Recreate stops all old pods first.
sidebar_position: 96
wrapperClassName: tutorial-page
---

# Rolling update and recreate compared

This tutorial is for a Project member who updates Deployments. After you
read it, you can choose an update strategy and see the effect of each one.

The field `spec.strategy.type` of a Deployment decides how its pods are
replaced when you change it:

- **RollingUpdate**: the default. New pods start while the old ones serve.
  An old pod is removed only after a new pod is ready.
- **Recreate**: all old pods stop first. Then the new pods start.

On kube-dc.cloud, with two replicas, a rolling update kept two pods running
the whole time. Recreate left no pod ready for about 18 seconds.

## Prerequisites

You need `kubectl` for your Project. In the console, open your Project and
click **Open project console**.

## Set up the test

This example uses a Deployment `reels-roll` with two replicas of
`nginx:1.27-alpine`. The shell function `pods` prints the pod states every 2
seconds. Run these commands:

```bash
kubectl create deployment reels-roll --image=nginx:1.27-alpine --replicas=2 --port=80
pods() { for i in $(seq 14); do
  kubectl get pod -l app=reels-roll --no-headers | awk '{print $3}' | sort | uniq -c \
    | awk '{printf "%s %s  ", $1, $2}'; echo; sleep 2; done; }
```

## Check the strategy

Run this command:

```bash
kubectl get deploy reels-roll -o jsonpath='{.spec.strategy.type}'; echo
```

A Deployment created this way has `RollingUpdate`.

## Watch a rolling update

Change the image and watch the pods:

```bash
kubectl set image deploy/reels-roll nginx=nginx:1.28-alpine
pods
```

Two pods run on every line while a new pod is created.

![Rolling update: 1 ContainerCreating and 2 Running on every line, then 2 Running](../../images/tutorials/rolling-update-vs-recreate-1-rolling.jpg)

## Switch the strategy

The `rollingUpdate` settings must go in the same change. Run this command:

```bash
kubectl patch deploy/reels-roll \
  -p '{"spec":{"strategy":{"type":"Recreate","rollingUpdate":null}}}'
```

## Watch a recreate

Change the image again and watch the pods:

```bash
kubectl set image deploy/reels-roll nginx=nginx:1.27-alpine
pods
```

Both pods stop before the new pods start.

![Recreate: 2 Terminating, then 2 ContainerCreating for six lines, then 2 Running](../../images/tutorials/rolling-update-vs-recreate-2-recreate.jpg)

## Strategy comparison

The following table compares the two strategies:

| Behavior | RollingUpdate (default) | Recreate |
|---|---|---|
| Old pods | Stop one by one, after a new pod is ready | All stop first |
| Pods that serve during the update | 2 the whole time | None for about 18 s |
| Extra pods during the update | 1 for a moment (`maxSurge`, 25% rounded up) | None |
| Two versions at the same time | Yes, briefly | Never |

Use each strategy as follows:

- **RollingUpdate**: for almost everything. Web apps, APIs, and workers that
  can run the old and the new version side by side.
- **Recreate**: only when two versions must never run together. For example,
  an app that holds an exclusive lock or a `ReadWriteOnce` volume, or a
  migration that the old version cannot survive.

## Plan usage

A rolling update briefly runs one extra pod, in this example 3 pods instead
of 2. Its requests must fit in the quota of your Project and your pool. If
they do not fit, the new pod waits and the update stalls. Recreate needs no
extra room.

## Troubleshooting

These are the usual problems:

- **The patch to Recreate is refused**: remove `rollingUpdate` in the same
  change, as in [Switch the strategy](#switch-the-strategy).
- **The rolling update hangs with a new pod in `Pending`**: there is no room
  for the extra pod. See [Fix a pending pod](pod-pending.md).
- **The pods belong to a Kube-DC Application**: an Application manages its
  own Deployment. Use its settings, not `kubectl patch`, for its pods.

## Clean up

Delete the Deployment:

```bash
kubectl delete deploy reels-roll
```

## Related tutorials

- [Liveness and readiness probes](liveness-vs-readiness.md)
- [Fix a pending pod](pod-pending.md)
- [Roll back a deploy in one click](../apps/rollback-one-click.md)
