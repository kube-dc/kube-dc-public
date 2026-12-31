# OpenBao connections and snapshot recovery in 0.9.41

The installer and Starter offer verified internal TLS on 8210 and age
encryption for future Raft snapshots. Both are opt-in. Upgrading the
platform chart alone leaves existing listeners and backups unchanged.
Plan and approve the change separately for each installation.

## Get the release files

Use the CLI checksum and Starter OCI digest from the same **published**
release record. Operators with Helm or another GitOps system can use
the files without adopting Fleet or installing Flux controllers. On
the workstation, use the Flux CLI to extract a clean, digest-pinned
copy. Set `STARTER_DIGEST` to the complete `sha256:…` value.

```bash
work=$(mktemp -d)
mkdir "$work/starter"
flux pull artifact "oci://ghcr.io/kube-dc/fleet-starter@${STARTER_DIGEST:?}" --output "$work/starter"
cd "$work/starter"
cat .starter-version
python3 -B scripts/openbao_tls_render.py export --help
```

Check the version against the release record. Use Python 3 with PyYAML
and Kustomize or kubectl. Run exports in a writable copy. The renderer
works offline. Keep the distribution with the change record for rollback.

## New installations

For the supported installer, install `age-keygen` on a trusted workstation
with persistent home storage. Include `--set OPENBAO_TLS_MODE=only` in
the reviewed `kube-dc bootstrap init --mode=install` inputs. Use the
matching CLI and Starter with capability `openbao-tls-snapshots-v1`.
Check the generated plan, apply that same plan and follow the installation
guide for initialisation and manual unseal. A new preparation creates
new identities under `~/.local/state/kube-dc-release/openbao-snapshots/`
and `~/.config/kube-dc/offline-recovery/`. Leave both in place through
apply. Verify the listeners, unseal, bucket and recovery below, then move
the recovery identity to independent offline storage. Verify the S3
transport separately.

## Before changing an existing installation

* Record the cluster identity, current chart and image, complete Helm
  inputs, client configuration and a rollback revision. Check the original
  unseal shares, healthy Raft voters and an isolated restore of a recent
  snapshot. Record the platform CA fingerprint independently.
* This recipe targets the Kube-DC Raft layout, release and namespace
  `openbao`, chart 0.28.2, OpenBao 2.6.6, one or three replicas and an
  OnDelete StatefulSet. Finish any version upgrade first. A single replica
  means roughly a minute of secrets downtime per restart, plus unseal
  time. For a different layout, custom HCL or external seal, port the
  changes in a test environment and prove rollback before proceeding.
* Verify cert-manager and a Ready internal CA ClusterIssuer issuing
  `ca.crt`, DNS, network policies, Gateway API v1 BackendTLSPolicy support
  with Secret CA references, monitoring and the snapshot bucket. For Fleet
  the internal CA component is `./certificates/components/internal-ca`.
  Inventory direct callers, including the unseal worker, Project GitOps
  and custom jobs. Record exceptions before changing any port.
* Check certificate trust and the actual S3 endpoint independently. The
  shared snapshot uploader defaults to internal HTTP. Encryption protects
  the snapshot contents. For HTTPS set the upload container's
  `AWS_ENDPOINT_URL` to a trusted HTTPS gateway. Mount its CA and set
  `AWS_CA_BUNDLE` for private trust. Never disable verification.

## Prepare each phase

Use one of the following workflows. **Stop between phases** for the
runtime checks below. Keep the current mode if any check fails.

### Existing Fleet or Flux sites

Review the shared-tree upgrade in a clean checkout using
`scripts/SECURITY-UPGRADE.md` from the target Starter. Preserve local
changes. Check the site actually reconciles each component at its
intended revision. From the upgraded Fleet root run both commands before
each commit and check the printed selection.

```bash
python3 -B scripts/openbao_tls_render.py check-site "$SITE"
bash scripts/render_as_flux.sh "$SITE" >/dev/null
```

