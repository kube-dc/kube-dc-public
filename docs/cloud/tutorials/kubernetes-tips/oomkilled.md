---
title: Fix an OOMKilled container
description: OOMKilled means that a container used more memory than its limit and was killed. Find the limit and raise it to a value that the app fits in.
sidebar_position: 90
wrapperClassName: tutorial-page
---

# Fix an OOMKilled container

This tutorial is for a Project member whose container restarts with
`OOMKilled`. After you read it, you can confirm the cause and fix it.

`OOMKilled` (out of memory) means that the container used more memory than
its limit, so it was killed. The status of the pod shows `OOMKilled`.
`kubectl describe pod` shows it as the last state, with exit code 137. The
fix is a memory limit that the app fits in, or an app that uses less memory.
On kube-dc.cloud, a pod with a 64Mi limit restarted 3 times in 64 seconds.
With a 256Mi limit, it ran with no restarts.

## Prerequisites

You need `kubectl` for your Project. In the console, open your Project and
click **Open project console**.

This example uses a pod from a file named `mem.yml`. The pod loads about
100 MB into memory, with a 64Mi limit:

```yaml
apiVersion: v1
kind: Pod
metadata:
  name: reels-mem
spec:
  terminationGracePeriodSeconds: 1
  containers:
  - name: app
    image: busybox:1.36
    command: ["sh", "-c", "head -c 100m /dev/zero | tail; echo loaded; sleep 3600"]
    resources:
      limits:
        memory: 64Mi
```

## Check the pod

Run this command:

```bash
kubectl get pod reels-mem
```

The status is `OOMKilled`, and the pod keeps restarting:

```text
NAME        READY   STATUS      RESTARTS      AGE
reels-mem   0/1     OOMKilled   3 (31s ago)   64s
```

![kubectl get pod shows reels-mem as 0/1 OOMKilled with 3 restarts at an age of 64s](../../images/tutorials/oomkilled-1-status.jpg)

## Read the last state

Run this command:

```bash
kubectl describe pod reels-mem | grep -A3 "Last State"
```

The output is:

```text
    Last State:     Terminated
      Reason:       OOMKilled
      Exit Code:    137
```

Exit code 137 is 128 + 9: the process was stopped with signal 9 (`SIGKILL`).

![Last State is Terminated, Reason OOMKilled, Exit Code 137](../../images/tutorials/oomkilled-2-last-state.jpg)

## Find the limit

Run this command:

```bash
grep -A2 limits mem.yml
```

The memory limit is `64Mi`.

![grep shows limits memory 64Mi](../../images/tutorials/oomkilled-3-limit.jpg)

## Raise the limit

You cannot change the resources of a running pod in place. The `--force`
flag deletes the pod and creates it again. Raise the limit and replace the
pod:

```bash
sed -i 's/64Mi/256Mi/' mem.yml
kubectl replace --force -f mem.yml
```

For a Deployment, change its template and apply it.

## Check the pod again

Run this command:

```bash
kubectl get pod reels-mem
```

The pod runs with no restarts:

```text
NAME        READY   STATUS    RESTARTS   AGE
reels-mem   1/1     Running   0          18s
```

![kubectl get pod shows reels-mem as 1/1 Running with 0 restarts](../../images/tutorials/oomkilled-4-running.jpg)

On kube-dc.cloud, the pod still ran with 0 restarts 3 minutes 30 seconds
later.

## Plan usage

The memory that a pod requests comes out of the quota of your Project and
your pool. When you set only a memory limit, as in this example, the request
is the same as the limit. A raise from 64Mi to 256Mi uses 192 MiB more of the
pool. Raise the limit only as far as the app needs.

## Troubleshooting

These are the usual problems:

- **The status says `CrashLoopBackOff`, not `OOMKilled`**: between restarts,
  the pod waits, and the status shows `CrashLoopBackOff`.
  `kubectl describe pod` still shows `OOMKilled` under **Last State**.
- **The new limit is refused**: the pod would go over the quota of your
  Project. See
  [What happens when you hit the ceiling](../capacity-and-cost/when-you-hit-the-ceiling.md).
- **The container is still OOMKilled with a much bigger limit**: the app
  grows without bound, for example because of a leak or an unbounded cache.
  Find what grows before you raise the limit again.

## Clean up

Delete the pod:

```bash
kubectl delete pod reels-mem
```

## Related tutorials

- [Requests and limits](requests-vs-limits.md)
- [How quotas work](../capacity-and-cost/how-quotas-work.md)
- [Read the log of a crashed container](kubectl-logs-previous.md)
