import { useEffect, useRef, useState } from 'react';
import { Link, NavLink, useLocation, useNavigate } from 'react-router-dom';
import { useAuth } from '../lib/auth';
import { useTheme, type ThemeChoice } from '../lib/theme';
import { setShowOnlyUserWork, useShowOnlyUserWork } from '../lib/workScope';
import { Modal } from './ui';
import { GettingStartedDialog } from './HelpDialogs';
import { AppShell } from '../features/app/AppShell';
import { GlobalSearchDialog } from './GlobalSearchDialog';
import { hasProjectTabs, parseScope, ProjectBreadcrumbs, ProjectTabs } from './ProjectHeader';
import { containsTarget } from '../lib/dom';
import { useUserCompanies } from '../features/access/api';
import '../features/access/access.css';

const sideItems = [
  { to: '/dashboard', label: 'Projects', iconClass: 'al-ico-projects', matches: ['/dashboard', '/projects', '/reports', '/experiments', '/models'] },
  { to: '/pipelines', label: 'Pipelines', iconClass: 'al-ico-pipelines', matches: ['/pipelines'] },
];


const settingsNames: Record<string, string> = {
  profile: 'Profile',
  'webapp-configuration': 'Configuration',
  'workspace-configuration': 'Workspace',
  'access-rules': 'Access Rules',
};

function pathMatches(pathname: string, paths: string[]): boolean {
  return paths.some((path) => pathname === path || pathname.startsWith(`${path}/`));
}

function breadcrumbs(pathname: string): { name: string; last?: boolean }[] {
  if (pathname.startsWith('/settings')) {
    const section = pathname.split('/')[2] ?? 'profile';
    return [{ name: 'SETTINGS' }, { name: settingsNames[section] ?? 'Profile', last: true }];
  }
  const titles: [string, string][] = [
    ['/dashboard', 'PROJECTS DASHBOARD'],
    ['/projects', 'PROJECTS'],
    ['/reports', 'REPORTS'],
    ['/pipelines', 'PIPELINES'],
  ];
  const match = titles.find(([prefix]) => pathname.startsWith(prefix));
  return [{ name: match?.[1] ?? 'CLEARML', last: true }];
}

function useDismiss(open: boolean, close: () => void) {
  const ref = useRef<HTMLDivElement>(null);
  useEffect(() => {
    if (!open) return undefined;
    const onPointerDown = (event: PointerEvent) => {
      if (!containsTarget(ref.current, event.target)) close();
    };
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key === 'Escape') close();
    };
    document.addEventListener('pointerdown', onPointerDown);
    document.addEventListener('keydown', onKeyDown);
    return () => {
      document.removeEventListener('pointerdown', onPointerDown);
      document.removeEventListener('keydown', onKeyDown);
    };
  }, [open, close]);
  return ref;
}

const themeOptions: { value: ThemeChoice; label: string }[] = [
  { value: 'light', label: 'Light' },
  { value: 'dark', label: 'Dark' },
  { value: 'system', label: 'System' },
];

function AppearanceDialog({ onClose }: { onClose: () => void }) {
  const [theme, setTheme] = useTheme();
  return (
    <Modal title="UI THEME" iconClass="al-ico-palette" onClose={onClose}>
      <div className="theme-options" role="radiogroup" aria-label="UI theme">
        {themeOptions.map((option) => (
          <button
            key={option.value}
            type="button"
            role="radio"
            aria-checked={theme === option.value}
            className={`theme-option${theme === option.value ? ' selected' : ''}`}
            onClick={() => setTheme(option.value)}
          >
            <img src={`/assets/icons/theme/theme-scr-${option.value}.svg`} width={88} height={88} alt="" />
            <span className="theme-option__label">{option.label}</span>
          </button>
        ))}
      </div>
    </Modal>
  );
}

function WorkspaceMenuSection({ close }: { close: () => void }) {
  const { switchCompany } = useAuth();
  const companies = useUserCompanies();
  const [error, setError] = useState('');
  const list = companies.data ?? [];
  if (list.length < 2) return null;
  const choose = async (id: string) => {
    close();
    try {
      await switchCompany(id);
    } catch (caught) {
      setError(caught instanceof Error ? caught.message : String(caught));
    }
  };
  return (
    <>
      <hr />
      <div className="menu-heading" role="presentation">Workspace</div>
      {list.map((company) => (
        <button key={company.id} role="menuitemradio" aria-checked={Boolean(company.current)} className={company.current ? 'workspace-item workspace-item--current' : 'workspace-item'} onClick={() => void choose(company.id)}>
          <span className={`${company.current ? 'al-ico-success' : ''} menu-icon`} /> {company.name || company.id}
        </button>
      ))}
      {error ? <div className="menu-error" role="alert">{error}</div> : null}
    </>
  );
}

