# Container registry

A private OCI registry for your project's images. Kube-DC offers it as the
class `registry` (zot). It stores no password: CI and people sign in with
your organization's short-lived tokens, and Kube-DC keeps the pull Secret of
each listed project fresh. Use it with [Deploy from GitHub](deploy-from-github.md)
or any CI that can sign in to Kube-DC.

Not every provider offers this class. The registry plans appear in your
project's catalog (**Managed services → New service**) where it is available.

| Plan | Shape | Storage | Operations |
|---|---|---|---|
| `registry-development` | One replica, no failover | A volume (10Gi default, up to the plan maximum) | Resize compute, Expand storage |
| `registry-production` | Two members on different nodes | A bucket in your project's object storage | Resize compute, Expand storage (a bucket the registry created) |

There are no backups: images are build artifacts, so rebuild them from source.
There is no management fee: you pay for what the registry uses (see
[Pricing](#pricing)).
In Production each repository is served by one member. While that member
restarts (about 20 seconds) its repositories are briefly unavailable; the
data stays in the bucket.

## Create a registry

Choose a name such as `images`. Avoid `mss-v1-` anywhere in the name.
Kube-DC reserves this text in pull Secret names. A registry named
`mss-v1-team` would create a conflicting pull Secret in every Project
that shares the registry.

In the console: **Managed services → New service → Container registry**, or with
an AI app: *"Create a development container registry named images"*. YAML:

```yaml
apiVersion: services.kube-dc.com/v1alpha1
kind: ManagedService
metadata:
  name: images
  namespace: acme-dev                     # organization acme, project dev
spec:
  classRef: {name: registry}
  planRef: {name: registry-development}   # or registry-production
  placement: {mode: ProviderShared}
  connectivity: {classRef: {name: tenant-native}}
  topology: {instances: 1}                # 2 for registry-production
  deletionPolicy: Delete
  parameters:
    projects: [previews]                  # optional, project names; see below
```

Leave `engineVersion` out to use the plan default. For [retention](#retention),
choose a development plan that offers it. A registry pinned to Zot
2.1.22 or 2.1.23 cannot use retention.

When the registry is Ready, copy the host from its `https` endpoint
in the console. Use that host without `https://` as `KUBE_DC_REGISTRY`
in the examples below. Older registries keep addresses such as
`images-acme-dev.example.com`. New registries on class version 0.6.0
get a unique address starting with `kdc-managed-reg-`. If you replace
a registry, update the address in your workflows and image references.

### Projects and rights

Each project gets the path `<project>/` in the registry. For the
`acme-dev` namespace above, push images under `$KUBE_DC_REGISTRY/dev/`.
The registry always includes its own project. To grant access to more
projects in the same organization, list them in `parameters.projects`.

| Who | Can |
|---|---|
| Admins and developers of a listed project | Push and pull `<project>/…` |
| Every other member of a listed project | Pull `<project>/…` |
| Organization admins | Push and pull every project's path |
| Anyone else, and every path outside `<project>/` | Nothing |

Listing a project grants nothing by itself: only a token that already carries
that project's right gets in.

### A bucket for Production

`registry-production` creates its own bucket `<name>-images` in your project
(billed like any bucket, capped at the registry's storage size). To use a
bucket you already have, name its claim:

```yaml
  parameters:
    bucket: {claimName: my-bucket}   # an ObjectBucketClaim on ceph-bucket
```

The registry marks the bucket with the annotation
`services.kube-dc.com/registry-bucket-owner`. It never deletes a bucket it
did not create; deleting the registry with `Delete` releases it. Only one
registry can use a bucket. Production is offered only where the object store
is available.

## Push

**From GitHub Actions (no stored token).** The machine identity's token is
exchanged for a registry token, then `docker login` uses it. The
[Deploy from GitHub](deploy-from-github.md) page and `connect_repository`
generate this for you (`deploy/registry-login.sh`):

```bash
deploy/registry-login.sh          # needs KUBE_DC_REGISTRY, KUBE_DC_TOKEN_URL,
                                  # KUBE_DC_CLIENT_ID, KUBE_DC_AUDIENCE
docker push "$KUBE_DC_REGISTRY/dev/app:$GITHUB_SHA"
```

Registry tokens live 15 minutes: sign in right before pushing. A token for
the Kubernetes API is refused by the registry, and a registry token is
refused by Kubernetes.

**From your machine.** Open the registry in the console and use **docker
login** in its *Push and pull* card (or the AI tool `registry_login`). It
shows a command valid for 15 minutes:

```bash
echo '<token>' | docker login "$KUBE_DC_REGISTRY" --username kube-dc --password-stdin
```

**Builds on push.** Name the registry in the app's
[Application](applications.md) (`image.registry.managedService`, with
`project` when the registry is in another Project that lists yours) and no
push Secret is needed; see [Deploy from GitHub](deploy-from-github.md).

## Pull

Kube-DC writes the Secret `kdc-registry-<name>` in every listed project,
refreshes it every 5 minutes and adds it to the project's `default`
ServiceAccount. Pods that use the default ServiceAccount and set no
`imagePullSecrets` of their own pull without any change. A pod that sets its
own `imagePullSecrets` replaces the ServiceAccount's, so add
`kdc-registry-<name>` to that list.

## Operations

| Operation | Development | Production |
|---|---|---|
| **Resize compute** (CPU and memory within the plan bounds, 100m–2 CPU and 256Mi–4Gi) | The single replica restarts: a short outage | Per member. The members restart one at a time; while a member restarts (about 20 seconds) the repositories it serves are unavailable, the other member keeps serving its own |
| **Expand storage** (never shrinks) | Grows the volume online, up to 50Gi | Raises the maximum size of the bucket the registry created, up to 500Gi; nothing restarts. A bucket you named keeps the size you give it: change `spec.additionalConfig.maxSize` on your own claim |

Both are in the console (the service's operations) and as `ServiceOperation`
objects. A registry created before these operations existed gets them once the
platform operator adopts the current catalog for it.

## Retention

Retention is optional on development plans that offer it. It requires a
registry created with the plan's supported Zot 2.1.24 image. Older registries
keep their existing engine when the plan changes. For an older registry,
ask your operator about moving to a new registry before enabling retention.
Without a retention rule, every tag is kept.

```yaml
spec:
  parameters:
    retention:
      mode: Preview        # Preview (default) or Delete
      keepDays: 30         # 1 to 3650
      keepNewest: 5        # 0 to 100
      keepTags: ["^v[0-9]", "^release-"]   # optional, regular expressions
```

A tag is kept when it matches `keepTags`, when it was created or its image was pushed or pulled
in the last `keepDays` days, or when it is one of the `keepNewest` most
recently pushed tags of its repository. Every other tag is removed, and an
image is deleted once no tag holds it.

- **Start in Preview.** The registry removes nothing and writes each
  decision to its log (`keep` or `delete`, with the repository and tag). Read
  it with `kubectl -n <project> logs deploy/<registry>` before you switch to
  `Delete`.
  - Preview also pauses the hourly removal of untagged images. A registry
    whose tags are pushed again (CI pushing `latest`) grows faster meanwhile,
    so watch its storage and keep Preview short.
  - The registry counts pulls only from the moment a rule exists. A tag that
    was pulled before but pushed long ago is unknown as used: put tags whose
    pulls matter in `keepTags`, or stay in Preview long enough for their pulls
    to be recorded.
- **Tag age.** A new tag on an old image gets its own creation time.
  Moving an existing tag may leave its original creation time unchanged.
  Tags on the same image share its last pull time. Use `keepTags` for
  tags that must stay, whatever their age.
- **A pull is counted only when the image is downloaded.** A workload whose
  node already has the image does not pull it, so a long-running workload can
  use an image the rule sees as unused. Keep such images with `keepTags`.
- **The count.** `keepNewest` counts only tags that `keepTags` and the
  `kdc-` tags do not already keep. Tags with the same push time are ordered by name.
- **A push during a cleanup.** Rarely, a tag pushed again (CI pushing
  `latest`) at the moment the registry cleans up can be removed right after
  the push. Push it again. Tags in `keepTags` and `kdc-` tags are never
  affected.
- **Applications.** Every image a Kube-DC Application build pushed, or that an
  Application records as a release by digest, keeps a `kdc-` tag the rule
  never removes, so its releases and rollbacks always find their images. An
  Application that runs an image **by tag** (`source.image` with
  `name:tag`) is kept only by your rule: add the tag to `keepTags`, or use a
  digest (`name@sha256:…`). Those
  images are kept until a later version of the platform releases them; the
  rule removes only their older commit tags. Do not delete `kdc-` tags.
- **Untagged images** (an image whose tag was pushed again) are deleted at
  the registry's next cleanup, about hourly, with or without a rule.
- **Production plan.** Not available; a production registry keeps every
  image.

Changing the rule restarts the registry: a short outage.

## Metrics

The console's health tiles show storage, CPU and memory. The **Metrics** tab
has charts from the registry itself: requests per second, server errors
(5xx), image pushes and pulls per second, repositories and image storage.
Production stores images in a bucket, which zot does not measure: its
*Repositories* and *Image storage* charts show no data; the bucket's size is in your object
storage usage. A registry created before metrics existed shows only CPU,
memory and volume until the platform operator adopts the current catalog for
it (the members restart once).

The metrics stay inside the platform: the registry's public address answers
`/metrics` with 404.

## Pricing

No management fee. You pay for the resources the registry uses, at your
project's rates:

| Plan | Charged as |
|---|---|
| Development | CPU and memory of the replica, plus its volume (block storage, by provisioned size) |
| Production | CPU and memory of both members, plus the bucket as object storage, by the bytes it holds (not by its maximum size) |

Each member also runs a small proxy (50m CPU, 64Mi memory) that serves the
public address; it is charged as project CPU and memory. The price preview
when you create a registry shows CPU, memory and (Development) the volume;
it lists the bucket's object storage and the proxy as costs it does not
include.

## Delete

`Delete` removes the registry, its volume or the bucket it created, and the
pull Secrets (and their entries on the `default` ServiceAccounts). `Retain`
keeps the volume or bucket. Confirm a `Delete` with the annotation
`services.kube-dc.com/confirm-delete=<name>`, or in the console.
