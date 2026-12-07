---
title: Create a Project for a client from chat
description: Ask Claude Code, connected to Kube-DC, for a separate Project for a client with a placeholder page on HTTPS. The agent creates the Project, deploys the page, and checks the address.
sidebar_position: 85
wrapperClassName: tutorial-page
---

# Create a Project for a client from chat

This tutorial is for an Organization Admin who uses Claude Code with the
Kube-DC MCP server. After you read it, you can ask the agent for a separate
Project for a client, with a placeholder page on HTTPS.

On kube-dc.cloud, the agent created the Project `reels-acme`, which was ready in
under a minute. It deployed `nginxdemos/hello` there with an HTTPS address and
checked the address with `curl`. The answer came 2 minutes 17 seconds after the
request.

## Before you start

You need the following:

- Claude Code connected to Kube-DC as an MCP server. See [Connect Claude Code to your Project](connect-claude-code.md). By default, the tools act on the Project in the server address. To act on another Project, give its name.
- Organization Admin access. Only an Organization Admin can create Projects.

## Ask the agent

1. Start Claude Code in the folder where you added the server:

   ```bash
   claude
   ```

2. Send a message like this one:

   ```text
   A new client, Acme, signed today. Create a separate project for them called reels-acme, wait until it is ready, then run a placeholder page there: the image nginxdemos/hello on port 80, with an HTTPS address. Check that the address answers. Tell me the project's private network range and the URL. Don't print the names of my other projects.
   ```

   ![Claude Code with the request to create the Project reels-acme and a placeholder page on HTTPS](../../images/tutorials/agent-client-project-1-prompt.jpg)

3. Wait. The agent creates the Project, waits until it is ready, and then deploys the page into it.

   ![Claude Code shows that the create_project task completed, the Project is ready, and the app is deploying](../../images/tutorials/agent-client-project-2-project-ready.jpg)

## Check the result

The agent reports the network range and the address, which it checked with
`curl`:

```text
● The reels-acme project is ready, and the
  placeholder page is running and reachable
  over HTTPS.
  - Private network range: 10.1.92.0/22
  - URL: https://placeholder-<organization>-reels-acme.<domain>
  I checked the address with curl. It
  returned HTTP 200 with a valid certificate
  and served the nginxdemos/hello "Hello
  World" page.
```

In the URL, `<organization>` is your Organization name and `<domain>` is the
domain of your Kube-DC installation.

![The answer of Claude Code with the Project ready, the private network range 10.1.92.0/22, the URL, and HTTP 200 with a valid certificate](../../images/tutorials/agent-client-project-3-answer.jpg)

The page answers on its address:

![The NGINX hello page with the server name of the placeholder pod](../../images/tutorials/agent-client-project-4-page.jpg)

To see the Project in the console, follow these steps:

1. Open the account menu.
2. Select **Manage organization** > **Projects**.
3. Select the Project. It is Ready, with its own namespace and network range.

![The Project details in Organization management show reels-acme as Ready, its namespace, the CIDR block 10.1.92.0/22, and the egress network cloud](../../images/tutorials/agent-client-project-5-console.jpg)

## A Project as a client boundary

A Project is its own boundary. Kube-DC gives it a namespace
(`<organization>-<project>`), its own private network, and its own access
rules. The page uses the shared HTTPS gateway, so it needs no public IP.

The placeholder uses these resources from your plan:

| Resource | Amount |
|---|---|
| The placeholder app | One pod: 50m CPU and 256 MiB reserved, up to 500m CPU |
| Public IPv4 | 0 |

By default, a Project shares the whole pool of your Organization. To stop the
Project of one client from using all of it, set a quota. Select **Manage
organization** > **Projects** > the Project > **Quotas** > **Edit limits**.

## Troubleshooting

The following problems can occur:

- **The agent cannot create the Project**: creating Projects needs Organization Admin access.
- **The name is refused**: a Project name has 2 to 15 lowercase letters, numbers, or hyphens, and starts with a letter.
- **The agent lists your other Projects**: to check the new Project, it can read the list of Projects. If you record or share the session, ask it not to print other names.
- **You want a public outbound address**: you select the egress network, cloud or public, when you create the Project. You cannot change it later.

## Clean up

To delete the Project, follow these steps:

1. In the console, select **Manage organization** > **Projects**.
2. Select the Project.
3. Click **Delete project**.
4. Type the Project name and confirm. This removes everything in the Project.

## Related tutorials

- [Give a teammate a role in one Project](invite-teammate-project-role.md)
- [How quotas work](../capacity-and-cost/how-quotas-work.md)
- [Put an app on HTTPS without a public IP](../networking/https-hostname-no-public-ip.md)
- [Split dev and prod into two Projects](split-dev-and-prod.md)