function UserWorkMenu() {
  const onlyMine = useShowOnlyUserWork();
  const [open, setOpen] = useState(false);
  const ref = useDismiss(open, () => setOpen(false));
  const choose = (value: boolean) => { setShowOnlyUserWork(value); setOpen(false); };
  return (
    <div className="user-menu user-work" ref={ref}>
      <button className="user-work__trigger" aria-haspopup="menu" aria-expanded={open} onClick={() => setOpen((value) => !value)}>
        <span className={`al-icon ${onlyMine ? 'al-ico-me' : 'al-ico-users'}`} />
        <span className="user-work__label">{onlyMine ? 'My Work' : "Team's Work"}</span>
        <span className="al-icon al-ico-dropdown-arrow" />
      </button>
      {open ? (
        <div className="user-menu__popover user-work__popover" role="menu">
          <button role="menuitem" onClick={() => choose(true)}><span className="al-ico-me menu-icon" /> My Work</button>
          <button role="menuitem" onClick={() => choose(false)}><span className="al-ico-users menu-icon" /> Team's Work</button>
        </div>
      ) : null}
    </div>
  );
}

/** Application frame: side navigation, header and the routed page. */
export function Layout({ children }: { children: React.ReactNode }) {
  const { logout } = useAuth();
  const signOut = async () => {
    if (await logout()) await navigate('/login');
  };
  const navigate = useNavigate();
  const location = useLocation();
  const [userMenuOpen, setUserMenuOpen] = useState(false);
  const [appearanceOpen, setAppearanceOpen] = useState(false);
  const [searchOpen, setSearchOpen] = useState(false);
  const [setupOpen, setSetupOpen] = useState(false);
  const userMenuRef = useDismiss(userMenuOpen, () => setUserMenuOpen(false));

  useTheme();

  useEffect(() => {
    const onKeyDown = (event: KeyboardEvent) => {
      if ((event.ctrlKey || event.metaKey) && event.key.toLowerCase() === 'k') {
        event.preventDefault();
        setSearchOpen(true);
      }
    };
    document.addEventListener('keydown', onKeyDown);
    return () => document.removeEventListener('keydown', onKeyDown);
  }, []);

  const crumbs = breadcrumbs(location.pathname);
  const scope = parseScope(location.pathname);

  return (
    <div className="root-container">
      <aside className="sm-side-nav" aria-label="Primary navigation">
        <Link className="logo" to="/dashboard" aria-label="ClearML home">
          <img src="/assets/small-logo-white.svg" alt="ClearML" />
        </Link>
        <nav className="items-container">
          {sideItems.map((item) => (
            <NavLink
              key={item.label}
              to={item.to}
              className={`item ${item.iconClass}${pathMatches(location.pathname, item.matches) ? ' active' : ''}`}
              title={item.label}
              aria-label={item.label}
            />
          ))}
        </nav>
      </aside>
      <div className="app-container">
        <header className="sm-header">
          <div className="header-container">
            <div className="left-menu">
              {scope ? <ProjectBreadcrumbs scope={scope} /> : <nav className="breadcrumbs" aria-label="Breadcrumb">
                {crumbs.map((crumb, index) => (
                  <span key={crumb.name} className={`crumb${crumb.last ? ' last' : ''}`}>
                    {index > 0 ? <span className="crumb-separator">/</span> : null}
                    <span className="crumb-name">{crumb.name}</span>
                  </span>
                ))}
              </nav>}
              {pathMatches(location.pathname, ['/dashboard']) ? <UserWorkMenu /> : null}
            </div>
            {hasProjectTabs(scope) ? <ProjectTabs scope={scope} /> : <div />}
            <div className="right-buttons">
              <button className="menu-trigger" aria-label="Search all" title="Search all [ctrl + k]" onClick={() => setSearchOpen(true)}>
                <span className="al-ico-search menu-icon" />
              </button>
              <button className="menu-trigger" aria-label="Help" title="ClearML Python Package setup" onClick={() => setSetupOpen(true)}>
                <span className="al-ico-help-outlined menu-icon" />
              </button>
              <div className="user-menu" ref={userMenuRef}>
                <button className="menu-trigger" onClick={() => setUserMenuOpen((open) => !open)} aria-haspopup="menu" aria-expanded={userMenuOpen} aria-label="User menu">
                  <span className="user-icon"><span className="al-ico-account" /></span>
                </button>
                {userMenuOpen ? (
                  <div className="user-menu__popover" role="menu">
                    <button role="menuitem" onClick={() => { setUserMenuOpen(false); navigate('/settings/profile'); }}>
                      <span className="al-ico-settings menu-icon" /> Settings
                    </button>
                    <button role="menuitem" onClick={() => { setUserMenuOpen(false); setAppearanceOpen(true); }}>
                      <span className="al-ico-palette menu-icon" /> Appearance
                    </button>
                    <WorkspaceMenuSection close={() => setUserMenuOpen(false)} />
                    <hr />
                    <button role="menuitem" onClick={() => { setUserMenuOpen(false); void signOut(); }}>
                      <span className="al-ico-logout menu-icon" /> Logout
                    </button>
                  </div>
                ) : null}
              </div>
            </div>
          </div>
        </header>
        <main className="main-router">{children}</main>
      </div>
      {setupOpen ? <GettingStartedDialog onClose={() => setSetupOpen(false)} /> : null}
      {appearanceOpen ? <AppearanceDialog onClose={() => setAppearanceOpen(false)} /> : null}
      {searchOpen ? <GlobalSearchDialog onClose={() => setSearchOpen(false)} /> : null}
      <AppShell />
    </div>
  );
}
