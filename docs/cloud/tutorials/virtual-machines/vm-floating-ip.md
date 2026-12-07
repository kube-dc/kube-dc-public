---
title: Give a VM a public floating IP
description: Assign a floating IP to a running virtual machine in the Kube-DC console. The VM gets a public IPv4 address in about ten seconds and keeps running.
sidebar_position: 44
wrapperClassName: tutorial-page
---

# Give a VM a public floating IP

This tutorial is for a Project member who needs a virtual machine with its own
public address. After you read it, you can assign a floating IP to a running
VM and check that the VM answers on that address.

The VM keeps running, and nothing restarts. On kube-dc.cloud, the VM had its
public IPv4 address about ten seconds after the click. Inbound and outbound
traffic then use that address.

## Before you start

You need the following:

- A running VM in your Project. See [Create an Ubuntu VM in the console](ubuntu-vm-quickstart.md).
- One free public IPv4 address in your plan. A floating IP uses one.

## Check the current path

1. In the console, open **Virtual machines** and click your VM. The summary shows only a private address.
2. Open the **Network** tab.

The **Connectivity** card shows the current path. Outbound traffic leaves
through the Project gateway. Nothing on the internet can connect to the VM.

![The Network tab of reels-vm shows the Project VPC, the cloud egress IP, and the internet, with outbound traffic through the Project gateway](../../images/tutorials/vm-floating-ip-1-before.jpg)

## Assign the floating IP

1. Scroll to **Floating IPs**.
2. Click **Assign floating IP**.
3. Keep the suggested **Assignment name**.
4. Keep **External network** set to `Public`.
5. Keep **VM interface** set to `Primary interface (automatic)`.
6. Click **Assign floating IP**.

   ![The Assign floating IP dialog with the assignment name reels-vm-fip, the external network Public, and the VM interface Primary interface (automatic)](../../images/tutorials/vm-floating-ip-2-dialog.jpg)

7. Wait about ten seconds. The row changes from `Pending` to the public address.

   ![The Floating IPs table shows reels-vm-fip with external IP 198.51.100.28, target IP 10.2.0.46, and network public](../../images/tutorials/vm-floating-ip-3-assigned.jpg)

8. Scroll up. The **Connectivity** card shows the floating IP between the Project VPC and the internet.

   ![The Connectivity card shows the floating IP 198.51.100.28 on the Public network, used for inbound and outbound traffic](../../images/tutorials/vm-floating-ip-4-connectivity.jpg)

## Check the result

From a computer outside the cloud, connect to port 22 of the floating IP:

```bash
nc -w 2 <floating-ip> 22
```

Replace `<floating-ip>` with the address from the **Floating IPs** table. The
SSH server of the VM answers with its banner:

```text
SSH-2.0-OpenSSH_9.6p1 Ubuntu-3ubuntu13.20
```

![A laptop terminal runs nc to the floating IP on port 22 and prints the OpenSSH banner of the Ubuntu VM](../../images/tutorials/vm-floating-ip-5-ssh-answers.jpg)

The summary of the VM shows the floating IP under the private address.

![The VM summary shows the private address 10.2.0.46 and the floating IP 198.51.100.28](../../images/tutorials/vm-floating-ip-6-summary.jpg)

To sign in, use `ssh ubuntu@<floating-ip>` with a key that the VM accepts. A VM
created in the console accepts your Project SSH key for the user `ubuntu`.

## Resources used from your plan

The floating IP uses these resources:

| Resource | Amount |
|---|---|
| Public IPv4 | 1 |

The Dev Pool includes one public IPv4 address.

## Troubleshooting

The following problems can occur:

- **The row stays `Pending`**: no public IPv4 address is free in your plan. Remove a floating IP that you do not use, then assign again.
- **You only need a website on HTTPS**: a web app needs no public IP. Give it a hostname instead. See [Put an app on HTTPS without a public IP](../networking/https-hostname-no-public-ip.md).
- **You deleted the VM and the address is still in use**: the VM delete keeps its floating IP unless you select **Delete floating IP assignments** in the delete dialog. To release the address, click the remove button in the floating IP row and confirm **Remove assignment**.

## Related tutorials

- [Create a VM with a floating IP from chat](../ai-agents/agent-vm-floating-ip.md)
- [SSH into a VM from the browser](vm-ssh-from-browser.md)
- [Create an Ubuntu VM in the console](ubuntu-vm-quickstart.md)
- [Public and floating IPs](../../public-floating-ips.md)
