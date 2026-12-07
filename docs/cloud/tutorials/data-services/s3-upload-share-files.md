---
title: Upload and share files in an S3 bucket
description: Upload files to an S3 bucket in the Kube-DC console, switch the bucket to public read, and copy the public URL of a file. A bucket is private by default, and public read covers every object in it.
sidebar_position: 68
wrapperClassName: tutorial-page
---

# Upload and share files in an S3 bucket

This tutorial is for a Project member who wants to share a file with a link.
After you read it, you can upload files to a bucket in the Kube-DC console
and give anyone a link to one of them.

You upload the files, switch the bucket to **Public read** on the **Access**
tab, and copy the public URL of the file. Anyone with that link can open the
file, without a login or keys. On kube-dc.cloud, two files uploaded in 2.3
seconds.

You need these items:

- A Project with an S3 bucket. The example uses `reels-share`. To create a
  bucket, see [Create an S3 bucket and access keys](s3-bucket-quickstart.md).
- The files to share. The example uses `poster.png` (452 KiB) and `menu.pdf`
  (15 KiB).

The console uploads files up to 100 MiB each. For bigger files, use an S3
client with the keys of the bucket.

## Upload the files

1. In the console, open your Project and go to **Object storage**.
2. Open **Buckets** and click the bucket.
3. On the **Objects** tab, click **Upload files**.
4. Choose the files. The dialog lists them with their sizes.
5. Select **Replace any existing objects with these exact names**. The
   upload does not start until you select it.
6. Click **Start upload**. Each file shows **Uploaded**.

   ![The Upload files dialog lists poster.png and menu.pdf with their sizes, a maximum of 100 MiB per file, the Replace checkbox, and the Start upload button](../../images/tutorials/s3-upload-share-files-1-upload.jpg)

7. Click **Close**. The **Objects** tab lists the files.

   ![The Objects tab of the bucket reels-share lists menu.pdf and poster.png with their size and time](../../images/tutorials/s3-upload-share-files-2-files.jpg)

A bucket is private by default. If you open the address of a file in a
browser, the answer is `403 AccessDenied`.

![A browser shows the XML error AccessDenied for the address of the file](../../images/tutorials/s3-upload-share-files-3-private.jpg)

## Allow public read

Public read covers the whole bucket. Anyone can read every object in it by
its address, also the objects that you upload later. Keep private files in
another bucket.

1. Open the **Access** tab.
2. Under **Bucket access policy**, click **Change access**.
3. Choose **Public read**.
4. Select **Allow anyone with an object URL to read this bucket's objects**.
5. Click **Apply access policy**.

   ![The Change bucket access dialog shows Public read, the checkbox to allow anyone with an object URL to read objects, and the Apply access policy button](../../images/tutorials/s3-upload-share-files-4-change-access.jpg)

The page shows "Bucket access policy updated." and the policy is **Public
read**.

![The Access tab shows the notice that the policy is updated and the Public read policy with its description](../../images/tutorials/s3-upload-share-files-5-public-read.jpg)

## Copy the link

1. Go back to the **Objects** tab.
2. Open the **⋯** menu at the end of the row of the file.
3. Choose **Copy public URL**. The page shows "Public object URL copied."

   ![The row menu of poster.png shows Download, Move / rename, Copy public URL, and Delete](../../images/tutorials/s3-upload-share-files-6-copy-url.jpg)

4. Send the link. It has this form:

   ```text
   https://s3.kube-dc.cloud/<organization>-<project>-<bucket>/<file-name>
   ```

   In this address, `<bucket>` is the short bucket name and `<file-name>` is
   the name of the file.

The link opens the file in a browser that is not signed in to anything. The
answer is status `200` with type `image/png`.

![The poster "Open day, Saturday, 10:00" opens from the public link in a plain browser](../../images/tutorials/s3-upload-share-files-7-link.jpg)

## Public read behavior

On kube-dc.cloud, the requests returned these answers after the change:

| Request | Answer |
|---|---|
| `poster.png` | `200`, `image/png` |
| `menu.pdf` | `200`, `application/pdf` |
| A file name that is not in the bucket | `403` |
| The bucket itself (a list of its files) | `403 AccessDenied` |

Public read gives a file to anyone who has its exact address. It does not
show the list of files in the bucket.

If the link returns `AccessDenied`, the bucket is still private or the file
name is wrong. Check the policy on the **Access** tab, and copy the link from
the menu of the file again.

The bucket uses only object storage: the size of the files, here less than
half a megabyte. A bucket uses no CPU, no memory, and no public IP address.

## Stop sharing

To stop sharing, open **Change access** again and choose **Private**. You can
also delete the file.

To delete a file, open its **⋯** menu and choose **Delete**. To delete the
bucket with everything in it, click **Delete bucket** and type the bucket
name to confirm. After the bucket is deleted, its links return `404`.

## Related tutorials

- [Create an S3 bucket and access keys](s3-bucket-quickstart.md)
- [Use an S3 bucket from an app](s3-bucket-from-app.md)
- [Create an S3 bucket from chat](../ai-agents/agent-s3-bucket.md)
- [Object storage](../../object-storage.md)
