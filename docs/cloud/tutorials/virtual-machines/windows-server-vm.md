---
title: Create a Windows Server VM
description: Create a Windows Server 2022 or 2025 VM with a password you choose, connect over RDP or SSH, add and grow data disks, and activate it with your own license.
sidebar_position: 12
wrapperClassName: tutorial-page
---

# Create a Windows Server VM

This tutorial is for a Project member who needs a Windows server. After you read
it, you can create a Windows Server 2022 or 2025 VM with a password you choose, connect to
it over remote desktop or SSH, add and grow data disks, and activate it with your
own license.

In our tests, the VM was `Running` about 20 seconds after the click. Windows then
finished its first setup and accepted the password about six minutes later.

## Before you start

You need the following:

- A Project with room for 2 vCPU, 8 GiB of memory, and 45 GiB of storage. See [How quotas work](../capacity-and-cost/how-quotas-work.md).
- A Windows Server license to activate the VM after the evaluation period. The image is the 180-day evaluation of Windows Server Standard and has no product key.
- Optional: the `kube-dc` CLI, for a remote desktop from your computer without a public IP.

## Create the VM

1. In the console, open **Virtual machines**.
2. Click **Create virtual machine**.
3. Enter a name.
4. In **Operating system**, select **Windows Server 2025 Standard (Evaluation)** or **Windows Server 2022 Standard (Evaluation)**. Both work the same way; this page applies to either.
5. Set **vCPU cores** to `2` or more and **Memory (GiB)** to `8` or more. These are the minimums for the image. The root disk is 45 GiB; you can choose a larger one.
6. Click **Continue**. In **Password**, choose one of the following:
   - **Set my own**: type the password twice. Use at least three of upper-case letters, lower-case letters, digits, and symbols, and do not include the login name.
   - **Generate (reveal it on the VM page)**: the platform creates a strong password.
7. Click **Continue** until **Review**, check the summary, and click **Create virtual machine**.

The login name is `kube-dc`. It is the only account that can log in: the built-in
`Administrator` is disabled.

## Wait for the first setup

1. In the list, wait for the state `Running`.
2. Open the VM. Windows runs its first setup on its own. To watch it, open **Console** > **Graphical console**.
3. The setup is done when the VM page shows **Password applied in the guest.** Until then, it shows **Windows is still running its first setup**. In our tests, this took about five minutes.

During the setup, the `kube-dc` account and the SSH server are not ready yet. A
login fails with "The user name or password is incorrect", and the SSH terminal
reports that the relay could not reach the VM's SSH service. Both work once the
setup is done; you do not need to change the password. The first setup runs
only once: after a restart, the login works as soon as Windows is up.

## Connect over remote desktop

Open the VM, then open the **Connect** tab. The **Remote desktop** card shows
the login, the password with **Reveal** and **Reset password**, and the ways to
connect:

- **From your computer**: run the command shown on the card. It opens a private tunnel to the VM and starts your RDP client. The VM needs no public IP.

  ```bash
  kube-dc rdp vm <project>/<vm> --open
  ```

- **From a network**: the card shows the project address with port `3389`. RDP is reachable from VMs and VPN clients in the same Project.
- **From the internet**: assign a floating IP to the VM on its **Network** tab. The card then shows the external address with port `3389`. RDP that is open to the internet attracts attacks: use a strong password and remove the floating IP when you are done.

Log in as `kube-dc` with your password. For other clients and the public IP
route, see [Use a Windows app over remote desktop](windows-app-rdp.md).

## Connect over SSH

The VM runs an OpenSSH server with PowerShell as the shell. The keys of your
Project are installed for `kube-dc`.

- In the browser: open the VM and click **SSH terminal**.
- From a VM or VPN client in the same Project:

  ```bash
  ssh kube-dc@<project-address>
  ```

Managed SSH, which signs you in with your own account, is not available for
Windows. Sign in with the Project key, or with the password over remote desktop
or the console.

## Add and grow data disks

1. Open the VM, then open the **Storage** tab.
2. Click **Add disk** and create an empty disk. The running VM gets it without a restart.

Windows brings the new disk online, formats it as NTFS with the label `data`, and
gives it the next free drive letter. In our tests, the disk was ready as `D:`
about one minute after it was attached.

To grow a disk, click **Expand disk** and enter the new size. Windows extends the
last volume on that disk into the new space within a few minutes.

A disk that already holds data is brought online but never formatted. A disk
with a Linux file system or other data Windows cannot read stays as it is.

## Change the password

Open the VM, click **Reset password**, then choose **Generate** or **Set my own**.
A running VM takes the new password within about a minute, without a restart.

A password changed inside Windows does not last: the platform puts the password
from the VM page back within five minutes. Change it on the VM page instead.

## Activate Windows

The VM runs the evaluation edition for 180 days, counted from its first boot. The VM needs
Internet access to start that period. Afterwards Windows shuts down every hour. To see when
the evaluation ends, run this in PowerShell:

```powershell
cscript //nologo C:\Windows\System32\slmgr.vbs /xpr
```

To keep using the VM, convert it to the licensed edition with a product key for the same
release (2022 or 2025). Do this before you make the VM a domain controller: Windows cannot
convert one. Run PowerShell as `kube-dc`:

```powershell
DISM /Online /Set-Edition:ServerStandard /ProductKey:XXXXX-XXXXX-XXXXX-XXXXX-XXXXX /AcceptEula
```

Windows restarts to finish the conversion. For a Datacenter license, use
`ServerDatacenter`. Volume licenses can use your KMS host instead.

## Resources used from your plan

The VM uses these resources:

| Resource | Amount |
|---|---|
| vCPU | 2 or more |
| Memory | 8 GiB or more |
| Storage | 45 GiB or more, plus your data disks |

The VM has only a project address. A floating IP uses a public IPv4 address.

## Troubleshooting

The following problems can occur:

- **The password is not accepted right after you create the VM**: Windows is still in its first setup, and the VM page shows **Windows is still running its first setup**. Wait until it shows **Password applied in the guest.**, then try again with the same password.
- **The SSH terminal says the relay could not reach the VM's SSH service**: right after you create the VM, the SSH server is not running yet. Wait for the first setup to finish, then click **Reconnect**.
- **The graphical console is black**: Windows turns its display off when it is idle. Move the pointer over the screen.
- **A new disk does not show in Explorer**: wait a minute; the platform brings disks online every minute. In **Disk Management**, check that the disk is online.
- **A grown disk keeps its old size**: Windows extends only the last volume of the disk. A volume that sits before another partition cannot grow into the space after it.
- **The VM does not fit in your quota**: Windows Server needs 8 GiB of memory and 45 GiB of storage. See [How quotas work](../capacity-and-cost/how-quotas-work.md).

## Related tutorials

- [Use a Windows app over remote desktop](windows-app-rdp.md)
- [Add and resize a VM disk without downtime](vm-disk-add-resize.md)
- [Give a VM a public floating IP](vm-floating-ip.md)
- [Create a Windows VM next to your containers](windows-vm-quickstart.md)
