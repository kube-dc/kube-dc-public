# Security restrictions

A Project shares the underlying hosts with other tenants. Platform policies
limit which host resources a workload can request. Your operator may enable
stricter checks for individual Projects. A Managed Cluster has a separate
Kubernetes API and its own workload policies.

## Pod security

To prevent workloads from compromising the shared infrastructure, certain Pod configurations are restricted in all Project backing namespaces.

### What's restricted

| Feature | Why it's blocked | What to use instead |
|---------|-----------------|-------------------|
| **Host path volumes** | Grants direct access to the node's filesystem, allowing reads/writes to host data | Use **PersistentVolumeClaims** for persistent storage, **ConfigMaps** or **Secrets** for configuration, **emptyDir** for temporary scratch space |
| **Privileged containers** | Grants full root-level access to the host, bypassing all security boundaries | Run your container with standard, unprivileged settings. Most applications work without privileges |
| **Host networking** | Exposes the node's network interfaces and bypasses network isolation | Use standard pod networking with **Services** (ClusterIP, LoadBalancer) to expose your workloads |
| **Host PID** | Allows visibility into all processes on the node, including other tenants | Use standard process isolation. Your container sees only its own processes |
| **Host IPC** | Shares the node's inter-process communication namespace | Use standard IPC. Containers in the same pod can already communicate through shared volumes or localhost |

### Prepare a workload for restrictive admission

Set the security context in the Pod template. Include every application
container, sidecar and init container. Use an image that supports a nonzero
UID and make its data directories writable by that UID. For example, this
template runs a web process that listens on port 8080.

```yaml
spec:
  template:
    spec:
      automountServiceAccountToken: false
      securityContext:
        runAsNonRoot: true
        runAsUser: 10001
        seccompProfile:
          type: RuntimeDefault
      containers:
        - name: web
          image: registry.example.org/web:v1
          ports:
            - containerPort: 8080
          securityContext:
            allowPrivilegeEscalation: false
            capabilities:
              drop: ["ALL"]
```

Replace the example image and UID with values your image supports. If the
workload calls the Kubernetes API, use a dedicated service account with the
permissions and token projection it needs. Test the next rollout in a
development Project with the same policies. An existing Pod can keep running
even when admission would reject a replacement. Check the ReplicaSet or Job
events for a failed Pod creation.

### What you can do

These restrictions protect the shared platform while preserving the common
workflows a Project is designed for:

