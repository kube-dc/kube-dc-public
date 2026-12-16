import {ServiceGrid, VirtualMachine, ManagedCluster} from './product';
import Link from '@docusaurus/Link';
import {
  AppWindow,
  ArrowRight,
  ChevronRight,
  Database,
  FolderPlus,
  KeyRound,
  Layers,
  Network,
  Sparkles,
  Terminal,
} from 'lucide-react';
import {GuideCard, TileIcon} from './catalog';

const start = [
  [
    FolderPlus,
    'blue',
    'Create your first Project',
    'Set up a private network and a workspace for your workloads.',
    'first-project',
  ],
  [
    AppWindow,
    'violet',
    'Deploy your first application',
    'Run a container image and open the app at its HTTPS address.',
    'deploy-first-app',
  ],
  [
    Terminal,
    'teal',
    'Connect with the CLI',
    'Sign in and use kubectl to inspect the pods in your Project.',
    'cli-kubeconfig',
  ],
] as const;
const topics = [
  [
    Layers,
    'blue',
    'Platform capabilities',
    'Organizations, Projects and workloads',
    'core-features',
  ],
  [AppWindow, 'violet', 'Applications', 'Images, GitHub builds and releases', 'deploy-options'],
  [
    ServiceGrid,
    'teal',
    'Managed services',
    'Databases, caches and message brokers',
    'managed-services',
  ],
  [VirtualMachine, 'blue', 'Virtual machines', 'Linux, Windows and console access', 'creating-vm'],
  [
    ManagedCluster,
    'violet',
    'Managed Clusters',
    'Kubernetes control planes and workers',
    'provisioning-cluster',
  ],
  [Network, 'teal', 'Networking', 'Private networks, public IPs and HTTPS', 'networking-overview'],
  [Database, 'gold', 'Storage and data', 'Volumes, buckets and backups', 'block-storage'],
  [KeyRound, 'blue', 'Security and identity', 'Secrets, keys and certificates', 'secrets-manager'],
  [Sparkles, 'violet', 'Automation and AI', 'APIs, AI agents and GitOps', 'ai-ide-integration'],
] as const;
export default function CloudGuide() {
  return (
    <div className="overview">
      <div className="section-title">
        <h2>Get started</h2>
        <Link to="/cloud/what-is-kube-dc">
          What is Kube-DC? <ArrowRight size={15} />
        </Link>
      </div>
      <div className="start-grid">
        {start.map(([icon, tone, title, text, slug]) => (
          <GuideCard compact key={slug} icon={icon} title={title} tone={tone} to={'/cloud/' + slug}>
            {text}
          </GuideCard>
        ))}
      </div>
      <div className="section-title">
        <h2>Explore by topic</h2>
        <Link to="/cloud/tutorials">
          All tutorials <ArrowRight size={15} />
        </Link>
      </div>
      <div className="topic-grid">
        {topics.map(([icon, tone, title, text, slug]) => (
          <Link key={slug} className="tile" to={'/cloud/' + slug}>
            <TileIcon icon={icon} tone={tone} />
            <div>
              <strong>{title}</strong>
              <span>{text}</span>
            </div>
            <ChevronRight size={16} />
          </Link>
        ))}
      </div>
    </div>
  );
}
