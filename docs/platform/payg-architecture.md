# How PAYG metering and billing works

import {
  PaygInvoiceLifecycleDiagram,
  PaygMeterHourDecisionDiagram,
  PaygMinuteSegmentsDiagram,
  PaygMonthCloseDiagram,
  PaygPipelineDiagram,
  PaygSourceHourDiagram,
  PaygWorkloadsDiagram,
} from '@site/src/components/Diagram/PaygDiagrams';

This page is for platform operators who run pay-as-you-go (PAYG) billing on a
Kube-DC installation. It explains the whole path: how usage is sampled, how
each UTC hour is proven, how hours are priced, and how a monthly statement
becomes a paid invoice. It also lists every workload that takes part.

To turn PAYG on, read [PAYG billing (optional)](payg-billing.md). To select
sources and run the first statement, read
[the billable PAYG profile](payg-installation-profile.md).

<PaygPipelineDiagram />

## Design rules

These rules hold for every product and every source:

- **Evidence, not configuration, creates a charge.** A price on the rate card
  does not bill anything by itself. Each charged quantity points to retained
  usage rows and the evidence behind them.
- **The hour is the unit of proof.** PAYG proves usage one UTC hour at a time,
  during the month, while the evidence is fresh. Month-end processing reuses
  those hours instead of re-reading the whole month.
- **Unknown is never zero.** A missed sample is a recorded gap, not zero usage.
  A gap makes the affected meter-hour free. It never becomes a guessed
  quantity.
- **Errors are not gaps.** Corrupt evidence, contradictions that no
  documented rule explains, an unpriced product or an invalid source authority
  stop the statement. They are never turned into free hours or zero usage.
  The few known, harmless disagreements, such as a bucket created between two
  reads of the same boundary, have a written rule that makes the hour free
  for every tenant. They are listed under each source below.
- **Nothing is rewritten.** Usage rows, rate-card revisions, sealed decisions,
  finalized statements and approvals are immutable. A correction is a new,
  typed record.
- **Billing stays outside the write path.** Customer workloads, log writes and
  metric writes never call or wait for PAYG, its database or the payment
  provider. If billing stops, tenants keep running and the affected hours are
  free.

## Components

<PaygWorkloadsDiagram />

All PAYG workloads run in the `monitoring` namespace. They are deployed by the
optional `platform/payg` Fleet bundle and the source bundles that an
installation selects.

| Component | Kind | Responsibility |
| --- | --- | --- |
| `kube-dc-metering` | Deployment, one replica | Minute collector, producer API, billing API, journal rollups, budget evaluation and the Stripe exporter. It also runs the five-minute storage captures and fee censuses, and the fee writer renewals. |
| `kube-dc-settlement-worker` | Deployment, one replica | Runs `/payg-statement schedule`: opens monthly periods, prepares closed hours, and seals, closes and finalizes due periods. It also proves each closed source hour and projects it into usage rows. |
| Backup captures | CronJobs | Capture backup custody every five minutes. Diagnostic; they create no charges. |
| Stock telemetry | CronJobs | Read Loki and Mimir usage for the previous hour, once per hour. |
| Evidence upkeep | CronJobs | Move finished evidence to the archive and expire unreferenced raw data. |
| Metering database | PostgreSQL database | Usage journal, evidence, proofs, decisions, statements and approvals. |
| Backend and consoles | Kube-DC chart | Tenant estimates, invoices and payment method; admin rate cards, policies and settlement periods. |

