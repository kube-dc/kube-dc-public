import {EtcdEncryptionDiagram} from '@site/src/components/Diagram/PlatformTopologyDiagrams';

# Managed Cluster etcd encryption at rest

How `KdcCluster` resources enable encryption at rest for a Managed Cluster's
control-plane etcd, what cluster operators need to provide on the
platform, and how rotation + backup interplay.

This page is for **operators and SREs running a Kube-DC cluster**. For
the Project user-facing toggle (`spec.encryption.etcd.enabled: true` on a
`KdcCluster`), see [Provisioning a Cluster](/cloud/provisioning-cluster).

---

## What this protects

When `spec.encryption.etcd.enabled` is true, the Managed Cluster API server
uses its configured provider for new writes to the selected resources.
The default list contains only Secrets. Operators can also select ConfigMaps.
Other resource types, object keys and records written before encryption was
enabled require separate review. Verify stored records after any migration.

The KMS plugin uses a key in OpenBao Transit. Recovery depends on access to
the key versions that protect the data. A second layer can wrap the entire
snapshot before upload to object storage. Verify the backup job configuration
and restore a snapshot to confirm that layer independently. See
[Managed Cluster etcd backup and restore](managed-k8s-etcd-backup-restore.md).

## What this does NOT protect

- **Managed Cluster workload data on PVCs.** Application state, database tables,
  uploaded files. None of that goes through this path. Project users who need
  application-level encryption use their own mechanisms (LUKS-backed
  StorageClass, application-side encryption, Velero with restic).
- **The management cluster's own etcd.** This page covers Managed Cluster
  control-plane etcd only. Platform-side encryption is a separate
  consideration handled at the install time.
- **Kubernetes resources outside the encrypted list.** The default
  is `[secrets]`; Project users can select `[secrets, configmaps]`. Other
  resources (`leases`, `events`, `endpoints`, `pods`) remain in
  plaintext, because they have high write rates and low sensitivity, so
  encrypting them would multiply apiserver and KMS load without a
  proportional security gain.

---

## Platform prerequisites

For self-service encryption to work, the following must be true on the
management cluster:

| Prerequisite | How to check | Where it's configured |
|---|---|---|
| OpenBao is deployed and reachable | `kubectl -n openbao get sts openbao -o jsonpath='{.status.readyReplicas}'` returns `>=2` | Fleet config `OPENBAO_ENABLED=true` |
| `enable_openbao=true` in master-config | `kubectl -n kube-dc get secret master-config -o jsonpath='{.data.enable_openbao}' \| base64 -d` | Chart values `manager.openBao.enabled: true` |
| `openbao_url` in master-config | `kubectl -n kube-dc get secret master-config -o jsonpath='{.data.openbao_url}' \| base64 -d` | Chart values `manager.openBao.url: https://bao.<domain>` |
| `kube-dc-k8-manager` has `KMS_PLUGIN_IMAGE` env | `kubectl -n kube-dc get deploy kube-dc-k8-manager -o jsonpath='{.spec.template.spec.containers[0].env}' \| jq '.[] \| select(.name=="KMS_PLUGIN_IMAGE")'` | Chart values `k8Manager.kmsPluginImage` |
| `kube-dc-k8-manager` has `OPENBAO_URL` env | Same as above with `OPENBAO_URL` | Chart values `k8Manager.openBaoUrl` |
| Per-Organization OpenBao Transit engine exists | `bao secrets list -namespace=<org>` shows `transit/` | Provisioned by the KMSKey controller in the kube-dc manager on the first key request |

If any of these are missing, the kdccluster reconciler refuses to
provision the sidecar with a clear `EncryptionConfigError` condition
on the `KdcCluster` and the Managed Cluster's apiserver continues to
run **without** encryption. There is no silent fallback.

---

## Architecture

<details data-github-only>
<summary>Diagram source for GitHub</summary>

