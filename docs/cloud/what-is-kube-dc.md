import {FirstApplicationDiagram} from '@site/src/components/Workspace/ResourceModel';

# What is Kube-DC?

Kube-DC is a cloud platform for running applications, virtual machines, and
databases. Your provider operates the underlying Kubernetes infrastructure.
Your team can deploy a web app straight into a **Project** and give it an HTTPS
address without setting up a cluster.

## What you can run

Suppose you have a container image for a web server called `hello`. You want
people to open it in a browser. In a Project with Applications enabled, you
supply the image, the port the server listens on, and whether the app should
be public.

<details data-github-only>
<summary>Diagram source for GitHub</summary>

```text
Container image on port 8080
└── Application named hello (public)
    ├── Deployment runs the Pods
    ├── Service directs traffic to ready Pods
    ├── HTTPS address gives visitors a URL
    └── Release history lets you roll back
```

</details>

<FirstApplicationDiagram />

When the app is ready, open its URL. The shared gateway handles HTTPS, so
this example needs no dedicated public IP. To try it with the same image
and port, follow [Deploy your first application](deploy-first-app.md).

Other workloads have different starting points.

- **Existing manifests or Helm charts** — Apply them with your
  [Project kubeconfig](cli-kubeconfig.md). Check the
  [Project restrictions](kubernetes-projects.md) first.
- **Software that needs its own operating system** — Create a
  [Linux or Windows virtual machine](creating-vm.md) with a persistent disk.
- **A database or cache** — Choose a plan from the provider's
  [managed services catalog](managed-services.md).
- **Software that installs Kubernetes operators** — Provision a
  [Managed Cluster](provisioning-cluster.md) with its own API.

## The mental model

Your **Organization** is the account your team shares. Each **Project** gives
a team or environment its own workspace. For example, you can test the next
version of `hello` in a development Project while customers use the version
in production.

If you administer the Organization, open its overview to see the Projects,
who belongs to the Organization, and how much of the shared capacity is in use.

![Organization overview with members, running Pods, shared capacity, and the Project list](images/kube-dc-manage-org-view.png)

## Kubernetes-native management

The console and Kubernetes tools work with the same resources. If you create
`hello` in the console, you can check its status and URL from a terminal
connected to the same Project.

```bash
kubectl get application hello
```

Look for **Ready** and the URL. If the certificate is still being issued,
the URL can stay empty for a few minutes. The [deployment guide](deploy-first-app.md)
explains how to follow the rollout. You can also use
[an AI coding assistant](ai-ide-integration.md) with your Project permissions.

## Next steps

- [Create your first Project](first-project.md) if you need a workspace.
- Read [Core concepts](core-concepts.md) to plan access and separate environments.
- Use [Platform capabilities](core-features.md) to choose compute, storage,
  and networking for your workload.
