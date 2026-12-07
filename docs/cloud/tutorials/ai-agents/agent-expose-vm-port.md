---
title: Open one VM port to the internet from chat
description: Ask an AI agent connected to Kube-DC to open a single port of a private VM through a load balancer on a public address. All other ports stay closed.
sidebar_position: 82
wrapperClassName: tutorial-page
---

# Open one VM port to the internet from chat

This tutorial is for a Project member who uses an AI agent, such as Claude
Code, with the Kube-DC MCP server. After you read it, you can ask the agent to
open one port of a private VM to the internet and keep every other port closed.

The agent checks the quota, creates a load balancer on a public address, and
tests the ports. On kube-dc.cloud, this took 40 seconds. Port 2222 answered
with the VM's SSH server, and port 22 stayed closed.

## Load balancer and floating IP

A floating IP is one-to-one NAT: every port of the VM is mapped to the public
address. A load balancer forwards only the ports you list. For one service on
a VM, the load balancer is the smaller opening.

The table compares the two:

| Property | Floating IP | Load balancer |
|---|---|---|
| Ports reachable from outside | All | Only the ones you list |
| Public port can differ from the VM's port | No | Yes (here 2222 to 22) |
| Public IPv4 addresses used | 1 | 1 |

## Before you start

You need the following:

- Claude Code connected to your Project as an MCP server. See
  [Connect Claude Code to your Project](../get-started/connect-claude-code.md).
- A running VM with a private address only. This example uses `reels-box`:
  Ubuntu 24.04, 1 vCPU, and 2 GB of memory.
- One free public IPv4 address in your quota.

To add the MCP server, run this command:

```bash
claude mcp add --scope project --transport http kube-dc https://backend.kube-dc.cloud/mcp/<organization>/<project>
```

Replace `<organization>` with your Organization name and `<project>` with your
Project name.

![The VM page in the console shows reels-box as Running with the private address 10.2.0.95](../../images/tutorials/agent-expose-vm-port-1-private-vm.jpg)

## Ask for the port

1. In the folder where you added the server, start Claude Code:

   ```bash
   claude
   ```

2. Send the request. Name the VM, the port, and what must stay closed.

   Say that you agree to use a public address. Without that, the agent asks
   first. Send a message like this one:

   ```text
   My VM reels-box has only a private address. I want SSH to it from the internet on port 2222, and no other port open: a load balancer on a new public IP, not a floating IP. I know that takes one public IPv4 from my quota: go ahead. Then check from here that port 2222 answers and that port 22 does not. Answer in exactly three short lines and nothing else: the public address and port, what is open and what is closed, and the SSH command.
   ```

   ![Claude Code with the request to open port 2222 of reels-box typed in](../../images/tutorials/agent-expose-vm-port-2-prompt.jpg)

3. Wait for the agent. It reads the VM and the quota and creates the load
   balancer. It waits for the address and tests both ports from its own machine.

   ![Claude Code reports the address as pending, checks again, and runs one shell command that tries ports 2222 and 22](../../images/tutorials/agent-expose-vm-port-3-check.jpg)

4. Read the answer.

   ![The answer gives the public address with port 2222, says 2222 answers and 22 is closed, and gives the SSH command](../../images/tutorials/agent-expose-vm-port-4-answer.jpg)

## Check the result

In this example, the MCP server is named `kubedc-cloud`. The agent makes these
calls, in this order:

1. `get_vm`
2. `get_quota`
3. `expose_vm`, with `on: new-external-ip`, `network: public`, and port 2222 to
   target port 22
4. `list` of services
5. `list` of external IPs
6. One shell command for the port test

The answer reads as follows, with `<address>` in place of the public address:

```text
● <address>:2222 (new public IP, load
  balancer forwards to reels-box port 22)
  Checked from here: 2222 answers with an
  OpenSSH 9.6 banner; 22 is closed, and the
  load balancer opens no other port.
  ssh -p 2222 ubuntu@<address>
```

In the console, **Networking → Load Balancers** shows the load balancer with
its public address and its port.

![The Load Balancers list shows reels-box-ssh with its external address and ports 2222 to 22/TCP](../../images/tutorials/agent-expose-vm-port-5-load-balancers.jpg)

The load balancer page shows the network (public), the external address, and
one port mapping to the VM.

![The load balancer page shows reels-box-ssh as Ready, network public, client access unrestricted, and the external address](../../images/tutorials/agent-expose-vm-port-6-load-balancer.jpg)

![Lower on the page, the load balancer uses a new public External IP, pod selector reels-box, and a port mapping from TCP 2222 to target port 22](../../images/tutorials/agent-expose-vm-port-7-port-mapping.jpg)

To test the ports from another machine, run these commands:

```text
$ nc -w 2 <address> 2222
SSH-2.0-OpenSSH_9.6p1 Ubuntu-3ubuntu13.2
$ nc -w 2 <address> 22 || echo closed
closed
```

![A local terminal shows that port 2222 answers with the SSH banner and port 22 is closed](../../images/tutorials/agent-expose-vm-port-8-terminal.jpg)

To connect, run `ssh -p 2222 ubuntu@<address>` with the Project key pair.
Replace `<address>` with the public address from the answer.

## Plan usage

The load balancer uses the following from your plan:

| Resource | Amount |
|---|---|
| Public IPv4 | 1 |
| CPU, memory, and storage | None. A load balancer is not a pod. |

When you delete the load balancer, its address is released. On kube-dc.cloud,
the address was gone from **External IPs** 15 seconds after the delete.

## Troubleshooting

The common problems are these:

- **The agent uses the Project gateway address and nothing answers**: in a
  cloud Project, the gateway address (100.65.x.x) is not reachable from the
  internet. Ask for "a new public IP", as in the request.
- **The agent asks before it uses a public address**: this is intended,
  because a public IPv4 is a limited resource. Confirm, or say so in the request.
- **No public IPv4 is free**: delete an unused floating IP or load balancer.
  A web app needs no public IP. See
  [Put an app on HTTPS without a public IP](../networking/https-hostname-no-public-ip.md).
- **`Permission denied (publickey)`**: the port is open, but the key is wrong.
  Use the Project key pair.
- **Anyone can reach the port**: the load balancer has no client restriction
  by default. The console shows "Requested client access: Unrestricted". Use
  key-only SSH on the VM, and delete the load balancer when you no longer need it.

## Clean up

To delete the load balancer in the console, go to **Networking → Load
Balancers**, open the load balancer, and click **Delete**.

To delete it with kubectl, run this command:

```bash
kubectl delete svc reels-box-ssh
```

## Related tutorials

- [Give a VM a public floating IP](../virtual-machines/vm-floating-ip.md)
- [Create a VM with a floating IP from chat](agent-vm-floating-ip.md)
- [Open a non-HTTP port on a public address](../networking/load-balancer-tcp-port.md)
- [Connect Claude Code to your Project](../get-started/connect-claude-code.md)
