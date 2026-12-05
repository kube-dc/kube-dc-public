import type {SidebarsConfig} from '@docusaurus/plugin-content-docs';

const sidebars: SidebarsConfig = {
  platformSidebar: [
    'index',
    {
      type: 'category',
      label: 'Installation',
      collapsed: false,
      items: [
        'quickstart',
        'installation-overview',
        'installation-guide',
        'installer-network-layouts',
        'installation-storage-layout',
        'restricted-egress-operation',
        'provision-bare-metal-servers-metal3',
      ],
    },
    {
      type: 'category',
      label: 'Architecture',
      collapsed: true,
      items: [
        'architecture-overview',
        'architecture-networking',
        'architecture-multi-tenancy',
        'architecture-virtualization',
        'internal-platform-endpoints',
        'backend-scaling',
        'hosted-mcp',
        'github-app',
        'applications-operations',
        'controller-diagram',
      ],
    },
    {
      type: 'category',
      label: 'Networking',
      collapsed: true,
      items: [
        'networking-external',
        'routed-networks',
        'tenant-vlan-attachment',
        'exposure-source-policy',
        'deploy-metallb-ha',
      ],
    },
    {
      type: 'category',
      label: 'Security & Identity',
      collapsed: true,
      items: [
        'security-model',
        'sso-google-auth',
        'certificates',
        'private-ca-enterprise-install',
        'smtp-gmail-app-password',
        'keycloak-migration',
      ],
    },
    {
      type: 'category',
      label: 'Virtual Machines & Images',
      collapsed: true,
      items: [
        'managing-os-images',
        'os-image-operations',
        'vm-guest-capabilities',
        'vm-storage-tiers',
        'storage-classes',
        'windows-vm-setup',
      ],
    },
    {
      type: 'category',
      label: 'GPU',
      collapsed: true,
      items: [
        'gpu-capacity-reservations',
        'gpu-capacity-without-billing',
        'gpu-node-mode-transitions',
        'gpu-node-upgrades',
        'gpu-supply-chain',
        'gpu-threat-model',
      ],
    },
    {
      type: 'category',
      label: 'Managed Clusters',
      collapsed: true,
      items: [
        'managed-k8s-etcd-backup-restore',
        'managed-k8s-etcd-encryption',
        'managed-k8s-loadbalancer-vips',
      ],
    },
    {
      type: 'category',
      label: 'Managed services',
      collapsed: true,
      items: [
        'managed-services-overview',
        'managed-services-enable',
        'managed-services-local-ha',
        'managed-services-catalog',
        'managed-services-tenant-clusters',
        'managed-services-operations',
      ],
    },
    {
      type: 'category',
      label: 'Storage',
      collapsed: true,
      items: [
        'deploy-rook-ceph-object-storage',
      ],
    },
    {
      type: 'category',
      label: 'Day-2 Operations',
      collapsed: true,
      items: [
        'observability',
        'fleet-alert-notifications',
        'upgrading-management-cluster',
        'billing-plans-configuration',
        'payg-architecture',
        'payg-billing',
        'payg-installation-profile',
        'payg-managed-fees',
        'platform-api',
      ],
    },
    {
      type: 'category',
      label: 'Bare Metal',
      collapsed: true,
      items: [
        'deploy-metal3-bare-metal-workers',
      ],
    },
    {
      type: 'category',
      label: 'Cluster Operator CLI',
      collapsed: true,
      items: [
        'cluster-cli-overview',
        'cluster-cli-fleet',
        'cluster-cli-admin-login',
        'cli-ca-discovery',
        'cluster-cli-context-manager',
        'cluster-cli-break-glass',
        'cluster-cli-troubleshooting',
      ],
    },
    {
      type: 'category',
      label: 'Reference',
      collapsed: true,
      items: [
        'project-resources',
      ],
    },
    'roadmap',
  ],
};

export default sidebars;
