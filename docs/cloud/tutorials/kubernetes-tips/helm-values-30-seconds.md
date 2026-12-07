---
title: Override Helm chart values
description: Read the defaults of a Helm chart, override them with a values file, and use --set for a one-off change. helm get values shows what you changed.
sidebar_position: 132
wrapperClassName: tutorial-page
---

# Override Helm chart values

This tutorial is for a Project member who installs apps with Helm. After you
read it, you can override the defaults of a chart and check what you changed.

Every chart ships defaults, which `helm show values <chart>` prints. You
override them in a values file that you pass with `-f`. `--set key=value`
overrides the file for a quick one-off change. `helm get values <release>`
shows only what you changed. This example uses the podinfo chart 6.17.0.

## Prerequisites

You need the Project console. In the console, open your Project and click
**Open project console**. `helm` and `kubectl` are ready there.

## Read the defaults

Run these commands:

```bash
C=oci://ghcr.io/stefanprodan/charts/podinfo; V="--version 6.17.0"

helm show values $C $V | grep -E "^replicaCount|^  message"
# replicaCount: 1
#   message: ""
```

## Install with a values file

This example uses a file `values.yaml` with these values:

```yaml
replicaCount: 2
ui:
  message: Hello from values.yaml
```

Install the chart with the file, and list the pods:

```bash
helm install reels-podinfo $C $V -f values.yaml
kubectl get pods -l app.kubernetes.io/name=reels-podinfo -o name
```

Two pods run, as the file sets.

![The install with -f values.yaml rolls out two pods](../../images/tutorials/helm-values-30-seconds-1-install.jpg)

## Override one value with --set

Upgrade the release with `--set`, and read the values that you changed:

```bash
helm upgrade reels-podinfo $C $V -f values.yaml --set replicaCount=1
helm get values reels-podinfo
```

The output is:

```text
USER-SUPPLIED VALUES:
replicaCount: 1
ui:
  message: Hello from values.yaml
```

`replicaCount` comes from `--set`, and the message comes from the file.

![helm get values shows replicaCount 1 from --set and the message from the file](../../images/tutorials/helm-values-30-seconds-2-get-values.jpg)

## Order of precedence

The following table lists the sources of values, from lowest to highest
precedence:

| Source | Where the values come from |
|---|---|
| Chart defaults | `values.yaml` inside the chart |
| Your files | `-f a.yaml -f b.yaml` (later files win) |
| `--set` | Wins over everything |

Keep your values file in Git. It holds the whole difference between your
install and the chart, and you can rebuild from it at any time. Pass
`--version`, so that an upgrade does not pull a later chart by surprise.

## Clean up

Uninstall the release:

```bash
helm uninstall reels-podinfo
```

## Related tutorials

- [Deploy a Helm chart into your Project](../apps/helm-chart.md)
- [Use Terraform with your kubeconfig](../apps/terraform-with-kubeconfig.md)
- [StatefulSet and Deployment compared](statefulset-vs-deployment.md)
