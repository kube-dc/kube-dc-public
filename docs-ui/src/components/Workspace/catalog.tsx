import {
  ArrowLeftRight,
  Bot,
  Cable,
  Container,
  CreditCard,
  FileBadge,
  Globe,
  HardDrive,
  LockKeyhole,
  Route,
  Split,
  Webhook,
  Wrench,
  Settings2,
  ArchiveRestore,
  ChartNoAxesCombined,
  ScrollText,
  AppWindow,
  ArrowUpRight,
  Boxes,
  BookOpen,
  BookText,
  CalendarClock,
  ChartNoAxesColumn,
  CircleHelp,
  Cloud,
  Cpu,
  Database,
  FileChartColumn,
  FileText,
  Folder,
  FolderPlus,
  GitBranch,
  HardDriveDownload,
  History,
  KeyRound,
  Layers,
  Library,
  ListChecks,
  LogIn,
  Map as MapIcon,
  Network,
  Server,
  ShieldCheck,
  Sparkles,
  Terminal,
  Users,
  Waypoints,
  Workflow,
  Zap,
  Activity,
} from 'lucide-react';
import Link from '@docusaurus/Link';
import type {ReactNode, ComponentType} from 'react';
import {
  BlockStorage,
  Bucket,
  engines,
  ManagedCluster,
  Overview,
  PostgreSQL,
  ServiceGrid,
  VirtualMachine,
} from './product';

type IconComponent = ComponentType<{size?: number}>;

export const guides = [
  {path: '/', name: 'Documentation', Icon: Library},
  {path: '/cloud', name: 'Cloud Guide', Icon: BookOpen},
  {path: '/platform', name: 'Platform Docs', Icon: Server},
  {path: '/datasheet', name: 'Datasheet', Icon: FileChartColumn},
];
export function guideFor(path: string) {
  return guides.find((g) => path === g.path || path.startsWith(g.path + '/')) ?? guides[0]!;
}
export const sections: Record<string, IconComponent> = {
  'Getting Started': Overview,
  Projects: Folder,
  Applications: AppWindow,
  'Managed Services': ServiceGrid,
  'Automation & AI': Sparkles,
  'Managed Clusters': ManagedCluster,
  'Virtual Machines': VirtualMachine,
  GPU: Cpu,
  Networking: Network,
  'Storage & Data': Database,
  'Security & Identity': KeyRound,
  'Account Management & Billing': Users,
  'Examples & Tutorials': BookOpen,
  Installation: HardDriveDownload,
  Architecture: Workflow,
  'Virtual Machines & Images': VirtualMachine,
  Storage: BlockStorage,
  'Day-2 Operations': Activity,
  'Bare Metal': Server,
  'Cluster Operator CLI': Terminal,
  Reference: BookText,
  Capabilities: Layers,
  'Managed services': ServiceGrid,
  'Common tasks': Wrench,
  PostgreSQL,
  Tutorials: BookOpen,
  'Get started': Overview,
  'AI agents': Bot,
  'Apps and deploy': AppWindow,
  'Virtual machines': VirtualMachine,
  'Data services': Database,
  'Capacity and cost': ChartNoAxesCombined,
  'Kubernetes tips': Layers,
};
const pages: Record<string, IconComponent> = {
  ...engines,
  'kubernetes-projects': Folder,
  'security-restrictions': ShieldCheck,
  'managed-services': ServiceGrid,
  'managed-services-github-runners': Workflow,
  'managed-services-registry': Container,
  'managed-services-backup-restore': ArchiveRestore,
  'managed-services-credentials': KeyRound,
  'managed-services-connect': Cable,
  'managed-services-operations': Settings2,
  'managed-services-tenant-cluster': ManagedCluster,
  'managed-services-status': Activity,
  'ai-ide-integration': Sparkles,
  'mcp-for-administrators': Bot,
  'machine-identities': Bot,
  'api-reference': BookText,
  'event-webhooks': Webhook,
  gitops: GitBranch,
  'architecture-virtualization': VirtualMachine,
  'architecture-networking': Network,
  'applications-operations': AppWindow,
  'cluster-management': ManagedCluster,
  'provisioning-cluster': ManagedCluster,
  'managed-vm-ssh': KeyRound,
  'networking-overview': Network,
  'private-networking': Network,
  'public-floating-ips': ArrowLeftRight,
  'networking-external': Globe,
  'routed-networks': Route,
  'datacenter-vlans': Network,
  'service-exposure': Split,
  'object-storage': Bucket,
  'deploy-rook-ceph-object-storage': Bucket,
  'block-storage': BlockStorage,
  'storage-classes': BlockStorage,
  'vm-storage-tiers': HardDrive,
  'backups-snapshots': ArchiveRestore,
  'secrets-manager': KeyRound,
  'security-model': ShieldCheck,
  kms: LockKeyhole,
  'certificate-manager': FileBadge,
  certificates: FileBadge,
  'billing-usage': CreditCard,
  'scaling-performance': ChartNoAxesCombined,
  roadmap: MapIcon,
  'audit-logs': ScrollText,
  'community-support': CircleHelp,
  'what-is-kube-dc': CircleHelp,
  'core-concepts': Boxes,
  'core-features': Layers,
  'sign-up-login': LogIn,
  'dashboard-overview': Overview,
  'first-project': FolderPlus,
  'deploy-options': Waypoints,
  'deploy-first-app': AppWindow,
  'deploy-from-github': GitBranch,
  applications: AppWindow,
  rollback: History,
  'app-jobs-and-workers': CalendarClock,
  'deploy-wordpress-stack': Layers,
  'cli-kubeconfig': Terminal,
  quickstart: Zap,
  'installation-overview': MapIcon,
  'installation-guide': ListChecks,
  'installer-network-layouts': Network,
  'installation-storage-layout': Database,
  'restricted-egress-operation': ShieldCheck,
  'provision-bare-metal-servers-metal3': Server,
  cloud: Cloud,
  platform: Server,
  datasheet: FileChartColumn,
  'managed-kubernetes': ManagedCluster,
  'virtual-machines': VirtualMachine,
  'managed-databases': Database,
  networking: Network,
  storage: BlockStorage,
  security: ShieldCheck,
  observability: ChartNoAxesColumn,
  gpu: Cpu,
};
export function pageIcon(path: string, section?: string) {
  return pages[path.replace(/\/$/, '').split('/').pop()!] ?? sections[section ?? ''] ?? FileText;
}
export function TileIcon({icon: Icon, tone = 'blue'}: {icon: IconComponent; tone?: string}) {
  return (
    <span className={'pic ' + tone}>
      <Icon size={21} />
    </span>
  );
}
export function GuideCard({
  to,
  icon,
  tone,
  title,
  children,
  compact,
}: {
  to: string;
  icon: IconComponent;
  tone: string;
  title: string;
  children: ReactNode;
  compact?: boolean;
}) {
  return (
    <Link className={compact ? 'start-card' : 'guide-card'} to={to}>
      <div>
        <TileIcon icon={icon} tone={tone} />
        <ArrowUpRight size={18} />
      </div>
      {compact ? <h3>{title}</h3> : <h2>{title}</h2>}
      <p>{children}</p>
    </Link>
  );
}
