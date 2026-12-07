---
title: Get a preview address for every pull request
description: Turn on previews in an Application that Kube-DC builds from GitHub. Each pull request gets its own app on its own HTTPS address, and closing the pull request removes it.
sidebar_position: 29
wrapperClassName: tutorial-page
---

# Get a preview address for every pull request

This tutorial is for a Project member who deploys an app from GitHub with
Kube-DC. After you read it, you can get a separate preview app, with its own
HTTPS address, for each pull request.

You add two lines to the Application: `previews:` and `enabled: true`. Kube-DC
then builds every pull request from a branch of the repository into its own
app, `<app>-pr-<n>`. Closing the pull request removes the preview. On
kube-dc.cloud, the preview was ready about nine minutes after the pull request
opened. It was gone within 12 seconds after the pull request closed.

## Before you start

You need the following:

- An Application that Kube-DC builds from GitHub. See
  [Deploy an app from GitHub with HTTPS](deploy-from-github.md). This example
  uses `reels-site`, built from `kube-dc/reels-demo-app` into the managed
  registry `reels-registry`.
- `kubectl` for your Project: open your Project and click
  **Open project console**.

## Turn on previews

1. Add `previews` to the Application in `app.yaml`:

   ```yaml
   apiVersion: apps.kube-dc.com/v1alpha1
   kind: Application
   metadata:
     name: reels-site
   spec:
     source:
       github:
         repository: kube-dc/reels-demo-app
         branch: main
     image:
       registry:
         managedService:
           name: reels-registry
     run:
       port: 8080
     previews:
       enabled: true
   ```

   ![The Project console shows the end of app.yaml with previews enabled: true](../../images/tutorials/pr-previews-1-manifest.jpg)

2. Apply the file with this command:

   ```bash
   kubectl apply -f app.yaml
   ```

## Open a pull request

1. Open a pull request from a branch of the repository. In this example, the
   pull request changes the version on the page from 1.0 to 2.0.
2. In the console, open **Applications**.
3. Open the app and select **Previews**. The preview of the pull request shows
   in the list while it builds.

![The Previews tab of reels-site lists reels-site-pr-2 for pull request #2 as Building](../../images/tutorials/pr-previews-2-building.jpg)

When the preview is ready, it has its own address.

![The Previews tab shows reels-site-pr-2 as Ready with its address and its removal time](../../images/tutorials/pr-previews-3-ready.jpg)

The preview shows the version from the pull request. The main app keeps
version 1.0.

![The preview on its HTTPS address shows Hello from Kube-DC.cloud, version 2.0](../../images/tutorials/pr-previews-4-preview-page.jpg)

The preview address has the form
`<app>-pr-<n>-<organization>-<project>.<domain>`:

- `<app>`: the name of the Application.
- `<n>`: the number of the pull request.
- `<organization>` and `<project>`: the names of your Organization and Project.
- `<domain>`: the domain of your Kube-DC installation, for example `kube-dc.cloud`.

A commit on the pull request builds the preview again.

## Close the pull request

Close the pull request. Kube-DC removes the preview, and the **Previews** tab
shows no previews.

![The Previews tab after the pull request closed shows no previews](../../images/tutorials/pr-previews-5-removed.jpg)

## Resource use

Previews use these resources from your plan:

- **Pods**: each preview runs one pod with the settings of the app, from the
  pool of your Project.
- **Builds**: each preview build runs in a build pod like the app's, with
  200m CPU and 1 GiB requested for each attempt.
- **Lifetime**: a preview goes away 72 hours after its last build, unless you
  keep it longer. Set `previews.hours`, or select
  **Keep at least 72 hours from now** on the **Settings** tab of the preview.
- **Limit**: at most 20 previews run in each Project.
- **Public IPv4**: none. Previews use the shared HTTPS gateway.

## Troubleshooting

Use these checks when a preview does not work:

- **No preview appears**: Kube-DC builds previews for pull requests from
  branches of the repository. A pull request from a fork gets no preview.
- **The preview build fails on a secret**: a preview never reads the Secrets
  of the app. Create `<secret>-preview` with test values, for example a Stripe
  test key.
- **The preview needs data**: give each preview its own database with
  `previews.database`. It can be an empty database from a plan, or a copy of a
  managed database.

## Clean up

Close the pull request to remove its preview. To turn previews off, remove
`previews` from the Application and apply it again.

## Related pages

- [Deploy an app from GitHub with HTTPS](deploy-from-github.md)
- [Add environment variables and secrets to an app](app-env-and-secrets.md)
- [Roll back a deploy in one click](rollback-one-click.md)
- [Keep a preview alive longer from chat](../ai-agents/agent-keep-preview-longer.md)
- [Applications](../../applications.md)
