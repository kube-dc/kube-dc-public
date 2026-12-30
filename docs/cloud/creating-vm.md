# Deploy VMs

This page is for a Project member who runs virtual machines in Kube-DC. After you read it, you can create a VM in the console or with kubectl manifests, choose its root disk storage, and expose it to the internet.

## Before you begin

Open a Kube-DC [Project](first-project.md) where you can create VMs.
For the manifest examples, configure [CLI access](cli-kubeconfig.md) and
check that `kubectl` can reach your Project. You can also install
[`virtctl`](https://kubevirt.io/user-guide/user_workloads/virtctl_client_tool/)
for console access.

## VM components

Kube-DC virtualization uses [KubeVirt](https://kubevirt.io/) and three main resources:

- **DataVolume**: manages the VM's disk image. It downloads cloud images and provisions PVCs.
- **VirtualMachine**: defines the VM configuration, resources, and lifecycle.
- **VirtualMachineInstance (VMI)**: represents a running VM instance.

---

## Create a VM in the console

For a persistent VM with named SSH access, use
[Create a managed VM with a persistent disk](managed-vm-ssh.md#create-a-managed-vm-with-a-persistent-disk)
when the wizard offers **Enable managed SSH** for your selected operating
system.

For a disposable VM in a participating managed SSH pilot, use
[Create an ephemeral pilot VM](managed-vm-ssh.md#create-an-ephemeral-pilot-vm).

The console creates a VM in a sheet with four steps: **Image & compute**, **Storage & guest**, **Networking & GPU**, and **Review**. A panel on the right side of the sheet summarizes the VM as you fill in each step.

### Open the creation sheet

1. In the **Project** selector at the top of the console, select your Project.
2. In the section rail, click **Virtual machines**. The **Virtual machines** page lists your VMs with their state, vCPU, memory, private IP, and host.
3. Click **Create virtual machine**. The **Create virtual machine** sheet opens on the **Image & compute** step.

![Virtual machines page with VM counts, filters, the Create virtual machine button, and a table of VMs](images/vm-list-view.png)

To move between steps, click **Continue** and **Back** at the bottom of the sheet. To copy the manifests for a GitOps repository instead of creating the VM in the console, click **or get the YAML for GitOps**.

### Choose the image and compute

Choose **Operating system** first. **Image source** determines how
Kube-DC creates your root disk. **Enable managed SSH** determines whether
Kube-DC manages individual SSH accounts on the VM.

| Image source | How the VM gets its disk | How to sign in |
|---|---|---|
| **Approved managed snapshot** | Kube-DC clones an approved disk with the managed SSH agent installed. | You become the first SSH administrator. You can also allow the Project key where offered. |
| **Prepared snapshot image** | Kube-DC clones a ready disk, also called a *golden*. Choose the snapshot under **Prepared image**. | Use the configured guest login and Project key on supported Linux images. Windows has its own [sign-in options](#windows-11). |
| **Catalog image (registry or HTTP)** | Kube-DC imports the selected image into a new disk. This can take longer than cloning a snapshot. | Check the guest login and first-boot settings for that image. |
| **Custom image URL** | Enter a bootable qcow2 or raw image URL without credentials in **Disk image URL**. | Check that the image supports the login method you plan to use. |
| **Clone an existing project disk** | Choose a bound volume in **Source disk**. The VM gets a copy. | Check the accounts and keys already on that disk. |

If your Project offers managed SSH for Ubuntu, the form selects **Enable
managed SSH** and fixes the source to **Approved managed snapshot**.
Clearing **Also allow the Project SSH key** keeps managed SSH enabled.
Clearing **Enable managed SSH** switches to the regular image sources
where available. For Gentoo, look for the approved managed image in your
Project. The regular Gentoo snapshot uses the Project key.

1. Enter a unique **VM name** using lowercase letters, numbers, and hyphens.
2. Select the operating system. For named accounts, follow
   [Create a managed VM](managed-vm-ssh.md#create-a-managed-vm-with-a-persistent-disk).
3. For a VM without managed SSH, check **Image source**. The form prefers a
   qualified Block snapshot when available. Choose **Catalog image (registry
   or HTTP)** to import a fresh disk when the OS supports import.
4. Set **vCPU cores** and **Memory (GiB)** to at least the displayed minimums.
5. Click **Continue** to open **Storage & guest**. Before creation, confirm
   the source, root disk, and sign-in method in **Review**.

![Image and compute step showing the operating system, image source, CPU, and memory](images/vm-creation-step1.png)

### Choose storage and guest settings

1. In **Storage class**, select where the root disk is stored. Each option shows the class name and what it supports: **Snapshots**, **Live migration**, or **Node-local**. For a prepared snapshot image, the image sets the class and the field is read-only. See [Root disk storage](#root-disk-storage).
2. In **Root disk capacity (GiB)**, enter the disk size. It must be at least the image minimum that the hint under the field shows.
3. Optional: under **Additional data disks**, click **Create new disk** to add an empty data disk.
4. Optional: under **Additional data disks**, click **Attach existing disk** to attach an unused disk of your Project.
5. For Project-key SSH, check **Guest login user**. The platform installs the Project SSH key for this account.
6. Optional: edit **Cloud-init user data** when the field is available. For Project-key SSH, the platform adds the Project SSH key and supported guest credentials when it creates the VM.
7. Click **Continue**. The **Networking & GPU** step opens.

![Storage & guest step with the storage class, root disk capacity, data disks, guest login user, and cloud-init fields](images/vm-creation-step2.png)

The root disk capacity is a floor as well as a size. When you clone a disk or use a prepared snapshot image, the root disk must be at least as large as its source. Otherwise the console reports "The root disk must be at least as large as its source." The platform grows the disk to the size you request before the VM starts, and the guest filesystem expands into it on first boot. On Windows, that expansion happens during the first-boot sequence, so `C:` reaches its full size a few minutes after the VM is created.

Data disks that you add on this step stay in the Project when you delete the VM. **Guest login user** appears only for images that support SSH access. **Cloud-init user data** appears only for images that use a cloud-init disk.

### Choose networking and a GPU

1. In **VPC address allocation**, keep **Automatic** to let the network assign the address of the primary interface.
2. Optional: to set the address yourself, select **Choose an IPv4 address**. The **VPC address IPv4** field appears.
3. Optional: in **VPC address IPv4**, enter the address. The console checks the address again when it creates the VM.
4. Optional: under **Additional interfaces**, select a VLAN network that is assigned to your Project. When none is assigned, the step shows "No additional VLAN networks are assigned."
5. Optional: in **GPU profile**, select a Dedicated GPU VM profile. Keep **No GPU** for an ordinary VM.
6. Optional: in **Number of GPUs**, enter the number of GPUs. The hint under the field shows the maximum available.
7. Click **Continue**. The **Review** step opens.

![Networking & GPU step with VPC address allocation, additional interfaces, and the GPU profile field](images/vm-creation-step3.png)

The **GPU profile** field is available only when your installation enables Dedicated GPU VM passthrough for your Project. Shared GPU (HAMi) pod capacity does not enable it. A GPU VM cannot live migrate, so maintenance on its node requires a shutdown and a restart. After first boot, follow the [guest driver and lifecycle guide](gpu-vm-guests.md).

### Review and create the VM

1. Optional: clear **Start the VM after creation** to leave the VM stopped after the console creates it.
2. Optional: review or edit the manifests on the **Virtual machine YAML** and **Root disk YAML** tabs. When you create data disks on the **Storage & guest** step, the second tab is **Disk YAML**.
3. Click **Create virtual machine**. The console opens the detail page of the VM.

![Review step with the Start the VM after creation checkbox and the Virtual machine YAML tab](images/vm-creation-review.png)

The console validates the edited VM document before it creates the VM's disks. Wait until the VM state is **Running**.

### Manage a VM in the console

To open a VM's detail page, click its name on the **Virtual machines** page.

![VM detail page with the Summary tab, the power controls, and the guest display preview](images/vm-details-view.png)

The detail page has these tabs: **Summary**, **Monitor**, **Configure**, **Disks**, **Network**, **Conditions**, **YAML**, and **Console**. The buttons at the top of the page start, stop, restart, pause, resume, and delete the VM. The buttons that show depend on the VM state.

- To open a browser console, click the **Console** tab. See [Connect to your VM](connecting-vm.md).
- To see the guest password, click **Reveal guest credentials** on the **Summary** tab.
- To change the VM from the list, open the row's **Actions** menu and select **Configure**, **Edit YAML**, or **Delete**.

---

## Create a VM with kubectl

The following resources are created in your active Project. Multus requires a
Kubernetes-qualified network name, so replace `<project-backing-namespace>`
with the current Project's backing namespace. You can print it with
`kubectl config view --minify -o jsonpath='{..namespace}'`.

### Size a VM near your plan's maximum

Your plan sets a maximum CPU and memory per workload; the console shows them
on the Project overview. A VM may use exactly that maximum. Every VM also
needs some CPU and memory for the virtualization that runs alongside it.
Kube-DC adds room for this to your plan's limits and to your organization's
quota, so a VM at the maximum starts when the rest of your quota is free.
Workloads that are already running use part of the quota. Then a VM at the
maximum does not fit, and the console says how much is left.

If your administrator set a project quota equal to the plan, the project has
no room for this overhead: size the VM a little below the maximum, or ask for
a larger project quota.

For a VM close to the maximum, set its resource limits explicitly in the
manifest, equal to its size. Without explicit limits, KubeVirt sets a memory
limit of about twice the requested memory, which can exceed your plan:

```yaml
spec:
  template:
    spec:
      domain:
        cpu:
          cores: 16
        memory:
          guest: 56Gi
        resources:
          requests:
            cpu: "16"
            memory: 56Gi
          limits:
            cpu: "16"
            memory: 56Gi
```

VMs created in the console already set their limits.

### Ubuntu 24.04

<details>
<summary>Ubuntu 24.04: DataVolume and VirtualMachine manifest</summary>

```yaml
apiVersion: cdi.kubevirt.io/v1beta1
kind: DataVolume
metadata:
  name: ubuntu-root
spec:
  pvc:
    accessModes:
    - ReadWriteOnce
    resources:
      requests:
        storage: 12G
    storageClassName: local-path
  source:
    http:
      url: https://cloud-images.ubuntu.com/noble/current/noble-server-cloudimg-amd64.img
---
apiVersion: kubevirt.io/v1
kind: VirtualMachine
metadata:
  name: ubuntu
spec:
  running: true
  template:
    spec:
      networks:
      - name: vpc_net_0
        multus:
          default: true
          networkName: <project-backing-namespace>/default
      domain:
        cpu:
          cores: 1
        memory:
          guest: 1G
        devices:
          interfaces:
          - name: vpc_net_0
            bridge: {}
          disks:
          - name: root-volume
            disk:
              bus: virtio
          - name: cloudinitdisk
            disk:
              bus: virtio
      accessCredentials:
      - sshPublicKey:
          source:
            secret:
              secretName: authorized-keys-default
          propagationMethod:
            qemuGuestAgent:
              users:
              - ubuntu
      readinessProbe:
        guestAgentPing: {}
        failureThreshold: 10
        initialDelaySeconds: 30
        periodSeconds: 10
        timeoutSeconds: 5
      volumes:
      - name: root-volume
        dataVolume:
          name: ubuntu-root
      - name: cloudinitdisk
        cloudInitNoCloud:
          userData: |
            #cloud-config
            package_update: true
            package_upgrade: true
            packages:
              - qemu-guest-agent
            runcmd:
              - systemctl enable --now qemu-guest-agent
```

</details>

```bash
kubectl apply -f ubuntu-vm.yaml
```

:::tip SSH key injection
The `accessCredentials` section injects your SSH public key from the `authorized-keys-default` secret into the VM through the QEMU guest agent. Each name in `users` must be an account that exists in the image, usually its default user: `ubuntu` for Ubuntu, `debian` for Debian, `almalinux` for AlmaLinux, `cloud-user` for RHEL and Oracle Linux. A name the image does not have stops the key from being written.
:::

:::caution AlmaLinux, Rocky Linux, RHEL and CentOS: let the guest agent write SSH keys
On SELinux-enforcing Enterprise Linux guests the guest agent cannot write SSH keys until SELinux allows it. The console's AlmaLinux and CentOS Stream images do this at first boot. For an image of your own:

- **Version 9 and later:** turn on the `virt_qemu_ga_manage_ssh` boolean, which is off by default. In cloud-init:

  ```yaml
  runcmd:
    - setsebool -P virt_qemu_ga_manage_ssh 1
    - systemctl enable --now qemu-guest-agent
  ```

- **Version 8:** the policy has no such boolean, and `setsebool` fails. Load a small module with the rules the boolean enables on version 9. In cloud-init:

  ```yaml
  write_files:
    - path: /etc/selinux/kube-dc-qga-ssh.cil
      content: |
        (allow virt_qemu_ga_t home_root_t (dir (getattr open search)))
        (allow virt_qemu_ga_t home_root_t (lnk_file (read getattr)))
        (allow virt_qemu_ga_t user_home_dir_t (dir (ioctl read write getattr lock open add_name remove_name search)))
        (allow virt_qemu_ga_t user_home_dir_t (lnk_file (read getattr)))
        (typetransition virt_qemu_ga_t user_home_dir_t dir ".ssh" ssh_home_t)
        (allow virt_qemu_ga_t ssh_home_t (dir (ioctl read write create getattr setattr lock open add_name remove_name search)))
        (allow virt_qemu_ga_t ssh_home_t (file (ioctl read write create getattr setattr lock append unlink link rename open)))
        (allow virt_qemu_ga_t self (capability (chown dac_override dac_read_search fowner fsetid)))
  runcmd:
    - semodule -i /etc/selinux/kube-dc-qga-ssh.cil
    - systemctl enable --now qemu-guest-agent
  ```

On a VM that is already running, run the same command (`setsebool -P …` on version 9, or write the file and run `semodule -i` on version 8) as root once. The key arrives within a few minutes without a restart. The VM's SSH terminal and Access tab show the right command for the guest's version.
:::

### Access a VM with SSH

After the VM is running, you can connect to it over SSH with the private key in your Project's `ssh-keypair-default` secret.

#### Extract the SSH private key

To save the private key to a local file, run:

```bash
# Extract the private key from the secret
kubectl get secret ssh-keypair-default -n <project-backing-namespace> -o jsonpath='{.data.id_rsa}' | base64 -d > /tmp/vm_ssh_key
chmod 600 /tmp/vm_ssh_key
```

#### Get the VM's IP address

For a VM with a Floating IP (FIP), read the external IP:

```bash
# Get the external IP from the FIP resource
kubectl get fip -n <project-backing-namespace>
```

For a VM without a FIP (internal access only), read the internal IP:

```bash
# Get the internal IP from the VMI
kubectl get vmi <vm-name> -n <project-backing-namespace> -o jsonpath='{.status.interfaces[0].ipAddress}'
```

#### Connect over SSH

To connect with the extracted key, run:

```bash
# SSH using the extracted private key
ssh -i /tmp/vm_ssh_key <username>@<ip-address>

# Examples:
# Ubuntu VM: ssh -i /tmp/vm_ssh_key ubuntu@198.51.100.9
# Debian VM: ssh -i /tmp/vm_ssh_key debian@10.0.0.131
```

:::info Default users
- **Ubuntu**: `ubuntu`
- **Debian**: `debian`
- **Windows**: `kube-dc`
:::

### Debian 12

<details>
<summary>Debian 12: DataVolume and VirtualMachine manifest</summary>

```yaml
apiVersion: cdi.kubevirt.io/v1beta1
kind: DataVolume
metadata:
  name: debian-root
spec:
  pvc:
    accessModes:
    - ReadWriteOnce
    resources:
      requests:
        storage: 20G
    storageClassName: local-path
  source:
    http:
      url: https://cloud.debian.org/images/cloud/bookworm/latest/debian-12-generic-amd64.qcow2
---
apiVersion: kubevirt.io/v1
kind: VirtualMachine
metadata:
  name: debian
spec:
  running: true
  template:
    spec:
      networks:
      - name: vpc_net_0
        multus:
          default: true
          networkName: <project-backing-namespace>/default
      domain:
        cpu:
          cores: 1
        memory:
          guest: 1G
        devices:
          interfaces:
          - name: vpc_net_0
            bridge: {}
          disks:
          - name: root-volume
            disk:
              bus: virtio
          - name: cloudinitdisk
            disk:
              bus: virtio
      accessCredentials:
      - sshPublicKey:
          source:
            secret:
              secretName: authorized-keys-default
          propagationMethod:
            qemuGuestAgent:
              users:
              - debian
      readinessProbe:
        guestAgentPing: {}
        failureThreshold: 10
        initialDelaySeconds: 30
        periodSeconds: 10
        timeoutSeconds: 5
      volumes:
      - name: root-volume
        dataVolume:
          name: debian-root
      - name: cloudinitdisk
        cloudInitNoCloud:
          userData: |
            #cloud-config
            package_update: true
            package_upgrade: true
            packages:
              - qemu-guest-agent
            runcmd:
              - systemctl enable --now qemu-guest-agent
```

</details>

### Windows 11

To create a Windows VM in the console, follow [Create a VM in the console](#create-a-vm-in-the-console) with these choices:

1. In **Operating system**, select **Windows 11 Enterprise (Golden Image)**. The console selects **Prepared snapshot image**.
2. On **Storage & guest**, review the storage class and minimum root disk size from the snapshot. If the console reports that the snapshot is unavailable, ask your platform operator to prepare it for your project.
3. After the VM is **Running**, open its detail page and click the **Console** tab.
4. Click **Graphical console**. The Windows lock screen appears.

The console restores the root disk from a project snapshot. The Windows golden image includes VirtIO drivers, the QEMU guest agent, SSH, and RDP. The platform applies the UEFI, TPM, and Hyper-V settings defined in the OS catalog.

The image is Microsoft's 90-day evaluation of Windows 11 Enterprise. The period starts with the first boot, which needs Internet access. This edition cannot take a product key; see [Troubleshooting](tutorials/virtual-machines/windows-vm-quickstart.md#troubleshooting) in the Windows tutorial.

:::tip Storage quota
Your project needs enough free storage quota for the snapshot's restore size. For example, a 75 GiB snapshot requires at least 75 GiB of quota for the root disk.
:::

The example uses a Ready project snapshot named `golden-windows-11-golden` on `rbd-vm`. Use your project's snapshot name and compatible storage class if they differ. Set `PROJECT_NAMESPACE` to your project's backing namespace and `SSH_PUBLIC_KEY` to your SSH public key. To have the platform generate console credentials, create the VM in the console.

<details>
<summary>Windows 11 root claim and VirtualMachine manifest</summary>

```yaml
apiVersion: v1
kind: PersistentVolumeClaim
metadata:
  name: win-root
spec:
  accessModes: [ReadWriteOnce]
  volumeMode: Filesystem
  storageClassName: rbd-vm
  resources:
    requests:
      storage: 75Gi
  dataSource:
    apiGroup: snapshot.storage.k8s.io
    kind: VolumeSnapshot
    name: golden-windows-11-golden
---
apiVersion: kubevirt.io/v1
kind: VirtualMachine
metadata:
  name: win
spec:
  running: true
  template:
    spec:
      networks:
      - name: vpc_net_0
        multus:
          default: true
          networkName: PROJECT_NAMESPACE/default
      domain:
        machine:
          type: q35
        cpu:
          cores: 2
          model: host-model
        memory:
          guest: 8G
        features:
          acpi: {}
          apic: {}
          hyperv:
            frequencies: {}
            relaxed: {}
            reset: {}
            runtime: {}
            spinlocks:
              spinlocks: 8191
            synic: {}
            vapic: {}
            vpindex: {}
          smm:
            enabled: true
        firmware:
          bootloader:
            efi:
              persistent: true
              secureBoot: false
        devices:
          interfaces:
          - name: vpc_net_0
            bridge: {}
          disks:
          - name: root-volume
            disk:
              bus: virtio
            bootOrder: 1
          - name: cloudinitdisk
            disk:
              bus: virtio
          tpm:
            persistent: true
      volumes:
      - name: root-volume
        persistentVolumeClaim:
          claimName: win-root
      - name: cloudinitdisk
        cloudInitNoCloud:
          userData: |
            #cloud-config
            users:
              - name: kube-dc
                groups: Administrators
                ssh_authorized_keys:
                  - SSH_PUBLIC_KEY
```

</details>

:::note Windows images
Windows cloud images must be prepared with the VirtIO drivers and the QEMU guest agent installed. To prepare golden images, see [Managing OS images](/platform/managing-os-images) and [Windows VM setup](/platform/windows-vm-setup).
:::

---

## Root disk storage

For a prepared image, **Block** means the VM uses a disk device directly.
**Filesystem** means the disk is a file on a volume. Both can start from
a snapshot. These labels describe how the platform stores the disk.
The guest can use its own filesystem in either case.

The snapshot can fix the storage class. When you can choose a **Storage
class** under **Storage & guest**, use these labels to compare the options.

| Label on the option | What you get | Trade-off |
|---|---|---|
| **Node-local** | Storage on the disk of one node, with the best durable-write latency. | The disk stays on its host. There is no live migration, and a node drain stops the VM. Snapshots, if the class supports them, stay on that host. |
| **Snapshots** | Replicated storage that supports volume snapshots. | Higher durable-write latency for fsync-heavy workloads. |
| **Live migration** | Replicated storage that can hold a live-migratable VM. | Higher durable-write latency for fsync-heavy workloads. |

For live migration, choose a compatible **Block** snapshot and CPU pool
and enable migration when you create the VM. The storage label alone
doesn't enable it. A VM with a dedicated GPU can't live migrate.

Operators find the cluster-side mechanics (storage tiers, enabling RBD, migration pools, and the CPU-headroom rule) in [VM storage tiers and live migration](/platform/vm-storage-tiers).

### Create a live-migratable VM

Check **Image source** first. If you see only **Approved managed snapshot**,
the managed SSH creation form has no live migration option. The storage class
alone cannot enable it. The steps below apply only when your installation
offers **Prepared snapshot image** and a compatible Block image. If the
image allows it, clearing **Enable managed SSH** reveals the other image
sources. This creates a VM without managed SSH. Check how you will sign in
before you continue.

For a VM without live migration, plan for downtime when the operator drains
its node. The VM stops. Its restart depends on its run strategy, available
hosts and storage. A node-local disk stays on its original host. Coordinate
shutdown and restart with the operator.

1. Open the **Create virtual machine** sheet. See [Open the creation sheet](#open-the-creation-sheet).
2. In **Operating system**, select the operating system.
3. In **Image source**, select **Prepared snapshot image**.
4. In **Prepared image**, select an image whose option shows `Block`.
5. Click **Continue**.
6. Select **Enable live migration (shared Block disk and compatible CPU pool)**.
7. In **CPU compatibility pool**, select a pool. Each option shows the CPU vendor, the CPU model, and the number of compatible hosts.
8. Click **Continue**.
9. In **GPU profile**, keep **No GPU**.
10. Click **Continue**. The **Review** step opens.
11. Click **Create virtual machine**.

Selecting this option at creation requires no permission to start a migration. An operator handles migration during maintenance.

The checkbox is unavailable when the platform reports no CPU compatibility pool, or when you selected a GPU profile. During node maintenance, Kube-DC can live migrate the VM to another compatible node. Application availability still depends on the health of the guest, the storage, the network, and the migration.

:::warning CPU headroom for migration
A live migration briefly runs **two copies** of the VM (source and target) while memory
is copied. Keep **free CPU quota of at least the VM's CPU count**, or a migration waits until
you free capacity. Prefer smaller HA VMs, or migrate them one at a time.
:::

### The generated manifest

A live-migratable VM is made of explicit KubeVirt resources. No mutating webhook
changes them. Kube-DC also adds two descriptive labels
(`kube-dc.com/vm-profile` and `kube-dc.com/storage-tier`) so the choice is visible in
`kubectl`, but **nothing depends on them**. The spec fields are the source of
truth. You can write the same manifest by hand:

<details>
<summary>Ubuntu 24.04: live-migratable VM (generated manifest)</summary>

```yaml
# Root disk: an RWX Block clone of the OS's Block golden snapshot.
# accessModes: ReadWriteMany + volumeMode: Block + storageClassName: rbd-vm
# provide the shared disk. Also check CPU compatibility and VM settings.
apiVersion: v1
kind: PersistentVolumeClaim
metadata:
  name: ubuntu-root
  labels:
    kube-dc.com/vm-profile: migratable       # descriptive only
    kube-dc.com/storage-tier: rbd-vm-block    # descriptive only
spec:
  accessModes:
  - ReadWriteMany
  volumeMode: Block
  storageClassName: rbd-vm
  resources:
    requests:
      storage: 12Gi
  dataSource:
    apiGroup: snapshot.storage.k8s.io
    kind: VolumeSnapshot
    name: golden-ubuntu-24-04-block   # the per-project Block golden snapshot
---
apiVersion: kubevirt.io/v1
kind: VirtualMachine
metadata:
  name: ubuntu
  labels:
    kube-dc.com/vm-profile: migratable
    kube-dc.com/storage-tier: rbd-vm-block
spec:
  running: true
  template:
    spec:
      evictionStrategy: LiveMigrate    # drain a node ⇒ live-migrate, don't kill
      networks:
      - name: vpc_net_0
        multus:
          default: true
          networkName: <project-backing-namespace>/default
      domain:
        cpu:
          cores: 1
          model: Skylake-Server-IBRS   # pinned to the migration pool's CPU model
        memory:
          guest: 2G
        devices:
          interfaces:
          - name: vpc_net_0
            bridge: {}
          disks:
          - name: root-volume
            disk:
              bus: virtio
          - name: cloudinitdisk
            disk:
              bus: virtio
      accessCredentials:
      - sshPublicKey:
          source:
            secret:
              secretName: authorized-keys-default
          propagationMethod:
            qemuGuestAgent:
              users:
              - ubuntu
      volumes:
      - name: root-volume
        persistentVolumeClaim:
          claimName: ubuntu-root
      - name: cloudinitdisk
        cloudInitNoCloud:
          userData: |
            #cloud-config
            packages:
              - qemu-guest-agent
            runcmd:
              - systemctl enable --now qemu-guest-agent
```

</details>

The three facts that make it migratable are the PVC's `ReadWriteMany` + `Block` +
`rbd-vm`, the VM's `evictionStrategy: LiveMigrate`, and the pinned `cpu.model`. Verify
with:

```bash
kubectl get vmi ubuntu -n <project-backing-namespace> \
  -o jsonpath='{range .status.conditions[*]}{.type}={.status} {end}'
# Expected: LiveMigratable=True StorageLiveMigratable=True
```

### Monitor VM status

```bash
# List VMs
kubectl get vm

# Watch a VM come up
kubectl get vm -w

# Check running instances and IP addresses
kubectl get vmi
```

---

## Expose a VM with a floating IP

Floating IPs (FIPs) map a public address to a VM through one-to-one NAT. The FIP resolves the VM's internal IP through the QEMU guest agent, so you do not look up IP addresses by hand.

```yaml
apiVersion: kube-dc.com/v1
kind: FIp
metadata:
  name: debian-fip
spec:
  externalNetworkType: public
  vmTarget:
    vmName: debian
    interfaceName: vpc_net_0
```

```bash
kubectl apply -f debian-fip.yaml
```

Check the assigned external IP:

```bash
kubectl get fip
```

```
NAME         TARGET IP    EXTERNAL IP    VM       INTERFACE   READY
debian-fip   10.0.0.131   198.51.100.16   debian   vpc_net_0   true
```

Connect to the VM over SSH:

```bash
ssh debian@198.51.100.16
```

:::tip No EIP required
When a FIP uses `externalNetworkType: public`, the platform allocates and binds a dedicated public EIP. You do not create an EIP separately.
:::

### Expose VM ports with a LoadBalancer Service

To expose specific ports (for example, SSH on a non-standard port) without a dedicated public IP, create a LoadBalancer Service:

```yaml
apiVersion: v1
kind: Service
metadata:
  name: ubuntu-ssh
  annotations:
    service.nlb.kube-dc.com/bind-on-default-gw-eip: "true"
spec:
  type: LoadBalancer
  selector:
    vm.kubevirt.io/name: ubuntu
  ports:
  - name: ssh
    port: 2222
    targetPort: 22
```

This binds to the Project's shared EIP. Connect to:

```bash
ssh -p 2222 ubuntu@<project-eip>
```

For more options, including HTTPS routes and dedicated EIPs, see [Service exposure](service-exposure.md).

---

## Best practices

- **Use SSH keys**: the `authorized-keys-default` secret is auto-created per project; add your public keys there
- **Enable guest agent**: always include `qemu-guest-agent` in cloud-init for proper IP reporting, readiness probes, and SSH key injection
- **Right-size resources**: Linux VMs typically need 1 vCPU / 1 GB RAM minimum; Windows needs 2 vCPUs / 8 GB RAM
- **Use readiness probes**: `guestAgentPing` ensures the VM is fully booted before being marked Ready

## Troubleshooting

| Issue | Check |
|-------|-------|
| VM stuck in provisioning | Run `kubectl get dv` to check the DataVolume download progress |
| VM running but not Ready | Run `kubectl get vmi` to verify that the guest agent is connected |
| No IP assigned | Check `networkName` matches your project's default network |
| SSH key not injected | Verify the `authorized-keys-default` secret exists and the guest agent is running, then read the VMI's `AccessCredentialsSynchronized` condition (below). The console shows the same reason on the VM's SSH terminal and Access tab |
| `AccessCredentialsSynchronized` is `False`: `failed to lookup user` | The user in `accessCredentials` does not exist in the guest. Set `users` to an account the image has, then restart the VM |
| `AccessCredentialsSynchronized` is `False`: `Permission denied` on an AlmaLinux, Rocky, RHEL or CentOS guest | SELinux blocks the guest agent. As root in the VM, run `setsebool -P virt_qemu_ga_manage_ssh 1` on version 9 or later, or load the module from the caution above on version 8. No restart is needed |
| Docker in the VM: `git clone` / `docker pull` / `apt-get` hangs then fails, but `curl` works | Docker's default MTU (1500) is larger than the Project network's MTU (1400 by default). Set `{"mtu": 1400}`, or the value `ip link show` reports, in `/etc/docker/daemon.json`, then restart Docker. See [Network MTU](networking-overview.md#network-mtu) |

```bash
# Check events for errors
kubectl get events --sort-by=.lastTimestamp

# Why the SSH key did not reach the guest
kubectl get vmi ubuntu -o jsonpath='{.status.conditions[?(@.type=="AccessCredentialsSynchronized")]}'

# Access VM console directly
virtctl console ubuntu

# Find the launcher pod, then inspect its compute-container log
kubectl get pods -l kubevirt.io/domain=ubuntu
kubectl logs <virt-launcher-pod> -c compute
```

## Next steps

- [Connect to your VM](connecting-vm.md): browser consoles, SSH, and remote console options
- [VM lifecycle](vm-lifecycle.md): Start, stop, and restart VMs
- [Block storage](block-storage.md): Storage classes, disks and volumes
- [Service exposure](service-exposure.md): Expose VM services to the internet
- [Public and floating IPs](public-floating-ips.md): Manage IP addresses
