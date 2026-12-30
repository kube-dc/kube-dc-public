---
title: Managed SSH image storage
description: Where each managed SSH image build keeps its data, how much space it uses, and what keeps an old build.
---

# Managed SSH image storage

An installation that builds its own managed SSH images (the `vm-ssh-site-images` job, see [Set up managed SSH](managed-vm-ssh.md)) adds a new **generation** each time it rebuilds its configured families. Depending on the build image, they can include Debian 12, Debian 13, Ubuntu 22.04, Ubuntu 24.04, Ubuntu 26.04, AlmaLinux 9, AlmaLinux 10, Oracle Linux 9, Oracle Linux 10 and Fedora 45. This page explains where a generation is stored, how much space it takes, and why older generations stay. For the path from build to VM, see [How managed SSH images reach a VM](managed-ssh-image-flow.md).

## When a new generation is built

The scheduled job normally reuses a disk while its inputs stay the same and the disk remains available. The inputs are the vendor image checksum, the guest package checksum, the recipe and test versions, and the digest of the qga-bake image. A routine run with no changes can update build status without storing another disk.

In practice, a new generation comes from:

- an [Enable or Rebuild request in Admin](managed-ssh-image-flow.md#manage-images-in-admin). It targets one family even if its inputs match.
- a Kube-DC release that pins a new qga-bake image (`VM_SSH_SITE_IMAGE`). This rebuilds the configured families once.
- a new vendor image pinned in qga-bake. This rebuilds that family only.
- a disk missing from the bucket. The job checks the selected disk's URL on every run and rebuilds the family if the disk is gone.

## Where a generation is stored

The following example uses Ceph RBD and the optional registry depot.
Other CSI drivers can allocate snapshot and clone space differently.

| Location | What it holds | Space per generation | Counts against |
| --- | --- | --- | --- |
| Object storage, bucket `cdi-os-images`, key `<family>/managed-ssh/sha256/<disk sha256>/image.qcow2` | The compressed qcow2 disk and a small `manifest.json`. The CDI importer downloads it from here. | about 4.1 GiB | `SYSTEM_QUOTA_CDI_OS_IMAGES`, the cap shared with the OS image mirror |
| Registry depot, repository `managed-ssh/<family>` | The same disk as a ContainerDisk OCI image, in one gzip layer. Only when `VM_SSH_SITE_REGISTRY_ENDPOINT` is set. | about 4.1 GiB | The registry depot's bucket |
| Ceph block, namespace `vm-ssh-image-candidates`, one Block PVC per family | The unpacked disk. PVCs are 5 or 10 GiB thin-provisioned; only written blocks use space. | about 11 GiB | The prepared VM storage pool (`rbd-vm` by default) |
| Retained VolumeSnapshot of each PVC | The golden snapshot that VMs are cloned from | no extra data, shares the PVC's blocks | |
| Project mirrors | One pre-provisioned VolumeSnapshotContent per Project and family, pointing at the same Ceph snapshot | no extra data | |
| VMs created from the image | Copy-on-write clones of the snapshot | only the blocks each VM changes | The tenant's own quota |

In this example, a generation uses about 19 GiB. Only the 4.1 GiB in object storage counts against the bucket cap.

Measured sizes of one generation on a production installation (December 2026). Ubuntu 22.04 was added later; its size is from a test build:

| Family | qcow2 in the bucket and in the registry |
| --- | --- |
| Debian 12 | 0.33 GiB |
| Debian 13 | 0.42 GiB |
| AlmaLinux 10 | 0.43 GiB |
| Fedora 45 | 0.62 GiB |
| Ubuntu 22.04 | 0.76 GiB |
| Ubuntu 24.04 | 0.67 GiB |
| Ubuntu 26.04 | 0.89 GiB |
| Total | 4.12 GiB |

## The shared bucket cap

The OS image mirror and the managed SSH build share the `cdi-os-images` bucket and its cap, `SYSTEM_QUOTA_CDI_OS_IMAGES`. The mirror uses most of it. On the installation above, the mirror held 183 GiB, the managed SSH disks of three generations held 9.5 GiB, and the cap was 260 GiB. The remaining 67 GiB is room for about 16 more generations of seven families.

When the bucket is full, the upload fails, and the family keeps its previous image. VMs are not affected. To make room, raise `SYSTEM_QUOTA_CDI_OS_IMAGES` in the cluster's Fleet configuration. Changing the ObjectBucketClaim makes Rook drop the bucket's public read policy, so run the policy job right after it applies:

```sh
kubectl -n kube-dc create job --from=cronjob/cdi-os-mirror-bucket-policy cdi-os-mirror-bucket-policy-now
```

## What keeps an old generation

A generation stays while anything can still need it:

- the selection ConfigMap `vm-ssh-image-candidates/vm-ssh-managed-images`. It holds the selected record in `managed-ssh-images.json`, the record for a rollback in `previous.json`, and entries built but not yet selected in `pending.json`.
- Project image catalogs, whose mirrors point at the generation's snapshots. A superseded catalog entry is kept for 30 days (`backend.vmSSH.projectCatalog.retentionDays`), so where Project catalogs run, a generation lives at least that long.
- VMs cloned from those snapshots, and any other snapshot content that uses the same Ceph snapshot.
- a hold on the selection (`security.kube-dc.com/vm-ssh-site-hold`, set by a rollback). While it is set, nothing is collected.
- Fleet-managed goldens (objects with Flux labels).

## Collecting old generations

Two collectors remove what nothing needs, after a grace period (7 days by default):

- **The manager** removes the candidate in `vm-ssh-image-candidates` (DataVolume, PVC and VolumeSnapshot) once no record, catalog, mirror, content or hold has named it for the grace period. It records the first unused time in the annotation `security.kube-dc.com/vm-ssh-candidate-unused-since` on the DataVolume and drops it when a reference returns. While it deletes, the DataVolume carries `security.kube-dc.com/vm-ssh-candidate-collecting`; the site job and the catalog do not use a candidate in that state. The manager also removes Project mirrors whose catalog entry is gone, and the Retain snapshot contents left behind by deleted Projects or by a candidate snapshot deleted by hand.
- **The site job** removes a generation's bucket directory, `<family>/managed-ssh/sha256/<sum>/`, after a run that selected or changed nothing, when no record and no candidate DataVolume names it and every object in it is older than 7 days. A disk therefore outlives its candidate by at least one run. The OS mirror's objects and `managed-ssh/packages/` are never touched.

Ceph keeps a snapshot's blocks while any clone of it exists, so deleting a candidate does not affect running VMs. The space comes back when the last VM cloned from that generation is deleted.

Both collectors follow one mode:

| Mode | Manager | Site job |
|------|---------|----------|
| `off` | reads and writes nothing | collects nothing |
| `report` (default) | runs every check, writes the `unused-since` annotation, logs and exports metrics, deletes nothing | logs what it would delete |
| `on` | also deletes | also deletes |

The manager takes it from the chart value `backend.vmSSH.candidateCollection` (`mode`, `graceDays` from 1 to 3650). The site job takes it from `VM_SSH_SITE_COLLECT` on its CronJob. Run `report` for a pass, read the decisions in the manager log, then switch both to `on`.

Where storage is short, lower `backend.vmSSH.projectCatalog.retentionDays` first: a generation goes only after both times, one after the other. Know before you lower it:

- It applies at once. Generations replaced longer ago leave every Project's catalog at the manager's next start, in `report` mode too. That frees no storage by itself, and a higher value later does not bring them back.
- The selected and the previous release stay, so a rollback by one release needs no new build. A Project that no longer has the previous image first gets its copy of the snapshot again, which takes no extra storage.
- VMs made from a collected generation keep running. The Project key can still be enabled on them while the Project's catalog has another version of the same OS.
- A blocked image leaves the catalogs after this time too. The block stays in its own store. Lift a block only after the selected and the previous release no longer contain the image, because later the catalogs do not remember it.
- While Project catalogs are paused, nothing leaves them. Generations whose time has passed by then leave soon after the pause ends.

Metrics:

- `kube_dc_vm_ssh_candidates{state}`: candidates by state (`selected`, `referenced`, `grace`, `fleet`, `collecting`, `unknown`). In `report` mode a candidate that `on` would delete counts as `grace`.
- `kube_dc_vm_ssh_candidates_collected_total`
- `kube_dc_vm_ssh_candidate_collection_errors_total`: a failed or partial read stops the pass before any write and counts here, as does a missing selection ConfigMap while candidates exist, or a snapshot content that the CSI driver has not deleted 10 minutes after it was asked to.

A candidate that stays `referenced` names what holds it in the manager log. A Project whose catalog keeps failing for one family holds its mirrors, and so the candidates behind them, until the failure is fixed.

A Fleet golden's generation is kept in the bucket only while its DataVolume exists. If you delete a golden DataVolume after its generation was collected, Flux cannot import it again; point the golden at the current generation.

Do not delete candidates or snapshots by hand. If you must remove a candidate snapshot, the manager removes the Retain content it leaves once nothing uses the Ceph snapshot and the grace period has passed.

## Check usage

Bucket totals, from the Rook toolbox (add `--rgw-realm=<realm>` when your object store uses a named realm):

```sh
kubectl -n rook-ceph exec deploy/rook-ceph-tools -- \
  radosgw-admin bucket stats --bucket=cdi-os-images
```

Managed SSH disks in the bucket, by date:

```sh
kubectl -n rook-ceph exec deploy/rook-ceph-tools -- \
  radosgw-admin bucket list --bucket=cdi-os-images --max-entries=5000 |
  jq -r '.[] | select(.name | test("/managed-ssh/.*image.qcow2$")) |
    "\(.meta.mtime[:10]) \(.meta.size / 1073741824 * 100 | floor / 100) GiB \(.name)"' | sort
```

Candidates and their snapshots:

```sh
kubectl -n vm-ssh-image-candidates get pvc,volumesnapshot
```

The selected images and where each disk is stored:

```sh
kubectl -n vm-ssh-image-candidates get configmap vm-ssh-managed-images \
  -o jsonpath='{.data.managed-ssh-images\.json}' |
  jq -r '.images[] | "\(.family) \(.source.http.url)"'
```

Real Ceph usage of the candidate PVCs (the snapshots show 0, because they share the PVC's blocks):

```sh
for pv in $(kubectl -n vm-ssh-image-candidates get pvc -o jsonpath='{.items[*].spec.volumeName}'); do
  img=$(kubectl get pv "$pv" -o jsonpath='{.spec.csi.volumeAttributes.pool}/{.spec.csi.volumeAttributes.imageName}')
  kubectl -n rook-ceph exec deploy/rook-ceph-tools -- rbd du "$img"
done
```
