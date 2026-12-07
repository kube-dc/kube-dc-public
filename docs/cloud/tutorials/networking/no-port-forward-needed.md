---
title: Reach a private service without port-forward
description: The Project console runs inside the network of your Project, so it can call a private ClusterIP Service by its name. You do not need kubectl port-forward.
sidebar_position: 30
wrapperClassName: tutorial-page
---

# Reach a private service without port-forward

This tutorial is for a Project member who wants to check a private Service
that has no external address. After you read it, you can call the Service from
the Project console without `kubectl port-forward`.

The Project console runs inside the network of your Project. It can call any
Service by its name, such as `http://reels-private`. Kube-DC refuses
`kubectl port-forward` in a Project, because the standard Project roles do not
include it. On kube-dc.cloud, a ClusterIP Service with no external address
answered `curl` from the console with the nginx page. Nothing was open to the
internet.

## Before you start

You need the following:

- A Project. Open it and click **Open project console**.
- A Service without an external address. This example uses an nginx
  Deployment `reels-private`, exposed with
  `kubectl expose deployment reels-private --port 80`.

## Check that the Service is private

To show the type and the external IP of the Service, run this command:

```bash
kubectl get svc reels-private | awk '{print $1, $2, $4}'
```

The Service has the type `ClusterIP` and no external IP.

![The Project console shows reels-private as ClusterIP with external IP none](../../images/tutorials/no-port-forward-needed-1-private.jpg)

## Try port-forward

This command shows that port-forward is refused in a Project:

```bash
kubectl port-forward svc/reels-private 8080:80
```

The error says that you cannot create the resource `pods/portforward` in the
namespace `<organization>-<project>`. The namespace is the Kubernetes name of
your Project.

![The Project console shows the error that pods/portforward cannot be created in the namespace of the Project](../../images/tutorials/no-port-forward-needed-2-refused.jpg)

## Call the Service by its name

To call the Service from the Project console, run this command:

```bash
curl -s http://reels-private | grep -o '<title>.*</title>'
```

The Service answers with the title of the nginx page:

```text
<title>Welcome to nginx!</title>
```

![The Project console shows curl returning the title Welcome to nginx!](../../images/tutorials/no-port-forward-needed-3-curl.jpg)

The Project console and the private Service use no public IP from your plan.

## Other ways in

This table shows which tool to use for each kind of access:

| You want | Use |
|---|---|
| Look at a private service | The Project console, as on this page |
| A web app for people outside the Project | An HTTPS hostname through the shared gateway. See [Put an app on HTTPS without a public IP](https-hostname-no-public-ip.md). |
| A non-HTTP port from outside | A LoadBalancer Service on a public IPv4. See [Open a non-HTTP port on a public address](load-balancer-tcp-port.md). |
| The desktop or shell of a VM | The VM console in the browser. See [SSH into a VM from the browser](../virtual-machines/vm-ssh-from-browser.md). |

## Clean up

To delete the example, run this command:

```bash
kubectl delete svc,deploy reels-private
```

## Related tutorials

- [Your Project is its own network](project-own-network.md)
- [Ingress, LoadBalancer, and NodePort compared](../kubernetes-tips/ingress-loadbalancer-nodeport.md)
- [Labels and selectors](../kubernetes-tips/labels-and-selectors.md)
