import {ImageCatalogDiagram} from '@site/src/components/Diagram/PlatformTopologyDiagrams';

# Manage OS images in Kube-DC

Use this guide to configure the OS files the mirror imports and refreshes.
For a family-by-family comparison in **Admin → OS images**, see
[Read the OS inventory](os-image-operations.md#read-the-os-inventory).
For the choices in a Project, see [Choose the image and compute](/cloud/creating-vm#choose-the-image-and-compute).

## What the mirror provides

- The mirror copies vendor files into the installation's `cdi-os-images`
  bucket. A VM created with **Catalog image (registry or HTTP)** imports a
  file or a registry image. Prepared and managed snapshots follow separate
  publication steps.
- A weekly CronJob refreshes the mirror. Each Linux family has a
  **discovery adapter** that queries the upstream (streams JSON,
  releases JSON, or autoindex HTML) for new versions; up to
  `RETENTION_KEEP` (default 4) newest versions are kept per family.
  The same number applies to accepted baked images under
  `<family>/baked/sha256/`, with at least two kept. A baked image stays for
  at least 90 days after a newer one replaced it. To keep one for longer, for example because a
  manifest names its digest, set `"retain": true` in its `manifest.json`.
- The catalog is materialised as a `cdi-os-catalog` ConfigMap
  (schema v2) and consumed by the UI backend so tenants can pick a
  specific version or take "latest".
- A second CronJob garbage-collects stuck CDI worker pods + Failed
  DataVolumes + DataVolumes stuck in import past a 30-minute
  deadline.
- Six PrometheusRule alerts watch the mirror + gc + importer
  health.

## Architecture

<details data-github-only>
<summary>Diagram source for GitHub</summary>

```
┌────────────────────────┐
│  chart values.yaml     │  osImages.catalog: [...]   (chart-author input)
│  (per-family entry +   │  cdiUploadGc.*           (gc CronJob tuning)
│   discovery: block)    │  cdiMirrorAlerts.enabled (PromRule on/off)
└───────────┬────────────┘
            │ helm
            ▼
┌────────────────────────┐        ┌────────────────────────────┐
│  images-configmap      │───────▶│  cdi-os-mirror-refresh     │  Weekly Sunday
│  (per-family inputs    │        │  CronJob                   │  04:00 Amsterdam
│   incl. discovery cfg) │        │  shalb/cdi-os-mirror:...   │
└────────────────────────┘        └────┬───────────────────────┘
                                       │ download + verify + upload
                                       ▼
                                  ┌──────────────────────────┐
                                  │  Rook RGW: cdi-os-images │
                                  │  <family>/<release>/     │
                                  │    <tag>/<file>.qcow2    │
                                  │    <tag>/manifest.json   │
                                  │    latest/<file>.qcow2   │  (alias to newest)
                                  │    _latest.json          │  (pointer)
                                  └────┬─────────────────────┘
                                       │ list + read manifests
                                       ▼
                                  ┌──────────────────────────┐
                                  │  cdi-os-catalog          │  schema v2
                                  │  ConfigMap (kube-dc ns)  │  multi-version
                                  └────┬─────────────────────┘
                                       │
                                       ▼
                                  ┌──────────────────────────┐
                                  │ kube-dc-backend          │
                                  │ /api/create-vm/{ns}/     │  with fallback to
                                  │   os-images              │  images-configmap
                                  └────┬─────────────────────┘
                                       │
                                       ▼
                                  ┌──────────────────────────┐
                                  │ Frontend Create-VM modal │
                                  │ + Version dropdown       │
                                  └──────────────────────────┘
```

</details>

<ImageCatalogDiagram />

## Bucket layout (v2)

For every catalog entry the refresh job writes:

```
<family>/<release>/
  _latest.json                  # {"tag":"<current-latest-tag>","updatedAt":"<rfc3339>"}
  latest/<file>                 # tenant-facing alias to the current latest bytes
  <tag-1>/                      # newest version
    <file>
    manifest.json
  <tag-2>/                      # older versions, up to RETENTION_KEEP total
    <file>
    manifest.json
  ...
```

- `latest/<file>` is what the chart's per-entry `mirrorPath` points
  to. Every existing VM provisioned against `/latest/` keeps
  working regardless of how many version dirs land underneath.
- `_latest.json` is the **authoritative pointer** for which tag is
  considered "latest" by the discovery adapter. The catalog builder
  reads this to flag the right Version with `isLatest=true`. Falls
  back to lex-desc tag sort when the pointer is absent.
- `manifest.json` per version dir carries the displayName, sha256,
  upstreamURL, sizeBytes, uploadedAt. This is what the UI version
  dropdown shows.

## Discovery adapters

Each chart entry under `osImages.catalog` optionally carries a
`discovery:` block. The refresh job picks an adapter by
`discovery.type`; entries without a discovery block fall back to
`StaticURLAdapter` (single-version, always flagged latest).

| Adapter type | Upstream shape | Checksum source | Used for |
|---|---|---|---|
| `ubuntu-streams` | Canonical streams JSON | SHA-256 in the streams JSON | Ubuntu 24.04 LTS |
| `debian-html` | autoindex HTML, dated build dirs | `SHA512SUMS` of the build directory | Debian 12, 13 |
| `centos-stream-html` | autoindex HTML | `.SHA256SUM` (BSD format) | CentOS Stream 9 |
| `alpine-html` | autoindex HTML | `<file>.sha512` | Alpine 3.21, 3.24 |
| `opensuse-leap-html` | autoindex HTML | `.sha256` (GNU format) | openSUSE Leap 15.6, 16.0 |
| `gentoo-html` | autoindex HTML (cloudinit autobuilds) | PGP-wrapped `.sha256` | Gentoo |
| `fedora-releases` | `fedoraproject.org/releases.json` | SHA-256 in the JSON | Fedora 45 |
| `static-url` | single URL (no discovery) | the entry's `sha256` or `checksumURL` | Ubuntu 26.04, AlmaLinux, Oracle Linux, Fedora 42, CirrOS |

Each adapter caps at `RETENTION_KEEP` newest versions (default 4) so
the per-cycle download budget stays bounded.

### Example: adapter config for Ubuntu

```yaml
- osName: "Ubuntu 24.04 LTS"
  cloudUser: ubuntu
  upstreamURL: "https://cloud-images.ubuntu.com/noble/current/noble-server-cloudimg-amd64.img"
  mirrorPath: "ubuntu/24.04/latest/noble-server-cloudimg-amd64.img"
  discovery:
    type: ubuntu-streams
    streamsURL: "https://cloud-images.ubuntu.com/releases/streams/v1/com.ubuntu.cloud:released:download.json"
    productID: "com.ubuntu.cloud:server:24.04:amd64"
    ftype: "disk1.img"
```

### Example: HTML-listing adapter (openSUSE)

```yaml
- osName: "openSUSE Leap 15.6"
  cloudUser: opensuse
  upstreamURL: "https://download.opensuse.org/distribution/leap/15.6/appliances/openSUSE-Leap-15.6-Minimal-VM.x86_64-Cloud.qcow2"
  mirrorPath: "opensuse-leap/15.6/latest/openSUSE-Leap-15.6-Minimal-VM.x86_64-Cloud.qcow2"
  discovery:
    type: opensuse-leap-html
    indexURL: "https://download.opensuse.org/distribution/leap/15.6/appliances/"
    release: "15.6"
```

### Windows prepared image

Set `preparedOnly: true` for a family that uses Ready project snapshots. The
chart publishes its boot and sizing metadata. Without a `mirrorPath` the public
mirror job skips the family, as in the default Windows entries. With one, as in
the Fedora 45, openSUSE Leap 16.0 and Alpine Linux 3.24 entries, the mirror keeps
the vendor's file as the source of the prepared copy, and the console still
offers only the prepared copy. The backend combines the prepared entry with the
mirror catalog.

```yaml
- osName: "Windows 11 Enterprise (Golden Image)"
  familyId: "windows-11-golden"
  cloudUser: kube-dc
  preparedOnly: true
```

Prepare the Windows image in the operator's golden-image namespace and select
its Ready snapshot for the `windows-11-golden` family. Verify that the project
has a Ready snapshot on compatible CSI storage before creating a VM. For the
import, snapshot, and promotion procedure, see [OS-image operations](os-image-operations.md).

## Checksums

The refresh job uploads an image only after its bytes matched a checksum. The
checksum comes from one of three places:

| Entry | What to set | Example |
|---|---|---|
| A single URL whose file never changes | `sha256`: the SHA-256 the vendor publishes for the file, 64 lowercase hex characters | Oracle Linux, Fedora 42, CirrOS |
| A single URL whose file the vendor replaces in place (`latest`, `current`) | `checksumURL`: the HTTPS URL of the vendor's checksum file (`SHA256SUMS`, `CHECKSUM`, `<file>.sha256`) | Ubuntu 26.04, AlmaLinux |
| An entry with a `discovery` block | nothing: the adapter reads the vendor's checksum for every version it finds | see the table above |

```yaml
- osName: "AlmaLinux 9"
  upstreamURL: "https://repo.almalinux.org/almalinux/9/cloud/x86_64/images/AlmaLinux-9-GenericCloud-latest.x86_64.qcow2"
  checksumURL: "https://repo.almalinux.org/almalinux/9/cloud/x86_64/images/CHECKSUM"
  mirrorPath: "almalinux/9/latest/AlmaLinux-9-GenericCloud.x86_64.qcow2"
```

Rules the job applies:

- The checksum file must name the upstream file exactly. `sha256` wins when an
  entry sets both fields.
- A checksum counts only if it arrived over HTTPS. The job drops the answer to
  an HTTPS request that was redirected to plain HTTP. It does not check PGP
  signatures on checksum files.
- The chart refuses to render a `sha256` that is not 64 lowercase hex
  characters, and a `checksumURL` that is not an `https://` URL.

An entry that has no checksum, or whose download does not match, is refused:

- The job log has a line that starts with `[<OS name>] REFUSED` and says why.
- The run still mirrors every other entry and publishes the catalog, then ends
  failed, so the `cdi-os-mirror-refresh` job alert fires.
- What is already mirrored for the refused entry stays in the bucket and in the
  catalog. The console keeps offering the last mirrored version. A new
  installation has no version of that family until the entry is fixed.

`osImages.requireChecksum` (default `true`) is the switch for this rule. Set it
to `false` only while an entry of your own has no checksum yet. The job then
imports such an image as before and logs `UNVERIFIED import of <URL>` on every
run. A download that does not match its checksum is refused either way.

```yaml
osImages:
  requireChecksum: false   # temporary: remove once every entry has a checksum
```

The refresh image and the chart can be upgraded in either order. A refresh
image that reads the catalog of an older chart keeps the old behavior and logs
one warning per run. The rule applies once both are upgraded.

An upgrade with `helm upgrade --reuse-values` keeps the values of the previous
chart: the old catalog, and no `requireChecksum`. The check then stays off, with
the same warning. To turn it on, upgrade without `--reuse-values`, or set
`osImages.requireChecksum: true` together with the catalog entries of the new
chart (their `sha256` and `checksumURL`).

The Talos Linux image factory publishes no checksum for the files it builds, so
the default entry pins the `sha256` of the file that was boot-tested. For a new
Talos version, or any vendor without a checksum, take the pin the same way:
download the file twice, from two networks, compare the digests, and boot-test
that file before you pin it.

### Checksums and VM imports

The mirror is where an image is verified: its bytes are checked before they
enter the installation's own object store, and VMs import from there. The
catalog row that VM creation reads states the SHA-256 of the mirrored file at
`OS_IMAGE_URL` as `OS_IMAGE_SHA256`, for information. A family with a
digest-pinned containerdisk is pulled by that digest.

CDI does not check that digest again on a VM import. A VM's
`dataVolumeTemplates` has no `source.http.checksum` field (KubeVirt embeds a
DataVolume schema without it), so neither the console nor the MCP `create_vm`
tool sets one, and you should not add it to a VM manifest. It follows that an
installation without a mirror (`osImages.mirrorBaseURL` empty) imports straight
from the vendor's URL, and nothing verifies those bytes. Configure the mirror
to close that gap.

## Refresh CronJob

`platform/cdi-os-mirror/refresh-cronjob.yaml` (in
`kube-dc-fleet`) runs the refresh tool weekly:

- Schedule: `0 4 * * 0` Europe/Amsterdam, which is every Sunday at 04:00 local time
  time, one hour after the etcd defrag CronJob.
- `concurrencyPolicy: Forbid`: only one run at a time.
- `activeDeadlineSeconds: 14400` (4h) bounds the worst case
  Windows golden refresh.
- Image: `docker.io/shalb/cdi-os-mirror:main-<sha>`. The Python
  source lives at `kube-dc/images/cdi-os-mirror/refresh.py`.

The refresh job iterates every entry in `images-configmap`, dispatches
to the per-family adapter, downloads new versions to a scratch
`emptyDir` (40 GiB sizeLimit to fit the Windows golden), uploads to
the versioned path, copies to the `/latest/` alias **only for the
adapter's `is_latest=True` Version**, then runs retention.

Retention runs **before** the catalog rebuild, so the catalog never
advertises a version that is about to be pruned.

### Run the refresh by hand

```bash
# Trigger a one-off run that mirrors the cronjob's template
kubectl -n kube-dc create job --from=cronjob/cdi-os-mirror-refresh refresh-manual-$(date +%s)
```

Add `--dry-run` (set `args:` on the Job) to walk through what would
be uploaded without writing to S3. Use it for adapter
debugging.

## gc CronJob

`charts/kube-dc/templates/cdi-upload-gc-cronjob.yaml` runs every 6h
and does three passes:

| Pass | Targets | Threshold | Why |
|---|---|---|---|
| 1 | `cdi-(upload\|importer\|clone)-*` pods in Pending/Unknown | `staleDays` (default 7d) | catches the "upload scheduled but never landed" class. Parent DV is deleted. |
| 2 | DataVolumes in phase `Failed` | `failedHours` (default 6h) | catches the "importer crashloops indefinitely against an unreachable URL" class. |
| 3 | DataVolumes in `ImportInProgress` / `ImportScheduled` | `importDeadlineMinutes` (default 30m) | bounds importer retries in time, because CDI has no native `failureRetryLimit`. |

`cdiUploadGc.delete=false` (audit-only) is the safe default. In that
mode the job only logs which DataVolumes it would delete. Run one cycle
in audit mode, check the list, and then set `delete: true` to delete.

### Tuning knobs (chart values)

```yaml
cdiUploadGc:
  enabled: true
  staleDays: 7
  failedHours: 6
  importDeadlineMinutes: 30
  delete: false                       # set true to actually delete
  schedule: "0 */6 * * *"
  image: "shalb/kubectl-jq:v1.35.9@sha256:725cf211eb49cb524923dbede54e3f32e1530a903a24e0ba53a3305aaf0cd77d"
```

### Resource limits

The gc pod requests 64 Mi and is limited to 384 Mi of memory. kubectl and jq
hold the whole pod list in memory, so a 128 Mi limit is too small on busy
clusters. 384 Mi covers up to about 1000 pods.

## Mirror & importer health alerts

`cdiMirrorAlerts.enabled` (default `true`) renders a `PrometheusRule`
that prom-operator picks up automatically. Sources entirely from
`kube-state-metrics`, and no custom exporter is required.

| Alert | Group | Trips when |
|---|---|---|
| `KubeDCImageMirrorRefreshFailed` | cdi-os-mirror | weekly refresh Job failed |
| `KubeDCImageMirrorStale` | cdi-os-mirror | no successful refresh in >14d |
| `KubeDCCdiGcJobFailed` | cdi-upload-gc | 6-hourly gc Job failed |
| `KubeDCCdiGcStale` | cdi-upload-gc | no successful gc run in >24h |
| `CDIImporterRetryStorm` | cdi-importer | importer pod restart rate >0.1/s over 10m |
| `CDIImporterImportInProgressStale` | cdi-importer | DV stuck importing >importDeadlineMinutes (requires textfile-collector; defined but inert until that metric source ships) |

Disable on clusters without prometheus-operator installed:

```yaml
cdiMirrorAlerts:
  enabled: false
```

## Add a family to the catalog

The minimum viable entry has `osName`, `cloudUser`, `upstreamURL`,
`mirrorPath`, and a checksum source: `checksumURL` for a file the vendor
replaces in place, `sha256` for one that never changes (see
[Checksums](#checksums)). That gives you single-version mirroring through
`StaticURLAdapter`. For multi-version, add a `discovery:` block.

```yaml
osImages:
  catalog:
    - osName: "Rocky Linux 9"
      cloudUser: rocky
      upstreamURL: "https://dl.rockylinux.org/pub/rocky/9/images/x86_64/Rocky-9-GenericCloud.latest.x86_64.qcow2"
      checksumURL: "https://dl.rockylinux.org/pub/rocky/9/images/x86_64/Rocky-9-GenericCloud.latest.x86_64.qcow2.CHECKSUM"
      mirrorPath: "rocky/9/latest/Rocky-9-GenericCloud.latest.x86_64.qcow2"
      minMemory: "2G"
      minVCPU: "1"
      minStorage: "20G"
      firmwareType: "bios"
      machineType: "q35"
      features: "acpi"
      cloudInit: |
        #cloud-config
        packages:
          - qemu-guest-agent
        runcmd:
          - systemctl enable --now qemu-guest-agent
```

An image that ships no qemu-guest-agent and cannot install one at first boot
must say `guestAgent: false`. The wizard then delivers the SSH key through
NoCloud and leaves out the agent readiness probe. Before offering a new family,
qualify its day-2 actions and add it to
[VM guest capabilities by OS image](/platform/vm-guest-capabilities).

After bumping the chart on the cluster, trigger a manual refresh to
pull the bytes:

```bash
kubectl -n kube-dc create job --from=cronjob/cdi-os-mirror-refresh first-rocky-pull
```

### Write a discovery adapter

If the upstream doesn't fit any of the seven shipped adapters
(streams JSON / releases JSON / HTML listing / static URL), the
adapter is a ~50-line Python subclass in
`kube-dc/images/cdi-os-mirror/refresh.py`. Implement
`Adapter.discover(entry: CatalogEntry) -> list[Version]`. Register
the type string in `ADAPTERS = {...}`. Add an `entry.discovery.type`
in the chart pointing at the new key.

The `_ListingAdapter` base class is a one-line subclass for any
HTML-autoindex upstream. Set `file_regex` and the suffix of the vendor's
checksum file, `sha256_sidecar_suffix` or `sha512_sidecar_suffix`. Every
`Version` an adapter returns needs `expected_sha256` or `expected_sha512`;
one without is refused (see [Checksums](#checksums)).

## Troubleshooting

### A family is missing from the UI

1. Check the chart entry made it into `images-configmap`:
   ```bash
   kubectl -n kube-dc get cm images-configmap -o jsonpath='{.data.images\.yaml}' | yq '.images[].OS_NAME'
   ```
2. Check the catalog ConfigMap (multi-version output):
   ```bash
   kubectl -n kube-dc get cm cdi-os-catalog -o jsonpath='{.data.catalog\.json}' | jq '.families[].id'
   ```
3. If the family is in `images-configmap` but missing from
   `cdi-os-catalog`, the refresh job hasn't run yet for that entry.
   Trigger a manual refresh.

### The wrong version shows as "latest"

Check `_latest.json`:

```bash
kubectl -n kube-dc port-forward svc/kube-dc-backend 8080:8080 &
curl -sS http://localhost:8080/api/create-vm/<ns>/os-images | jq '.[] | select(.OS_NAME=="<family>") | ._versions'
```

If `_latest.json` is missing or names a pruned tag, the catalog
falls back to lex-desc tag sort (and logs a warning in the refresh
job). The next refresh cycle re-writes the pointer.

To force a rewrite immediately: delete the `_latest.json` object and
trigger the cronjob. The next adapter run will recreate it.

### Refresh job OOM / wedge

`cdi-os-mirror` peak working set is download buffer + boto3 S3 client.
Worst case is the Windows golden (21 GiB + 5 GiB ISO). 40 GiB
emptyDir + 1 GiB memory limit on the refresh container handles it
comfortably.

The gc CronJob has its own resource profile (`64Mi/384Mi`). If you
see `gc-deep-diag` OOMKilled, the cluster has grown past what the
limit handles. Raise `cdiUploadGc.resources.limits.memory`.

### Alerts fired

| Alert | Check first |
|---|---|
| `KubeDCImageMirrorRefreshFailed` | `kubectl -n kube-dc logs job/cdi-os-mirror-refresh-<n>` |
| `KubeDCImageMirrorStale` | Has any cronjob fired recently? `kubectl -n kube-dc get cronjob cdi-os-mirror-refresh` |
| `KubeDCCdiGcJobFailed` | First capture pod state **before** deleting the Job: `kubectl -n kube-dc describe pod -l job-name=<failed-job>` |
| `KubeDCCdiGcStale` | CronJob suspended? schedule mis-edit? |
| `CDIImporterRetryStorm` | Find the DV, check `kubectl -n <ns> describe datavolume <name>`; broken source URL is the usual cause. |

## API reference

`GET /api/create-vm/{namespace}/os-images` returns a flat array of
catalog entries. Each entry includes the version fields `_familyId`,
`_versions`, and `_latestURL`. The host in the URLs is your object-storage
endpoint:

```json
{
  "OS_NAME": "Ubuntu 24.04 LTS",
  "CLOUD_USER": "ubuntu",
  "OS_IMAGE_URL": "https://s3.<domain>/cdi-os-images/ubuntu/24.04/latest/noble-server-cloudimg-amd64.img",
  "_familyId": "ubuntu-24.04",
  "_versions": [
    { "tag": "20260321", "displayName": "...", "imageURL": "...", "isLatest": true, "sha256": "...", "uploadedAt": "..." },
    { "tag": "20260225", "...": "..." },
    { "tag": "20260209", "...": "..." },
    { "tag": "20260131", "...": "..." }
  ],
  "_latestURL": "https://s3.<domain>/cdi-os-images/ubuntu/24.04/latest/noble-server-cloudimg-amd64.img"
}
```

`<domain>` is the installation's base domain.

`_versions`, `_familyId`, and `_latestURL` are present only when
`cdi-os-catalog` exists; the backend falls back to the flat
single-version shape when it doesn't (for example, fresh cluster before the
first refresh).

## References

- Refresh tool: `kube-dc/images/cdi-os-mirror/refresh.py`
- Refresh CronJob (fleet): `kube-dc-fleet/platform/cdi-os-mirror/refresh-cronjob.yaml`
- Chart template (gc + alerts): `charts/kube-dc/templates/cdi-upload-gc-cronjob.yaml`, `cdi-mirror-alerts-prometheusrule.yaml`
