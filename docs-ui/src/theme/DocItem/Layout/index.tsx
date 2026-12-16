import Screenshot from '../../../components/Screenshot';
import {useState, type ComponentProps} from 'react';
import {MDXProvider} from '@mdx-js/react';
import Link from '@docusaurus/Link';
import {useDoc, useSidebarBreadcrumbs} from '@docusaurus/plugin-content-docs/client';
import {ChevronRight, List, Link2, PencilLine} from 'lucide-react';
import DocItemPaginator from '@theme/DocItem/Paginator';
import DocVersionBanner from '@theme/DocVersionBanner';
import DocVersionBadge from '@theme/DocVersionBadge';
import DocItemFooter from '@theme/DocItem/Footer';
import DocItemTOCMobile from '@theme/DocItem/TOC/Mobile';
import DocItemTOCDesktop from '@theme/DocItem/TOC/Desktop';
import MDXComponents from '@theme/MDXComponents';
import DocBreadcrumbsStructuredData from '@theme/DocBreadcrumbs/StructuredData';
import ContentVisibility from '@theme/ContentVisibility';
import type {Props} from '@theme/DocItem/Layout';
import CopyPageButton from '../../../components/CopyPageButton';
import CloudGuide from '../../../components/Workspace/CloudGuide';
import {guideFor, pageIcon} from '../../../components/Workspace/catalog';

const blurbs: Record<string, string> = {
  '/cloud':
    'Deploy applications, run virtual machines, and manage Kubernetes resources in your Project.',
  '/cloud/core-features':
    'See how Organizations and Projects fit together and where each workload runs.',
  '/cloud/deploy-first-app':
    'Deploy a container image with kubectl and open the application at its HTTPS address.',
  '/cloud/deploy-options':
    'Compare Kubernetes manifests, container images, and GitHub builds for your Project.',
  '/platform': 'Install, secure, and operate the management cluster for your users.',
};

function usePage() {
  const {metadata, toc, frontMatter} = useDoc();
  const url = metadata.permalink.replace(/\/$/, '');
  const cloud = url === '/cloud';
  return {url, cloud, outline: !cloud && !frontMatter.hide_table_of_contents && toc.length > 0};
}

// Keep h1 directly inside the MDX header. Local search indexes its following siblings.
function Title({children}: ComponentProps<'h1'>) {
  const {url, cloud, outline} = usePage();
  const crumbs = useSidebarBreadcrumbs();
  const Icon = pageIcon(url, crumbs?.[0]?.label);
  return (
    <>
      <h1 className="console-page-title-row">
        <Icon size={27} />
        <span>{cloud ? 'Kube-DC Cloud Guide' : children}</span>
      </h1>
      <CopyPageButton />
      {blurbs[url] && <p className="console-page-description">{blurbs[url]}</p>}
      {outline && <DocItemTOCMobile />}
      {cloud && <CloudGuide />}
    </>
  );
}
const components = {...MDXComponents, h1: Title, img: Screenshot};

function Breadcrumbs() {
  const {url} = usePage();
  const crumbs = useSidebarBreadcrumbs() ?? [];
  const guide = guideFor(url);
  return (
    <>
      <DocBreadcrumbsStructuredData breadcrumbs={crumbs} />
      <nav className="theme-doc-breadcrumbs console-breadcrumbs" aria-label="Breadcrumb">
        <ol>
          <li>
            <Link to="/">Documentation</Link>
          </li>
          <li>
            <ChevronRight size={13} />
            <Link to={guide.path}>{guide.name}</Link>
          </li>
          {crumbs.map((item, n) => (
            <li key={n}>
              <ChevronRight size={13} />
              {n === crumbs.length - 1 ? (
                <span aria-current="page">{url === guide.path ? 'Overview' : item.label}</span>
              ) : item.href && !(item.type === 'category' && item.linkUnlisted) ? (
                <Link to={item.href}>{item.label}</Link>
              ) : (
                <span>{item.label}</span>
              )}
            </li>
          ))}
        </ol>
      </nav>
    </>
  );
}
function Outline() {
  const {metadata} = useDoc();
  const [message, setMessage] = useState('Copy link');
  async function copy() {
    try {
      await navigator.clipboard.writeText(window.location.href);
      setMessage('Link copied');
    } catch {
      setMessage('Copy the address from your browser');
    }
    setTimeout(() => setMessage('Copy link'), 2400);
  }
  return (
    <aside className="outline">
      <h2>
        <List size={15} /> On this page
      </h2>
      <DocItemTOCDesktop />
      <div className="inline-actions">
        {metadata.editUrl && (
          <a href={metadata.editUrl} target="_blank" rel="noopener noreferrer">
            <PencilLine size={15} />
            Edit this page
          </a>
        )}
        <button onClick={copy} aria-live="polite">
          <Link2 size={15} />
          {message}
        </button>
      </div>
    </aside>
  );
}
export default function DocItemLayout({children}: Props) {
  const {metadata, frontMatter, contentTitle} = useDoc();
  const {outline} = usePage();
  return (
    <div className={outline ? 'reading' : 'wide'}>
      <div className="doc-body">
        <ContentVisibility metadata={metadata} />
        <DocVersionBanner />
        <article>
          <Breadcrumbs />
          <DocVersionBadge />
          <div className="theme-doc-markdown markdown prose">
            {!frontMatter.hide_title && typeof contentTitle === 'undefined' && (
              <header>
                <Title>{metadata.title}</Title>
              </header>
            )}
            <MDXProvider components={components}>{children}</MDXProvider>
          </div>
          <DocItemFooter />
        </article>
        <DocItemPaginator />
      </div>
      {outline && <Outline key={metadata.permalink} />}
    </div>
  );
}
