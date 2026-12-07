---
title: How KubeVirt runs a VM as a pod
description: With KubeVirt, a virtual machine is a Kubernetes object that runs inside a pod called virt-launcher. The pod requests the CPU and memory of the VM, has its address, and counts against the same quota.
sidebar_position: 72
wrapperClassName: tutorial-page
---

# How KubeVirt runs a VM as a pod

This tutorial is for a Project member who runs virtual machines next to
containers. After you read it, you can find the pod that runs a VM and read
what it requests from your pool.

KubeVirt adds virtual machines to Kubernetes. A VM is a Kubernetes object
(`VirtualMachine`). When the VM runs, it runs inside a pod called
`virt-launcher-<vm-name>-<id>`. That pod requests the CPU and memory of the
VM, plus a KVM device, and it has the same private address as the VM. So a
VM uses the same network, the same quota, and the same `kubectl` as your
containers.

## Prerequisites

You need the following:

- A Project with a running VM. This example uses `reels-vm` with Ubuntu
  24.04, 2 vCPU, and 4 GiB of memory. To create a VM, see
  [Create an Ubuntu VM in the console](../virtual-machines/ubuntu-vm-quickstart.md).
- `kubectl` for your Project. In the console, open your Project and click
  **Open project console**.

## Note the VM size and address

Open the VM in the console. Note its size and private address.

![The VM reels-vm is Running with 2 vCPU, 4 GiB, and the private address 10.2.0.39](../../images/tutorials/kubevirt-vms-as-pods-1-vm.jpg)

## List the VMs

The VM is an object in your Project, like a Deployment or a Service. Run
this command:

```bash
kubectl get vm
```

The output is:

```text
NAME       AGE   STATUS    READY
reels-vm   10m   Running   True
```

![kubectl get vm shows reels-vm as Running and Ready](../../images/tutorials/kubevirt-vms-as-pods-2-object.jpg)

## Find the pod of the VM

KubeVirt starts one `virt-launcher` pod for each running VM. Run this
command:

```bash
kubectl get pod -o name \
  | grep virt
```

The output is:

```text
pod/virt-launcher-reels-vm-jfcjc
```

![The pod virt-launcher-reels-vm-jfcjc](../../images/tutorials/kubevirt-vms-as-pods-3-pod.jpg)

## Read the requests of the pod

Use the pod name from the previous command:

```bash
kubectl get pod virt-launcher-reels-vm-jfcjc \
  -o json | jq '.spec.containers[0].resources.requests'
```

The main container of the pod requests these resources:

```json
{
  "cpu": "2",
  "devices.kubevirt.io/kvm": "1",
  "devices.kubevirt.io/tun": "1",
  "devices.kubevirt.io/vhost-net": "1",
  "ephemeral-storage": "50M",
  "memory": "4592762881"
}
```

![The container requests 2 CPUs, a KVM device, and about 4.3 GiB of memory](../../images/tutorials/kubevirt-vms-as-pods-4-requests.jpg)

The pod requests two CPUs, as configured. The memory is 4 GiB plus about
0.3 GiB that KubeVirt adds for the processes that run the machine.
`devices.kubevirt.io/kvm` is the KVM device of the node, so the VM uses
hardware virtualization.

## Compare the addresses

Run these commands:

```bash
kubectl get vmi \
  | awk '{print $1, $4}'
kubectl get pod -o wide \
  | awk '/virt/ {print $1, $6}'
```

The VM and its pod have the same address:

```text
NAME IP
reels-vm 10.2.0.39
virt-launcher-reels-vm-jfcjc 10.2.0.39
```

![The VM and its pod both have the address 10.2.0.39](../../images/tutorials/kubevirt-vms-as-pods-5-address.jpg)

`vmi` is the `VirtualMachineInstance`, the running instance of the VM. It
owns the pod.

## List VMs and pods together

Run this command:

```bash
kubectl get vm,pod -o name
```

![The VM and the pods of the Project in one list](../../images/tutorials/kubevirt-vms-as-pods-6-side-by-side.jpg)

## Plan usage

A VM counts against your pool like a pod, because it is one. On
kube-dc.cloud, the Project used 0.76 CPU and 1.4 GiB of memory before the VM.
With the VM, it used 2.77 CPU and 5.7 GiB. That is 2 vCPU and 4 GiB for the
machine, and about 0.3 GiB of overhead. The 20 GiB root disk counts against
the storage of the pool.

## Troubleshooting

These are the usual problems:

- **The pod requests more memory than the VM has**: this is the overhead of
  running the machine. Plan about 0.3 GiB on top of a 4 GiB VM.
- **`kubectl describe pod` shows two `Requests` blocks**: the pod has a
  second, small container next to the main one. On kube-dc.cloud, it
  requested 5m of CPU and 35M of memory.
- **`kubectl exec` into the pod is refused**: this is by design in a
  Project. To get a shell in the VM, use the SSH terminal in the console. See
  [SSH into a VM from the browser](../virtual-machines/vm-ssh-from-browser.md).
- **`kubectl get pod` shows many pods**: filter by name with `grep virt`, or
  by label with `kubectl get pod -l vm.kubevirt.io/name=<vm-name>`.

## Clean up

To delete the VM, do these steps:

1. In the console, open the VM.
2. Click **Delete VM**.
3. Select **Delete associated disks**.
4. Confirm with the name of the VM.

## Related tutorials

- [Read the YAML of a virtual machine](virtualmachine-yaml-explained.md)
- [Create a Windows VM next to your containers](../virtual-machines/windows-vm-quickstart.md)
- [How quotas work](../capacity-and-cost/how-quotas-work.md)
