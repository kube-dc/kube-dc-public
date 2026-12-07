---
title: ConfigMap and Secret compared
description: A ConfigMap stores plain settings. A Secret stores the same kind of data base64-encoded, which is not encryption. The real difference is access.
sidebar_position: 42
wrapperClassName: tutorial-page
---

# ConfigMap and Secret compared

This tutorial is for a Project member who gives settings and credentials to
an app. After you read it, you can choose between a ConfigMap and a Secret.

Both objects hold keys and values for your app. A ConfigMap stores them as
plain text. A Secret stores them base64-encoded. Anyone with read access can
decode base64, so it is not encryption. The real difference is access: a
Secret has its own permissions, and `kubectl describe` shows only the size of
its values. Put settings in a ConfigMap, and passwords and keys in a Secret.

## Prerequisites

You need `kubectl` for your Project. In the console, open your Project and
click **Open project console**.

## Create one of each

Run these commands:

```bash
kubectl create cm reels-settings --from-literal=LOG_LEVEL=debug
kubectl create secret generic reels-key --from-literal=API_KEY=demo-12345
```

## Read the ConfigMap

Run this command:

```bash
kubectl get cm reels-settings -o jsonpath='{.data}'; echo
```

The value is plain text:

```text
{"LOG_LEVEL":"debug"}
```

![The ConfigMap shows LOG_LEVEL debug in plain text](../../images/tutorials/configmap-vs-secret-1-configmap.jpg)

## Read and decode the Secret

Run this command:

```bash
kubectl get secret reels-key -o jsonpath='{.data}'; echo
```

The value is base64-encoded:

```text
{"API_KEY":"ZGVtby0xMjM0NQ=="}
```

One command decodes it, so base64 does not protect anything:

```bash
kubectl get secret reels-key -o jsonpath='{.data.API_KEY}' | base64 -d; echo
```

The output is the original value:

```text
demo-12345
```

![The Secret value in base64, and the same value decoded with base64 -d](../../images/tutorials/configmap-vs-secret-2-decoded.jpg)

## Describe the Secret

Run this command:

```bash
kubectl describe secret reels-key | tail -3
```

The output shows the size of the value, not the value:

```text
Data
====
API_KEY:  10 bytes
```

![kubectl describe shows API_KEY: 10 bytes](../../images/tutorials/configmap-vs-secret-3-describe.jpg)

ConfigMaps and Secrets use nothing from your plan.

## Troubleshooting

These are the usual problems:

- **You want to commit a Secret to Git because it is encrypted**: it is only
  encoded. Never commit a Secret manifest with real values.
- **You want to know who can read your Secrets**: on kube-dc.cloud, the
  Project roles `admin`, `developer`, and `project-manager` can read Secrets.
  The `user` role cannot. See the table in
  [Team management](../../team-management.md).
- **The app does not see a changed value**: environment variables are read
  when the pod starts. After you change a ConfigMap or Secret, restart the
  Deployment with `kubectl rollout restart deploy/<name>`.
- **You want versions, rotation, and an audit trail**: use a managed secret
  in the console (**Security → Managed Secrets**). It syncs into a Kubernetes
  Secret for your app. See [Secrets manager](../../secrets-manager.md).

## Related tutorials

- [Add environment variables and secrets to an app](../apps/app-env-and-secrets.md)
- [Requests and limits](requests-vs-limits.md)
- [Find why a pod does not start with kubectl get events](kubectl-get-events.md)
