# Tutorials

Choose a path by what you want to operate. Most application work happens inside
a Project. Kubernetes platform software belongs in a Managed Cluster.

## First session

1. [Sign up and sign in](sign-up-login.md)
2. [Understand Organizations, Projects, and Managed Clusters](core-concepts.md)
3. [Create your first Project](first-project.md)
4. [Configure CLI access](cli-kubeconfig.md)
5. [Deploy your first application](deploy-first-app.md)

## Run an application in a Project

- [Projects](kubernetes-projects.md) explains the supported API boundary.
- [Deploy a WordPress stack](deploy-wordpress-stack.md) combines an app with managed services.
- [Service exposure](service-exposure.md) publishes HTTP, HTTPS, TCP, or UDP.
- [Scaling and performance](scaling-performance.md) sizes a workload from measurements.
- [Deploy from GitHub](deploy-from-github.md) builds and deploys a repository on every push, with pull request previews.
- [GitOps](gitops.md) delivers from an external controller or from CI.

The `{organization}-{project}` namespace backs each Project. Use the Project
name in prose, and the backing namespace only in YAML or in `kubectl` commands.

## Run a virtual machine

1. [Create a virtual machine](creating-vm.md)
2. [Connect to the VM](connecting-vm.md)
3. [Manage the VM lifecycle](vm-lifecycle.md)
4. [Choose block storage](block-storage.md)
5. [Configure external or floating IPs](public-floating-ips.md)

## Use managed data services

- [Managed services](managed-services.md): databases, caches, and brokers from the catalog
- [Credentials and rotation](postgresql-credentials.md)
- [Object storage](object-storage.md)
- [Secrets Manager](secrets-manager.md)
- [Key management](kms.md)
- [Data protection and recovery](backups-snapshots.md)

## Operate a Managed Cluster

Use a Managed Cluster when an application needs its own Kubernetes API,
operators, CRDs, multiple namespaces, or cluster-scoped administration.

