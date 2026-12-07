---
title: StatefulSet and Deployment compared
description: Deployment pods get random names and share no per-pod disk. StatefulSet pods are numbered, each gets its own volume, and a deleted pod comes back with the same name and disk.
sidebar_position: 126
wrapperClassName: tutorial-page
---

# StatefulSet and Deployment compared

This tutorial is for a Project member who chooses how to run a workload.
After you read it, you can tell when to use a Deployment and when to use a
StatefulSet.

- **Deployment**: for stateless apps. Its pods are interchangeable, get random
  names such as `reels-web-7747c56984-v7kls`, and are replaced by new ones.
- **StatefulSet**: for apps that keep data for each replica. Its pods are
  numbered, such as `reels-db-0` and `reels-db-1`. Each pod gets its own disk
  from a `volumeClaimTemplate`, such as `data-reels-db-0`. A deleted pod comes
  back with the same name and the same disk.

For a database, a managed database on Kube-DC is usually simpler than your
own StatefulSet.

## Prerequisites

You need `kubectl` for your Project. In the console, open your Project and
click **Open project console**.

## Create one of each

These manifests create a Deployment and a StatefulSet with two replicas
each. Replace `<tag>` with a tag of the image:

```yaml
apiVersion: apps/v1
kind: Deployment
metadata: {name: reels-web}
spec:
  replicas: 2
  selector: {matchLabels: {app: reels-web}}
  template:
    metadata: {labels: {app: reels-web, demo: ep126}}
    spec:
      containers: [{name: app, image: "ghcr.io/kube-dc/reels-demo-app:<tag>"}]
---
apiVersion: apps/v1
kind: StatefulSet
metadata: {name: reels-db}
spec:
  replicas: 2
  serviceName: reels-db
  selector: {matchLabels: {app: reels-db}}
  template:
    metadata: {labels: {app: reels-db, demo: ep126}}
    spec:
      containers: [{name: app, image: "ghcr.io/kube-dc/reels-demo-app:<tag>", volumeMounts: [{name: data, mountPath: /data}]}]
  volumeClaimTemplates:
  - metadata: {name: data}
    spec: {accessModes: [ReadWriteOnce], storageClassName: rbd-vm, resources: {requests: {storage: 1Gi}}}
```

## Compare names and disks

List the pods and the volumes:

```bash
kubectl get pods -l demo=ep126 -o custom-columns=NAME:.metadata.name
kubectl get pvc -o name | grep reels-db
```

![The pods reels-db-0, reels-db-1, and two reels-web pods with random suffixes, and the volumes data-reels-db-0 and data-reels-db-1](../../images/tutorials/statefulset-vs-deployment-1-names-disks.jpg)

## Delete one pod of each

Run this command:

```bash
kubectl delete pod reels-db-0 <reels-web-pod>
```

Replace `<reels-web-pod>` with the name of one `reels-web` pod. The
StatefulSet brings `reels-db-0` back under the same name. The Deployment
replaces the web pod with a pod that has a new name.

![After the delete, reels-db-0 is back under the same name, and the web pod is replaced by a pod with a new name](../../images/tutorials/statefulset-vs-deployment-2-after-delete.jpg)

## StatefulSet and Deployment comparison

The following table compares the two objects:

| Property | Deployment | StatefulSet |
|---|---|---|
| Pod names | Random, change on replace | Numbered and stable (`-0`, `-1`) |
| Disks | Shared or none | One per pod, kept across restarts |
| Start order | All at once | One by one, in order |
| Use for | Web apps, APIs, workers | Databases, queues, anything with data for each replica |

On kube-dc.cloud, PostgreSQL, MariaDB, Valkey, Kafka, and others are
available as managed services. They include backups, and they deliver
credentials as a Secret. See [Managed services](../../managed-services.md).

## Clean up

A StatefulSet keeps its volumes when it is deleted. Delete the volumes
separately:

```bash
kubectl delete deploy reels-web; kubectl delete sts reels-db
kubectl delete pvc data-reels-db-0 data-reels-db-1
```

## Related tutorials

- [What a PersistentVolumeClaim is](what-a-pvc-is.md)
- [Self-host Gitea with a managed database](../apps/self-host-gitea.md)
- [Self-host n8n in your Project](../apps/self-host-n8n.md)
