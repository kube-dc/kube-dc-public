---
title: Ingress, LoadBalancer, and NodePort compared
description: Compare three ways to open a Kubernetes Service to the outside in a Kube-DC Project. Learn what each one gives you, what it uses from your plan, and which one to pick.
sidebar_position: 66
wrapperClassName: tutorial-page
---

# Ingress, LoadBalancer, and NodePort compared

This tutorial is for a Project member who publishes an app. After you read
it, you can choose how to open a Service to clients outside its namespace.

The three options work as follows:

- **NodePort**: opens a high port on every node.
- **LoadBalancer**: gives the Service its own IP address, for any TCP or UDP
  port.
- **Ingress**: shares one entry point between many apps and routes by
  hostname. On Kube-DC, a gateway route has the Ingress role. One annotation
  on a plain Service gives it a hostname and an HTTPS certificate.

For a web app, use the gateway route. For other ports, use a LoadBalancer.
NodePort does not help here, because the nodes of a Project are private.

## Prerequisites

You need the following:

- `kubectl` for your Project. In the console, open your Project and click
  **Open project console**.
- For the LoadBalancer test: one free public IPv4 address in your plan.

## Start a test app

Run this command:

```bash
kubectl create deployment reels-web --image=nginx:alpine --port=80
```

## Try a NodePort

Expose the app and look at the port:

```bash
kubectl expose deploy reels-web --port=80 --type=NodePort --name=reels-nodeport
kubectl get svc reels-nodeport
```

The Service gets a port between 30000 and 32767 on every node, in this
example 32218. In a Kube-DC Project, the nodes have private addresses. On
kube-dc.cloud, that port did not answer, from the internet or from the
Project console.

![The Service reels-nodeport has type NodePort and port 80:32218/TCP](../../images/tutorials/ingress-loadbalancer-nodeport-1-nodeport.jpg)

## Try a LoadBalancer

The annotation asks for a public address. It must be there when the Service
is created. Save this manifest as `lb.yaml`:

```yaml
apiVersion: v1
kind: Service
metadata:
  name: reels-lb
  annotations:
    network.kube-dc.com/external-network-type: public
spec:
  type: LoadBalancer
  selector:
    app: reels-web
  ports:
    - port: 80
```

Apply the file:

```bash
kubectl apply -f lb.yaml
```

About half a minute later, the Service has a public IPv4 address. To read
the address and test the app, run these commands:

```bash
kubectl get svc reels-lb
curl -sI http://<address> | head -1
```

Replace `<address>` with the address in the `EXTERNAL-IP` column.

![reels-lb has the address 198.51.100.31, and curl returns HTTP/1.1 200 OK](../../images/tutorials/ingress-loadbalancer-nodeport-2-loadbalancer.jpg)

## Try a gateway route

Create a plain Service and add one annotation:

```bash
kubectl expose deploy reels-web --port=80 --name=reels-web
kubectl annotate svc reels-web \
  service.nlb.kube-dc.com/expose-route=https
```

![The output says service/reels-web annotated](../../images/tutorials/ingress-loadbalancer-nodeport-3-annotate.jpg)

To read the hostname that the platform gave the Service and open it over
HTTPS, run these commands:

```bash
H=$(kubectl describe svc reels-web | grep -om1 'reels-web-.*cloud'); echo $H
curl -sI https://$H | head -1
```

The `grep` pattern matches a hostname that ends in `cloud`, as on
kube-dc.cloud. The hostname has the form
`reels-web-<organization>-<project>.<domain>`, where `<domain>` is the domain
of your Kube-DC installation. On kube-dc.cloud, the hostname was there 11
seconds after the annotation. HTTPS answered with a valid certificate in
under a minute.

![The hostname of reels-web and the answer HTTP/2 200](../../images/tutorials/ingress-loadbalancer-nodeport-4-https.jpg)

## Compare the three

Run this command:

```bash
kubectl get svc -l app=reels-web
```

The output is:

```text
NAME            TYPE          EXTERNAL-IP
reels-lb        LoadBalancer  198.51.100.31
reels-nodeport  NodePort      <none>
reels-web       ClusterIP     <none>
```

![reels-lb is a LoadBalancer with address 198.51.100.31, reels-nodeport is a NodePort with none, and reels-web is a ClusterIP with none](../../images/tutorials/ingress-loadbalancer-nodeport-5-all.jpg)

The following table compares the three options:

| Option | Reachable from the internet | Address | TLS | Use it for |
|---|---|---|---|---|
| NodePort | No (private nodes) | None | None | Nothing on Kube-DC |
| LoadBalancer, public | Yes, any TCP or UDP port | Its own IPv4 | Your app handles it | Databases, game servers, gRPC, any non-HTTP port |
| Gateway route | Yes, HTTP and HTTPS | A hostname, no IP | Automatic certificate | Web apps and APIs |

## Plan usage

The following table shows what each option uses from your plan:

| Option | From your plan |
|---|---|
| NodePort | Nothing |
| LoadBalancer, public | One public IPv4 address (Dev Pool and Pro Pool include 1, Scale Pool includes 3) |
| Gateway route | Nothing: no IP address, and the certificate is included |

## Troubleshooting

These are the usual problems:

- **The LoadBalancer got an address that starts with 100**: without the
  `external-network-type: public` annotation, a LoadBalancer gets a
  cloud-network address. It answers inside the cloud, not from the internet.
  You cannot add the annotation later. Delete the Service and create it again
  with the annotation.
- **No address appears**: a public address comes from the public IPv4
  addresses of your plan. On the Project overview, check that one is free, or
  release an address that you no longer use.
- **You created an Ingress object and nothing happens**: a plain Ingress
  needs your own ingress controller in the Project. The gateway route gives
  the same result with one annotation and no controller.
- **The NodePort does not answer**: this is expected. The nodes of a Project
  are private, and you cannot list them. Use one of the other two options.
- **Your app speaks TLS itself**: set the annotation to `tls-passthrough`
  instead of `https`. The gateway then hands the connection to your app
  untouched. The value `http` publishes plain HTTP.
- **The browser warns about the certificate**: the certificate is issued
  after the hostname is published. Wait a minute and reload.

## Clean up

Delete the Services and the Deployment:

```bash
kubectl delete svc reels-web reels-lb reels-nodeport
kubectl delete deployment reels-web
```

When you delete `reels-lb`, its public address is released. When you delete
`reels-web`, its hostname and certificate are removed.

## Related pages

- [Put an app on HTTPS without a public IP](../networking/https-hostname-no-public-ip.md)
- [Open a non-HTTP port on a public address](../networking/load-balancer-tcp-port.md)
- [Give a VM a public floating IP](../virtual-machines/vm-floating-ip.md)
- [Service exposure](../../service-exposure.md)
