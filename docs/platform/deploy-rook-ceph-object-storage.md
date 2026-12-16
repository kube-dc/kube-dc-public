import {RookObjectStorageFlowDiagram} from '@site/src/components/Diagram/PlatformFlowDiagrams';

# Operate Rook Ceph object storage

As a platform operator, use this guide to verify the built-in S3 service
and diagnose a bucket that stays pending. Kube-DC installs Rook Ceph as
part of the standard platform. You choose the storage layout during
installation. The installer writes it to Fleet, and
Flux reconciles it with the cluster. Installing a second Rook operator or
patching the live Gateway would give two systems control of the same resources.

For Project tasks, see [Create and use S3 buckets](/cloud/object-storage/).

## Before you begin

For a new installation, [plan the storage layout](installation-storage-layout.md)
before running the [installation guide](installation-guide.md#33-run-kube-dc-bootstrap-init).
For an existing cluster, use its Fleet checkout and a management-cluster
context with read access to Flux, Rook and the namespaces you inspect.
Check the target with `kubectl config current-context`.

<span id="step-2-prepare-storage" />
<span id="option-a-dedicated-raw-devices" />
<span id="option-b-loop-device-evaluation-only" />

### Choose a layout during installation

`kube-dc bootstrap init` requires an explicit `--object-storage-mode`.
The mode determines where Ceph stores data.

| Mode | What you supply |
|---|---|
| `rook-ceph-multi-node` | Dedicated empty disks on the selected servers. Use `--ceph-node` for one disk per server or `--ceph-devices` for a list per server. |
| `rook-ceph-pvc` | A StorageClass that can bind the requested block volumes during installation. Each Ceph storage daemon (OSD) uses a claim. |
| `rook-ceph-local` | One node and a device. A loop-backed file is suitable for evaluation only. A single host cannot tolerate loss of that host. |

The `disabled` mode is for degraded development installations. It suspends
Mimir and Loki, disables Grafana database backups and WAL archiving, and
leaves tenant buckets without the built-in store. The installer rejects
`external-ceph` and `external-s3`. Plan a data migration before changing
an existing storage layout.

## Architecture

<details data-github-only>
<summary>Diagram source for GitHub</summary>

```text
bootstrap init -> Fleet overlay -> Flux -> Rook Ceph
                                            |
                   +------------------------+-------------------+
                   |                                            |
             System claims                                Project claims
             Mimir and Loki                         Bucket, Secret, ConfigMap
```

</details>

<RookObjectStorageFlowDiagram />

<span id="step-1-install-rook-operator" />
<span id="step-3-deploy-cephcluster" />
<span id="step-4-deploy-cephobjectstore-rgw" />
<span id="step-5-create-storageclass-for-bucket-provisioning" />

### What Fleet manages

In a generated installation, `clusters/CLUSTER_NAME/object-storage/kustomization.yaml`
selects the Ceph layout, system bucket claims and, by default, S3 exposure.
Replace `CLUSTER_NAME` with your cluster directory. Review the rendered
overlay in Git before you change it.

The installer wires `infra-storage-prerequisites` after `infra-core`.
`infra-object-storage` then reconciles the Ceph resources, and `platform`
depends on it. Earlier Fleet layouts can combine the prerequisites with
`infra-core`. Check the dependencies in the cluster's own Flux manifests.

The generated storage health check waits for the `CephCluster` Ready
condition. The object gateway (RGW) can still be starting. Check the
`CephObjectStore` phase and the bucket claims separately.

## Verification

### Check Ceph health

Use the following read-only checks with the standard resource names.
For a customized overlay, use the names and namespaces in Fleet.

```bash
kubectl -n flux-system get kustomizations.kustomize.toolkit.fluxcd.io
kubectl -n rook-ceph get helmreleases.helm.toolkit.fluxcd.io rook-ceph
kubectl -n rook-ceph get cephcluster rook-ceph
kubectl -n rook-ceph get cephobjectstore my-store
kubectl -n rook-ceph get service rook-ceph-rgw-my-store
kubectl get storageclass ceph-bucket
kubectl -n monitoring get objectbucketclaims.objectbucket.io
```

| Check | Expected result | If it fails |
|---|---|---|
| Flux and Rook | The storage Kustomization and operator HelmRelease report `Ready=True`. | Inspect the first dependency that is not ready. Check its events and the revision Flux applied. |
| Ceph cluster | The cluster is ready and reports `HEALTH_OK`. | Check OSD preparation events. Compare selected devices, bound PVCs and available failure domains with the reviewed layout. |
| Object gateway | The store reaches phase `Ready` and its Service has ready endpoints. | Check RGW Pods and EndpointSlices in `rook-ceph`. A Service alone does not establish readiness. |
| Bucket provisioning | The `ceph-bucket` class exists. The Mimir and Loki claims in `monitoring` reach `Bound`. | Describe a pending claim and inspect its events. Check the class, target store and available capacity before investigating the consumer. |

<span id="step-6-expose-the-s3-endpoint-for-external-access-optional" />
<span id="61-dns" />
<span id="62-gateway-listener" />
<span id="63-tls-certificate-referencegrant-httproute-and-timeouts" />

### Test S3 access

The HTTPS endpoint serves Project workloads as well as external clients.
Check the backup and image mirror requirements before disabling it. The
installer skips the Keycloak database backup component when S3 exposure
is absent. The installer normally configures
`s3.DOMAIN`, where `DOMAIN` is the installation domain. `--s3-hostname`
overrides the name. `--no-s3-exposure` leaves the store internal and omits
the external route and listener. Skip these external checks for that layout.

1. Check that the selected hostname resolves to the installation's front door.
2. Check the S3 listener on the platform Gateway or its ListenerSet. The
   `s3-endpoint` HTTPRoute should be accepted and its references resolved.
   For cert-manager installations, check the `s3-tls` Certificate. For
   supplied certificates, follow [Platform TLS certificates](certificates.md).
3. Complete a signed request against an existing test bucket. Use a profile
   with permission to list that bucket. Replace `S3_HOSTNAME`, `PROFILE` and
   `BUCKET_NAME` with the endpoint hostname, local AWS CLI profile and full
   S3 bucket name from the Project.

```bash
kubectl -n rook-ceph describe httproute s3-endpoint
aws --profile PROFILE --endpoint-url https://S3_HOSTNAME \
  s3api list-objects-v2 --bucket BUCKET_NAME --max-keys 1 --query KeyCount
```

A response of `0` or `1` confirms the request succeeded. An anonymous request
to the S3 root can return access denied even when RGW is healthy. For a
signed request, check the endpoint, bucket name, credentials and policy
before changing the storage layer.

<span id="step-7-configure-kube-dc" />
<span id="kube-dc-integration-summary" />
<span id="go-controller-automatic" />
<span id="ui-frontend" />
<span id="76-project-role-permissions" />

## Project buckets and credentials

A Project member with permission to create an `ObjectBucketClaim` can
request a bucket through the console or Kubernetes API. Rook provisions
the bucket and writes a Secret and ConfigMap with the claim name in the
Project's backing namespace. The Secret holds the access keys. The
ConfigMap holds connection information. Kube-DC adds `BUCKET_ENDPOINT`
for eligible bound claims when a valid HTTPS endpoint is configured.

To verify a claim without displaying credentials, replace `NAMESPACE` and
`CLAIM` with the Project's backing namespace and the short claim name.

```bash
kubectl -n NAMESPACE describe objectbucketclaim CLAIM
kubectl -n NAMESPACE get secret CLAIM -o name
kubectl -n NAMESPACE get configmap CLAIM -o jsonpath='{.data.BUCKET_NAME}'
```

<span id="71-helm-values" />
<span id="74-billing-plans" />

### Verify the Organization object-storage user

The Organization controller uses the billing plan's `objectStorageConfig`
to locate the Ceph store. Keep its `namespace` and `storeName` aligned
with `objectStorage.rookNamespace` and `objectStorage.cephStoreName` in
the Kube-DC release. The defaults are `rook-ceph` and `my-store`.

For an Organization with a storage allowance, check
`kubectl -n rook-ceph get cephobjectstoreusers` and the
[billing plan](billing-plans-configuration.md). A provisioned bucket has a
separate RGW identity. The Organization user's quota alone does not cap
the combined data in every Project bucket.

<span id="ui-backend-api" />
<span id="73-backend-environment-variables" />
<span id="75-backend-service-account-rbac" />

### Object-storage administration {#72-enable-object-storage-administration}

The console uses a separate platform identity for RGW key management and
usage reporting. If these operations return HTTP 503 while bucket access
works, check `objectStorage.platformAdminUser.enabled` in the effective
Fleet release values. The chart defaults to `false`. For a fresh store,
enable the identity through Fleet if your installation needs these operations.

:::warning Existing stores
Before enabling the identity on an existing store, inventory legacy RGW
admin capabilities and rotate any credentials that could have been exposed.
Removing capabilities alone cannot invalidate copied keys. Keep the platform
identity separate from tenant users and reserve its name.
:::

### Offer per-bucket SSE-S3 {#77-offer-per-bucket-sse-s3}

With a matching CLI and Fleet Starter, a new installation with Rook and
an exposed HTTPS S3 endpoint provisions the OpenBao Transit integration
during finalization. The installer verifies an AES256 upload and read
with a disposable bucket. Each Project chooses its own bucket default.

On an existing or adopted installation, check the Fleet components first.
Follow `platform/rgw-sse-s3/README.md` in your matching Fleet Starter for
the dedicated Transit mount, renewable credential and RGW configuration.
Verify encrypted write and read access over trusted HTTPS before enabling
claim reconciliation. Preserve the keys and mount for as long as any
object version or recoverable backup depends on them.

For the existing-installation path, review the `bucket-encryption` component
under `platform/kube-dc/components`. The manager and backend use
`S3_BUCKET_ENCRYPTION_ENABLED` for reconciliation and the console control.
[Set the default on a test claim](/cloud/object-storage/#manage-the-encryption-default-from-git)
and check for the `BucketEncryptionApplied` event. Changing the default
affects future uploads. It does not re-encrypt stored versions.

## Decommission the deployment

Treat removal as a data migration. Inventory Project buckets, monitoring,
image mirrors, database archives and backups. Verify restores from an
independent copy, move consumers and retain the encryption keys they need.
The generated storage Kustomization has `prune: false`. Removing its Git
entry does not prove that the data has migrated or that the disks are free.

## References

For details about the resources that Fleet maintains, see the Rook guides
to [object storage](https://rook.io/docs/rook/latest/Storage-Configuration/Object-Storage-RGW/object-storage/)
and [bucket claims](https://rook.io/docs/rook/latest/Storage-Configuration/Object-Storage-RGW/ceph-object-bucket-claim/).
For an endpoint issue, see [Envoy Gateway](https://gateway.envoyproxy.io/)
and [cert-manager](https://cert-manager.io/).

- [Choose storage classes](storage-classes.md)
- [Verify metrics and logs](observability.md)
- [Back up and restore Managed Cluster etcd](managed-k8s-etcd-backup-restore.md)
