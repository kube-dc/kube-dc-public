---
title: Find why a pod does not start with kubectl get events
description: A pod stuck in ContainerCreating has no logs, and its status does not say why. Filter kubectl get events to warnings to see the reason in one line.
sidebar_position: 24
wrapperClassName: tutorial-page
---

# Find why a pod does not start with kubectl get events

This tutorial is for a Project member whose pod is stuck in
`ContainerCreating`. After you read it, you can find the reason with
`kubectl get events`. A pod that has not started has no logs, and its status
only says `ContainerCreating`. The events say why.

## Prerequisites

You need the following:

- A Project with a pod that does not start. In this example, it is
  `reels-web`.
- `kubectl` for your Project. In the console, open your Project and click
  **Open project console**.

## Check the pod

Run this command:

```bash
kubectl get pod <pod>
```

Replace `<pod>` with the name of the pod. If the pod is in
`ContainerCreating` for more than a minute, something it needs is missing:

```text
NAME        READY   STATUS              RESTARTS   AGE
reels-web   0/1     ContainerCreating   0          80s
```

![reels-web is 0/1 ContainerCreating](../../images/tutorials/kubectl-get-events-1-stuck.jpg)

## Read the warnings

To print only the reason and the message of each warning, run this command:

```bash
kubectl get events \
  --field-selector type=Warning \
  -o custom-columns=REASON:.reason,MESSAGE:.message
```

In this example, the ConfigMap that the pod mounts does not exist:

```text
REASON        MESSAGE
FailedMount   MountVolume.SetUp failed for volume "config" :
 configmap "reels-config" not found
```

![The event FailedMount says configmap "reels-config" not found](../../images/tutorials/kubectl-get-events-2-events.jpg)

## Fix the cause

Fix what the message names. In this example, create the missing ConfigMap:

```bash
kubectl create cm reels-config --from-literal=mode=demo
```

## Check the pod again

Kubernetes retries the mount on its own. Run this command:

```bash
kubectl get pod <pod>
```

On kube-dc.cloud, the pod was running about two minutes after the ConfigMap
was created:

```text
NAME        READY   STATUS    RESTARTS   AGE
reels-web   1/1     Running   0          4m3s
```

![reels-web is 1/1 Running](../../images/tutorials/kubectl-get-events-3-running.jpg)

Events are part of the Project. Reading them uses nothing from your plan.

## Troubleshooting

These are the usual problems:

- **The list is empty, but the pod failed yesterday**: Kubernetes keeps
  events for about an hour. Read them while the problem happens.
- **There are too many events**: to show the newest last, run
  `kubectl get events --sort-by=.lastTimestamp`. To show only the events of
  one pod, run `kubectl events --for pod/<pod>`.
- **You want to watch events arrive**: add `-w`, and leave the command
  running while you apply a change.
- **The pod starts and then crashes**: events tell you why a pod cannot
  start. Logs tell you why it stops. See
  [Find why a pod keeps crashing](debug-crashing-pod.md).

## Related tutorials

- [Find why a pod keeps crashing](debug-crashing-pod.md)
- [Fix a pending pod](pod-pending.md)
- [Requests and limits](requests-vs-limits.md)
