---
title: Create a VM with a floating IP from chat
description: Ask an AI agent connected to Kube-DC for an Ubuntu VM with a public floating IP. The agent checks the quota, creates the VM, and returns the SSH command.
sidebar_position: 22
wrapperClassName: tutorial-page
---

# Create a VM with a floating IP from chat

This tutorial is for a Project member who uses an AI agent, such as Claude
Code, with the Kube-DC MCP server. After you read it, you can ask the agent
for an Ubuntu VM that you reach over SSH on a public address.

The agent reads the quota, creates the VM, and attaches a floating IP. On
kube-dc.cloud, the agent returned the SSH command 3 minutes 8 seconds after
the message.

## Before you start

You need the following:

- An agent connected to your Project. See
  [Connect Claude Code to your Project](../get-started/connect-claude-code.md).
- One free public IPv4 address in your quota. A floating IP uses one.
- Free CPU, memory, and storage in your plan for the VM. The VM in this
  example has 2 vCPU, 4 GB of memory, and a 20 GB disk.

## Ask for the VM

In your message, say that you agree to use a public address. Without that,
the agent asks you first. Send a message like this one:

```text
Create an Ubuntu 24.04 VM called reels-vm with 2 CPUs, 4 GB of memory and a 20 GB disk, and give it a public floating IP so I can SSH to it. I know that takes one public IPv4 from my quota: go ahead. Wait until it is running, then answer in three short lines with the address.
```

The agent reads the quota, then creates the VM. In this example, the quota
has 2 free public IPv4 addresses.

![The agent called the Kube-DC tools twice, reports 2 public IPv4 addresses available, and starts to create the VM](../../images/tutorials/agent-vm-floating-ip-1-prompt.jpg)

## Wait for the VM

The agent waits until the image is copied and the VM starts. Then it adds the
floating IP and answers. In this example, the answer contains these facts:

- `reels-vm` runs Ubuntu 24.04 with 2 CPUs, 4 GB of memory, and a 20 GB disk.
- The VM has a public floating IP and an internal IP. The floating IP uses 1
  of the 2 free public IPv4 addresses in the quota.
- The SSH command is `ssh ubuntu@<floating-ip>` with the key pair of the
  Project. The agent did not try to connect.

In this command, `<floating-ip>` is the address that the agent reports.

![The agent reports reels-vm running Ubuntu 24.04 with 2 CPUs, 4 GB of memory, and a 20 GB disk, its floating IP, and the SSH command](../../images/tutorials/agent-vm-floating-ip-2-vm-and-address.jpg)

## Check the SSH port

Send a message like this one:

```text
Does SSH answer on that address? Check port 22 from here. One line.
```

The agent reports that port 22 on the floating IP answers with an OpenSSH
banner from Ubuntu.

![The agent reports that port 22 on the floating IP answers with an OpenSSH banner from Ubuntu](../../images/tutorials/agent-vm-floating-ip-3-ssh-answers.jpg)

The console shows the same VM as Running, with the floating IP next to its
private address.

![The VM page in the console shows reels-vm Running with 2 vCPU, 4 GiB, its private address, and its floating IP](../../images/tutorials/agent-vm-floating-ip-4-console.jpg)

## Resources used

The VM uses these resources from your plan:

| Resource | Amount |
|---|---|
| CPU | 2 vCPU |
| Memory | 4 GB |
| Storage | 20 GB |
| Public IPv4 | 1 |

When you delete the VM, the floating IP stays. Delete both when you are done,
or the address stays in use.

## Common problems

The following problems can occur:

- **The agent asks before it uses a public address.** This is intended,
  because a public IPv4 address is a limited resource. Confirm, or say so in
  the message, as the example does.
- **No public IPv4 address is free.** Delete an unused floating IP. A web app
  needs no public IP, because it can use a hostname. See
  [Put an app on HTTPS without a public IP](../networking/https-hostname-no-public-ip.md).
- **The agent asks you to sign in.** The MCP server needs authentication
  first. Type `/mcp`, select the server, and select **Authenticate**.

## Related tutorials

- [Create an Ubuntu VM in the console](../virtual-machines/ubuntu-vm-quickstart.md)
- [Give a VM a public floating IP](../virtual-machines/vm-floating-ip.md)
- [Check what is left in your pool from chat](agent-whats-left-in-pool.md)
