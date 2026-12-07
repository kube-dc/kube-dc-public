---
title: Liveness and readiness probes
description: A failing readiness probe takes a pod out of traffic but leaves it running. A failing liveness probe makes Kubernetes restart the container. Two test pods show the difference.
sidebar_position: 36
wrapperClassName: tutorial-page
---

# Liveness and readiness probes

This tutorial is for a Project member who adds health checks to an app.
After you read it, you can tell the two probe types apart and see each one
fail in your Project.

- **Readiness probe**: decides if a pod gets traffic. When it fails, the pod
  stays `Running` with `0/1` ready and no restarts. Services stop sending
  requests to it.
- **Liveness probe**: decides if the container gets restarted. When it fails,
  Kubernetes kills the container and starts it again.

## Prerequisites

You need `kubectl` for your Project. In the console, open your Project and
click **Open project console**.

## Start two test pods

Each pod has one probe that points at a path that nginx does not serve, so
the probe fails. Save this manifest as `probes.yaml`:

```yaml
apiVersion: v1
kind: Pod
metadata:
  name: reels-ready-fails
spec:
  containers:
    - name: web
      image: nginx:alpine
      readinessProbe:
        httpGet: { path: /ready, port: 80 }
        periodSeconds: 5
        failureThreshold: 1
---
apiVersion: v1
kind: Pod
metadata:
  name: reels-live-fails
spec:
  containers:
    - name: web
      image: nginx:alpine
      livenessProbe:
        httpGet: { path: /alive, port: 80 }
        periodSeconds: 10
        failureThreshold: 3
```

Apply the file:

```bash
kubectl apply -f probes.yaml
```

Wait about a minute, so that the liveness probe has time to fail.

## Compare the two pods

Run this command:

```bash
kubectl get pods reels-ready-fails reels-live-fails
```

One pod is not ready but never restarts. The other pod is ready but restarts:

```text
NAME                READY   STATUS    RESTARTS     AGE
reels-ready-fails   0/1     Running   0            80s
reels-live-fails    1/1     Running   2 (8s ago)   79s
```

![One pod is 0/1 with no restarts, and the other pod is 1/1 with restarts](../../images/tutorials/liveness-vs-readiness-1-pods.jpg)

## Read which probe failed

Run this command:

```bash
kubectl get events \
  --field-selector reason=Unhealthy -o \
  custom-columns=POD:.involvedObject.name,WHY:.message \
  | cut -d: -f1
```

The output names the probe that failed for each pod:

```text
POD                 WHY
reels-live-fails    Liveness probe failed
reels-ready-fails   Readiness probe failed
```

![The events show Readiness probe failed for one pod and Liveness probe failed for the other pod](../../images/tutorials/liveness-vs-readiness-2-events.jpg)

Probes use nothing from your plan. The two test pods count as two pods in
your Project until you delete them.

## Troubleshooting

These are the usual problems:

- **The pod is `Running` but `0/1`, and the app gets no requests**: the
  readiness probe fails. Check its path and port. Make sure that the app
  answers there with a 2xx or 3xx code.
- **The pod restarts in a loop and ends in `CrashLoopBackOff`**: the liveness
  probe fails. If the app starts slowly, add a `startupProbe` or raise
  `initialDelaySeconds`. Do not make the liveness probe stricter.
- **Liveness checks a dependency**: if liveness calls the database and the
  database is down, every pod restarts and nothing gets better. Keep liveness
  about the process itself. Put dependency checks in readiness.
- **One endpoint serves both probes**: this works, but a slow dependency then
  restarts the pod. Use separate paths when you can.

## Clean up

Delete the test pods:

```bash
kubectl delete pod reels-ready-fails reels-live-fails
```

## Related tutorials

- [Find why a pod does not start with kubectl get events](kubectl-get-events.md)
- [Read the log of a crashed container](kubectl-logs-previous.md)
- [Rolling update and recreate compared](rolling-update-vs-recreate.md)