```
┌────────────────────────────────────────────────────────────────┐
│  Kamaji TenantControlPlane pod (one per KdcCluster)            │
│                                                                │
│  ┌────────────────┐  encrypt/decrypt   ┌──────────────────┐    │
│  │ kube-apiserver │ ─────UDS RPC─────► │ kms-plugin       │    │
│  │  --enc-prov-   │ ◄──KMS v2 envelope │ sidecar          │    │
│  │  config=...    │                    │ (native init c.) │    │
│  └────────┬───────┘                    └────────┬─────────┘    │
│           │                                     │              │
│           │ etcd writes/reads                   │ HTTPS        │
│           ▼                                     ▼              │
│   ┌────────────────┐                  ┌──────────────────┐     │
│   │ Kamaji         │                  │ OpenBao          │     │
│   │ DataStore etcd │                  │ Transit          │     │
│   │ (per-cluster   │                  │ /v1/transit/     │     │
│   │  StatefulSet)  │                  │   keys/<KEK>/    │     │
│   └────────────────┘                  └──────────────────┘     │
└────────────────────────────────────────────────────────────────┘
```

</details>

<EtcdEncryptionDiagram />

Two binaries the platform ships:

- **`shalb/kube-dc-kms-plugin`**: small Go gRPC server that talks
  Kubernetes KMS v2 protocol on a Unix Domain Socket. Runs as a
  native sidecar (Kubernetes 1.29+ `restartPolicy: Always` on an
  init container).
- **`shalb/kube-dc-k8-manager`**: extends the existing controller
  manager. On reconcile of an encrypted `KdcCluster` it:

  1. Auto-creates a `KMSKey` CR (`<cluster>-etcd`, purpose `etcd`,
     retain on delete).
  2. Auto-creates a per-cluster `ServiceAccount` (`<cluster>-kms-plugin`).
  3. Builds an `EncryptionConfiguration` Secret with the KMS v2
     provider pointing at the UDS.
  4. Patches the Kamaji `TenantControlPlane` spec to mount the UDS
     volume, run the chown init + kms-plugin sidecar, project the SA
     token, and pass `--encryption-provider-config=...` to the apiserver.
  5. Mirrors the underlying KMSKey's rotation state onto
     `KdcCluster.status.encryption.kekRotation`.

One Go binary in the kube-dc-manager (NOT the same as k8-manager):

- **`KdcClusterEncryptionReconciler`** in `kube-dc-manager` watches
  `KdcCluster`, reads its resolved `KMSKey`, and provisions the OpenBao
  ACL policy + Kubernetes-auth role bound to the per-cluster SA. The
  SA is forward-declared in the policy before the kdccluster reconciler
  creates it. That is intentional, and it lets OpenBao accept the binding
  immediately without races.

---

## Enable encryption on a Managed Cluster

Project users enable it through the `KdcCluster` spec. The
operator's role is to ensure the platform prerequisites are met
and then verify the reconciler did its job.

### What the Project user submits

```yaml
apiVersion: k8s.kube-dc.com/v1alpha1
kind: KdcCluster
metadata:
  name: prod
  namespace: acme-production
spec:
  version: v1.35.0
  controlPlane:
    replicas: 3
  encryption:
    etcd:
      enabled: true              # the toggle
      # Everything else defaults: resources=[secrets], keyRef auto.
```

### What the operator checks afterwards

| Check | Command | Healthy value |
|---|---|---|
| `KdcCluster` is Ready | `kubectl -n <ns> get kdccluster <name> -o jsonpath='{.status.phase}'` | `Ready` |
| Resolved key reference | `kubectl -n <ns> get kdccluster <name> -o jsonpath='{.status.encryption.resolvedKeyRef}'` | `<name>-etcd` |
| KMSKey is Ready | `kubectl -n <ns> get kmskey <name>-etcd -o jsonpath='{.status.conditions[?(@.type=="Ready")].status}'` | `True` |
| Sidecar pod has kms-plugin running | `kubectl -n <ns> get pod -l kamaji.clastix.io/name=<name>-cp -o jsonpath='{.items[0].status.initContainerStatuses[?(@.name=="kms-plugin")].ready}'` | `true` |
| sidecar logged in to OpenBao | `kubectl -n <ns> logs <pod> -c kms-plugin \| grep "OpenBao login ok"` | a recent line |
| Sidecar is listening | `kubectl -n <ns> logs <pod> -c kms-plugin \| grep "kms-plugin listening"` | a recent line |

If everything is green the cluster is encrypted. To prove it
bit-for-bit, an operator with platform-admin etcdctl access can read
a fresh row from the Kamaji DataStore. Every encrypted value carries
the `k8s:enc:kms:v2:bao:` wire prefix. Project-user exec into the etcd Pod
is blocked by the cluster's `restrict-pod-exec-in-projects`
ValidatingAdmissionPolicy, so this verification is operator-only.

