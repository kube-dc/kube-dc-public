---
title: Create a Windows VM next to your containers
description: Create a Windows 11 virtual machine in a Kube-DC Project from the console, open PowerShell from the browser, and reach a container in the same Project by its Service name.
sidebar_position: 11
wrapperClassName: tutorial-page
---

# Create a Windows VM next to your containers

This tutorial is for a Project member who needs a Windows machine next to
containers. After you read it, you can create a Windows 11 VM in the console,
open PowerShell from the browser, and call a container by its Service name.

The VM runs in the same Project and on the same private network as your
containers. On kube-dc.cloud, the VM was `Running` 38 seconds after the click.
Windows then needed about fifty minutes for its first setup.

## Before you start

You need the following:

- A Project with room for 2 vCPU, 8 GiB of memory, and 75 GiB of storage. See [How quotas work](../capacity-and-cost/how-quotas-work.md).
- Optional: a container with a Service in the same Project, to test the network. This example uses an nginx Deployment with a Service named `reels-web`.

## Create the VM

1. In the console, open **Virtual machines**.
2. Click **Create virtual machine**.
3. Enter a name.
4. In **Operating system**, select **Windows 11 Enterprise (Golden Image)**.
5. Set **vCPU cores** to `2`. This is the minimum for the image.
6. Set **Memory (GiB)** to `8`. This is the minimum for the image. The root disk is 75 GiB.

   ![The first step of Create virtual machine with the Windows 11 image, 2 vCPU, 8 GiB, and a 75 GiB root disk](../../images/tutorials/windows-vm-quickstart-1-image.jpg)

7. Click **Continue** three times. You can keep the defaults on **Storage & guest** and **Networking & GPU**. The guest login user is `kube-dc`.
8. On **Review**, check the summary.
9. Click **Create virtual machine**.

   ![The Review step with the VirtualMachine YAML and the summary](../../images/tutorials/windows-vm-quickstart-2-review.jpg)

## Wait for the first setup

1. In the list, wait for the state `Running`. On kube-dc.cloud, this took 38 seconds.

   ![The Virtual machines list shows reels-windows as Running with 2 vCPU and 8 GiB](../../images/tutorials/windows-vm-quickstart-3-running.jpg)

2. Wait for Windows to finish its first setup. The setup runs on its own, and you do not need to click anything.
3. To see the screen, open the VM, then open **Console** > **Graphical console**.

On kube-dc.cloud, the lock screen showed about fifty minutes after the click on
**Create**.

![The Graphical console in the Console tab is connected over VNC and shows the Windows 11 lock screen](../../images/tutorials/windows-vm-quickstart-4-lock-screen.jpg)

## Open a shell and call a container

1. Click **SSH terminal**. You get PowerShell as `kube-dc`, with no key on your computer.
2. Call a container in the same Project by its Service name:

   ```powershell
   curl.exe -s reels-web | sls title
   ```

The terminal shows the host name, the Windows edition, and the page title from
the Service:

```console
PS C:\Users\kube-dc> hostname
reels-windows
PS C:\Users\kube-dc> (gcim Win32_OperatingSystem).Caption
Microsoft Windows 11 Enterprise Evaluation
PS C:\Users\kube-dc> curl.exe -s reels-web | sls title

<title>Welcome to nginx!</title>
```

![The SSH terminal shows the host name, the Windows edition, and the nginx page from the reels-web Service](../../images/tutorials/windows-vm-quickstart-5-terminal.jpg)

## Resources used from your plan

The VM uses these resources:

| Resource | Amount |
|---|---|
| vCPU | 2 |
| Memory | 8 GiB |
| Storage | 75 GiB |

The VM has only a private address, so it uses no public IPv4 address.

## Troubleshooting

The following problems can occur:

- **The graphical console is black**: Windows turns its display off when it is idle. Move the pointer over the screen.
- **The password is not accepted right after the first boot**: the VM page shows **Windows is still running its first setup** until the platform has applied the password. Wait until it shows **Password applied in the guest.**, then try again with the same password.
- **The SSH terminal does not connect right after the first boot**: the SSH server starts at the end of the first setup. On kube-dc.cloud, it answered about ten minutes after the lock screen showed. Wait, then click **Reconnect**.
- **The first `(gcim ...)` command takes several seconds**: this is expected. Wait for the output.
- **You need the password of `kube-dc`**: open the VM and click **Reveal guest credentials**. It is also in the Secret `<vm-name>-console-credentials` in your Project. Do not show the password in a screen share.
- **You want a different password**: click **Reset password** on the VM page, then choose **Generate** or **Set my own**. A running VM takes it within about a minute, without a restart. A password changed inside Windows does not last: the platform puts its own back within five minutes.
- **The image is an evaluation edition**: it reports `Windows 11 Enterprise Evaluation`. Its 90 days start with the first boot, and the VM needs Internet access for that. Afterwards Windows shuts down every hour. Microsoft offers no way to turn this edition into a licensed one, so a product key does not help. For more than a test, ask your platform operator for an image made from your own licensed media. `cscript //nologo C:\Windows\System32\slmgr.vbs /xpr` in PowerShell shows when the evaluation ends.
- **Windows shuts down after an hour**: the evaluation is over, or a new VM could not reach Microsoft to start it. If the VM is new, check its Internet access, then run `cscript //nologo C:\Windows\System32\slmgr.vbs /ato` in PowerShell.
- **The VM does not fit in your quota**: Windows needs 8 GiB of memory and 75 GiB of storage. See [How quotas work](../capacity-and-cost/how-quotas-work.md).

## Related tutorials

- [Create an Ubuntu VM in the console](ubuntu-vm-quickstart.md)
- [SSH into a VM from the browser](vm-ssh-from-browser.md)
- [Use a Windows app over remote desktop](windows-app-rdp.md)
- [Create a Windows Server VM](windows-server-vm.md)
- [One big VM or ten small containers](../capacity-and-cost/one-vm-or-ten-containers.md)
