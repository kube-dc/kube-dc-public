import {useEffect, useRef, useState} from 'react';
import Link from '@docusaurus/Link';
import {useLocation} from '@docusaurus/router';
import {useWindowSize} from '@docusaurus/theme-common';
import {
  useDocsSidebar,
  isActiveSidebarItem,
  isVisibleSidebarItem,
} from '@docusaurus/plugin-content-docs/client';
import type {PropSidebar, PropSidebarItem} from '@docusaurus/plugin-content-docs';
import type {Props} from '@theme/DocRoot/Layout';
import BackToTopButton from '@theme/BackToTopButton';
import {
  ArrowUpRight,
  ChartNoAxesColumn,
  ChevronRight,
  CircleHelp,
  Folder,
  MessagesSquare,
  Search,
  X,
} from 'lucide-react';
import {sections, pageIcon, guideFor} from '../../../components/Workspace/catalog';

type Entry = Exclude<PropSidebarItem, {type: 'html'}>;
function matches(entry: PropSidebarItem, q: string): boolean {
  return (
    entry.type !== 'html' &&
    (entry.label.toLowerCase().includes(q) ||
      (entry.type === 'category' && entry.items.some((i) => matches(i, q))))
  );
}
function Item({
  entry,
  path,
  query,
  level = 0,
}: {
  entry: Entry;
  path: string;
  query: string;
  level?: number;
}) {
  const active = isActiveSidebarItem(entry, path);
  if (entry.type === 'link') {
    const root = entry.href.replace(/\/$/, '') === guideFor(path).path;
    const Icon = root ? ChartNoAxesColumn : pageIcon(entry.href);
    return (
      <Link
        to={entry.href}
        aria-current={active ? 'page' : undefined}
        className={'nav-link' + (active ? ' selected' : '') + (level === 0 ? ' parent' : '')}
      >
        <Icon size={16} />
        <span>{root ? 'Overview' : entry.label}</span>
      </Link>
    );
  }
  const Icon = sections[entry.label] ?? Folder;
  const subquery = entry.label.toLowerCase().includes(query) ? '' : query;
  const selected = entry.href?.replace(/\/$/, '') === path.replace(/\/$/, '');
  const open =
    active || !!query || (!entry.collapsed && guideFor(path).path === path.replace(/\/$/, ''));
  return (
    <details className="group" open={open}>
      {/* The search index reads category names from the active Docusaurus menu classes. */}
      <summary className="menu__list-item-collapsible">
        <ChevronRight size={13} />
        <Icon size={16} />
        <span className={active ? 'menu__link--active' : undefined}>{entry.label}</span>
      </summary>
      <div className="tree-children">
        {entry.href && !entry.linkUnlisted && (
          <Link
            className={'nav-link' + (selected ? ' selected' : '')}
            aria-current={selected ? 'page' : undefined}
            to={entry.href}
          >
            <Icon size={16} />
            Overview
          </Link>
        )}
        <Tree items={entry.items} path={path} query={subquery} level={level + 1} />
      </div>
    </details>
  );
}
function Tree({
  items,
  path,
  query,
  level = 0,
}: {
  items: PropSidebar;
  path: string;
  query: string;
  level?: number;
}) {
  const entries = items.filter(
    (i): i is Entry => i.type !== 'html' && isVisibleSidebarItem(i, path) && matches(i, query),
  );
  return (
    <>
      {entries.map((entry) => (
        <Item
          key={entry.href ?? entry.label}
          entry={entry}
          path={path}
          query={query}
          level={level}
        />
      ))}
      {!entries.length && !level && (
        <p role="status" className="empty">
          No matching pages
        </p>
      )}
    </>
  );
}
function Navigation({items, path}: {items: PropSidebar; path: string}) {
  const [query, filter] = useState('');
  const tree = useRef<HTMLElement>(null);
  const drawer = useRef<HTMLDialogElement>(null);
  const location = useLocation();
  const mobile = useWindowSize() === 'mobile';
  const scope = guideFor(path);
  const categories = items.filter((i) => i.type === 'category');
  useEffect(() => {
    drawer.current?.close();
    filter('');
  }, [location]);
  function reveal() {
    const target = tree.current?.querySelector<HTMLElement>('.selected');
    if (target && tree.current)
      tree.current.scrollTop = Math.max(0, target.offsetTop - tree.current.clientHeight / 2);
  }
  useEffect(() => {
    if (!query) reveal();
  }, [path, mobile, query]);
  function jump(n: number) {
    filter('');
    requestAnimationFrame(() => {
      const group = tree.current?.querySelectorAll<HTMLDetailsElement>(':scope > details')[n];
      if (!group || !tree.current) return;
      group.open = true;
      tree.current.scrollTop = group.offsetTop;
      group.querySelector('summary')?.focus({preventScroll: true});
    });
  }
  const nav = (
    <div className="sidebar">
      <div className="sidebar-heading">
        <span>{scope.name}</span>
        {mobile ? (
          <button
            className="tap"
            aria-label="Close navigation"
            onClick={() => drawer.current?.close()}
          >
            <X size={18} />
          </button>
        ) : (
          <span>{categories.length === 1 ? '1 section' : categories.length + ' sections'}</span>
        )}
      </div>
      <label className="tree-filter">
        <Search size={16} />
        <input
          aria-label="Filter pages"
          placeholder="Filter pages"
          type="search"
          value={query}
          onChange={(e) => {
            filter(e.target.value);
            if (tree.current) tree.current.scrollTop = 0;
          }}
        />
      </label>
      <nav
        className="menu navigation-tree"
        aria-label="Guide navigation"
        ref={tree}
        onClick={(e) => {
          if ((e.target as Element).closest('a')) drawer.current?.close();
        }}
      >
        <Tree items={items} path={path} query={query.trim().toLowerCase()} />
      </nav>
      <Link className="side-end" to="/cloud/community-support">
        <MessagesSquare size={16} />
        Community and support
        <ArrowUpRight size={14} />
      </Link>
    </div>
  );
  if (mobile)
    return (
      <dialog
        id="guide-nav"
        aria-label={scope.name}
        ref={drawer}
        onClick={(e) => {
          if (e.target === drawer.current) drawer.current.close();
        }}
        onFocus={(e) => {
          if (document.activeElement === drawer.current?.querySelector('button')) reveal();
        }}
      >
        {nav}
      </dialog>
    );
  return (
    <aside className="theme-doc-sidebar-container">
      <nav className="rail" aria-label="Jump to a section">
        {categories.map((entry, i) => {
          const Icon =
            entry.label === 'Getting Started'
              ? ChartNoAxesColumn
              : (sections[entry.label] ?? Folder);
          return (
            <button
              key={entry.label}
              title={entry.label}
              aria-label={entry.label}
              className={
                isActiveSidebarItem(entry, path) || (!i && scope.path === path.replace(/\/$/, ''))
                  ? 'active'
                  : ''
              }
              onClick={() => jump(i)}
            >
              <Icon size={20} />
            </button>
          );
        })}
        <div className="spacer" />
        <Link to="/cloud/community-support" aria-label="Help" title="Help">
          <CircleHelp size={20} />
        </Link>
      </nav>
      {nav}
    </aside>
  );
}
export default function DocRootLayout({children}: Props) {
  const sidebar = useDocsSidebar();
  const {pathname} = useLocation();
  return (
    <div className="doc-workspace">
      {sidebar && <Navigation key={sidebar.name} items={sidebar.items} path={pathname} />}
      <main>{children}</main>
      <BackToTopButton />
    </div>
  );
}
