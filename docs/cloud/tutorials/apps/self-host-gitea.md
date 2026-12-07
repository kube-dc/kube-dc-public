---
title: Self-host Gitea with a managed database
description: Run Gitea, a self-hosted Git server, with a managed PostgreSQL. Gitea reads its database settings from a Secret that a ServiceBinding delivers, and gets HTTPS from one Service annotation.
sidebar_position: 125
wrapperClassName: tutorial-page
---

# Self-host Gitea with a managed database

This tutorial is for a Project member who wants a Git server for a team.
After you read it, you can run Gitea with a managed PostgreSQL on an HTTPS
address.

You create a managed PostgreSQL and a ServiceBinding, which delivers the
database credentials in a Secret. Then you deploy the rootless Gitea image
with these settings:

- `fsGroup: 1000`, so that Gitea can write to its volume.
- Database settings that come from the Secret.
- `INSTALL_LOCK=true`, so that the installer stays locked.
- A ClusterIP Service with the annotation
  `service.nlb.kube-dc.com/expose-route: https`.

On kube-dc.cloud, the database was ready after about 5 minutes. Gitea rolled
out in about 25 seconds, and its health check reported `"status": "pass"` over
HTTPS.

## Before you start

You need the following:

- A Project and its **Project console**, or `kubectl` with your Project
  kubeconfig.
- Room in your pool for these resources:
  - A development PostgreSQL: 500m CPU, 1 GiB of memory, and 10 GiB of storage.
  - Gitea: 0.1–1 vCPU, 256 MiB–1 GiB of memory, and a 5 GB disk.

## Create the database

1. Save the database and its binding as `db.yaml`:

   ```yaml
   apiVersion: services.kube-dc.com/v1alpha1
   kind: ManagedService
   metadata:
     name: reels-git-db
   spec:
     classRef: {name: postgresql}
     planRef: {name: postgresql-development}
     placement: {mode: ProviderShared}
     connectivity: {classRef: {name: tenant-native}}
     compute: {cpu: 500m, memory: 1Gi}
     storage: {size: 10Gi}
     parameters: {database: gitea}
     deletionPolicy: Delete
   ---
   apiVersion: services.kube-dc.com/v1alpha1
   kind: ServiceBinding
   metadata:
     name: reels-git-db
   spec:
     serviceRef: {name: reels-git-db}
     role: owner
     consumer: {kind: ServiceAccount, name: default}
     delivery: {secretName: reels-git-db}
   ```

2. Apply the file and watch the database until it is Ready. This takes about
   5 minutes:

   ```bash
   kubectl apply -f db.yaml
   kubectl get managedservice reels-git-db -w
   ```

   ![db.yaml is applied, and the managedservice and the servicebinding reels-git-db are created](../../images/tutorials/self-host-gitea-1-database.jpg)

The Secret `reels-git-db` gets these keys: `host`, `port`, `dbname`,
`username`, `password`, `sslmode`, `uri`, and `ca.crt`.

## Deploy Gitea

1. Save Gitea as `gitea.yaml`. Replace `<organization>`, `<project>`, and
   `<domain>` in `ROOT_URL` with the names of your Organization and Project and
   the domain of your Kube-DC installation:

   ```yaml
   apiVersion: v1
   kind: PersistentVolumeClaim
   metadata: {name: reels-gitea-data}
   spec:
     accessModes: [ReadWriteOnce]
     storageClassName: rbd-vm
     resources: {requests: {storage: 5Gi}}
   ---
   apiVersion: apps/v1
   kind: Deployment
   metadata: {name: reels-gitea}
   spec:
     selector: {matchLabels: {app: reels-gitea}}
     strategy: {type: Recreate}
     template:
       metadata: {labels: {app: reels-gitea}}
       spec:
         securityContext: {fsGroup: 1000}
         containers:
         - name: gitea
           image: gitea/gitea:1.27.3-rootless
           env:
             - {name: DB_HOST, valueFrom: {secretKeyRef: {name: reels-git-db, key: host}}}
             - {name: GITEA__database__USER, valueFrom: {secretKeyRef: {name: reels-git-db, key: username}}}
             - {name: GITEA__database__PASSWD, valueFrom: {secretKeyRef: {name: reels-git-db, key: password}}}
             - {name: GITEA__database__NAME, valueFrom: {secretKeyRef: {name: reels-git-db, key: dbname}}}
             - {name: GITEA__database__DB_TYPE, value: postgres}
             - {name: GITEA__database__HOST, value: "$(DB_HOST):5432"}
             - {name: GITEA__database__SSL_MODE, value: require}
             - {name: GITEA__security__INSTALL_LOCK, value: "true"}
             - {name: GITEA__server__ROOT_URL, value: "https://reels-gitea-<organization>-<project>.<domain>/"}
           ports: [{containerPort: 3000}]
           resources: {requests: {cpu: 100m, memory: 256Mi}, limits: {cpu: "1", memory: 1Gi}}
           volumeMounts: [{name: data, mountPath: /var/lib/gitea}]
         volumes: [{name: data, persistentVolumeClaim: {claimName: reels-gitea-data}}]
   ---
   apiVersion: v1
   kind: Service
   metadata:
     name: reels-gitea
     annotations: {service.nlb.kube-dc.com/expose-route: https}
   spec:
     selector: {app: reels-gitea}
     ports: [{port: 80, targetPort: 3000}]
   ```

   ![The Gitea image and its GITEA__ settings, with all database values from the Secret](../../images/tutorials/self-host-gitea-2-gitea-env.jpg)

2. Apply the file and wait for the rollout:

   ```bash
   kubectl apply -f gitea.yaml
   kubectl rollout status deploy/reels-gitea --timeout=10m
   ```

## Check Gitea

The first start creates the tables, so wait a minute. Then call the health
check:

```bash
curl -s https://reels-gitea-<organization>-<project>.<domain>/api/healthz
```

The answer contains `"status": "pass"`.

![The health check reports "status": "pass"](../../images/tutorials/self-host-gitea-3-health.jpg)

## Register the administrator

Register immediately. The first account that registers becomes the
administrator. If the server is for your team only, turn off sign-ups with
`GITEA__service__DISABLE_REGISTRATION=true`.

![The home page of Gitea on its HTTPS address](../../images/tutorials/self-host-gitea-4-home.jpg)

Gitea uses no public IP. HTTPS goes through the shared gateway.

## Troubleshooting

Use these checks when Gitea does not start or answer:

- **`CreateContainerConfigError: couldn't find key database in Secret`**: the
  key for the database name is `dbname`.
- **The installer shows with your database settings filled in**: set
  `GITEA__security__INSTALL_LOCK=true`. An open installer on a public address
  lets anyone finish the setup.
- **`permission denied` on `/var/lib/gitea`**: the rootless image runs as user
  1000. Keep `fsGroup: 1000`.
- **Empty reply after the rollout**: Gitea still migrates the database on its
  first start. This example has no readiness probe.

## Clean up

To delete Gitea, its data, and the database, run these commands:

```bash
kubectl delete svc,deploy reels-gitea
kubectl delete pvc reels-gitea-data
kubectl delete servicebinding,managedservice reels-git-db
```

## Related pages

- [Self-host n8n in your Project](self-host-n8n.md)
- [Run WordPress with a managed database](wordpress-step-by-step.md)
- [Put an app on HTTPS without a public IP](../networking/https-hostname-no-public-ip.md)
- [Create a managed PostgreSQL database in the console](../data-services/managed-postgresql-console.md)
