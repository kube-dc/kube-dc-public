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
  ChevronRight,
  CircleHelp,
  Folder,
  MessagesSquare,
  Search,
  X,
} from 'lucide-react';
import {sections, pageIcon, guideFor} from '../../../components/Workspace/catalog';

import {Overview} from '../../../components/Workspace/product';

type SectionState = {
  current?: string;
  expanded: Record<string, boolean>;
  toggle: (label: string, open: boolean) => void;
};
type TreeOptions = {section?: string; navigation?: SectionState};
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
  section,
  navigation,
}: TreeOptions & {
  entry: Entry;
  path: string;
  query: string;
  level?: number;
}) {
  const active = isActiveSidebarItem(entry, path);
  if (entry.type === 'link') {
    const root = entry.href.replace(/\/$/, '') === guideFor(path).path;
    const Icon = root ? Overview : pageIcon(entry.href, section);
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
  const defaultOpen =
    active || (!entry.collapsed && guideFor(path).path === path.replace(/\/$/, ''));
  const open = !!query || (navigation?.expanded[entry.label] ?? defaultOpen);
  const chosen = navigation?.current === entry.label && open;
  return (
    <details className={chosen ? 'group browsing' : 'group'} open={open}>
      {/* The search index reads category names from the active Docusaurus menu classes. */}
      <summary
        className="menu__list-item-collapsible"
        onClick={(event) => {
          if (!navigation || query) return;
          event.preventDefault();
          navigation.toggle(entry.label, !open);
        }}
      >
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
        <Tree
          items={entry.items}
          path={path}
          query={subquery}
          level={level + 1}
          section={entry.label}
        />
      </div>
    </details>
  );
}
function Tree({
  items,
  path,
  query,
  level = 0,
  section,
  navigation,
}: TreeOptions & {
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
          section={section}
          navigation={navigation}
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
  // Browsing a section does not change the article or its aria-current link.
  const [expanded, setExpanded] = useState<Record<string, boolean>>({});
  const [browsing, setBrowsing] = useState<string>();
  const tree = useRef<HTMLElement>(null);
  const drawer = useRef<HTMLDialogElement>(null);
  const location = useLocation();
  const mobile = useWindowSize() === 'mobile';
  const scope = guideFor(path);
  const categories = items
    .filter((i) => i.type === 'category')
    .filter((i) => isVisibleSidebarItem(i, path));
  const articleSection =
    categories.find((i) => isActiveSidebarItem(i, path))?.label ??
    (scope.path === path.replace(/\/$/, '') ? categories[0]?.label : undefined);
  const current =
    browsing ?? (articleSection && expanded[articleSection] !== false ? articleSection : undefined);
  function toggle(label: string, open: boolean) {
    setExpanded((previous) => ({...previous, [label]: open}));
    setBrowsing((previous) => (open ? label : previous === label ? undefined : previous));
  }
  useEffect(() => {
    setExpanded({});
    setBrowsing(undefined);
  }, [path]);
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
    if (!query && !browsing) reveal();
  }, [path, mobile, query, browsing]);
  function jump(n: number, label: string) {
    toggle(label, true);
    filter('');
    requestAnimationFrame(() => {
      const group = tree.current?.querySelectorAll<HTMLDetailsElement>(':scope > details')[n];
      if (!group || !tree.current) return;

      tree.current.scrollTop = group.offsetTop - 5;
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
        <Tree
          key={path}
          items={items}
          path={path}
          query={query.trim().toLowerCase()}
          navigation={{current, expanded, toggle}}
        />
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
          const Icon = sections[entry.label] ?? Folder;
          return (
            <button
              key={entry.label}
              title={entry.label}
              aria-label={entry.label}
              aria-pressed={current === entry.label}
              className={current === entry.label ? 'active' : ''}
              onClick={() => jump(i, entry.label)}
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
