import {Metal3RemediationDiagram} from '@site/src/components/Diagram/PlatformFlowDiagrams';
import {Metal3TopologyDiagram} from '@site/src/components/Diagram/PlatformTopologyDiagrams';

# Metal3 bare-metal worker nodes

This guide covers a qualified bare-metal worker workflow for the Kube-DC
management cluster using [Metal3](https://metal3.io/), Bare Metal Operator,
Ironic, and Cluster API Provider Metal3. The workflow controls power and can
erase or reprovision enrolled hosts. Validate hardware support, network
reachability, image compatibility, and rollback in a non-production pool first.

There are two ways to add a bare-metal worker:

- **Provision the server, then join it with the CLI.** Install the OS through
  one `BareMetalHost`, then run `kube-dc bootstrap install` with
  `--join-server`. This path needs no Cluster API objects. See
  [Add a server to the running cluster](provision-bare-metal-servers-metal3.md#add-a-server-to-the-running-cluster).
- **Scale a Cluster API pool.** A `MachineDeployment` provisions and joins the
  servers. This page covers that path.

To install the OS on servers before a Kube-DC installation exists, see
[Provision bare-metal servers with a Metal3 bastion](provision-bare-metal-servers-metal3.md).
That guide also lists BMC, switch, and image problems found on real hardware.
Most of them apply to this workflow too.

## Architecture

<details data-github-only>
<summary>Diagram source for GitHub</summary>

```
┌─────────────────────────────────────────────────────────────────────────────────┐
│                     KUBE-DC MANAGEMENT CLUSTER                                  │
│                                                                                 │
│   ┌─────────────┐  ┌─────────────┐  ┌─────────────┐                             │
│   │  master-1   │  │  master-2   │  │  master-3   │  ← Control-plane nodes      │
│   │  RKE2 server│  │  RKE2 server│  │  RKE2 server│    (already installed)      │
│   │  OVN-DB     │  │  OVN-DB     │  │  OVN-DB     │                             │
│   └──────┬──────┘  └──────┬──────┘  └──────┬──────┘                             │
│          │                │                │                                    │
│   ┌──────┴────────────────┴────────────────┴──────┐                             │
│   │          Metal3 Control Plane Components      │                             │
│   │                                               │                             │
│   │  ┌──────────────────┐  ┌───────────────────┐  │                             │
│   │  │  Bare Metal      │  │  Ironic           │  │                             │
│   │  │  Operator (BMO)  │  │  (Provisioning)   │  │                             │
│   │  │                  │  │                   │  │                             │
│   │  │  Manages BMH CRs │  │  PXE/Virtual Media│  │                             │
│   │  └────────┬─────────┘  └────────┬──────────┘  │                             │
│   │           │                     │             │                             │
│   │  ┌────────┴─────────────────────┴──────────┐  │                             │
│   │  │  CAPM3 (Cluster API Provider Metal3)    │  │                             │
│   │  │  + Metal3 IPAM Controller               │  │                             │
│   │  └─────────────────────────────────────────┘  │                             │
│   └─────────────────────────┬─────────────────────┘                             │
│                             │                                                   │
│                             │  BMC (IPMI/Redfish/iDRAC)                         │
│                             ▼                                                   │
│   ┌─────────────────────────────────────────────────────────────────────────┐   │
│   │                     BARE-METAL WORKER POOL                              │   │
│   │                                                                         │   │
│   │   ┌───────────┐ ┌───────────┐  ┌───────────┐  ┌───────────┐             │   │
│   │   │ worker-1  │ │ worker-2  │  │ worker-3  │  │ worker-N  │             │   │
│   │   │ RKE2 agent│ │ RKE2 agent│  │ RKE2 agent│  │ RKE2 agent│             │   │
│   │   │ KubeVirt  │ │ KubeVirt  │  │ KubeVirt  │  │ KubeVirt  │             │   │
│   │   └───────────┘ └───────────┘  └───────────┘  └───────────┘             │   │
│   └─────────────────────────────────────────────────────────────────────────┘   │
└─────────────────────────────────────────────────────────────────────────────────┘

Network Connectivity:
─────────────────────
  Management network ── Nodes: Kubernetes API, node traffic, and administration
  Cloud provider net ──── Eligible nodes only when ext-cloud is configured
  Public provider net ─── Eligible nodes only when ext-public is configured
  BMC network ─────────── Metal3/Ironic services → host BMCs
```

</details>

<Metal3TopologyDiagram />

### How it works

1. **Enroll**: Register each bare-metal server as a `BareMetalHost` (BMH) CR with its BMC address and credentials
2. **Inspect**: Ironic powers on the server through BMC, boots the Ironic Python Agent (IPA) ramdisk through PXE or virtual media, and collects hardware inventory (CPUs, RAM, disks, NICs, MAC addresses)
3. **Provision**: When a `MachineDeployment` scales up, CAPM3 selects an `available` BMH, writes an OS image to disk through Ironic, and injects cloud-init user/network data
4. **Join**: The provisioned server boots into Ubuntu with RKE2 agent pre-configured, joins the management cluster, and becomes a schedulable worker node
5. **Heal**: `MachineHealthCheck` monitors node health; if a node becomes unhealthy, the Metal3 remediation controller power-cycles it through BMC or reprovisions it

## Before you begin

### Hardware requirements

| Requirement | Details |
|-------------|---------|
| **BMC access** | Each worker server must have a Baseboard Management Controller (IPMI, Redfish, iDRAC, iLO) reachable from the management cluster |
| **PXE or Virtual Media boot** | Servers must support network boot (PXE) or Redfish Virtual Media for OS provisioning |
| **Boot mode** | UEFI recommended (legacy BIOS supported but not recommended) |
| **Network interfaces** | Interfaces required by the selected management and provider-network topology; a trunk is needed only when that topology carries VLANs |
| **Storage** | At least one disk for OS installation (SSD recommended, 100 GB+) |

### Network requirements

The management cluster nodes must be able to reach:

| Target | Protocol | Port | Purpose |
|--------|----------|------|---------|
| Worker BMCs | IPMI/Redfish | 623 (IPMI), 443 (Redfish) | Power management, virtual media |
| Worker PXE NICs | DHCP + TFTP | 67-69, 6180 | PXE boot (if not using virtual media) |
| Worker management NICs | SSH | 22 | Post-provisioning verification |

Workers need management-cluster connectivity and every provider network used
by workloads scheduled on them. They do not require an unused public or cloud
VLAN merely because a control-plane node has it. Match Kube-OVN
ProviderNetwork node selection and interface configuration to the actual
cabling. See the [network model](installation-overview.md#network-model).

### Software requirements

| Component | Status | Notes |
|-----------|--------|-------|
| **Kube-DC management cluster** | Required | Compatible installed cluster; three server nodes are the reference HA profile in the [Installation guide](installation-guide.md) |
| **cert-manager** | Already installed | Deployed by the kube-dc installer (Flux) |
| **Cluster API core** | Already installed | Deployed by the kube-dc installer (Flux) |
| **CAPM3 + BMO + Ironic** | To be installed | This guide covers installation |
| **OS disk image** | To be prepared | Ubuntu 26.04 with RKE2 agent pre-baked |

### Information to collect

Before proceeding, gather the following for **each worker server**:

| Info | Example | How to obtain |
|------|---------|---------------|
| BMC IP address | `192.168.1.101` | Check BMC/iDRAC web UI or server documentation |
| BMC protocol | `redfish-virtualmedia`, or `idrac-virtualmedia` for Dell iDRAC | Depends on hardware vendor (see [supported hardware](https://book.metal3.io/bmo/supported_hardware)) |
| BMC credentials | `admin` / `password` | Set through BMC web interface |
| Boot NIC MAC address | `aa:bb:cc:dd:ee:01` | Check `ip link` output or BMC hardware inventory |
| Management NIC name | `eth0` or `eno1` | Varies by hardware; inspect after first boot |
| Trunk NIC name | `eth1` or `enp94s0f0np0` | The VLAN-capable NIC connected to cloud/provider switch |

---

## Phase 1: install the Metal3 components

### 1.1 Install the Ironic Standalone Operator and BMO

Ironic is the provisioning engine that Metal3 uses to control hardware through
BMC protocols. The Bare Metal Operator (BMO) manages the `BareMetalHost`
lifecycle. Cluster API Provider Metal3 does not install either of them.

Install pinned releases of the Ironic Standalone Operator (IrSO) and BMO, and
connect BMO to Ironic. The commands, the tested versions, and their checksums
are in
[Install Ironic, BMO, and the image server](provision-bare-metal-servers-metal3.md#install-ironic-bmo-and-the-image-server).
Do not install IrSO from the `main` branch of its repository.

Wait for both operators:

```bash
kubectl -n ironic-standalone-operator-system wait \
  --for=condition=Available --timeout=300s \
  deploy/ironic-standalone-operator-controller-manager

kubectl -n baremetal-operator-system wait \
  --for=condition=Available --timeout=300s \
  deploy/baremetal-operator-controller-manager
```

### 1.2 Deploy Ironic

Create the Ironic deployment. Adjust the network settings to match your BMC network:

```yaml
# ironic.yaml
apiVersion: ironic.metal3.io/v1alpha1
kind: Ironic
metadata:
  name: ironic
  namespace: baremetal-operator-system
spec:
  version: "39.0"
  nodeSelector:
    kubernetes.io/hostname: master-1     # The node that has the address in ipAddress
  networking:
    interface: eth0                       # Management interface on master nodes
    ipAddress: 192.168.0.1               # Management IP of the node running Ironic
    dhcp:
      networkCIDR: 192.168.0.0/18        # Management network CIDR
      rangeBegin: 192.168.10.1           # DHCP range for PXE boot (avoid conflicts)
      rangeEnd: 192.168.10.254
```

```bash
kubectl apply -f ironic.yaml
kubectl -n baremetal-operator-system wait --for=condition=Ready ironic/ironic --timeout=900s
```

Without `spec.database`, Ironic keeps its state in a local SQLite database, and
BMO registers the hosts again after an Ironic restart. To use MariaDB, create
the database first, then set `spec.database` with `host`, `name`, and
`credentialsName`.

This example runs Ironic on the host network of one node. To run Ironic
without host networking behind a MetalLB address, see
[Ironic behind MetalLB](provision-bare-metal-servers-metal3.md#ironic-behind-metallb).

:::warning PXE compared with Virtual Media
If your qualified hardware supports **Redfish Virtual Media**, you can skip the PXE DHCP configuration. Virtual Media mounts the boot ISO directly through BMC, avoiding PXE network complexity. Use BMC addresses like `redfish-virtualmedia://192.168.1.101/redfish/v1/Systems/1` in your BareMetalHost specs. For Dell iDRAC, use `idrac-virtualmedia://192.168.1.101/redfish/v1/Systems/System.Embedded.1` instead. Metal3 does not support `redfish-virtualmedia` for iDRAC.

The IPA ramdisk still needs an IP address on the provisioning network. If it does not apply the static network data from `preprovisioningNetworkDataName`, give it an address from a DHCP server that answers only known MAC addresses. See [Give the IPA ramdisk an address](provision-bare-metal-servers-metal3.md#give-the-ipa-ramdisk-an-address).
:::

### 1.3 Initialize CAPM3

The Kube-DC installer already deploys Cluster API core components. Add the Metal3 infrastructure provider and IPAM:

```bash
clusterctl init --infrastructure metal3 --ipam metal3
```

This installs:
- **CAPM3**: Cluster API Provider Metal3 (manages `Metal3Machine`, `Metal3MachineTemplate`)
- **Metal3 IPAM**: IP address management for static IP assignment during provisioning

Use a CAPM3 release that supports the Cluster API version of your installation.

### 1.4 Verify Metal3 stack

```bash
# Check all Metal3 components are running
kubectl get pods -n capm3-system
kubectl get pods -n baremetal-operator-system
kubectl get pods -n ironic-standalone-operator-system

# Verify CRDs are installed
kubectl api-resources | grep metal3
# Expected: baremetalhosts, metal3machines, and metal3machinetemplates
```

---

## Phase 2: prepare the worker OS image

Metal3 provisions servers by writing a disk image. This image must contain:
- **Ubuntu 26.04 LTS** base system. The Ceph profile of Kube-DC needs Linux 7.0 or later. See the [Installation guide](installation-guide.md#phase-1-server-preparation)
- **`linux-generic` and `linux-firmware`**. The cloud image has a virtual-machine kernel and no NIC firmware
- **A generic initramfs** that contains the storage driver of the server
- **RKE2 agent** binaries (pre-installed but not started)
- **cloud-init** for first-boot configuration (network, hostname, cluster join)
- **Kernel modules** required by Kube-OVN (`openvswitch`, `nf_conntrack`)

### 2.1 Build the image

Use a tool like [image-builder](https://github.com/kubernetes-sigs/image-builder), or customize the Ubuntu cloud image with `virt-customize` (libguestfs).

Ubuntu 26.04 builds its initramfs with dracut. A kernel that you install inside
the build VM gets a host-only initramfs without the RAID driver of the server.
Write the dracut configuration first:

```bash
cat > 90-generic.conf <<'EOF'
hostonly="no"
add_drivers+=" megaraid_sas mpt3sas ahci nvme sd_mod "
EOF
```

Then download the image, verify it, and customize it. Run the commands as one
script in an empty directory:

```bash
#!/usr/bin/env bash
set -euo pipefail   # Stop at the first failed command, so that a failed verification stops the build

# Download the Ubuntu 26.04 cloud image and verify it against the signed checksum file
URL=https://cloud-images.ubuntu.com/resolute/current
wget $URL/resolute-server-cloudimg-amd64.img $URL/SHA256SUMS $URL/SHA256SUMS.gpg
gpgv --keyring /usr/share/keyrings/ubuntu-cloudimage-keyring.gpg SHA256SUMS.gpg SHA256SUMS
grep 'resolute-server-cloudimg-amd64.img$' SHA256SUMS | sha256sum -c -

# Give the root file system space for the kernel and the firmware
qemu-img resize resolute-server-cloudimg-amd64.img 12G
virt-customize -a resolute-server-cloudimg-amd64.img --no-network \
  --run-command 'growpart /dev/sda 1 && resize2fs /dev/sda1'

# Customize. The dracut configuration must be in place before the kernel installs
virt-customize -a resolute-server-cloudimg-amd64.img \
  --mkdir /etc/dracut.conf.d \
  --copy-in 90-generic.conf:/etc/dracut.conf.d \
  --install curl,iptables,linux-generic,linux-firmware,nftables,open-iscsi \
  --run-command 'curl -sfL https://get.rke2.io | INSTALL_RKE2_VERSION=v1.35.12+rke2r1 INSTALL_RKE2_TYPE=agent sh -' \
  --run-command 'systemctl enable rke2-agent.service' \
  --write /etc/modules-load.d/kube-dc.conf:'nf_conntrack' \
  --run-command 'echo "fs.inotify.max_user_watches=1524288" >> /etc/sysctl.d/99-kube-dc.conf' \
  --run-command 'echo "fs.inotify.max_user_instances=4024" >> /etc/sysctl.d/99-kube-dc.conf' \
  --run-command 'echo "net.ipv4.ip_forward=1" >> /etc/sysctl.d/99-kube-dc.conf' \
  --run-command 'dracut --force --regenerate-all' \
  --run-command 'truncate -s 0 /etc/machine-id && cloud-init clean --logs --seed'
```

Install `nfs-common` only if a workload needs NFS. It starts `rpcbind`, which
can expose TCP and UDP port 111. Check existing mounts and keep that port
private before enabling NFS.

Use the RKE2 version of the running cluster in `INSTALL_RKE2_VERSION`.

Do not replace `/etc/resolv.conf` and do not disable `systemd-resolved` in the
image. The node must use the resolvers from its network data, because the
platform domain must resolve from every node. For the reasons behind each
image change, see
[Prepare the server image](provision-bare-metal-servers-metal3.md#prepare-the-server-image).

### 2.2 Host the image

Make the image available over HTTP from a server reachable by Ironic:

```bash
# Compute checksum
sha256sum resolute-server-cloudimg-amd64.img > resolute-server-cloudimg-amd64.img.sha256sum

# Serve via nginx, Apache, or any HTTP server
# Example URL: http://192.168.0.1:8080/images/resolute-server-cloudimg-amd64.img
```

---

## Phase 3: enroll the bare-metal hosts

### 3.1 Create BMC credentials

Create a Kubernetes secret for each worker server's BMC credentials:

```yaml
# bmh-secrets.yaml
apiVersion: v1
kind: Secret
metadata:
  name: worker-1-bmc
  namespace: baremetal-operator-system
type: Opaque
stringData:
  username: admin
  password: your-bmc-password
---
apiVersion: v1
kind: Secret
metadata:
  name: worker-2-bmc
  namespace: baremetal-operator-system
type: Opaque
stringData:
  username: admin
  password: your-bmc-password
```

```bash
kubectl apply -f bmh-secrets.yaml
```

### 3.2 Create BareMetalHost resources

For a Dell iDRAC, use the address form
`idrac-virtualmedia://<bmc-address>/redfish/v1/Systems/System.Embedded.1`,
where `<bmc-address>` is the address of the iDRAC.

:::danger Servers that can reach a SAN
Do not use this example unchanged on a server whose HBA connects to a SAN.
`automatedCleaningMode: metadata` erases the metadata of every disk that the
ramdisk detects, SAN LUNs included. A `rootDeviceHints` entry with only a
minimum size can select a SAN LUN as the root disk. Read
[Protect SAN LUNs](provision-bare-metal-servers-metal3.md#protect-san-luns)
before you enroll such a server.
:::

Register each server with its BMC address, boot MAC, and boot mode:

```yaml
# baremetalhosts.yaml
apiVersion: metal3.io/v1alpha1
kind: BareMetalHost
metadata:
  name: worker-1
  namespace: baremetal-operator-system
spec:
  online: true
  bootMACAddress: "aa:bb:cc:dd:ee:01"    # MAC of the PXE/management NIC
  bootMode: UEFI
  bmc:
    address: redfish-virtualmedia://192.168.1.101/redfish/v1/Systems/1
    credentialsName: worker-1-bmc
    disableCertificateVerification: true
  automatedCleaningMode: metadata          # Clean disk metadata between provisions
  rootDeviceHints:
    minSizeGigabytes: 100                  # Select disk ≥100 GB for OS install
---
apiVersion: metal3.io/v1alpha1
kind: BareMetalHost
metadata:
  name: worker-2
  namespace: baremetal-operator-system
spec:
  online: true
  bootMACAddress: "aa:bb:cc:dd:ee:02"
  bootMode: UEFI
  bmc:
    address: redfish-virtualmedia://192.168.1.102/redfish/v1/Systems/1
    credentialsName: worker-2-bmc
    disableCertificateVerification: true
  automatedCleaningMode: metadata
  rootDeviceHints:
    minSizeGigabytes: 100
```

```bash
kubectl apply -f baremetalhosts.yaml
```

### 3.3 Wait for inspection

Watch the BMH resources progress through `registering` → `inspecting` → `available`:

```bash
kubectl get bmh -n baremetal-operator-system -w

# NAME       STATE        CONSUMER   ONLINE   ERROR   AGE
# worker-1   registering             true             10s
# worker-1   inspecting              true             30s
# worker-1   available               true             5m
# worker-2   available               true             5m
```

After a BMH reaches `available`, Ironic has successfully:
- Powered on the server through BMC
- Booted the IPA ramdisk
- Collected hardware inventory (CPUs, RAM, disks, NICs with MAC addresses)
- Powered the server back off

Inspect the discovered hardware:

```bash
kubectl get bmh worker-1 -n baremetal-operator-system -o jsonpath='{.status.hardware}' | jq .
```

This shows every discovered NIC and disk, plus the CPU and the RAM. You need these values to configure the network data templates.

---

## Phase 4: configure the CAPI resources for worker provisioning

:::warning The pool needs a Cluster object
Every resource in this phase names the Cluster API cluster `kube-dc-mgmt`. A
`MachineDeployment` works only if a `Cluster` object with that name, and its
`Metal3Cluster`, exist in the same namespace. The `kube-dc` CLI installs the
management cluster without Cluster API, so it does not create these objects,
and this page does not create them. Create and test them in a non-production
pool before you use this phase. If you do not need a pool that scales, join
each provisioned server with the CLI. See
[Add a server to the running cluster](provision-bare-metal-servers-metal3.md#add-a-server-to-the-running-cluster).
:::

### 4.1 Create Metal3 IPAM pool

Define an IP pool for worker management network addresses:

```yaml
# ippool-mgmt.yaml
apiVersion: ipam.metal3.io/v1alpha1
kind: IPPool
metadata:
  name: worker-mgmt-pool
  namespace: baremetal-operator-system
spec:
  clusterName: kube-dc-mgmt
  namePrefix: worker-mgmt
  pools:
    - start: 192.168.0.50
      end: 192.168.0.99
      prefix: 18
      gateway: 192.168.0.254
```

```bash
kubectl apply -f ippool-mgmt.yaml
```

### 4.2 Create Metal3DataTemplate

The `Metal3DataTemplate` defines how network data and metadata are generated for each provisioned worker. This is critical, because it tells cloud-init how to configure the server's network interfaces.

```yaml
# metal3datatemplate.yaml
apiVersion: infrastructure.cluster.x-k8s.io/v1beta1
kind: Metal3DataTemplate
metadata:
  name: worker-data-template
  namespace: baremetal-operator-system
spec:
  clusterName: kube-dc-mgmt
  metaData:
    objectNames:
      - key: local-hostname               # The hostname is the name of the BareMetalHost
        object: baremetalhost
  networkData:
    links:
      ethernets:
        # Management NIC: carries Kubernetes API, SSH, node-to-node traffic
        - id: mgmt-nic
          macAddress:
            fromHostInterface: eth0       # Matched against BMH hardware inventory
          type: phy
          mtu: 1500
        # Trunk NIC: carries cloud and provider VLANs
        # Do NOT assign an IP; Kube-OVN manages this via OVS bridges
        - id: trunk-nic
          macAddress:
            fromHostInterface: eth1       # Matched against BMH hardware inventory
          type: phy
          mtu: 9000
    networks:
      ipv4:
        - id: mgmt-network
          ipAddressFromIPPool: worker-mgmt-pool
          link: mgmt-nic
          routes:
            - network: 0.0.0.0
              prefix: 0
              gateway:
                fromIPPool: worker-mgmt-pool
    services:
      dns:
        - 192.168.0.253                   # A resolver that answers the platform names and internet names. Keep it outside the IP pool
```

Use only resolvers that return the internal view of the platform domain. Do
not add a public resolver as a second server. See
[DNS on the nodes](provision-bare-metal-servers-metal3.md#dns-on-the-nodes).

```bash
kubectl apply -f metal3datatemplate.yaml
```

:::warning NIC Name Matching
The `fromHostInterface` values (`eth0`, `eth1`) must match the NIC names discovered during BMH inspection. Check `kubectl get bmh worker-1 -o jsonpath='{.status.hardware.nics}'` to see the actual interface names on your hardware. If NICs have different names across servers, use MAC-based matching or ensure consistent naming through udev rules in the OS image.
:::

### 4.3 Create Metal3MachineTemplate

```yaml
# metal3machinetemplate.yaml
apiVersion: infrastructure.cluster.x-k8s.io/v1beta1
kind: Metal3MachineTemplate
metadata:
  name: worker-machine-template
  namespace: baremetal-operator-system
spec:
  template:
    spec:
      image:
        url: http://192.168.0.1:8080/images/resolute-server-cloudimg-amd64.img
        checksum: http://192.168.0.1:8080/images/resolute-server-cloudimg-amd64.img.sha256sum
        checksumType: sha256
        format: qcow2
      dataTemplate:
        name: worker-data-template
      hostSelector: {}                    # Selects any available BMH (or use matchLabels)
```

```bash
kubectl apply -f metal3machinetemplate.yaml
```

### 4.4 Create Cloud-Init UserData

The cloud-init user data configures RKE2 agent to join the management cluster and applies required system settings:

```yaml
# worker-userdata-secret.yaml
apiVersion: v1
kind: Secret
metadata:
  name: worker-userdata
  namespace: baremetal-operator-system
type: Opaque
stringData:
  userData: |
    ## template: jinja
    #cloud-config
    hostname: '{{ ds.meta_data.local_hostname }}'
    manage_etc_hosts: true

    write_files:
      - path: /etc/rancher/rke2/config.yaml
        owner: root:root
        permissions: '0600'
        content: |
          token: <RKE2_JOIN_TOKEN>
          server: https://192.168.0.1:9345
          cni: none

      - path: /etc/sysctl.d/99-kube-dc.conf
        owner: root:root
        permissions: '0644'
        content: |
          fs.inotify.max_user_watches=1524288
          fs.inotify.max_user_instances=4024
          net.ipv4.ip_forward=1

    runcmd:
      - sysctl --system
      - modprobe nf_conntrack
      - systemctl enable rke2-agent.service
      - systemctl start rke2-agent.service
```

cloud-init renders the `{{ ... }}` expressions only when the first line of the
user data is `## template: jinja`. In an expression, write a hyphen in a
metadata key as an underscore: the key `local-hostname` is
`ds.meta_data.local_hostname`. RKE2 detects the node IP from the management
interface, which is the only interface with an address.

:::warning Security
Replace `<RKE2_JOIN_TOKEN>` with the actual token from `master-1`:
```bash
sudo cat /var/lib/rancher/rke2/server/node-token
```
Do not commit the join token or this rendered Secret to Git. Deliver it through the platform's approved encrypted-secret workflow, restrict read access to the provisioning controllers, and rotate it after suspected exposure.
:::

```bash
kubectl apply -f worker-userdata-secret.yaml
```

### 4.5 Create MachineDeployment

The `MachineDeployment` controls how many worker nodes to provision and links all the templates together:

```yaml
# machinedeployment.yaml
apiVersion: cluster.x-k8s.io/v1beta1
kind: MachineDeployment
metadata:
  name: kube-dc-workers
  namespace: baremetal-operator-system
  labels:
    cluster.x-k8s.io/cluster-name: kube-dc-mgmt
    nodepool: kube-dc-worker-pool
spec:
  clusterName: kube-dc-mgmt
  replicas: 2                             # Number of worker nodes to provision
  selector:
    matchLabels:
      cluster.x-k8s.io/cluster-name: kube-dc-mgmt
      nodepool: kube-dc-worker-pool
  template:
    metadata:
      labels:
        cluster.x-k8s.io/cluster-name: kube-dc-mgmt
        nodepool: kube-dc-worker-pool
    spec:
      clusterName: kube-dc-mgmt
      bootstrap:
        dataSecretName: worker-userdata
      infrastructureRef:
        apiVersion: infrastructure.cluster.x-k8s.io/v1beta1
        kind: Metal3MachineTemplate
        name: worker-machine-template
      version: v1.35.12                   # The Kubernetes version of the RKE2 agent in the image
```

```bash
kubectl apply -f machinedeployment.yaml
```

Watch the provisioning:

```bash
# Watch BMH state changes
kubectl get bmh -n baremetal-operator-system -w

# Watch Machine status
kubectl get machines -n baremetal-operator-system

# Watch nodes joining the cluster
kubectl get nodes -w
```

Provisioning time depends on firmware, cleaning policy, image size, and network throughput. Watch the BareMetalHost and Machine conditions and establish a timeout from measurements on the qualified hardware pool.

---

## Phase 5: post-provisioning network configuration

After worker nodes join the cluster, configure Kube-OVN networking to include them.

### 5.1 Update ProviderNetwork

The Kube-OVN `ProviderNetwork` must include the worker nodes so they can participate in cloud and provider VLAN traffic. If workers have the **same trunk NIC name** as the masters, they are automatically included through `defaultInterface`. If NICs differ, add `customInterfaces`:

```bash
# Check what NIC names the workers have
kubectl get bmh worker-1 -n baremetal-operator-system \
  -o jsonpath='{.status.hardware.nics[*].name}'
```

Do not apply a raw `ProviderNetwork` object. The fleet repository is the source
of truth, and Flux reverts a direct change. Add the interface of each
different node as a `customInterfaces` entry through the fleet, then commit and
reconcile. See
[Verify ProviderNetwork and custom NIC mapping](installation-guide.md#42-verify-providernetwork-and-custom-nic-mapping)
for the patch.

Verify all nodes (masters + workers) are ready in the ProviderNetwork:

```bash
kubectl get provider-networks ext-cloud -o jsonpath='{.status.readyNodes}' | jq .
# Expected: ["master-1", "master-2", "master-3", "worker-1", "worker-2"]
```

### 5.2 Node labels

Worker nodes provisioned by Metal3 do **not** need the `kube-ovn/role=master` label. That label is only for control-plane nodes that run the OVN Northbound and Southbound databases. However, verify these labels are **absent** on workers:

```bash
# Workers should NOT have these labels:
kubectl get node worker-1 --show-labels | grep -E 'kube-ovn/role|kube-dc-manager'
# Expected: no output
```

| Label | Masters | Workers | Purpose |
|-------|---------|---------|---------|
| `kube-ovn/role=master` | Yes | No | Runs OVN central databases |
| `kube-dc-manager=true` | Yes | No | Schedules Kube-DC control-plane pods |
| `node-role.kubernetes.io/worker` | No | Yes (auto) | Standard Kubernetes worker role |

### 5.3 Verify worker networking

After the ProviderNetwork is updated, Kube-OVN creates OVS bridges on the worker nodes:

```bash
# Check OVS bridges on a worker
kubectl exec -n kube-system -it $(kubectl get pod -n kube-system -l app=ovs-ovn \
  --field-selector spec.nodeName=worker-1 -o name) -- ovs-vsctl show

# Check that VLAN subinterfaces were created
kubectl get provider-networks ext-cloud -o jsonpath='{.status.vlans}'
# Expected: ["vlan200","vlan300"] (your cloud and provider VLANs)
```

---

## Phase 6: health checks and auto-remediation

Metal3 supports automated health checking and remediation of worker nodes through CAPI `MachineHealthCheck` and `Metal3RemediationTemplate` resources.

### 6.1 Create Metal3RemediationTemplate

The remediation template defines the strategy for handling unhealthy nodes. Use the **reboot** strategy for bare metal. It power-cycles the server through the BMC instead of reprovisioning from scratch:

```yaml
# metal3remediationtemplate.yaml
apiVersion: infrastructure.cluster.x-k8s.io/v1beta1
kind: Metal3RemediationTemplate
metadata:
  name: worker-remediation
  namespace: baremetal-operator-system
spec:
  template:
    spec:
      strategy:
        type: Reboot
        retryLimit: 2                     # Retry power-cycle up to 2 times
        timeout: 600s                     # Wait 10 minutes for node to recover
```

### 6.2 Create MachineHealthCheck

```yaml
# machinehealthcheck.yaml
apiVersion: cluster.x-k8s.io/v1beta1
kind: MachineHealthCheck
metadata:
  name: worker-healthcheck
  namespace: baremetal-operator-system
spec:
  clusterName: kube-dc-mgmt
  # Match all machines in the worker pool
  selector:
    matchLabels:
      nodepool: kube-dc-worker-pool
  # Safety valve: don't remediate if >40% of nodes are unhealthy
  maxUnhealthy: 40%
  # Time to wait for a new node to join before considering it unhealthy
  nodeStartupTimeout: 30m                 # Bare metal is slow: allow 30 minutes
  # Conditions that trigger remediation
  unhealthyConditions:
    - type: Ready
      status: Unknown
      timeout: 300s                       # Node is unreachable for 5 minutes
    - type: Ready
      status: "False"
      timeout: 300s                       # Node reports NotReady for 5 minutes
  # Use Metal3 remediation (power-cycle via BMC)
  remediationTemplate:
    kind: Metal3RemediationTemplate
    apiVersion: infrastructure.cluster.x-k8s.io/v1beta1
    name: worker-remediation
```

```bash
kubectl apply -f metal3remediationtemplate.yaml
kubectl apply -f machinehealthcheck.yaml
```

### 6.3 How remediation works

When a worker node becomes unhealthy:

<details data-github-only>
<summary>Diagram source for GitHub</summary>

```
1. MachineHealthCheck detects unhealthy condition (Ready=Unknown for 5 min)
         │
         ▼
2. Creates Metal3Remediation request
         │
         ▼
3. CAPM3 Remediation Controller:
   a. Powers OFF the server via BMC
   b. Applies Out-of-Service taint on the Node
      (triggers StatefulSet/PV rescheduling to healthy nodes)
   c. Powers ON the server via BMC
         │
         ▼
4. Server reboots → RKE2 agent reconnects → Node becomes Ready
         │
         ▼
5. If recovery still fails after retryLimit, the remediation reports failure.
   Inspect the Machine and Metal3Remediation status before choosing a reviewed
   reprovision or replacement workflow; do not assume automatic replacement.
```

</details>

<Metal3RemediationDiagram />

### 6.4 Monitor health checks

```bash
# Check MachineHealthCheck status
kubectl get machinehealthcheck -n baremetal-operator-system

# Check for active remediations
kubectl get metal3remediation -n baremetal-operator-system

# Check Machine health conditions
kubectl get machines -n baremetal-operator-system -o wide
```

---

## Scale the worker pool

### Scale up

Increase replicas in the MachineDeployment:

```bash
kubectl scale machinedeployment kube-dc-workers \
  -n baremetal-operator-system --replicas=4
```

CAPM3 will select `available` BareMetalHosts and provision them. Remember to:
1. Update the `ProviderNetwork` if new workers have different NIC names
2. Ensure enough BareMetalHosts are enrolled and in `available` state

### Scale down

```bash
kubectl scale machinedeployment kube-dc-workers \
  -n baremetal-operator-system --replicas=1
```

CAPM3 will:
1. Cordon and drain the selected worker
2. Power off the server through BMC
3. Clean the disk (per `automatedCleaningMode`)
4. Return the BMH to `available` state for future use

---

## Best practices

### Disk management

- **Set `rootDeviceHints`** on BareMetalHosts to ensure the OS is installed on the correct disk, especially on servers with multiple drives
- **Use `automatedCleaningMode: metadata`** to wipe partition tables between provisions without full disk erase (saves time)
- `automatedCleaningMode` accepts only `metadata` and `disabled`. For a full disk erase, use a separate procedure before you return the server to the pool
- If a server can see SAN LUNs, cleaning erases them too. Hide the HBA from the ramdisk, pin the root disk, and disable cleaning on that server. See [Protect SAN LUNs](provision-bare-metal-servers-metal3.md#protect-san-luns)

### BMC security

- Use **Redfish Virtual Media** instead of IPMI where you can. It is more secure and more reliable
- Enable **TLS** on BMC interfaces and avoid `disableCertificateVerification: true` in production
- Rotate BMC credentials regularly and store them as Kubernetes Secrets

### Image management

- **Pre-bake** RKE2 agent, kernel modules, and system packages into the OS image to reduce first-boot time
- Maintain versioned images (for example, `ubuntu-26.04-rke2-v1.35.12.qcow2`) for reproducible deployments
- Host images on a local HTTP server inside the management network. A download from the internet during provisioning is slow and unreliable

### Node reuse

- Metal3 supports **node reuse** during rolling upgrades. Instead of provisioning a fresh BMH, it reprovisions the same server with a new image
- Enable this by using the scale-in upgrade strategy on MachineDeployments
- This significantly reduces upgrade time for bare-metal clusters

### Monitoring and alerting

- Set up **Prometheus alerts** for BMH state changes (for example, `error`, `provisioning failed`)
- Monitor the `MachineHealthCheck` targets count and current healthy/unhealthy ratios
- Alert on the creation of `Metal3Remediation` objects. They indicate node failures

### ProviderNetwork consistency

- Use `defaultInterface` only after verifying the provider interface name on every eligible node; firmware and slot layout can change names even on the same hardware model.
- Use `customInterfaces` when a node's provider interface differs from the default.
- Verify each worker appears in the relevant ProviderNetwork status after joining.

---

## Troubleshooting

### BMH stuck in "registering"

```bash
kubectl get bmh worker-1 -n baremetal-operator-system -o yaml | grep -A5 errorMessage
```

Common causes:
- The BMC IP is unreachable from the management cluster. Check the network and the firewall.
- The BMC credentials are wrong. Verify the Secret.
- The BMC protocol is not supported. See [Metal3 supported hardware](https://book.metal3.io/bmo/supported_hardware).

### BMH stuck in "inspecting"

- The server failed to PXE boot. Check the BIOS boot order and the PXE NIC settings.
- The Ironic ramdisk did not start. Check the Ironic logs: `kubectl logs -n baremetal-operator-system deploy/ironic-service -c ironic`.
- The Virtual Media mount failed. Confirm that the BMC firmware supports the protocol.
- The virtual media transfer is slower than the inspection timeout, the BIOS ignored the one-time boot, or the ramdisk has no network. See [Troubleshooting](provision-bare-metal-servers-metal3.md#troubleshooting) in the bastion provisioning guide.

### Worker node not joining the cluster

```bash
# Check RKE2 agent logs on the worker (via BMC console or SSH)
sudo journalctl -u rke2-agent -f

# Common issues:
# - Wrong join token in cloud-init userData
# - master-1 unreachable on management network (check routing)
# - DNS resolution failing (check /etc/resolv.conf)
```

### Kube-OVN not working on worker

```bash
kubectl get pods -n kube-system -l app=kube-ovn-cni --field-selector spec.nodeName=worker-1
kubectl logs -n kube-system -l app=kube-ovn-cni --field-selector spec.nodeName=worker-1
```

Common cause: Worker's trunk NIC not matched in ProviderNetwork. Fix by adding a `customInterfaces` entry through the fleet. See [5.1](#51-update-providernetwork).

---

## Related documentation

- [Installation overview](installation-overview.md): Reference architecture and network prerequisites
- [Installation guide](installation-guide.md): Management cluster deployment
- [Networking architecture](architecture-networking.md): Kube-OVN, VLANs, VPCs, service exposure
- [Deploy MetalLB HA](deploy-metallb-ha.md): Floating IP for Envoy Gateway
- [Metal3 User Guide](https://book.metal3.io/): Upstream Metal3 documentation
- [CAPM3 Remediation](https://book.metal3.io/capm3/remediaton.html): Health check and remediation details
