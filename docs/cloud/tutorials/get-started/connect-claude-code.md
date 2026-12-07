---
title: Connect Claude Code to your Project
description: Add a Kube-DC Project to Claude Code as an MCP server with one command and one browser sign-in. No keys or kubeconfig stay on your computer.
sidebar_position: 1
wrapperClassName: tutorial-page
---

# Connect Claude Code to your Project

This tutorial is for a Project member who uses Claude Code. After you read it,
you can add your Project to Claude Code as an MCP server and ask the agent
about the Project.

You run one command and sign in once in the browser. No keys or kubeconfig
stay on your computer. On kube-dc.cloud, the sign-in finished about 30 seconds
after the add command.

## Before you start

You need the following:

- Claude Code installed on your computer.
- An Organization and a Project, and a user who can sign in to them.
- The names of your Organization and Project.

On kube-dc.cloud, the MCP address of a Project is
`https://backend.kube-dc.cloud/mcp/<organization>/<project>`. Replace
`<organization>` with your Organization name and `<project>` with your Project
name.

## Add the MCP server

1. In the folder you work in, add the Project as an MCP server:

   ```bash
   claude mcp add --scope project --transport http kube-dc https://backend.kube-dc.cloud/mcp/<organization>/<project>
   ```

   The `--scope project` flag writes the server to `.mcp.json` in this folder.

   ![A terminal with the claude mcp add command typed in it](../../images/tutorials/connect-claude-code-1-add-command.jpg)

2. Start Claude Code:

   ```bash
   claude
   ```

   Claude Code tells you that the `kube-dc` server needs authentication.

## Sign in

1. Type the following command:

   ```text
   /mcp
   ```

2. Select **kube-dc**.
3. Choose **Authenticate**. Claude Code opens the browser. If the browser does not open, Claude Code shows a sign-in URL that you can copy.

   ![The Authenticate with kube-dc screen waits for the browser sign-in and shows the sign-in URL](../../images/tutorials/connect-claude-code-2-authenticate.jpg)

4. On the login page of your Organization, sign in and approve access.
5. Go back to Claude Code. It shows **Signed in and connected to kube-dc.**

   ![Claude Code shows Signed in and connected to kube-dc after the /mcp command](../../images/tutorials/connect-claude-code-3-connected.jpg)

## Ask a first question

Ask a question about your Project:

```text
What is running in my project? Three short lines.
```

On kube-dc.cloud, Claude Code called the Kube-DC tools four times, worked for
7 seconds, and answered from the real Project:

```text
● - Apps: wordpress (1 pod) plus reels-shop
    (2 pods), reels-checkout and
    reels-hello, all running.
  - Database: managed MariaDB wp-db
    (development plan) is Ready, and its
    last backup job completed.
  - Other: no VMs, and one cert-manager pod
    is still running to finish issuing a TLS
    certificate.
```

![Claude Code answers after four kube-dc tool calls with the apps, the managed MariaDB database, and other resources](../../images/tutorials/connect-claude-code-4-first-answer.jpg)

The agent works with your own user and the permissions of that user in the
Project.

## Troubleshooting

The following problems can occur:

- **Claude Code says that the server needs authentication**: this is expected on first use. Run `/mcp`, select **kube-dc**, and choose **Authenticate**.
- **The browser does not open**: copy the sign-in URL from the **Authenticate with kube-dc** screen into your browser. If the redirect page then shows a connection error, paste the URL from the address bar into Claude Code, as the screen says.
- **The server is not in the `/mcp` list**: Claude Code reads a server added with `--scope project` from `.mcp.json` in the current folder. Start `claude` in the folder where you ran `claude mcp add`.

## Related tutorials

- [Give an agent read-only access](../ai-agents/agent-read-only-mode.md)
- [Check what is unhealthy from chat](../ai-agents/agent-whats-unhealthy.md)
- [Install the Kube-DC skills](install-kube-dc-skills.md)
- [AI IDE integration](../../ai-ide-integration.md)
