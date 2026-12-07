---
title: Create a Managed Cluster from chat
description: Ask an AI agent connected to Kube-DC for a Managed Cluster. The agent calls one tool, waits, and reports a Ready cluster with one worker.
sidebar_position: 70
wrapperClassName: tutorial-page
---

# Create a Managed Cluster from chat

This tutorial is for a Project member who uses an AI agent, such as Claude
Code, with the Kube-DC MCP server. After you read it, you can ask the agent
for a Managed Cluster, a Kubernetes cluster that Kube-DC runs for you.

The agent calls one tool, `create_cluster`, and waits in the background. On
kube-dc.cloud, the agent reported a Ready cluster on Kubernetes v1.36.1 with
one worker 7 minutes 55 seconds after the message.

## Before you start

You need the following:

- An agent connected to your Project. See
  [Connect Claude Code to your Project](../get-started/connect-claude-code.md).
- Free CPU, memory, and storage in your plan. The default cluster with one
  worker needs about 2.5 vCPU and 6 GiB of memory. See
  [Resources used](#resources-used).

## Ask for the cluster

In your message, say that you agree to what the cluster creates. Without that,
the agent asks you first. Send a message like this one:

```text
Create a managed Kubernetes cluster called reels-cluster with the defaults and one worker (I agree to what that creates, go ahead), wait until it is ready, then tell me in three short lines what I got.
```

The agent calls `create_cluster`. Kube-DC starts the control plane and the
worker machine, and the agent waits in the background.

![The agent called the Kube-DC tool once and waits for background work](../../images/tutorials/agent-kubernetes-cluster-1-prompt.jpg)

## Wait for the cluster

The control plane starts first. Then the worker virtual machine boots and
joins the cluster. In this example, the agent reports the following:

- **Status**: `reels-cluster` is Ready on Kubernetes v1.36.1.
- **API**: an HTTPS address on port 443, with 1 of 1 workers ready.
- **Default sizing**: 2 control plane replicas, 3 etcd members, and a worker
  with 1 CPU, 3Gi of memory, and a 20Gi disk. The agent says that it did not
  check these values against the live cluster.

The API address has this form:

```text
https://reels-cluster-cp-<organization>-<project>.<domain>:443
```

In the address, `<organization>` and `<project>` are the names of your
Organization and Project. `<domain>` is the domain of your Kube-DC
installation, for example `kube-dc.cloud`.

![The agent reports reels-cluster Ready on Kubernetes v1.36.1 with its API address, 1 of 1 workers ready, and the default sizing](../../images/tutorials/agent-kubernetes-cluster-2-answer.jpg)

## Check the cluster in the console

1. Go to **Managed clusters**. The cluster has the status **Ready**, the
   control plane is **Ready**, and the workers show 1/1.
2. Open the cluster. The **Overview** tab shows a control plane of 2 replicas
   that Kube-DC manages. It also shows Kubernetes v1.36.1 and the API
   endpoint over HTTPS on port 443.
3. Open the **Workers** tab. It shows one worker with 1 vCPU and 3 GiB.

![The Managed clusters page lists reels-cluster with v1.36.1, Ready, and workers 1/1](../../images/tutorials/agent-kubernetes-cluster-3-console-list.jpg)

![The Overview tab shows the phase Ready, a control plane of 2 replicas Ready, the API endpoint, and Kubernetes v1.36.1](../../images/tutorials/agent-kubernetes-cluster-4-console-overview.jpg)

To get the kubeconfig, click **Kubeconfig** on the cluster page.

## Resources used

The cluster uses these resources from your plan:

| Resource | Amount |
|---|---|
| CPU | 1.56 vCPU for the control plane and 1 vCPU for the worker |
| Memory | 3.01 GiB for the control plane and 3 GiB for the worker |
| Storage | 20 GiB worker disk, plus the etcd volumes |
| Public IPv4 | 0 |

The control plane values are the total on the **Overview** tab of this
cluster. They come from the same Project quota as your other workloads. There
is no separate fee for the cluster.

## Common problems

The following problems can occur:

- **The agent asks before it creates the cluster.** This is intended, because
  a cluster uses a visible part of your plan. Confirm, or say so in the
  message, as the example does.
- **The agent says that the cluster can need 10 to 20 minutes.** The tool gives that
  estimate. On kube-dc.cloud, this cluster took 7 minutes 55 seconds. A
  cluster created in the console took 7 minutes 26 seconds.
- **The worker is short on memory.** The default worker has 3 GiB. The
  **Workers** tab showed 95% memory in use right after the cluster was Ready.
  For more than a test, ask for a bigger worker or more workers.
- **The agent asks you to sign in.** The MCP server needs authentication
  first. Type `/mcp`, select the server, and select **Authenticate**.

## Delete the cluster

1. On the cluster page, open the **…** menu.
2. Select **Delete cluster**.
3. Optional: select **Save a final etcd snapshot before deleting**.
4. Type the cluster name to confirm.

The platform removes the control plane and the worker VMs, including the
worker disks.

## Related tutorials

- [Create a Managed Cluster in the console](../managed-clusters/managed-kubernetes-cluster.md)
- [Add workers to a Managed Cluster](../managed-clusters/cluster-add-workers.md)
- [The Kubernetes control plane](../kubernetes-tips/control-plane-explained.md)
