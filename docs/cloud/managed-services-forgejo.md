# Forgejo

Forgejo is a self-hosted Git forge: repositories, issues, pull requests and
webhooks. Kube-DC offers it as the class `forgejo` with one plan,
`forgejo-basic`. It runs one Forgejo 11 server with its built-in SQLite
database on a volume in your Project.

Use it for a team's private repositories next to the workloads that build
from them. Read [Limits](#limits) first: it is one server without a standby,
it answers plain HTTP inside your Project only, and its backups are dumps
that you restore by hand.

Not every provider offers this class. The plan appears in your Project's
catalog (**Managed services → New service**) where it is available. It is a
preview plan with no service level agreement.

| Plan | Shape | Starting allocation | Limits |
|---|---|---|---|
| `forgejo-basic` | One server, no failover | 500m CPU, 1Gi memory, 5Gi data volume | 250m to 4 CPU, 512Mi to 8Gi memory, data volume up to 50Gi, five services per Project |

## Create a service

In the console: **Managed services → New service → Forgejo**. Choose the size
and a name, then deploy. No parameter is required. YAML:

```yaml
apiVersion: services.kube-dc.com/v1alpha1
kind: ManagedService
metadata:
  name: forge
  namespace: acme-dev                     # organization acme, project dev
spec:
  classRef: {name: forgejo}
  planRef: {name: forgejo-basic}
  placement: {mode: ProviderShared}
  connectivity: {classRef: {name: tenant-native}}
  topology: {instances: 1}
  storage: {size: 5Gi}
  deletionPolicy: Retain
  parameters:
    appName: Acme Forge                   # optional, see below
```

A new service is usually Ready within a few minutes.

| Parameter | Default | Meaning |
|---|---|---|
| `appName` | `Forgejo` | Site title shown in the web interface. You can change it later |
| `adminEmail` | `kdc-admin@localhost` | E-mail address of the administrator account. Fixed after creation |
| `sshEnabled` | `true` | Serve Git over SSH and publish the `ssh` endpoint. Fixed after creation |
| `backupStorageSize` | Twice the data volume, at most the plan maximum | Size of the volume that receives backups. Fixed after creation |
| `settings` | None | Forgejo settings from the [list below](#settings) |

Where your provider allows it, the plan can also run on one of your Managed
Clusters; see [Run a service on your own cluster](managed-services-tenant-cluster.md).

## Reach it

Forgejo has two endpoints, both inside your Project's network. The console
shows them on the service's Overview.

| Endpoint | Address | Use |
|---|---|---|
| `web` | `http://<name>-web.<project namespace>.svc:3000` | Web interface, Git over HTTP and the API |
| `ssh` | `<name>-ssh.<project namespace>.svc`, port 22 | Git over SSH. Absent when `sshEnabled` is `false` |

- Workloads in the same Project reach both by these names.
- There is no public address and no TLS. The plan does not publish Forgejo
  outside the Project.
- Forgejo builds its links and clone addresses from the `web` and `ssh`
  names above. If you serve it under another address, set
  `server.ROOT_URL` and `server.SSH_DOMAIN` in [settings](#settings).

## Sign in

Kube-DC creates one administrator account, `kdc-admin`, with a generated
password. Self-registration is off, so create the other accounts as that
administrator, or turn registration on in [settings](#settings).

To get the password, deliver the `admin` role to a Secret. The console does
this when you create the service (**Deliver credentials to a Kubernetes
Secret**) and shows it under **Users & access**. YAML:

```yaml
apiVersion: services.kube-dc.com/v1alpha1
kind: ServiceBinding
metadata:
  name: forge-login
  namespace: acme-dev
spec:
  serviceRef:
    name: forge
  serviceUID: <service-uid>
  role: admin
  consumer:
    kind: ServiceAccount
    name: default
    namespace: acme-dev
  delivery:
    secretName: forge-login
```

The delivered Secret has these keys:

| Key | Value |
|---|---|
| `username` | `kdc-admin` |
| `password` | The administrator password |
| `url` | Address of the `web` endpoint |
| `host`, `port` | Host and port of the `web` endpoint |
| `ssh_host`, `ssh_port` | Host and port of the `ssh` endpoint, when SSH is on |

See [Connect applications](managed-services-connect.md) for bindings in
general.

## Settings

`parameters.settings` takes Forgejo `app.ini` settings as `section.KEY`
names with string values. Only the settings in this table are accepted:

| Setting | Accepted values |
|---|---|
| `service.DISABLE_REGISTRATION` | `"true"` (default) or `"false"` |
| `service.REQUIRE_SIGNIN_VIEW` | `"true"` or `"false"` (default) |
| `service.DEFAULT_KEEP_EMAIL_PRIVATE` | `"true"` or `"false"` |
| `repository.DEFAULT_PRIVATE` | `last`, `private` or `public` |
| `repository.ENABLE_PUSH_CREATE_USER` | `"true"` or `"false"` |
| `repository.ENABLE_PUSH_CREATE_ORG` | `"true"` or `"false"` |
| `repository.DEFAULT_BRANCH` | A branch name |
| `server.LANDING_PAGE` | `home`, `explore`, `organizations` or `login` |
| `server.ROOT_URL` | An `http://` or `https://` address |
| `server.SSH_DOMAIN` | A host name |
| `ui.DEFAULT_THEME` | A theme name |
| `ui.SHOW_USER_EMAIL` | `"true"` or `"false"` |
| `ui.EXPLORE_PAGING_NUM` | A number from 1 to 999, as a string |

```yaml
spec:
  parameters:
    settings:
      service.DISABLE_REGISTRATION: "false"
      repository.DEFAULT_BRANCH: main
```

Change them in the console under **Settings**, or edit the manifest. Forgejo
restarts once to apply a change: a short outage.

## Operations

All of these are in the console (the service's actions) and as
`ServiceOperation` objects; see [Service operations](managed-services-operations.md).

| Operation | What it does |
|---|---|
| **Resize** | Changes CPU and memory within the plan limits. The server restarts: a short outage |
| **Expand storage** | Grows the data volume, up to 50Gi. It never shrinks |
| **Back up now** | Writes a dump to the backups volume; see [Backups](#backups) |
| **Rotate credentials** | Sets a new administrator password. Delivered Secrets get the new password; the old one stops working |
| **Update parameters** | Applies [settings](#settings) with one restart |
| **Hibernate** and **Resume** | Stops the server and keeps both volumes; Resume starts it again from them. Nothing answers while it is hibernated |

## Backups

There are no scheduled backups. **Back up now** runs `forgejo dump` and
writes one zip archive with the repositories and the database to a second
volume beside the service, `<name>-backups`. The first backup creates that
volume.

- The archive stays in your Project, on the same storage as the data. It
  does not protect against the loss of that storage. Copy the archives you
  need somewhere else.
- There is no restore operation. To restore, unpack an archive by hand; a
  Forgejo service cannot be created from a backup.
- The console lists each backup under **Backups**, without a restore action.

## Delete

Choose the deletion policy when you create the service; you can change it
in the console before you delete.

| Policy | Result |
|---|---|
| `Retain` | A delete request is refused and the service keeps running: change the policy first, or use **Delete the service with its data** in the console. A service your provider retained is no longer managed; the server, both volumes and the Secrets stay in your Project |
| `SnapshotAndDelete` | Takes a final dump first, then removes the server and the data volume. The backups volume stays, with the final dump |
| `Delete` | Removes the server, the data volume, the backups volume and the Secrets |

Confirm a `Delete` in the console, or with the annotation
`services.kube-dc.com/confirm-delete=<name>`. See
[Delete a service](managed-services-status-deletion.md).

## Pricing

Forgejo has no management fee. You pay for the resources the service holds
in your Project, at your organization's rates: the CPU and memory of the
server and the block storage of its data volume. The first backup creates a
second volume for the dumps, by default twice the size of the data volume
and at most the plan maximum; it is charged as block storage from the moment
it exists. Volumes that remain after the service is gone (the backups volume under
`SnapshotAndDelete`, and both volumes of a service your provider retained)
are charged until they are removed.

## Limits

- **One server.** There is no standby and no automatic failover. If its node
  fails, Forgejo is down until the volume is attached on another node.
- **SQLite.** The database is a file on the data volume. The plan does not
  offer an external database.
- **Inside the Project only**, over plain HTTP and SSH. No public address
  and no TLS.
- **Version.** The plan runs Forgejo 11. `engineVersion` is fixed after
  creation.
- **Storage counts twice.** Capacity is reserved for the data volume and
  the backups volume together, 5Gi and 10Gi by default.
- **Fixed after creation:** `adminEmail`, `sshEnabled`, `backupStorageSize`
  and the storage class.
- **No restore into a new service**, and no point-in-time recovery.
- **Five Forgejo services per Project.**
