---
title: Your Project is its own network
description: Every Kube-DC Project has a dedicated private network with its own VPC and subnet. Pods and VMs in the Project reach each other directly, and other Projects have networks of their own.
sidebar_position: 114
wrapperClassName: tutorial-page
---

# Your Project is its own network

This page is for a Project member who wants to know how the network of a
Project works. After you read it, you can find the subnet of your Project and
the addresses of your pods on it.

Kube-DC gives every Project a dedicated private network, with its own VPC and
subnet. Pods and VMs in the Project get addresses from it and reach each other
directly. Another Project has a network of its own. It does not reach yours
unless you expose something. On kube-dc.cloud, the subnet of the Project was
`10.2.0.0/24`. Two nginx pods got `10.2.0.59` and `10.2.0.60`, and the
Project console reached one of them by that address.

## Find the subnet of your Project

1. In the console, open the account menu and select **Manage organization**.
2. Select **Projects**, then your Project.

**CIDR block** is the subnet of the Project.

![The Project details show the namespace, the CIDR block 10.2.0.0/24, and the egress network cloud](../../images/tutorials/project-own-network-1-subnet.jpg)

## List the addresses of the pods

The Project address of a pod is in the pod annotation
`default.<namespace>.ovn.kubernetes.io/ip_address`. The field `.status.podIP`
shows a separate platform address. To list the Project addresses, run these
commands in the Project console:

```bash
A='default\.<organization>-<project>\.ovn\.kubernetes\.io/ip_address'
kubectl get pods -l app=reels-net \
  -o custom-columns=POD:.metadata.name,PROJECT-IP:.metadata.annotations.$A
```

`<organization>-<project>` is the namespace of your Project. Keep the
backslashes before the dots.

![Two pods with the Project IPs 10.2.0.59 and 10.2.0.60](../../images/tutorials/project-own-network-2-pod-ips.jpg)

## Reach a pod directly

Anything in the Project reaches the pods directly. For example, from the
Project console, run this command:

```bash
curl -s http://10.2.0.59 | grep -o '<title>.*</title>'
```

The pod answers with the title of the nginx page:

```text
<title>Welcome to nginx!</title>
```

![The Project console shows curl returning the title Welcome to nginx!](../../images/tutorials/project-own-network-3-curl.jpg)

In practice, call Services by name (`http://<service>`), not by pod address.

## Why the Project network matters

The Project network gives you these properties:

- **One Project for each client or stage**: each Project gets its own network
  and its own access, isolated by default. See
  [Create a Project for a client from chat](../get-started/agent-client-project.md).
- **VMs and containers together**: a VM in the Project is on the same network
  as its pods and managed databases. See
  [Connect a VM to a managed database over the private network](vm-db-private-network.md).
- **Nothing is public until you expose it**: use an HTTPS hostname through the
  gateway, a LoadBalancer on a public IP, or a floating IP.

Kubernetes NetworkPolicy is not available to Project roles. The Project
network itself is the boundary.

Every Project comes with its network, at no extra cost in your plan.

## Related pages

- [Reach a private service without port-forward](no-port-forward-needed.md)
- [Connect a VM to a managed database over the private network](vm-db-private-network.md)
- [Namespaces and Projects](../get-started/namespaces-and-projects.md)
- [Networking overview](../../networking-overview.md)