The [jobs reference](#jobs-reference) lists each scheduled task and CronJob with its schedule.

The metering database uses its own role and verified TLS. By default it shares
the installation's PostgreSQL cluster. A large installation can select a
dedicated cluster. Each workload uses its own small connection pool.

## What is measured

Each priced product on the rate card names one meter. The meter decides which
source measures it and how. The following table shows the products of a
typical card.

| Product family | Example SKUs | Measured from | Measurement |
| --- | --- | --- | --- |
| Compute | `compute.standard.cpu`, `compute.standard.memory` | Minute collector | Kubelet-admitted effective requests of running Pods, including the Pods that run virtual machines. Pod overhead is not charged. |
| Public IPv4 | `network.ipv4` | Minute collector | Each public address held by an `EIp`, from allocation until release. |
| Local-path disks | `storage.block.local_path` | Minute collector | Provisioned capacity of local-path volumes. |
| Ceph block storage | `storage.block.ceph_rbd` | RBD capture | Provisioned size of each RBD image, at five-minute boundaries. |
| Ceph block snapshots | `storage.block.ceph_rbd_snapshot` | Snapshot sampler | Bytes each `VolumeSnapshot` alone holds in Ceph, sampled hourly. Only on installations with an enrolled snapshot source. |
| Object storage | `storage.object.current` | RGW capture | All stored bytes of a bucket, at five-minute boundaries. |
| Backups | `storage.backup.base`, `.incremental`, `.wal`, `.replica` | RGW capture and archive registrations | Bytes in registered backup archive roots, at five-minute boundaries. |
| Managed-service fees | `service.<family>.<tier>.management` | Fee census | Service-seconds of one logical managed service. |
| Managed Kubernetes fees | `service.kubernetes.standard.management`, `service.kubernetes.ha.management` | Fee census | Service-seconds of one managed control plane. |
| Metrics | `metrics.active_series` | Stock telemetry | Active series per tenant on a five-minute grid. |
| Logs | `logs.compressed_writes` | Stock telemetry | Bytes of successfully stored, compressed log chunks. |

A product without a qualified source stays disabled on the card. It is listed
but cannot create charges. Prices are quoted per hour, per GiB, or per 730
hours, which is a quote basis for one month. Calendar months can be longer or
shorter; the exact quantity is always charged.

## Minute collection

The minute collector in `kube-dc-metering` measures compute, public IPv4 and
local-path disks.

<PaygMinuteSegmentsDiagram />

Every minute, the collector does the following:

1. Lists Organizations, Projects, Namespaces and the priced resources from the
   Kubernetes API.
2. Reads resource requests and Pod phase from kube-state-metrics through
   Prometheus. A query result older than 90 seconds counts as missing.
3. Evaluates one minute for every participating organization, in memory.
4. Extends or closes **hour segments**. A segment is a run of identical minutes
   of one component: one resource, meter, owner, price revision and quantity.
   A segment never crosses a UTC hour boundary. A change, a missed minute, or
   the end of the hour closes it.

Every five minutes, at each hour boundary and on shutdown, the collector runs
one **tick transaction** per organization. The transaction checks the writer
fence, inserts the closed segments into the usage journal, replaces the
organization's checkpoint of open segments, and writes the coverage of
completed hours.

Coverage is a 60-bit map of observed minutes per organization, meter family
and hour. When an hour is fully covered, the collector writes an hourly
**collector receipt**. Settlement reads these receipts instead of the
individual segments.

The collector has one writer. It holds a database lock for its lifetime, and a
stale writer cannot insert anything. After a restart, the collector resumes
from its checkpoints. The minute of the restart has no previous sample, so it
is a recorded gap.

By default, only organizations on a PAYG policy are collected.

## Five-minute source evidence

Ceph storage and managed-service fees are proven from five-minute captures.
Stock telemetry uses the same five-minute grid.

<PaygSourceHourDiagram />

A capture task in `kube-dc-metering` runs at every five-minute boundary and
retains the exact capture. A capture that fails is retried within its
five-minute slot. After the hour closes, two passes of the settlement worker
build on those captures:

- The **hour proof** pass (`prepare-live-source-hours`) revalidates each
  physical source for the latest closed hours. It writes one proof per source
  and hour.
- The **payable projector** pass (`collect-live-native-hours`) projects proven
  hours into usage rows. It covers RBD, object storage, backups and both fee
  families.

Both passes wait four minutes after the hour ends, then process the latest two
closed hours. They never accept explicit date ranges, so they need no monthly
reconfiguration. The projector attempts at most one expensive hour per
physical store in each pass. Hours that are already projected are skipped, so
a retry is safe and an older hour catches up on the next pass.

The projector also spends part of each pass on **recovery**. It walks the
older hours of every open period that still lack a projection or a free-hour
decision, in rotation, and gives the hour where a statement is waiting a
regular extra turn. An hour that failed because evidence arrived late, or
because a later release learned to classify it, is picked up again without
operator action.

An hour is proven only when all thirteen boundaries are present and every
quantity has a reconciled payer. A missing, late or conflicting sample leaves
the hour incomplete. Ceph block storage and object storage capacity are the
exceptions: they can bridge missed boundaries at the lower neighbour (see
below).

### Ceph block storage

The RBD census task in `kube-dc-metering` reads the Ceph pools and RBD images every five minutes,
together with the PersistentVolumes, PersistentVolumeClaims, Namespaces,
Projects and Organizations that own them. It runs its Ceph commands only in
the dedicated `kube-dc-payg-ceph-tools` StatefulSet. It verifies the identity
of that pod before and after each read.

When a new customer image appears, the capture adopts it. Adoption checks the
CSI reservation, the volume and claim UIDs, the Namespace, Project and
Organization chain, and the StorageClass. It then records a payer binding and a
class binding. These bindings outlive the claim, so a retained volume stays
attributed to its payer.

An image without a payer is an **unattributed gap**. That image is charged to
nobody, and the rest of the hour is billed. For every hour, the observed
capacity equals paid plus platform plus pending plus unattributed capacity.
The payable projector reports unattributed capacity in three classes:

| Class | Typical images | Charged today |
| --- | --- | --- |
| No claim | Images with no PersistentVolume: the RBD images behind `VolumeSnapshot` objects (`csi-snap-*`) and orphaned images | No. With an enrolled snapshot source, snapshots are billed by their own source (below), not as head capacity. |
| Catalog | Golden images and their volumes in the platform image catalog namespaces | No. This is platform cost. From v5, namespaces listed in `PAYG_RBD_PLATFORM_NAMESPACE_UIDS` get an automatic platform cost binding per image, and those images count as platform capacity from the next hour. |
| Unpaid claim | A claimed volume whose Project or Organization has no payer for the hour | No, until the payer is resolved. |

A **measurement gap** is different: the capture missed a five-minute
boundary. The projector **bridges** missed boundaries at the lower neighbour.
For hours from 2026-12-09 22:00 UTC (hour document
`rbd-enrolled-head-hour.v6`), it bridges any run of up to six consecutive
missed boundaries (30 minutes), as long as an observed capture exists on both
sides of the run. A run may cross the hour line; an hour whose run is still
open waits for the next capture, at most until the run could no longer be
bridged, and is then decided. Earlier hours keep the previous rule: single
missed boundaries, never two next to each other, at most two per hour.

A bridged boundary charges each image the smaller of its two neighbouring
sizes, and only when the image kept its name, CSI reservation and
PersistentVolume across both. Otherwise that image gets nothing for the
missed boundaries. This is a lower bound: a bridged hour never charges more
than was measured. The hour records the bridged boundaries and both
neighbour captures. Once an hour has bridged a run, a capture for one of its
boundaries that arrives later is refused, so the decision cannot change.

An hour with a run longer than six boundaries cannot be proven and is free
for every tenant. A boundary sample is shared by two hours (it ends one and
starts the next), so one long run can affect two hours. Gaps are expected to
be rare: the census would have to fail for more than half an hour. The
metering scheduler logs `payg task run beyond bridge` at the seventh missed
slot in a row, which raises `PaygStorageCensusBeyondBridge`; read the RBD
census task lines in the `kube-dc-metering` log.

Exclusive object storage (RGW) hours use the same rule for hours from
2026-12-10 02:00 UTC (hour document `backup-exclusive-capacity-hour.v2`):
per bucket, at the lower of its stored bytes at the two neighbours, and only
for a bucket with the same identity, owner and payer at both. Earlier hours
need all thirteen boundaries.

From v5, a **disputed image** is a volume whose claim changed in a way that
breaks the proof of who pays: the claim moved to another Namespace, the
PersistentVolume was replaced, or the claim could not be proven. Before v5
such a change refused the whole hour for everyone. Now only that image is
excluded for the hour, charged to nobody and listed in
`billing.rbd_disputed_capacity`. Everything else is billed. A change of the
Namespace's Project or Organization annotation alone keeps the payer when
the Namespace UID is unchanged; the hour records it as namespace drift.
Observed capacity then equals paid plus platform plus pending plus
unattributed plus disputed capacity.

### Snapshots

An installation can enroll a snapshot source (contract
`native-rbd-snapshot-payable.v1`) through a manifest cutover from a future
whole hour. The hourly snapshot sampler then measures the bytes each CSI
snapshot alone holds in Ceph and records one sample per hour, at a fixed
minute offset away from the five-minute census boundaries.

- **Who pays.** A snapshot image is adopted to the Project of its
  `VolumeSnapshot` namespace from the next whole hour, and never moves to
  another payer.
- **What an hour costs.** It is charged from the samples on both sides of
  each part of the hour, at the smaller of the two. A part is charged only when
  both samples show the same live `VolumeSnapshot` in the adopted namespace.
- **What is never charged.** A missing sample, a snapshot whose
  `VolumeSnapshot` is gone (for example a `Retain` content), a snapshot being
  deleted, and snapshots in platform or non-Project namespaces are recorded as
  platform capacity. So is an hour whose Organization's rate card does not
  price `storage.block.ceph_rbd_snapshot` for the whole hour.
- **Missing samples.** Every hour the source manifest declares is projected,
  as zero when nothing is proven. A missing sample never holds a statement.
- **Enabling it.** The producer, the enrollment, the manifest cutover and a
  card revision whose snapshot rate starts at the same first hour (never
  earlier) all come before that hour. Next month's source manifest is
  published seven days before the month; in those last seven days, the first
  hour must be in next month.
- **Stopping it.** Removing `cluster` from the sampler config stops
  measuring; hours then charge nothing. Revoking the snapshot producer is
  permanent: every hour not yet projected is recorded with no charge, and the
  source cannot charge again.

Snapshots appear as their own statement line, `storage.block.ceph_rbd_snapshot`,
priced by the rate card.

### Object storage and backups

The RGW census task in `kube-dc-metering` reads the population of every RGW bucket at each
boundary, using the same toolbox pattern. The S3 inventory producer,
`kube-dc-s3-producer`, independently records which ObjectBucketClaim,
Project or Organization owns each bucket. The collector also records its own
witnesses of claims and object-store users.

Backups are a subset of object storage. The managed-services hub registers
each backup archive namespace with the billing API. At each boundary, the
bytes under a registered archive root move from generic object storage to the
matching backup SKU. Customer and platform shares must add up to the observed
total. A registration is permanent, so a backup keeps its payer after the
service is deleted.

`kube-dc-s3-hourly-audit` runs at minute five of each hour. It certifies the
previous sampled hour and writes a non-billable preview. The payable projector
writes the charged quantities.

When an object-storage hour cannot be certified, the projector classifies it
automatically. These outcomes make the hour free for every tenant of the
store. Each one is recorded with its evidence, and the statement shows its
reason:

| Reason on the statement | When |
| --- | --- |
| S3/archive sample coverage incomplete | A boundary capture or an ownership witness is missing. |
| S3/archive ownership unverifiable under the automatic exclusion policy | A bucket's owner changed or became unknown inside the hour, for example while a Project was deleted, in an hour that is also missing evidence (see disputed buckets below). |
| S3/archive bucket population changed inside the hour | A bucket was created or deleted between the RGW census read and the S3 inventory read of the same boundary, so the two disagree on whether it exists. The record names the buckets. |
| owner-approved unprojected source hour | The S3 inventory itself reported an unstable bucket population while it listed. The worker records this exclusion automatically, as actor `kube-dc:automatic-s3-population-change.v1`. An operator's explicit exclusion of any source hour shows the same reason with its own decision digest. |

A **disputed bucket** is a bucket whose owner, claim or attribution changed
or became unknown inside the hour (hour document
`backup-exclusive-capacity-hour.v3`). Only that bucket is free for the hour:
its capacity is platform capacity, charged to nobody, and every other bucket
of the store is billed. Archive copies inside a disputed bucket keep the payer
of their registration. The hour records each disputed bucket with its owner,
reason and byte-seconds, and operators can read them in the view
`billing.rgw_disputed_buckets`. A finding that names no bucket, a missing
capture, or a contradiction still applies to the whole hour, as in the table
above. One missed minute of the collector's claim or owner witnesses is
bridged when the readings on both sides are equal; two missed minutes in a row,
or a change across the missed minute, are not.

The settlement worker's `collect-live-native-hours` lines summarise the last
day under `s3Recent`. Besides the gap counters, `disputedBucketHours` counts
projected hours with at least one disputed bucket and `disputedBuckets` the
disputed buckets they hold. Disputed buckets are not measurement gaps and
raise no alert.

Population changes are accepted only when they look like a real create or
delete: each source's view of the bucket is one unbroken run inside the hour
and the two differ at one boundary, or one source saw a short-lived bucket
once and the other never did. A bucket that one source drops for a boundary in
the middle of its life, or reports for several boundaries while the other never
does, is a contradiction. That hour stays blocked until an operator decides
it, and is never freed or charged by guesswork.

### Managed-service and Kubernetes fees

A managed service carries one fixed management fee, prorated by service-time.
Replicas, Pod sizes and storage do not multiply it. The service's dedicated
CPU, memory and storage are charged separately as ordinary resources.

The Services hub and runner, and the Kubernetes control-plane manager, write
signed, immutable lifecycle records for each service. The fee census tasks in
`kube-dc-metering` capture those records every five minutes. A fee hour needs all thirteen
captures, a baseline from before the hour, and a fee enrollment that was
activated before the hour started. The enrollment pins the writers it trusts.
When a release replaces the writers, the writer-renewal task activates a
successor at the next whole hour, and the hours in between are free.

The hour in which the old writer hands its records to the new one is free as
well. It is closed by the next census in which the successor writer is stable,
so it never waits for another restart. A fee record written while a census is
still reading belongs to that census window and does not break the chain.

For setup, read [managed-service fees](payg-managed-fees.md).

## Stock telemetry

Logs and metrics are measured from stock, unmodified Loki and Mimir. Nothing
in the log or metric write path calls billing.

At minute five of each hour, `kube-dc-stock-mimir-shadow` and
`kube-dc-stock-loki-shadow` read the previous hour from Prometheus on the
same 13-point, five-minute grid:

- **Metrics:** `cortex_ingester_active_series`, per tenant. The quantity is
  series-seconds, divided by the replication factor.
- **Logs:** the increase of `loki_ingester_chunk_stored_bytes_total`, per
  tenant. Successful recovery rewrites count as writes.

The workers also check scrape freshness, `up`, process restarts, ring
membership, build information and, for Mimir, the replication factor. A
restart, a ring change or a missing point makes the hour unknown for that
backend.

Only tenants named `namespace-<Namespace UID>` select a customer. The
Namespace UID is matched to its organization and Project for the whole hour.
Platform tenants and Namespace names never select a payer. Each run writes
unpriced hourly receipts and, for organizations on a PAYG policy, the payable
projection.

## Producers and the usage journal

The usage journal is the single, append-only record of priced usage. It is
partitioned by month. The minute collector writes segments into it directly.
Every other source writes as a registered **producer**.

- **Declaration.** The installation declares its trusted producers in
  `PAYG_DECLARED_PRODUCERS`. Each entry binds a producer ID to one identity,
  its meters and its scope. Changing a declaration opens a new epoch.
- **Delivery.** An external producer posts numbered batches with its Kubernetes
  ServiceAccount token. The receiver checks the token, the identity, the scope,
  the open epoch and the sequence in one transaction. It acknowledges only
  after commit. A skipped sequence is recorded as a hole.
- **Internal projectors.** RBD, object storage, backup, fee and telemetry
  projections write under reserved internal identities. These meters cannot
  be delivered through the producer API.
- **Refusals.** A refused batch stays in the producer's spool. Evidence that
  ages out of the spool is reported as a gap before it is dropped.

## Attribution

Each usage row belongs to one organization and, where it applies, one Project.
The collector records ownership intervals as it observes Namespaces, Projects
and Organizations. Sources resolve their payer from those intervals and from
their own retained bindings, never from names alone.

Missing ownership is a gap. Two contradictory owners for the same hour are an
error that blocks the statement.

## The meter-hour rule

Usage is charged in decisions of one organization, one meter and one UTC hour,
across all Projects, resources and sources.

<PaygMeterHourDecisionDiagram />

| Outcome | When | Effect |
| --- | --- | --- |
| Paid | Every required source for the meter-hour is complete and reconciled. | The hour is rated at the exact rate-card price. |
| Free | A typed measurement gap exists. | The whole meter-hour is free, including any observed part. The statement lists it with its reason. |
| Blocked | Contradictory or corrupt evidence, an unpriced product, an invalid source authority, or a database or transport failure. | The period cannot finalize until an operator resolves the error. |

Free meter-hours are enabled per settlement policy, as the `free-meter-hours.v1`
rule. Decisions are sealed once, after the period's completeness cutoff.
Evidence that arrives later cannot turn a free hour into a charge or a positive
correction.

## Rate cards and money

A rate card has immutable, published revisions. Each organization's billing
policy names one revision. Changing a price means publishing a new revision
and moving organizations to it at a future boundary.

- **Pricing context.** A minute is priced by the policy and card revision in
  force at its start. A change effective at 10:17:30 applies from the minute
  that starts at 10:18. A segment never spans two revisions, and retroactive
  changes are refused.
- **Units.** Each rate has a price unit and a conversion from the meter's base
  unit. For example, CPU is metered in vCPU-seconds and priced per vCPU-hour,
  which is 3,600 vCPU-seconds.
- **Precision.** Rating uses exact rational arithmetic. Each figure on a line
  is rounded once, half-up, to 12 decimal places.
- **Cents.** The statement total stays exact until export. The exporter rounds
  the net total once to the currency's minor unit, half away from zero, then
  spreads the cents across lines by largest remainder, so the lines add up
  exactly. The JSON and CSV files use the same rule.
- **Credits.** Amounts are never negative. A credit is a typed correction.

## Monthly settlement

A settlement period covers one organization for one UTC calendar month. The
settlement worker, `kube-dc-settlement-worker`, runs every minute, and runs
back to back while it makes progress.

<PaygMonthCloseDiagram />

Each pass has these phases, each with its own time budget:

1. **Opening.** Opens the current month's period for every account the standing
   policy covers, and catches up the previous month after a missed pass.
2. **Due.** Seals, closes and finalizes periods whose cutoff has passed.
3. **Source continuation.** In the last seven days of the month, continues the
   configured source enrollments into the next month.
4. **Preparation.** For each open period, prepares the latest closed hour and
   one older slice. It verifies telemetry, writes collector receipts and
   prepares the shared source proofs. Preparation never rates or seals.

### Completeness cutoff

The cutoff is the end of the month plus `PAYG_SETTLEMENT_CUTOFF`. The bundle's
default is `1h`, and the qualified paid profile uses `2h`. Evidence that
arrives before the cutoff counts. An operator can extend the cutoff of an
open period with an append-only extension that keeps the original deadline on
record.

### Automation policy

`PAYG_SETTLEMENT_AUTOMATION` is the standing authorization for automatic
settlement. It is a JSON object:

```json
{
  "version": "settlement-automation.v1",
  "scope": "billable-accounts",
  "effectiveFrom": "2026-01-01T00:00:00Z",
  "freeMeterHours": true,
  "finalize": true,
  "continueSources": true,
  "earliestMonth": "2026-01"
}
```

`freeMeterHours` applies the meter-hour rule. `finalize` lets the worker
freeze statements. `continueSources` lets it carry source enrollments into the
next month. Approval is a separate act, described in
[Statements, approval and invoices](#statements-approval-and-invoices).

### What happens after the cutoff

Because hours are prepared during the month, the work after the cutoff is
bounded:

1. The worker classifies the month in two-hour slices. Each slice commits on
   its own, so a restart resumes where it stopped.
2. It re-checks free decisions and paid hours whose evidence changed since
   preparation.
3. It seals the plan and writes every paid or free decision in one statement.
4. **Close** rates the paid hours against the sealed plan. Rated lines keep
   pointers to their journal rows. Clean hours reuse the hourly rollups; only
   changed or partial hours read the raw journal.
5. **Finalize** rechecks the evidence pointers and freezes the total. The
   period then has an immutable statement key.

A period whose meters all come from the minute collector seals directly from
the hourly collector receipts.

### Period states

| State | Meaning |
| --- | --- |
| `open` | The month is collecting and preparing. |
| `closing` | Rating found gaps or unpriced components to resolve. |
| `validated` | Rated with no open gaps or unpriced components. |
| `finalized` | Frozen. Only export, acknowledgement or failure can follow. |
| `exported` | An invoice or export was created for the approved statement. |
| `acknowledged` | The payment provider confirmed the invoice. |
| `failed` | The period could not complete and needs an operator. |

## Statements, approval and invoices

<PaygInvoiceLifecycleDiagram />

A finalized statement contains its lines (SKU, meter, quantity, unit price,
amount, rate and policy revisions), Project and service attribution,
adjustments, free meter-hours with their reasons, and a money block with the
minor-unit total.

### Approval

Approval names the exact statement key, so a changed statement cannot be
approved by mistake. An immutable snapshot of the statement is saved with the
approval. The snapshot stays available after the raw evidence is archived.

There are two approval paths:

- **Finance approval.** A platform administrator reviews and approves the
  statement under **Settlement periods** in the admin console.
- **Automatic issuance.** With the optional `automatic-stripe-issuance`
  component, the exporter approves a statement automatically when the payer is
  enrolled for recurring billing, the period starts at or after
  `PAYG_EXPORT_AUTO_ISSUE_FROM`, the worker finalized the period after its
  cutoff, and the period has no corrections.

### Export

An approved statement leaves Kube-DC in one of two ways:

- **JSON or CSV file.** Download it from the admin console or with
  `/payg-statement approved-export`. Import it into an existing billing system
  and deduplicate on the statement key. A download does not record delivery.
- **Stripe invoice.** With `PAYG_EXPORT_PROVIDER=stripe`, the exporter in
  `kube-dc-metering` runs every ten minutes. It records its intent, looks for
  an existing invoice with the same statement key, and otherwise creates one
  invoice item per line, checks the total, and finalizes the invoice. Its
  idempotency key and a per-period lock prevent duplicates.

`PAYG_EXPORT_ORGANIZATION_UIDS` and `PAYG_EXPORT_APPROVED_AFTER` limit which
approvals can create invoices. `PAYG_EXPORT_CREATION_PAUSED=T` stops new
invoices while existing ones keep reconciling.

### Reconciliation and payment

The exporter re-reads every exported invoice from Stripe. Signed Stripe
webhooks reach the backend and are forwarded to the billing API as a faster
path. The billing API always re-reads the invoice and applies each event once.

- When the invoice is open, the period becomes `acknowledged`.
- When the invoice is paid, the payment state updates.
- When an invoice becomes uncollectible, a **payment hold** stops the
  organization from growing. Running workloads continue. The hold is released
  when no invoice of the organization is open or uncollectible.

Tenants see issued invoices, their payment status and the payment method under
**Manage organization > Billing & quotas**.

## Evidence retention

Every charged quantity can be traced from its rated line to journal rows,
sealed decisions, source proofs and retained originals.

- **Hot evidence** stays in PostgreSQL while a period can still change.
- **Archive.** With the optional `hot-archive` component,
  `kube-dc-payg-hot-maintenance` moves the bodies of financially finished
  evidence to two encrypted copies in object storage. A scope must be at least
  30 days old, financially complete, verified in both copies and free of
  holds. Copies use object lock and server-side KMS encryption, and are kept
  for at least seven years. Raw capture data that the seven-day expiry
  deletes (RGW population and index originals, object-UID census ticks) is
  not archived. An active hold on an older archive plan of that data still
  keeps its rows until the hold is released.
- **Raw data expiry.** `kube-dc-payg-shared-gc` expires raw capture data
  after seven days unless a proof, projection or decision still references it.
  It collects unreferenced shared chunks at most once a day.

A missing or corrupt copy is reported as unavailable. It never becomes free
usage or zero.

## Tenant and admin views

| Audience | View | Source |
| --- | --- | --- |
| Tenant | Month-to-date estimate in **Project > Quota** | Hourly journal rollups, priced at current list prices. A day still rebuilding shows as unknown, not zero. |
| Tenant | Budget and month-end forecast | Advisory. Budgets are evaluated every 15 minutes and send no email. |
| Tenant | Billing periods, invoices and payment method | Settlement periods and Stripe. |
| Administrator | **PAYG prices** | Published rate-card revisions. |
| Administrator | Organization billing tab | Billing policy, holds and spending. |
| Administrator | **Settlement periods** | Period state, statement review, approval and file download. |

An estimate is not an invoice. It can be incomplete until the period is
sealed.

## Jobs reference

All workloads run in `monitoring`. Schedules are the defaults in UTC. An
installation runs only the bundles and components it selects. A task runs
inside the named Deployment; it is turned on by its component in the `payg`
Flux layer, and its source bundle supplies the account it reads as.

| Workload | Default schedule | Bundle or component | Purpose |
| --- | --- | --- | --- |
| `kube-dc-metering` | Continuous, one-minute loop | `platform/payg` | Minute collector, producer and billing APIs, rollups, budgets, Stripe export. |
| `kube-dc-settlement-worker` | Continuous, one-minute passes | `settlement-worker` | Open, prepare, seal, close and finalize periods. |
| `rbd-census` task in `kube-dc-metering` | Every five minutes | `metering-task-rbd` with `platform/payg-rbd` | Capture RBD images and adopt new customer images. |
| `rgw-census` task in `kube-dc-metering` | Every five minutes | `metering-task-rgw` with `platform/payg-rgw` | Capture RGW bucket populations and archive members. |
| `kube-dc-s3-producer` | Continuous, five-minute aligned | Per installation | Record bucket ownership. |
| `kube-dc-s3-hourly-audit` | `5 * * * *` | `platform/payg` | Certify the previous sampled S3 hour. |
| `managed-fee-census` task in `kube-dc-metering` | Every five minutes | `metering-task-managed-fees` with `platform/payg-managed-fee` | Capture managed-service fee records. |
| `managed-fee-writer-renewal` task in `kube-dc-metering` | Minutes 2, 7, …, 57 | `metering-task-managed-fees` | Follow Services releases with a successor enrollment. |
| `kdc-fee-census` task in `kube-dc-metering` | Every five minutes | `metering-task-kdc-fees` with `platform/payg-kubernetes-fee` | Capture managed Kubernetes fee records. |
| `kdc-fee-writer-renewal` task in `kube-dc-metering` | Minutes 2, 7, …, 57 | `metering-task-kdc-fees` | Follow control-plane manager releases. |
| `kube-dc-stock-mimir-shadow` | `5 * * * *` | `stock-telemetry-shadow` | Measure the previous hour's active series. |
| `kube-dc-stock-loki-shadow` | `5 * * * *` | `stock-telemetry-shadow` | Measure the previous hour's compressed log writes. |
| Hour proof pass in `kube-dc-settlement-worker` | Minutes 2, 7, …, 57 | `settlement-evidence-workers` | Prove the latest closed source hours. |
| Payable projector pass in `kube-dc-settlement-worker` | Minutes 3, 8, …, 58 | `settlement-evidence-workers` | Project proven RBD, object, backup and fee hours. |
| `kube-dc-backup-census`, `kube-dc-archive-census`, `kube-dc-native-backup-census` | `*/5 * * * *` | `platform/payg-backup` | Diagnostic backup custody. Creates no charges. |
| `kube-dc-native-backup-hourly-audit` | `5 * * * *` | `platform/payg-backup` | Check backup boundary coverage. Creates no charges. |
| `kube-dc-payg-hot-maintenance` | `*/5 * * * *` | `hot-archive` | Archive finished evidence. |
| `kube-dc-payg-shared-gc` | Every five minutes | `hot-archive` | Expire unreferenced raw data. |

Each task logs `payg task slot done task=<name>` for every completed slot, and
`payg task attempt failed` when an attempt fails and is retried. The
`kube-dc-kdc-fee-purchase-signer` CronJob of `platform/payg-kubernetes-fee`
signs accepted Standard purchases; it is not a census.

## Database and scale

- **Partitions.** The journal is partitioned by month. The receiver creates
  future partitions ahead of time and checks them regularly. Old partitions
  can be detached and archived.
- **Rows.** The collector writes one segment per resource and change, not one
  row per resource and minute. Hourly rollups keep tenant reads and rating
  proportional to the hours that changed.
- **Connections.** Set `PAYG_DB_CONNECTION_LIMIT` and the matching managed
  role limit. Use `30` for a busy installation.
- **Durability.** Plan WAL retention and backups for the evidence volume. See
  [Prepare database durability](payg-installation-profile.md#prepare-database-durability-and-backup-capacity).

## Alerts

The `payg-alerts` component installs Loki alert rules in the platform alert
tenant (`PAYG_ALERT_LOKI_TENANT`). They read the summaries that the payable
projector, the settlement worker and the metering receiver print, and send
them through the installation's Alertmanager. None of them means a tenant
workload is affected.

| Alert | Severity | Meaning | What to do |
| --- | --- | --- | --- |
| `PaygStatementPreparationBehind` | warning | An open statement is 12 or more hours behind its latest eligible billing hour. One source hour is neither paid nor free. Usage is still recorded. | Find the hour and its reason in the settlement worker log (see [A statement is behind](#a-statement-is-behind)). Most holds clear by themselves after the cause is fixed. |
| `PaygStatementRecoveryBehind` | warning | A statement's automatic recovery window ended without progress: its remaining source hours were not prepared in a full day after the cutoff. | Read the `refusal` of the period's recovery entries (see [A statement is behind](#a-statement-is-behind)). The billing owner decides hours that can never be prepared. |
| `PaygRBDHoursBlocked` | critical | Closed Ceph hours in the last 24 hours have neither a projection nor a free-hour decision. | Inspect the settlement worker's `collect-live-native-hours` lines (`sourceRefusals`) for the affected hours. |
| `PaygRBDDisputedCapacity` | warning | A v5 or later hour excluded an image because its claim changed (moved Namespace, replaced PersistentVolume, unproven claim). Only that image is free. | Query `billing.rbd_disputed_capacity` for the image and reason. The alert turns critical after 24 hours. |
| `PaygRBDUnpaidClaimUnattributed` | critical | Claimed volumes have no payer and no catalog match. Other volumes are still billed. | Check the volume's Namespace, Project and Organization chain. |
| `PaygRBDMeasurementGap` | warning | Some Ceph hours are free because five-minute captures were missed and could not be bridged (a run longer than six boundaries, or a run next to a late or conflicting capture). Hours still waiting for a neighbour capture are not counted. | Expected rarely. If it repeats, check the RBD census task lines in the `kube-dc-metering` log. |
| `PaygS3MeasurementGap` | warning | Some exclusive object-storage hours of the last day have no projection: free (a run of missed boundaries too long to bridge, or a certified gap), excluded by an operator, or blocked. | Check the hour's outcome in the settlement worker's `collect-live-native-hours` lines (`s3Recent`) and the RGW census task lines in the `kube-dc-metering` log. |
| `PaygNativeHoursUnprojected` | warning | Some managed-service fee, log or metric source-hours of the last day still have no projection six hours after they ended. Recovery retries them until the period cutoff; if it never projects them, they are not charged. Hours in manual periods, and log or metric hours with no evidence at all, are not counted (recovery does not handle them). | Read the `refusal` of the recovery entries and `nativeRecent` in the settlement worker's `collect-live-native-hours` lines. `nativeRecent` also counts RBD and RGW hours, which have their own alerts above. |
| `PaygRBDCatalogClaimsUnattributed` | warning | Platform catalog images (golden images) hold capacity that no customer pays for. | This is platform cost. From v5, list the catalog namespace UIDs in the Fleet variable `PAYG_RBD_PLATFORM_NAMESPACE_UIDS`, which the `metering-task-rbd` component passes to the RBD task as `platformNamespaces` (lowercase, separated by spaces; a malformed list is ignored and logged, and captures continue); refusals appear as `payg rbd platform namespace images` lines in the `kube-dc-metering` log. |
| `PaygRBDUnattributedCapacity` | warning | For 24 hours, the latest 24-hour report has counted image-hours with no volume claim that the snapshot sampler did not measure (real orphans, or snapshots without an enrolled snapshot source). An image seen in one hour only, with the next hour measured without it, is a short-lived volume that no capture saw with a current claim; it is reported as `transientOrphanImageHours` and does not count. They are charged to nobody. | Check for orphaned images and snapshots. Without a snapshot source, a steady value is expected while tenants keep snapshots. |
| `PaygRBDLevelsMissing` | warning | The projector printed no readable RBD report for 30 minutes. | Inspect the settlement worker log for `collect-live-native-hours` lines. |
| `PaygTaskSlotsMissed` | warning | A scheduled PAYG task other than the RBD and RGW censuses (a fee census, a fee writer renewal, or a settlement worker task) missed two or more slots in the last hour. A missed fee census slot can leave fee hours without evidence. The storage censuses are left out because their missed slots are bridged. | Read the task's `payg task attempt failed` lines in the metering or settlement worker log. |
| `PaygStorageCensusBeyondBridge` | critical | The RBD or RGW census missed seven or more five-minute slots in a row. Up to six are bridged; beyond that, storage hours become measurement gaps and are not charged. The alert stays until a capture finishes. | Read the task's `payg task attempt failed` lines in the `kube-dc-metering` log and fix the cause (Ceph, the toolbox StatefulSet, or the metering Pod). `exit 134` on every attempt means the toolbox Pod has no free process slots; the Pod ends collected processes by itself within seconds, and deleting the Pod does the same. |
| `PaygTaskSilent` | critical | A five-minute PAYG task logged slot results in the last two hours but none in the last 15 minutes. The task stopped, or its process is down. | Check that `kube-dc-metering` (or the settlement worker) is running, and look for `payg task configuration refused`. |
| `PaygTaskConfigurationRefused` | critical | Metering or the settlement worker started without one of its PAYG tasks because the task's Fleet value was refused. The rest keeps running. | The log line names the task and its environment variable. Fix that Fleet value and let Flux restart the process. |
| `PaygRBDSnapshotHoursBlocked` | critical | Closed snapshot hours that the source manifest declares have no projection; their statement periods cannot be prepared. | Read the `collect-live-native-hours` lines (`sourceRefusals` for the `block_snapshot` source). Check the snapshot producer is registered for the snapshot meter, the Ceph fsid and the cluster, with an open epoch. |
| `PaygRBDSnapshotSamplerSilent` | warning | The hourly snapshot sampler (`metering-task-rbd-snapshots` component) finished no sample in three hours. Hours without samples charge no snapshot. | Check the `payg rbd snapshot` lines in the `kube-dc-metering` log and the `kube-dc-payg-snapshot-tools` Pod in `rook-ceph`. |
| `PaygRBDSnapshotNotRecording` | warning | The snapshot sampler recorded samples earlier today but none in three hours. Those hours charge no snapshot. | Read `payg task attempt failed` (`snapshot record: <class>`) and `payg rbd snapshot slot not recorded` in the `kube-dc-metering` log. |
| `PaygRBDSnapshotBudgetExceeded` | warning | Every sample in three hours skipped some snapshot parents, so some snapshots are sampled only in rotation. | Raise the sampler's `budgetSeconds` (at most 1200 while recording) or check slow parents (`parentScanSecondsMax`). |
| `PaygRBDSnapshotImageStale` | warning | The latest snapshot samples contain images with no exact measurement for 24 hours. They are charged at an older exact value of the same image, parent and method (up to seven days old), or otherwise not at all. | Read `unmeasured` and `staleImages` in the `payg rbd snapshot slot recorded` lines of the `kube-dc-metering` log; check slow parents and the sampler budget. |
| `PaygAutomaticInvoiceOverdue` | warning | An automatic invoice is still pending a day after its settlement cutoff. | Check the exporter logs in `kube-dc-metering` and the Stripe account. |

## Operate and troubleshoot

| Check | How |
| --- | --- |
| Collector is running | `kubectl -n monitoring logs deploy/kube-dc-metering \| grep 'usage collection persisted'` shows one line per minute. |
| Billing API is serving | The receiver logged `billing schema migrated` and `billing API serving`. `GET /api/system/features` reports `"payg": true`. |
| Settlement is progressing | **Settlement periods** shows current periods as `open` and past periods moving to `finalized` after the cutoff. |
| Source hours are proven | The settlement worker logs a summary for each hour proof and payable projector pass. A successful pass is not a complete statement; read its summary. |
| No statement is held | `PaygStatementPreparationBehind` is not firing. The worker log line `settlement schedule ...` shows a small `batchPreparationLagHours`. |

Common situations:

- **A source was down for an hour.** The affected meter-hours are free. The
  statement lists them with their reason. No action is needed.
- **A period stays in `closing`.** Rating found a gap or an unpriced
  component. Publish the missing price, or resolve the gap before the period
  can finalize.
- **A period cannot finalize because of a conflict.** Two sources disagree
  about ownership or a capture is corrupt. Investigate the named evidence.
  Never delete evidence to unblock a period.
- **A Services release changed the fee writers.** The writer-renewal task
  activates a successor at the next whole hour. Hours before it are free.
- **A Project with buckets was deleted.** The hour in which its buckets and
  claims disappeared is usually free for object storage, with one of the
  automatic reasons above. No action is needed.

### A statement is behind

Preparation of each open period stops at its first hour that is neither paid
nor free (the **frontier**). The worker keeps preparing the latest hours and
retries the frontier once per UTC hour, so a held period looks quiet most of
the time. The period's last error shows the most recent pass, not
necessarily the frontier.

To find the reason, read the settlement worker log over at least one hour:

```bash
kubectl -n monitoring logs deploy/kube-dc-settlement-worker --since=2h \
  | grep -o 'failed="map\[[^"]*' | sort | uniq -c
```

Each entry names `<account>/<period>` and the refusal, for example
`prepare source s3.inventory at 2026-12-02T22:00:00Z: ... missing hours`.
Refusals for the last two closed hours are normal, because those hours are
still being projected. The oldest hour that keeps reappearing is the
frontier. Its source and hour lead to the evidence:

- **The hour's evidence arrives later or a fix ships.** Recovery revisits the
  hour on its own, and the frontier moves on the next retry.
- **The evidence is contradictory and no rule applies,** for example both
  storage collectors were down and disagree about the little they saw. The
  hour needs an explicit, audited decision to exclude it, made by the
  billing owner. Never delete or edit evidence to move a frontier.
- **The cutoff has passed.** When a statement cannot close because some of
  its source hours were not prepared yet, the worker opens a
  24-hour recovery window instead of leaving the period for an operator. The
  log line `settlement schedule ...` lists it in `recoveryWindows`. During the
  window, recovery and preparation continue, gaps follow the standing rules,
  and the close runs again when the window ends. A window is renewed only if
  preparation moved forward. A period whose window ends without renewal is
  counted in `recoveryBehindPeriods` and raises
  `PaygStatementRecoveryBehind`. Any other refusal at the cutoff (a conflict,
  a collector qualification) gets no window. Recovery entries in the
  `collect-live-native-hours` lines name each refused hour's reason in
  `refusal`.
- **Billing must stop.** Remove the `metering-task-*` and
  `settlement-evidence-workers` components from the `payg` layer and
  reconcile; metering finishes a running capture before it restarts without
  them. Suspend the remaining CronJobs through their configuration switches.
  Suspending a Flux Kustomization does not suspend CronJobs that it already
  installed. Keep the database and approved statements.

## Related pages

- [PAYG billing (optional)](payg-billing.md): turn PAYG on and off.
- [The billable PAYG profile](payg-installation-profile.md): select sources,
  run the preflight and offer paid signup.
- [Managed-service fees](payg-managed-fees.md): set up the fee source.
- [Billing plans and resource quota](billing-plans-configuration.md): fixed
  plans, which work without PAYG.
