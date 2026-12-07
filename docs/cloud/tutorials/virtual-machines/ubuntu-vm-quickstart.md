---
title: Create an Ubuntu VM in the console
description: Create an Ubuntu 24.04 virtual machine in the Kube-DC console and open an SSH terminal to it. The VM needs no public IP.
sidebar_position: 2
wrapperClassName: tutorial-page
---

# Create an Ubuntu VM in the console

This tutorial is for a Project member who needs a Linux virtual machine. After
you read it, you can create an Ubuntu 24.04 VM in the Kube-DC console and open
a shell in it from the browser.

The VM runs in the same Project and private network as your containers. It
uses CPU, memory, and storage from your plan. On kube-dc.cloud, the VM was
running 103 seconds after the click on **Create**.

## Before you start

You need the following:

- A Project.
- Free capacity in your plan for 1 vCPU, 2 GiB of memory, and 20 GiB of storage.

## Create the VM

1. In the console, open your Project.
2. In the section rail, click **Virtual machines**.
3. Click **Create virtual machine**.

   ![The Virtual machines page of an empty Project with the Create virtual machine button](../../images/tutorials/ubuntu-vm-quickstart-1-vm-list.jpg)

4. On **Image & compute**, enter these values:
   - **VM name**: `ubuntu-demo`
   - **Operating system**: `Ubuntu 24.04 LTS`
   - **vCPU cores**: `1`
   - **Memory (GiB)**: `2`

   ![The Image and compute step with the VM name ubuntu-demo and Ubuntu 24.04 LTS selected](../../images/tutorials/ubuntu-vm-quickstart-2-image-and-compute.jpg)

5. Click **Continue**.
6. On **Storage & guest**, set **Root disk capacity (GiB)** to `20`.
7. Keep **Guest login user** as `ubuntu`. The platform adds your Project SSH key for that user.

   ![The Storage and guest step with a 20 GiB root disk and the guest login user ubuntu](../../images/tutorials/ubuntu-vm-quickstart-3-storage-and-guest.jpg)

8. Click **Continue**.
9. On **Networking & GPU**, keep **VPC address allocation** on **Automatic**, and click **Continue**.
10. On **Review**, keep **Start the VM after creation** selected.
11. Click **Create virtual machine**.

The review also shows the YAML of the VM and its root disk. To read that YAML,
see [Read the YAML of a virtual machine](../kubernetes-tips/virtualmachine-yaml-explained.md).

![The Review step with the generated VirtualMachine YAML and the Create virtual machine button](../../images/tutorials/ubuntu-vm-quickstart-4-review.jpg)

## Wait for the VM

In the list, the VM shows **Provisioning** while Kube-DC imports the image.
Then it shows **Running**. To update the list, click **Refresh**.

![The VM list with ubuntu-demo in the Provisioning state, with 1 vCPU and 2 GiB](../../images/tutorials/ubuntu-vm-quickstart-5-provisioning.jpg)

On kube-dc.cloud, the VM was **Running** 103 seconds after the click on
**Create**. It has a private address in your Project network, for example
`10.2.0.37`. It has no public IP.

![The VM list with ubuntu-demo in the Running state](../../images/tutorials/ubuntu-vm-quickstart-6-running.jpg)

## Open a shell

The guest needs about one more minute to finish booting after the VM shows
**Running**.

1. Click the name of the VM. The **Summary** tab shows its private address.
2. Open the **Console** tab.
3. Click **SSH terminal**. You get a shell as `ubuntu`, with no SSH key on your computer.
4. Check the guest:

   ```bash
   lsb_release -ds && uname -r
   ```

The terminal shows the release and the kernel:

```text
ubuntu@ubuntu-demo:~$ lsb_release -ds && uname -r
No LSB modules are available.
Ubuntu 24.04.5 LTS
6.8.0-147-generic
```

![The SSH terminal in the Console tab, signed in as ubuntu, shows Ubuntu 24.04.5 LTS](../../images/tutorials/ubuntu-vm-quickstart-7-ssh-terminal.jpg)

## Resources used from your plan

The VM uses these resources:

| Resource | Amount |
|---|---|
| vCPU | 1 |
| Memory | 2 GiB |
| Storage | 20 GiB |
| Public IPv4 | 0 |

## Troubleshooting

The following problems can occur:

- **The VM stays in Provisioning**: on kube-dc.cloud, the VM showed **Provisioning** for about 73 seconds. Wait for the image import to finish.
- **Create fails with "datavolumes ... already exists"**: a root disk with the same name is left from a deleted VM. Delete the volume `<vm-name>-root` under **Block storage** > **Volumes**, or use another VM name. Replace `<vm-name>` with the name of the VM.
- **The SSH terminal does not connect right after Running**: the guest needs up to a minute more to finish booting. Wait, then click **SSH terminal** again.

## Related tutorials

- [Read the YAML of a virtual machine](../kubernetes-tips/virtualmachine-yaml-explained.md)
- [What fits in a Dev Pool](../capacity-and-cost/what-fits-in-dev-pool.md)
- [SSH into a VM from the browser](vm-ssh-from-browser.md)
- [Create a Windows VM next to your containers](windows-vm-quickstart.md)
- [Creating a VM](../../creating-vm.md)