1. [Provision a Managed Cluster](provisioning-cluster.md)
2. [Manage workers, storage, exposure, and upgrades](cluster-management.md)
3. [Install GitOps in the Managed Cluster](gitops.md#pattern-2-gitops-in-a-managed-cluster)

Managed Cluster workers consume quota from the parent Project.

## Manage access and security

- [User and group management](team-management.md)
- [Security restrictions](security-restrictions.md)
- [Certificate management](certificate-manager.md)

Organization admins manage membership and Project role assignments. Project
roles do not remove the platform admission policies that protect shared
infrastructure.

## Short tutorials

Each short tutorial shows one task, step by step, with screenshots from
kube-dc.cloud. The tutorials are grouped by topic:

### Get started

Sign in, connect tools, and set up Projects.

- [Connect Claude Code to your Project](tutorials/get-started/connect-claude-code.md)
- [Get your kubeconfig and run kubectl](tutorials/get-started/kubeconfig-and-kubectl.md)
- [Install the Kube-DC skills](tutorials/get-started/install-kube-dc-skills.md)
- [Namespaces and Projects](tutorials/get-started/namespaces-and-projects.md)
- [Give a teammate a role in one Project](tutorials/get-started/invite-teammate-project-role.md)
- [Create a Project for a client from chat](tutorials/get-started/agent-client-project.md)
- [Split dev and prod into two Projects](tutorials/get-started/split-dev-and-prod.md)
- [What you can test in the 14-day free trial](tutorials/get-started/free-trial-14-days.md)
- [Set a quota for one Project](tutorials/get-started/project-quotas.md)
- [Open a shell for your Project in the browser](tutorials/get-started/project-shell-in-browser.md)
- [Resize or downgrade your pool](tutorials/get-started/resize-or-downgrade-pool.md)

### AI agents

Work with your Project through an AI agent and the Kube-DC MCP server.

- [Create a PostgreSQL database from chat](tutorials/ai-agents/agent-create-postgres.md)
- [Find and fix a failing pod from chat](tutorials/ai-agents/agent-debug-pod.md)
- [Roll back a bad deploy from chat](tutorials/ai-agents/agent-rollback.md)
- [Give an agent read-only access](tutorials/ai-agents/agent-read-only-mode.md)
- [Check what is unhealthy from chat](tutorials/ai-agents/agent-whats-unhealthy.md)
- [Create a VM with a floating IP from chat](tutorials/ai-agents/agent-vm-floating-ip.md)
- [Check what is left in your pool from chat](tutorials/ai-agents/agent-whats-left-in-pool.md)
- [Create an S3 bucket from chat](tutorials/ai-agents/agent-s3-bucket.md)
- [Deploy an app with a database and HTTPS from chat](tutorials/ai-agents/agent-app-db-https.md)
- [Add a secret to an app without pasting it in chat](tutorials/ai-agents/agent-secret-no-paste.md)
- [Back up a database before a risky change](tutorials/ai-agents/agent-backup-before-change.md)
- [Restore a database backup from chat](tutorials/ai-agents/agent-restore-backup.md)
- [Deploy WordPress with a managed database from chat](tutorials/ai-agents/agent-wordpress.md)
- [Snapshot and restore a VM from chat](tutorials/ai-agents/agent-vm-snapshot.md)
- [Schedule a nightly job from chat](tutorials/ai-agents/agent-nightly-job.md)
- [Attach a bigger disk to a VM from chat](tutorials/ai-agents/agent-bigger-disk.md)
- [Find why an app is slow from its logs](tutorials/ai-agents/agent-why-is-checkout-slow.md)
- [Create a Managed Cluster from chat](tutorials/ai-agents/agent-kubernetes-cluster.md)
- [Restart a stuck app from chat](tutorials/ai-agents/agent-restart-app.md)
- [Run a database migration from chat](tutorials/ai-agents/agent-database-migration.md)
- [Open one VM port to the internet from chat](tutorials/ai-agents/agent-expose-vm-port.md)
- [Apply a Kubernetes manifest through your AI agent](tutorials/ai-agents/agent-apply-manifest.md)
- [Get answers from the Kube-DC docs through your agent](tutorials/ai-agents/agent-answers-from-docs.md)
- [Keep a preview alive longer from chat](tutorials/ai-agents/agent-keep-preview-longer.md)
- [Push an image to your private registry with your agent](tutorials/ai-agents/agent-push-to-registry.md)
- [Create Kafka, a topic, and a producer from one prompt](tutorials/ai-agents/agent-kafka-topic.md)
- [Stop a VM overnight from chat to free your pool](tutorials/ai-agents/agent-stop-vm-overnight.md)
- [Clean up unused resources safely with your agent](tutorials/ai-agents/agent-clean-up-unused.md)
- [Go from an empty Project to a live app in one conversation](tutorials/ai-agents/agent-empty-to-live-app.md)
- [Three prompts to save for on-call](tutorials/ai-agents/agent-oncall-prompts.md)
- [Move a Docker Compose app to Kube-DC with your agent](tutorials/ai-agents/agent-compose-to-kube-dc.md)
- [Agent limits and confirmations](tutorials/ai-agents/agent-confirmations-limits.md)
- [Make a staging copy of production from one prompt](tutorials/ai-agents/agent-staging-copy.md)
- [Ask your agent what uses your pool](tutorials/ai-agents/agent-what-uses-my-pool.md)
- [Scale up for a launch and back from chat](tutorials/ai-agents/agent-scale-for-launch.md)
- [Deploy a cron health check with your agent](tutorials/ai-agents/agent-cron-health-check.md)
- [Use one agent with two Projects safely](tutorials/ai-agents/agent-two-projects.md)
- [Audit a Project with your agent](tutorials/ai-agents/agent-project-audit.md)
- [Ten agent prompts worth saving](tutorials/ai-agents/ten-agent-prompts.md)

### Apps and deploy

Deploy, configure, and roll back applications.

- [Deploy an app from GitHub with HTTPS](tutorials/apps/deploy-from-github.md)
- [Get a preview address for every pull request](tutorials/apps/pr-previews.md)
- [Add environment variables and secrets to an app](tutorials/apps/app-env-and-secrets.md)
- [Deploy a Helm chart into your Project](tutorials/apps/helm-chart.md)
- [Run a background worker next to your web app](tutorials/apps/background-worker.md)
- [Schedule a cron job in the console](tutorials/apps/schedule-cron-job.md)
- [Roll back a deploy in one click](tutorials/apps/rollback-one-click.md)
- [Autoscale an app](tutorials/apps/autoscale-app.md)
- [Push images to your private registry](tutorials/apps/push-to-private-registry.md)
- [Run WordPress with a managed database](tutorials/apps/wordpress-step-by-step.md)
- [Host a static site with HTTPS](tutorials/apps/static-site-https.md)
- [Self-host n8n in your Project](tutorials/apps/self-host-n8n.md)
- [Self-host Gitea with a managed database](tutorials/apps/self-host-gitea.md)
- [Deploy from GitHub Actions with no stored keys](tutorials/apps/github-actions-no-stored-keys.md)
- [Use Terraform with your kubeconfig](tutorials/apps/terraform-with-kubeconfig.md)

### Virtual machines

Create, connect to, and protect VMs.

- [Create an Ubuntu VM in the console](tutorials/virtual-machines/ubuntu-vm-quickstart.md)
- [Create a Windows VM next to your containers](tutorials/virtual-machines/windows-vm-quickstart.md)
- [Create a Windows Server VM](tutorials/virtual-machines/windows-server-vm.md)
- [Give a VM a public floating IP](tutorials/virtual-machines/vm-floating-ip.md)
- [SSH into a VM from the browser](tutorials/virtual-machines/vm-ssh-from-browser.md)
- [Add and resize a VM disk without downtime](tutorials/virtual-machines/vm-disk-add-resize.md)
- [Snapshot and restore a VM disk](tutorials/virtual-machines/vm-snapshot-restore.md)
- [Open the VNC console of a VM](tutorials/virtual-machines/vm-vnc-console.md)
- [Bring your own VM image](tutorials/virtual-machines/bring-your-own-vm-image.md)
- [Run Docker inside a VM](tutorials/virtual-machines/docker-in-a-vm.md)
- [Use a Windows app over remote desktop](tutorials/virtual-machines/windows-app-rdp.md)

### Managed Clusters

Create and grow a Managed Cluster.

- [Create a Managed Cluster in the console](tutorials/managed-clusters/managed-kubernetes-cluster.md)
- [Add workers to a Managed Cluster](tutorials/managed-clusters/cluster-add-workers.md)

### Data services

Managed databases, queues, caches, and object storage.

- [Create an S3 bucket and access keys](tutorials/data-services/s3-bucket-quickstart.md)
- [Create a managed PostgreSQL database in the console](tutorials/data-services/managed-postgresql-console.md)
- [Create a managed Kafka service in the console](tutorials/data-services/managed-kafka-console.md)
- [Create a managed Valkey cache in the console](tutorials/data-services/managed-valkey-console.md)
- [Create a managed MariaDB database in the console](tutorials/data-services/managed-mariadb-console.md)
- [Create a managed ClickHouse database in the console](tutorials/data-services/managed-clickhouse-console.md)
- [Restore a database backup in the console](tutorials/data-services/restore-database-backup-console.md)
- [Upload and share files in an S3 bucket](tutorials/data-services/s3-upload-share-files.md)
- [Use an S3 bucket from an app](tutorials/data-services/s3-bucket-from-app.md)
- [Back up a volume to object storage on a schedule](tutorials/data-services/backup-to-object-storage-schedule.md)

### Networking

Publish services and connect workloads.

- [Put an app on HTTPS without a public IP](tutorials/networking/https-hostname-no-public-ip.md)
- [Reach a private service without port-forward](tutorials/networking/no-port-forward-needed.md)
- [Connect a VM to a managed database over the private network](tutorials/networking/vm-db-private-network.md)
- [Open a non-HTTP port on a public address](tutorials/networking/load-balancer-tcp-port.md)
- [Your Project is its own network](tutorials/networking/project-own-network.md)

### Capacity and cost

Understand pools, quotas, and how to use capacity well.

- [What fits in a Dev Pool](tutorials/capacity-and-cost/what-fits-in-dev-pool.md)
- [One big VM or ten small containers](tutorials/capacity-and-cost/one-vm-or-ten-containers.md)
- [What fits in a Pro Pool](tutorials/capacity-and-cost/pro-pool-small-saas.md)
- [How quotas work](tutorials/capacity-and-cost/how-quotas-work.md)
- [What happens when you hit the ceiling](tutorials/capacity-and-cost/when-you-hit-the-ceiling.md)
- [Turbo add-on or a bigger pool](tutorials/capacity-and-cost/turbo-or-bigger-pool.md)
- [What fits in a Scale Pool](tutorials/capacity-and-cost/scale-pool-whole-platform.md)
- [Right-size a workload](tutorials/capacity-and-cost/right-size-a-workload.md)
- [Scale down at night](tutorials/capacity-and-cost/scale-down-at-night.md)
- [Host ten client sites in one pool](tutorials/capacity-and-cost/agency-10-sites-one-pool.md)

### Kubernetes tips

Short explanations of Kubernetes basics and kubectl commands.

- [Find why a pod keeps crashing](tutorials/kubernetes-tips/debug-crashing-pod.md)
- [Read the YAML of a virtual machine](tutorials/kubernetes-tips/virtualmachine-yaml-explained.md)
- [Requests and limits](tutorials/kubernetes-tips/requests-vs-limits.md)
- [Find why a pod does not start with kubectl get events](tutorials/kubernetes-tips/kubectl-get-events.md)
- [Liveness and readiness probes](tutorials/kubernetes-tips/liveness-vs-readiness.md)
- [ConfigMap and Secret compared](tutorials/kubernetes-tips/configmap-vs-secret.md)
- [Read the log of a crashed container](tutorials/kubernetes-tips/kubectl-logs-previous.md)
- [What a PersistentVolumeClaim is](tutorials/kubernetes-tips/what-a-pvc-is.md)
- [Ingress, LoadBalancer, and NodePort compared](tutorials/kubernetes-tips/ingress-loadbalancer-nodeport.md)
- [How KubeVirt runs a VM as a pod](tutorials/kubernetes-tips/kubevirt-vms-as-pods.md)
- [Read field docs with kubectl explain](tutorials/kubernetes-tips/kubectl-explain.md)
- [Fix a pending pod](tutorials/kubernetes-tips/pod-pending.md)
- [Fix an OOMKilled container](tutorials/kubernetes-tips/oomkilled.md)
- [Rolling update and recreate compared](tutorials/kubernetes-tips/rolling-update-vs-recreate.md)
- [Labels and selectors](tutorials/kubernetes-tips/labels-and-selectors.md)
- [Preview changes with kubectl diff](tutorials/kubernetes-tips/kubectl-diff.md)
- [Jobs and CronJobs compared](tutorials/kubernetes-tips/jobs-vs-cronjobs.md)
- [StatefulSet and Deployment compared](tutorials/kubernetes-tips/statefulset-vs-deployment.md)
- [Override Helm chart values](tutorials/kubernetes-tips/helm-values-30-seconds.md)
- [Fix ImagePullBackOff](tutorials/kubernetes-tips/imagepullbackoff-three-causes.md)
- [The Kubernetes control plane](tutorials/kubernetes-tips/control-plane-explained.md)
- [Use the kubectl aliases in the Project console](tutorials/kubernetes-tips/kubectl-aliases.md)

## Platform operator guides

Installation, shared networking, identity-provider configuration, and platform
recovery are operator responsibilities. They are documented separately in the
[Platform guide](/platform). Project users should not run platform-cluster
commands from tenant tutorials.
