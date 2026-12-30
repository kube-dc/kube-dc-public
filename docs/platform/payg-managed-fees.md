# Managed-service fees (optional)

A managed service can carry an hourly management fee on top of the resources
it uses. Kube-DC charges that fee from evidence, not from configuration: every
five minutes a census records which managed services the Services hub and
runner have committed, and a fee hour is charged only when thirteen of those
captures agree and show the writers the fee source was enrolled for. A missing
or inconsistent capture leaves the hour uncharged; it never becomes a guess.

Use [the optional billable profile](payg-installation-profile.md) for the full
installation preflight and statement workflow.

Managed-service fees are off by default. They need
[PAYG billing](payg-billing.md) and managed services on the same installation.

## How it is set up

| Step | When | Who | What it does |
|------|------|-----|--------------|
| 1. Prepare the layer | `kube-dc bootstrap init` | CLI | Writes the fee layer, suspended, and pins the census image you run in steps 2 and 4. Nothing runs. |
| 2. Render the scope | Once Services runs | Operator | Reads the running installation and prints the scope lines for `cluster-config.env`. |
| 3. Review and commit | After step 2 | Operator | The committed scope is what the census trusts. Unsuspend the layer and add the metering component: capture starts. |
| 4. Enroll the first fee period | When fees should start | Billing operator | Publishes and activates the fee terms for a period. Fee hours start. |
| 5. Renew on each Services release | Every release | Automatic | When a release moves the hub and runner images, the fee source follows them by itself. |

### 1. Prepare the layer

Pass `--payg-managed-fees` with `--payg` and managed services on:

```bash
kube-dc bootstrap init ... --payg --managed-services=on --payg-managed-fees
```

The scaffold writes `clusters/<name>/payg-managed-fees.yaml`, the Flux
Kustomization of the shared `platform/payg-managed-fee` bundle, with
`suspend: true`, and lists it in `clusters/<name>/kustomization.yaml`. The
bundle holds the census ServiceAccount, its read permissions and the census
scope. The census itself runs inside `kube-dc-metering`. `cluster-config.env`
gets `PAYG_FEE_CENSUS_IMAGE` from the release pins, digest-pinned. Nothing in
the cluster runs that image: you run it to render the scope and to enroll and
activate fee periods. The layer stays suspended because its scope does not
exist yet: Flux does not build a suspended Kustomization, so its unset
variables cannot fail the reconcile.

`--payg-managed-fees` is refused without `--payg` or without managed services.
`--set` of any `PAYG_FEE_SCOPE_*` or other scope key is refused: the scope
describes the running installation, which does not exist at bootstrap.
Override the census image with
`--set PAYG_FEE_CENSUS_IMAGE=repo:tag@sha256:...`. A resume with the flag
adds a missing layer, again suspended.

### 2. Render the scope

The scope names this installation's cluster, namespaces, Services data plane,
the hub and runner Deployments with their digest-pinned images, the Services
cell's public signing keys, and which service families carry a management fee.
Render it from the running installation with the census image and a
kubeconfig that verifies the API server's TLS certificate:

```bash
FEE_CENSUS_IMAGE='REPOSITORY:TAG@sha256:DIGEST'
docker run --rm --read-only --user "$(id -u):$(id -g)" \
  --entrypoint /payg-managed-fee-evidence \
  -v "$HOME/.kube/<name>_config:/kubeconfig:ro" \
  "$FEE_CENSUS_IMAGE" \
  -render-scope -kubeconfig /kubeconfig \
  -data-plane <service-data-plane> \
  -fee-families postgresql,mysql,mariadb,valkey \
  -unpriced-families github-runner
```

Set `FEE_CENSUS_IMAGE` to the exact `PAYG_FEE_CENSUS_IMAGE` pin, including
its repository and digest. Use a self-contained kubeconfig; for a local API
tunnel, make that tunnel reachable from the utility container (for example,
`--network host` on Linux). The user option lets the utility read your mounted
kubeconfig without changing its file permissions. `-data-plane` is the name of the
installation's `ServiceDataPlane` (`kubectl get servicedataplanes`). Choose
`-fee-families` and `-unpriced-families` from the families your price list
covers: a fee family is charged its management fee; an unpriced family is
recognized and carries none. Use `-hub-namespace` if the Services hub does
not run in `kube-dc-services`.

The render reads no Secret and writes nothing. It takes the signing keys from
the trust ConfigMap the hub publishes to the runner, recomputes each key ID
from its key, and refuses when the hub, the `ServiceDataPlane` and the trust
ConfigMap disagree about the cell, the audience, the runner namespace or the
enrolled key, or when a writer image is not pinned by digest. It prints six
lines:

