# Classes and plans

As a Project member, use this reference to choose a service class, plan, and connectivity class.
Your provider publishes these catalog entries. They define the service, its allowed operations, and how applications reach it.

Each `ManagedService` selects these entries:

| Catalog entry | Field on `ManagedService` | What it decides |
|---------------|---------------------------|-----------------|
| Class (`ManagedServiceClass`) | `spec.classRef.name` | The service family and its contract: the parameter schema, which parameters can change after creation, the operations the family implements, its credential roles and its endpoint names |
| Plan (`ManagedServicePlan`) | `spec.planRef.name` | The provider's versioned offering for a class: engine version, instance, storage and compute bounds, allowed operations and approvals, backups, and entitlements |
| Connectivity class (`ConnectivityClass`) | `spec.connectivity.classRef.name` | How workloads reach the service |

The class, plan, placement and connectivity of a service cannot change after
creation.

## Names to use

Class and plan names come from the provider catalog.
The following names are examples from the standard catalog. Installations that publish the standard shared plans use
`<family>-development` and `<family>-production`, which the console shows as
the Dev and Production tiers. Where your provider offers GitHub Actions
runners, that family has one plan, `github-runner-preview`.

| Family | Class | Standard plans |
|--------|-------|----------------|
| PostgreSQL | `postgresql` | `postgresql-development`, `postgresql-production` |
| MySQL | `mysql` | `mysql-development`, `mysql-production` |
| MariaDB | `mariadb` | `mariadb-development`, `mariadb-production` |
| ClickHouse | `clickhouse` | `clickhouse-development`, `clickhouse-production` |
| Valkey | `valkey` (single node), `valkey-ha` (Sentinel) | `valkey-development`, `valkey-production` |
| Kafka | `kafka` | `kafka-development`, `kafka-production` |
| RabbitMQ | `rabbitmq` | `rabbitmq-development`, `rabbitmq-production` |
| OpenSearch | `opensearch` | `opensearch-development`, `opensearch-production` |
| GitHub Actions runners, where your provider offers them | `github-runner` | `github-runner-preview` |
| Forgejo, where your provider offers it | `forgejo` | `forgejo-basic` |

The standard shared plans use `tenant-native`. It publishes the service
as internal Services inside your Project's network. Workloads in the same
Project connect to them directly. It allocates no public address.

If your provider bills Ceph RBD by measured usage, you can create, resize
or expand storage for `forgejo-basic` and `registry-development` without a
fixed quote. Your organization's compute and storage rates still apply.
Neither plan adds a management fee. The plan's size limits still apply.

The console's creation sheet lists the published plans of a class under
**Advanced · pick a published plan**, and its **or get the YAML for GitOps**
link shows the names it selected.

:::info List the plans offered to your Project
Classes, plans and connectivity classes are cluster-scoped, and no Project role
grants access to them. `kubectl get managedserviceplans` is refused for tenant
identities. Where your provider has enabled service offerings, list the plans
offered to your Project, with their defaults and limits, with
`kubectl get serviceofferings -n <project>`; see
[List available plans](service-offerings.md). Otherwise, ask your provider for
the names to use. Plan names and plan contents can differ between Kube-DC
installations.
:::

## What a plan decides

