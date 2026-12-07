---
title: Right-size a workload
description: Compare what a workload requests with what it uses, then lower its requests. The freed capacity of your pool is then available to your other apps.
sidebar_position: 105
wrapperClassName: tutorial-page
---

# Right-size a workload

This tutorial is for a Project member who wants to use the pool better. After
you read it, you can compare what a workload requests with what it uses and
set its requests close to the real use.

A request reserves part of your pool, whether the pod uses it or not. In the
example, a Deployment requests 1 CPU and 2 GiB of memory, but `kubectl top`
shows 0m CPU and 40 MiB. On a €19 Dev Pool (4 vCPU, 8 GB), that request holds
a quarter of the CPU and the memory. With requests of 50m and 64 MiB, it
holds about 1%. Prices as of November 2026, excluding VAT.

You need a Project and `kubectl` for it. To get `kubectl`, open your Project
and click **Open project console**. `kubectl top` works there.

## Compare requests with use

1. To see what the workload requests, run this command:

   ```bash
   kubectl get deploy reels-fat -o jsonpath='{..resources.requests}'; echo
   ```

   ![The output shows the requests cpu 1 and memory 2Gi](../../images/tutorials/right-size-a-workload-1-requests.jpg)

2. To see what the workload uses, run this command:

   ```bash
   kubectl top pod -l app=reels-fat
   ```

   ![The output of kubectl top shows 0m CPU and 40Mi memory](../../images/tutorials/right-size-a-workload-2-top.jpg)

## Set new requests

1. To set requests close to the use and limits as headroom, run this command:

   ```bash
   kubectl set resources deploy/reels-fat \
     --requests=cpu=50m,memory=64Mi \
     --limits=cpu=500m,memory=128Mi
   ```

2. To check the requests and wait for the rollout, run these commands:

   ```bash
   kubectl get deploy reels-fat -o jsonpath='{..resources.requests}'; echo
   kubectl rollout status deploy/reels-fat
   ```

   The output shows the new requests, and the rollout finishes.

   ![The output shows the requests cpu 50m and memory 64Mi and a finished rollout](../../images/tutorials/right-size-a-workload-3-after.jpg)

## Before and after

The table compares the two states:

| State | Requests | Share of a Dev Pool (4 vCPU, 8 GB) | Pool value per month |
|---|---|---|---|
| Before | 1 CPU, 2 GiB | 25% of the CPU, 25% of the memory | About €4.75 |
| After | 50m CPU, 64 MiB | About 1% | About €0.24 |

The pool value is the share of the €19 Dev Pool. The price of the pool does
not change. The freed capacity is available to your other apps.

## How low to go

Follow these rules when you set requests:

- Measure at a busy time, not only when the workload is idle. `kubectl top`
  shows the current use, so check it a few times over a day.
- Keep the request at about the normal use, and the limit higher than the
  peaks. A memory limit that is too low ends in `OOMKilled`. See
  [Fix an OOMKilled container](../kubernetes-tips/oomkilled.md).
- The requests of a pod count against the quota of your Project while the
  pod exists, also when it is idle.

## Clean up

To delete the example Deployment, run this command:

```bash
kubectl delete deploy reels-fat
```

## Related tutorials

- [Requests and limits](../kubernetes-tips/requests-vs-limits.md)
- [How quotas work](how-quotas-work.md)
- [What fits in a Dev Pool](what-fits-in-dev-pool.md)
- [Ask your agent what uses your pool](../ai-agents/agent-what-uses-my-pool.md)
