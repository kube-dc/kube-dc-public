---
title: Create an S3 bucket and access keys
description: Create a private S3 bucket in the Kube-DC console and reveal its access keys. Kube-DC also stores the keys in a Kubernetes Secret.
sidebar_position: 8
wrapperClassName: tutorial-page
---

# Create an S3 bucket and access keys

This tutorial is for a Project member who needs object storage. After you
read it, you can create a private S3 bucket in the Kube-DC console and get
its access keys.

Kube-DC gives each bucket its own access keys and a Kubernetes Secret that
holds them. On kube-dc.cloud, the bucket was ready about 90 seconds after
**Create bucket**. The bucket uses the object storage in your plan.

You need a Project and free object storage in your plan.

## Create the bucket

1. In the console, open your Project and click **Object storage**.
2. Open the **Buckets** tab.
3. Click **Create bucket**.

   ![The Buckets tab of a Project lists five Bound buckets and shows the Create bucket button](../../images/tutorials/s3-bucket-quickstart-1-buckets.jpg)

4. Enter a name, for example `reels-files`. The dialog shows the full S3
   name, `<organization>-<project>-reels-files`.
5. Click **Create bucket**.

   ![The Create bucket dialog shows the name reels-files and the full S3 name that starts with the Organization and Project names](../../images/tutorials/s3-bucket-quickstart-2-create-bucket.jpg)

6. Wait until the bucket shows **Bound**. The list updates every 10 seconds.
   To update it sooner, click **Refresh**.

## Check the bucket details

Click the bucket name. The **Details** tab shows the S3 bucket name, the
endpoint `https://s3.kube-dc.cloud`, and the connection Secret `reels-files`.

![The Details tab of the reels-files bucket shows status Bound, the S3 bucket name, the endpoint, and the connection Secret reels-files](../../images/tutorials/s3-bucket-quickstart-3-bucket-bound.jpg)

Open the **Access** tab. The **Bucket access policy** is **Private**.
Private access uses authenticated S3 requests. To allow public read, click
**Change access**.

![The Access tab shows the Private bucket access policy and the Reveal bucket credentials button](../../images/tutorials/s3-bucket-quickstart-4-bucket-details.jpg)

## Reveal the access keys

1. On the **Access** tab, click **Reveal bucket credentials**. You see
   `AWS_ACCESS_KEY_ID` and `AWS_SECRET_ACCESS_KEY` with copy buttons.
2. Copy the values that you need.

The values hide again after one minute. To see them again, click **Reveal
bucket credentials** again. Each reveal is audited.

![The revealed bucket credentials show copy buttons next to the blurred key values](../../images/tutorials/s3-bucket-quickstart-5-credentials-blurred.jpg)

The same keys are in the Kubernetes Secret `reels-files` in your Project.
The console states: "These credentials belong to this bucket. They are also
available in the Kubernetes Secret reels-files."

To read the keys with kubectl, run this command:

```bash
kubectl get secret reels-files -o yaml
```

## What the bucket uses from your plan

The bucket uses these resources:

| Resource | Amount |
|---|---|
| Object storage | What you store in the bucket |
| Public IPv4 | 0 |

## Related tutorials

- [Upload and share files in an S3 bucket](s3-upload-share-files.md)
- [Use an S3 bucket from an app](s3-bucket-from-app.md)
- [Create an S3 bucket from chat](../ai-agents/agent-s3-bucket.md)
- [Object storage](../../object-storage.md)
