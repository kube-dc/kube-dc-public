import {AccessOptionsDiagram} from '@site/src/components/Workspace/ResourceModel';

# Platform capabilities

Use this guide to choose the resources for a workload. A public web store,
for example, might use an Application for its storefront, a managed database
for orders, and an object bucket for product photos. Only the storefront
needs a public address.

The available plans, network pools, and optional services depend on your
provider. [Core concepts](core-concepts.md) explains how access and quota
apply to the resources you choose.

## Projects

Start with a [Project](kubernetes-projects.md) if your manifests fit in one
namespace. You can run Deployments, StatefulSets, Jobs, and autoscalers,
attach storage, and connect to managed services. For a Helm chart, check
the resources it creates before installation. Project users cannot create
namespaces, CRDs, ClusterRoles, StorageClasses, or NetworkPolicies.

## Managed Clusters

[Provision a Managed Cluster](provisioning-cluster.md) if you need to install
operators, run privileged software, create multiple namespaces, or control
Kubernetes versions. Size the worker pools against the parent Project's
remaining quota. Each worker runs as a VM in that Project.

## Applications

Choose a [deployment method](deploy-options.md) based on what you already have.

| Starting point | How to deploy | What you control |
|---|---|---|
| A published container image | [Create an Application](deploy-first-app.md) | Image, port, resource settings, and visibility |
| A GitHub repository | [Connect a branch](deploy-from-github.md) if the provider offers builds | Builds on push and optional pull request previews |
| Manifests or a Helm chart | Apply them with Kubernetes tools or [GitOps](gitops.md) | Individual resources, rollout strategy, and [service exposure](service-exposure.md) |

For an Application, Kube-DC keeps a release history. For manifests, your
deployment tool manages rollbacks. Set resource requests and limits explicitly
when the Project defaults do not fit your app.

## Virtual machines

[Create a Linux or Windows VM](creating-vm.md) for software that needs its
own guest operating system. Choose a CPU and memory size, an image, and a
persistent disk. You can [connect through the console](connecting-vm.md)
before you expose a network port. Check the [VM lifecycle guide](vm-lifecycle.md)
before you resize or delete a VM with persistent data.

## Managed services

Choose a database, cache, or message broker from the
[managed services catalog](managed-services.md). Compare plans by capacity,
replica count, backup policy, and supported operations. A single instance
can become unavailable during maintenance. For a production store, check
the failover behavior and how the application reconnects.

Create a service binding to deliver credentials to your application as a
Kubernetes Secret. Keep the database on the private network when only
Project workloads need it.

## Networking

Choose how clients reach each workload. The Project gateway handles
outbound traffic. Inbound access depends on the route or address you
configure.

<details data-github-only>
<summary>Diagram source for GitHub</summary>

```text
Workload
└── How should clients connect?
    ├── Private traffic within the Project → ClusterIP Service
    ├── Web traffic by hostname → Gateway route
    ├── Selected TCP or UDP ports → LoadBalancer Service
    └── One-to-one mapping for a VM → Floating IP
```

</details>

<AccessOptionsDiagram />

For the storefront, use a Gateway route for HTTPS and a private Service for
internal APIs. A LoadBalancer Service exposes selected ports on an external
address. A Floating IP maps an address to a VM. External addresses can come
from a cloud-internal pool or a public pool. Check which clients can reach
the pool before publishing a DNS record.

See [Networking overview](networking-overview.md),
[Service exposure](service-exposure.md), and
[External and floating IPs](public-floating-ips.md).

## Storage and data protection

| Data | Storage choice | What to check before a restore |
|---|---|---|
| VM disk or container filesystem | [Block volume](block-storage.md) | Which volume snapshot or backup contains the files |
| Photos and exports | [S3-compatible bucket](object-storage.md) | How you recover overwritten or deleted objects |
| Orders in a managed database | Database plan | Backup schedule, retention, and available recovery points |

A Managed Cluster etcd snapshot covers Kubernetes state. Plan separate
backups for files, objects, and database contents. Test each restore path
with the [data protection and recovery guide](backups-snapshots.md).

## Identity and security

- [Assign Project roles](team-management.md) to the teams that deploy and
  operate the workload. Check [Project security restrictions](security-restrictions.md)
  before granting additional permissions.
- Use [Secrets Manager](secrets-manager.md) for values such as third-party
  API tokens and [key management](kms.md) for cryptographic operations.
- Use [certificate management](certificate-manager.md) when a workload needs
  its own X.509 certificate.

## Billing and quota

Check [Billing and usage](billing-usage.md) before you add replicas, disks,
or cluster workers. Compare the Organization's remaining capacity with the
Project cap. If the Project cap is the limiting factor, ask an Organization
administrator to review it. The platform manages the underlying Kubernetes
quota objects.