A plan is revisioned, and its values differ between installations. The following tables list the plan fields that decide what your service may do. Where a
feature depends on a field, your plan must allow it before you can use it. Ask
your provider for the current values of your plan, or read the plan's
[service offering](service-offerings.md#read-an-offering), which shows many of
these values.

### Engine version

| Plan field | Effect |
|------------|--------|
| `engineVersion` | The engine version of the plan. The standard plans pin a full release, such as PostgreSQL `17.11` or MySQL `8.4.10`. If you set `spec.engineVersion`, it must be a full release that the plan entitles. Omit it to take the plan's version |
| `allowedImages` | The exact engine images that `MinorUpgrade` and `MajorUpgrade` operations may move to |

### Instances

| Plan field | Effect |
|------------|--------|
| `topology.minInstances`, `topology.maxInstances` | The range allowed for `spec.topology.instances` and for `Scale` operations |
| `topology.defaultInstances` | The instance count when you omit `spec.topology.instances` |
| `topology.minShards`, `topology.maxShards`, `topology.defaultShards`, `topology.minReplicasPerShard`, `topology.maxReplicasPerShard`, `topology.defaultReplicasPerShard` | The shard shape of a sharded family (ClickHouse), used with `spec.topology.shards` and `spec.topology.replicasPerShard` instead of `instances`. A plan declares exactly one of the two shapes |
| `topology.ha` | Declares a high-availability topology. The family defines member, quorum, and failover requirements |
| `maxInstancesPerProject` | How many services on this plan one Project may have. `0` means no limit. A service offering shows it as `limits.servicesPerProject` |

### Storage

| Plan field | Effect |
|------------|--------|
| `capacity.storage` | The data volume size per instance when you omit `spec.storage.size` |
| `capacity.maxStorage` | The largest size allowed at creation and for `ExpandStorage` |
| `capacity.storageRole` | A storage role, such as `database` or `database-ha`. The provider maps each role to a storage class. Omit `spec.storage.class` on a plan with a storage role: a set value is refused. A plan sets either a storage role or storage classes, never both |
| `capacity.storageClass` | On a plan without a storage role: the storage class used when you omit `spec.storage.class` |
| `capacity.allowedStorageClasses` | On a plan without a storage role: other storage classes you may select at creation. Empty means only the default |
| `capacity.storageAllocationMode` | `Volume` (the default) resizes the data volume on `ExpandStorage`. On node-local storage, `UnrestrictedLocal` records a larger allocation and leaves the volume size unchanged |

### Compute

| Plan field | Effect |
|------------|--------|
| `capacity.cpu`, `capacity.memory` | The CPU and memory per instance when you omit `spec.compute.cpu` or `spec.compute.memory` |
| `capacity.computeBounds` | `minCPU`, `maxCPU`, `minMemory` and `maxMemory`. When absent, the plan is fixed-size and only the default values are accepted |
| `capacity.allocationProtocol` | Must be `v1` for `Resize` and `RestoreInPlace` operations |

### Operations and approval

| Plan field | Effect |
|------------|--------|
| `operations.allowed` | The `ServiceOperation` types you may request. Other types are refused with reason `PlanNotEntitled` |
| `operations.autoApprove` | Allowed types that run without approval. Any other allowed type waits in phase `AwaitingApproval` until the provider approves it |
| `maintenance` | The recurring maintenance window used by operations that set `execution.window: NextPlanWindow`. Without a window, such operations are refused |

You cannot approve your own operations. A `ServiceCredentialPolicy` does not
bypass approval either: its scheduled rotations wait for approval when the plan
does not auto-approve `RotateCredentials`.

### Credentials

| Plan field | Effect |
|------------|--------|
| `credentials.allowExistingUsers` | Allows a `ServiceCredentialPolicy` to manage the password of an existing SQL login that a database administrator created |
| `credentials.allowBreakGlass` | Allows `parameters.breakGlass.enableSuperuserAccess`, which provides emergency `postgres` superuser access |

### Exposure

Internal access through `tenant-native` needs no exposure entitlement.

| Plan field | Effect |
|------------|--------|
| `exposure.gateway` | Allows `parameters.expose.type: gateway`, the PostgreSQL direct-TLS Gateway. See [External access](postgresql-external-access.md) |

Ask your provider which other external access options, if any, your plan
offers.

### Backups

| Plan field | Effect |
|------------|--------|
| `backup.enabled` | Enables the family's backup mechanism. Continuous WAL archiving applies to PostgreSQL, not every family |
| `backup.schedule`, `backup.retentionDays` | The schedule and retention a service inherits when it does not set its own |
| `backup.minRetentionDays`, `backup.maxRetentionDays` | The range allowed for `parameters.backup.retentionDays`. The defaults are 1 and 365 days |
| `backup.minScheduleIntervalMinutes` | The minimum spacing allowed between scheduled backups in `parameters.backup.schedule`. The default is 60 minutes |
| `backup.pitr` | Whether the plan advertises point-in-time recovery within the retention window |
| `backup.objectStoreSource` | Where backups are written: a provider-managed object store (`Plane`), or your Project's own object storage bucket (`ProjectBucketClaim`) |
| `backup.allowedCustomEndpoints` | The object storage endpoints a service may use for its own backup store (`parameters.backup.store`). Empty means custom stores are not allowed |

### Other plan fields

| Plan field | Effect |
|------------|--------|
| `allowedPlacementModes` | The placement modes a service may request |
| `allowedConnectivityClasses` | The connectivity classes a service may request |
| `allowedDeletionPolicies` | The `deletionPolicy` values a service may set |
| `support.tier`, `support.responsibilityText` | The support tier and the provider's statement of responsibilities for the plan |
| `disabled` | A disabled plan accepts no new services |

## How a refusal appears

When your manifest asks for something the plan does not allow, the request is
recorded and then refused in status:

| Resource | Where to look | Typical reasons |
|----------|---------------|-----------------|
| `ManagedService` | `Accepted` condition is `False`; `status.phase` is `Rejected` if the service has not been placed yet | `PlanNotEntitled`, `PlanQuotaExceeded`, `ParameterSchemaRejected` |
| `ServiceOperation` | `status.phase` is `Rejected` | `PlanNotEntitled`, with a message such as `plan <plan> does not allow <operation type>` |
| `ServiceOperation` | `status.phase` is `AwaitingApproval` | `ApprovalRequired`: the plan requires provider approval |

See [Common refusals](managed-services-status.md#common-refusals) for
the full list.

## When the catalog changes

A service keeps the class and plan revisions it was created with. When the
provider changes the catalog, a running service does not move automatically:
its `CatalogPinned` condition turns `False` with reason
`CatalogRevisionChanged`, and it keeps running on its pinned revisions until
the provider moves it to the new ones. Ask your provider if you need a newer
plan revision for an existing service.
