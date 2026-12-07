---
title: The Kubernetes control plane
description: A Kubernetes cluster is a control plane plus worker nodes. On Kube-DC, a Managed Cluster has no fee per cluster, and its control plane runs in your pool.
sidebar_position: 150
wrapperClassName: tutorial-page
---

# The Kubernetes control plane

This page is for a Project member who plans a Managed Cluster. After you read
it, you can name the parts of a control plane and know what it uses from
your pool on Kube-DC.

## The two halves of a cluster

Every Kubernetes cluster has two halves:

- **Control plane**: the brain of the cluster. It holds the API server that
  you talk to, etcd (the database that stores every object), the scheduler
  that places pods, and the controllers that keep the desired state.
- **Worker nodes**: the muscle of the cluster. They run your pods.

![The control plane is the brain with the API server, etcd, the scheduler, and the controllers, and the worker nodes are the muscle](../../images/tutorials/control-plane-explained-1-two-halves.jpg)

## Hosted control planes

A hosted control plane can be cheap to run, because many control planes
share the same hosts as ordinary containers.

On Kube-DC, there is no fee per cluster. The control plane runs in your pool.
On kube-dc.cloud, with default settings, it used about 1.5 CPU and 3 GB of
the pool. That control plane had two API server replicas, three etcd
members, and controllers.

## Related tutorials

- [Create a Managed Cluster in the console](../managed-clusters/managed-kubernetes-cluster.md)
- [Add workers to a Managed Cluster](../managed-clusters/cluster-add-workers.md)
- [Cluster management](../../cluster-management.md)
