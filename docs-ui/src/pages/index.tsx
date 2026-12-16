import Layout from '@theme/Layout';
import Link from '@docusaurus/Link';
import {ArrowRight, ChevronRight, Cloud, FileChartColumn, Server, Sparkles} from 'lucide-react';
import {GuideCard} from '../components/Workspace/catalog';
import {SearchTrigger} from '../theme/Navbar';

const paths = [
  {
    url: '/cloud',
    icon: Cloud,
    tone: 'blue',
    title: 'Cloud Guide',
    description: 'Create a Project and run workloads in your Organization.',
    links: [
      ['Create your first Project', '/cloud/first-project'],
      ['Deploy an application', '/cloud/deploy-first-app'],
      ['Connect with kubectl', '/cloud/cli-kubeconfig'],
    ],
  },
  {
    url: '/platform',
    icon: Server,
    tone: 'violet',
    title: 'Platform Docs',
    description: 'Install and operate Kube-DC on your own infrastructure.',
    links: [
      ['Plan an installation', '/platform/installation-overview'],
      ['Install on three servers', '/platform/quickstart'],
      ['Review the security model', '/platform/security-model'],
    ],
  },
  {
    url: '/datasheet',
    icon: FileChartColumn,
    tone: 'teal',
    title: 'Platform Datasheet',
    description: 'Evaluate platform capabilities, architecture, and service boundaries.',
    links: [
      ['Platform capabilities', '/cloud/core-features'],
      ['Managed Kubernetes', '/datasheet/managed-kubernetes'],
      ['Virtual machines', '/datasheet/virtual-machines'],
    ],
  },
] as const;

export default function Home() {
  return (
    <Layout
      title="Home"
      description="Kube-DC documentation for users, operators, and teams evaluating the platform."
    >
      <main className="landing">
        <div className="docs-hero">
          <div className="intro">
            <h1>Kube-DC documentation</h1>
            <p>Build applications, operate your cloud, or explore the platform.</p>
            <SearchTrigger />
          </div>
          <div className="art" aria-hidden="true">
            <div className="visual-network">
              <div className="visual-network-wall" />
              <div className="visual-network-floor" />
              <div className="visual-network-horizon" />
            </div>
            <div className="floating-cube" />
          </div>
        </div>
        <div className="pathways">
          {paths.map((item) => (
            <section key={item.url}>
              <GuideCard to={item.url} icon={item.icon} title={item.title} tone={item.tone}>
                {item.description}
              </GuideCard>
              <div className="route-links">
                {item.links.map(([text, url]) => (
                  <Link key={url} to={url}>
                    {text}
                    <ChevronRight size={15} />
                  </Link>
                ))}
              </div>
            </section>
          ))}
        </div>
        <section className="agent-help">
          <Sparkles size={22} />
          <div>
            <h2>Work with an AI agent</h2>Connect your editor or coding assistant to a Kube-DC
            Project.
          </div>
          <Link className="btn" to="/cloud/ai-ide-integration">
            Set up agent skills <ArrowRight size={15} />
          </Link>
        </section>
      </main>
    </Layout>
  );
}
