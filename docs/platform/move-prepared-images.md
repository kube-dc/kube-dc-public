---
title: Move prepared VM images to another storage class
description: Reimport managed SSH and Block images, switch Project seeds and verify rollback.
---

# Move prepared VM images to another storage class

Use this procedure for a Fleet target with site-built managed SSH images and
installer-generated Block selections. Existing VMs keep their root disks and
StorageClasses. New VMs use the new imports after approval. Keep the previous
provider, class, snapshots, disks, release and rollback configuration available.

The move command refuses operator-managed Project catalog patches on the
platform HelmRelease. It also requires a different StorageClass. A change to
the snapshot class alone would require changing the source class's snapshot
metadata in place. Keep the existing provider intact for rollback.

## Check the installation

1. Schedule a maintenance window with the site owner. Pause new VM provisioning,
   Project changes and competing Fleet or storage operations. Arrange exclusive
   control of storage annotations. Keep the daily build suspended in Fleet while
   running one-off Jobs. Wait for any active build or rollback Job to finish.
   Keep both collectors in report mode during the move.
2. Use a matched CLI, manager and site builder with placement support. Run a full
   build on the original class first. Check that the selected record has a
   `placement` object and lists every expected family. Resolve any build hold,
   missing family or catalog problem first. Save the selected and previous records,
   current Fleet revision, Project seed inventory and VM root PVC UIDs and classes.
3. Bring up the destination provider alongside the original. It needs a CDI
   StorageProfile with **Block and ReadWriteMany in the same claimPropertySet**,
   an Immediate StorageClass with Delete reclaim, the `cdi-block-device-access`
   component, and a Retain VolumeSnapshotClass using the **same CSI driver**.
   Verify two independent restores from a pre-provisioned CSI snapshot. A driver
   without snapshots cannot host this catalog. Check capacity for both generations,
   including the object bucket, and verify any Filesystem seeds on the destination
   driver. Resolve incompatible sources before a driver change.
4. Set the destination's `storage.kube-dc.com/tier` label, include `rwx-block` in
   `storage.kube-dc.com/capabilities`, and set `storage.kube-dc.com/snapshot-class`
   to the retained snapshot class. Leave `storage.kube-dc.com/prepared-images` to
   the switch command. Keep provider reconciliation from rewriting the opt-in.
   Two opted-in classes stop Project reconciliation. With no opt-in the seeder
   uses the legacy `rbd-vm` default.

### Retired sources in a legacy selection

A site record without placement metadata can still name an image the
builder no longer ships. Stop and review the exact family difference with
the site owner. First rule out a wrong source list, a pilot build or an
incomplete upgrade. Use the original storage profile and schedule a full
build. Do this separately from any storage move.

Only after approval to retire every missing family, pause the daily build
and both collectors, wait for other Jobs to finish and save both release
records. Prepare a single Job locally. The filter refuses a modified command
or arguments so it cannot silently replace a family selection.

```sh
umask 077
plan=$(mktemp)
job="vm-ssh-retire-$(date -u +%Y%m%d%H%M%S)"
kubectl -n kube-dc create job --from=cronjob/vm-ssh-site-images "$job" --dry-run=client -o json |
  jq -e '
    .spec.template.spec.containers |=
      (if length == 1 and .[0].name == "build" and
          .[0].command == ["/usr/bin/python3", "/opt/qga-bake/site_bake.py"] and
          ((.[0].args // []) | length) == 0 and
          all(.[0].env[]?; .name != "FAMILIES")
       then .[0].args = ["--allow-family-loss"]
       else error("check the site builder template") end)
  ' > "$plan"
```

Check the file, namespace, image digest and full source inventory before
submitting `kubectl -n kube-dc create -f "$plan"`. Leave the flag out of
the CronJob. A failed import still prevents the first placement update.
Verify the remaining families and the saved rollback release before
restoring the schedule. Keep the collectors in report mode pending review.