- **Deploy containers**: Pods, Deployments, StatefulSets, DaemonSets, Jobs, CronJobs *(platform-managed CronJobs in a Project, such as a Managed Cluster's etcd backup, cannot be changed or deleted)*
- **Run controllers**: Leases for leader election between replicas (`coordination.k8s.io`), as used by client-go `leaderelection` and most operators
- **Manage storage**: PersistentVolumeClaims (block storage), emptyDir, ConfigMaps, Secrets
- **Expose services**: LoadBalancer, ClusterIP, Ingress, Gateway API routes
- **Create virtual machines**: KubeVirt VMs with full lifecycle management (start, stop, restart, migrate, console, VNC)
- **Managed Clusters**: Create and scale separate Kubernetes clusters within your Project
- **View logs**: `kubectl logs` works normally for all your pods
- **Monitor resources**: `kubectl top pods` for resource usage metrics
- **Manage certificates**: Request `ManagedCertificate` resources; Project admins
  can also create namespaced cert-manager Issuers and Certificates (dns01, CA,
  self-signed, or HTTP-01 through their own ingress). Gateway route certificates
  come from the platform
- **Configure autoscaling**: HorizontalPodAutoscalers for automatic scaling
- **Backups**: Use the backup controls provided by supported managed services, such as [Managed services](managed-services.md) and [Managed Clusters](cluster-management.md)

:::tip
If you receive a message like *"hostPath volumes are not allowed in project
namespaces"* when creating a Pod, replace the restricted feature with one of the
alternatives above.
:::

:::info Need cluster-scoped control?
A Project is backed by one governed namespace on the shared platform. Project
users cannot create namespaces, CRDs, ClusterRoles, or StorageClasses.
NetworkPolicy is not offered as a Project self-service
control. Use a [Managed Cluster](provisioning-cluster.md) when an application
needs its own Kubernetes API, operators, CRDs, multiple namespaces, or
cluster-scoped administration.
:::

## Resource annotations

System-managed annotations on **Projects**, **Organizations**, and **Organization Groups** are read-only for users. These annotations are used internally for billing, network configuration, and controller state.

**What this means:**
- You **cannot** add, change, or remove annotations on these resources
- With the appropriate Organization role, you can still create and delete
  Projects, manage Organization Groups, and update their supported specs

:::info
If you need an annotation changed (for example, a network configuration override), contact your platform administrator.
:::

## Network isolation

Every project operates within its own isolated virtual network (VPC). This provides strong security boundaries between projects.

### Project-level isolation

- **No direct private cross-Project traffic by default**: Workloads communicate across Projects only through an explicitly exposed endpoint and any required platform allowlist
- **Overlapping IPs**: Different Projects can use the same internal IP ranges without conflict
- **Project-owned addresses**: EIPs and FIPs belong to one Project; an EIP can be cloud-internal or public

### Egress restrictions

Egress isolation prevents a Project from reaching another tenant through the
platform's shared external segments. Normal internet egress still uses the
Project gateway, while Project-owned EIPs and configured allowlist destinations
remain reachable.

If a required private or platform address is blocked, contact your platform
administrator with the destination IP or CIDR and the business reason for an
allowlist exception.

## RBAC and access control

Access to resources within a project is controlled by your assigned role. See [User and group management](team-management.md) for details on roles and permissions.

### Role summary

| Role | Create workloads | Manage RBAC | Read raw Kubernetes Secrets | VM console |
|---|---|---|---|---|
| `admin` | Yes | Yes | Yes | Yes |
| `developer` | Yes | No | Yes | Yes |
| `project-manager` | No | No | Yes | Yes |
| `user` | No | No | No | No |

This table covers raw Kubernetes `Secret` access. [Secrets Manager](secrets-manager.md)
has a separate permission model for `ManagedSecret` metadata and stored values.

### Shell access

**Containers:** `kubectl exec` and `kubectl attach` are **blocked in Project backing namespaces by design**. Standard project roles do not grant them, and an admission policy enforces the restriction even for custom roles that would add the permission.

For administrative tasks against your application's filesystem, run a **Job** that mounts the same volume (see the WP-CLI and backup Jobs in [Deploy a WordPress stack](deploy-wordpress-stack.md)). Jobs are first-class in Projects and cover install, migration and backup workflows.

**For virtual machines**, use the **VM console** or **VNC**. Both are available to the Admin, Developer, and Project Manager roles:

```bash
# Access VM console
virtctl console my-vm

# Access VM VNC
virtctl vnc my-vm
```

:::info
For your own VMs, use the console or VNC access provided by KubeVirt. For containers, use `kubectl logs` and Jobs.
:::

## Managed Cluster maintenance

A management controller update can replace the API server Pods for your
Managed Cluster. Existing watches and streaming sessions may reconnect.
Check your cluster endpoint and worker readiness after the window. If a
client cannot reconnect, report the cluster name, Project, time and error
to the operator. Keep tokens, kubeconfigs and Secret values out of tickets.

The Managed Cluster encryption option covers selected Kubernetes resources
in the cluster datastore. Secrets are the default selection. Application
volumes and database contents need their own protection. Changing a
controller version does not enable encryption or migrate your stored data.

## Resource quotas

Each project may have resource quotas that limit the total CPU, memory, and storage your workloads can consume. If you hit a quota limit, you'll see an error like:

```
Error from server (Forbidden): pods "my-pod" is forbidden: exceeded quota
```

To check your project's current quota usage:

```bash
kubectl get resourcequota -n <backing-namespace>
```

If you need more resources, contact your organization administrator to adjust the project quota, or reduce usage by scaling down or deleting unused workloads.

## Troubleshooting

**"hostPath volumes are not allowed in project namespaces"**

Your pod spec uses a `hostPath` volume. Replace it with a `PersistentVolumeClaim` or `emptyDir`:

```yaml
# Instead of this:
volumes:
  - name: data
    hostPath:
      path: /data

---
# Use this:
volumes:
  - name: data
    persistentVolumeClaim:
      claimName: my-pvc

---
# Or for temporary scratch space:
volumes:
  - name: data
    emptyDir: {}
```

**"Privileged containers are not allowed in project namespaces"**

Your container has `securityContext.privileged: true`. Remove this setting. Most applications run without privileges:

```yaml
# Remove this from your container spec:
securityContext:
  privileged: true    # ← delete this line
```

A Project may also reject `NET_ADMIN` and `NET_RAW`. For an external
endpoint, request a LoadBalancer Service or attach a Floating IP to an
eligible target. The platform programs the network. Your container can run
with all capabilities dropped. Ask the operator to review software that
needs to manage interfaces or routes.

**"hostNetwork is not allowed in project namespaces"**

Your pod uses `hostNetwork: true`. Use a `Service` to expose your workload instead:

```yaml
# Instead of hostNetwork, expose the workload with a Service:
apiVersion: v1
kind: Service
metadata:
  name: my-service
spec:
  type: LoadBalancer    # use ClusterIP for Project-internal access
  selector:
    app: my-app
  ports:
    - port: 80
      targetPort: 8080
```

**"hostPID is not allowed in project namespaces"**

Your pod uses `hostPID: true`. Remove this setting. With standard process isolation, your container sees only its own processes, which is enough for most workloads.

**"hostIPC is not allowed in project namespaces"**

Your pod uses `hostIPC: true`. Remove this setting. Containers in the same pod can communicate through shared volumes or localhost without host IPC.

**"Modifying annotations on this resource is not allowed"**

You attempted to change an annotation on a Project, Organization, or OrganizationGroup. These annotations are managed by the platform and cannot be modified by users. Contact your platform administrator if a change is needed.

**Cannot reach an external service**

Your project may have egress network isolation enabled. This restricts outbound traffic to your project's own external IPs. Contact your platform administrator to add the target IP or CIDR range to your project's egress allowlist.

**"exceeded quota"**

Your project has reached its resource limit. Check current usage with `kubectl get resourcequota -n <namespace>` and free up resources or request a quota increase from your organization administrator.

## Next steps

- [Core concepts](core-concepts.md): Understand the Kube-DC hierarchy
- [User and group management](team-management.md): Manage roles and permissions
- [Deploy your first application](deploy-first-app.md): Get started with workloads
- [Networking overview](networking-overview.md): Learn about project networking and external IPs
- [Service exposure](service-exposure.md): Expose workloads through LoadBalancer, Ingress, and Gateway API
