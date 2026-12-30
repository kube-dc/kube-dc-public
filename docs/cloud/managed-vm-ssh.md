# Use managed SSH on a VM

Use managed SSH to open a named session on a Linux or
[Windows VM](#windows-vms) in the Kube-DC console, or connect with an approved
SSH credential. On Kube-DC Cloud and self-hosted installations,
availability depends on your Organization and Project. For an existing VM,
open **Access** and check for **Managed SSH enabled**.

## Add managed SSH to an existing VM

You need a Project administrator account and a running VM with a working
Project-key login. Automatic setup supports amd64 Debian 12, Ubuntu 22.04,
Ubuntu 24.04, Ubuntu 26.04, AlmaLinux 10, and Fedora 45 when your installation
has approved the package for that OS. Ubuntu 26.04 needs at least 2 GiB of configured guest RAM for the
restart. Setup preserves the original guest account and SSH key.

Kube-DC confirms the VM's identity by reading its public SSH host key through
the QEMU guest agent. On existing AlmaLinux 10 and Fedora 45 VMs, check
`getsebool virt_qemu_ga_read_nonsecurity_files` in the guest. If it is off,
run the following as root. Keep SELinux enforcing.

```sh
setsebool -P virt_qemu_ga_read_nonsecurity_files 1
```

On AlmaLinux 10, **Access** can also report that the agent blocks file
commands. For the vendor's default allow-list, run this as root in the VM.

```sh
for rpc in guest-file-open guest-file-read guest-file-close; do
  sed -E -i "/^FILTER_RPC_ARGS=\"--allow-rpcs=/ { /[=,]${rpc}[,\"]/! s/(--allow-rpcs=)/\\1${rpc},/; }" /etc/sysconfig/qemu-ga
done
systemctl restart qemu-guest-agent
```

The change persists after migration. It lets the platform read guest files
permitted by SELinux through the agent. The three file commands leave the
agent's command execution setting unchanged. If migration was waiting at
**Preparing this VM for Managed SSH…**, it retries within a minute.

1. Open the VM's **Access** tab and select **Enable Managed SSH**.
   If the page reports a blocker, resolve it before continuing. A missing
   approved package requires your platform operator to enable the matching OS.
2. Follow the progress shown in **Access**. Kube-DC verifies the guest's SSH
   host identity, installs the package, restarts the VM, and checks a named SSH
   login automatically. The restart can interrupt active connections.
3. After **Managed SSH is ready** appears, open **Connect** to use managed SSH.

You can close the browser while migration runs. Reopen **Access** to see its
progress. The backend resumes an interrupted operation after it restarts.
Your original Project-key login remains available.

## Create a managed VM with a persistent disk

You need current Project membership and permission to create VMs and
persistent volume claims. The VM wizard offers managed SSH for supported
images when your Project has an approved root snapshot.

1. Open **Virtual machines** and click **Create virtual machine**.
2. Select an operating system. When your Project has an approved managed
   image, the wizard checks **Enable managed SSH** and shows **Approved
   managed snapshot** as the image source. This disk includes the managed SSH
   agent. If you see only **Prepared snapshot image**, check the
   [image choices for your Project](creating-vm.md#choose-the-image-and-compute).
3. Keep **Also allow the Project SSH key** checked to add the Project SSH
   key for the image's login user, such as `ubuntu`. That user then has a
   terminal with the Project key when managed SSH is unavailable. Clear the
   box for managed SSH only. Otherwise, anyone with an authorized Project
   key can sign in as the shared guest user. You can request the Project key later
   from **Access** when the image and your permissions allow it.
4. Set CPU, memory, and root disk capacity. The VM uses the approved
   snapshot and storage class for its persistent root disk. Check the VM
   limits against your Project quota and allow for launcher overhead.
   Managers that set explicit limits reserve 10% above guest memory. A
   24 GiB guest then has a VM limit of about 26.4 GiB before that overhead.
   Earlier managers, including v0.9.40-rc3, can inherit a higher default.
   Keep automatic Project networking and
   start the VM on creation so the guest can enroll.
5. When the image supports first-boot data disks, use **Storage & guest**
   to create an empty disk or select an unused Project disk. The console
   creates new volumes before submitting the VM request. They count toward
   storage quota and remain in **Block storage** if creation stops. The VM
   starts with the selected disks attached. Inside Linux, check them with
   `lsblk` before formatting or mounting any new disk.
6. Submit the request. Use **Check progress** to resume the same request until
   the guest applies its SSH policy. Open the VM and confirm that **Access**
   shows **Managed SSH enabled**.

The platform enrolls the creator as the first SSH administrator. Use the
methods shown in **Connect** after enrollment. On a VM with the Project key,
**Connect** also offers **Terminal with Project key**, and you can sign in
from a workstation with the private key in the Project's
`ssh-keypair-default` Secret.

For personal SSH access, register a key for your named account. If you also
manage keys inside the image's login account, check
[how the image stores Project keys](connecting-vm.md#project-keys-and-local-keys)
before editing its files.

The root disk and its files survive a restart. Use the VM configuration
controls to edit CPU, memory, and shutdown grace when your Project role
permits the change. The readiness timing controls appear when the VM has a
readiness probe. You can expand the root disk on an expandable storage
class. After expanding, check whether your guest operating system needs to
grow its partition or filesystem to use the new capacity. Review the root
disk and data removal before deleting the VM.

## Check or defer an agent update

On installations that enable updates, Kube-DC can update the managed SSH agent inside your VM. This covers systems with DEB or RPM packages, not Alpine, Gentoo, or Windows. It runs the approved package installer as root. An older guest might first need a one-time installation through the QEMU guest agent. Your OS updates stay under your control. Leave the platform's managed SSH configuration in place.

1. To check the agent and package versions, run `/usr/lib/kube-dc/vm-ssh-guest version --json` inside the VM. Older agents might lack package details.
2. To defer a pending update, ask a Project administrator with permission to edit the VM to set the annotation `kube-dc.com/ssh-guest-updates` to `hold` on the **VirtualMachine**. An update already in progress can finish.
3. Check **Connect** for a reported hold deadline and **Events** for security notices. A hold lasts up to 30 days from the first deferral. A security update can shorten that period to 24 hours after notice. The earlier deadline applies. Replacing the package or toggling the annotation doesn't restart the clock.
4. To allow offers again, remove the annotation. After the update, check the package version and open a fresh named session.

The updater doesn't need the shared Project key. If the VM also accepts that key, removing a person's managed SSH grant leaves the shared login available. Before choosing managed SSH only, verify that another administrator can recover access.

## Snapshot the root disk

You can take a snapshot of a managed VM's root disk, for example before a
risky change. The root disk is the claim named `kdc-vm-ssh-root-<VM UID>`:

```bash
kubectl -n PROJECT_NAMESPACE get pvc -o custom-columns=NAME:.metadata.name,VM:.metadata.ownerReferences[0].name
```

```yaml
apiVersion: snapshot.storage.k8s.io/v1
kind: VolumeSnapshot
metadata:
  name: web-01-before-upgrade
  namespace: PROJECT_NAMESPACE
spec:
  volumeSnapshotClassName: SNAPSHOT_CLASS
  source:
    persistentVolumeClaimName: kdc-vm-ssh-root-VM_UID
```

`kubectl get volumesnapshotclass` lists the classes. A snapshot of a running
VM is crash-consistent; stop the VM first, or flush the application, when you
need a clean copy.

To get data back, restore the snapshot into a new disk and attach that disk
to a VM. The restore never replaces the managed VM's own root disk. Snapshot
names starting with `kdc-vm-ssh-source-` are reserved for the platform.

Anyone in the Project who may create snapshots can restore a copy of the
disk and read it, regardless of the VM's SSH grants.

## Create an ephemeral pilot VM

You need an Organization administrator account, access to the selected
Project, and permission to create VMs in it. Check that the Project has
enough CPU and memory for the guest and its launcher.

1. Select the Project and open **Virtual machines**.
2. Click **Create ephemeral VM**. Select an image from the sheet and set the
   name, CPU, and memory.
3. Click **Request VM**. Select **Check progress** until enrollment finishes.
   You can reopen the request in the same browser tab.
4. Select **Open VM access** and confirm that **Managed SSH enabled** appears.

The ephemeral boot disk loses its changes when KubeVirt replaces the VM
instance. Use the persistent creation flow for a workload that needs a
root disk across restarts. [Standard VM creation](creating-vm.md)

## Windows VMs

Managed SSH works on a Windows VM that you create from an **Approved managed
snapshot**. Follow
[Create a managed VM with a persistent disk](#create-a-managed-vm-with-a-persistent-disk)
and choose a Windows image. Some things differ from Linux:

- **The Project SSH key stays on.** Kube-DC sets Windows up through the image's
  own account, `kube-dc`, so you can't clear **Also allow the Project SSH key**.
- **Memory.** The VM needs at least 8 GiB.
- **Your account.** Its name starts with `kdc-vm-`. The first sign-in takes a few
  seconds longer because Windows creates the profile. The shell is PowerShell. A
  **VM administrator** is a member of `Administrators`, and the session has full
  administrator rights. A **VM user** has an ordinary account.
- **Remote desktop.** Named accounts have no password that you could use. Sign in
  to the desktop as `kube-dc` with the password from **Reveal guest credentials**.
  [Remote desktop and SSH on Windows](connecting-vm.md#windows-vms-rdp-and-ssh)
- **Existing VMs.** **Enable Managed SSH** is for Linux VMs. Windows VMs are not
  offered as ephemeral VMs either.

Windows locks an account after repeated wrong passwords, and a locked account can't
use its SSH key. Kube-DC lifts the lock within about ten seconds. If someone keeps
trying passwords, sign-in can still fail. Allow remote desktop (port 3389) and file
sharing (port 445) only from addresses that need them.

Don't use managed SSH on a VM that you want to make a domain controller. The
accounts of a controller belong to the whole domain, so Kube-DC stops managed
sign-in there. The account `kube-dc` keeps working. After the restart it can
take some minutes before the controller accepts its SSH key.

## Open a browser terminal

1. Sign in with your Organization account and select the VM's Project.
2. Open the running VM and select **Connect**.
3. Click **Open SSH terminal**. Run `id -un`, or `whoami` on Windows, and compare
   the result with the username shown under **Browser SSH**.

The terminal stays open while you use it and stay signed in. It closes after
30 minutes without typing, with a warning two minutes before, and after 12
hours. The console checks your access again every few minutes: a removed
grant or a changed access policy closes the terminal.

If the terminal button is unavailable, confirm the VM is running and check
whether your VM grant includes **Browser SSH**. Ask a VM access administrator
to review your effective grant if the method remains unavailable.

## Connect with a personal key

You need an approved **Public key** grant on the VM and a workstation that
can reach an address shown in **Connect**.

1. Open **Account** > **SSH keys** and select **Add public key**. Paste an
   OpenSSH public key or select its `.pub` file. Keep the private key on your
   workstation.
2. Open the VM, select **Access** > **Attach key**, and choose the registered
   key. Registration makes the key available in your Organization. Attaching
   it applies the key to the selected VM.
3. Open **Connect**. Under **From your computer**, copy the command for a
   reachable address. Use your matching local private key, adding
   `-i PATH_TO_PRIVATE_KEY` if OpenSSH needs to select it explicitly.
4. Verify the host identity against the **SSH host fingerprint** shown in
   **Connect**. Stop and ask an operator to verify the guest if the fingerprint
   differs.

A Project network address requires a route to that network. Use the browser
terminal or the available CLI certificate relay when you lack that route.

When the Project has a [VPN](vpn.md), **Connect** also shows a command with the
VM's VPN name, such as `VM.vm.ORGANIZATION-PROJECT.svc.cluster.local`. It works
while you are connected to that VPN with VPN DNS on, if your VPN access covers
the VM.

Each person uses their own account and can attach more than one registered
key. You can register a replacement, attach and test it, and then detach or
retire the old key.

## Connect with a CLI certificate

When **Connect** displays **CLI certificate**, install the CLI version offered
for your installation and confirm that `kube-dc ssh vm --help` is available.
Install OpenSSH, [sign in to the same Organization, and select the Project
context](cli-kubeconfig.md). Run the command shown in **Connect**.

```sh
kube-dc ssh vm PROJECT_NAME/VM_NAME --relay
```

Use the Project name shown in the console for `PROJECT_NAME` and the VM's name
for `VM_NAME`. If your operator supplies a private CA for the backend, add
`--backend-ca-cert PATH_TO_CA_BUNDLE`. The CLI requests a short-lived SSH
certificate and verifies the enrolled guest host key.

## Use managed SSH from an MCP client

Use an MCP session signed in as your own user in the VM's Organization.
Check that the server offers `vm_ssh`. Set `request.action` to choose an
operation. For Project operations, put the console's Project name in
top-level `project`. Read each result in `structuredContent.data`.

For an existing VM, start with the `get-access` action.

1. Call `vm_ssh` with `request.action` set to `list-images`. Pick an entry
   from `items` using its `catalogOS`, `storageClass`, and `minimumGiB`.
2. Set `request.action` to `create` and supply `name`, `image`, `cpu`,
   `memoryGi`, `diskGi`, and a new lowercase UUID v4 `operationId` inside
   `request`. Use the approved `image` alias and at least the image minimum
   for `diskGi`. For a Windows image, also pass the image's `cloudUser` as
   `projectKeyUser` and at least 8 for `memoryGi`.
3. While `phase` is `pending` or `enrolling`, wait briefly and repeat the
   identical request with the same `operationId`. Continue when `phase` is
   `managed`. Keep the returned `vmUID` when available. If the request is
   `blocked`, review its status before submitting another one.
4. Set `request.action` to `get-access` and include `name` and the `vmUID`
   when known. Use the returned `vmUID`, `username`, allowed `methods`, and a
   reachable address from `endpoints`. Verify the host key against
   `hostKeyFingerprint` and check `namedTransportReady` before connecting.

This is a `vm_ssh` creation request. Replace the image alias and generate a
new `operationId` for your VM.

```json
{
  "project": "dev",
  "request": {
    "action": "create",
    "name": "analysis-runner",
    "image": "APPROVED_IMAGE_ALIAS",
    "cpu": 2,
    "memoryGi": 4,
    "diskGi": 25,
    "operationId": "7ac43ebe-2ba1-40fa-9be2-c62c5157475d"
  }
}
```

For a personal key, use `list-keys` to find your registered key, or
`register-key` with `label` and the OpenSSH `publicKey` inside `request`.
Omit `project` for both Organization-level actions. To attach or detach the key,
use `attach-key` or `detach-key` with the Project and put `name`, `vmUID`,
and the registered key's `id` as `keyId` inside `request`. You need a **Public
key** grant to attach a key. The `get-access` result lists your own key
`attachments` on the VM.

Keep private keys on your workstation. Connect with OpenSSH to a reachable
endpoint after verifying its host fingerprint. If the VM offers CLI
certificate access, use the [CLI certificate procedure](#connect-with-a-cli-certificate)
with the same Organization identity. `vm_ssh` never returns relay tickets or
guest passwords. The separate `create_vm` tool creates a Project-key VM.

## Grant and remove access

An Organization administrator can manage SSH grants across the Organization.
If you create a persistent VM with managed SSH, you can manage its grants
while you retain Project permission to edit the VM and an effective
**VM administrator** SSH grant on it.

1. As a VM access administrator, open **Access** > **Grant access**.
2. Select an eligible person or group and choose **VM user** or
   **VM administrator**. Select the sign-in methods to permit and set an
   optional expiry in **End access**.
3. Click **Save grant**. Ask the recipient to sign in and verify that
   **Connect** shows the intended method.

To remove access, choose the action that matches your scope.

| Action | Effect |
| --- | --- |
| **Detach** a key under **Access** | Stops the key from authorizing fresh logins to this VM. |
| **Retire key** under **Account** > **SSH keys** | Stops fresh logins with that key across the Organization. |
| **Remove grant** on the VM | Removes the selected grant. Independent direct or inherited grants can still allow SSH. |
| **Block a person** on the VM | Denies the person's new managed SSH sign-ins to this VM, including through a group grant. |
| **End sessions** on the VM, when available | Requests closure of the person's open VM SSH sessions. Their grants can still authorize later sign-ins. |
| Remove the last qualifying Project membership | Revokes managed SSH in that Project. Registered keys remain available for grants in other Projects. |
| Remove Organization membership | Revokes managed SSH across the Organization and retires the member's key registrations. A returning member needs current grants and registrations. |

Check **Revocation progress** when the VM shows it. The browser and guest
session statuses can progress separately. A detached or retired key can have
an existing session. Use the separate session action when you need to close it.
