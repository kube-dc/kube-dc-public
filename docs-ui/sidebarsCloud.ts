import type {SidebarsConfig} from '@docusaurus/plugin-content-docs';

const sidebars: SidebarsConfig = {
  cloudSidebar: [
    'index',
    {
      type: 'category',
      label: 'Getting Started',
      collapsed: false,
      items: [
        'what-is-kube-dc',
        'core-concepts',
        {
          type: 'doc',
          id: 'core-features',
          label: 'Platform Capabilities',
        },
        'sign-up-login',
        'dashboard-overview',
        'first-project',
      ],
    },
    {
      type: 'category',
      label: 'Projects',
      collapsed: true,
      items: [
        {
          type: 'doc',
          id: 'kubernetes-projects',
          label: 'Overview',
        },
        {
          type: 'doc',
          id: 'cli-kubeconfig',
          label: 'Connect with a Project Kubeconfig',
        },
        {
          type: 'doc',
          id: 'security-restrictions',
          label: 'Project Compatibility and Restrictions',
        },
      ],
    },
    {
      type: 'category',
      label: 'Applications',
      collapsed: true,
      items: [
        {type: 'doc', id: 'deploy-options', label: 'Ways to Deploy'},
        {type: 'doc', id: 'deploy-first-app', label: 'Deploy Your First Application'},
        {type: 'doc', id: 'deploy-from-github', label: 'Deploy from GitHub'},
        {type: 'doc', id: 'applications', label: 'Manage Applications'},
        {type: 'doc', id: 'rollback', label: 'Roll Back an Application'},
        {type: 'doc', id: 'app-jobs-and-workers', label: 'Release Commands, Workers and Cron Jobs'},
        {type: 'doc', id: 'deploy-wordpress-stack', label: 'Deploy a Full WordPress Stack'},
      ],
    },
    {
      type: 'category',
      label: 'Managed Services',
      collapsed: true,
      items: [
        {
          type: 'doc',
          id: 'managed-services',
          label: 'Overview',
        },
        {
          type: 'category',
          label: 'Common tasks',
          collapsed: true,
          items: [
            {type: 'doc', id: 'managed-services-plans', label: 'Choose a class and plan'},
            {type: 'doc', id: 'service-offerings', label: 'List available plans'},
            {type: 'doc', id: 'managed-services-console', label: 'Use the console'},
            {type: 'doc', id: 'managed-services-connect', label: 'Connect applications'},
            {type: 'doc', id: 'managed-services-credentials', label: 'Rotate credentials'},
            {type: 'doc', id: 'managed-services-operations', label: 'Request an operation'},
            {type: 'doc', id: 'managed-services-backup-restore', label: 'Back up and restore'},
            {type: 'doc', id: 'managed-services-status', label: 'Check status and troubleshoot'},
            {type: 'doc', id: 'managed-services-status-deletion', label: 'Delete a service'},
            {type: 'doc', id: 'managed-services-tenant-cluster', label: 'Run on your own cluster'},
          ],
        },
        {
          type: 'category',
          label: 'PostgreSQL',
          collapsed: true,
          link: {type: 'doc', id: 'postgresql'},
          items: [
            {type: 'doc', id: 'postgresql-create', label: 'Create a service'},
            {type: 'doc', id: 'postgresql-connect', label: 'Connect applications'},
            {type: 'doc', id: 'postgresql-credentials', label: 'Credentials and SQL logins'},
            {type: 'doc', id: 'postgresql-operations', label: 'Scale, configure, and upgrade'},
            {type: 'doc', id: 'postgresql-backup-restore', label: 'Backups and recovery'},
            {type: 'doc', id: 'postgresql-external-access', label: 'External access'},
            {type: 'doc', id: 'postgresql-deletion', label: 'Deletion and retained resources'},
          ],
        },
        {type: 'doc', id: 'managed-services-mysql-mariadb', label: 'MySQL and MariaDB'},
        {type: 'doc', id: 'managed-services-valkey', label: 'Valkey'},
        {type: 'doc', id: 'managed-services-clickhouse', label: 'ClickHouse'},
        {type: 'doc', id: 'managed-services-kafka', label: 'Kafka'},
        {type: 'doc', id: 'managed-services-rabbitmq', label: 'RabbitMQ'},
        {type: 'doc', id: 'managed-services-opensearch', label: 'OpenSearch'},
        {type: 'doc', id: 'managed-services-github-runners', label: 'GitHub Actions runners'},
        {type: 'doc', id: 'managed-services-registry', label: 'Container registry'},
        {type: 'doc', id: 'managed-services-forgejo', label: 'Forgejo'},
      ],
    },
    {
      type: 'category',
      label: 'Automation & AI',
      collapsed: true,
      items: [
        {type: 'doc', id: 'ai-ide-integration', label: 'AI IDE Integration'},
        {type: 'doc', id: 'mcp-for-administrators', label: 'Hosted MCP for Administrators'},
        {type: 'doc', id: 'machine-identities', label: 'Machine Identities (Terraform, MCP, CI)'},
        {type: 'doc', id: 'api-reference', label: 'Automate with the API'},
        {type: 'doc', id: 'event-webhooks', label: 'Event Webhooks'},
        {type: 'doc', id: 'gitops', label: 'GitOps and CI'},
      ],
    },
    {
      type: 'category',
      label: 'Managed Clusters',
      collapsed: true,
      items: [
        'provisioning-cluster',
        'cluster-management',
      ],
    },
    {
      type: 'category',
      label: 'Virtual Machines',
      collapsed: true,
      items: [
        'creating-vm',
        'connecting-vm',
        'managed-vm-ssh',
        'vm-lifecycle',
      ],
    },
    {
      type: 'category',
      label: 'GPU',
      collapsed: true,
      items: [
        {type: 'doc', id: 'gpu-shared-workloads', label: 'Shared GPU for Containers'},
        {type: 'doc', id: 'gpu-vm-guests', label: 'Dedicated GPU VMs'},
      ],
    },
    {
      type: 'category',
      label: 'Networking',
      collapsed: true,
      items: [
        'networking-overview',
        'public-floating-ips',
        'private-networking',
        'routed-networks',
        'datacenter-vlans',
        'service-exposure',
      ],
    },
    {
      type: 'category',
      label: 'Storage & Data',
      collapsed: true,
      items: [
        'block-storage',
        'object-storage',
        'backups-snapshots',
      ],
    },
    {
      type: 'category',
      label: 'Security & Identity',
      collapsed: true,
      items: [
        'secrets-manager',
        'kms',
        'certificate-manager',
      ],
    },
    {
      type: 'category',
      label: 'Account Management & Billing',
      collapsed: true,
      items: [
        'team-management',
        'billing-usage',
        'scaling-performance',
      ],
    },
    {
      type: 'category',
      label: 'Examples & Tutorials',
      collapsed: true,
      items: [
        'examples',
        'tutorials',
      ],
    },
    'community-support',
  ],
};

export default sidebars;
