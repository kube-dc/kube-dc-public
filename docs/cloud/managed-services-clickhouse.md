# ClickHouse

ClickHouse is a column-oriented SQL database for analytics over large event
and log tables. Kube-DC offers it as the class `clickhouse` (ClickHouse 25.8
LTS on the Altinity operator). Every service comes with its own ClickHouse
Keeper for coordination, run and paid for by the platform.

ClickHouse is the first family that is sized by its **shard shape** rather
than by an instance count: a service has `shards` and `replicasPerShard`. The
standard plans offer one shard with one replica (Dev) or one shard with two
replicas behind one address and a three-member Keeper quorum (Production). In
the console, the Size step shows *Replicas per shard* instead of *Instances*.

## Create a service

```yaml
apiVersion: services.kube-dc.com/v1alpha1
kind: ManagedService
metadata:
  name: events
  namespace: my-project
spec:
  classRef:
    name: clickhouse
  planRef:
    name: clickhouse-production
  placement:
    mode: ProviderShared
  connectivity:
    classRef:
      name: tenant-native
  topology:
    shards: 1
    replicasPerShard: 2
  compute:
    cpu: "2"
    memory: 8Gi
  storage:
    size: 50Gi
  parameters:
    database: analytics
    limits:
      max_execution_time: "300"
      max_result_rows: "1000000"
  deletionPolicy: Retain
  deletionProtection: true
```

Do not set `spec.topology.instances` on a sharded family; it is refused. The
console submits `shards` and `replicasPerShard` for you.

```bash
kubectl apply --dry-run=server -f events.yaml
kubectl apply -f events.yaml
kubectl get managedservice events -n my-project -w
```

`status.topology` reports the shape that runs, including
`coordinationMembers`, the Keeper members the platform operates for you.

### Parameters

| Parameter | Meaning | Changes after creation |
|-----------|---------|------------------------|
| `database` | The application database. Default `app`. Backups cover this database only | `CreateOnly` |
| `limits.max_execution_time`, `limits.max_result_rows`, `limits.max_concurrent_queries_for_user`, `limits.max_threads` | Per-query limits applied to the delivered logins' profiles, as strings | `OnlineDesired` |

Use `Resize` to change data-server CPU and memory within the plan bounds,
and `ExpandStorage` to increase storage allocation. Local HA plans
record the larger allocation without changing native PVC requests; expandable
volume classes grow their bound volumes. Storage class and shard shape stay
fixed. Use RestoreToNew to move to another storage class.

## Connect an application

Two credential roles, `owner` and `readonly`, on one endpoint, `read-write`:
ClickHouse has no separate read path, and the read-only role is what bounds a
consumer. The service publishes the native protocol on port `9440` and HTTPS
on `8443`, both TLS-only; the plaintext ports never leave the pod.

```yaml
apiVersion: services.kube-dc.com/v1alpha1
kind: ServiceBinding
metadata:
  name: events-loader
  namespace: my-project
spec:
  serviceRef:
    name: events
  serviceUID: REPLACE_WITH_SERVICE_UID
  role: owner
  consumer:
    kind: ServiceAccount
    name: events-loader
    namespace: my-project
  delivery:
    secretName: events-loader
```

The delivered `Secret` has these keys:

| Key | Value |
|-----|-------|
| `host` | The service address |
| `port` | `9440`, the native protocol over TLS |
| `httpsPort` | `8443`, the HTTP interface over TLS |
| `database` | The application database |
| `username`, `password` | The login of the credential role |
| `tls`, `ca.crt` | `verify-full`, and the CA that signs the server certificate |
| `uri` | `clickhouse://<username>:<password>@<host>:9440/<database>?secure=true&skip_verify=false` |
| `httpsUrl` | `https://<host>:8443/?database=<database>`, ready to use as is |
| `jdbcUrl` | `jdbc:clickhouse://…?ssl=true&sslmode=STRICT` |

A check from a pod in the Project:

```sh
clickhouse-client --host "$CH_HOST" --port 9440 --secure \
  --user "$CH_USER" --password "$CH_PASSWORD" --database "$CH_DATABASE" \
  --query 'SELECT version()'
```

`clickhouse-client` reads the CA from its configuration
(`<openSSL><client><caConfig>`); HTTP clients pass `ca.crt` directly, for
example `curl --cacert ca.crt -u "$CH_USER:$CH_PASSWORD"
"https://$CH_HOST:8443/?database=$CH_DATABASE" --data-binary 'SELECT 1'`. The
console's **Connect** card shows these and the Python and Go equivalents.

Replication in the Production shape applies to tables you declare with a
`Replicated*` engine, not to every table. Create replicated tables for data
that must survive the loss of a replica.