## Prepare and review the Fleet change

Start from a clean Fleet revision whose catalog templates match the
live selections. Do not combine a guest release change with this move.
Set `TARGET` to the installation's Fleet path,
`KUBECONFIG` to its verified admin configuration and `CLUSTER_UID` to the trusted
inventory UID of its `kube-system` namespace. Keep the copies outside Git.

```sh
umask 077
backup=$(mktemp -d)
config="clusters/$TARGET/cluster-config.env"
cp "$config" "$backup/before.env"
kubectl -n vm-ssh-image-candidates get configmap vm-ssh-managed-images -o json > "$backup/selection.json"
```

Change all four settings together in the target file. Use the actual names from
your provider. The Flux dependency must own the ready storage component.

```dotenv
VM_PREPARED_STORAGE_CLASS=fast-block
VM_PREPARED_SNAPSHOT_CLASS=fast-retain
VM_PREPARED_CSI_DRIVER=storage.example.com
VM_PREPARED_FLUX_DEPENDENCY=fast-storage
```

```sh
cp "$config" "$backup/after.env"
kube-dc bootstrap --repo "$PWD" vm-goldens "$TARGET" --move-from-config "$backup/before.env"
git status --short -- "clusters/$TARGET"
git diff -- "clusters/$TARGET"
kube-dc bootstrap --repo "$PWD" vm-goldens switch-class "$TARGET" --from-config "$backup/before.env" \
  --kubeconfig "$KUBECONFIG" --cluster-uid "$CLUSTER_UID"
```

Review new files as well as tracked diffs. The CLI verifies the old generated
selections against the reviewed catalog, retains all imports and creates a new
DataVolume and snapshot for each selected family. A changed template or an
operator-owned selection needs separate review. A selection of an import that
you made yourself stops the command: select the generated snapshot again before
the move. Each new selection must depend
on its own ready snapshot. Check that both the site Job and the HelmRelease
catalog use the same Fleet variables. Verify the profile using the server-side
preview. Save the source and target UID pair printed for a move between
external classes. No annotation has changed yet.

## Switch and verify

1. Coordinate the switch with the provider owner. The external import health
   check requires the opt-in, so switch before waiting for a ready import.
   Kubernetes cannot transact across two StorageClasses. Use an approved
   controller maintenance window to prevent Project seeding between writes.
   On a dedicated installation, record the manager Deployment's replica count,
   suspend reconciliation of the owning HelmRelease and any autoscaling of
   that Deployment, scale the manager to zero and wait for every manager Pod
   to exit. This interrupts controllers and fail-closed admission. Get explicit
   approval for this outage first. Leave admission safeguards enabled. Stop
   if other controllers can reintroduce the old opt-in or restart the manager.

   If Flux manages either class, identify the provider Kustomizations that
   own them. Record the current suspension state for each. For each active
   owner, set `PROVIDER` and `PROVIDER_NS` and pause reconciliation.

   ```sh
   flux suspend kustomization "$PROVIDER" --namespace "$PROVIDER_NS"
   kubectl -n "$PROVIDER_NS" get kustomization.kustomize.toolkit.fluxcd.io "$PROVIDER" -o yaml
   ```

   Wait for in-flight reconciliation to finish and confirm `spec.suspend`
   stays true. If a parent reconciles that field, coordinate the pause there
   too. Stop if the pause cannot be maintained.

   Repeat the server-side preview during the pause. The command removes the old opt-in and
   immediately adds the new one with UID and resource version checks. Moving
   to or from the implicit default takes one write. Never submit the two steps
   as separate Fleet revisions.

   ```sh
   kube-dc bootstrap --repo "$PWD" vm-goldens switch-class "$TARGET" --from-config "$backup/before.env" \
     --kubeconfig "$KUBECONFIG" --cluster-uid "$CLUSTER_UID" --apply
   ```

   If the command fails, keep reconciliation paused. Inspect the live annotations
   on both classes before retrying. A definite refusal can restore the source.
   A timeout can hide a successful write. Confirm a single intended opt-in or the
   implicit default before proceeding.

   If a move between two external classes left **no** opt-in, wait for
   outstanding requests to finish and verify both UIDs against the original
   preview. Keep seeding paused. Repeat the preview with
   `--resume-after-removal "$SOURCE_UID,$TARGET_UID"` using those original
   UIDs. After checking the result, repeat with the same option and
   `--apply`. This completes only the missing target write. If the target
   is already active, verify the result with a normal preview. Stop if the
   class identities changed or the live state is uncertain.
