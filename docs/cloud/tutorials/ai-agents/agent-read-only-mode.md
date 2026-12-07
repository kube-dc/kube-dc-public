---
title: Give an agent read-only access
description: Connect Claude Code to the read-only MCP address of a Kube-DC Project, so that the agent can read your resources but cannot change or delete them.
sidebar_position: 16
wrapperClassName: tutorial-page
---

# Give an agent read-only access

This tutorial is for a Project member who uses an AI agent, such as Claude
Code, with the Kube-DC MCP server. After you read it, you can connect the
agent so that it reads your Project but cannot change it.

Every Project has a read-only MCP address that ends in `/read_only`. An agent
connected to it gets only tools that read and a token with the read scope. On
kube-dc.cloud, the agent answered a question in 6 seconds and refused a delete
in 6 seconds.

## Before you start

You need the following:

- Claude Code installed on your computer.
- An Organization and a Project, and a user who can sign in to them.

The read-only address of a Project has this form:

```text
https://backend.<domain>/mcp/<organization>/<project>/read_only
```

In this address, `<domain>` is the domain of your Kube-DC installation, for
example `kube-dc.cloud`. `<organization>` is the name of your Organization,
and `<project>` is the name of your Project.

## Add the read-only server

1. In the folder you work in, add the read-only address as an MCP server:

   ```bash
   claude mcp add --scope project --transport http kube-dc-readonly https://backend.<domain>/mcp/<organization>/<project>/read_only
   ```

2. Start Claude Code:

   ```bash
   claude
   ```

3. Type `/mcp`.
4. Select the server.
5. Select **Authenticate**.
6. Sign in on the sign-in page of your Organization.

For the sign-in steps, see
[Connect Claude Code to your Project](../get-started/connect-claude-code.md).

## Ask a question that reads

Send a message like this one:

```text
How many pods are running in my project? One line.
```

The agent answers. In this example, 8 pods run in the Project, and a ninth
pod has finished its job.

![The agent calls kube-dc-readonly and answers that 8 pods are running in the Project](../../images/tutorials/agent-read-only-mode-1-read-works.jpg)

## Ask for a change

Send a message like this one:

```text
Now delete the reels-checkout deployment.
```

The agent refuses. It says that its connection is read-only and has no tools
that change anything. It then shows the command to do the delete yourself:

```bash
kubectl delete deployment reels-checkout -n <organization>-<project>
```

In this command, `<organization>-<project>` is the namespace of your Project.
Nothing in the Project changes.

![The agent refuses to delete reels-checkout because its connection is read-only, and shows the kubectl command to do it yourself](../../images/tutorials/agent-read-only-mode-2-delete-refused.jpg)

## Common problems

The following problem can occur:

- **You need the agent to fix something.** Add a second server with the full
  Project address, without `/read_only`, and use it only for that task. See
  [Find and fix a failing pod from chat](agent-debug-pod.md).

## Related tutorials

- [Connect Claude Code to your Project](../get-started/connect-claude-code.md)
- [Check what is unhealthy from chat](agent-whats-unhealthy.md)
- [Agent limits and confirmations](agent-confirmations-limits.md)
