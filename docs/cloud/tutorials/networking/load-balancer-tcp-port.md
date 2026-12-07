---
title: Open a non-HTTP port on a public address
description: Create a LoadBalancer Service with the public network annotation. Kube-DC gives it a public IPv4 and forwards its ports to your pods.
sidebar_position: 98
wrapperClassName: tutorial-page
---

# Open a non-HTTP port on a public address

This tutorial is for a Project member who runs an app on a TCP or UDP port
that is not HTTP. After you read it, you can give the app a public IPv4
address.

You create a Service of type `LoadBalancer` with the annotation
`network.kube-dc.com/external-network-type: public`. Kube-DC gives the Service
a public IPv4 and forwards its ports to your pods. On kube-dc.cloud, a small
TCP service on port 9000 got a public address about 13 seconds after
`kubectl apply`, and answered on it.

Web apps do not need this. An HTTP or HTTPS Service gets a hostname and a
certificate through the shared gateway, with no public IP. See
[Put an app on HTTPS without a public IP](https-hostname-no-public-ip.md).

## Before you start

You need the following:

- A Project, and `kubectl` for it: open your Project and click
  **Open project console**.
- One free public IPv4 in your quota. A Dev, Pro, or Scale pool includes
  some. Check with the `get_quota` tool or on the **Usage & limits** page.
- An app that listens on a TCP or UDP port.

This example uses a Deployment `reels-tcp` that answers `hello from Kube-DC`
on TCP port 9000. To create it, run this command:

```bash
kubectl create deployment reels-tcp --image=alpine/socat -- \
  socat TCP-LISTEN:9000,fork,reuseaddr SYSTEM:'echo hello from Kube-DC'
```

## Write the Service

The annotation requests a public address. Set it when you create the Service,
because you cannot change it later. Save the Service as `lb.yaml`:

```yaml
apiVersion: v1
kind: Service
metadata:
  name: reels-tcp
  annotations:
    network.kube-dc.com/external-network-type: public
spec:
  type: LoadBalancer
  selector:
    app: reels-tcp
  ports:
  - port: 9000
    protocol: TCP
```

![The Project console shows lb.yaml with the LoadBalancer Service and the public network annotation](../../images/tutorials/load-balancer-tcp-port-1-manifest.jpg)

## Apply the Service and test the port

1. Apply the file with this command:

   ```bash
   kubectl apply -f lb.yaml
   ```

2. Read the address of the Service:

   ```bash
   kubectl get svc reels-tcp -o jsonpath='{.status.loadBalancer.ingress[0].ip}'; echo
   ```

3. Test the port. Replace `<address>` with the address from the previous step:

   ```bash
   curl -s --max-time 5 telnet://<address>:9000
   ```

The port answers on the public address:

```text
hello from Kube-DC
```

![The Service has a public address, and the port answers hello from Kube-DC](../../images/tutorials/load-balancer-tcp-port-2-answers.jpg)

Without the annotation, a LoadBalancer Service in a Project on the cloud
network gets an address from the cloud network. That address is not reachable
from the internet.

## Resource use

The Service uses one public IPv4 for as long as it exists, plus the pods of
your app. kube-dc.cloud has no traffic charges. When you delete the Service,
Kube-DC releases the address.

## Troubleshooting

Use these checks when the Service does not get a public address:

- **No address appears**: no public IPv4 is free in your quota. Free one, or
  use the HTTPS gateway for web traffic.
- **The address starts with 100**: the annotation was missing when you created
  the Service. Delete the Service and create it again with the annotation.
- **Only some clients must connect**: add `spec.loadBalancerSourceRanges` with
  the allowed IPv4 ranges.

## Clean up

To delete the example and release the address, run this command:

```bash
kubectl delete svc,deploy reels-tcp
```

## Related pages

- [Open one VM port to the internet from chat](../ai-agents/agent-expose-vm-port.md)
- [Ingress, LoadBalancer, and NodePort compared](../kubernetes-tips/ingress-loadbalancer-nodeport.md)
- [Reach a private service without port-forward](no-port-forward-needed.md)
- [Public and floating IPs](../../public-floating-ips.md)
