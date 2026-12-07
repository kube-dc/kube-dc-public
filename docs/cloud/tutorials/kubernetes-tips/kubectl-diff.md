---
title: Preview changes with kubectl diff
description: kubectl diff shows what kubectl apply would change, as a diff between the live object and your file. Nothing changes in the cluster.
sidebar_position: 108
wrapperClassName: tutorial-page
---

# Preview changes with kubectl diff

This tutorial is for a Project member who applies manifest files. After you
read it, you can see what an apply would change before you run it.

`kubectl diff -f <file>` asks the cluster what `kubectl apply -f <file>`
would change and prints it as a diff. Lines with `-` are what runs. Lines
with `+` are what your file would set. Nothing changes. The command exits
with 0 when there is no difference, and with 1 when there is one.

## Prerequisites

You need the following:

- `kubectl` for your Project. In the console, open your Project and click
  **Open project console**.
- A manifest file for something that runs. This example uses `app.yml`, a
  Deployment `reels-diff` that runs 2 replicas of `nginx:1.27-alpine`. The
  file is edited to 3 replicas of `nginx:1.28-alpine`.

## Compare the file with the cluster

This command keeps only the changed lines, to fit a narrow terminal:

```bash
kubectl diff -f app.yml | grep '^[-+] '
```

The output shows the replicas and the image:

```text
-  generation: 1
+  generation: 2
-  replicas: 2
+  replicas: 3
-      - image: nginx:1.27-alpine
+      - image: nginx:1.28-alpine
```

Without the `grep`, `kubectl diff` prints a full unified diff with file
headers and context lines.

![kubectl diff shows replicas 2 to 3 and the image nginx 1.27 to 1.28](../../images/tutorials/kubectl-diff-1-diff.jpg)

## Apply the changes

If the changes are what you meant, apply them:

```bash
kubectl apply -f app.yml
```

The output is:

```text
deployment.apps/reels-diff configured
```

## Compare again

Run this command:

```bash
kubectl diff -f app.yml; echo $?
```

There is no diff output, and the exit code is 0:

```text
0
```

![After the apply, kubectl diff prints nothing, and the exit code is 0](../../images/tutorials/kubectl-diff-2-clean.jpg)

## Uses of kubectl diff

`kubectl diff` helps in these cases:

- **Before you apply a file that you have not used for a while**: it shows
  changes made in the cluster since then, which the apply would undo.
- **In CI**: exit code 1 means that the cluster differs from the repository.
- **With AI agents**: ask the agent to run `kubectl diff` and show you the
  result before it applies anything.

`kubectl diff` is a dry run on the server. Nothing is created or changed, and
it uses nothing from your plan.

## Clean up

Delete the Deployment:

```bash
kubectl delete deploy reels-diff
```

## Related tutorials

- [Read field docs with kubectl explain](kubectl-explain.md)
- [Apply a Kubernetes manifest through your AI agent](../ai-agents/agent-apply-manifest.md)
- [Rolling update and recreate compared](rolling-update-vs-recreate.md)
