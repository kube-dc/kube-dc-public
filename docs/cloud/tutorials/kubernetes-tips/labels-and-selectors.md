---
title: Labels and selectors
description: Labels are key-value tags on Kubernetes objects, and selectors find objects by them. A Service sends traffic to every ready pod whose labels match its selector.
sidebar_position: 102
wrapperClassName: tutorial-page
---

# Labels and selectors

This tutorial is for a Project member who connects Services and pods. After
you read it, you can read the selector of a Service and add pods to it with a
canary Deployment.

Labels are key-value tags on Kubernetes objects, such as `app: reels-lab` on
a pod. A selector picks objects by their labels. A Service sends traffic to
every ready pod whose labels match its selector, from any Deployment. In this
example, a Service with the selector `app=reels-lab` has 3 pods. A one-pod
canary Deployment whose pods carry `app: reels-lab` adds a fourth.

## Prerequisites

You need `kubectl` for your Project. In the console, open your Project and
click **Open project console**.

## Set up the test

Start three nginx pods and a Service for them:

```bash
kubectl create deployment reels-lab --image=nginx:1.27-alpine --replicas=3
kubectl expose deployment reels-lab --port 80
```

This shell function lists the pods with the label `app=reels-lab`, with
their `app` and `track` labels:

```bash
pods() { kubectl get pods -l app=reels-lab \
  -o custom-columns=POD:.metadata.name,APP:.metadata.labels.app,TRACK:.metadata.labels.track; }
```

## Read the selector of the Service

Run this command:

```bash
kubectl get svc reels-lab -o jsonpath='{.spec.selector}'; echo
```

![The Service selector is app=reels-lab, and three pods have APP reels-lab](../../images/tutorials/labels-and-selectors-1-selector.jpg)

## Write a canary Deployment

The pods of the canary carry the same `app` label, plus `track: canary`. The
selector of the canary includes both labels, so it never adopts the other
pods. Save this manifest as `canary.yaml`:

```yaml
apiVersion: apps/v1
kind: Deployment
metadata:
  name: reels-canary
spec:
  replicas: 1
  selector:
    matchLabels:
      app: reels-lab
      track: canary
  template:
    metadata:
      labels:
        app: reels-lab
        track: canary
    spec:
      containers:
      - name: nginx
        image: nginx:1.28-alpine
```

![grep shows the labels of the canary pod: app reels-lab and track canary](../../images/tutorials/labels-and-selectors-2-labels.jpg)

## Apply the canary

Apply the file and list the pods again:

```bash
kubectl apply -f canary.yaml
pods
```

The output shows four pods with the `app` label:

```text
POD                            APP         TRACK
reels-canary-8cb674c7d-dtztb   reels-lab   canary
reels-lab-b5b7f8b68-4pkn9      reels-lab   <none>
reels-lab-b5b7f8b68-7rncc      reels-lab   <none>
reels-lab-b5b7f8b68-9sw9f      reels-lab   <none>
```

## Count the endpoints of the Service

Run this command:

```bash
kubectl get ep reels-lab -o jsonpath='{.subsets[0].addresses[*].ip}' 2>/dev/null | wc -w
```

The Service has 4 endpoints:

```text
4
```

![Four pods have APP reels-lab, one of them has TRACK canary, and the Service has 4 endpoints](../../images/tutorials/labels-and-selectors-3-four.jpg)

The canary gets a share of the traffic of the Service. To remove it from the Service,
delete its Deployment. The Service keeps the other three pods.

## Plan usage

Labels and selectors use nothing from your plan. The pod of the canary uses
CPU and memory from your pool, like any pod.

## Troubleshooting

These are the usual problems:

- **`kubectl label pod` is forbidden**: on kube-dc.cloud, Project roles
  cannot change pods directly. Put labels in the pod template of the
  Deployment instead, as in this example.
- **The canary Deployment fights the main one**: give each Deployment a
  selector that matches only its own pods, in this example `track: canary`.
  Deployments with overlapping selectors adopt each other's pods.
- **The Service gets no endpoints**: its selector must match the pod labels
  exactly. Only ready pods are added.

## Clean up

Delete the Deployments and the Service:

```bash
kubectl delete deploy reels-lab reels-canary
kubectl delete svc reels-lab
```

## Related tutorials

- [Rolling update and recreate compared](rolling-update-vs-recreate.md)
- [Ingress, LoadBalancer, and NodePort compared](ingress-loadbalancer-nodeport.md)
- [Liveness and readiness probes](liveness-vs-readiness.md)
