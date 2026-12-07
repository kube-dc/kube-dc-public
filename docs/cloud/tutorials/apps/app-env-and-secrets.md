---
title: Add environment variables and secrets to an app
description: Add a plain environment variable and a variable from a secret to a Deployment in the Kube-DC console. Saving starts a rolling update, and the secret value never shows on screen.
sidebar_position: 32
wrapperClassName: tutorial-page
---

# Add environment variables and secrets to an app

This tutorial is for a Project member who runs an app as a Deployment. After
you read it, you can add environment variables to the app in the console,
including a variable that takes its value from a secret.

You open the **Environment** dialog of the Deployment, add the variables, and
click **Save**. The app restarts with a rolling update. On kube-dc.cloud, the
new pod was Available about 8 seconds after **Save**.

## Before you start

You need the following:

- A Project.
- An app that runs as a Deployment.
- A secret with the value that you want to keep private.

To follow the example with the same names, open the Project console. In the
console, open your Project and click **Open project console**. Then run these
commands:

```bash
kubectl create deployment reels-app --image=nginx:alpine
kubectl create secret generic reels-api-key --from-literal=API_KEY=demo-12345
```

## Open the environment of the app

1. In the console, open your Project and go to **Deployments**.
2. On the row of your app, open the actions menu.
3. Select **Environment**. The **Environment of reels-app** dialog opens.

![The Deployments list with the actions menu of reels-app open and Environment in it](../../images/tutorials/app-env-and-secrets-1-menu.jpg)

## Add a plain variable

1. Click **Variable**.
2. Enter a name, for example `LOG_LEVEL`.
3. Enter a value, for example `debug`.

![The Environment dialog with the variable LOG_LEVEL set to debug](../../images/tutorials/app-env-and-secrets-2-variable.jpg)

## Add a variable from a secret

Use this for a value that must stay private:

1. Click **From a secret**.
2. Enter the variable name, for example `API_KEY`.
3. Select the secret, for example `reels-api-key`.
4. Select its key, for example `API_KEY`.

The dialog shows the names only, not the value.

![The Environment dialog with LOG_LEVEL set to debug and API_KEY from the key API_KEY of the secret reels-api-key](../../images/tutorials/app-env-and-secrets-3-from-secret.jpg)

## Save the changes

Click **Save**. The Deployment goes to **Progressing** while a new pod starts.
Then it goes back to **Available**.

![The Deployments list shows reels-app 1/1 and Available after the rolling update](../../images/tutorials/app-env-and-secrets-4-rolled-out.jpg)

## Check the result

To list the variables of the Deployment, run this command in the Project
console:

```bash
kubectl set env deploy/reels-app --list
```

The output shows both variables:

```text
# Deployment reels-app, container nginx
LOG_LEVEL=debug
# API_KEY from secret reels-api-key, key API_KEY
```

![The Project console shows LOG_LEVEL=debug and API_KEY from the secret reels-api-key](../../images/tutorials/app-env-and-secrets-5-terminal.jpg)

The Deployment stores the plain variable with its value. It stores the secret
variable as a reference: the secret name and the key. The value stays in the
secret.

## Resource use

Variables and secrets are free objects in your Project. During the rolling
update, a second pod runs for a few seconds. The app needs that much free CPU
and memory in your plan.

## Troubleshooting

Use these checks when a variable does not work:

- **The name is refused**: a variable name has letters, digits, and `_`, and
  does not start with a digit. `LOG_LEVEL` works, `log-level` does not.
- **The secret is not in the list**: the list shows the secrets of this
  Project. Create the secret first, on the **Secrets** page or with
  `kubectl create secret`.
- **You want every key of a secret**: use **Whole secrets** in the same
  dialog. Every key of the secret becomes a variable.
- **The app still has the old value**: the app reads environment variables
  when the pod starts. Restart the app: open the actions menu and select
  **Restart rollout**. For a managed secret, turn on
  **Restart when a managed secret it uses gets a new value**.
- **You want versions, rotation, and an audit trail**: use a managed secret
  (**Security** > **Managed Secrets**). It syncs into a Kubernetes Secret that
  you select in this dialog.

## Clean up

To delete the example, run these commands:

```bash
kubectl delete deployment reels-app
kubectl delete secret reels-api-key
```

## Related pages

- [ConfigMap and Secret compared](../kubernetes-tips/configmap-vs-secret.md)
- [Liveness and readiness probes](../kubernetes-tips/liveness-vs-readiness.md)
- [Add a secret to an app without pasting it in chat](../ai-agents/agent-secret-no-paste.md)
- [Secrets manager](../../secrets-manager.md)
