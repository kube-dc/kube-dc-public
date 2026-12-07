---
title: Deploy a Helm chart into your Project
description: Helm is ready in the Project console. Add a chart repository, install the chart into your Project, change a value with helm upgrade, and remove it with helm uninstall.
sidebar_position: 41
wrapperClassName: tutorial-page
---

# Deploy a Helm chart into your Project

This tutorial is for a Project member who wants to install an app from a Helm
chart. After you read it, you can install, upgrade, and remove a chart in your
Project.

Helm is ready in the Project console, signed in with your Project permissions.
The objects of the chart go into your Project, next to your other apps. You do
not set up a cluster first.

## Before you start

You need the following:

- A Project.
- A Project role that can create what the chart contains. The `developer` role
  is enough for Deployments, Services, ConfigMaps, and Secrets. A chart that
  creates roles and role bindings needs the Project `admin` role.
- The Project console: in the console, open your Project and click
  **Open project console**.

## Check Helm

To check that Helm is available, run this command:

```bash
helm version --short
```

![The Project console shows helm version printing v3.22](../../images/tutorials/helm-chart-1-helm-version.jpg)

## Install the chart

1. Add the chart repository. This example uses `podinfo`, a small demo web app:

   ```bash
   helm repo add podinfo https://stefanprodan.github.io/podinfo
   ```

2. Install the chart under a release name:

   ```bash
   helm install reels-web podinfo/podinfo
   ```

   Helm reports the release:

   ```text
   NAME: reels-web
   NAMESPACE: <organization>-<project>
   STATUS: deployed
   REVISION: 1
   ```

   The namespace is the Kubernetes name of your Project.

3. Wait for the rollout, and then list the Deployments:

   ```bash
   kubectl rollout status deploy/reels-web-podinfo
   kubectl get deploy
   ```

   The Deployment of the chart is 1/1 ready, next to the other apps.

![The Project console shows the chart Deployment 1/1 ready next to the other apps](../../images/tutorials/helm-chart-2-running.jpg)

## Change a value

To set two replicas, run these commands:

```bash
helm upgrade reels-web podinfo/podinfo --set replicaCount=2
kubectl rollout status deploy/reels-web-podinfo
```

The Deployment shows 2/2:

```text
NAME                READY   UP-TO-DATE   AVAILABLE   AGE
reels-web-podinfo   2/2     2            2           57s
wordpress           1/1     1            1           23d
wp-db-metrics       1/1     1            1           24d
```

![The Project console shows the Deployment at 2/2 after helm upgrade](../../images/tutorials/helm-chart-3-two-replicas.jpg)

## Remove the release

To remove everything that the chart created, run this command:

```bash
helm uninstall reels-web
```

![The Project console shows that the release reels-web is uninstalled](../../images/tutorials/helm-chart-4-uninstalled.jpg)

## Resource use

The pods of the chart use CPU, memory, and volumes from your plan, like any
other workload. To see what a chart creates before you install it, run this
command:

```bash
helm template reels-web podinfo/podinfo | less
```

## Troubleshooting

Use these checks when a chart does not install or run:

- **You are not sure that the chart fits a Project**: render it and let the
  server check it. This creates nothing:

  ```bash
  helm template my-app ./chart --include-crds --values values.yaml > rendered.yaml
  kubectl apply --dry-run=server -f rendered.yaml
  ```

- **"forbidden" during the install**: the chart creates something that your
  role cannot create, such as roles or cluster-wide objects. A chart with its
  own RBAC needs the Project `admin` role. Cluster-wide objects, such as CRDs
  and ClusterRoles, are not available in a Project. For those, use a
  [Create a Managed Cluster in the console](../managed-clusters/managed-kubernetes-cluster.md).
- **`helm install --wait` returns before the pod is ready**: some charts allow
  one unavailable pod during a rollout. With one replica, Helm has nothing to
  wait for. Use `kubectl rollout status` instead.
- **The notes of the chart tell you to run `kubectl port-forward`**:
  port-forward is not available in a Project. Publish the Service instead. See
  [Put an app on HTTPS without a public IP](../networking/https-hostname-no-public-ip.md).
- **The chart includes a database**: use a managed database and point the
  chart at it. Most charts have a value that turns off the bundled database.

## Related tutorials

- [Put an app on HTTPS without a public IP](../networking/https-hostname-no-public-ip.md)
- [Namespaces and Projects](../get-started/namespaces-and-projects.md)
- [Requests and limits](../kubernetes-tips/requests-vs-limits.md)
- [Override Helm chart values](../kubernetes-tips/helm-values-30-seconds.md)
