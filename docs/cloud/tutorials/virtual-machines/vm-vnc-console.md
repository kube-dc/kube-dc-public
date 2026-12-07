---
title: Open the VNC console of a VM
description: Every VM on Kube-DC has a graphical VNC console in the browser. It shows the screen of the VM without a VNC client or a public IP.
sidebar_position: 104
wrapperClassName: tutorial-page
---

# Open the VNC console of a VM

This tutorial is for a Project member who needs to see the screen of a virtual
machine. After you read it, you can open the graphical console of a VM in the
browser, with no VNC client and no public IP.

The console also has **Ctrl Alt Del**, **Reconnect**, **Disconnect**, full
screen, and a box to **Send text** to the guest. On kube-dc.cloud, the console
connected at once and showed the Ubuntu login prompt.

## Before you start

You need a running VM in your Project. This example uses `reels-vnc-vm`, with
Ubuntu 24.04, 2 vCPU, 4 GiB of memory, a 20 GiB disk, and a private address
only. See [Create an Ubuntu VM in the console](ubuntu-vm-quickstart.md).

## Open the console

1. Open **Virtual machines** and click the VM. It has only a private address.

   ![The VM reels-vnc-vm is Running with the private address 10.2.0.229](../../images/tutorials/vm-vnc-console-1-vm.jpg)

2. Click the **Console** tab. **Graphical console** opens and connects.

   ![The Graphical console in the Console tab shows Connected · VNC, with the Ctrl Alt Del, Reconnect, and Disconnect buttons](../../images/tutorials/vm-vnc-console-2-console.jpg)

3. Click into the screen and press Enter to wake it. You see what a monitor connected to the VM shows, in this example the login prompt.

   ![The screen of the VM shows Ubuntu 24.04.5 LTS reels-vnc-vm tty1 and the reels-vnc-vm login prompt](../../images/tutorials/vm-vnc-console-3-login.jpg)

The graphical console does not go through the network of the VM. It works even
when that network is misconfigured.

## Console types

The **Console** tab has three views:

| Tab | What it is | Use it for |
|---|---|---|
| **Graphical console** | The screen of the VM over VNC | Boot screens, Windows, a VM whose network is down, GUI installers |
| **SSH terminal** | A shell over SSH, signed in as the image user | Everyday work on a Linux VM. See [SSH into a VM from the browser](vm-ssh-from-browser.md). |
| **Serial console** | The serial port of the VM | Kernel and boot messages on Linux |

The console is part of the VM. It uses no public IP and has no traffic charges.

## Troubleshooting

The following problems can occur:

- **The screen is black**: the screen is asleep. Click into it and press a key.
- **You need a password to sign in**: cloud images sign in with SSH keys and usually have no password for the console. Use **SSH terminal**, or set a password from it first.
- **You need special keys**: use the **Ctrl Alt Del** button. To type long text, paste it into **Send text**.

## Related tutorials

- [SSH into a VM from the browser](vm-ssh-from-browser.md)
- [Create a Windows VM next to your containers](windows-vm-quickstart.md)
- [Connect a VM to a managed database over the private network](../networking/vm-db-private-network.md)
- [Connecting to a VM](../../connecting-vm.md)
