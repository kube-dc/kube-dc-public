---
title: Host a static site with HTTPS
description: Put the files of a site in a ConfigMap, serve them with nginx, and annotate the Service. Kube-DC publishes the site on a hostname with a certificate, with no public IP.
sidebar_position: 119
wrapperClassName: tutorial-page
---

# Host a static site with HTTPS

This tutorial is for a Project member who wants to publish a small static
site. After you read it, you can serve the site with nginx on an HTTPS
hostname with a certificate.

You serve the files with nginx and give its Service one annotation,
`service.nlb.kube-dc.com/expose-route: https`. Kube-DC publishes the Service
through the shared gateway, with a certificate. You need no public IP and no
certificate to buy. On kube-dc.cloud, the page answered on HTTPS about two
minutes after the Service was applied.

For a small site, the files can live in a ConfigMap, up to about 1 MB. For a
bigger site, build an image with the files in it, or deploy it from GitHub.

## Before you start

You need a Project, and `kubectl` for it: open your Project and click
**Open project console**.

## Put the files in a ConfigMap

To create a page and store it in a ConfigMap, run these commands:

```bash
echo '<h1>Hello from my static site</h1>' > index.html
kubectl create configmap reels-html --from-file=index.html
```

![The Project console shows index.html and configmap/reels-html created](../../images/tutorials/static-site-https-1-configmap.jpg)

## Serve the files with nginx

1. Save the Deployment as `site.yml`:

   ```yaml
   apiVersion: apps/v1
   kind: Deployment
   metadata:
     name: reels-site2
   spec:
     selector:
       matchLabels: {app: reels-site2}
     template:
       metadata:
         labels: {app: reels-site2}
       spec:
         containers:
         - name: web
           image: nginx:1.27-alpine
           volumeMounts:
           - name: html
             mountPath: /usr/share/nginx/html
         volumes:
         - name: html
           configMap: {name: reels-html}
   ```

2. Apply the file with this command:

   ```bash
   kubectl apply -f site.yml
   ```

## Publish the site

1. Save the Service with the annotation as `svc.yml`:

   ```yaml
   apiVersion: v1
   kind: Service
   metadata:
     name: reels-site2
     annotations:
       service.nlb.kube-dc.com/expose-route: https
   spec:
     selector: {app: reels-site2}
     ports:
     - port: 80
   ```

   ![svc.yml with the annotation service.nlb.kube-dc.com/expose-route: https](../../images/tutorials/static-site-https-2-service.jpg)

2. Apply the file with this command:

   ```bash
   kubectl apply -f svc.yml
   ```

3. After a minute or two, open the address:

   ```bash
   curl -s https://reels-site2-<organization>-<project>.<domain>
   ```

   - `<organization>` and `<project>`: the names of your Organization and
     Project.
   - `<domain>`: the domain of your Kube-DC installation, for example
     `kube-dc.cloud`.

The site answers over HTTPS:

```text
<h1>Hello from my static site</h1>
```

![curl over HTTPS returns Hello from my static site](../../images/tutorials/static-site-https-3-https.jpg)

## Change the site

1. Update the ConfigMap with this command:

   ```bash
   kubectl create configmap reels-html --from-file=index.html --dry-run=client -o yaml | kubectl apply -f -
   ```

2. Restart the Deployment with this command:

   ```bash
   kubectl rollout restart deploy/reels-site2
   ```

## Resource use

The site uses one small nginx pod. With no resources set, it gets the default
size of the Project: 500m CPU and 512 MiB. For a static site, set smaller
requests in the Deployment. The site uses no public IPv4, and kube-dc.cloud
has no traffic charges.

## Troubleshooting

Use these checks when the site does not answer:

- **The address does not answer yet**: the certificate is issued after the
  Service gets its route, usually in 1 to 3 minutes.
- **404 from nginx**: the file must have the name `index.html`, or you must
  open its path.
- **The site is bigger than a ConfigMap**: build an image with the files in
  it, or see [Deploy an app from GitHub with HTTPS](deploy-from-github.md).

## Clean up

To delete the example, run these commands:

```bash
kubectl delete svc,deploy reels-site2
kubectl delete configmap reels-html
```

## Related pages

- [Put an app on HTTPS without a public IP](../networking/https-hostname-no-public-ip.md)
- [Deploy an app from GitHub with HTTPS](deploy-from-github.md)
- [ConfigMap and Secret compared](../kubernetes-tips/configmap-vs-secret.md)
- [Service exposure](../../service-exposure.md)