---

## KEK rotation

The key encryption key, the OpenBao Transit key that wraps every DEK,
rotates on a schedule the **Project user** chooses. The platform owns nothing
here except OpenBao itself. The KMSKey controller in the kube-dc manager
drives rotation; there is no separate CronJob.

### Project user spec

```yaml
spec:
  encryption:
    etcd:
      enabled: true
      kekRotation:
        enabled: true
        interval: 90d
```

Validation bounds (rejected at reconcile time with a clear
`EncryptionConfigError` condition):

| Rule |
|---|
| `enabled: true` requires `interval` |
| Interval units must be `d`, `h`, `m`, or `s`. `w` is NOT supported, because the KMSKey interval parser does not accept weeks |
| Interval ≥ 7d (OpenBao Transit's own `min_rotation_interval` floor) |
| Interval ≤ 730d |
| Interval ≥ `spec.backup.retentionDays * 24h` when backups are enabled |

### What rotation does

1. Creates a **new** Transit key version. The kms-plugin sidecar's
   next Encrypt call uses the new version automatically.
2. New backup snapshots have `metadata.transitKeyVersion = N+1`.
3. **Old etcd rows do NOT bulk-rewrap.** They re-wrap on their next
   update. The platform has no bulk re-wrap.
4. **`min_decryption_version` is NEVER advanced by automation.** Old
   DEKs and old backups remain decryptable indefinitely. Advancing it is
   a manual and irreversible operator action. See
   [Advance `min_decryption_version`](#advance-min_decryption_version).

### Project observability

The Project user sees rotation state at `status.encryption.kekRotation`:

```yaml
status:
  encryption:
    kekRotation:
      enabled: true
      currentVersion: 3                 # latest encryption version
      lastRotatedTime: 2026-06-07T...   # when N just bumped
      nextRotationTime: 2026-09-05T...  # scheduled next bump
      minDecryptionVersion: 1           # operator-controlled; never moves on its own
```

The same data is on the underlying `KMSKey/<cluster>-etcd`.
the `KdcCluster` mirror makes the state available to Project users.

### Operator-initiated rotation outside the schedule

Three paths, in order of preference:

1. **Schedule the rotation through the `KdcCluster` resource.** Set
   `spec.encryption.etcd.kekRotation.interval` to whatever cadence is
   desired; the KMSKey controller picks it up on its next loop.
2. **Direct Transit call as a platform admin.** Use the platform-root
   token (or a dedicated platform-admin OpenBao policy):

   ```bash
   bao write -force -namespace=<org> \
     transit/keys/<projectNS>-<projectName>-<keyName>/rotate
   ```

3. **NEVER grant the kms-plugin SA `rotate` capability.** Its
   `tcp-<cluster>` policy intentionally has only `encrypt`, `decrypt`,
   `keys` (read). Granting rotate would widen the workload-side blast
   radius if a TCP pod is compromised.

---

## Advance `min_decryption_version`

The single irreversible operator action. Advancing
`min_decryption_version` to `N` makes any DEK wrapped with a version
below `N` **undecryptable for ever**. That includes etcd rows and S3
backups.

**Use only when:**

- A KEK version is suspected compromised AND
- Every backup wrapped with that version has aged out of retention. The
  platform has no tool to re-wrap existing backups.

**Never use as a routine operation.** No automation does this; the
controllers explicitly refuse. Pre-flight checklist for the manual
operator action:

1. Read the bucket name from the Project's `managed-k8s-backups` OBC, then
   inventory every S3 backup under `s3://<bucketName>/`
   and parse each `metadata.json` for its `transitKeyVersion`. Refuse
   to advance if any version is below the target.
2. Confirm every workload using this KEK has either re-wrapped or
   aged out of the affected version.
3. Confirm OpenBao audit traceability. Every advance lands in the
   audit log.
4. Issue the advance against OpenBao:

   ```bash
   bao write -namespace=<org> \
     transit/keys/<projectNS>-<projectName>-<keyName>/config \
     min_decryption_version=N
   ```

5. File the incident whatever the outcome. Even successful advances
   are unusual enough to warrant an operator note.

---

## Operational gotchas

### OpenBao outage behavior

The kms-plugin sidecar caches DEKs locally for ~5 minutes (the
apiserver's KMS v2 cache TTL). Short OpenBao outages are invisible;
long ones surface as apiserver errors on encrypted resource reads/writes.

| Outage duration | Managed Cluster API server effect | Recovery |
|---|---|---|
| < 5 min | None (cache covers it) | Auto-recovers when OpenBao returns |
| 5 min – 1 h | Reads of recently-encrypted resources start to fail with `transformation failed` | sidecar re-logins automatically when OpenBao returns; apiserver retries succeed within ~60s |
| > 1 h | Same as above; Project users may file support tickets | Same auto-recovery; no manual intervention required |

If the apiserver does NOT auto-recover after OpenBao returns, restart
the TCP pod (`kubectl -n <ns> delete pod -l kamaji.clastix.io/name=<cluster>-cp`).
That forces a fresh kms-plugin login on next pod start. If even that
does not recover, it is a P0. File a ticket with the kms-plugin logs
attached.

### Transit key accidental delete

The KMSKey CR's `deletionPolicy: retain` prevents the platform from
sweeping the Transit key on KdcCluster delete. The kube-dc-manager
also sets `deletion_allowed=false` on the Transit key itself, which
means even a platform admin needs to flip that flag before OpenBao
will let them delete.

If a Transit key is somehow deleted with encrypted backups still
present, those backups are unrecoverable. There is no recovery path
short of restoring the OpenBao deployment from snapshot.

### KMS plugin can't log in

Symptom: TCP pod CrashLoops with the kms-plugin sidecar logging
`OpenBao login (mount=... role=tcp-<cluster>): 403`.

Cause: OpenBao ACL policy or Kubernetes-auth role drifted from the
expected shape. The kube-dc-manager's `KdcClusterEncryptionReconciler`
re-asserts these on every reconcile, so deleting the role
or policy out-of-band and letting the controller put it back fixes it.

Verify through:

```bash
bao read -namespace=<org> auth/k8s-host/role/tcp-<cluster>
```

The bound SA name should be `<cluster>-kms-plugin` in the project
namespace, the audience should be `openbao`, and the policy should
include `tcp-<cluster>`.

---

## Review an encryption conflict before an upgrade

Changing `spec.encryption.etcd.enabled` to false does not decrypt stored
records. The controller checks `status.encryption.resolvedKeyRef` and
preserves the provider when a previous key may still be needed.
`disableRequested` does not perform an automatic rewrite. Keep the current
controller and provider available while investigating.

**Do not use the force-disable annotation to pass an upgrade check.**
Any nonblank value of
`security.kube-dc.com/encryption-force-disable-confirmed`, including
`false`, overrides the controller's protection. A controller restart can
then remove the provider needed to read the datastore.

### A previous operator already disabled encryption

1. Confirm the intended setting and the history of the change. Record the
   cluster UID, current resource version, key references and backup lineage
   privately. Keep the KMS key, its versions and recovery access available.
2. Check the active API server arguments, mounts and init containers, the
   TenantControlPlane and any parent KamajiControlPlane. Inspect the backup
   job separately. If a provider is still in use, stop and plan a supported
   migration with the operator.
3. Restore a recent snapshot on isolated storage with no path to the live
   members. Verify the correct guest prefix and every resource type that
   has ever been protected. Check all pages of current records for the
   `k8s:enc:` prefix. Verify full API reads separately. Record counts and
   errors only. A missing prefix, incomplete scan, unknown resource history
   or unreadable record requires investigation.
4. Only for a confirmed, completed disablement, remove the obsolete override
   first. Check the live configuration again. A platform administrator can
   then retire the stale active reference via the status subresource.
   Guard each write with the UID, fresh resource version, disabled setting
   and exact previous field values. Preserve the backup key reference,
   rotation history and keys needed by older snapshots. Stop on any drift.
5. Verify the live API reads again, rerun the upgrade preflight and test a
   fresh backup and isolated restore. A successful current read does not
   prove that historical snapshots will restore without the original key.

## Cross-references

- [Provisioning a Cluster](/cloud/provisioning-cluster): Project user-facing toggle
- [Managed Cluster etcd Backup and Restore](managed-k8s-etcd-backup-restore.md): backup envelope encryption companion
