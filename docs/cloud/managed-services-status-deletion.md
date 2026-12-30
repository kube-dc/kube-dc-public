# Delete a managed service

As a Project administrator or developer, choose a deletion policy and remove a managed service after preserving required data.
This guide covers the shared contract for in-Project placement, where `status.instanceNamespace` matches the Project namespace.
For service readiness and troubleshooting, see [Check service status](managed-services-status.md).

## Before you begin

Check these requirements:

- You have the Project `admin` or `developer` role.
- You know which deletion policies the plan allows.
- You have moved application traffic and preserved required data.
- You have checked the family guide for retained resources and final-backup behavior.

For a service on one of your Managed Clusters, see [Run a service on your own cluster](managed-services-tenant-cluster.md#delete-a-service).
For another placement, ask your provider what service or Project deletion removes.

## Read the status

Read the service before you change its deletion settings:

```bash
kubectl get managedservice <service> -n <project> -o yaml
```

Replace `<service>` with the service name and `<project>` with its Project namespace.
Check `status.instanceNamespace`, `spec.deletionPolicy`, and `spec.deletionProtection`.
See [Is the result current?](managed-services-status.md#is-the-result-current) before relying on a reported configuration.

### Status during deletion

The object remains in phase `Deleting` while the platform applies its deletion policy.
Read the `Ready` condition's reason and message:

| Reason | What to do |
|---|---|
| `DeletionConfirmationNeeded` | Set the confirmation annotation to the exact service name for the `Delete` policy |
| `DeletionBlocked` | Read the message for the blocking condition; contact your provider if it does not clear |
| `Retained` | Read the message for retained resources and deletion progress |

Inspect events when deletion stalls:

```bash
kubectl get events -n <project> --field-selector involvedObject.name=<service>
```

A `DeletionPolicyDowngraded` warning means a less destructive policy applies.
A `ProjectDeleted` event identifies deletion caused by Project removal.
Do not remove platform finalizers or delete protected child resources to force completion.

## Deletion protection

`spec.deletionProtection: true` blocks deletion of the service resource.
Set it to `false` in a separate update before you submit a delete request.
Keep protection enabled in GitOps manifests. Turn it off only through [Delete a service](#delete-a-service), whose changes are fenced to the service's UID, never by committing `deletionProtection: false` to a manifest.

A delete request with foreground propagation is refused for every policy. Request background propagation explicitly (`propagationPolicy: Background`): a service that carries the `foregroundDeletion` finalizer refuses a delete that does not name it.
Flux prunes with background propagation.
If Argo CD prunes your `ManagedService` resources, set the sync option `PrunePropagationPolicy=background` on that Application, because Argo CD prunes with foreground propagation by default.
Deleting a single `ManagedService` from Argo CD defaults to foreground: choose **Background Delete**.
Whatever tool sends the delete with your Project credentials (a GitOps tool must use them, not an operator credential), the platform guarantees the same: a live `Retain` service is never deleted by a delete request (it is refused, and an Argo CD Application deleting it with cascade waits on it; a service already being deleted keeps that deletion); a `Delete` service is deleted only with its confirmation annotation, which is your consent to delete it with its data, also when a GitOps tool sends the delete; deleting the Project removes every service in it without final backups. So in GitOps, keep a service you want to survive on `Retain`. To remove one, follow [Delete a service](#delete-a-service): it changes the policy, the protection and the confirmation only on the service whose UID you recorded. Do not commit `Delete`, the confirmation or `deletionProtection: false` to a manifest that a tool applies by name: an apply does not check the UID, so it could prepare the deletion of a later service of the same name. How Argo CD orders its own deletes (cascade, ApplicationSets, running syncs) is described in the Argo CD documentation.

Protection does not prevent deletion of the Project.
Some destructive family operations also require protection to be disabled; check their procedures before requesting them.

## Deletion policies

The default policy is `Retain`. The family and the plan's `allowedDeletionPolicies` determine which policies you can use:

| Policy | Requested outcome | Requirement |
|---|---|---|
| `Retain` | Keep the service and its data | A delete request is refused; change the policy first |
| `SnapshotAndDelete` | Take a final backup before removing service resources; a service that cannot produce one (a PostgreSQL service whose engine is gone) is removed without one, its data volumes retained | Family support and enabled backups; removal waits for the final backup while the service can produce one |
| `Delete` | Remove service resources without a final backup | Confirm the service name with an annotation |

### Retain

`Retain` protects the service's data: a request to delete a `Retain` service is refused with a message that names the two ways forward.
To remove the service, change its policy to `Delete` (with the confirmation annotation) or `SnapshotAndDelete` first, then delete it.
In the console, **Delete** on a `Retain` service offers **Delete the service with its data**, which changes the policy to `Delete` and deletes the service in one step.
If the plan does not allow `Delete` but allows `SnapshotAndDelete`, and the service has backups enabled, change the policy to `SnapshotAndDelete` and delete the service: it is removed after its final backup succeeds, and its deletion waits while that backup fails. A service that cannot produce a final backup (a PostgreSQL service whose engine is gone) is removed without one, and its data volumes are retained instead of deleted. `SnapshotAndDelete` needs no confirmation: once it is saved, any delete that is admitted (another user's, or a GitOps prune that keeps retrying a delete) goes ahead at once. If the provider withdraws `SnapshotAndDelete` from the plan before the platform accepts your change, the last policy it accepted applies instead (an event names it), and under `Delete` that removes the engine and volumes without a final backup; decide whether you accept that before you save the policy.
If the plan allows neither, ask your provider.

Services retained before this behaviour, or by a deletion your provider ran, keep running in the Project and can continue to use capacity and quota.
Their endpoints can remain reachable.
After the `ManagedService` is gone, you cannot submit operations or create bindings for such a retained instance.
Project identities cannot change or delete protected retained resources; arrange cleanup with your provider.

### SnapshotAndDelete

The platform requests a final backup before removal.
A final backup is recorded with `spec.origin: Final`.
If the engine or backup is unavailable, do not assume that deletion completed or that recovery is possible.
Read the status and the family guide's failure behavior.

### Delete

This policy removes data without a final backup.
Set `services.kube-dc.com/confirm-delete` to the service name before deleting it.
Without a matching value, deletion waits with reason `DeletionConfirmationNeeded`.

Earlier backup records do not prove that their archives remain recoverable.
Verify required recovery points before deletion.

### When the policy cannot be applied

If the platform cannot apply a changed deletion policy, it uses the less destructive of the accepted and requested policies.
The `DeletionPolicyDowngraded` event explains the cause and policy used.
Retained resources can continue to consume capacity.

## Delete a service

First, in the shell you use for every step below, define how the steps read the service, record the kubectl context, the UID of the service you mean to delete and its current deletion state (policy, confirmation, deletion time and protection), and check that it is that service, in the state you mean to change. kubectl itself compares the whole confirmation annotation with the service name and reports only `confirmed` (exactly the name), `none` or `other`, so no annotation text reaches the state the steps compare:

```bash
SVC_CTX=$(kubectl config current-context)
svc_read() {
  read -r SVC_UID SVC_RV SVC_GEN SVC_STATE <<< "$(kubectl --context "$SVC_CTX" get managedservice <service> -n <project> \
    -o go-template='{{.metadata.uid}} {{.metadata.resourceVersion}} {{.metadata.generation}} policy={{or .spec.deletionPolicy ""}},confirmation={{$c := ""}}{{with .metadata.annotations}}{{with index . "services.kube-dc.com/confirm-delete"}}{{$c = .}}{{end}}{{end}}{{if eq $c "<service>"}}confirmed{{else if eq $c ""}}none{{else}}other{{end}},deleting={{or .metadata.deletionTimestamp ""}},protected={{if .spec.deletionProtection}}true{{else}}false{{end}}')"
}
svc_read
if [ -n "$REVIEWED_UID" ] && [ "$SVC_UID" = "$REVIEWED_UID" ] && [[ "$REVIEWED_STATE" == *",confirmation=confirmed,"* ]] && [[ "$SVC_STATE" != *",confirmation=confirmed,"* ]]; then
  echo "CONFIRMATION WITHDRAWN since you recorded this service (now ${SVC_STATE%%,*}): nothing recorded"
else
  REVIEWED_UID=$SVC_UID && REVIEWED_STATE=$SVC_STATE && ARMED_UID= && ARMED_GEN= && ARMED_RV= && DELETE_RV=
  echo "context $SVC_CTX, uid $REVIEWED_UID, $REVIEWED_STATE"
fi
```

Choose the policy in step 1 from what this shows. If it changes before step 7, the procedure stops; record it again from here. When you record it again, the command keeps what you recorded before if the deletion confirmation that service carried is gone now, and prints `CONFIRMATION WITHDRAWN` with the policy now: someone removed it (a later `Conflict` in step 6 or 7 can be the only sign of it). Under `Delete` or `Retain` that was possibly to stop this deletion, and a delete of the live service is refused without it; under `SnapshotAndDelete` removing it stops nothing, and any delete that is admitted still goes ahead. Agree with whoever removed it before you go on; only then run `REVIEWED_UID=` and record the service again.

1. Select a policy supported by your family and plan. A `Retain` service cannot be deleted until its policy changes. Record your choice in the same shell; steps 6 and 7 check it:

   ```bash
   CHOSEN_POLICY=Delete   # or SnapshotAndDelete
   ```

2. [Back up and verify recovery](managed-services-backup-restore.md) for data you need to keep.
3. Move applications off the service.
4. Disable external access using the family procedure, if configured.
5. Review the service's current settings: steps 2 to 4 may have changed them (disabling external access does), and so may anyone else since. If they are what you expect, record the generation and the resourceVersion of exactly the output you reviewed: the check below requires them, and every change in steps 6 and 7 is written only to that resourceVersion, so nothing that changed after your review (a confirmation added and removed again included) is ever written over:

   ```bash
   kubectl --context "$SVC_CTX" get managedservice <service> -n <project> -o yaml
   REVIEWED_GEN=<the metadata.generation shown above>
   REVIEWED_RV=<the metadata.resourceVersion shown above>
   ```

   Then read the service and check that it is still the one you recorded, in the state and with the settings you reviewed, and that you may delete it. That permission check holds only for the moment it runs, so every command in steps 6 and 7 checks it again right before it writes, and writes nothing otherwise: a change you could make but a delete you could not would leave the service deletable by someone else's later delete, such as a GitOps prune:

   ```bash
   SVC_CAN_DELETE=$(kubectl --context "$SVC_CTX" auth can-i delete managedservices.services.kube-dc.com/<service> -n <project> 2>/dev/null)
   svc_read
   echo "uid $SVC_UID, resourceVersion $SVC_RV, generation $SVC_GEN, $SVC_STATE"
   [ "$SVC_UID" = "$REVIEWED_UID" ] && [ "$SVC_STATE" = "$REVIEWED_STATE" ] && [ "$SVC_GEN" = "$REVIEWED_GEN" ] && [ -n "$REVIEWED_RV" ] && [ "$SVC_RV" = "$REVIEWED_RV" ] && [ "$SVC_CAN_DELETE" = yes ] && echo "same service, unchanged" || echo "CHANGED since your review, or you may not delete it: stop"
   ```

   Go on only if it prints `same service, unchanged`. A different generation or resourceVersion means the service changed after you reviewed it (a status update is enough for the resourceVersion): review it again from the start of this step. It stops if someone changed the policy, the confirmation or the protection, or a deletion started, since you recorded the service (or since step 6 turned protection off): review it again from the beginning before you change anything. Someone who turned protection on meant to stop the deletion: agree with them before you start again.

6. Only if step 5 shows `protected=true` and you decided to delete this service: turn protection off on exactly that service. Turning protection off can itself be your final decision: when the platform is already deleting this service on its own (a `Delete` service being deleted that already carries its confirmation, or a pull-request preview database the platform is cleaning up (its preview was removed, or its data masking failed), which the platform confirms itself, whatever policy you chose in step 1), it goes on as soon as protection is off, before you reach step 7: under `Delete`, without a final backup (a preview database is changed to `Delete` unless its policy is `SnapshotAndDelete`, which you can set first as below) (the platform removes them under `Delete` while the service's plan allows it; if the provider has withdrawn `Delete` from the plan, it applies the last policy it accepted instead (an event names it), and under `Retain` the engine and volumes stay). Turning protection off also admits, at once, a delete that protection refused and that keeps being retried (a GitOps prune), also while the service is not being deleted yet: that delete then runs under the service's current policy (under `Delete` with its confirmation, the engine and volumes go). If that could be the case, do it only after steps 2 to 4, as the last thing you decide. A `Delete` service being deleted without its confirmation still waits after protection is off, until the confirmation is written: by you at the end of step 7, or, for a pull-request preview database, by the platform itself as soon as protection is off.

   If you chose `SnapshotAndDelete`, set it before you turn protection off (protection refuses a delete, not a policy change), so that a cleanup that goes on as soon as protection is off runs under your policy. Under `SnapshotAndDelete` the platform takes a final backup first while the plan allows it, when the service can still produce one (a PostgreSQL service whose engine is gone cannot: its data volumes are then retained instead of deleted); if the provider withdraws `SnapshotAndDelete` from the plan before the platform accepts your change, the last policy it accepted applies instead (an event names it), and under `Delete` the cleanup removes the engine and volumes without a final backup. Decide whether you accept that before you turn protection off. Run this with protection still on, then go back to step 5 and return here:

   ```bash
   [ "$CHOSEN_POLICY" = SnapshotAndDelete ] && [ "${SVC_STATE##*,protected=}" = "true" ] && [ "$SVC_UID" = "$REVIEWED_UID" ] && [ "$SVC_STATE" = "$REVIEWED_STATE" ] && [ "$SVC_GEN" = "$REVIEWED_GEN" ] && [ -n "$REVIEWED_RV" ] && [ "$SVC_RV" = "$REVIEWED_RV" ] && [ "$(kubectl --context "$SVC_CTX" auth can-i delete managedservices.services.kube-dc.com/<service> -n <project> 2>/dev/null)" = yes ] && [[ "$SVC_STATE" == *",deleting=,"* ]] && kubectl --context "$SVC_CTX" patch managedservice <service> -n <project> --type=merge -p \
     "{\"metadata\":{\"uid\":\"$REVIEWED_UID\",\"resourceVersion\":\"$REVIEWED_RV\"},\"spec\":{\"deletionPolicy\":\"SnapshotAndDelete\"}}" \
     && REVIEWED_STATE="policy=SnapshotAndDelete,${REVIEWED_STATE#policy=*,}" && echo "SnapshotAndDelete set; go back to step 5"
   ```

   Then turn protection off. The command does so only for a choice recorded in step 1 as exactly `Delete` or `SnapshotAndDelete` (anything else, a typo included, writes nothing), and for `SnapshotAndDelete` only when step 5's read shows that policy, so a policy patch that was refused never leads to lifting protection. Only when the patch succeeds, the command records the new protection state, so that step 5 stops if anyone turns protection on again; then go back to step 5:

   ```bash
   [ "$SVC_UID" = "$REVIEWED_UID" ] && [ "$SVC_STATE" = "$REVIEWED_STATE" ] && [ "$SVC_GEN" = "$REVIEWED_GEN" ] && [ -n "$REVIEWED_RV" ] && [ "$SVC_RV" = "$REVIEWED_RV" ] && [ "$(kubectl --context "$SVC_CTX" auth can-i delete managedservices.services.kube-dc.com/<service> -n <project> 2>/dev/null)" = yes ] && [ "${SVC_STATE##*,protected=}" = "true" ] \
     && { [ "$CHOSEN_POLICY" = Delete ] || { [ "$CHOSEN_POLICY" = SnapshotAndDelete ] && [[ "$SVC_STATE" == policy=SnapshotAndDelete,* ]]; }; } && kubectl --context "$SVC_CTX" patch managedservice <service> -n <project> --type=merge -p \
     "{\"metadata\":{\"uid\":\"$REVIEWED_UID\",\"resourceVersion\":\"$REVIEWED_RV\"},\"spec\":{\"deletionProtection\":false}}" \
     && REVIEWED_STATE="${REVIEWED_STATE%,protected=*},protected=false" && echo "protection off; go back to step 5"
   ```

   If the patch is refused, it made no change. Keep the UID and resourceVersion you tried. If the UID changed, stop. For the same UID, check with the Project's other administrators and any automation managing the service before adopting a newer version. Someone may have removed the confirmation and a sync may have restored it. Agree with whoever changed the deletion settings before returning to step 5. If kubectl answers with any other error (a timeout, a lost connection), the change may have been written although nothing was recorded, and turning protection off may already have released a deletion waiting for it. Before any other write, run step 5's read: if the UID you recorded shows a time after `deleting=`, or is gone (`NotFound`, or another UID), follow it by that UID as in step 11 and in [Status during deletion](#status-during-deletion); otherwise it is still the live service you recorded. If step 5's read shows `protected=true` still at the resourceVersion you reviewed (`SVC_RV` equals `REVIEWED_RV`), your change has not landed, but it still can for as long as the API server may still carry out the request (one minute by default; your provider may allow longer). It is written only to that resourceVersion, so it can land only while nothing else changes the service: keep treating the service as armed, write nothing, and run step 5's read again later; act only once a read shows another resourceVersion. If it shows `protected=true` at another resourceVersion with the generation you reviewed (`REVIEWED_GEN`), nothing was written, and it can no longer be (it was written only to `REVIEWED_RV`; turning protection off and on again would have moved the generation). Check with the other administrators and automation as above before returning to step 5. If it shows `protected=true` with another generation, your change may have been written and someone turned protection on again since: that was their decision to stop the deletion, so agree with them before you turn it off again, and start again from step 5 only then. If it shows `protected=false`, protection is off. Check with the other administrators and automation as above before adopting a newer version. Review the service again in full (step 5's YAML, recording its new `REVIEWED_GEN` and `REVIEWED_RV`), and if everything but protection is as you reviewed it, record the new protection state with `REVIEWED_STATE="${REVIEWED_STATE%,protected=*},protected=false"` (as the command does when it gets an answer); step 5's check then passes for that same UID.

7. In the same shell, once step 5 shows `same service, unchanged` with protection off, set the chosen policy on exactly that service. This is for a live service (nothing after `deleting=`); a service already being deleted takes the last part of this step instead. For `Delete`, the change also sets the confirmation annotation to the service name.

   This patch is your decision to delete the service with its data, not a preparation: from the moment it is written, any delete of this service (yours, another administrator's, or a tool still retrying a delete that was refused under `Retain`) removes the engine and volumes, without waiting for steps 8 to 10 (the platform removes them under `Delete` while the service's plan allows it; if the provider has withdrawn `Delete` from the plan, it applies the last policy it accepted instead (an event names it), and under `Retain` the engine and volumes stay). Under `SnapshotAndDelete` the platform takes a final backup first while the plan allows `SnapshotAndDelete`, when the service can still produce one (a PostgreSQL service whose engine is gone cannot: its data volumes are then retained instead of deleted); if the provider has withdrawn it before the platform accepts your change, the last policy it accepted applies instead, and under `Delete` that removes the engine and volumes without a final backup. Write it only after steps 2 to 4. The command records the UID, generation and resourceVersion the patch leaves, which step 9 checks:

   The command sets the policy you recorded in step 1 (`CHOSEN_POLICY`); for `Delete` it also sets the confirmation annotation, for `SnapshotAndDelete` it does not. It writes nothing when no policy was recorded:

   ```bash
   # What step 7 wrote, recorded so that recording the service again later notices a confirmation removed since
   armed_state() {
     REVIEWED_STATE="policy=$CHOSEN_POLICY,${REVIEWED_STATE#policy=*,}"
     [ "$CHOSEN_POLICY" != Delete ] || REVIEWED_STATE="${REVIEWED_STATE%%,confirmation=*},confirmation=confirmed,${REVIEWED_STATE#*,confirmation=*,}"
   }
   case "$CHOSEN_POLICY" in
     Delete) SVC_ANN=",\"annotations\":{\"services.kube-dc.com/confirm-delete\":\"<service>\"}" ;;
     SnapshotAndDelete) SVC_ANN= ;;
     *) SVC_ANN=none ;;
   esac
   SVC_ARMED=$([ "$SVC_ANN" != none ] && [ "$SVC_UID" = "$REVIEWED_UID" ] && [ "$SVC_STATE" = "$REVIEWED_STATE" ] && [ "$SVC_GEN" = "$REVIEWED_GEN" ] && [ -n "$REVIEWED_RV" ] && [ "$SVC_RV" = "$REVIEWED_RV" ] && [ "$(kubectl --context "$SVC_CTX" auth can-i delete managedservices.services.kube-dc.com/<service> -n <project> 2>/dev/null)" = yes ] && [[ "$SVC_STATE" == *",deleting=,"* ]] && [ "${SVC_STATE##*,protected=}" != "true" ] && kubectl --context "$SVC_CTX" patch managedservice <service> -n <project> --type=merge -o jsonpath='{.metadata.generation} {.metadata.resourceVersion}' -p \
     "{\"metadata\":{\"uid\":\"$REVIEWED_UID\",\"resourceVersion\":\"$REVIEWED_RV\"$SVC_ANN},\"spec\":{\"deletionPolicy\":\"$CHOSEN_POLICY\"}}") \
     && read -r ARMED_GEN ARMED_RV <<< "$SVC_ARMED" && ARMED_UID=$REVIEWED_UID \
     && armed_state && echo "$CHOSEN_POLICY set, generation $ARMED_GEN, resourceVersion $ARMED_RV" || echo "NOT confirmed: see below before anything else"
   ```

   If the command prints `NOT confirmed`, look at kubectl's error. `Conflict`, `Invalid` or a refusal (`Forbidden`, a validation message) means nothing was written. Follow the check in step 6 before returning to step 5, even if the settings still look the same. Any other error (a timeout, a lost connection) means the change may have been written although kubectl got no answer, so treat the service as armed: any delete of it may now remove its data. Write nothing else; run step 5's read and act on what it shows about the service you reviewed, checking in this order:
   - `NotFound`, or another UID: the service you reviewed is gone, and it may have been deleted with its data after your change was written. Check by its UID as in step 11 and inspect [Status during deletion](#status-during-deletion); do not start again on a service of the same name.
   - the same UID with a time after `deleting=`: its deletion has started, and your change may have been written, so the engine and volumes may already be going. Write nothing; follow it by its UID as in step 11 and in [Status during deletion](#status-during-deletion).
   - the same UID, no deletion time, with your policy (and, for `Delete`, the confirmation): the change was made, but the settings may have changed after it was written: review them again in full with step 5's `-o yaml` command and, only if they are what you expect and the Project's other administrators, and any tool that manages this service, confirm that no one changed its deletion settings since your change (a confirmation removed and restored leaves no trace), set `ARMED_UID=$REVIEWED_UID ARMED_GEN=<the metadata.generation in that output> ARMED_RV=<its metadata.resourceVersion>`, run `armed_state` (it records what your change wrote), and go on with step 8;
   - the same UID, no deletion time, without them, still at the resourceVersion you reviewed (`SVC_RV` equals `REVIEWED_RV`): your change has not landed, but it still can for as long as the API server may still carry out the request (one minute by default; your provider may allow longer). It is written only to that resourceVersion, so it can land only while nothing else changes the service: keep treating the service as armed, write nothing, and run step 5's read again later; act only once a read shows another resourceVersion.
   - the same UID, no deletion time, without them, at another resourceVersion with the generation you reviewed (`REVIEWED_GEN`), when step 5 showed a policy other than `CHOSEN_POLICY`: nothing was written, and it can no longer be (it was written only to `REVIEWED_RV`, and writing the policy and changing it back would have moved the generation). Follow the check in step 6 before returning to step 5.
   - the same UID, no deletion time, without them, at another resourceVersion in any other case: your change may have been written and changed back since, or only the service's status moved; the service cannot tell you which (removing only the confirmation changes neither the policy nor the generation). Treat it as someone's decision to stop the deletion: ask the Project's other administrators, and any tool that manages this service, whether they changed it, and agree with them before you set the policy again; start again from step 5 only then.

   Replace `<service>` with the exact service name.
   The UID and resourceVersion in each patch make the API refuse it (`Conflict`, or `Invalid` because a UID cannot change) if the name now holds another service or the service changed after step 5. Follow the check in step 6 before returning to step 5.

   Do not put the policy change, `deletionProtection: false` or the confirmation into a manifest that a tool applies by name (a GitOps repository): an apply does not check the UID, so it could turn protection off on, and confirm the deletion of, a later service of the same name. If a tool manages this service, stop it from applying the service's manifest before step 5, without deleting the service.

   **A service already being deleted** (a time after `deleting=` in step 5) keeps its policy; only a `Delete` service waiting for its confirmation still needs you. Writing the confirmation releases that deletion at once: the platform starts removing the engine and volumes as soon as it is written, without steps 8 to 10 (the platform removes them under `Delete` while the service's plan allows it; if the provider has withdrawn `Delete` from the plan, it applies the last policy it accepted instead (an event names it), and under `Retain` the engine and volumes stay). So write it only after steps 2 to 4, as the last thing you decide, and only on exactly that service. The deletion keeps its requested `Delete` policy, which takes no final backup (if the provider has withdrawn `Delete` from the plan, the last policy the platform accepted applies instead, as above: under `SnapshotAndDelete` a final backup first when the service can still produce one, otherwise its data volumes are retained; under `Retain` the engine and volumes stay): the command writes only when you recorded `Delete` in step 1. If you chose `SnapshotAndDelete`, a deletion already under way keeps its requested `Delete` policy, so it takes a final backup only if the platform applies `SnapshotAndDelete` instead (above), which you cannot choose: do not count on one. Take a backup as in step 2 and decide again, with `CHOSEN_POLICY=Delete` only if you accept deleting without a final backup.

   ```bash
   CONFIRM_RV=$REVIEWED_RV
   [ "$CHOSEN_POLICY" = Delete ] && [ "$SVC_UID" = "$REVIEWED_UID" ] && [ "$SVC_STATE" = "$REVIEWED_STATE" ] && [ "$SVC_GEN" = "$REVIEWED_GEN" ] && [ -n "$REVIEWED_RV" ] && [ "$SVC_RV" = "$REVIEWED_RV" ] && [ "$(kubectl --context "$SVC_CTX" auth can-i delete managedservices.services.kube-dc.com/<service> -n <project> 2>/dev/null)" = yes ] && [[ "$SVC_STATE" == policy=Delete,*,deleting=?*,protected=* ]] && [ "${SVC_STATE##*,protected=}" != "true" ] && kubectl --context "$SVC_CTX" patch managedservice <service> -n <project> --type=merge -p \
     "{\"metadata\":{\"uid\":\"$REVIEWED_UID\",\"resourceVersion\":\"$REVIEWED_RV\",\"annotations\":{\"services.kube-dc.com/confirm-delete\":\"<service>\"}}}"
   ```

   It confirms only at the resourceVersion you reviewed, which the command records as `CONFIRM_RV`. Once the patch is answered, follow the deletion by its UID with step 5's read and [Status during deletion](#status-during-deletion). If the patch is refused, it made no change. Keep the UID and `CONFIRM_RV` and follow the check in step 6 before returning to step 5. If kubectl gets no answer (a timeout, a lost connection), the confirmation may have been written, releasing the deletion, or may still be: write nothing else and run step 5's read. `NotFound` or another UID: the service you reviewed is gone. The same UID with `confirmation=confirmed`: the deletion is confirmed (by you or someone else) and goes on; follow it in [Status during deletion](#status-during-deletion). The same UID without it, still at `CONFIRM_RV` (`SVC_RV` equals `CONFIRM_RV`): the confirmation can still land for as long as the API server may still carry out the request (one minute by default; your provider may allow longer): write nothing and read again later. The same UID without it at another resourceVersion: it can no longer land (it named `CONFIRM_RV`), but it may have landed and been removed by someone since, possibly to stop the deletion: agree with the Project's other administrators before you confirm it again from step 5.

8. [Check that the configuration is current](managed-services-status.md#is-the-result-current).
9. Read the service once and review what it shows:

   ```bash
   DELETE_RV=   # set below only when every check passes
   svc_read
   echo "uid $SVC_UID, resourceVersion $SVC_RV, generation $SVC_GEN, $SVC_STATE"
   if [ "$SVC_UID" = "$REVIEWED_UID" ] && [[ "$SVC_STATE" != *",deleting=,"* ]]; then
     echo "ALREADY BEING DELETED: do not delete it again; follow it by its UID as in step 11"
   elif [ "$SVC_UID" = "$REVIEWED_UID" ] && [ "$SVC_UID" = "$ARMED_UID" ] && [ -n "$ARMED_GEN" ] && [ "$SVC_GEN" = "$ARMED_GEN" ] \
     && [[ "$SVC_STATE" == "policy=$CHOSEN_POLICY,"* ]] && { [ "$CHOSEN_POLICY" != Delete ] || [[ "$SVC_STATE" == *",confirmation=confirmed,"* ]]; }; then
     if [ -n "$ARMED_RV" ] && [ "$SVC_RV" = "$ARMED_RV" ]; then
       DELETE_RV=$SVC_RV && echo "same service, settings unchanged since step 7"
     else
       echo "MOVED since step 7 (resourceVersion $ARMED_RV, now $SVC_RV): see below"
     fi
   else
     echo "CHANGED since step 7: stop"
   fi
   ```

   Go on only if it prints `same service, settings unchanged since step 7`: the policy and confirmation are what you set, at the resourceVersion your change left. `MOVED` means the service changed after that version: the platform applying your change is enough, but so is someone removing the confirmation and a sync restoring it, which leaves the generation and the state shown as they were. Check with the Project's other administrators, and any tool that manages this service, that no one changed its deletion settings (if someone did, agree with them first); then review it with step 5's `-o yaml` command and, if it is as you expect, run `ARMED_RV=$SVC_RV` and this step again. If it prints `ALREADY BEING DELETED`, a deletion started meanwhile (for example a GitOps prune): send no delete, and follow it by its UID as in step 11 and in [Status during deletion](#status-during-deletion). A different generation means someone changed the service's settings after step 7 (it may be in use again): review it again from the beginning. If the name now holds another service, the service you recorded is gone: do not delete the new one.

10. In the same shell, delete exactly the service you reviewed in step 9. The delete options go to kubectl on its standard input. The UID and resourceVersion preconditions make the API refuse the delete (`Conflict`) if the name now holds another service or the service changed after your review (a status update is enough). A `Conflict` cannot tell a status update from someone removing the confirmation (and a sync restoring it), which a new read cannot show either: before you go back to step 9, check with the Project's other administrators, and any tool that manages this service, that no one changed its deletion settings; if someone did, agree with them first. The explicit background propagation is needed for a service carrying the `foregroundDeletion` finalizer:

    ```bash
    [ -n "$DELETE_RV" ] && echo "{\"apiVersion\":\"v1\",\"kind\":\"DeleteOptions\",\"propagationPolicy\":\"Background\",\"preconditions\":{\"uid\":\"$REVIEWED_UID\",\"resourceVersion\":\"$DELETE_RV\"}}" \
      | kubectl --context "$SVC_CTX" delete --raw "/apis/services.kube-dc.com/v1alpha1/namespaces/<project>/managedservices/<service>" -f -
    ```

11. Confirm that the service you deleted no longer exists:

    ```bash
    kubectl --context "$SVC_CTX" get managedservice <service> -n <project> -o jsonpath='{.metadata.uid} rv={.metadata.resourceVersion} deleting={.metadata.deletionTimestamp}{"\n"}'
    echo "deleted uid $REVIEWED_UID at rv=$DELETE_RV"
    ```

    The expected result is `NotFound`; a different UID means the name now holds another service and yours is gone. The same UID with a deletion time is still being deleted: inspect [Status during deletion](#status-during-deletion). The same UID without a deletion time was not deleted yet. If step 10 got an answer that refused the delete (`Conflict`, `Forbidden`, a validation message), start again from step 9, after the check step 10 describes for a `Conflict`. If step 10 got no answer (a timeout, a lost connection) and the service is still at the resourceVersion you deleted (`rv=` equals `DELETE_RV`), the delete may still be carried out (for as long as the API server may still process it; one minute by default, your provider may allow longer): do not use the service or start again; run this read again later. Only once it shows another resourceVersion without a deletion time has the delete not happened, and it can no longer (it named `DELETE_RV`). Make the same check with the Project's other administrators and automation as for a `Conflict` in step 10 before returning to step 9.

A plain `kubectl delete` does not check the UID; use the request above when the name could be reused.

To stop a deletion that you or someone else has requested and that has not started yet, turn deletion protection on (`deletionProtection: true`): every delete is refused while it is on, and the console and preview environments do not confirm or delete a protected service. Removing the confirmation annotation is not a reliable stop for a delete already in progress. A preview environment's database copy whose data masking failed is removed by the platform: if its confirmation is removed before it is deleted, the platform confirms it again on its next pass. Deletion protection pauses that cleanup.

## What remains after deletion

Check the family procedure for exact resource behavior:

| Service | Deletion details |
|---|---|
| PostgreSQL | [Retained resources, final backups, Gateway access, and cleanup](postgresql-deletion.md) |
| MySQL and MariaDB | [Deletion policy and Project deletion](managed-services-mysql-mariadb.md#deletion) |
| Valkey | [Members, volumes, final backups, and credentials](managed-services-valkey.md#delete-a-service) |
| GitHub Actions runners | [Pool cleanup](managed-services-github-runners.md#troubleshoot-and-delete) |
| Other catalog services | Ask your provider for the integration's retention and cleanup behavior |

Review leftover bindings and credential policies after removing the service.
Remove resources that applications no longer use.
See [Retire a rotation policy](managed-services-credentials.md#pause-or-retire-a-policy).

`ServiceBackup` records can remain after service deletion.
Check archive retention and recovery information before [restoring into another service](managed-services-backup-restore.md#restore-into-a-new-service).

## Delete a Project

:::warning Project deletion removes service data
For in-Project placement, deleting a Project removes its services and data volumes without a final backup.
This applies regardless of the service's deletion policy, deletion protection, or confirmation annotation.
Copy required data outside the Project before deleting it.
:::

The Project's bindings, Secrets, credential policies, operations, and backup history records are removed too.
Managed service restore works within the same Project; it cannot recover a deleted Project through these records.

Before deleting a Project, list its services and verify their placement:

```bash
kubectl get managedservices -n <project> \
  -o custom-columns='NAME:.metadata.name,INSTANCE_NAMESPACE:.status.instanceNamespace,POLICY:.spec.deletionPolicy,PROTECTED:.spec.deletionProtection'
```

For any service outside the Project namespace, ask your provider about its deletion behavior.

A Project deletion finishes on its own, whatever its services' deletion policies. With services in the Project it usually takes a few minutes, most of it while the database engines shut down. The Project namespace shows `Terminating` meanwhile. If it stays `Terminating` for more than 15 minutes, contact support with the Project name.
