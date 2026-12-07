---
title: Add workers to a Managed Cluster
description: Scale the worker pool of a Kube-DC Managed Cluster on its Workers tab. Kube-DC creates a worker VM and joins it to the cluster.
sidebar_position: 113
wrapperClassName: tutorial-page
---

# Add workers to a Managed Cluster

This tutorial is for a Project member who runs a Managed Cluster. After you
read it, you can add worker nodes to a worker pool in the console or with
`kubectl`.

You raise the **Desired** count of the pool and click **Apply**. Kube-DC
creates a worker VM and joins it to the cluster. On kube-dc.cloud, the pool
went from 1 to 2 workers, and the added node was **Ready** 215 seconds after
**Apply**.

## Before you start

You need the following:

- A Managed Cluster in your Project. This example uses `reels-k8s-nodes` with Kubernetes v1.36.1 and one worker pool `workers` with 1 node (1 vCPU, 3 GiB, and 20 GiB). See [Create a Managed Cluster in the console](managed-kubernetes-cluster.md).
- Room in your pool for one more worker VM.

## Add a worker in the console

1. Open **Managed clusters**, then the cluster.
2. Open the **Workers** tab. **Worker utilization** shows how busy the nodes are. In this example, memory use was 93.1%.

   ![The Workers tab shows one node at 74.8% CPU and 93.1% memory, and the pool workers with Desired 1](../../images/tutorials/cluster-add-workers-1-busy.jpg)

3. In **Worker pools**, click **+** on the **Desired** count of the pool. The count changes from 1 to 2.
4. Click **Apply**.

   ![The pool with Desired 2 and the Apply button](../../images/tutorials/cluster-add-workers-2-apply.jpg)

5. Wait. While the VM boots and joins, the cluster shows **Workers provisioning** and the pool shows **Ready 1/2**.

When the added node is **Ready**, the pool shows **2/2**.

![Two worker nodes are Ready, the pool shows 2/2, and memory use is 73.7% across 2 workers](../../images/tutorials/cluster-add-workers-3-two.jpg)

On kube-dc.cloud, the utilization changed as follows:

| Metric | 1 worker | 2 workers |
|---|---|---|
| Worker CPU use | 74.8% | 49.8% |
| Worker memory use | 93.1% | 73.7% |

## Add a worker with kubectl

The size of a pool is the field `spec.workers[<n>].replicas` of the
`KdcCluster`, where `<n>` is the index of the pool. To change only that field,
use a JSON patch:

```bash
kubectl patch kdccluster reels-k8s-nodes --type=json \
  -p '[{"op":"replace","path":"/spec/workers/0/replicas","value":2}]'
```

Do not use a merge patch on `spec.workers`. A merge patch replaces the whole
list and drops the sizing of the pool.

## Resources used from your plan

Each worker is a VM in your Project. In this example, each worker uses 1 vCPU,
3 GiB of memory, and a 20 GiB disk from your pool. To add capacity only when it
is needed, turn on **Autoscaling** for the pool on the same tab. Set the
minimum and maximum number of workers.

## Troubleshooting

The following problems can occur:

- **Nothing happens after you click +**: the platform applies the change only when you click **Apply**.
- **The added worker stays provisioning**: your pool or quota has no room for another VM of the pool size. Check **Usage & limits**.

## Clean up

To remove the worker, lower **Desired** again and click **Apply**. You can also
delete the cluster.

## Related tutorials

- [Create a Managed Cluster in the console](managed-kubernetes-cluster.md)
- [Create a Managed Cluster from chat](../ai-agents/agent-kubernetes-cluster.md)
- [Cluster management](../../cluster-management.md)
