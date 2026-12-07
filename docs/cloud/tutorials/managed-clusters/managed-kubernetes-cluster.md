---
title: Create a Managed Cluster in the console
description: Create a Managed Cluster in the Kube-DC console with the default settings. You get a managed control plane, one worker, and a kubeconfig that you can download.
sidebar_position: 23
wrapperClassName: tutorial-page
---

# Create a Managed Cluster in the console

This tutorial is for a Project member who needs a dedicated Kubernetes cluster.
After you read it, you can create a Managed Cluster with the default settings,
download its kubeconfig, and run a pod in it.

You open **Managed clusters**, click **Create cluster**, enter a name, and keep
the defaults. On kube-dc.cloud, the cluster was Ready with one worker 7 minutes
26 seconds after the click on **Create cluster**.

## Before you start

You need the following:

- A Project.
- Free CPU, memory, and storage in your plan. The default cluster reserves about 2.5 vCPU and 6 GiB of memory in total. For details, see the resources section of this page.
- `kubectl` on your computer, or the Project console in the browser, which has `kubectl` installed.

## Create the cluster

1. In the console, open your Project and go to **Managed clusters**.
2. Click **Create cluster**. The **Create managed cluster** dialog has three steps: **Cluster**, **Workers**, and **Network & add-ons**.
3. Enter a **Cluster name**, for example `reels-k8s`.
4. Keep the defaults: Kubernetes `v1.36.1`, 2 control-plane replicas, API endpoint mode **Project internal**, and **Public HTTPS API endpoint** selected.
5. Click **Continue**.

   ![The Cluster step with the name reels-k8s, Kubernetes v1.36.1, 2 control-plane replicas, and a Project internal API with a public HTTPS endpoint](../../images/tutorials/managed-kubernetes-cluster-1-cluster-step.jpg)

6. On **Workers**, keep the default pool: name `workers`, 1 worker, 1 vCPU, 3Gi of memory, and a 20 GiB disk.
7. Click **Continue**.

   ![The Workers step with the pool name workers, 1 worker, 1 vCPU per worker, and 3Gi of memory per worker](../../images/tutorials/managed-kubernetes-cluster-2-workers-step.jpg)

8. On **Network & add-ons**, keep the pod CIDR `10.244.0.0/16` and the service CIDR `10.96.0.0/16`. The default add-ons are Cilium, CoreDNS, and the KubeVirt CSI driver.
9. Check the summary and click **Create cluster**.

   ![The Network and add-ons step with pod CIDR 10.244.0.0/16, service CIDR 10.96.0.0/16, etcd encryption off, and the Create cluster button](../../images/tutorials/managed-kubernetes-cluster-3-network-step.jpg)

## Wait for the cluster

Follow the status in **Managed clusters**. The cluster starts as
**Provisioning**. On kube-dc.cloud, the control plane was **Ready** after about
4 minutes, and the worker joined at 7 minutes 26 seconds.

![The Managed clusters list shows reels-k8s v1.36.1 as Provisioning, with the control plane Ready and 0 of 1 workers](../../images/tutorials/managed-kubernetes-cluster-4-provisioning.jpg)

1. When the status is **Ready**, click the cluster name. The **Overview** tab shows the phase, the control-plane replicas, and the API endpoint.

   ![The cluster page of reels-k8s shows Ready, 2 control-plane replicas Ready, an HTTPS API endpoint, and Kubernetes v1.36.1](../../images/tutorials/managed-kubernetes-cluster-5-ready.jpg)

2. Open the **Workers** tab. It shows the worker node and the pool `workers`, with desired 1 and ready 1/1.

   ![The Workers tab shows one worker node, its utilization, and the pool workers with 1 of 1 ready](../../images/tutorials/managed-kubernetes-cluster-6-workers-tab.jpg)

## Get the kubeconfig and run a pod

1. Click **Kubeconfig**. The **Cluster kubeconfig** dialog shows the file, with a copy button and a download button.

   ![The Cluster kubeconfig dialog with the file contents and the copy and download buttons](../../images/tutorials/managed-kubernetes-cluster-7-kubeconfig.jpg)

   The console says: "This file grants cluster administrator access." Keep the file private.

2. Point `kubectl` at the file and start a pod:

   ```bash
   export KUBECONFIG=reels-k8s.yaml
   kubectl run hello --image=nginx
   kubectl get pods
   ```

   The output shows `pod/hello created`, then the pod `hello` as `1/1 Running`.

   ![A terminal shows pod/hello created, then kubectl get pods shows hello 1/1 Running](../../images/tutorials/managed-kubernetes-cluster-8-kubectl.jpg)

The kubeconfig is also in a Secret named `<cluster>-kubeconfig` in your
Project. Replace `<cluster>` with the cluster name. To save it from the Project
console, run:

```bash
kubectl get secret reels-k8s-kubeconfig -o jsonpath='{.data.value}' | base64 -d > reels-k8s.yaml
```

## What you get

The default cluster has these parts:

- A Kubernetes `v1.36.1` cluster with the status **Ready**, a managed control plane of 2 replicas, and a dedicated etcd of 3 members.
- One worker pool, `workers`, with 1 worker: 1 vCPU, 3 GiB of memory, and a 20 GiB disk. The worker is a virtual machine in your Project.
- An API endpoint over HTTPS on port 443. It does not use a public IPv4 address.
- A kubeconfig with cluster administrator access, on the cluster page.

## Resources used from your plan

The default cluster uses these resources:

| Resource | Amount |
|---|---|
| CPU | 1.5 vCPU for the control plane and 1 vCPU for the worker |
| Memory | 3.02 GiB for the control plane and 3 GiB for the worker |
| Storage | 20 GiB worker disk and 3 × 2 GiB for etcd |
| Public IPv4 | 0 |

The control-plane values are the **Total requests** on the **Overview** tab.
They come out of the same Project quota as your other workloads. The console
says: "Control plane, etcd and rollout headroom consume capacity beyond the
workers."

## Delete the cluster

1. On the cluster page, open the **…** menu.
2. Select **Delete cluster**. The dialog offers **Save a final etcd snapshot before deleting**, selected by default.
3. Type the cluster name to confirm.

The platform removes the control plane and the worker VMs, including the worker
disks.

## Troubleshooting

The following problems can occur:

- **The status stays Provisioning**: this is normal for the first minutes. The control plane starts first, then the worker VM boots and joins. On kube-dc.cloud, the whole process took 7 minutes 26 seconds.
- **The cluster is not created, or the worker never becomes Ready**: make sure that the Project has enough free CPU, memory, and storage. The default cluster needs about 2.5 vCPU and 6 GiB of memory.
- **The worker is short on memory**: with the default 3 GiB worker, the **Workers** tab showed 95% memory in use right after the cluster was Ready. For anything bigger than a test, raise **Memory per worker** in the wizard, or add a worker to the pool.

## Related tutorials

- [Add workers to a Managed Cluster](cluster-add-workers.md)
- [Requests and limits](../kubernetes-tips/requests-vs-limits.md)
- [Connect Claude Code to your Project](../get-started/connect-claude-code.md)
- [Cluster management](../../cluster-management.md)