1. **dual** — Add `./openbao/components/tls` to `spec.components` in the
   site's platform Kustomization. Set `OPENBAO_TLS_MODE=dual` and, for a
   different issuer, `OPENBAO_TLS_ISSUER` in the site's `cluster-config.env`.
2. **clients** — Keep dual and add `./openbao/components/tls-clients`.
   Select `./openbao/components/snapshot-encryption` with the two settings
   below when ready. After the other clients pass, add
   `platform/openbao/components/tls-clients/unseal-worker` as a relative
   component of the worker's own Kustomization. Verify the worker layer
   is active. Without a worker set `OPENBAO_MANUAL_UNSEAL=true` and arrange
   manual unseal.
3. **only** — Keep the components and change `OPENBAO_TLS_MODE=only` after
   the observation period. Wait for the intended HelmRelease and Flux
   revision before restarting members.

### Existing Helm or other GitOps sites

Use Helm 3 with post-renderer arguments. In the extracted Starter root
set the real DNS suffix, the narrow host gateway source CIDR and the
unseal method. The default issuer is `kube-dc-internal-ca-issuer`.
Use `--issuer` to override it. The example uses Bash.

```bash
common=(--domain "${DOMAIN:?}" --ingress-cidr "${INGRESS_HOST_CIDR:?}" --unseal "${UNSEAL_METHOD:?manual or worker}")
python3 -B scripts/openbao_tls_render.py export dual "${common[@]}" --out "$work/dual"
```

Review `listener.yaml` and reconcile the Certificate and NetworkPolicy
through your deployment system. Wait for Certificate `openbao-tls` to
be Ready before changing the StatefulSet. Compare `tls-values.yaml` to
your existing values. Helm replaces lists. Preserve all site-specific
extra containers, ports, volumes, objects and any existing post-renderers.
The overlay assumes the existing Kube-DC configuration. Stop on any
unexplained difference, especially storage, HCL, audit or plugin settings.

```bash
phase=dual
helm template openbao "${REVIEWED_CHART:?}" -n openbao \\
  -f "${CURRENT_VALUES:?}" -f "$work/$phase/tls-values.yaml" \\
  --post-renderer ./scripts/openbao_tls_render.py --post-renderer-args=helm \\
  > "$work/$phase/review.yaml"
```

Use the reviewed local chart archive and your **complete** original
values as the base for every phase. Keep rendered files private. Use
the same arguments for the approved Helm upgrade through your usual
deployment process, including the post-renderer on every subsequent
upgrade. For other GitOps engines commit the reviewed equivalent.
The post-renderer selects the mode-specific ConfigMap. Omitting it
leaves the old listener in use. Never apply the entire review file
over an existing Helm release.

After the dual restart checks, generate the client reference with
public recipients and a trusted S3 origin.

```bash
backup=(--age-recipients "${RECIPIENTS:?}" --s3-endpoint "${S3_HTTPS_ORIGIN:?}")
python3 -B scripts/openbao_tls_render.py export clients "${common[@]}" "${backup[@]}" --out "$work/clients"
```

Install `backend-policy.yaml` first and verify the backend policy is
accepted. Apply `route.patch.json` as a JSON patch to HTTPRoute
`openbao-api` and `monitor.patch.json` to ServiceMonitor `openbao` in
namespace `openbao` through your deployment system. The route patch tests
the hostname, backend and old port, retaining the site's parent and
filters. Stop on a failed test and review the actual site definitions.
Merge `snapshot.yaml` separately, preserving bucket, auth,
schedule, CA and retention settings. The reference has pruning disabled.
Without both backup arguments the export omits the job. A site with an
existing job still needs to migrate it to verified 8210. For a worker,
apply the Kustomize component in the Fleet instructions above to the
existing Deployment and network policies separately. Set
`OPENBAO_UNSEAL_REPLICAS` to `0` or `0 1 2` as appropriate.
The export does not install a worker or generate shares.