## Load data from MySQL or PostgreSQL {#load-from-mysql-or-postgresql}

The `mysql()`, `postgresql()`, `url()`, `s3()` and `remote()` table functions,
and the matching table engines, are refused for other hosts. This includes the
other managed services in your Project:

```text
Code: 491. DB::Exception: URL "…:3306" is not allowed in configuration file,
see <remote_url_allow_hosts>. (UNACCEPTABLE_URL)
```

You cannot change this setting. Instead, run a Job in your Project that exports
the rows to a file and inserts the file into ClickHouse. The Job in this section
checks the certificate of both services and reads all credentials from
`Secrets`.

### Create the target table

Create a table in ClickHouse that holds only this copy, because the Job
replaces its content on every run. This example copies an `orders` table with
an integer key, a text column that can be `NULL`, an amount and a time:

```sql
CREATE TABLE orders
(
    id UInt64,
    note Nullable(String),
    amount Decimal(10, 2),
    created_at DateTime64(6, 'UTC')
)
ENGINE = MergeTree
ORDER BY id
```

On a service with two replicas, the table must exist on both of them and must
replicate its rows. Use `ENGINE = ReplicatedMergeTree` without arguments, and
check how your database handles table definitions:

```sql
SELECT engine FROM system.databases WHERE name = currentDatabase()
```

- If the result is `Replicated`, the database copies table definitions between
  the replicas. Run the statement as it is.
- For any other result, start the statement with
  `CREATE TABLE orders ON CLUSTER '{cluster}'`. In the Job, set the
  value of `ON_CLUSTER` to `"ON CLUSTER '{cluster}'"`, with both kinds of quotes.

### Deliver the credentials

The Job uses two bindings:

