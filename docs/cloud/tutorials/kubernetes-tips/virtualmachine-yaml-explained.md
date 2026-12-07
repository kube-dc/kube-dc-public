---
title: Read the YAML of a virtual machine
description: Read the VirtualMachine and DataVolume YAML that the Kube-DC console writes for a VM, section by section. Nothing is created while you read it.
sidebar_position: 12
wrapperClassName: tutorial-page
---

# Read the YAML of a virtual machine

This tutorial is for a Project member who creates virtual machines and wants
to manage them as code. After you read it, you can find the YAML that the
console writes for a VM and understand each section.

A virtual machine on Kube-DC is two Kubernetes objects: a `VirtualMachine`
and a `DataVolume` for its root disk. The console shows both on the
**Review** step of **Create virtual machine**. Nothing is created while you
read the YAML.

## Open the review step

To see the YAML without creating a VM, do these steps:

1. In your Project, open **Virtual machines**.
2. Click **Create virtual machine**.
3. In **VM name**, type a name, for example `my-vm`. Keep the other defaults.
4. Click **Continue** three times to reach **Review**.

The **Virtual machine YAML** tab shows the VM.

![The Review step of Create virtual machine shows the VirtualMachine YAML with apiVersion kubevirt.io/v1, kind VirtualMachine, and name my-vm](../../images/tutorials/virtualmachine-yaml-explained-1-review-step.jpg)

When you are done, close the sheet, or click **Create virtual machine** to
create the VM.

## Object type and start state

The top of the file says what the object is, and that the VM starts right
away:

```yaml
apiVersion: kubevirt.io/v1
kind: VirtualMachine
metadata:
  name: my-vm
  namespace: <organization>-<project>
  labels:
    kube-dc.com/vm-profile: default
    kube-dc.com/storage-tier: local
  annotations:
    kube-dc.com/os-name: Ubuntu 24.04 LTS
    kube-dc.com/cloud-user: ubuntu
spec:
  running: true
```

`<organization>-<project>` is the namespace of your Project.

![The top of the VirtualMachine YAML and the summary of the VM: Ubuntu 24.04 LTS, 1 vCPU, 1 GiB, and a 19 GiB root disk](../../images/tutorials/virtualmachine-yaml-explained-2-kind-virtualmachine.jpg)

## Network

The VM joins the default network of your Project, the same network that your
containers use:

```yaml
      networks:
        - name: vpc_net_0
          multus:
            default: true
            networkName: <organization>-<project>/default
```

## CPU and memory

The `domain` section holds CPU and memory. Requests equal limits, and your
pool counts the requests:

```yaml
      domain:
        cpu:
          cores: 1
        memory:
          guest: 1Gi
        resources:
          requests:
            cpu: "1"
            memory: 1Gi
          limits:
            cpu: "1"
            # ...
```

![The networks section with vpc_net_0 on the Project network, and the domain section with CPU, memory, and resources](../../images/tutorials/virtualmachine-yaml-explained-3-network.jpg)

## Disks and SSH access

The disks follow. `root-volume` boots first, and `cloudinitdisk` holds the
cloud-init data:

```yaml
          disks:
            - name: root-volume
              disk:
                bus: virtio
              bootOrder: 1
            - name: cloudinitdisk
              disk:
                bus: virtio
```

![The disks root-volume and cloudinitdisk on the virtio bus, and the readinessProbe](../../images/tutorials/virtualmachine-yaml-explained-4-cpu-memory.jpg)

The `accessCredentials` section adds your Project SSH key for the user
`ubuntu` through the guest agent:

```yaml
      accessCredentials:
        - sshPublicKey:
            source:
              secret:
                secretName: authorized-keys-default
            propagationMethod:
              qemuGuestAgent:
                users:
                  - ubuntu
```

![The accessCredentials section delivers the SSH key from the secret authorized-keys-default to the user ubuntu through qemuGuestAgent](../../images/tutorials/virtualmachine-yaml-explained-5-disks.jpg)

## Root disk

Click the **Root disk YAML** tab. The root disk is a `DataVolume` that is
imported from the Ubuntu image. The console writes this YAML:

```yaml
apiVersion: cdi.kubevirt.io/v1beta1
kind: DataVolume
metadata:
  name: my-vm-root
  namespace: <organization>-<project>
  labels:
    kube-dc.com/vm-profile: default
    kube-dc.com/storage-tier: local
spec:
  pvc:
    accessModes:
      - ReadWriteOnce
    volumeMode: Filesystem
    resources:
      requests:
        storage: 19Gi
    storageClassName: local-path
  source:
    registry:
      url: docker://registry.kube-dc.cloud/cdi-os/ubuntu-24.04:20261017@sha256:3cfa55de6688bd6626c6fa15d493e0cb601ca54751847b50b2fb43eeea68400b
      pullMethod: node
```

![The Root disk YAML tab shows a DataVolume named my-vm-root with a ReadWriteOnce volume of 19Gi](../../images/tutorials/virtualmachine-yaml-explained-6-datavolume.jpg)

The summary next to the YAML reads "Ubuntu 24.04 LTS, 1 vCPU · 1 GiB, root
disk 19 GiB · local-path, Project VPC, VPC address Automatic, no GPU".

## Apply the YAML with kubectl

Click **or get the YAML for GitOps** to get both files. Put them in
Git, and apply them with `kubectl` to get the same VM:

```bash
kubectl apply -f my-vm-root.yaml -f my-vm.yaml
```

The file names are examples.

## Resource usage

With the defaults shown here, the VM uses these resources from your plan:

| Resource | Amount |
|---|---|
| vCPU | 1 |
| Memory | 1 GiB |
| Storage | 19 GiB |
| Public IPv4 | 0 |

## Troubleshooting

These are the usual problems:

- **"datavolumes ... already exists" when you apply**: a root disk named
  `<vm-name>-root` exists, for example from a deleted VM. Delete that volume,
  or use another VM name.
- **The namespace does not match**: the YAML uses your Project namespace,
  `<organization>-<project>`. To apply the files to another Project, change
  `namespace` in both files.
- **The VM does not start after you apply**: `running: true` starts the VM
  after its root disk is imported. Until then, the VM shows **Provisioning**.

## Related tutorials

- [Create an Ubuntu VM in the console](../virtual-machines/ubuntu-vm-quickstart.md)
- [How KubeVirt runs a VM as a pod](kubevirt-vms-as-pods.md)
- [Requests and limits](requests-vs-limits.md)
