import {RookObjectStorageFlowDiagram} from '@site/src/components/Diagram/PlatformFlowDiagrams';

# Deploy Rook Ceph object storage (S3) for Kube-DC

S3-compatible object storage backed by Rook Ceph RGW, integrated with Kube-DC
Organizations, Project buckets, plans, quotas, and the console.

:::tip On a Kube-DC cluster you already have this
`kube-dc bootstrap init --object-storage-mode rook-ceph-{local,multi-node,pvc}`
scaffolds Rook Ceph, the RGW object store, bucket provisioning **and** the S3
exposure layer (Gateway listener + Certificate + HTTPRoute at `s3.<domain>`;
`--s3-hostname` and `--no-s3-exposure` tune it) into your fleet repo. See the
[installation guide](installation-guide.md) "Key flags". The manual Helm /
`kubectl patch gateway` steps below are for a **standalone or lab** cluster
that is *not* Kube-DC-scaffolded; on a Fleet-managed cluster express the same
desired state in the fleet repo, so that Flux stays authoritative. A hand-applied
Gateway patch there is drift Flux will revert.
:::

## Before you begin

- Kubernetes cluster with Kube-DC installed
- Dedicated raw block devices on the intended storage nodes; loop devices are evaluation-only
- [Envoy Gateway](https://gateway.envoyproxy.io/) for external S3 endpoint (optional)
- [cert-manager](https://cert-manager.io/) with `--enable-gateway-api` for TLS (optional)
- DNS record for your S3 endpoint (for example, `s3.example.com`)

## Architecture

<details data-github-only>
<summary>Diagram source for GitHub</summary>

```
s3.example.com (HTTPS)
  → Gateway (TLS termination)
    → rook-ceph-rgw-<store-name>:80 (RGW)
      → Ceph OSD (block device on worker)
```

</details>

<RookObjectStorageFlowDiagram />

The following requests are an evaluation starting point, not production sizing:

| Component | Purpose | Example resources |
|-----------|---------|-------------------|
| Rook Operator | Manages Ceph lifecycle | 200m CPU / 256Mi |
| MON | Cluster monitor | 100m CPU / 384Mi |
| MGR | Cluster manager | 200m CPU / 512Mi |
| OSD (per disk) | Object storage daemon | 300m CPU / 1Gi |
| RGW | S3 gateway | 100m CPU / 256Mi |

---

## Step 1: Install Rook operator

```bash
kubectl create namespace rook-ceph

helm repo add rook-release https://charts.rook.io/release
helm repo update rook-release

# Use the chart version reviewed in your Fleet or release manifest.
ROOK_CHART_VERSION=<approved-version>
helm install rook-ceph rook-release/rook-ceph \
  --namespace rook-ceph \
  --version "$ROOK_CHART_VERSION" \
  --set crds.enabled=true \
  --set allowLoopDevices=true \
  --set resources.requests.cpu=200m \
  --set resources.requests.memory=256Mi \
  --set resources.limits.memory=512Mi

# Verify operator is running
kubectl wait --for=condition=Ready pod -l app=rook-ceph-operator -n rook-ceph --timeout=120s
```

If using loop devices (dev/test), enable them:

```bash
kubectl set env deployment/rook-ceph-operator -n rook-ceph ROOK_ALLOW_LOOP_DEVICES=true
```

---

## Step 2: Prepare storage

### Option A: Dedicated raw devices

Use dedicated devices such as `/dev/sdb` and reference them explicitly in the
`CephCluster`. A production design also needs multiple failure domains,
replication, capacity headroom, monitoring, and a tested restore procedure; a
single dedicated disk is not by itself a production topology.

### Option B: Loop device (evaluation only)

:::danger
A file-backed loop device is not a durable production storage design. Node
filesystem loss, loop-number reuse, or service-ordering changes can make the
OSD unavailable. Use it only in a disposable evaluation environment.
:::

For a disposable test on a node without a spare disk, create a sparse
file-backed loop device:

```yaml
# 01-loop-device-setup.yaml
apiVersion: v1
kind: Pod
metadata:
  name: setup-loop-device
  namespace: rook-ceph
spec:
  nodeName: <YOUR_WORKER_NODE>     # Replace with your worker node name
  restartPolicy: Never
  hostPID: true
  containers:
  - name: setup
    image: ubuntu:24.04
    securityContext:
      privileged: true
    command:
    - /bin/bash
    - -c
    - |
      set -ex
      LOOP_FILE=/host/var/lib/ceph-osd-block.img
      LOOP_SIZE_GB=500                # Adjust size as needed

      if losetup -a | grep -q ceph-osd-block; then
        echo "Loop device already set up:"
        losetup -a | grep ceph-osd-block
        exit 0
      fi

      if [ ! -f "$LOOP_FILE" ]; then
        echo "Creating ${LOOP_SIZE_GB}GB sparse file..."
        truncate -s ${LOOP_SIZE_GB}G "$LOOP_FILE"
      fi

      LOOP_DEV=$(losetup --find --show "$LOOP_FILE")
      echo "Loop device created: $LOOP_DEV"

      # Persist across reboots via systemd
      cat > /host/etc/systemd/system/ceph-loop-device.service << 'SVC'
      [Unit]
      Description=Setup Ceph OSD loop device
      Before=kubelet.service
      After=local-fs.target

      [Service]
      Type=oneshot
      RemainAfterExit=yes
      ExecStart=/bin/bash -c 'losetup /dev/loop0 /var/lib/ceph-osd-block.img || true'
      ExecStop=/bin/bash -c 'losetup -d /dev/loop0 || true'

      [Install]
      WantedBy=multi-user.target
      SVC

      nsenter -t 1 -m -u -i -n -p -- systemctl daemon-reload
      nsenter -t 1 -m -u -i -n -p -- systemctl enable ceph-loop-device.service
      echo "Done."
    volumeMounts:
    - name: host-root
      mountPath: /host
      mountPropagation: Bidirectional
    - name: dev
      mountPath: /dev
  volumes:
  - name: host-root
    hostPath:
      path: /
  - name: dev
    hostPath:
      path: /dev
```

```bash
kubectl apply -f 01-loop-device-setup.yaml
kubectl wait --for=jsonpath='{.status.phase}'=Succeeded pod/setup-loop-device -n rook-ceph --timeout=60s
kubectl delete pod setup-loop-device -n rook-ceph
```

---

## Step 3: Deploy CephCluster

Adjust `nodeName`, device name, and placement to match your environment.

```yaml
# 02-ceph-cluster.yaml
apiVersion: ceph.rook.io/v1
kind: CephCluster
metadata:
  name: rook-ceph
  namespace: rook-ceph
spec:
  cephVersion:
    image: quay.io/ceph/ceph:v19.2.1
    allowUnsupported: false
  dataDirHostPath: /var/lib/rook
  mon:
    count: 1                        # Use 3 for production HA
    allowMultiplePerNode: true
  mgr:
    count: 1
    modules:
      - name: rook
        enabled: true
  dashboard:
    enabled: false
  storage:
    useAllNodes: false
    useAllDevices: false
    nodes:
      - name: <YOUR_WORKER_NODE>    # Replace with your worker node name
        devices:
          - name: loop0             # Or another device, such as sdb or nvme0n1
  placement:
    mon:
      nodeAffinity:
        requiredDuringSchedulingIgnoredDuringExecution:
          nodeSelectorTerms:
            - matchExpressions:
                - key: kubernetes.io/hostname
                  operator: In
                  values:
                    - <YOUR_WORKER_NODE>
    mgr:
      nodeAffinity:
        requiredDuringSchedulingIgnoredDuringExecution:
          nodeSelectorTerms:
            - matchExpressions:
                - key: kubernetes.io/hostname
                  operator: In
                  values:
                    - <YOUR_WORKER_NODE>
  resources:
    mon:
      requests:
        cpu: 100m
        memory: 384Mi
      limits:
        memory: 1Gi
    mgr:
      requests:
        cpu: 200m
        memory: 512Mi
      limits:
        memory: 2Gi
    osd:
      requests:
        cpu: 300m
        memory: 1Gi
      limits:
        memory: 4Gi
```

```bash
kubectl apply -f 02-ceph-cluster.yaml

# Wait for MON, MGR, OSD (~2-3 min)
watch kubectl get pods -n rook-ceph | grep -E 'mon|mgr|osd'

# Verify Ceph health
kubectl -n rook-ceph exec deploy/rook-ceph-operator -- \
  ceph -c /var/lib/rook/rook-ceph/rook-ceph.config status
```

> **Note**: `HEALTH_WARN` with "OSD count < osd_pool_default_size" is expected for single-node deployments with replication size 1.

---

## Step 4: Deploy CephObjectStore (RGW)

```yaml
# 03-object-store.yaml
apiVersion: ceph.rook.io/v1
kind: CephObjectStore
metadata:
  name: my-store
  namespace: rook-ceph
spec:
  metadataPool:
    replicated:
      size: 1                       # Use 3 for production HA
  dataPool:
    replicated:
      size: 1                       # Use 3 for production HA
  preservePoolsOnDelete: true
  gateway:
    port: 80
    instances: 1                    # Use 2+ for production HA
    resources:
      requests:
        cpu: 100m
        memory: 256Mi
      limits:
        memory: 1Gi
    placement:
      nodeAffinity:
        requiredDuringSchedulingIgnoredDuringExecution:
          nodeSelectorTerms:
            - matchExpressions:
                - key: kubernetes.io/hostname
                  operator: In
                  values:
                    - <YOUR_WORKER_NODE>
```

```bash
kubectl apply -f 03-object-store.yaml

# Wait for RGW pod
kubectl wait --for=condition=Ready pod -l app=rook-ceph-rgw -n rook-ceph --timeout=120s

# Verify service
kubectl get svc -n rook-ceph | grep rgw
```

---

## Step 5: Create StorageClass for bucket provisioning

```yaml
# 04-storage-class.yaml
apiVersion: storage.k8s.io/v1
kind: StorageClass
metadata:
  name: ceph-bucket
provisioner: rook-ceph.ceph.rook.io/bucket
reclaimPolicy: Delete
parameters:
  objectStoreName: my-store
  objectStoreNamespace: rook-ceph
```

```bash
kubectl apply -f 04-storage-class.yaml
kubectl get sc ceph-bucket
```

---

## Step 6: expose the S3 endpoint for external access (optional)

Skip this step if you only need internal S3 access through the in-cluster service `rook-ceph-rgw-my-store.rook-ceph.svc:80`.

### 6.1 DNS

Create an A record pointing your S3 domain to your gateway's load balancer IP:

```
s3.example.com → <GATEWAY_LB_IP>
```

### 6.2 Gateway listener

Add an HTTPS listener for the S3 hostname to your gateway:

```bash
kubectl patch gateway eg -n envoy-gateway-system --type=json \
  -p='[{"op":"add","path":"/spec/listeners/-","value":{
    "name":"https-s3",
    "hostname":"s3.example.com",
    "port":443,
    "protocol":"HTTPS",
    "allowedRoutes":{"namespaces":{"from":"All"}},
    "tls":{"mode":"Terminate","certificateRefs":[{
      "group":"","kind":"Secret","name":"s3-server-tls","namespace":"rook-ceph"
    }]}
  }}]'
```

### 6.3 TLS Certificate, ReferenceGrant, HTTPRoute, and timeouts

```yaml
# 05-s3-endpoint.yaml
---
# TLS Certificate via cert-manager
apiVersion: cert-manager.io/v1
kind: Certificate
metadata:
  name: s3-tls
  namespace: rook-ceph
spec:
  secretName: s3-server-tls
  dnsNames:
    - s3.example.com
  issuerRef:
    kind: ClusterIssuer
    name: letsencrypt-prod-http    # Your ClusterIssuer name
---
# Allow gateway to reference secrets/services in rook-ceph namespace
apiVersion: gateway.networking.k8s.io/v1beta1
kind: ReferenceGrant
metadata:
  name: s3-tls-ref
  namespace: rook-ceph
spec:
  from:
    - group: gateway.networking.k8s.io
      kind: Gateway
      namespace: envoy-gateway-system
  to:
    - group: ""
      kind: Secret
    - group: ""
      kind: Service
---
# Route: s3.example.com → rook-ceph-rgw-my-store:80
apiVersion: gateway.networking.k8s.io/v1
kind: HTTPRoute
metadata:
  name: s3-endpoint
  namespace: rook-ceph
spec:
  hostnames:
    - s3.example.com
  parentRefs:
    - name: eg
      namespace: envoy-gateway-system
      sectionName: https-s3
  rules:
    - backendRefs:
        - name: rook-ceph-rgw-my-store
          port: 80
      matches:
        - path:
            type: PathPrefix
            value: /
---
# Disable request timeout for large uploads
apiVersion: gateway.envoyproxy.io/v1alpha1
kind: BackendTrafficPolicy
metadata:
  name: s3-timeouts
  namespace: rook-ceph
spec:
  targetRefs:
    - group: gateway.networking.k8s.io
      kind: HTTPRoute
      name: s3-endpoint
  timeout:
    http:
      requestTimeout: "0s"
      connectionIdleTimeout: 3600s
```

```bash
kubectl apply -f 05-s3-endpoint.yaml

# Wait for TLS cert
kubectl get certificate s3-tls -n rook-ceph -w

# Test
curl -s -o /dev/null -w "%{http_code}" https://s3.example.com/
# Expected: 200
```

---

## Step 7: Configure Kube-DC

### 7.1 Helm values

Two settings name the object store, and both must name the same one. The
defaults, `rook-ceph` and `my-store`, match the manifests on this page:

- **Kube-DC chart values**: the backend and the platform admin identity read
  `objectStorage.rookNamespace` and `objectStorage.cephStoreName`.
- **`billing-plans` ConfigMap**: the controller reads `objectStorageConfig`
  in the `plans.yaml` key when it creates the Organization users.

To use another store, change both. The chart values look like this:

```yaml
# values.yaml (kube-dc chart)
objectStorage:
  rookNamespace: rook-ceph   # default
  cephStoreName: my-store    # default
```

The matching entry in `plans.yaml` of the `billing-plans` ConfigMap looks like
this:

```yaml
objectStorageConfig:
  namespace: rook-ceph       # default
  storeName: my-store        # default
```

### 7.2 Enable object-storage administration

Key management and object-storage usage in the console are **admin operations**
against the Ceph RGW admin API. They run on a platform-owned RGW identity that
the chart creates, and that identity is **off by default**:

```yaml
# values.yaml (kube-dc chart)
objectStorage:
  platformAdminUser:
    enabled: true            # off by default; see the backend configuration sections
    name: kube-dc-platform-admin
```

Until it is enabled, buckets, objects and presigned URLs all work normally, but
the console's S3 key management and its storage-usage figures return HTTP 503 and
log the reason.

**On a fresh cluster, turn this on.** The store holds no identity yet that it
could be exposed to.

**On a cluster that already serves organizations, leave it off at first.** Ceph
RGW admin capabilities are not scoped to the identity that holds them, so any
identity in the store that still carries them can read this one's secret key, and
removing capabilities later does not invalidate a key that was already copied.
Kube-DC releases before v0.7.10 granted those capabilities to every organization.
Inventory the identities that still carry capabilities and rotate their keys
first. Contact support before you enable it on an existing cluster.

The name is reserved: an organization of the same name would resolve to the same
`CephObjectStoreUser` and Secret, so both the controller and the backend refuse
to serve an organization by that name.

### 7.3 Backend environment variables

The UI backend reads these environment variables. The chart renders most of
them from its values:

| Variable | Set from | Default | Description |
|----------|----------|---------|-------------|
| `ROOK_NAMESPACE` | `objectStorage.rookNamespace` | `rook-ceph` | Namespace where Rook-Ceph is deployed |
| `CEPH_STORE_NAME` | `objectStorage.cephStoreName` | `my-store` | Name of the `CephObjectStore` resource |
| `CEPH_STORAGE_CLASS` | Not rendered by the chart | `ceph-bucket` | StorageClass for `ObjectBucketClaim` provisioning |
| `S3_ENDPOINT` | `s3Endpoint` | None | External S3 endpoint URL used by the UI and presigned URLs |
| `S3_PLATFORM_ADMIN_USER` | `objectStorage.platformAdminUser.name` | `kube-dc-platform-admin` | The RGW identity that signs admin operations, and the organization name both the backend and the controller refuse (§7.2) |

Set the chart value `s3Endpoint` to your S3 URL, for example
`https://s3.example.com`. The chart renders `S3_ENDPOINT` only when the value
is set. Without it, bucket API responses report no endpoint, and the console
disables the file browser.

### 7.4 Billing plans

Object storage quotas are defined per billing plan in the `billing-plans`
ConfigMap. The chart can seed this document from Fleet values, but the live
ConfigMap is the controller input:

```yaml
plans:
  dev-pool:
    objectStorage: 20      # 20 GB, auto: 5 buckets
  pro-pool:
    objectStorage: 100     # 100 GB, auto: 20 buckets
  scale-pool:
    objectStorage: 500     # 500 GB, auto: 50 buckets
```

The Go controller automatically creates a `CephObjectStoreUser` per organization with these quotas when the Organization is reconciled.

### 7.5 Backend service account RBAC

The backend service account needs read access to rook-ceph resources. The Kube-DC Helm chart already includes these rules in `backend-sa.yaml`:

```yaml
# Object Storage: CephObjectStoreUser quota + S3 keys from rook-ceph
- apiGroups: ["ceph.rook.io"]
  resources: ["cephobjectstoreusers"]
  verbs: ["get", "list"]
- apiGroups: ["objectbucket.io"]
  resources: ["objectbucketclaims"]
  verbs: ["get", "list"]
```

### 7.6 Project role permissions

Users need `objectbucketclaims` permissions in their Project's backing namespace. The default Project Roles already include:

```yaml
# In default-project-admin-role (and developer role)
- apiGroups: [objectbucket.io]
  resources: [objectbucketclaims]
  verbs: [create, get, list, watch, delete]
```

---

### 7.7 Offer per-bucket SSE-S3

On a new installation with a matching CLI and Fleet Starter, `kube-dc
bootstrap init` configures SSE-S3 for installer-managed Rook Ceph with an
HTTPS S3 endpoint. It provisions the dedicated OpenBao Transit mount and
renewable credential, applies the RGW configuration, and verifies an
AES256 upload and read. Users choose the encryption default for each bucket.
[Kubernetes YAML example](/cloud/object-storage/#manage-the-encryption-default-from-git)

For an existing installation, configure Ceph RGW and OpenBao before enabling
claim reconciliation.

1. Use a reserved platform OpenBao namespace with a Transit mount and a
   renewable RGW token scoped to that mount. Keep the mount, token, and keys
   available while any encrypted objects or recoverable backups use them.
   [Ceph Vault integration](https://docs.ceph.com/en/squid/radosgw/vault/)
2. Configure `CephObjectStore.spec.security.s3` for Vault Transit and reference
   the Kubernetes Secret containing the token. Set
   `rgw_crypt_sse_s3_vault_namespace` in `spec.gateway.rgwConfig` to the chosen
   OpenBao namespace. Keep TLS certificate verification enabled. Verify an
   encrypted upload and read over the public HTTPS S3 endpoint.
   [Rook object store security settings](https://github.com/rook/rook/blob/v1.19.12/Documentation/CRDs/Object-Storage/ceph-object-store-crd.md#security-settings)

   Fleet Starter includes an RGW component and a token renewal job for this
   setup. Follow `platform/rgw-sse-s3/README.md` in your installation files to
   configure both.
3. Use a manager build with bucket encryption reconciliation. For a Fleet
   Starter installation that includes the `bucket-encryption` component, add
   this entry under `spec.components` in the generated `platform.yaml`
   Kustomization. The path is relative to its `spec.path` of `./platform`.

   ```yaml
   - ./kube-dc/components/bucket-encryption
   ```

   For direct Helm configuration, add `S3_BUCKET_ENCRYPTION_ENABLED=true` to
   `manager.extraEnv`. The S3 endpoint must use HTTPS and be trusted by the
   manager.
4. Apply an annotated claim and verify the `BucketEncryptionApplied` event
   and an encrypted upload.
   [Kubernetes YAML example](/cloud/object-storage/#manage-the-encryption-default-from-git)

If your console and backend builds support the bucket encryption switch,
also add `S3_BUCKET_ENCRYPTION_ENABLED=true` to `backend.extraEnv`. Confirm
that the switch appears for a bound tenant bucket.

## Kube-DC integration summary

After deployment, the following features are automatically available:

### Go controller (automatic)
- Creates `CephObjectStoreUser` per organization with quotas from billing plan
- Updates quotas on plan change, blocks uploads on suspension (`maxSize=0`)
- Deletes user on organization removal
- Organization users carry no RGW admin capabilities, and the controller removes any that an older release granted. Key management and usage reporting run on the platform admin identity (§7.2)

### UI backend API
- **Bucket Management**: Create/delete buckets through `ObjectBucketClaim`, list with usage stats
- **File Browser**: Upload, download (presigned URLs), delete, create folders
- **S3 Access Keys**: View Organization-level credentials, generate additional keys, revoke keys
- **Quota & Usage**: Real-time storage usage through RGW Admin API, quota limits from `CephObjectStoreUser`
- **Bucket Policies**: Toggle public-read / private access per bucket

### UI frontend
- **Object Storage sidebar tab** with tree view (Overview, Buckets, Access Keys)
- **Overview**: Quota usage bars, endpoint info, bucket count
- **Buckets**: Table with expandable details, access toggle, file browser
- **File Browser**: Breadcrumb navigation, drag-and-drop upload, download, folder creation
- **Access Keys**: Primary credentials, key management (generate/revoke), CLI examples
- **Billing Integration**: Object storage usage bars on Billing Overview and Project pages

---

## Verification

### Test S3 access

```python
import boto3
from botocore.config import Config

s3 = boto3.client('s3',
    endpoint_url='https://s3.example.com',
    aws_access_key_id='<ACCESS_KEY>',
    aws_secret_access_key='<SECRET_KEY>',
    region_name='us-east-1',
    config=Config(signature_version='s3v4')
)

s3.create_bucket(Bucket='test-bucket')
s3.put_object(Bucket='test-bucket', Key='hello.txt', Body=b'Hello!')
resp = s3.get_object(Bucket='test-bucket', Key='hello.txt')
print(resp['Body'].read().decode())
```

### Check Ceph health

```bash
kubectl -n rook-ceph exec deploy/rook-ceph-operator -- \
  ceph -c /var/lib/rook/rook-ceph/rook-ceph.config status
```

### Verify the Organization object-storage user

```bash
kubectl get cephobjectstoreuser -n rook-ceph
# Should show one user per organization with objectStorage in their plan
```

---

## Decommission the deployment

:::danger
Decommissioning the object store destroys Project buckets and can invalidate
Managed Cluster backups. Do not use a generic host-directory removal command.
Inventory and export required data, stop new bucket creation, obtain change
approval, and follow the Rook procedure for the exact installed version.
:::

Before removing any Ceph resource, verify that ObjectBucketClaims,
CephObjectStoreUsers, backup jobs, and applications no longer depend on it.
Confirm the Ceph cluster is healthy enough to complete deletion, then follow the
upstream cleanup sequence and validate each finalizer. Wiping a device is a
separate, host-specific action performed only after Kubernetes and Rook no
longer reference it.

---

## References

- [Rook Ceph Documentation](https://rook.io/docs/rook/latest/)
- [Rook CephObjectStore](https://rook.io/docs/rook/latest/Storage-Configuration/Object-Storage-RGW/object-storage/)
- [Rook ObjectBucketClaim](https://rook.io/docs/rook/latest/Storage-Configuration/Object-Storage-RGW/ceph-object-bucket-claim/)
- [Ceph RGW Admin API](https://docs.ceph.com/en/latest/radosgw/adminops/)
- [Rook External Cluster](https://rook.io/docs/rook/latest-release/CRDs/Cluster/external-cluster/external-cluster/) (for remote Ceph)