- `events-loader`, the `owner` binding of the ClickHouse service from
  [Connect an application](#connect-an-application).
- A `readonly` binding of the source database. This example is for a MySQL
  service named `shop-db`. It also creates the `ServiceAccount` that both
  bindings name and the Job runs as:

```yaml
apiVersion: v1
kind: ServiceAccount
metadata:
  name: events-loader
  namespace: my-project
automountServiceAccountToken: false
---
apiVersion: services.kube-dc.com/v1alpha1
kind: ServiceBinding
metadata:
  name: shop-db-export
  namespace: my-project
spec:
  serviceRef:
    name: shop-db
  role: readonly
  consumer:
    kind: ServiceAccount
    name: events-loader
    namespace: my-project
  delivery:
    secretName: shop-db-export
```

### Run the Job for MySQL

The `export` container writes the rows as tab-separated text. The `load`
container starts only if the whole export succeeded. It inserts the file into a
temporary copy of the target table, exchanges the two tables in one step, and
drops the old one. Queries see either the previous data or the complete new
data, never a part of it.

```yaml title="load-orders.yaml"
apiVersion: batch/v1
kind: Job
metadata:
  name: load-orders
  namespace: my-project
spec:
  backoffLimit: 2
  template:
    spec:
      serviceAccountName: events-loader
      automountServiceAccountToken: false
      restartPolicy: Never
      securityContext:
        runAsNonRoot: true
        runAsUser: 10001
        runAsGroup: 10001
        fsGroup: 10001
        seccompProfile:
          type: RuntimeDefault
      initContainers:
        - name: export
          image: mysql:8.4
          command: ["sh", "-c"]
          args:
            - |
              set -eu -o pipefail
              # "| cat" makes the export fail when the volume is full.
              mysql --host="$DB_HOST" --port="$DB_PORT" --user="$DB_USER" \
                --ssl-mode=VERIFY_IDENTITY --ssl-ca=/etc/source/ca.crt \
                --default-character-set=utf8mb4 \
                --init-command="SET time_zone = '+00:00'" \
                --batch --quick --skip-column-names \
                --execute="$EXPORT_QUERY" "$DB_NAME" | cat > /data/rows.tsv
              echo "Exported $(wc -l < /data/rows.tsv) rows"
          env:
            - name: EXPORT_QUERY
              value: SELECT id, note, amount, created_at FROM orders
            - name: DB_HOST
              valueFrom: {secretKeyRef: {name: shop-db-export, key: host}}
            - name: DB_PORT
              valueFrom: {secretKeyRef: {name: shop-db-export, key: port}}
            - name: DB_NAME
              valueFrom: {secretKeyRef: {name: shop-db-export, key: database}}
            - name: DB_USER
              valueFrom: {secretKeyRef: {name: shop-db-export, key: username}}
            - name: MYSQL_PWD
              valueFrom: {secretKeyRef: {name: shop-db-export, key: password}}
          securityContext: &restricted
            allowPrivilegeEscalation: false
            readOnlyRootFilesystem: true
            capabilities:
              drop: ["ALL"]
          resources: &small
            requests: {cpu: 100m, memory: 256Mi}
            limits: {cpu: "1", memory: 256Mi}
          volumeMounts:
            - {name: data, mountPath: /data}
            - {name: source-ca, mountPath: /etc/source, readOnly: true}
      containers:
        - name: load
          image: curlimages/curl:8.17.0
          command: ["sh", "-c"]
          args:
            - |
              set -eu
              clickhouse() {
                curl --silent --show-error --fail-with-body \
                  --cacert /etc/clickhouse/ca.crt --user "$CH_USER:$CH_PASSWORD" \
                  --url-query "max_execution_time=3600" \
                  --url-query "wait_end_of_query=1" "$@" "$CH_URL"
              }
              # A name of its own for every Pod, so that two runs never mix.
              new="${TARGET_TABLE}_$(hostname | tr -c 'a-zA-Z0-9\n' '_')"
              clickhouse --data-binary "CREATE TABLE $new $ON_CLUSTER AS $TARGET_TABLE"
              trap 'clickhouse --data-binary "DROP TABLE $new $ON_CLUSTER"' EXIT
              clickhouse --url-query "query=INSERT INTO $new FORMAT TSV" \
                --url-query "format_tsv_null_representation=$NULL_TEXT" \
                --url-query "input_format_null_as_default=0" \
                --url-query "date_time_input_format=best_effort" \
                --url-query "insert_quorum=auto" \
                --request POST --upload-file - < /data/rows.tsv
              trap - EXIT
              clickhouse --data-binary "EXCHANGE TABLES $new AND $TARGET_TABLE $ON_CLUSTER"
              echo "Loaded $(wc -l < /data/rows.tsv) rows into $TARGET_TABLE"
              clickhouse --data-binary "DROP TABLE $new $ON_CLUSTER" ||
                echo "The previous data is still in $new. Drop that table."
          env:
            - name: TARGET_TABLE
              value: orders
            - name: ON_CLUSTER
              value: ""
            - name: NULL_TEXT
              value: 'NULL'
            - name: CH_URL
              valueFrom: {secretKeyRef: {name: events-loader, key: httpsUrl}}
            - name: CH_USER
              valueFrom: {secretKeyRef: {name: events-loader, key: username}}
            - name: CH_PASSWORD
              valueFrom: {secretKeyRef: {name: events-loader, key: password}}
          securityContext: *restricted
          resources: *small
          volumeMounts:
            - {name: data, mountPath: /data, readOnly: true}
            - {name: clickhouse-ca, mountPath: /etc/clickhouse, readOnly: true}
      volumes:
        - name: data
          emptyDir:
            sizeLimit: 5Gi
        - name: source-ca
          secret:
            secretName: shop-db-export
            items: [{key: ca.crt, path: ca.crt}]
        - name: clickhouse-ca
          secret:
            secretName: events-loader
            items: [{key: ca.crt, path: ca.crt}]
```

A finished Job does not run again when you apply it. Delete it first, also when
you want to repeat the copy or changed the file:

```bash
kubectl delete job load-orders -n my-project --ignore-not-found
kubectl apply -f load-orders.yaml
kubectl get job load-orders -n my-project --watch
```

When the status is `Complete` or `Failed`, read the logs:

```bash
kubectl logs job/load-orders -n my-project --all-containers
```

List the columns in `EXPORT_QUERY` in the same order as in the target table.
Give each target column at least the range, decimal places and time precision of
its source column: ClickHouse cuts off extra decimal places without an error.
Before you use the Job for your own tables, note the following:

- During a run, ClickHouse stores the previous and the new data. Keep enough free
  storage for both. On a service with two replicas, both must be available,
  because the load waits until each of them has the rows.
- If a run stops in the middle, its temporary table can remain. Its name is the
  target table name followed by the Pod name. It can hold the previous data, so
  check the target table before you drop it.
- If ClickHouse cannot read a row, its message in the `load` log can contain
  values from that row.
- A statement in the `load` container can run for one hour. For longer loads,
  raise `max_execution_time`.
- The exported file must fit in the `data` volume. For a large table, raise
  `sizeLimit`, or add a `WHERE` clause to `EXPORT_QUERY` if you need only a part
  of the rows.
- The `mysql` client prints `NULL` for a missing value. A text value that is
  exactly `NULL` therefore also becomes a missing value in a `Nullable` column.
  If your data can contain that text, export every row as JSON instead. Set
  `EXPORT_QUERY` to `SELECT JSON_OBJECT('id', id, 'note', note, 'amount', amount,
  'created_at', created_at) FROM orders`, add `--raw` to the `mysql` options, and
  change `FORMAT TSV` to `FORMAT JSONEachRow`.
- Select binary columns as `HEX(column)`, and restore them in ClickHouse with
  `unhex()`.
- The Job exports MySQL `TIMESTAMP` values in UTC, which matches the `UTC` target
  column. `DATETIME` values have no time zone. If yours are in local time, set
  that time zone on the target column.
- To repeat the copy on a schedule, put the same Job specification in a
  `CronJob` with `concurrencyPolicy: Forbid`.

### Run the Job for PostgreSQL

Create a `readonly` binding of the PostgreSQL service with the name
`orders-db-export`. Then change three things in `load-orders.yaml`.

Replace the whole `initContainers` list, up to the line `containers:`, with this
one:

```yaml
      initContainers:
        - name: export
          image: postgres:17-alpine
          command: ["sh", "-c"]
          args:
            - |
              set -eu -o pipefail
              # "| cat" makes the export fail when the volume is full.
              psql --no-psqlrc --no-password --quiet --set=ON_ERROR_STOP=1 \
                --command="COPY ($EXPORT_QUERY) TO STDOUT" | cat > /data/rows.tsv
              echo "Exported $(wc -l < /data/rows.tsv) rows"
          env:
            - name: EXPORT_QUERY
              value: SELECT id, note, amount, created_at FROM orders
            - name: PGHOST
              valueFrom: {secretKeyRef: {name: orders-db-export, key: host}}
            - name: PGPORT
              valueFrom: {secretKeyRef: {name: orders-db-export, key: port}}
            - name: PGDATABASE
              valueFrom: {secretKeyRef: {name: orders-db-export, key: dbname}}
            - name: PGUSER
              valueFrom: {secretKeyRef: {name: orders-db-export, key: username}}
            - name: PGPASSWORD
              valueFrom: {secretKeyRef: {name: orders-db-export, key: password}}
            - name: PGDATESTYLE
              value: ISO
            - name: PGSSLMODE
              value: verify-full
            - name: PGSSLROOTCERT
              value: /etc/source/ca.crt
          securityContext: &restricted
            allowPrivilegeEscalation: false
            readOnlyRootFilesystem: true
            capabilities:
              drop: ["ALL"]
          resources: &small
            requests: {cpu: 100m, memory: 256Mi}
            limits: {cpu: "1", memory: 256Mi}
          volumeMounts:
            - {name: data, mountPath: /data}
            - {name: source-ca, mountPath: /etc/source, readOnly: true}
```

In the `load` container, set `NULL_TEXT` to the text PostgreSQL writes for a
missing value. Keep the single quotes, because YAML reads `\N` in double quotes
as a different character:

```yaml
            - name: NULL_TEXT
              value: '\N'
```

In the `source-ca` volume, name the new `Secret`:

```yaml
        - name: source-ca
          secret:
            secretName: orders-db-export
            items: [{key: ca.crt, path: ca.crt}]
```

## Supported operations {#day-2-operations}

For request format, approval, and results, see [Request an operation](managed-services-operations.md).

| Operation | What it does |
|-----------|--------------|
| `Backup` | Takes a verified native archive of the application database, records it as a `ServiceBackup` |
| `RotateCredentials` | New password for `owner` or `readonly`, republished to every binding of that role |
| `RestoreToNew` | Creates a new service, with its own Keeper, from a completed backup |

There is no resize, storage expansion, scaling, upgrade or hibernation for
this family in the current release. Rotation on a schedule uses a
`ServiceCredentialPolicy`; see
[Credentials and rotation](managed-services-credentials.md).

## Backups and restore

Scheduled backups run when the plan enables them (daily, 14 days on the
Production plan, 7 on Dev). A backup covers the application database only:
anything you create in another database is not archived and is deleted with
the service. There is no point-in-time recovery and no restore in place.

Restore into a new service with a `RestoreToNew` operation.
Select an exact backup record and a compatible target plan. See
[Restore into a new service](managed-services-backup-restore.md#restore-into-a-new-service).
The new service owns its own Keeper, so its tables never rejoin the source's
replication group.

## Limits

The following table lists the limits of a managed ClickHouse service:

| Property | Limit |
|---|---|
| Versions | 25.8 release line |
| High availability | Production plan: two replicas of one shard behind one address, coordinated by a three-member Keeper quorum that survives losing one member. A lost Keeper leaves replicated tables readable and refusing writes until it returns |
| Fixed at creation | Compute, storage size and class, shards, replicas per shard, the application database |
| Point-in-time recovery | No |
| Shard rebalancing | No |
| Exposure | Inside the Project only |
| `mysql()`, `postgresql()`, `url()`, `s3()` and `remote()` to other hosts | No. See [Load data from MySQL or PostgreSQL](#load-from-mysql-or-postgresql) |
