---
title: SSH into a VM from the browser
description: Open a shell on a virtual machine from the Kube-DC console. You need no SSH key on your computer and no public IP on the VM.
sidebar_position: 47
wrapperClassName: tutorial-page
---

# SSH into a VM from the browser

This tutorial is for a Project member who needs a shell on a virtual machine.
After you read it, you can open an SSH session to a VM from the console, with
no SSH key on your computer and no public IP on the VM.

The console signs in with the Project SSH key. On kube-dc.cloud, the shell was
ready about twenty seconds after the click on **SSH terminal**.

## Before you start

You need a running VM in your Project, created from a Linux image. See
[Create an Ubuntu VM in the console](ubuntu-vm-quickstart.md). You do not need
an SSH key, a floating IP, or a VPN.

## Open the SSH terminal

1. In the console, open **Virtual machines** and click your VM. The summary shows only a private address.

   ![The summary of reels-vm shows Running, 2 vCPU, 4 GiB, and the private address 10.2.0.46](../../images/tutorials/vm-ssh-from-browser-1-summary.jpg)

2. Open the **Console** tab. The first view, **Graphical console**, shows the screen of the VM with a login prompt.

   ![The Graphical console is connected over VNC and shows the Ubuntu login prompt](../../images/tutorials/vm-ssh-from-browser-2-graphical-console.jpg)

3. Click **SSH terminal**. The status changes from `Opening SSH session…` to `Connected · SSH`. You are signed in as the login user of the image, `ubuntu` on Ubuntu images.

   ![The SSH terminal is connected and shows the Ubuntu welcome text and a shell prompt](../../images/tutorials/vm-ssh-from-browser-3-signed-in.jpg)

4. Run commands as in any SSH session.

The following session shows the user, the private address, and the root disk:

```console
ubuntu@reels-vm:~$ whoami
ubuntu
ubuntu@reels-vm:~$ hostname -I
10.2.0.46
ubuntu@reels-vm:~$ df -h /
Filesystem      Size  Used Avail Use% Mounted on
/dev/vda1        18G  1.9G   16G  11% /
```

![The SSH terminal shows the output of whoami, hostname -I, and df -h / on reels-vm](../../images/tutorials/vm-ssh-from-browser-4-shell.jpg)

## Resources used from your plan

The VM needs no public IPv4 address: the terminal goes through the console.

Terminals reach the VM through one small relay pod in your Project, named
`ui-ssh-relay-…`. It requests 10m of CPU and 32 MiB of memory, serves every
SSH terminal of the Project, and leaves 30 minutes after the last terminal
closes. The first terminal in a Project waits for this pod to start, which
takes about 15 seconds. Later terminals do not wait for it.

## Troubleshooting

The following problems can occur:

- **The terminal stays on `Connecting to the VM…`**: a VM that started a moment ago needs about one more minute after it shows `Running` before its SSH server answers. Wait, then click **Reconnect**.
- **The terminal stays on `Starting the Project's SSH relay…`**: the relay pod cannot start. Check that the Project has quota left for one more small pod.
- **You want to see the boot or a login screen**: use **Graphical console**, which shows the screen of the VM, or **Serial console**. Both work even when the network inside the VM is broken.
- **The session ends**: a terminal stays open while you use it and stay signed in. It closes after 30 minutes without typing. Two minutes before that, the console shows a warning: click **Stay connected**, or type, to keep the terminal. Output alone does not count as use. A session also ends after 12 hours, and when you sign out. Click **Reconnect** for another session. Running programs end with the session, so use `tmux` or a service for long jobs.
- **You want SSH from your own terminal, with your own key**: give the VM a public address and add your key to the VM. See [Give a VM a public floating IP](vm-floating-ip.md).
- **You need a bigger window**: click **Open in new tab**, or the full-screen button next to it.

## Related tutorials

- [Give a VM a public floating IP](vm-floating-ip.md)
- [Open the VNC console of a VM](vm-vnc-console.md)
- [Create an Ubuntu VM in the console](ubuntu-vm-quickstart.md)
- [Managed VM SSH](../../managed-vm-ssh.md)
