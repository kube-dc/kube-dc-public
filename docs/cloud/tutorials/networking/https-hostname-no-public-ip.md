---
title: Put an app on HTTPS without a public IP
description: Give a running app an HTTPS hostname and a certificate with a ClusterIP Service and one annotation. The app uses no public IP and no load balancer.
sidebar_position: 5
wrapperClassName: tutorial-page
---

# Put an app on HTTPS without a public IP

This tutorial is for a Project member who runs an app as a Deployment. After
you read it, you can publish the app on an HTTPS hostname with a certificate,
without a public IP or a load balancer.

You give the app a ClusterIP Service and add one annotation. Kube-DC then gives
the Service a hostname and a certificate. On kube-dc.cloud, HTTPS answered
about 20 seconds after the annotation.

## Before you start

You need the following:

- A Project with an app that runs as a Deployment. In this example, the
  Deployment is `reels-hello` and it listens on port `8080`.
- `kubectl` for your Project. The Project console has it ready: open your
  Project and click **Open project console**.

## Expose the app

1. Check that the app runs:

   ```bash
   kubectl get deploy reels-hello
   ```

2. Give the app a ClusterIP Service with this command:

   ```bash
   kubectl expose deploy reels-hello --port 80 --target-port 8080
   ```

   ![The Project console shows reels-hello 1/1 ready and kubectl expose creating the Service](../../images/tutorials/https-hostname-no-public-ip-1-expose.jpg)

3. Add the annotation that requests an HTTPS route:

   ```bash
   kubectl annotate svc reels-hello service.nlb.kube-dc.com/expose-route=https
   ```

   ![The Project console shows the Service annotated with service.nlb.kube-dc.com/expose-route=https](../../images/tutorials/https-hostname-no-public-ip-2-annotate.jpg)

## Read the hostname

Kube-DC writes the hostname into the Service annotations. To read it, run this
command:

```bash
kubectl get svc reels-hello -o jsonpath='{.metadata.annotations}' | tr ',' '\n' | grep -i host
```

Run the command again until a hostname shows. The hostname has the form
`<service>-<organization>-<project>.<domain>`:

- `<service>`: the name of the Service.
- `<organization>`: the name of your Organization.
- `<project>`: the name of your Project.
- `<domain>`: the domain of your Kube-DC installation, for example `kube-dc.cloud`.

![The Project console shows the Service annotations with the hostname of reels-hello](../../images/tutorials/https-hostname-no-public-ip-3-hostname.jpg)

## Call the app over HTTPS

This loop waits until the certificate is ready and then prints the page:

```bash
until curl -sf -m 5 https://reels-hello-<organization>-<project>.<domain>; do sleep 3; done
```

The app answers over HTTPS:

```text
Hello from Kube-DC: HTTPS, no public IP
```

![The Project console shows curl over HTTPS returning Hello from Kube-DC: HTTPS, no public IP](../../images/tutorials/https-hostname-no-public-ip-4-https-answers.jpg)

## Check the Service

To confirm that the app has no public IP, run this command:

```bash
kubectl get svc reels-hello
```

The Service stays a ClusterIP Service with no external IP:

```text
NAME          TYPE        CLUSTER-IP       EXTERNAL-IP   PORT(S)   AGE
reels-hello   ClusterIP   10.101.207.201   <none>        80/TCP    38s
```

![The Project console shows reels-hello as a ClusterIP Service with EXTERNAL-IP none](../../images/tutorials/https-hostname-no-public-ip-5-no-external-ip.jpg)

The app uses no public IPv4 address and no load balancer from your plan.

## Troubleshooting

Use these checks when the hostname or HTTPS does not work:

- **No hostname in the annotations**: Kube-DC writes it after the route and
  the certificate are ready. Wait a few seconds and read the annotations again.
- **`curl` fails after the hostname appears**: the certificate can still be in
  progress. The `until` loop retries every 3 seconds.
- **HTTPS returns an error page**: check that `--target-port` is the port your
  container listens on. Check that the Service selects your pods with
  `kubectl get endpoints reels-hello`.

## Related pages

- [Find why a pod keeps crashing](../kubernetes-tips/debug-crashing-pod.md)
- [Reach a private service without port-forward](no-port-forward-needed.md)
- [Service exposure](../../service-exposure.md)
