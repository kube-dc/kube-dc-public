import WordPressStackDiagram from '@site/src/components/Diagram/WordPressStackDiagram';

# Deploy a full WordPress stack

This guide runs WordPress in a Kube-DC Project as an
[Application](applications.md), with the platform's managed services:

- a **managed MariaDB** database with daily backups;
- **database credentials** delivered to a Secret, which the app reads;
- a **data volume** for `/var/www/html` (themes, plugins and uploads);
- an **HTTPS address** with a certificate the platform issues;
- a headless install with **WP-CLI in a Job**;
- optionally, **S3 object storage** for archives of the files.

<details data-github-only>
<summary>Diagram source for GitHub</summary>

```mermaid
flowchart LR
    accTitle: WordPress services in a Kube-DC Project
    accDescr: Browser traffic enters through the platform Gateway and reaches the WordPress pod, which mounts the app's data volume and reads managed MariaDB credentials.
    U([Browser]) -->|"HTTPS + certificate"| GW["Platform Gateway"]
    GW --> S["Service wordpress"]
    subgraph P["Your Project"]
        S --> W["wordpress pod<br/>(Application wordpress)"]
        W --- V[("data volume<br/>wordpress-data")]
        W -->|"database credentials"| DB[("Managed MariaDB")]
        J["backup Job"] --- V
    end
    DB -->|"daily backups"| S3[("Project S3 bucket")]
    J -->|"wp-content archive"| S3B[("wordpress-files bucket")]
```

</details>

<WordPressStackDiagram />

## Before you begin

- A [Project](first-project.md) with enough CPU, memory, storage and
  object-storage quota.
- [CLI access](cli-kubeconfig.md), with `kubectl` connected to the Project.
  The manifests below have no namespace: `kubectl` applies them to the
  Project's namespace.
- The Project `admin` role: the guide creates Secrets and managed services.

## Step 1: the database

Create a managed MariaDB and deliver its owner credential as a Secret with a
`ServiceBinding`:

```yaml title="01-database.yaml"
apiVersion: services.kube-dc.com/v1alpha1
kind: ManagedService
metadata:
  name: wordpress-db              # not "wordpress": see the note below
spec:
  classRef:
    name: mariadb
  planRef:
    name: mariadb-development     # one server; mariadb-production for a Galera cluster
  placement:
    mode: ProviderShared
  connectivity:
    classRef:
      name: tenant-native
  compute:
    cpu: 500m
    memory: 1Gi
  storage:
    size: 10Gi
  parameters:
    database: wordpress
  deletionPolicy: Retain          # a delete keeps the database: see Clean up
---
apiVersion: services.kube-dc.com/v1alpha1
kind: ServiceBinding
metadata:
  name: wordpress-db-password
spec:
  serviceRef:
    name: wordpress-db
  role: owner
  consumer:
    kind: ServiceAccount
    name: default
  delivery:
    secretName: wordpress-db-password
```

```bash
kubectl apply -f 01-database.yaml
kubectl get managedservice wordpress-db -w            # PHASE: Ready
kubectl get servicebinding wordpress-db-password      # READY: True
```

