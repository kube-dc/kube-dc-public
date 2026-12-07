---
title: What a PersistentVolumeClaim is
description: A PersistentVolumeClaim is a request for storage. The platform binds a volume to it, and the data stays when the pod that wrote it is deleted.
sidebar_position: 60
wrapperClassName: tutorial-page
---

# What a PersistentVolumeClaim is

This tutorial is for a Project member who stores data in Kubernetes. After
you read it, you can create a PersistentVolumeClaim (PVC), mount it in a pod,
and see the data stay after the pod is deleted.

A PVC is a request for storage, for example one gigabyte. The platform
creates a volume and binds it to the claim. A pod mounts the claim, not the
volume. When the pod is deleted, the claim and its data stay. The next pod
that mounts the claim sees the same files. The data is deleted only when you
delete the claim.

## Prerequisites

You need `kubectl` for your Project. In the console, open your Project and
click **Open project console**.

## Create the claim

Save this manifest as `claim.yaml`:

```yaml
apiVersion: v1
kind: PersistentVolumeClaim
metadata:
  name: reels-data
spec:
  accessModes: [ReadWriteOnce]
  storageClassName: ceph-block
  resources:
    requests:
      storage: 1Gi
```

Apply the file:

```bash
kubectl apply -f claim.yaml
```

## Check that a volume is bound

Run this command:

```bash
kubectl get pvc reels-data -o \
custom-columns=NAME:.metadata.name,STATUS:.status.phase,\
SIZE:.status.capacity.storage
```

The claim is `Bound`:

```text
NAME         STATUS   SIZE
reels-data   Bound    1Gi
```

![The claim reels-data is Bound with a size of 1Gi](../../images/tutorials/what-a-pvc-is-1-claim.jpg)

## Write to the claim from a pod

This pod mounts the claim and writes one line to it each time it starts.
Save this manifest as `writer.yaml`:

```yaml
apiVersion: v1
kind: Pod
metadata:
  name: reels-writer
spec:
  terminationGracePeriodSeconds: 1
  containers:
    - name: writer
      image: nginx:alpine
      command: ["sh", "-c", "echo pod started at $(date +%T) >> /data/log; cat /data/log; exec sleep 3600"]
      volumeMounts:
        - name: data
          mountPath: /data
  volumes:
    - name: data
      persistentVolumeClaim:
        claimName: reels-data
```

Apply the file:

```bash
kubectl apply -f writer.yaml
```

The pod prints the file to its log. To read it, run this command:

```bash
kubectl logs reels-writer
```

## Replace the pod

Delete the pod, start a new one, and wait until it runs:

```bash
kubectl delete pod reels-writer
kubectl apply -f writer.yaml
kubectl wait pod/reels-writer --for=condition=Ready --timeout=150s
```

## Read the file again

Run this command:

```bash
kubectl logs reels-writer
```

The line from the first pod is still there:

```text
pod started at 15:21:39
pod started at 15:22:37
```

![The log of the second pod shows two lines, one from each pod](../../images/tutorials/what-a-pvc-is-2-two-lines.jpg)

## Plan usage

The size of the claim counts against the storage of your pool while the
claim exists, also when no pod uses it. This example uses 1 GB. The pod uses
a small share of CPU and memory while it runs.

## Troubleshooting

These are the usual problems:

- **The claim stays `Pending`**: some storage classes create the volume only
  when the first pod mounts the claim. `ceph-block` binds at once. Run
  `kubectl describe pvc <name>` and read the events.
- **The new pod waits in `ContainerCreating`**: the volume is still attached
  to the old pod. A `ReadWriteOnce` volume is attached to one node at a time.
  It moves after the old pod is gone. On kube-dc.cloud, this took about 20
  seconds.
- **You deleted the claim and the data is gone**: the volume is deleted with
  its claim. Delete pods as often as you like. Delete a claim only when you no
  longer need the data.
- **The disk is full**: a `ceph-block` claim can grow. Raise
  `spec.resources.requests.storage` and apply. A claim cannot shrink.
- **You treat a claim as a backup**: a claim is not a backup. It keeps data
  when a pod is replaced. It does not protect you from deleting the claim or
  the files.

## Clean up

Delete the pod and the claim:

```bash
kubectl delete pod reels-writer
kubectl delete pvc reels-data
```

## Related tutorials

- [ConfigMap and Secret compared](configmap-vs-secret.md)
- [StatefulSet and Deployment compared](statefulset-vs-deployment.md)
- [How quotas work](../capacity-and-cost/how-quotas-work.md)
