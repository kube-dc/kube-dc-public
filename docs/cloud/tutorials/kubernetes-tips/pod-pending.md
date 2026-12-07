---
title: Fix a pending pod
description: A Pending pod has not been placed on a node. kubectl describe pod shows the reason from the scheduler in a FailedScheduling event.
sidebar_position: 84
wrapperClassName: tutorial-page
---

# Fix a pending pod

This tutorial is for a Project member whose pod stays `Pending`. After you
read it, you can find the reason and fix it.

A pod is `Pending` while the scheduler has not found a node for it. The
scheduler writes the reason into a `FailedScheduling` event on the pod. In
this example, the pod asks for a node label that no node has. On
kube-dc.cloud, the pod was `Running` 17 seconds after it was replaced without
that rule.

## Prerequisites

You need `kubectl` for your Project. In the console, open your Project and
click **Open project console**.

This example uses a pod from a file named `api.yml`:

```yaml
apiVersion: v1
kind: Pod
metadata:
  name: reels-api
spec:
  terminationGracePeriodSeconds: 1
  nodeSelector:
    disktype: ssd
  containers:
  - name: api
    image: nginx:alpine
```

## Check the pod

Run this command:

```bash
kubectl get pod reels-api
```

The pod is `Pending` for a minute and a half.

![kubectl get pod shows reels-api as 0/1 Pending with an age of 90s](../../images/tutorials/pod-pending-1-pending.jpg)

## Read the reason

`kubectl describe pod` ends with the events of the pod. The
`FailedScheduling` event holds the reason from the scheduler. This command
cuts the line at the first period and wraps it to fit a narrow terminal:

```bash
kubectl describe pod reels-api \
  | grep FailedScheduling \
  | cut -d. -f1 | fold -sw 46
```

Plain `kubectl describe pod reels-api` shows the same event:

```text
$ kubectl describe pod reels-api | grep FailedScheduling
  Warning  FailedScheduling  103s  default-scheduler  0/4 nodes are available:
  4 node(s) didn't match Pod's node affinity/selector
```

![FailedScheduling says 0/4 nodes are available because 4 nodes did not match the node affinity or selector of the pod](../../images/tutorials/pod-pending-2-reason.jpg)

## Find the rule

The event names the node selector. Find it in the file:

```bash
grep -A1 nodeSelector api.yml
```

The pod asks for a node with the label `disktype: ssd`.

![grep shows nodeSelector disktype: ssd in api.yml](../../images/tutorials/pod-pending-3-selector.jpg)

## Remove the rule

You cannot change the node selector of a pod in place, so replace the pod.
The `--force` flag deletes the pod and creates it again from the file:

```bash
sed -i -e '/nodeSelector/d' -e '/disktype/d' api.yml
kubectl replace --force -f api.yml
```

![kubectl replace --force deletes pod reels-api and replaces it](../../images/tutorials/pod-pending-4-replace.jpg)

If you use a Deployment, fix its pod template and run `kubectl apply`. The
Deployment replaces the pod for you.

## Check the pod again

Run this command:

```bash
kubectl get pod reels-api
```

The pod runs:

```text
NAME        READY   STATUS    RESTARTS   AGE
reels-api   1/1     Running   0          17s
```

![kubectl get pod shows reels-api as ContainerCreating, then 1/1 Running at 17s](../../images/tutorials/pod-pending-5-running.jpg)

## Common scheduling reasons

The following table lists two reasons seen on kube-dc.cloud, word for word:

| The event says | What to fix |
|---|---|
| `0/4 nodes are available: 4 node(s) didn't match Pod's node affinity/selector` | The `nodeSelector` or node affinity of the pod asks for a label that no node has. Remove or correct it. |
| `0/4 nodes are available: persistentvolumeclaim "<name>" not found` | The pod mounts a volume claim that does not exist. Create the claim or fix its name. |

## Plan usage

A `Pending` pod does not run, so it uses no CPU or memory on a node. Its
requests still count against the quota of your Project while it exists.
Delete pods that you no longer need.

## Troubleshooting

These are the usual problems:

- **There is no `FailedScheduling` event**: events are kept for about an
  hour. Run `kubectl get pod <name> -o jsonpath='{.status.conditions}'`. The
  `PodScheduled` condition holds the same message.
- **The pod is refused with `exceeded quota`**: this is not `Pending`. The
  pod is not created at all. See
  [What happens when you hit the ceiling](../capacity-and-cost/when-you-hit-the-ceiling.md).
- **The pod is scheduled but stuck in `ContainerCreating`**: this is a
  different problem, usually a volume or a ConfigMap. See
  [Find why a pod does not start with kubectl get events](kubectl-get-events.md).

## Clean up

Delete the pod:

```bash
kubectl delete pod reels-api
```

## Related tutorials

- [Find why a pod does not start with kubectl get events](kubectl-get-events.md)
- [How quotas work](../capacity-and-cost/how-quotas-work.md)
- [What a PersistentVolumeClaim is](what-a-pvc-is.md)
