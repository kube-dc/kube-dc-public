# Upgrade a Managed Cluster

## Constraints

- Upgrade one Kubernetes minor version at a time.
- Downgrades are not supported.
- Update the control-plane version and each unpinned KubeVirt pool's image
  together. Leaving an existing unpinned pool's image unchanged preserves
  its node version when the control-plane version changes.
- A pool can be up to two minor versions behind the control plane. It must
  never run a newer version. If a pool is two minors behind, upgrade
  that pool first. For example, with a v1.37 control plane, move a held
  v1.35 pool to v1.36 by setting its `workers[].version` and paired image
  together. Changing just an unpinned pool's image targets the current
  control-plane version, so use only that version's paired image for
  an image-only change.
  For a pinned pool, change its own version and image together when upgrading
  it. For other infrastructure providers follow the provider's upgrade path.
- Use the exact version/image pair offered by the live Kube-DC dashboard or
  catalog.
- Do not infer the worker image tag from the Kubernetes version.

## Procedure

1. Record the current version, pool settings and observed versions.
   If a running pool has no observed version, check the nodes before
   planning the next step.

```bash
kubectl get kdccluster {cluster} -n {backing-namespace} \
  -o jsonpath='{.spec.version}{"\n"}{.spec.workers}{"\n"}{.status.workerPools}{"\n"}'
```

2. Choose the next supported minor version and its paired worker image.

3. For two unpinned KubeVirt pools, apply one JSON Patch.

```bash
kubectl patch kdccluster {cluster} -n {backing-namespace} --type=json -p '[
  {"op":"replace","path":"/spec/version","value":"{target-version}"},
  {"op":"replace","path":"/spec/workers/0/image","value":"{paired-worker-image}"},
  {"op":"replace","path":"/spec/workers/1/image","value":"{paired-worker-image}"}
]'
```

Adjust the indexes to include only the pools being upgraded. Recheck the
pool order before applying the patch.

4. Monitor the rolling operation:

```bash
kubectl get kdccluster {cluster} -n {backing-namespace} -w
kubectl --kubeconfig=/tmp/{cluster}-kubeconfig get nodes -w
```

5. Check the control plane and each pool separately. Compare the observed
   version and node kubelet versions with the expected version and catalog
   image for that pool. A pinned or held pool can differ from the control
   plane. The catalog image can carry a different kubelet patch version
   from the declared version.

```bash
kubectl get kdccluster {cluster} -n {backing-namespace} \
  -o jsonpath='{.spec.version}{"\n"}{.status.workerPools}{"\n"}'
kubectl --kubeconfig=/tmp/{cluster}-kubeconfig get nodes \
  -o custom-columns='NAME:.metadata.name,VERSION:.status.nodeInfo.kubeletVersion,READY:.status.conditions[?(@.type=="Ready")].status'
```

Do not promise zero disruption. Availability depends on replica counts,
PodDisruptionBudgets, storage topology, and application scheduling.
