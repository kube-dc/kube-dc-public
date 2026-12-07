---
title: Requests and limits
description: Learn what CPU and memory requests and limits mean, how to see real usage with kubectl top, and which defaults a Kube-DC Project applies.
sidebar_position: 18
wrapperClassName: tutorial-page
---

# Requests and limits

This tutorial is for a Project member who sizes containers. After you read
it, you can read the requests and limits of a Deployment, compare them with
real usage, and find the defaults of your Project.

- **Requests**: the CPU and memory that Kubernetes reserves for a container.
  On Kube-DC, your pool counts the requests.
- **Limits**: the ceiling. Over its memory limit, a container is killed.
  Over its CPU limit, it is slowed down.

## Prerequisites

You need the following:

- A Project with a Deployment. In this example, it is `reels-checkout`.
- `kubectl` for your Project. In the console, open your Project and click
  **Open project console**.

## Read the requests and limits

Run this command:

```bash
kubectl get deploy <deployment> -o yaml | grep -A6 'resources:'
```

Replace `<deployment>` with the name of the Deployment. In this example, the
Deployment requests half of what it may use:

```text
        resources:
          limits:
            cpu: 100m
            memory: 64Mi
          requests:
            cpu: 50m
            memory: 32Mi
```

![reels-checkout has limits of 100m CPU and 64Mi memory, and requests of 50m CPU and 32Mi memory](../../images/tutorials/requests-vs-limits-1-requests-limits.jpg)

## See real usage

To size requests to fit, see what the pods use. Run this command:

```bash
kubectl top pod --sort-by=memory | head -4
```

The output lists the pods by memory use:

```text
NAME                         CPU(cores)   MEMORY(bytes)
wp-db-0                      24m          152Mi
reels-shop-fcc84c697-jxj6c   0m           56Mi
reels-shop-fcc84c697-vrpgl   0m           40Mi
```

![kubectl top pod lists wp-db-0 at 152Mi and two reels-shop pods at 56Mi and 40Mi](../../images/tutorials/requests-vs-limits-2-kubectl-top.jpg)

## Read the Project defaults

The LimitRange of the Project fills in defaults for containers that set
nothing. Run this command:

```bash
kubectl get limitrange -o yaml | grep -A9 'limits:'
```

A container that sets nothing gets half a CPU and 512 MiB, as both request
and limit:

```text
    limits:
    - default:
        cpu: 500m
        memory: 512Mi
      defaultRequest:
        cpu: 500m
        memory: 512Mi
      max:
        cpu: "16"
        memory: 65367Mi
```

![The LimitRange default and defaultRequest are 500m CPU and 512Mi memory](../../images/tutorials/requests-vs-limits-3-limitrange.jpg)

## Plan usage

Your pool counts the requests of your containers. A container without its
own requests counts as 500m CPU and 512Mi of memory, the LimitRange default.
When you set requests to what a container needs, your pool goes further.

## Troubleshooting

These are the usual problems:

- **A container restarts with `OOMKilled`**: it went over its memory limit.
  Raise the limit, or find why it uses more memory. See
  [Fix an OOMKilled container](oomkilled.md).
- **The app is slow but does not restart**: it may be at its CPU limit and
  slowed down. Compare `kubectl top pod` with the CPU limit.

## Related tutorials

- [Find why a pod keeps crashing](debug-crashing-pod.md)
- [What fits in a Dev Pool](../capacity-and-cost/what-fits-in-dev-pool.md)
- [How quotas work](../capacity-and-cost/how-quotas-work.md)