Only after the client checks and observation period, generate the last
phase. Repeat the Helm review and deployment with `phase=only`.

```bash
python3 -B scripts/openbao_tls_render.py export only "${common[@]}" "${backup[@]}" --out "$work/only"
```

## Runtime checks for both workflows

1. **dual** — Verify the TLS Secret, SANs, CA chain and template volume
   `config` pointing to `openbao-config-tls-dual`. Restart one standby
   at a time. After each, require unsealed, Ready, CA-verified TLS on
   8210 and a caught-up healthy voter in `bao operator raft autopilot state`.
   Step down the leader, verify the new leader and restart the old leader
   last. With one member, restart and unseal it in the agreed window.
   Skip leader transfer for a single member.
2. **clients** — Verify the current route and backend policy conditions,
   gateway health at `https://bao.<domain>/v1/sys/health`, Prometheus
   HTTPS targets, a successful snapshot and a controlled unseal. Test
   tenant secret access, certificate issuance, object storage, managed
   cluster KMS and all installed credential workflows. Use the gateway
   for Project GitOps or qualify its separately distributed controller
   and chart together for direct 8210 with CA trust. Test a repository
   read. Observe external connections for several days. Investigate every
   external 8200 caller before closing it.
3. **only** — Confirm the template selects `openbao-config-tls-only`.
   Repeat the member restart sequence. Verify every Pod uses the expected
   ConfigMap, external 8200 fails, Pod loopback still works, certificates
   renew and every client still passes.

## Encrypted backups and recovery

For an existing site, create two independent identities with
`age-keygen -o` on trusted systems outside the cluster. Use
`age-keygen -y` to derive their public recipients. Keep the recovery
identity offline and both separate from SOPS and unseal shares. Either
identity decrypts the backup. Losing both makes it unrecoverable.
Use only public recipients in the export or Fleet. The pinned encryptor
requires a Linux amd64 node. For Fleet set the following entries.

```dotenv
OPENBAO_SNAPSHOT_AGE_RECIPIENTS=<first-public-recipient>,<second-public-recipient>
OPENBAO_SNAPSHOT_AGE_IMAGE=docker.io/shalb/openbao-snapshot-age:1.4.0@sha256:27b317bf2e22a91ab350c09b901e61417411e2d8ce310aa20ff7902514eec9cf
```

Verify a **new** Job uploads only `raft/openbao-<time>.snap.age` and its
`.sha256`. Earlier Jobs keep their old template. Retain prior snapshots
under the existing policy. Download both files, check the exact object
name in the sidecar and run `sha256sum -c "$OBJECT.sha256"` in the download
directory. Decrypt with `age -d -i "$IDENTITY" -o "$PRIVATE_TMP/restore.snap" "$OBJECT"`
into private memory-backed storage. Restore only to a disposable isolated
OpenBao instance of the same version. Unseal with the original shares and
compare the platform CA fingerprint. Destroy the scratch instance and
data. Test each identity separately and repeat a restore monthly.

## Managed services and rollback

Use the matching services chart, hub, runner and offerings. Configure
verified HTTPS and the appropriate CA. Exercise a managed credential
from publication through KV v2 and External Secrets projection. A
`ManagedSecret` can still have a Kubernetes source and projected Secret.
`DataPlaneLocalSecret` remains in Kubernetes. Database OpenBao credentials
and archive `OpenBaoReference` are separate options. Test each enabled
path and verify Kubernetes encryption at rest independently.

To roll back from only, restore dual and complete the same rolling restart
first. Return the worker and clients to their previous connectivity. Keep
snapshot encryption when reverting the job's listener. Remove the TLS
overlay and post-renderer together, wait for the template to select
`openbao-config`, then repeat the restart sequence. Only after every Pod
uses the original configuration may you remove the retained Certificate,
TLS ingress policy and both TLS ConfigMaps. Disabling snapshot encryption
separately makes future snapshots plain again. Retain all identities
until the last corresponding encrypted backup expires.
