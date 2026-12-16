import {
  Grid2X2 as ServiceGrid,
  ShipWheel as Kubernetes,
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
  Monitor,
  Network,
  PanelsTopLeft,
  PanelTop,
  Rocket,
  Server,
  ShieldCheck,
  Sparkles,
  Terminal,
  Users,
  Waypoints,
  Workflow,
  Zap,
  Activity,
  type LucideIcon,
} from 'lucide-react';
import Link from '@docusaurus/Link';
import type {ReactNode} from 'react';

export const guides = [
  {path: '/', name: 'Documentation', Icon: Library},
  {path: '/cloud', name: 'Cloud Guide', Icon: BookOpen},
  {path: '/platform', name: 'Platform Docs', Icon: Server},
  {path: '/datasheet', name: 'Datasheet', Icon: FileChartColumn},
];
export function guideFor(path: string) {
  return guides.find((g) => path === g.path || path.startsWith(g.path + '/')) ?? guides[0]!;
}
export const sections: Record<string, LucideIcon> = {
  'Getting Started': Rocket,
  Projects: Folder,
  Applications: AppWindow,
  'Managed Services': ServiceGrid,
  'Automation & AI': Sparkles,
  'Managed Clusters': Kubernetes,
  'Virtual Machines': Monitor,
  GPU: Cpu,
  Networking: Network,
  'Storage & Data': Database,
  'Security & Identity': KeyRound,
  'Account Management & Billing': Users,
  'Examples & Tutorials': BookOpen,
  Installation: HardDriveDownload,
  Architecture: Workflow,
  'Virtual Machines & Images': Monitor,
  Storage: Database,
  'Day-2 Operations': Activity,
  'Bare Metal': Server,
  'Cluster Operator CLI': Terminal,
  Reference: BookText,
  Capabilities: Layers,
  'Managed services': ServiceGrid,
};
const pages: Record<string, LucideIcon> = {
  'what-is-kube-dc': CircleHelp,
  'core-concepts': Boxes,
  'core-features': Layers,
  'sign-up-login': LogIn,
  'dashboard-overview': PanelTop,
  'first-project': FolderPlus,
  'deploy-options': Waypoints,
  'deploy-first-app': AppWindow,
  'deploy-from-github': GitBranch,
  applications: PanelsTopLeft,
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
  'managed-kubernetes': Kubernetes,
  'virtual-machines': Monitor,
  'managed-databases': Database,
  networking: Network,
  storage: Server,
  security: ShieldCheck,
  observability: ChartNoAxesColumn,
  gpu: Cpu,
};
export function pageIcon(path: string, section?: string) {
  return pages[path.replace(/\/$/, '').split('/').pop()!] ?? sections[section ?? ''] ?? FileText;
}
export function TileIcon({icon: Icon, tone = 'blue'}: {icon: LucideIcon; tone?: string}) {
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
  icon: LucideIcon;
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
