# Set up managed SSH for persistent VMs

On a fresh installation with KubeVirt, a supported prepared-image storage profile and image acceleration with object storage, `kube-dc bootstrap init` schedules a daily image build. You can also select a reviewed image release. With the standard backend settings, the installer configures the certificate signer, the enrollment URL, a launcher audience unique to the backend hostname and a dynamic Project image catalog. The membership journal and directory reader are provisioned automatically. Use the CLI and Fleet starter from the same release.

All Organizations are in scope by default. When an approved image is active in the Project, the VM wizard selects **Enable managed SSH** for that operating system. The developer can clear it to use a regular source where available. Until an image is ready, the wizard can offer regular sources. [Tenant guide to managed SSH](/cloud/managed-vm-ssh)

## Control the default

- To skip image preparation in a new installation, use `--managed-ssh-images=off`. This flag controls the image source. It does not turn off access to existing VMs.
- To exclude one Organization from new managed VM creation, a platform operator sets the annotation `security.kube-dc.com/vm-ssh: disabled` on the Organization. Remove the annotation to resume catalog reconciliation. Existing managed VMs keep their access path.
- To start a new site with managed SSH disabled, omit image preparation and set `backend.vmSSH.enabled: false` in the HelmRelease before reconciliation. An installation with `--no-kubevirt` already leaves it out. To withdraw offers on a running site, [pause the catalog](#pause-or-roll-back) so existing users retain access.

Keep an active Organization administrator. If a change would remove the last active administrator of a protected Organization, the API can return `409 LAST_ORG_ADMIN`. Grant another active member the Organization administrator role, verify that person can sign in and administer the Organization, then retry. The Organization owner cannot be deleted through user removal.

## Check the prerequisites

| Requirement | How to check |
| --- | --- |
| A platform release that includes managed SSH and the Project image catalog | The release notes of your Kube-DC version. Pin the chart, CRD artifact, manager, backend and consoles of that release together. |
| Envoy Gateway v1.9.3 or later (v1.10.0 is the qualified version) with the Gateway API v1.6.1 CRDs, owned by your Fleet | `kubectl -n envoy-gateway-system get deploy envoy-gateway -o jsonpath='{..image}'` and the bundle-version annotation of the `listenersets.gateway.networking.k8s.io` CRD. Upgrade Envoy Gateway as its own change first. |
| HTTPS hostnames recorded as hostname claims | On an installation where nothing is exposed over HTTPS yet, the manager adopts claims by itself. Set `EXPOSURE_MIN_MANAGER=v0.9.26` in the cluster's Fleet configuration so the Fleet checks accept the manager version. An installation whose earlier manager already exposed HTTPS services completes the hostname claims migration of its release before it takes a managed SSH manager. |
| OpenBao and the Console API enabled, with one backend API replica and autoscaling disabled | In `auto` mode the chart also requires the manager webhook and a backend gateway hostname. An explicit `true` requires all these conditions. |
| Block and ReadWriteMany VM storage with a retained snapshot class | The built-in Ceph profile uses `rbd-vm` and `rbd-vm-golden`. For an external CSI backend, see step 2 of the next section. |
| KubeVirt KVM nodes and the OS image mirror (`cdi-os-mirror`, from image acceleration with object storage) | `kubectl get nodes -o custom-columns=N:.metadata.name,KVM:.status.allocatable.devices\.kubevirt\.io/kvm` shows KVM capacity, and the `cdi-os-images` bucket exists in `kube-dc`. The image build stores its disks in that bucket, about 4.1 GiB for the original seven families plus space for AlmaLinux 9, Oracle Linux 9, Oracle Linux 10 and any site-supplied families, within `SYSTEM_QUOTA_CDI_OS_IMAGES`. [Where each build is stored](managed-ssh-image-storage.md) |
| HTTPS access from the CDI importer to the disk URLs | The build serves its disks at `https://<S3_HOSTNAME>/cdi-os-images/...`; for a Fleet-selected release, the release's host. The first build or import confirms it. |
| x86-64-v3 CPUs (including AVX2) on every KVM node for AlmaLinux 10 and Oracle Linux 10 | The node labels `cpu-feature.node.kubevirt.io/avx2`, `bmi2`, `fma` and `movbe` are `true`. Without them, leave AlmaLinux 10 and Oracle Linux 10 out of the release you select. AlmaLinux 9 needs only x86-64-v2. |
| A verified HTTPS path from guests to the backend origin | The guest enrolls through `ephemeralCreateOrigin`. On a new private installation pass `--trusted-ca-bundle` with the issuing CA in PEM format. The generated release reads the enrollment CA from the installation trust ConfigMap. On a manual rollout set `backend.vmSSH.ephemeralCreateCABundle`. Install the CA in the browser and CLI trust stores too. |

## Prepare the guest images

By default a daily job builds managed SSH images locally. The builder version and site policy determine which families it offers. The builder can include pinned vendor images for Debian 12, Debian 13, Ubuntu 22.04, Ubuntu 24.04, Ubuntu 26.04, AlmaLinux 9, AlmaLinux 10, Oracle Linux 9, Oracle Linux 10, Fedora 45 and Gentoo. It installs the managed SSH agent of your Kube-DC release, and seals the disks. The baker boots two clones under KVM. Its managed-login test gives a clone a larger disk and checks that both the root partition and its mounted filesystem grow. On Oracle Linux the root is an LVM logical volume; the agent grows the partition, the physical volume and the root volume, and the test checks that no space stays unallocated. It also opens a named SSH session and writes a temporary file in the user's home directory. A failed check prevents publication of that image. Fedora and AlmaLinux guests run the agent with SELinux enforcing. The job then imports each disk as a Block/ReadWriteMany golden image with a retained snapshot and selects the set for the Project image catalog. New VMs start from copy-on-write clones of those snapshots. A generic catalog image or a successful OS boot alone does not establish support. [How the images reach a VM](managed-ssh-image-flow.md)

1. Choose the storage profile. The built-in Ceph profile uses `rbd-vm` and the `rbd-vm-golden` snapshot class. For an external CSI backend, configure all four `VM_PREPARED_*` settings, including the Flux Kustomization that supplies the classes. Verify Block/ReadWriteMany restore, `Immediate` binding, `Delete` volume reclaim, and `Retain` snapshot deletion on that driver. Qualify live migration separately if you intend to offer it. [External CSI profile and qualification](vm-storage-tiers.md#use-a-qualified-external-csi-class)
2. On a fresh install, run your normal `kube-dc bootstrap init` with `--dry-run`. With the default `--managed-ssh-images=auto`, the plan adds `vm-ssh-site-images.yaml` and `vm-ssh-managed-goldens` when the installation has KubeVirt, the storage profile and image acceleration with object storage. `--managed-ssh-images=on` fails instead of skipping them, and `--managed-ssh-images=off` leaves them out. When the registry depot is installed, the job also pushes each image there as a ContainerDisk. [Installation guide](installation-guide.md)
3. On an existing installation, add the `platform/vm-ssh-site-images` component to the cluster's Fleet configuration. Its README lists the variables: the registry depot, an internal vendor mirror for air-gapped sites, and a private CA. If the installation already selects a release through `kube-dc bootstrap managed-ssh-images`, follow the switch in that README. It takes two Fleet commits, so that Flux does not delete the selection.
4. Start the first build instead of waiting for the daily run, and follow it. Build time depends on the selected families, storage speed and available KVM capacity.

   ```sh
   kubectl -n kube-dc create job --from=cronjob/vm-ssh-site-images vm-ssh-site-images-first
   kubectl -n kube-dc logs -f job/vm-ssh-site-images-first
   ```

   A failed family keeps its previous image. Routine runs reuse unchanged, available disks. Use [Managed SSH in Admin](managed-ssh-image-flow.md#manage-images-in-admin) to check the build, enable a supported family, force a rebuild or retire a family.

5. Optional: offer Windows. The job does not build Windows disks. You bake and test the image, then name it for the job. [Offer a Windows image with managed SSH](os-image-operations.md#offer-a-windows-image-with-managed-ssh)
6. Check the candidates and the selection. Each DataVolume has succeeded, each claim uses the intended class and access mode, and each snapshot reports `readyToUse: true`. The ConfigMap's `security.kube-dc.com/vm-ssh-release` annotation names the selected build.

   ```sh
   kubectl -n vm-ssh-image-candidates get datavolumes,pvc,volumesnapshots
   kubectl -n vm-ssh-image-candidates get configmap vm-ssh-managed-images -o jsonpath='{.metadata.annotations}'
   ```

Changing the `cdi-os-images` ObjectBucketClaim, for example its size limit, makes Rook drop the bucket's public read policy. Until the hourly `cdi-os-mirror-bucket-policy` job runs, imports fail. Run it immediately with `kubectl -n kube-dc create job --from=cronjob/cdi-os-mirror-bucket-policy <name>`.

Instead of building images, an installation can select a reviewed `managed-ssh-images.json` release in Fleet. Use `kube-dc bootstrap init --managed-ssh-images-release RELEASE_JSON` on a fresh install, or `kube-dc bootstrap --repo FLEET_DIRECTORY managed-ssh-images TARGET --release RELEASE_JSON` on an existing one. That command refuses a cluster that builds its own images. For a site-specific HTTP source, provision the referenced CA ConfigMap or authentication Secret in `vm-ssh-image-candidates` before reconciling.

## Configure identity

Use these checks to verify a new installation or prepare an upgrade. Never reuse another installation's journal Secret, client or launcher audience.

1. **Membership journal.** Keycloak journals every Organization realm when
   the cluster's Fleet configuration selects the
   `platform/keycloak/components/vmssh-journal` component. `kube-dc bootstrap
   init` selects it for a new installation with VMs, and leaves it out with
   `--no-kubevirt`. Use the CLI and Fleet starter from the same Kube-DC
   release: the starter carries the qualified journal JAR for its stock
   Keycloak runtime. Verify that no realm uses Keycloak server workflows,
   which the provider configuration disables.

   A one-shot Job, `vmssh-journal-identity`, creates the Secret
   `keycloak/kube-dc-vm-ssh-journal` with a random `epoch` and `token` before
   Keycloak needs it. It never changes an existing Secret. Keycloak reads both
   values from that Secret, and briefly pauses sign-ins while it restarts with
   the provider and applies its database migration. Verify that
   `GET /realms/REALM/kube-dc-vm-ssh-journal/head` returns 200 with the token
   and 403 without it.

   Do not set the journal variables (`VMSSH_JOURNAL_*`) in the cluster's own
   Keycloak patch. A variable with both a literal value and the component's
   Secret reference is rejected, and Keycloak does not start. An installation
   that set them for an earlier release copies its epoch and token into
   `keycloak/kube-dc-vm-ssh-journal` (keys `epoch` and `token`) first, then
   removes its own variables in the same Fleet change that brings in the
   updated component. Keep the epoch for the life of the journal. Deleting the
   Secret stops Keycloak at its next restart, because the Job does not run
   again; to start a new journal, delete both the Secret and the Job. A custom
   Keycloak image, startup command or provider mount requires separate
   qualification.

2. **Directory reader.** The manager creates the master-realm client
   `kube-dc-vm-ssh-directory`, grants it read access to the users, groups and
   clients of every Organization realm, and writes the Secret
   `kube-dc/kube-dc-vm-ssh-directory`, with the journal token copied from the
   journal Secret. `backend.vmSSH.directorySecretName` names that Secret by
   default. Until it exists, the backend starts with managed SSH unavailable.
   A reader you created by hand for an earlier release keeps working while
   `directorySecretName` names its Secret. After you remove that override, you
   can delete the old client: the manager never deletes clients it did not
   create.

3. **OpenBao.** Fresh controller setup includes the VM SSH engine and certificate signing grants. On an upgrade from a release without these grants, refresh the controller policy as an administrator with the matching CLI.

   ```sh
   kube-dc bootstrap openbao setup-controller-auth TARGET --repo FLEET_DIRECTORY --refresh-policy
   ```

## Enable managed SSH

On a fresh installation with the generated settings, go directly to the catalog checks in step 2. The catalog is already in `dynamic` mode. Check the first build and confirm that a developer sees an active image in the wizard.

For an existing installation with a limited rollout, follow these steps.

1. Set these values under `backend.vmSSH` in the platform release, and keep the rest at their defaults.

   ```yaml
   backend:
     vmSSH:
       enabled: true
       certificateSigner: true
       organizations:
         - ORGANIZATION
       operatorManagedSSORealms: []
       launcherAudience: urn:kube-dc:vm-ssh-INSTALLATION
       ephemeralCreateOrigin: https://BACKEND_HOSTNAME
       persistentSnapshotControllerUsername: SNAPSHOT_CONTROLLER_USER
       projectCatalog:
         mode: "shadow"
   ```

   Use `operatorManagedSSORealms: []` when the manager reconciles every SSO
   provider. On upgrades, list any existing operator-managed realms
   explicitly before changing the Organization list.

   Replace `ORGANIZATION` with an Organization name. The default `organizations: all` includes all Organizations. A nonempty deprecated `pilotOrganizations` list takes precedence, so migrate that list to `organizations` and clear the old setting together. To stop new managed VM creation for one Organization while keeping existing access, set the annotation `security.kube-dc.com/vm-ssh: disabled` on that Organization.

   `launcherAudience` must be unique to this installation. `ephemeralCreateOrigin` also serves persistent guest enrollment. Set `persistentSnapshotControllerUsername` to the service account of your CSI snapshot controller when it differs from the chart default. `certificateSigner` needs the OpenBao grants in the previous section. Leave it `false` to offer public keys and browser sessions only. On an external CSI profile, also set `projectCatalog.storageClass` and `projectCatalog.snapshotClass` to your prepared classes; otherwise the catalogs stay `Preparing`.

2. Reconcile and wait until the Project image catalogs list the images. In `shadow` mode the manager builds a catalog and protected mirrors for each eligible Project, and nothing offers them yet. The Organization must be in scope and the manager must verify the namespace belongs to the Project.

   ```sh
   kubectl get vmsshprojectimagecatalogs -A
   kubectl -n PROJECT_NAMESPACE get vmsshprojectimagecatalog vm-ssh-images -o yaml
   ```

3. Set `projectCatalog.mode: "dynamic"`. New persistent VMs in eligible Projects then resolve from their catalog, and a newly selected release reaches them without further changes.
4. Optional: to let tenants choose a VM's address in the Project VPC, in the console and in managed SSH creation, set `ovnSteeringGuard.projectVMStaticIPv4: true`. The manager's admission webhook then checks each requested address against the Project subnet, its gateway, excluded and allocated addresses.
5. Test as an ordinary member of an in-scope Organization. Create a VM on each OS family from the wizard or the hosted MCP tool, and check that it reaches **managed** within a few minutes. Sign in with a named key and verify the host fingerprint. On Fedora and AlmaLinux, also check that `getenforce` reports `Enforcing` and that `sudo ausearch --input-logs -m AVC,USER_AVC -ts boot` finds no denial. Test a Project of another Organization to verify the scope.

### Approve a root by hand

With `projectCatalog.mode: "off"`, only the roots you list in `backend.vmSSH.persistentCreateRoots` are offered. Use this for a single qualified Project or an installation that cannot run the catalog.

1. Prepare a retained snapshot mirror in the target Project. Qualify the exact Organization, Project and namespace UIDs, StorageClass UID, source and mirror snapshot/content UIDs, CSI driver and snapshot handle hash against the sealed release. Restore a disposable VM from that mirror and prove a named login, a persistent file and the same host fingerprint after restart.
2. Add the qualified Project record to `backend.vmSSH.persistentCreateRoots` through Fleet. The record identifies the catalog OS, immutable image and minimum disk size. Test the wizard as an ordinary Project member and check **Access** after enrollment. Test a second Project to verify the scope.

## Maintain existing VMs

Use **OS images → Managed SSH → Agents on existing VMs** to check installed versions, review holds, and limit offers to approved Organizations. Start with reporting, then qualify a canary. See [Update the guest agent](managed-ssh-image-flow.md#update-the-guest-agent). Rebuilding the selected root disk alone leaves existing VMs unchanged.

## Pause or roll back

1. To stop new dynamic catalog creates, set `projectCatalog.mode: "paused"`. Dynamic image offers are withdrawn and accepted creations finish. Set `retained: true` on any static persistent roots. Let in-flight ephemeral creates release their VMs for enrollment before clearing the ephemeral image and pull-secret maps. The manager blocks unstarted or held ephemeral VMs when their image approval is removed. Keep the launcher audience, origin, directory Secret and journal: a managed VM may have no other way in, and enrolling VMs need them.
2. List pending creations and managed VMs, and agree a recovery path for each before you remove anything.
3. To leave `dynamic` mode for `off`, set `shadow` first. The manager then removes the `security.kube-dc.com/vm-ssh-root-catalog` label from each Project namespace. Set `off` only when no namespace carries the label and no creation from the catalog is still in progress. `paused` keeps the label, so do not go from `paused` straight to `off`. Do not remove the `backend.vmSSH` values in one step.
4. For a local builder, review the entire previous family list in [Managed SSH in Admin](managed-ssh-image-flow.md#manage-images-in-admin). Queue **Roll back release**, verify the selected release and Project catalogs, then use **Resume builds** when ready. On an older installation, first verify that the previous release satisfies current retirement and storage policy. The legacy command is `kubectl -n kube-dc create job --from=cronjob/vm-ssh-site-images-rollback <name>`. It places a hold on the current builder digest. For a Fleet-selected release, run `kube-dc bootstrap managed-ssh-images` with the earlier approved release. The catalogs retain entries that accepted creations still use.

## Authorize and verify a connection

A tenant needs current Organization and Project membership, permission for the requested VM operation, and an effective VM grant for the chosen SSH method. Registering a public key makes it available to the Organization. Attaching it to the VM authorizes its use under the grant. The guest uses its instance-bound enrollment and checks the offered credential through the managed service. Verify the enrolled host fingerprint on a direct connection.

A browser connection uses a short-lived ticket. An enabled CLI signer can issue a short-lived certificate for a direct or relayed connection. Check the actual Linux username with `id -un`. A block, key retirement, membership removal, and session termination have different scopes. Verify a new sign-in after a policy change and check existing session closure separately. [Connection and revocation procedures](/cloud/managed-vm-ssh)

## Create and connect through hosted MCP

Use the `vm_ssh` tool in a full, authenticated MCP session. Each call acts as the signed-in person. For a VM action, set `project` at the top level or use the Project URL's default. The Organization-wide key registration and listing actions also work without a Project. Put the action and its arguments inside `request`. The structured result has an `action` and a `data` object. [Hosted MCP endpoint](hosted-mcp.md)

For example, these `vm_ssh` arguments discover the approved roots in the `dev` Project.

```json
{"project": "dev", "request": {"action": "list-images"}}
```

1. Run `list-images` and choose an entry from `data.items`. Copy its `image` alias and check its `catalogOS`, `storageClass`, and `minimumGiB`. If the OS has no approved entry, ask the operator to qualify it.
2. Generate a UUID v4 for the operation. Send the `create` action with `name`, `image`, `cpu`, `memoryGi`, `diskGi`, and `operationId` inside `request`. Set `diskGi` to at least the returned minimum. For a Windows image, also send its `cloudUser` as `projectKeyUser`.
3. Repeat the identical call, including the UUID, to check `data.phase`. Follow a `pending` or `enrolling` receipt to completion. For `blocked`, inspect the VM and disk inventory with the operator. At `managed`, record `data.vmUID`. Switching to `create_vm` would submit a separate Project-key VM request. Use that compatibility flow only when the user expressly chooses it.
4. Send `get-access` with `name` and the returned `vmUID` to pin the VM identity. Check `data.namedTransportReady`, your named username, allowed methods, enrolled host fingerprint, endpoints, and your attachments.
5. For personal-key access, send `list-keys` to find your Organization registration. To register a local OpenSSH key, send `register-key` with `label` and the `.pub` file contents as `publicKey`. Send `attach-key` with `name`, `vmUID`, and the registration's `id` as `keyId`. Keep the private key on your workstation.
6. For direct SSH, choose a reachable endpoint from `get-access`, verify the presented host fingerprint, and use the named account and matching private key. When the CLI certificate method is available, run `kube-dc ssh vm PROJECT_NAME/VM_NAME --relay` from your authenticated CLI for a private guest. Session credentials and browser tickets stay in their respective connection flows.
7. To withdraw the key from this VM, send `detach-key` with the same `name`, `vmUID`, and `keyId`. Verify that a fresh login with that key is refused. Use the console's **End sessions** action when an existing connection also needs to close.

## Troubleshoot a missing root or failed login

| Symptom | What to check |
| --- | --- |
| The SSH sidecar is missing | Check OpenBao, Console API, the manager webhook and the backend gateway hostname. The backend needs a single API replica without autoscaling. Check the HelmRelease conditions before changing any values. |
| The CLI cannot verify the server certificate | Check that the backend hostname matches the certificate and the issuing CA is trusted on the client and in the enrollment bundle. Keep certificate verification enabled. |
| No managed option for the chosen OS | Verify the exact OS name, Organization allowlist, Project and namespace UIDs, and an active qualified root for that Project. An imported candidate alone does not appear in the wizard. |
| Import or snapshot stays pending | Inspect the Flux Kustomization conditions, CDI import events, HTTP checksum, driver, StorageProfile, and retained snapshot class. Verify that the candidate namespace can reach and authenticate to the image source. |
| A persistent creation receipt stays pending | Inspect its stage, the reserved destination PVC, and the snapshot and content bindings. Keep the receipt and its source available while investigating. |
| The VM boots but enrollment stays pending | Check the guest's configuration and bootstrap volume mounts, backend TLS trust, launcher audience, guest service state, and a generated host public key. Without a login to the guest, read the launcher Pod's `guest-console-log` container: a missing "Started kube-dc-vm-ssh.service" line means the agent never started. On the guest, use `systemctl status kube-dc-vm-ssh.service`, and on Fedora or AlmaLinux also `sudo ausearch --input-logs -m AVC -ts boot`. On Windows, use `Get-Service kube-dc-vm-ssh` and `Get-WinEvent -ProviderName kube-dc-vm-ssh -MaxEvents 20`. The service waits until the first set-up of Windows has ended. |
| No managed image appears in a Project | Check the Project's `vmsshprojectimagecatalog`: its conditions name the reason, such as `NotEligible` for a Project outside the configured Organization scope or with an unattested namespace, or `Preparing` while the mirrors are created. |
| AlmaLinux 10 does not boot | The x86_64 AlmaLinux 10 build needs x86-64-v3 CPUs, including AVX2. Check the node CPU labels. |
| Enrollment succeeded but a login is denied | Check the person's current membership, SSH method, key attachment or certificate validity, block state, directory continuity, and guest policy acknowledgement. Stop and investigate any host fingerprint mismatch. |
| A replacement image fails verification | Retire the candidate from new creation and restore the previous approved Project root. Retain source snapshots and catalog entries needed by accepted requests. Existing VM root disks have their own lifecycle. |