2. Align the provider's desired metadata with the completed switch. Include
   removal of the old annotation and the new opt-in in the same Fleet commit
   as the target changes. For an implicit default, leave both classes unmarked.
   Review the full diff and publish it while the owners are paused. Confirm
   the source revision contains the new metadata. Resume only providers that
   were active before the move, using the recorded names and namespaces.

   ```sh
   flux resume kustomization "$PROVIDER" --namespace "$PROVIDER_NS"
   ```

   Verify the applied revision and the single intended opt-in or implicit
   default. Restore the manager's exact replica count, autoscaling and Helm
   reconciliation. Check that the manager and admission endpoints recover.
   Keep new provisioning closed. Reconcile the target. Keep retired external import layers
   that require the old opt-in suspended. Keep their provider and objects.
   Check the new Flux imports, snapshot readiness and GoldenImageSelection
   names. A temporary `ImagesPrepared=False` with `PlacementMismatch` means the
   selected site release and the manager still use different classes.
3. Start one full Job. Omit family filters and verify that no other run is active.

   ```sh
   job="prepared-move-$(date -u +%Y%m%d%H%M%S)"
   kubectl -n kube-dc create job --from=cronjob/vm-ssh-site-images "$job"
   kubectl -n kube-dc logs -f "job/$job"
   kubectl -n kube-dc wait --for=condition=complete "job/$job" --timeout=6h
   kubectl -n vm-ssh-image-candidates get cm vm-ssh-managed-images -o json |
     jq '.data | [."managed-ssh-images.json", ."previous.json"] | map(fromjson | {release, placement, families: [.images[].family]})'
   kubectl -n vm-ssh-image-candidates get pvc,volumesnapshot
   kubectl -n golden-images get goldenimageselections
   ```

   Require the new classes, unchanged family inventory, successful imports and
   ready snapshots. Confirm the previous record still names the original release.
4. Check every Project catalog and every `golden-*` snapshot.
   Require `ImagesPrepared` and `ApprovalAvailable` true. Verify each mirror's
   source, the seed's `kube-dc.com/clone-storage-class`, `readyToUse` and the
   bound content's `volumeSnapshotRef` namespace, name and UID. Compare with
   the saved inventory so missing seeds cannot pass.
5. Boot a disposable VM per family. Verify Block root placement, named user and
   Project-key login, role-based sudo, revocation and snapshot restore. Compare
   original VMs' PVC UIDs and classes with the inventory. Restore scheduling and
   admission to normal after acceptance. Review collector reports separately.

## Roll back

Keep the same maintenance controls. If the site selection changed, check that
`previous.json` is the saved original, then run one Job from
`cronjob/vm-ssh-site-images-rollback` in `kube-dc`. It swaps the records and
holds builds. Skip the swap if the original is still selected. Stop for review
if neither record is the saved release.

Restore the four original settings from `before.env` without undoing unrelated
changes. Repeat the preparation, preview and switch with `after.env` as the
source. Returning to the implicit default means removing all four overrides.
Only reverse an annotation switch that actually completed. Reconcile
the original provider metadata and selection layers, leaving both sets of
imports intact. Resume the original import checks. The reverse move rotates
Project seeds again. Repeat every verification before lifting the build hold
or reopening provisioning.
