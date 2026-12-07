---
title: Bring your own VM image
description: Create a VM from any bootable qcow2 or raw cloud image by its URL. Kube-DC downloads the image into the root disk of the VM and boots it.
sidebar_position: 107
wrapperClassName: tutorial-page
---

# Bring your own VM image

This tutorial is for a Project member who needs an operating system that is not
in the image catalog. After you read it, you can create a VM from the URL of a
bootable qcow2 or raw cloud image.

Kube-DC downloads the image into the root disk of the VM and boots it. On
kube-dc.cloud, a Rocky Linux 9 GenericCloud image of 649 MB, which is not in
the catalog, was a running VM about two minutes after the click on **Create**.

## Before you start

You need the following:

- A Project with room for the VM.
- The URL of a cloud image that boots on KVM. The image must run cloud-init, so the platform can add your Project SSH key. The URL must not contain credentials.

This example uses the following image URL:

```text
https://dl.rockylinux.org/pub/rocky/9/images/x86_64/Rocky-9-GenericCloud-Base.latest.x86_64.qcow2
```

## Create the VM from the image

1. Open **Virtual machines** and click **Create virtual machine**.
2. Enter a name.
3. In **Operating system**, select the catalog entry closest to your image. It sets the defaults. For Rocky Linux, this example uses **CentOS Stream 9**.
4. In **Image source**, select **Custom image URL**.
5. Paste the address into **Disk image URL**.

   ![The Create virtual machine form with the Image source Custom image URL and the Rocky Linux qcow2 address in Disk image URL](../../images/tutorials/bring-your-own-vm-image-1-url.jpg)

6. Set the vCPU and memory, for example 2 vCPU and 4 GiB.
7. Click **Continue**.
8. In **Guest login user**, enter the default user of the image, `rocky` for Rocky Linux. The platform installs the Project SSH key for that user.

   ![The Storage and guest step with the Guest login user rocky](../../images/tutorials/bring-your-own-vm-image-2-user.jpg)

9. Click **Continue** twice.
10. Click **Create virtual machine**. The list shows the VM while the platform downloads the image, then **Running**.

## Check the guest

1. Open the VM.
2. Open **Console** > **SSH terminal**.
3. Check the operating system:

   ```bash
   grep PRETTY /etc/os-release
   ```

   ![The SSH terminal shows PRETTY_NAME="Rocky Linux 9.9 (Blue Onyx)"](../../images/tutorials/bring-your-own-vm-image-3-rocky.jpg)

On kube-dc.cloud, this example gave these results:

- **Image**: Rocky-9-GenericCloud-Base, a 649 MB qcow2 file.
- **Time from Create to Running**: about 2 minutes (126 seconds).
- **Guest**: `PRETTY_NAME="Rocky Linux 9.9 (Blue Onyx)"`, with the user `rocky`.

## Resources used from your plan

The platform copies the image into the root disk of the VM in your Project. The
VM uses the storage of your pool for the disk size that you set. It also uses
CPU and memory while it runs. The download itself has no charge, because
kube-dc.cloud has no traffic charges.

## Troubleshooting

The following problems can occur:

- **The VM boots but SSH refuses the key**: the **Guest login user** must be the default user of the image, such as `rocky`, `debian`, or `fedora`. The image must also run cloud-init.
- **The image does not boot**: use a cloud image built for KVM or OpenStack, in qcow2 or raw format. An ISO installer is not a disk image.
- **The console shows no IP address**: install `qemu-guest-agent` in the image or through cloud-init. The platform reads the address through it.

## Related tutorials

- [Create an Ubuntu VM in the console](ubuntu-vm-quickstart.md)
- [SSH into a VM from the browser](vm-ssh-from-browser.md)
- [Read the YAML of a virtual machine](../kubernetes-tips/virtualmachine-yaml-explained.md)
- [Creating a VM](../../creating-vm.md)
