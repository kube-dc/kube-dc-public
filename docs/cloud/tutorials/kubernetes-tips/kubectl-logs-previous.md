---
title: Read the log of a crashed container
description: A pod is Running, but its restart count is not zero. kubectl logs --previous shows the log of the container that crashed, which plain kubectl logs does not show.
sidebar_position: 48
wrapperClassName: tutorial-page
---

# Read the log of a crashed container

This tutorial is for a Project member whose pod restarted. After you read
it, you can read the log of the container before the restart.

Plain `kubectl logs` shows only the container that runs, so after a restart
the error is gone from it. `kubectl logs <pod> --previous` prints the log of
the container before the restart. In this example, that log holds the one
line that explains the crash: `FATAL: DATABASE_URL is not set`.

## Prerequisites

You need the following:

- A Project with a pod whose `RESTARTS` count is not `0`. In this example, it
  is `reels-shop`.
- `kubectl` for your Project. In the console, open your Project and click
  **Open project console**.

## Check the pod

Run this command:

```bash
kubectl get pod <pod>
```

Replace `<pod>` with the name of the pod. `Running` with a restart count
means that a container stopped and was started again:

```text
NAME         READY   STATUS    RESTARTS     AGE
reels-shop   1/1     Running   1 (9s ago)   25s
```

![reels-shop is Running with one restart](../../images/tutorials/kubectl-logs-previous-1-restarted.jpg)

## Read the current log

Run this command:

```bash
kubectl logs <pod>
```

The log belongs to the restarted container, so it often looks fine:

```text
listening on :8080
```

## Read the log of the crashed container

Run this command:

```bash
kubectl logs <pod> --previous
```

The output shows the reason for the crash:

```text
starting reels-shop 1.4.2
FATAL: DATABASE_URL is not set
```

![kubectl logs --previous shows FATAL: DATABASE_URL is not set](../../images/tutorials/kubectl-logs-previous-2-previous.jpg)

## Confirm how the container ended

`Last State` holds the reason and the exit code. Run this command:

```bash
kubectl describe pod <pod> | grep -A2 'Last State'
```

The output is:

```text
    Last State:     Terminated
      Reason:       Error
      Exit Code:    1
```

![Last State is Terminated, Reason Error, Exit Code 1](../../images/tutorials/kubectl-logs-previous-3-last-state.jpg)

Reading logs uses nothing from your plan.

## Troubleshooting

These are the usual problems:

- **`previous terminated container not found`**: the container has not
  restarted, or the pod was deleted and created again. A new pod has no
  previous container. `--previous` works only for restarts inside the same
  pod.
- **The pod restarted twice**: Kubernetes keeps only the last terminated
  container. Read the log before the next restart.
- **The pod has several containers**: name the container that you want, with
  `kubectl logs <pod> -c <container> --previous`.
- **Exit code 137 and reason `OOMKilled`**: the container went over its
  memory limit, and the log may show nothing. See
  [Fix an OOMKilled container](oomkilled.md).
- **The pod never started**: there is no log at all. Read the events instead.
  See [Find why a pod does not start with kubectl get events](kubectl-get-events.md).

## Related tutorials

- [Find why a pod keeps crashing](debug-crashing-pod.md)
- [Find why a pod does not start with kubectl get events](kubectl-get-events.md)
- [Requests and limits](requests-vs-limits.md)
