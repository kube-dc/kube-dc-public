---
title: Back up a volume to object storage on a schedule
description: A Kubernetes CronJob backs up a volume every night to an S3 bucket. It loads the bucket keys from the Secret and ConfigMap of the bucket, packs the volume with tar, and copies the archive with rclone.
sidebar_position: 143
wrapperClassName: tutorial-page
---

# Back up a volume to object storage on a schedule

This tutorial is for a Project member who wants nightly copies of a volume.
After you read it, you can run a CronJob that packs a volume and copies the
archive to an S3 bucket.

The CronJob mounts the volume read-only, packs it with `tar`, and copies the
archive to the bucket with `rclone`. Every bucket comes with a Secret (the
access keys) and a ConfigMap (`BUCKET_NAME`) of the same name. The CronJob
loads both with `envFrom`, so the file contains no key.

You need these items:

- A bucket. The example uses `reels-backups`. See
  [Create an S3 bucket and access keys](s3-bucket-quickstart.md).
- The volume to back up. The example uses the PersistentVolumeClaim
  `reels-data`.

## Create the CronJob

Check that `reels-backups` has a `BUCKET_ENDPOINT` in its ConfigMap.
If the key is absent, replace the endpoint's `valueFrom` block below with
`value: "https://s3.example.com"` using the URL on your bucket's **Details**
tab. Save this manifest as `backup.yaml`. The schedule runs at 02:00 in the
controller's time zone.

```yaml
apiVersion: batch/v1
kind: CronJob
metadata:
  name: reels-backup
spec:
  schedule: "0 2 * * *"
  timeZone: Europe/Berlin
  jobTemplate:
    spec:
      backoffLimit: 1
      template:
        spec:
          restartPolicy: Never
          containers:
          - name: backup
            image: rclone/rclone:1.71
            envFrom:
            - secretRef: {name: reels-backups}
            - configMapRef: {name: reels-backups}
            env:
            - {name: RCLONE_CONFIG_S3_TYPE, value: s3}
            - {name: RCLONE_CONFIG_S3_PROVIDER, value: Other}
            - {name: RCLONE_CONFIG_S3_ENV_AUTH, value: "true"}
            - name: RCLONE_CONFIG_S3_ENDPOINT
              valueFrom:
                configMapKeyRef:
                  name: reels-backups
                  key: BUCKET_ENDPOINT
            - {name: RCLONE_S3_NO_CHECK_BUCKET, value: "true"}
            command: [sh, -c]
            args:
            - f=data-$(date +%F-%H%M).tar.gz; tar czf /tmp/$f -C /data . && rclone copy /tmp/$f s3:$BUCKET_NAME/ && rclone ls s3:$BUCKET_NAME
            volumeMounts: [{name: data, mountPath: /data, readOnly: true}]
          volumes: [{name: data, persistentVolumeClaim: {claimName: reels-data}}]
```

![The CronJob shows the schedule 0 2 * * *, the rclone image, the Secret and ConfigMap of the bucket, and the volume](../../images/tutorials/backup-to-object-storage-schedule-1-cronjob.jpg)

## Test the backup

To run the backup without waiting for the schedule, build a Job from the
template of the CronJob. Run these commands:

```bash
kubectl apply -f backup.yaml
kubectl get cronjob reels-backup -o json | jq '{
  apiVersion:"batch/v1",kind:"Job",
  metadata:{name:"reels-backup-now"},
  spec:.spec.jobTemplate.spec}' | kubectl apply -f -
kubectl wait --for=condition=complete job/reels-backup-now --timeout=5m
kubectl logs job/reels-backup-now
```

The log lists the archive in the bucket, named with the date and time. On
kube-dc.cloud, the test run uploaded this archive:

```text
      287 data-2026-11-30-2044.tar.gz
```

![The log shows that the archive data-2026-11-30-2044.tar.gz is in the bucket](../../images/tutorials/backup-to-object-storage-schedule-2-log.jpg)

## Common problems

These are the common problems and what to do:

- **`tar: command not found`**: the `amazon/aws-cli` image has no `tar`. The
  `rclone/rclone` image has both tools.
- **`TooManyBuckets` or a CreateBucket error**: rclone tries to create the
  bucket. Set `RCLONE_S3_NO_CHECK_BUCKET=true`.
- **Old archives pile up**: add a lifecycle rule to the bucket. You can also
  add `rclone delete --min-age 30d s3:$BUCKET_NAME` at the end of the
  command.

## Clean up

To delete the CronJob and the test Job, run this command:

```bash
kubectl delete cronjob reels-backup; kubectl delete job reels-backup-now
```

## Related tutorials

- [Use an S3 bucket from an app](s3-bucket-from-app.md)
- [Jobs and CronJobs compared](../kubernetes-tips/jobs-vs-cronjobs.md)
- [Schedule a cron job in the console](../apps/schedule-cron-job.md)
- [Object storage](../../object-storage.md)
