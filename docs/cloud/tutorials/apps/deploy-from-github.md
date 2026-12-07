---
title: Deploy an app from GitHub with HTTPS
description: Write one Application that names a GitHub repository, a branch, and the Project's managed registry. Kube-DC builds the Dockerfile, rolls out the app, and gives it an HTTPS address.
sidebar_position: 26
wrapperClassName: tutorial-page
---

# Deploy an app from GitHub with HTTPS

This tutorial is for a Project member who keeps an app with a `Dockerfile` in
a GitHub repository. After you read it, you can deploy the app from the
repository and publish it on an HTTPS address.

You write an Application that names the repository, the branch, and the
Project's managed registry, and you apply it. Kube-DC builds the repository's
`Dockerfile` and pushes the image to the registry. Then it rolls out the app
and publishes it on an HTTPS address with a certificate. On kube-dc.cloud, the
first build took 9 minutes 57 seconds. The address answered 654 seconds after
`kubectl apply`.

## Before you start

You need the following:

- A Project, and `kubectl` for it: open your Project and click
  **Open project console**.
- A GitHub repository with a `Dockerfile` at its root, where you are an admin.
  This example uses the public demo repository `kube-dc/reels-demo-app`, a
  small Node.js page that listens on port 8080.
- The platform's GitHub App, installed on the repository.
- The repository variable `KUBE_DC_ORGANIZATION`, set to your Organization.
  It is the consent of the repository admins that your Organization may build
  the repository.
- A managed registry in the Project for the built images. This example uses a
  `registry-development` registry named `reels-registry`: one instance, 250m
  CPU, 512 MiB, and 10 GiB. On kube-dc.cloud, it was Ready in about a minute.

To set the repository variable with the GitHub CLI, run this command:

```bash
gh variable set KUBE_DC_ORGANIZATION -R <owner>/<repo> -b <organization>
```

- `<owner>/<repo>`: the GitHub repository, for example `kube-dc/reels-demo-app`.
- `<organization>`: the name of your Organization.

## Write the app manifest

The Application names the repository, the branch, the registry, and the port.
Save it as `app.yaml`:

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
```

![The Project console shows app.yaml with the GitHub source and the managed registry](../../images/tutorials/deploy-from-github-1-manifest.jpg)

## Apply the manifest

To create the app, run this command:

```bash
kubectl apply -f app.yaml
```

![kubectl apply reports that the application reels-site is created](../../images/tutorials/deploy-from-github-2-apply.jpg)

## Follow the build

1. In the console, open **Applications**.
2. Open the app. The **Overview** shows each step: Source, Registry, Build,
   Release, Rollout, and Address.

Source and Registry are done within seconds. The build runs in a pod in your
Project.

![The Overview of reels-site during the build, with Source and Registry done and Build waiting](../../images/tutorials/deploy-from-github-3-building.jpg)

When the build is done, the app rolls out and gets its address.

![The Overview of reels-site with every step done and 1 of 1 replicas ready](../../images/tutorials/deploy-from-github-4-ready.jpg)

## Open the address

Open the address from the **Address** step. The page shows
"Hello from Kube-DC.cloud, version 1.0".

![The app on its HTTPS address shows Hello from Kube-DC.cloud, version 1.0](../../images/tutorials/deploy-from-github-5-page.jpg)

The address has the form `<app>-<organization>-<project>.<domain>`, unless
your Organization has its own domain:

- `<app>`: the name of the Application.
- `<organization>` and `<project>`: the names of your Organization and Project.
- `<domain>`: the domain of your Kube-DC installation, for example `kube-dc.cloud`.

The app gets the address through the shared gateway, so it uses no public IP.

## Builds after the first one

After the first build, Kube-DC builds and deploys every push to the branch as
a release. The **Builds & releases** tab and `kubectl get appbuild` list the
builds. GitHub shows a `kube-dc` check run on each commit.

## Resource use

The app uses these resources from your plan:

- **Build**: it runs in a pod in your Project and counts against its quota.
  Each attempt requests 200m CPU and 1 GiB of memory.
  It may use up to 2 CPU, 2 GiB of memory, and 26 GiB of disk, for at most 60 minutes.
- **App**: one pod with the default size, like any Application.
- **Registry**: a managed service, billed like any managed service.
- **Public IPv4**: none.

## Troubleshooting

Use these checks when a step does not finish:

- **The Source step says that the repository is not built**: set
  `KUBE_DC_ORGANIZATION` on the repository. Check that the GitHub App is
  installed on it.
- **The Registry step waits**: the registry is still in creation. The first
  build starts when the registry is Ready.
- **The build fails**: the **Build** step names the failure, and **Build log**
  shows it. Kube-DC does not retry a failure in your code. Fix it and push, or
  click **Build again**. The running release keeps serving.
- **The app starts but never becomes ready**: `run.port` must be the port your
  app listens on. With a `Dockerfile`, the app does not get it as `$PORT`.

## Clean up

To delete the app, run this command:

```bash
kubectl delete app reels-site
```

Delete the registry too if nothing else uses it.

## Related pages

- [Get a preview address for every pull request](pr-previews.md)
- [Add environment variables and secrets to an app](app-env-and-secrets.md)
- [Roll back a deploy in one click](rollback-one-click.md)
- [Deploy from GitHub](../../deploy-from-github.md)
