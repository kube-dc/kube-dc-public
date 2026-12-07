---
title: Find why a pod keeps crashing
description: Find the reason for a CrashLoopBackOff with three kubectl commands in the Project console. You read the pod status, its last state, and the log of the container that crashed.
sidebar_position: 6
wrapperClassName: tutorial-page
---

# Find why a pod keeps crashing

This tutorial is for a Project member whose pod is in `CrashLoopBackOff`.
After you read it, you can find the reason with three `kubectl` commands:
the pod status, its last state, and the log of the container that crashed.
On kube-dc.cloud, the three commands took about 30 seconds in the Project
console.

## Prerequisites

You need the following:

- A Project with a pod that keeps restarting. In this example, the
  Deployment is `reels-checkout` and its pods have the label
  `app=reels-checkout`.
- `kubectl` for your Project. In the console, open your Project and click
  **Open project console**. `kubectl` is ready there, with your Project
  permissions.

## Find the pod that restarts

List the pods:

```bash
kubectl get pods
```

Look for `CrashLoopBackOff` in **STATUS** and a growing count in
**RESTARTS**. In this example, the output is:

```text
reels-checkout-75ddf9c9f4-nf6d8   0/1   CrashLoopBackOff   5 (69s ago)   4m35s
```

![kubectl get pods lists reels-checkout in CrashLoopBackOff with 5 restarts](../../images/tutorials/debug-crashing-pod-1-get-pods.jpg)

## Read the current and last state

Run this command:

```bash
kubectl describe pod -l app=<app-label> | grep -E 'State|Reason|Exit Code|Restart Count'
```

Replace `<app-label>` with the `app` label of the pod, in this example
`reels-checkout`. You can also run `kubectl describe pod <pod-name>` and read
the whole output.

The output shows that the container exited with an error:

```text
    State:          Waiting
      Reason:       CrashLoopBackOff
    Last State:     Terminated
      Reason:       Error
      Exit Code:    1
    Restart Count:  5
```

![kubectl describe pod shows State Waiting, Last State Terminated, Exit Code 1, and Restart Count 5](../../images/tutorials/debug-crashing-pod-2-describe-pod.jpg)

## Read the log of the crashed container

Run this command:

```bash
kubectl logs deploy/<deployment> --previous
```

Replace `<deployment>` with the name of the Deployment. The `--previous` flag
shows the log of the last terminated container, not of the container that is
starting.

The output shows the reason:

```text
checkout-api starting on :8080
connecting to database...
FATAL: DATABASE_URL is not set
```

The app needs an environment variable that its Deployment does not set.

![kubectl logs --previous ends with FATAL: DATABASE_URL is not set](../../images/tutorials/debug-crashing-pod-3-logs-previous.jpg)

## Troubleshooting

These are the usual problems:

- **`kubectl logs` without `--previous` shows nothing useful**: it reads the
  container that is starting. Add `--previous` to read the container that
  crashed.
- **The log is empty and the exit code is 137**: the container was killed,
  often because it went over its memory limit. `kubectl describe pod` then
  shows `Reason: OOMKilled`. See [Fix an OOMKilled container](oomkilled.md).
- **The pod is `Pending` or `ImagePullBackOff`, not `CrashLoopBackOff`**: the
  container never started, so there is no log. Read the **Events** at the end
  of `kubectl describe pod <pod-name>`.

## Related tutorials

- [Find and fix a failing pod from chat](../ai-agents/agent-debug-pod.md)
- [Requests and limits](requests-vs-limits.md)
- [Read the log of a crashed container](kubectl-logs-previous.md)
