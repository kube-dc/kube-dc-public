---
title: Roll back a deploy in one click
description: Open an Application in the Kube-DC console, go to Builds & releases, and click Roll back to this release next to an earlier release. Resume deploys brings the newest release back.
sidebar_position: 80
wrapperClassName: tutorial-page
---

# Roll back a deploy in one click

This tutorial is for a Project member who runs an Application in Kube-DC.
After you read it, you can return the app to an earlier release from the
console, and later bring the newest release back.

You open the Application, go to **Builds & releases**, and click
**Roll back to this release** next to the release that you want. There is no
dialog and no YAML to edit. Kube-DC pins the app to that release. On
kube-dc.cloud, the earlier release was current 16 seconds after the click, and
the address of the app served the earlier version again.

## Before you start

You need a Project with an Application that has at least two releases. Every
change of the image, or of the settings that reach the pods, is a release.

This example uses the Google sample `hello-app`, which prints its version.
Release 1 ran `hello-app:1.0`. Release 2 runs `hello-app:2.0` with this
Application:

```yaml
apiVersion: apps.kube-dc.com/v1alpha1
kind: Application
metadata:
  name: reels-hello
spec:
  source:
    image:
      reference: gcr.io/google-samples/hello-app:2.0
  run:
    type: Web
    port: 8080
```

The app runs its second release, and its address answers with version 2.

![The address of the app shows Hello, world! Version: 2.0.0](../../images/tutorials/rollback-one-click-1-version-2.jpg)

## Find the releases

1. In the console, open **Applications**.
2. Click the Application.
3. Open the **Builds & releases** tab.

The **Releases** table lists every release, newest first. The release that
runs has the mark **Current**.

![The Builds & releases tab shows release 2 as Current with hello-app:2.0 and release 1 with hello-app:1.0](../../images/tutorials/rollback-one-click-2-releases.jpg)

## Roll back

1. In the row of the earlier release, click **Roll back to this release**. In
   a narrow window, scroll the table sideways to reach the button.

   ![The row of release 1 with the button Roll back to this release](../../images/tutorials/rollback-one-click-3-button.jpg)

2. The page shows **Pinned to release 1**, and the row gets a **Pinned**
   label. There is nothing to confirm.

   ![The page shows Pinned to release 1 and a Resume deploys button, and release 1 has the Pinned label](../../images/tutorials/rollback-one-click-4-pinned.jpg)

3. Wait for **Current** to move to the earlier release. On kube-dc.cloud, this
   took 16 seconds.

   ![Release 1 is Current and Pinned](../../images/tutorials/rollback-one-click-5-current.jpg)

The **Overview** tab shows the status **Rolled back** and the release that
runs.

![The Overview tab shows the status Rolled back and running release 1](../../images/tutorials/rollback-one-click-6-overview.jpg)

The address serves version 1 again.

![The address of the app shows Hello, world! Version: 1.0.0](../../images/tutorials/rollback-one-click-7-version-1.jpg)

While the app is pinned, the console says: "New builds wait until you resume
deploys."

## Resume deploys

To bring the newest release back, click **Resume deploys**. On kube-dc.cloud,
release 2 was current again 16 seconds later.

![After Resume deploys, release 2 is Current again](../../images/tutorials/rollback-one-click-8-resumed.jpg)

The address shows each version in turn:

```text
before the rollback        after the rollback         after Resume deploys
Hello, world!              Hello, world!              Hello, world!
Version: 2.0.0             Version: 1.0.0             Version: 2.0.0
```

## Resource use

A rollback adds nothing to your plan. It replaces the pods of the app with
pods of the earlier release. The Application object itself is free.

## Troubleshooting

Use these checks when the rollback does not work as expected:

- **There is no Roll back button**: the current release has none. An app with
  one release has nothing to go back to.
- **The button is cut off**: in a narrow window, the table is wider than the
  card. Scroll it sideways.
- **A build does not go live**: the app is still pinned. Click
  **Resume deploys**, and the newest release rolls out.
- **The data is still in the shape of the later release**: a rollback changes
  the image and the settings, not your data. A database migration that already
  ran stays. Write migrations that the earlier release can work with.

## Clean up

To delete the example, run this command:

```bash
kubectl delete app reels-hello
```

## Related pages

- [Roll back a bad deploy from chat](../ai-agents/agent-rollback.md)
- [Run a background worker next to your web app](background-worker.md)
- [Add environment variables and secrets to an app](app-env-and-secrets.md)
- [Run a database migration from chat](../ai-agents/agent-database-migration.md)
- [Rollback](../../rollback.md)
