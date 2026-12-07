---
title: Self-host n8n in your Project
description: Run n8n, the workflow automation tool, in your Project from one YAML file. It has a 5 GB volume, a Deployment that can write its data, and an HTTPS address with no public IP.
sidebar_position: 122
wrapperClassName: tutorial-page
---

# Self-host n8n in your Project

This tutorial is for a Project member who wants to run n8n, the workflow
automation tool. After you read it, you can run n8n in your Project on an
HTTPS address.

You apply one file with three objects:

- **A PersistentVolumeClaim**: a 5 GB volume for the data of n8n.
- **A Deployment**: the `n8nio/n8n` image with `securityContext.fsGroup: 1000`.
  n8n runs as user 1000 and must be able to write to its volume.
- **A ClusterIP Service**: it has the annotation
  `service.nlb.kube-dc.com/expose-route: https`.

On kube-dc.cloud, n8n rolled out in about 25 seconds. The health check
answered over HTTPS, and the owner setup screen of n8n opened on its address.

## Before you start

You need the following:

- A Project and its **Project console**, or `kubectl` with your Project
  kubeconfig.
- Free resources in your pool: about 0.1–1 vCPU, 0.5–1 GiB of memory, and
  5 GB of disk.

## Write the file

Save these objects as `n8n.yaml`:

```yaml
apiVersion: v1
kind: PersistentVolumeClaim
metadata: {name: reels-n8n-data}
spec:
  accessModes: [ReadWriteOnce]
  storageClassName: rbd-vm
  resources: {requests: {storage: 5Gi}}
---
apiVersion: apps/v1
kind: Deployment
metadata: {name: reels-n8n}
spec:
  selector: {matchLabels: {app: reels-n8n}}
  strategy: {type: Recreate}
  template:
    metadata: {labels: {app: reels-n8n}}
    spec:
      securityContext: {fsGroup: 1000}
      containers:
      - name: n8n
        image: n8nio/n8n:2.50.4
        env: [{name: N8N_PROXY_HOPS, value: "1"}]
        ports: [{containerPort: 5678}]
        resources: {requests: {cpu: 100m, memory: 512Mi}, limits: {cpu: "1", memory: 1Gi}}
        volumeMounts: [{name: data, mountPath: /home/node/.n8n}]
      volumes: [{name: data, persistentVolumeClaim: {claimName: reels-n8n-data}}]
---
apiVersion: v1
kind: Service
metadata:
  name: reels-n8n
  annotations: {service.nlb.kube-dc.com/expose-route: https}
spec:
  selector: {app: reels-n8n}
  ports: [{port: 80, targetPort: 5678}]
```

![The file shows a PersistentVolumeClaim, a Deployment with fsGroup 1000 and the image n8nio/n8n:2.50.4, and a Service with expose-route https](../../images/tutorials/self-host-n8n-1-file.jpg)

## Apply the file

To apply the file and wait for the rollout, run these commands:

```bash
kubectl apply -f n8n.yaml
kubectl rollout status deploy/reels-n8n --timeout=10m
```

## Check n8n over HTTPS

1. Call the health check:

   ```bash
   curl -s https://reels-n8n-<organization>-<project>.<domain>/healthz
   ```

   - `<organization>` and `<project>`: the names of your Organization and
     Project.
   - `<domain>`: the domain of your Kube-DC installation, for example
     `kube-dc.cloud`.

   The answer is `{"status":"ok"}`.

2. Open the same address in a browser.
3. Create the owner account.

![The Set up owner account screen of n8n on its HTTPS address](../../images/tutorials/self-host-n8n-2-setup.jpg)

## Resource use

n8n requests 0.1 vCPU and 512 MiB of memory, and may use up to 1 vCPU and
1 GiB. It also uses a 5 GB disk. HTTPS goes through the shared gateway, so n8n
uses no public IP.

## Troubleshooting

Use these checks when n8n does not start or answer:

- **`EACCES: permission denied, open '/home/node/.n8n/config'` and
  CrashLoopBackOff**: root owns the disk. Set `securityContext.fsGroup: 1000`.
  This example uses a Deployment, which can set it.
- **"n8n is starting up" or "Cannot GET /"**: the first start runs database
  migrations. Wait a minute.
- **Webhook URLs show `localhost`**: set `WEBHOOK_URL` to your HTTPS address
  in `env`.

## Clean up

To delete n8n and its data, run these commands:

```bash
kubectl delete svc,deploy reels-n8n
kubectl delete pvc reels-n8n-data
```

## Related pages

- [Put an app on HTTPS without a public IP](../networking/https-hostname-no-public-ip.md)
- [Run WordPress with a managed database](wordpress-step-by-step.md)
- [Self-host Gitea with a managed database](self-host-gitea.md)
- [What a PersistentVolumeClaim is](../kubernetes-tips/what-a-pvc-is.md)
