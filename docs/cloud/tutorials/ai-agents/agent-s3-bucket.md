---
title: Create an S3 bucket from chat
description: Ask an AI agent connected to Kube-DC to create an S3 bucket. The agent returns the bucket name, the endpoint, and the Secret that holds the access keys, without printing the keys.
sidebar_position: 31
wrapperClassName: tutorial-page
---

# Create an S3 bucket from chat

This tutorial is for a Project member who uses an AI agent, such as Claude
Code, with the Kube-DC MCP server. After you read it, you can ask the agent
for an S3 bucket and give its keys to an app. The keys stay out of the chat.

On kube-dc.cloud, the agent called the Kube-DC tools three times and answered
after about 17 seconds. The keys stayed in a Secret.

## Before you start

Connect the agent to your Project at the full Project address. Creating a
bucket changes the Project, so the read-only address does not work. See
[Connect Claude Code to your Project](../get-started/connect-claude-code.md).

## Ask for the bucket

In your message, tell the agent not to print the keys. Send a message like
this one:

```text
Create an S3 bucket called reels-assets. Wait until it is ready, then answer in four short lines: the full bucket name, the endpoint, and where its access keys are. Do not print the keys.
```

![The agent reports the bucket with the status Bound, its endpoint, and the Secret reels-assets that holds the access keys](../../images/tutorials/agent-s3-bucket-1-bucket.jpg)

In this example, the agent reports the following:

- **Bucket**: `<organization>-<project>-reels-assets`, with the status
  `Bound`.
- **Endpoint**: `rook-ceph-rgw-my-store.rook-ceph.svc`. This is an address
  inside the cluster, so only apps that run in the cluster can reach it.
- **Access keys**: in the Kubernetes Secret `reels-assets`, in the namespace
  of the Project. The agent did not read or print the keys.

The full bucket name is `<organization>-<project>-<name>`. In this name,
`<organization>` and `<project>` are the names of your Organization and
Project, and `<name>` is the short name you asked for. S3 tools need the full
name. The Secret has the short name of the bucket.

From your own computer, use the public S3 endpoint with the same keys. On
kube-dc.cloud, it is `https://s3.kube-dc.cloud`. See
[Create an S3 bucket and access keys](../data-services/s3-bucket-quickstart.md).

## Give the keys to an app

Send a message like this one:

```text
How does my app get those keys without me copying them? Three short lines.
```

The agent explains that, when it deploys an app, it sets
`envFromSecrets: ["reels-assets"]`. Every key of that Secret becomes an
environment variable of the app. Nobody copies a key, and no key appears in
the chat. The agent did not read the Secret, so it did not confirm the
variable names.

![The agent explains that envFromSecrets with the Secret name turns each key into an environment variable of the app](../../images/tutorials/agent-s3-bucket-2-keys-to-app.jpg)

## Resources used

A bucket uses object storage. The Dev Pool
includes 20 GB, the Pro Pool 100 GB, and the Scale Pool 500 GB. An empty
bucket uses none of it.

## Common problems

The following problems can occur:

- **You need the keys yourself.** Open the bucket in the console, go to
  **Access**, and click **Reveal bucket credentials**. The values hide again
  after one minute, and each reveal is audited.
- **The agent asks you to sign in.** The MCP server needs authentication
  first. Type `/mcp`, select the server, and select **Authenticate**.
- **Your S3 tool returns `NoSuchBucket`.** Use the full bucket name, not the
  short one.

## Delete the bucket

To delete the bucket when you are done, open it in the console and click
**Delete bucket**. This can remove all objects in the bucket.

## Related tutorials

- [Create an S3 bucket and access keys](../data-services/s3-bucket-quickstart.md)
- [Use an S3 bucket from an app](../data-services/s3-bucket-from-app.md)
- [Object storage](../../object-storage.md)