```text
PAYG_FEE_SCOPE_JSON=...
PAYG_FEE_SCOPE_REVISION=...
PAYG_FEE_HUB_NAMESPACE=...
PAYG_FEE_RUNNER_NAMESPACE=...
PAYG_FEE_DATA_PLANE_NAME=...
PAYG_FEE_API_CIDRS=...
```

The render supports a hub and data plane in the same cluster, which is what
the fee bundle connects to. It reads only the cell's current signing key, so
render a scope for a new installation, not to replace the scope of one that
already has fee evidence.

### 3. Review and commit

Read the scope before you commit it: the commit, not the render, decides what
the census trusts. Check the cluster and namespace UIDs, the data plane, the
two writer images (they are the Services release you run), the key ID and the
fee families. Then, in one commit:

1. Add the six lines to `clusters/<name>/cluster-config.env`.
2. Change `suspend: true` to `suspend: false` in
   `clusters/<name>/payg-managed-fees.yaml`.
3. Add the census to `kube-dc-metering`: list these components in
   `clusters/<name>/payg.yaml`, under `spec`, after `path`. If `components`
   already exists, add the entries that are missing.

   ```yaml
   components:
     - ./components/metering-tasks
     - ./components/metering-task-managed-fees
   ```

Push the commit. Flux restarts `kube-dc-metering` with the census and the
writer renewal. From then on its log shows
`payg task slot done task=managed-fee-census` every five minutes. Nothing is
charged yet.

### 4. Enroll the first fee period

Fee hours need an enrolled fee period: the terms (SKUs and their period), a
baseline census, and an activation recorded before the first hour. This is a
reviewed billing step, done with the census image's `-enroll-source` and
`-activate-source` actions by whoever operates billing for the installation.
Then declare the period in `cluster-config.env`:

```text
PAYG_FEE_PAYABLE_ENROLLMENT=sha256:<activated enrollment digest>
```

The settlement worker projects fee hours together with storage hours when the
`payg` layer includes the `settlement-worker` and `settlement-evidence-workers`
components. See
[How PAYG metering and billing works](payg-architecture.md#five-minute-source-evidence).

The writer renewal starts with the declared period. Until then each pass does
nothing.

Each period has an end. The installation's standing settlement authorization
can continue configured sources into the next month. Without source
continuation, enroll and activate the next period before the old one ends.
The payable worker follows successors from the declared root; do not replace
that root for a normal writer renewal.

### 5. Automatic renewal on Services releases

A Services release replaces the hub and runner images, and a fee source only
trusts the writers it was enrolled for. The writer renewal task in
`kube-dc-metering` follows such a release by itself: when the scope's writer pins change
(the release tooling updates them with the image pins), it publishes a successor
for the new writers at the next whole hour at least fifteen minutes ahead and
activates it, after checking the census history since the current source. The
hours between the release and that hour are uncharged.

The renewal runs at minutes 2, 7, …, 57. A pass whose fee source already
follows the running writers logs nothing. Any other outcome is logged as
`payg writer renewal` with `task=managed-fee-writer-renewal` and an
`outcome`:

| Outcome | Meaning |
|---------|---------|
| `waiting` | The new writers are not captured yet, or a capture was still importing. The next pass checks again. |
| `renewed` | A successor for the new writers was published and activated. |
| `activated` | A successor published by an interrupted pass was activated. |
| `recovered` | A publication that missed activation was recovered prospectively; the missed interval stays uncharged. |
| `retirement_pending` | A retirement of the fee source was published; its activation is left to the explicit retirement operation. |
| `retired` | The fee source is retired. Renewal creates no replacement. |

Renewal follows compatible writer image changes and additions of recognized
unpriced families. Existing fee families, SKUs, authority and keys remain
fixed. Removing a family or changing a priced family, SKU or another source
term stops the pass with an error and needs the billing operator. The pass
then logs `payg task attempt failed` on each slot and the `PaygMeterDown`
alert fires after an hour. The affected hours stay uncharged until it is resolved.

## Turning it off

Remove `./components/metering-task-managed-fees` from the components in
`clusters/<name>/payg.yaml`, commit and reconcile the `payg` layer. Keep
`./components/metering-tasks` if another source still uses it. Metering
finishes a running capture and restarts without the census and the writer
renewal; its log no longer shows `task=managed-fee-census`.

Recorded evidence and charged hours stay. Hours without captures are not
charged. The `payg-managed-fees` layer can stay: it holds only the census
account, its permissions and the scope. Customer telemetry and
managed-service workloads continue independently.
