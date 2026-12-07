---
title: Use an S3 bucket from an app
description: Every Kube-DC bucket comes with a Secret that holds its access keys. Load it into your app with envFrom, set the S3 endpoint as a variable, and use any S3 client without copying a key.
sidebar_position: 71
wrapperClassName: tutorial-page
---

# Use an S3 bucket from an app

This tutorial is for a developer who wants an app to read and write an S3
bucket. After you read it, you can give the app the bucket keys without
copying them anywhere.

Every bucket comes with a Secret of the same name in your Project. The Secret
holds the two access keys of the bucket. Your app loads the Secret with
`envFrom` and gets the endpoint `https://s3.kube-dc.cloud` as a plain
variable. Then it can use any S3 client. On kube-dc.cloud, a Job uploaded a
file 46 seconds after `kubectl apply`.

You need these items:

- A Project with an S3 bucket. The example uses `reels-uploads`. To create a
  bucket, see [Create an S3 bucket and access keys](s3-bucket-quickstart.md).
- `kubectl` for your Project. In the console, open your Project and click
  **Open project console**.

## Find the endpoint and the Secret

1. In the console, open **Object storage**, then **Buckets**.
2. Click the bucket and open the **Details** tab.
3. Note the **Endpoint** (`https://s3.kube-dc.cloud`) and the **Connection
   Secret**. The Secret has the same name as the bucket.

   ![The Details tab of the bucket reels-uploads shows the claim name, the full S3 bucket name, the endpoint, the internal host, port 80, and the connection Secret reels-uploads](../../images/tutorials/s3-bucket-from-app-1-details.jpg)

4. To check what the Secret holds, run this command. It prints the key names
   only, not the values:

   ```bash
   kubectl get secret reels-uploads -o json | jq '.data | keys'
   ```

   ![The terminal shows that the Secret reels-uploads has two keys, AWS_ACCESS_KEY_ID and AWS_SECRET_ACCESS_KEY](../../images/tutorials/s3-bucket-from-app-2-keys.jpg)

A ConfigMap with the same name holds the other values: `BUCKET_NAME` (the
full S3 bucket name), `BUCKET_HOST`, `BUCKET_PORT`, and `BUCKET_REGION`.

## Write the app

The example app is a Job that writes the date to a file and uploads it.
`envFrom` loads the keys from the Secret and the bucket name from the
ConfigMap. The endpoint is a plain variable.

Save this manifest as `app.yaml`:

```yaml
apiVersion: batch/v1
kind: Job
metadata:
  name: reels-report
spec:
  template:
    spec:
      restartPolicy: Never
      containers:
      - name: app
        image: amazon/aws-cli
        envFrom:
        - secretRef:
            name: reels-uploads
        - configMapRef:
            name: reels-uploads
        env:
        - name: AWS_ENDPOINT_URL
          value: https://s3.kube-dc.cloud
        command: [sh, -c]
        args:
        - date > report.txt; aws s3 cp
          --no-progress report.txt
          s3://$BUCKET_NAME/
```

![The terminal shows app.yaml with envFrom, the secretRef and configMapRef reels-uploads, and the variable AWS_ENDPOINT_URL](../../images/tutorials/s3-bucket-from-app-3-manifest.jpg)

The same block works in a Deployment. The AWS command line and the AWS SDKs
read `AWS_ACCESS_KEY_ID`, `AWS_SECRET_ACCESS_KEY`, and `AWS_ENDPOINT_URL`
on their own. The app needs no S3 settings in its code.

## Run the app

To apply the Job, wait for it, and read its log, run these commands:

```bash
kubectl apply -f app.yaml
kubectl wait job/reels-report --for=condition=complete --timeout=120s
kubectl logs job/reels-report
```

The log shows the upload of `report.txt` to the bucket.

![The terminal shows that the Job is created and complete, and the log line reports the upload of report.txt to the bucket](../../images/tutorials/s3-bucket-from-app-4-upload.jpg)

In the console, the **Objects** tab of the bucket lists `report.txt` with
29 bytes.

![The Objects tab of the bucket reels-uploads lists one row: report.txt, File, 29 B](../../images/tutorials/s3-bucket-from-app-5-objects.jpg)

The app uses object storage for what it uploads, here 29 bytes. The pod of
the Job counts against your pool only while it runs. The bucket uses no CPU,
no memory, and no public IP address.

## Common problems

These are the common problems and what to do:

- **The app cannot reach the internal host**: the **Details** tab and the
  ConfigMap show an internal host (`BUCKET_HOST`). On kube-dc.cloud, that
  name did not resolve from a pod in a Project. Use the **Endpoint**,
  `https://s3.kube-dc.cloud`.
- **The app uses two buckets**: each bucket has its own Secret with its own
  keys. Load the Secret of the bucket that the app writes to.
- **The app asks for a region**: the bucket has none. If your S3 client
  requires one, set `AWS_DEFAULT_REGION=us-east-1`. The **Connect an
  application** example on the **Details** tab does the same.
- **Your client wants the endpoint in its own setting**: older tools do not
  read `AWS_ENDPOINT_URL`. Pass the same address in the endpoint option of
  the tool.
- **Key values leak**: `jq '.data | keys'` lists names only. Do not put the
  output of `kubectl get secret -o yaml` in a ticket or a chat.

## Clean up

To delete the Job, run this command:

```bash
kubectl delete job reels-report
```

To delete the bucket with everything in it, click **Delete bucket** and type
the bucket name to confirm. Its Secret and ConfigMap are deleted with it.

## Related tutorials

- [Create an S3 bucket and access keys](s3-bucket-quickstart.md)
- [Upload and share files in an S3 bucket](s3-upload-share-files.md)
- [Back up a volume to object storage on a schedule](backup-to-object-storage-schedule.md)
- [Add environment variables and secrets to an app](../apps/app-env-and-secrets.md)
