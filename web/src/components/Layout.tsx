import { useEffect, useRef, useState } from 'react';
import { Link, NavLink, useLocation, useNavigate } from 'react-router-dom';
import { ChevronDown, HelpCircle, LogOut, Search, Settings } from 'lucide-react';
import { useAuth } from '../lib/auth';

const sideItems = [
  { to: '/workers-and-queues', label: 'Workers & Queues', iconClass: 'al-ico-queues', matches: ['/workers-and-queues', '/workers', '/queues'] },
  { to: '/endpoints', label: 'Model Endpoints', iconClass: 'al-ico-model-endpoints', matches: ['/endpoints', '/serving'] },
  { to: '/datasets', label: 'Datasets', iconClass: 'al-ico-datasets', matches: ['/datasets'] },
  { to: '/projects', label: 'Projects', iconClass: 'al-ico-projects', matches: ['/projects'] },
  { to: '/pipelines', label: 'Pipelines', iconClass: 'al-ico-pipelines', matches: ['/pipelines'] },
];

const headerTabs = [
  { to: '/experiments', label: 'Experiments', matches: ['/experiments'] },
  { to: '/models', label: 'Models', matches: ['/models'] },
  { to: '/reports', label: 'Reports', matches: ['/reports'] },
];

export function Layout({ children }: { children: React.ReactNode }) {
  const { user, logout } = useAuth();
  const navigate = useNavigate();
  const location = useLocation();
  const [menuOpen, setMenuOpen] = useState(false);
  const [search, setSearch] = useState('');
  const menuRef = useRef<HTMLDivElement>(null);

  useEffect(() => {
    if (!menuOpen) return;
    const onPointerDown = (event: PointerEvent) => {
      if (!menuRef.current?.contains(event.target as Node)) setMenuOpen(false);
    };
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key === 'Escape') setMenuOpen(false);
    };
    document.addEventListener('pointerdown', onPointerDown);
    document.addEventListener('keydown', onKeyDown);
    return () => {
      document.removeEventListener('pointerdown', onPointerDown);
      document.removeEventListener('keydown', onKeyDown);
    };
  }, [menuOpen]);

  const submitSearch = (event: React.FormEvent) => {
    event.preventDefault();
    if (search.trim()) navigate(`/experiments?search=${encodeURIComponent(search.trim())}`);
  };

  const title = location.pathname.startsWith('/projects')
    ? 'Projects'
    : location.pathname.startsWith('/experiments')
      ? 'Experiments'
      : location.pathname.startsWith('/models')
        ? 'Models'
        : location.pathname.startsWith('/reports')
          ? 'Reports'
          : location.pathname.startsWith('/pipelines')
            ? 'Pipelines'
            : location.pathname.startsWith('/endpoints')
              ? 'Model Endpoints'
              : location.pathname.startsWith('/datasets')
                ? 'Datasets'
                : location.pathname.startsWith('/workers')
                  ? 'Workers & Queues'
                  : location.pathname.startsWith('/settings')
                    ? 'Settings'
                    : 'ClearML';

  return (
    <div className="root-container">
      <aside className="sm-side-nav" aria-label="Primary navigation">
        <Link className="logo" to="/dashboard" aria-label="ClearML home">
          <img src="/assets/small-logo-white.svg" alt="ClearML" />
        </Link>
        <nav className="items-container">
          {sideItems.map((item) => {
            const active = item.matches.some((path) => location.pathname === path || location.pathname.startsWith(`${path}/`));
            return (
              <NavLink
                key={item.to}
                to={item.to}
                className={`item ${item.iconClass}${active ? ' active' : ''}`}
                title={item.label}
                aria-label={item.label}
              />
            );
          })}
        </nav>
      </aside>
      <div className="app-container">
        <header className="sm-header">
          <div className="header-container">
            <div className="left-menu">
              <span className="header-title">{title}</span>
            </div>
            <nav className="header-tabs" aria-label="Section navigation">
              {headerTabs.map((tab) => {
                const active = tab.matches.some((path) => location.pathname === path || location.pathname.startsWith(`${path}/`));
                return <NavLink key={tab.to} to={tab.to} className={`header-tab${active ? ' active' : ''}`}>{tab.label}</NavLink>;
              })}
            </nav>
            <div className="right-buttons">
              <form className="search-box" onSubmit={submitSearch} role="search">
                <Search size={16} aria-hidden="true" />
                <input
                  value={search}
                  onChange={(event) => setSearch(event.target.value)}
                  placeholder="Search"
                  aria-label="Global search"
                />
              </form>
              <button className="menu-trigger" aria-label="Help" title="Help">
                <HelpCircle size={20} />
              </button>
              <div className="user-menu" ref={menuRef}>
                <button className="menu-trigger" onClick={() => setMenuOpen((open) => !open)} aria-haspopup="menu" aria-expanded={menuOpen} aria-label={user?.name || user?.id || 'User'}>
                  <span className="user-icon">{(user?.name || user?.id || '?').slice(0, 1).toUpperCase()}</span>
                  <ChevronDown size={14} />
                </button>
                {menuOpen ? (
                  <div className="user-menu__popover" role="menu">
                    <button role="menuitem" onClick={() => { setMenuOpen(false); navigate('/settings'); }}>
                      <Settings size={16} /> Settings
                    </button>
                    <button role="menuitem" onClick={() => { setMenuOpen(false); void logout().then(() => navigate('/login')); }}>
                      <LogOut size={16} /> Logout
                    </button>
                  </div>
                ) : null}
              </div>
            </div>
          </div>
        </header>
        <main className="main-router">{children}</main>
      </div>
    </div>
  );
}
