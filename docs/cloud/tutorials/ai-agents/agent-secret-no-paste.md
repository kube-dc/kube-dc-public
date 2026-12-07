---
title: Add a secret to an app without pasting it in chat
description: Ask an AI agent connected to Kube-DC for a generated session key. The platform generates the value into a managed secret, and the agent adds it to the app by name.
sidebar_position: 40
wrapperClassName: tutorial-page
---

# Add a secret to an app without pasting it in chat

This tutorial is for a Project member who uses an AI agent, such as Claude
Code, with the Kube-DC MCP server. After you read it, you can give an app a
secret value that stays hidden from you and from the agent.

The agent creates a managed secret, and the platform generates its value. The
agent gets back only the name and the key. It adds the secret to the app as an
environment variable, and the app restarts with it. On kube-dc.cloud, this
took under a minute.

## Before you start

You need the following:

- An agent connected to your Project. See
  [Connect Claude Code to your Project](../get-started/connect-claude-code.md).
- An app in the Project. In this example, the app is `reels-app`.

## Ask for the secret

In your message, name the app, the variable, and the secret. Also say what you
want back. Send a message like this one:

```text
My app reels-app needs a session key in the variable SESSION_KEY.
Generate one that nobody sees, as the secret reels-session-key, and
add it to the app. Wait until the new version runs, then answer in
three short lines: the secret, the variable, and who has seen the value.
```

![The message that asks for a session key that nobody sees, typed into Claude Code](../../images/tutorials/agent-secret-no-paste-1-prompt.jpg)

The agent creates the managed secret, adds it to the app, and waits for the
new version.

## Read the answer

The agent answers with these facts:

- **Version**: revision 2 of `reels-app` runs.
- **Secret**: `reels-session-key`, a random 48-character value that the
  platform generated under the key `password`.
- **Variable**: `SESSION_KEY` in `reels-app` gets its value from
  `reels-session-key`, key `password`.
- **Who has seen it**: nobody. The agent did not use the audited reveal
  option to read it.

![The agent names the secret and the variable, and says that nobody has seen the value](../../images/tutorials/agent-secret-no-paste-2-answer.jpg)

## Check the secret in the console

1. Go to **Security**, then **Managed Secrets**.
2. Open `reels-session-key`.
3. Open the **Values** tab. The value stays hidden. A reveal is checked
   against your role and audited.
4. Open the **Used by** tab. The tab lists the app.

![The Values tab of the managed secret keeps the values hidden, and a reveal is audited](../../images/tutorials/agent-secret-no-paste-3-values-hidden.jpg)

![The Used by tab shows the Deployment reels-app, which uses the secret as SESSION_KEY](../../images/tutorials/agent-secret-no-paste-4-used-by.jpg)

A managed secret is a free object in your Project. The app restarts once to
load the variable.

## Common problems

The following problems can occur:

- **The value comes from another service.** An example is the API key of a
  payment provider. Ask the agent for an empty secret with the key names you need.
  The agent answers with the console page, and you type the value there. Do
  not paste it into the chat.
- **You pasted a secret into the chat.** Treat it as leaked. Create a new one
  at the provider and put the new value in the managed secret.
- **You want to know if the agent can read the value.** It can only if it
  asks for the value explicitly, with your permissions. Each reveal is
  audited.
- **The app does not load a new value.** An app that the agent deploys
  restarts when a managed secret it uses gets a new value. For a Deployment
  that you created yourself, restart it with
  `kubectl rollout restart deploy/<name>`, where `<name>` is the Deployment.
- **You want the key replaced regularly.** A generated secret gets a new value
  once a year by default. To ask for another interval, add a sentence like
  this one to your message:

  ```text
  Rotate it every 90 days.
  ```

## Related tutorials

- [Add environment variables and secrets to an app](../apps/app-env-and-secrets.md)
- [ConfigMap and Secret compared](../kubernetes-tips/configmap-vs-secret.md)
- [Deploy an app with a database and HTTPS from chat](agent-app-db-https.md)
