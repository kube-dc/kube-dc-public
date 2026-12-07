---
title: Autoscale an app
description: Add an autoscale block to an Application. Kube-DC adds pods when the average CPU use passes your target, and removes them when it drops.
sidebar_position: 83
wrapperClassName: tutorial-page
---

# Autoscale an app

This tutorial is for a Project member who runs an Application in Kube-DC.
After you read it, you can make the app add pods under load and remove them
when the load stops.

You add `autoscale` to the YAML of the Application, with the smallest and the
largest number of pods and a CPU target. Kube-DC adds pods when the average
CPU use of the pods passes the target. It removes them when the use drops. On
kube-dc.cloud, the app went from one pod to four 2 minutes 14 seconds after
the traffic started. It was back to one pod 6 minutes 19 seconds after the
traffic stopped.

## Before you start

You need the following:

- A Project.
- `kubectl` for your Project. In the console, open your Project and click
  **Open project console**.
- An Application that runs as one or more pods of the same kind and has no
  volume.
- Free CPU and memory in your pool for the largest number of pods that you
  set.

This example uses the Kubernetes sample image `registry.k8s.io/hpa-example`,
a small web page that uses CPU on every request. The app runs as one pod with
this Application:

```yaml
apiVersion: apps.kube-dc.com/v1alpha1
kind: Application
metadata:
  name: reels-scale
spec:
  source:
    image:
      reference: registry.k8s.io/hpa-example
  run:
    type: Web
    port: 80
```

## Turn on autoscaling

1. Add `autoscale` under `spec.run` in `app.yaml`. Set the smallest number of
   pods, the largest, and the CPU target:

   ```yaml
     run:
       type: Web
       port: 80
       autoscale:
         min: 1
         max: 4
         cpuPercent: 50
   ```

   ![The Project console shows app.yaml with autoscale min 1, max 4, and cpuPercent 50](../../images/tutorials/autoscale-app-1-manifest.jpg)

2. Apply the file with this command:

   ```bash
   kubectl apply -f app.yaml
   ```

   ![kubectl apply reports that the application reels-scale is configured](../../images/tutorials/autoscale-app-2-apply.jpg)

3. In the console, open **Applications**, then the app, then **Processes**.
   **Replicas** reads "1 to 4 (autoscaled at 50% CPU)".

   ![The Processes tab of reels-scale shows Replicas 1 to 4 (autoscaled at 50% CPU)](../../images/tutorials/autoscale-app-3-processes.jpg)

## Send traffic to the app

1. Apply a test load. This example uses a Deployment of four `busybox` pods
   that request the page of the app in a loop. See
   [Example load](#example-load) for the manifest.

   ```bash
   kubectl apply -f load.yaml
   ```

   ![kubectl apply reports that the deployment reels-load is created](../../images/tutorials/autoscale-app-4-load.jpg)

2. Watch the autoscaler. This loop prints the average CPU for each pod against
   the target, and the number of pods, every 20 seconds:

   ```bash
   while sleep 20; do
     kubectl get hpa reels-scale --no-headers \
       | awk '{print "cpu", $4, "pods", $7}'
   done
   ```

   The number of pods goes from 1 to 2, then to 4:

   ```text
   cpu 1m/250m pods 1
   cpu 499m/250m pods 1
   cpu 502m/250m pods 2
   cpu 452m/250m pods 2
   cpu 384m/250m pods 2
   cpu 438m/250m pods 4
   ```

   ![The loop output shows cpu 499m/250m with 1 pod, then 2 pods, then 4 pods](../../images/tutorials/autoscale-app-5-four-pods.jpg)

The **Overview** of the app shows the same: 4 of 4 pods ready.

![The Overview of reels-scale shows Rollout done and 4 of 4 pods ready](../../images/tutorials/autoscale-app-6-overview.jpg)

## Stop the traffic

1. Delete the load with this command:

   ```bash
   kubectl delete deploy reels-load
   ```

2. Watch the loop again. The pods stay for a few minutes, and then go:

   ```text
   cpu 211m/250m pods 4
   cpu 256m/250m pods 4
   cpu 1m/250m pods 4
   ...
   cpu 1m/250m pods 3
   cpu 1m/250m pods 1
   ```

   ![The loop output after the load stops shows 4 pods for several minutes, then 3, then 1](../../images/tutorials/autoscale-app-7-one-pod.jpg)

## How the target works

The autoscaler uses these rules:

- `cpuPercent` is a share of the **CPU limit** of the pod, not of its
  request. The limit is 500m unless `spec.run.resources.cpu` sets it.
  So 50 percent is 250m, which is the `250m` in the output.
- The autoscaler compares the target with the average over all the pods of
  the app.
- `cpuPercent` is 70 when you leave it out.
- An AI agent connected to your Project can set the same three values with
  its `deploy_app` tool.
- Scaling down waits about five minutes after the load drops. A short pause in
  traffic does not remove pods that you need a moment later.
- Kube-DC creates a standard HorizontalPodAutoscaler with the name of the
  Application. `kubectl get hpa` shows it.

## Resource use

Each extra pod uses CPU and memory from your pool, like the first pod of the
app, and only while it runs. With the default size, a pod reserves 50m CPU and
256 MiB of memory, and may use up to 500m CPU. Autoscaling itself costs
nothing, and it uses no public IP address.

## Troubleshooting

Use these checks when the app does not scale as expected:

- **It never scales up**: the average CPU stays under the target. Check the
  numbers with `kubectl get hpa`. In one test on kube-dc.cloud, one small load
  pod made only 41m of CPU use on the app, far under the 250m target.
- **It stops before `max`**: your Project has no free CPU or memory for another
  pod. See [How quotas work](../capacity-and-cost/how-quotas-work.md).
- **You also set `replicas`, or the app has a volume**: you cannot combine
  `autoscale` with `replicas` or with a volume. Remove `replicas`. An app with
  a volume runs as one pod.
- **The pods stay after the traffic stops**: this is the five-minute wait
  before scaling down. On kube-dc.cloud, the last extra pod left 6 minutes 19
  seconds after the traffic stopped.

## Example load

This Deployment sends requests to the app from four pods:

```yaml
apiVersion: apps/v1
kind: Deployment
metadata:
  name: reels-load
spec:
  replicas: 4
  selector:
    matchLabels:
      app: reels-load
  template:
    metadata:
      labels:
        app: reels-load
    spec:
      containers:
      - name: load
        image: busybox:1.36
        command: ["sh", "-c", "while true; do wget -q -O- http://reels-scale >/dev/null; done"]
        resources:
          requests: {cpu: 50m, memory: 32Mi}
          limits: {cpu: 500m, memory: 64Mi}
```

## Clean up

To delete the example, run these commands:

```bash
kubectl delete deploy reels-load
kubectl delete app reels-scale
```

To keep the app and turn off autoscaling, remove the `autoscale` block and
apply the file again.

## Related pages

- [Run a background worker next to your web app](background-worker.md)
- [How quotas work](../capacity-and-cost/how-quotas-work.md)
- [Roll back a deploy in one click](rollback-one-click.md)
- [Scaling and performance](../../scaling-performance.md)
