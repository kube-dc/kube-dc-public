import {CloudResourceModelDiagram} from '@site/src/components/Workspace/ResourceModel';

# Core concepts

A team at Acme wants developers to deploy freely in development and have
read-only access in production. The team can use one **Organization**, two
**Projects**, and a different role for the same group in each Project.
The Projects share a bill and have separate permissions and private networks.

## The resource model

<details data-github-only>
<summary>Diagram source for GitHub</summary>

```mermaid
flowchart TB
    accTitle: Resource model
    accDescr: The Organization shares identity, billing, and quota. Each Project has its own backing namespace and private network.
    org[Organization] --> project[Project]
    project --> apps[Applications]
    project --> vms[Virtual machines]
    project --> services[Networking, storage, and databases]
    project --> clusters[Managed Clusters with a separate Kubernetes API]
```

</details>

<CloudResourceModelDiagram />

### Organization: identity and billing scope

An Organization owns membership, sign-in, billing, and shared quota.
Invite a person once and use [Organization Groups](team-management.md) to
manage access as people join or leave a team. Your provider can connect an
external identity provider to the Organization's sign-in realm.

### Project: the working boundary

A Project determines where you deploy and what you can change. Kube-DC
creates a Kubernetes namespace for the Project, attaches a private network,
and applies the Project's role assignments and resource limits.

In Acme's case, the same developers sign in once and select a Project.

| Project | Backing namespace | Example access for the developers |
|---|---|---|
| `development` | `acme-development` | Deploy a new build and inspect its logs |
| `production` | `acme-production` | Inspect the live release with a read-only role |

The console shows the Project name. Kubernetes tools show the backing
namespace, which follows the pattern `{organization}-{project}`. Check the
namespace in your current context before you change a deployment.

```bash
kubectl config view --minify -o jsonpath='{..namespace}'
```

For development at Acme, expect `acme-development`. If you see another name
or an empty result, [select the intended Project kubeconfig](cli-kubeconfig.md)
before continuing.

### Resources that belong to a Project

A Project can contain Pods, Jobs, Services, VMs, volumes, buckets, and
managed databases. A Managed Cluster also belongs to the Project. Its worker
VMs use Project capacity, while the applications you install **inside** that
cluster use its own Kubernetes API.

## Choose a deployment mode

Check what your software needs to create. A chart that installs a Deployment,
a Service, and a volume claim can usually run directly in a Project. A chart
that also installs a custom resource definition (CRD) needs a Managed Cluster.

| Decision | Deploy directly in a Project | Deploy in a Managed Cluster |
|---|---|---|
| Where do I connect? | Shared platform API with the Project kubeconfig | Separate API with the cluster kubeconfig |
| Where can I deploy? | One backing namespace | Namespaces you create in the cluster |
| What can I install? | Supported namespaced resources and unprivileged workloads | Operators, CRDs, admission webhooks, and cluster-wide roles |
| What do I manage? | Workloads and their resource requests | Workloads, worker pool sizes, and upgrade timing |

To move between targets, redeploy against the destination API. Plan how
to transfer persistent data, recreate Helm releases, and switch DNS and
IP addresses before you move traffic.

## How isolation works

The platform checks your role and the Project's admission rules for each
change. A Project administrator can delegate permissions within their own
authority. A custom role cannot override admission rules. For example,
Projects block `kubectl exec` and `kubectl attach`. Use `kubectl logs` to
inspect a container and a Job to run an administrative task.

The Organization's quota covers all its Projects. A Project can also have a
smaller cap. A new workload must fit within both limits. See
[Billing and usage](billing-usage.md) to check capacity.

### Project networks

Each Project has a private network. Acme can reuse an internal address range
in both Projects because the platform blocks direct routing between them
by default. A role in both Projects gives a person API access in each one.
It does not open a network path between their workloads.

To accept connections from outside a Project, choose an explicit
[service exposure method](service-exposure.md). The platform manages network
policy on the shared cluster. Use a Managed Cluster if you need to create
your own Kubernetes NetworkPolicies.

## Kubernetes-native APIs

The provider installs the APIs for platform services. You create instances,
such as a database or certificate, through the console, the `kube-dc` CLI, or
Kubernetes tools. Terraform, an external [GitOps controller](gitops.md), and
[AI assistants](ai-ide-integration.md) can use the same Project access.

For a Helm chart, check the rendered resources against four requirements.

1. The Project supports every API the chart uses.
2. All resources fit in the Project's backing namespace.
3. Your role permits each operation.
4. The Pods meet the Project's security policy.

See [Projects](kubernetes-projects.md) for the full compatibility checks,
including restrictions on StorageClasses, privileged Pods, and host access.

## Next steps

- [Create your first Project](first-project.md) to run a namespaced workload.
- [Provision a Managed Cluster](provisioning-cluster.md) for cluster-wide control.
- [Compare platform capabilities](core-features.md) to plan the services around your workload.