The database can accept connections before its first backup finishes.
Check that the binding is ready before starting WordPress. Check
[`BackupReady` separately](managed-services-status.md#is-the-service-protected)
before relying on the database backups.

The binding pins the service it found by name; add `serviceUID` to pin a
specific instance. The Secret `wordpress-db-password` holds `host`, `port`,
`database`, `username`, `password`, `uri`, `jdbcUrl`, `tls` and `ca.crt`. In
the console, choosing **Kubernetes Secret** on the last step of the
database's creation sheet makes the same binding.

:::caution Name the database differently from the app
The platform creates Services named after the `ManagedService` (here
`wordpress-db…`), and the Application creates a Service named after the app
(`wordpress`). Give them different names so they don't collide.
:::

## Step 2: WordPress

```yaml title="02-wordpress.yaml"
apiVersion: apps.kube-dc.com/v1alpha1
kind: Application
metadata:
  name: wordpress
spec:
  source:
    image:
      reference: wordpress:6.8-apache
  run:
    port: 80
    healthPath: /wp-includes/images/blank.gif
    resources:
      cpu: "1"
      memory: 768Mi
    volume:
      path: /var/www/html
      size: 10Gi
      storageClass: rbd-vm               # a replicated class: see kubectl get storageclass
    env:
      - name: WORDPRESS_DB_HOST
        secretKeyRef: { name: wordpress-db-password, key: host }
      - name: WORDPRESS_DB_USER
        secretKeyRef: { name: wordpress-db-password, key: username }
      - name: WORDPRESS_DB_PASSWORD
        secretKeyRef: { name: wordpress-db-password, key: password }
      - name: WORDPRESS_DB_NAME
        secretKeyRef: { name: wordpress-db-password, key: database }
      - name: WORDPRESS_CONFIG_EXTRA     # the managed database accepts TLS connections only
        value: |
          define('MYSQL_CLIENT_FLAGS', MYSQLI_CLIENT_SSL | MYSQLI_CLIENT_SSL_DONT_VERIFY_SERVER_CERT);
    restartOnSecretChange: true          # new database credentials restart the pod
  deletionPolicy:
    volume: Retain                       # keep the files if the app is deleted
```

```bash
kubectl apply -f 02-wordpress.yaml
kubectl wait --for=condition=Ready app/wordpress --timeout=10m
kubectl get app wordpress                # STATUS: Ready, and the URL
```

The platform creates the volume `wordpress-data`, a Deployment and a Service
named `wordpress`, and an HTTPS address on the shared gateway with its own
certificate (1 to 3 minutes). No public IP is used. To serve the site on your
own domain, see [Use your own domain](applications.md#use-your-own-domain).

The managed MariaDB accepts only TLS connections. WordPress asks for TLS
through `MYSQL_CLIENT_FLAGS`, set here in `WORDPRESS_CONFIG_EXTRA`. The
connection is encrypted, but WordPress cannot check the server's certificate
against `ca.crt`, so the flag also turns that check off. HTTPS itself ends
at the platform's gateway, which the WordPress image already recognizes from
the `X-Forwarded-Proto` header.

Use a replicated storage class for the volume, such as Ceph block storage
(`rbd-vm` here); the class is set when the volume is created. An app with a
data volume runs one pod: the volume attaches to one node, and a new release
stops the old pod before it starts the new one, so each update has a short
gap. It cannot autoscale or keep a warm previous version for
instant rollback (see [A volume](app-jobs-and-workers.md#a-volume)).

## Step 3: install WordPress

Until it is installed, anyone who opens the address can run the WordPress
setup. Install it at once with WP-CLI in a Job. `kubectl exec` into pods is
restricted in Projects, so administrative tasks run as Jobs.

Create the admin password as a Secret (or store it in the
[Secrets Manager](secrets-manager.md)):

```bash
kubectl create secret generic wordpress-admin \
  --from-literal=password="$(openssl rand -base64 18)"
```

The Job mounts the app's volume. It must run on the node that holds the
volume, so it asks to be scheduled next to the app's pod
(`app.kubernetes.io/name: wordpress`) and requests little CPU and memory, to
fit on that node. WP-CLI reads `wp-config.php`, which
takes the database settings from the environment, so the Job gets the same
variables, `WORDPRESS_CONFIG_EXTRA` included:

```yaml title="03-install-job.yaml"
apiVersion: batch/v1
kind: Job
metadata:
  name: wordpress-install
spec:
  backoffLimit: 3
  ttlSecondsAfterFinished: 3600
  template:
    spec:
      restartPolicy: Never
      affinity:
        podAffinity:
          requiredDuringSchedulingIgnoredDuringExecution:
            - labelSelector:
                matchLabels:
                  app.kubernetes.io/name: wordpress
              topologyKey: kubernetes.io/hostname
      containers:
        - name: wp-cli
          image: wordpress:cli
          resources:
            requests: { cpu: 50m, memory: 128Mi }
          command: ["sh", "-c"]
          args:
            - |
              set -e
              until wp core is-installed --path=/var/www/html 2>/dev/null; do
                if wp core install --path=/var/www/html \
                     --url="https://$SITE_HOSTNAME" \
                     --title="My Site" \
                     --admin_user=admin \
                     --admin_password="$ADMIN_PASSWORD" \
                     --admin_email=admin@example.com \
                     --skip-email; then break; fi
                echo "waiting for wp-config.php and the database..."; sleep 10
              done
              echo "WordPress installed."
          env:
            - name: SITE_HOSTNAME
              value: REPLACE-WITH-YOUR-HOSTNAME   # the app's address, without https://
            - name: WORDPRESS_DB_HOST
              valueFrom: { secretKeyRef: { name: wordpress-db-password, key: host } }
            - name: WORDPRESS_DB_USER
              valueFrom: { secretKeyRef: { name: wordpress-db-password, key: username } }
            - name: WORDPRESS_DB_PASSWORD
              valueFrom: { secretKeyRef: { name: wordpress-db-password, key: password } }
            - name: WORDPRESS_DB_NAME
              valueFrom: { secretKeyRef: { name: wordpress-db-password, key: database } }
            - name: WORDPRESS_CONFIG_EXTRA
              value: |
                define('MYSQL_CLIENT_FLAGS', MYSQLI_CLIENT_SSL | MYSQLI_CLIENT_SSL_DONT_VERIFY_SERVER_CERT);
            - name: ADMIN_PASSWORD
              valueFrom: { secretKeyRef: { name: wordpress-admin, key: password } }
          volumeMounts:
            - name: content
              mountPath: /var/www/html
      volumes:
        - name: content
          persistentVolumeClaim:
            claimName: wordpress-data
```

Set `SITE_HOSTNAME` to the host in the app's URL, which this prints:

```bash
kubectl get app wordpress -o jsonpath='{.status.url}{"\n"}' | sed 's|https://||'
```

Then:

```bash
kubectl apply -f 03-install-job.yaml
kubectl wait --for=condition=complete job/wordpress-install --timeout=240s
kubectl logs job/wordpress-install        # WordPress installed.
```

Log in at `https://<your-hostname>/wp-admin/` as `admin`, with the password
from the Secret:

```bash
kubectl get secret wordpress-admin -o jsonpath='{.data.password}' | base64 -d
```

## Step 4 (optional): archive wp-content to S3

The platform backs up the database daily (the service's **Backups** tab, or
the `BackupReady` condition in `kubectl get managedservice wordpress-db -o yaml`).
The files on the volume are yours to archive. Create a bucket, then run a Job
with its access keys:

```yaml title="04-content-backup.yaml"
# The platform creates the bucket, and a Secret and a ConfigMap of the same
# name with its access keys and endpoint.
apiVersion: objectbucket.io/v1alpha1
kind: ObjectBucketClaim
metadata:
  name: wordpress-files
  labels:
    kube-dc.com/organization: acme   # your organization, for usage attribution
spec:
  generateBucketName: wordpress-files
  storageClassName: ceph-bucket
---
apiVersion: batch/v1
kind: Job
metadata:
  name: wp-content-backup
spec:
  ttlSecondsAfterFinished: 1800
  backoffLimit: 2
  template:
    spec:
      restartPolicy: Never
      affinity:
        podAffinity:
          requiredDuringSchedulingIgnoredDuringExecution:
            - labelSelector:
                matchLabels:
                  app.kubernetes.io/name: wordpress
              topologyKey: kubernetes.io/hostname
      initContainers:
        - name: archive
          image: busybox:1.36
          resources:
            requests: { cpu: 50m, memory: 128Mi }
          command: ["sh", "-c", "tar czf /out/wp-content.tgz -C /data wp-content"]
          volumeMounts:
            - { name: content, mountPath: /data, readOnly: true }
            - { name: out, mountPath: /out }
      containers:
        - name: upload
          image: amazon/aws-cli:2.17.16
          resources:
            requests: { cpu: 50m, memory: 128Mi }
          command: ["sh", "-c"]
          args:
            - |
              set -e
              STAMP=$(date -u +%Y%m%d-%H%M%S)
              aws s3 cp /out/wp-content.tgz \
                "s3://$BUCKET_NAME/backups/wp-content-$STAMP.tgz" \
                --no-progress --endpoint-url "$BUCKET_ENDPOINT"
              aws s3 ls "s3://$BUCKET_NAME/backups/" --endpoint-url "$BUCKET_ENDPOINT"
          envFrom:
            - configMapRef: { name: wordpress-files }   # BUCKET_NAME and BUCKET_ENDPOINT
            - secretRef: { name: wordpress-files }      # AWS_ACCESS_KEY_ID, AWS_SECRET_ACCESS_KEY
          volumeMounts:
            - { name: out, mountPath: /out }
      volumes:
        - name: content
          persistentVolumeClaim:
            claimName: wordpress-data
        - name: out
          emptyDir: {}
```

```bash
kubectl apply -f 04-content-backup.yaml
kubectl wait --for=condition=complete job/wp-content-backup --timeout=240s
kubectl logs job/wp-content-backup -c upload | tail -2
```

:::info Check the endpoint from the Project
The Job reads `BUCKET_ENDPOINT` from the bucket ConfigMap. If your
provider omits it, set `BUCKET_ENDPOINT` explicitly on the upload
container using the HTTPS URL in **Details**. Rook's `BUCKET_HOST`
can be unreachable from a Project network. The init container creates
the archive and the AWS CLI container uploads it.
:::

## What you built

| Part | Handled by |
|---|---|
| Database and its backups | `ManagedService` (MariaDB run by the platform; daily backups, kept 7 days on the Development plan) |
| Database credentials | `ServiceBinding`, delivered to the Secret `wordpress-db-password` |
| WordPress, its releases and rollback | `Application` `wordpress` |
| Files | The app's data volume `wordpress-data` |
| HTTPS, certificate and address | The Application, through the shared gateway |
| Installation and file archives | WP-CLI and backup Jobs on the app's volume |

## Clean up

```bash
kubectl delete job wordpress-install wp-content-backup --ignore-not-found
kubectl delete app wordpress
kubectl delete pvc wordpress-data          # the files: kept by deletionPolicy Retain
kubectl delete secret wordpress-admin
kubectl delete servicebinding wordpress-db-password      # removes the Secret it delivered
kubectl delete objectbucketclaim wordpress-files --ignore-not-found
```

Deleting the app keeps `wordpress-data` because of `deletionPolicy.volume:
Retain`. A new Application named `wordpress` does not take over a kept
volume: copy the files out and delete the claim before you create the app
again.

### Remove the database

The database was created with `deletionPolicy: Retain`, so a request to
delete it is refused: `Retain` keeps the data. To remove the database and its
data, use **Delete the service with its data** in the console: it changes the
policy to `Delete`, confirms the name and deletes, all for the exact database
you reviewed.

With kubectl, pin every step to the database you reviewed, so that a
database re-created under the same name, or changed by someone else in the
meantime, is never changed or deleted. First read it once and review what
you read:

```bash
DB_GEN= DB_GEN_UID=   # a new review forgets any earlier change
DB_CTX=$(kubectl config current-context)   # every later step uses this context and namespace
read -r DB_NS DB_UID DB_RV DB_RGEN DB_CREATED DB_STATE <<< "$(kubectl --context "$DB_CTX" get managedservice wordpress-db \
  -o jsonpath='{.metadata.namespace} {.metadata.uid} {.metadata.resourceVersion} {.metadata.generation} {.metadata.creationTimestamp} policy={.spec.deletionPolicy},protected={.spec.deletionProtection},deleting={.metadata.deletionTimestamp},confirmation={.metadata.annotations.services\.kube-dc\.com/confirm-delete}')"
echo "context $DB_CTX, namespace $DB_NS, uid $DB_UID, created $DB_CREATED, $DB_STATE"
```

Check that this is the database you mean to remove (its creation time,
its context and namespace). The later steps run in that context and
namespace, also if you switch Projects in between. These steps are for a database that is not being deleted
yet, still has `deletionPolicy` `Retain`, has deletion protection off, and
carries no deletion confirmation
(`policy=Retain,protected=,deleting=,confirmation=` or `policy=Retain,protected=false,deleting=,confirmation=`); for any other state, use the
console, which shows what deleting it does. A confirmation left on a
`Retain` database (from an earlier `Delete`) is console-only: if someone
removes it while you work, the console reports that as someone stopping the
deletion, which a new review here could not show. If protection is on and you
mean to delete the database, use the console, or follow
[Delete a service](managed-services-status-deletion.md#delete-a-service),
whose protection change is fenced to the UID and version you reviewed. Never
turn protection off by name: the name could hold another database by then.

Changing the policy is your decision to delete the database with its data,
not a preparation: from the moment it is written, any delete of it (yours,
another administrator's, or a GitOps prune still retrying a delete that was
refused under `Retain`) removes its engine and volumes, without waiting for
the steps below (the platform removes them under `Delete` while the service's plan allows it; if the provider has withdrawn `Delete` from the plan, it applies the last policy it accepted instead (an event names it), and under `Retain` the engine and volumes stay). Change it only once you have decided, after backing up
what you need.

Then change the policy and confirm the name, for that UID and the version
you reviewed. The API refuses the change if the UID no longer matches, and
answers `Conflict` if the database changed since you read it. Stop if the
UID changed. Otherwise, check with the Project's other administrators and
any automation managing the database. A sync may have restored a removed
confirmation. Agree with whoever changed the deletion settings before
starting the review again. The command first checks that you
may delete this database: a policy change you could make but a delete you
could not would leave it deletable by someone else's later delete (a
GitOps prune), with its data:

```bash
if [ "$(kubectl --context "$DB_CTX" -n "$DB_NS" auth can-i delete managedservices.services.kube-dc.com/wordpress-db 2>/dev/null)" != yes ]; then
  echo "you may not delete wordpress-db: nothing changed; ask a Project administrator"
elif [ "$DB_STATE" = "policy=Retain,protected=,deleting=,confirmation=" ] || [ "$DB_STATE" = "policy=Retain,protected=false,deleting=,confirmation=" ]; then
  DB_ARMED=$(kubectl --context "$DB_CTX" -n "$DB_NS" patch managedservice wordpress-db --type merge -o jsonpath='{.metadata.generation} {.metadata.resourceVersion}' \
    -p "{\"metadata\":{\"uid\":\"$DB_UID\",\"resourceVersion\":\"$DB_RV\",\"annotations\":{\"services.kube-dc.com/confirm-delete\":\"wordpress-db\"}},\"spec\":{\"deletionPolicy\":\"Delete\"}}") \
    && read -r DB_GEN DB_ARMED_RV <<< "$DB_ARMED" && DB_GEN_UID=$DB_UID && echo "changed: generation $DB_GEN, rv=$DB_ARMED_RV"
else
  echo "wordpress-db is not a live, unprotected Retain database without a deletion confirmation: use the console"
fi
```

If kubectl answers with an error other than `Conflict`, `Invalid` or a
refusal (a timeout, a lost connection), the change may have been written
although kubectl got no answer: treat the database as armed (any delete of
it may now remove its data). Do not run the review command again (it would
replace the context, namespace and UID you recorded). Write nothing else,
and read the database you reviewed with the values you have:

```bash
kubectl --context "$DB_CTX" -n "$DB_NS" get managedservice wordpress-db \
  -o jsonpath='{.metadata.uid} rv={.metadata.resourceVersion} {.metadata.generation} {.spec.deletionPolicy} {.metadata.annotations.services\.kube-dc\.com/confirm-delete} deleting={.metadata.deletionTimestamp}{"\n"}'
echo "reviewed uid $DB_UID rv=$DB_RV generation $DB_RGEN"
```

Read the output in this order:

- `NotFound` or another UID: the database you reviewed is gone and may have
  been deleted with its data after the change was written. Check by the UID
  you recorded with the event and resource commands at the end of this
  section; do not start again on a database of the same name.
- The UID you reviewed with a time after `deleting=`: its deletion has
  started, and your change may have been written, so the engine and volumes
  may already be going. Write nothing; follow its deletion by that UID with
  the event and resource commands at the end of this section.
- The UID you reviewed, no deletion time, with `Delete` and the
  confirmation: the change was made, but its settings may have changed
  after it was written. Review them again in full with
  `kubectl --context "$DB_CTX" -n "$DB_NS" get managedservice wordpress-db -o yaml`
  (its `metadata.uid` must be `$DB_UID`); only if everything is what you
  expect, and after checking with the Project's other administrators, and
  any tool that manages this database, that no one changed its deletion
  settings since your change (a confirmation removed and restored leaves no
  trace), set `DB_GEN=<the metadata.generation in that output> DB_ARMED_RV=<its metadata.resourceVersion> DB_GEN_UID=$DB_UID`
  and go on below.
- The UID you reviewed, no deletion time, without them, still at the
  `rv=` you reviewed (`$DB_RV`): your change has not landed, but it still
  can for as long as the API server may still carry out the request (one
  minute by default; your provider may allow longer). It is written only to
  that `rv=`, so it can land only while nothing else changes the database:
  keep treating it as armed, write nothing, and read it again later; act
  only once a read shows another `rv=`.
- The UID you reviewed, no deletion time, without them, at another `rv=`
  with the generation you reviewed (`$DB_RGEN`): nothing was written, and it
  can no longer be (it was written only to `$DB_RV`, and changing the policy
  and back would have moved the generation). Make the same checks as for
  a `Conflict` before starting the review again.
- The UID you reviewed, no deletion time, without them, at another `rv=`
  and another generation: your change may have been written and changed
  back since; the database cannot tell you which. Treat it as
  someone's decision to stop the deletion: ask the Project's other
  administrators, and any tool that manages this database, whether they
  changed it, and agree with them before you change the policy again; start
  again from the review only then.

Give the platform a minute or two to apply the change
([Is the result current?](managed-services-status.md#is-the-result-current)
has the exact check). Then read it again and delete it only if it is still
the database you changed, unchanged since, with the policy and the
confirmation in place. The delete options go to kubectl on its standard
input, so no file can be swapped in between:

```bash
read -r NOW_UID NOW_GEN NOW_RV NOW_STATE <<< "$(kubectl --context "$DB_CTX" -n "$DB_NS" get managedservice wordpress-db \
  -o go-template='{{.metadata.uid}} {{.metadata.generation}} {{.metadata.resourceVersion}} policy={{or .spec.deletionPolicy ""}},confirmation={{$c := ""}}{{with .metadata.annotations}}{{with index . "services.kube-dc.com/confirm-delete"}}{{$c = .}}{{end}}{{end}}{{if eq $c "wordpress-db"}}confirmed{{else if eq $c ""}}none{{else}}other{{end}},deleting={{or .metadata.deletionTimestamp ""}}')"
if [ "$NOW_UID" = "$DB_UID" ] && [[ "$NOW_STATE" != *",deleting=" ]]; then
  echo "wordpress-db (uid $DB_UID) is already being deleted: do not delete it again; follow it with the commands below"
elif [ -n "$DB_GEN" ] && [ "$DB_GEN_UID" = "$DB_UID" ] && [ "$NOW_UID" = "$DB_UID" ] && [ "$NOW_GEN" = "$DB_GEN" ] && [ "$NOW_STATE" = "policy=Delete,confirmation=confirmed,deleting=" ] && [ "$NOW_RV" != "$DB_ARMED_RV" ]; then
  echo "wordpress-db moved since your change (rv=$DB_ARMED_RV, now rv=$NOW_RV): nothing deleted; see below"
elif [ -n "$DB_GEN" ] && [ "$DB_GEN_UID" = "$DB_UID" ] && [ "$NOW_UID" = "$DB_UID" ] && [ "$NOW_GEN" = "$DB_GEN" ] && [ "$NOW_STATE" = "policy=Delete,confirmation=confirmed,deleting=" ]; then
  echo "{\"apiVersion\":\"v1\",\"kind\":\"DeleteOptions\",\"propagationPolicy\":\"Background\",\"preconditions\":{\"uid\":\"$DB_UID\",\"resourceVersion\":\"$NOW_RV\"}}" \
    | kubectl --context "$DB_CTX" delete --raw "/apis/services.kube-dc.com/v1alpha1/namespaces/$DB_NS/managedservices/wordpress-db" -f -
else
  echo "wordpress-db changed since you reviewed it, or is gone: check by the UID you recorded before starting again"
fi
```

It deletes only at the `rv=` your change left. If it prints `moved since
your change`, the database changed after it: the platform applying your
change is enough, but so is someone removing the confirmation and a sync
restoring it, which leaves the generation and the state shown as they
were. Check with the Project's other administrators, and any tool that
manages this database, that no one changed its deletion settings (if
someone did, agree with them first); then run `DB_ARMED_RV=$NOW_RV` and the
command again.

The delete answers `Conflict` if the database changed between that read
and the delete (a status update is enough). A `Conflict` cannot tell a status
update from someone removing the confirmation (and a sync restoring it),
which a new read cannot show either: before you run the last step again,
check with the Project's other administrators, and any tool that manages
this database, that no one changed its deletion settings; if someone did,
agree with them first.

The database keeps `deletionPolicy: Delete` and its confirmation until you
change them back, also when your delete does not happen (it is refused, for
example because someone turned deletion protection on, or you stop here). If
you decide to keep it after all, change the policy back to `Retain`, which
also makes a delete request refused again.

Under `Delete` the platform then removes the engine and its volumes (if the
provider withdrew `Delete` from the plan first, the policy it applies instead
decides, as described below), which takes a few
minutes. Check in the context and namespace you reviewed, by the UID you
reviewed, so that another Project or another database of the same name
never answers for this one:

```bash
kubectl --context "$DB_CTX" -n "$DB_NS" get managedservice wordpress-db -o jsonpath='{.metadata.uid} rv={.metadata.resourceVersion} deleting since {.metadata.deletionTimestamp}{"\n"}'
echo "deleted uid $DB_UID at rv=$NOW_RV"
kubectl --context "$DB_CTX" -n "$DB_NS" get events --field-selector involvedObject.uid=$DB_UID,reason=DeletionPolicyDowngraded
kubectl --context "$DB_CTX" -n "$DB_NS" get pods,pvc -l services.kube-dc.com/service-uid=$DB_UID
```

While the service is listed with that UID **and** a deletion time, it is
being deleted
([Status during deletion](managed-services-status-deletion.md#status-during-deletion)
shows progress). If the name answers `NotFound` or shows a different UID,
the original database is gone. Never retry against its replacement.

If you see the same UID without a deletion time, keep `$DB_UID` and the
attempted version `$NOW_RV`. Do not rerun the review command yet.

- If the delete got no answer and `rv=` still equals `$NOW_RV`, the delete
  can still take effect while the API server processes it (one minute by
  default, possibly longer with your provider). Leave the database alone
  and repeat the read.
- If the delete was refused, or a later read shows a different `rv=`
  without a deletion time, this attempt can no longer delete the database.
  Check with the Project's other administrators and any automation managing
  the database. A confirmation may have been removed and restored. Agree
  with whoever changed the deletion settings before starting a new review
  or retrying in the console.

It is done when that service is gone and no pods or volumes carry its UID. A `DeletionPolicyDowngraded` event for that
UID means the platform applied another policy than `Delete`; the event
names it and the cause (for example a plan that no longer allows `Delete`).
Under `SnapshotAndDelete` the engine is still removed, after a final
backup when the database can still produce one (when its engine is
already gone, no final backup is taken and its data volumes are retained
instead); under `Retain` the service goes away but its pods and volumes stay,
and your provider removes them on request. Events expire after a while:
the pods and volumes are the evidence that lasts.

`Delete` takes no final backup. Backups taken earlier stay until their
retention ends and can be
[restored into a new service](managed-services-backup-restore.md#restore-into-a-new-service).
See
[Status and deletion](managed-services-status-deletion.md#deletion-policies)
for the policies.

## Troubleshooting

| Symptom | What to check |
|---|---|
| The database stays `Provisioning` for more than 10 minutes | `kubectl get pods` and `kubectl get events`: a database pod that stays `Pending` with `Insufficient cpu` or `Insufficient memory` means the cluster has no room for it; ask your provider |
| The app does not become ready | `kubectl describe app wordpress`: the step that waits says why, for example a missing `wordpress-db-password` Secret while the binding is not ready yet |
| No address or certificate | The app's **Address** step (`RoutePublished`), and `kubectl get certificate` |
| The install Job stays `Pending` | It must run on the volume's node: check that the WordPress pod is running. `kubectl describe pod -l job-name=wordpress-install` shows what the node lacks |
| The S3 upload times out | Check `BUCKET_ENDPOINT` and confirm the Project can reach it |
| A database Service name collides | Name the `ManagedService` differently from the app |
