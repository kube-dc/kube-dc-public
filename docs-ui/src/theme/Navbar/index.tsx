import {useEffect, useRef, useState} from 'react';
import {ArrowUpRight, Check, ChevronDown, Menu, Moon, Search, Sun, X} from 'lucide-react';
import {useLocation} from '@docusaurus/router';
import {useColorMode} from '@docusaurus/theme-common';
import Link from '@docusaurus/Link';
import SearchBar from '@theme/SearchBar';
import {guideFor, guides} from '../../components/Workspace/catalog';

export function SearchTrigger() {
  const [shortcut, setShortcut] = useState('Ctrl K');
  useEffect(() => {
    if (/Mac|iPhone|iPad/.test(navigator.platform)) setShortcut('⌘K');
  }, []);
  return (
    <button
      className="search-everything-trigger"
      onClick={openSearch}
      aria-label="Search documentation"
    >
      <Search size={18} />
      <span>Search documentation</span>
      <kbd>{shortcut}</kbd>
    </button>
  );
}
function openSearch() {
  const modal = document.querySelector<HTMLDialogElement>('#docs-search');
  if (!modal) return;
  modal.showModal();
  modal.querySelector('input')?.focus();
}

export default function Navbar() {
  const location = useLocation();
  const {colorMode, setColorMode} = useColorMode();
  const picker = useRef<HTMLDetailsElement>(null);
  const search = useRef<HTMLDialogElement>(null);
  const {Icon, name, path} = guideFor(location.pathname);
  const home = location.pathname === '/';
  useEffect(() => {
    if (picker.current) picker.current.open = false;
    search.current?.close();
  }, [location]);
  useEffect(() => {
    function key(e: KeyboardEvent) {
      if (e.key === 'Escape' && picker.current?.open) {
        picker.current.open = false;
        picker.current.querySelector('summary')?.focus();
      }
      if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 'k') {
        e.preventDefault();
        if (!document.querySelector('dialog[open]')) openSearch();
      }
    }
    function dismiss(e: Event) {
      if (picker.current && !picker.current.contains(e.target as Node)) picker.current.open = false;
    }
    document.addEventListener('keydown', key);
    document.addEventListener('click', dismiss);
    document.addEventListener('focusin', dismiss);
    return () => {
      document.removeEventListener('keydown', key);
      document.removeEventListener('click', dismiss);
      document.removeEventListener('focusin', dismiss);
    };
  }, []);
  return (
    <>
      <nav aria-label="Documentation" className="navbar topbar">
        {path !== '/' && (
          <button
            className="tap hamb"
            aria-label="Open navigation"
            onClick={() => document.querySelector<HTMLDialogElement>('#guide-nav')?.showModal()}
          >
            <Menu size={20} />
          </button>
        )}
        <Link className="brand" to="/" aria-label="Kube-DC documentation home">
          <span className="brand-mark" aria-hidden="true" />
          <span className="brand-name">KUBE-DC</span>
        </Link>
        <span className="top-divider" />
        <details className="menu-anchor" ref={picker}>
          <summary className="picker">
            <Icon size={16} />
            {name}
            <ChevronDown size={14} />
          </summary>
          <div className="popup scope">
            {guides.map((g) => (
              <Link
                key={g.path}
                to={g.path === '/' ? '/' : g.path + '/'}
                className={g.path === path ? 'picked navbar__link--active' : ''}
              >
                <g.Icon size={16} />
                {g.name}
                {g.path === path && <Check size={15} />}
              </Link>
            ))}
          </div>
        </details>
        {!home && <span className="docs-badge">DOCS</span>}
        <div className="spacer" />
        {!home && <SearchTrigger />}
        <button
          className="tap theme"
          aria-label="Switch light or dark theme"
          onClick={() => setColorMode(colorMode === 'dark' ? 'light' : 'dark')}
        >
          <Moon size={17} />
          <Sun size={18} />
        </button>
        <span className="top-divider end" />
        <a
          className="github"
          href="https://github.com/kube-dc/kube-dc-public"
          target="_blank"
          rel="noopener noreferrer"
        >
          GitHub <ArrowUpRight size={16} />
        </a>
      </nav>
      <dialog
        id="docs-search"
        className="finder"
        aria-label="Search documentation"
        ref={search}
        onClick={(e) => {
          if (e.target === search.current) search.current?.close();
        }}
      >
        <div className="searchbox">
          <Search size={19} />
          <SearchBar />
          <button className="tap" onClick={() => search.current?.close()} aria-label="Close search">
            <X size={17} />
          </button>
        </div>
      </dialog>
    </>
  );
}
