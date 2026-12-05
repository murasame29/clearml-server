import { useEffect, useRef, useState } from 'react';
import { Link, NavLink, useLocation, useNavigate } from 'react-router-dom';
import { useAuth } from '../lib/auth';
import { useTheme, type ThemeChoice } from '../lib/theme';
import { setShowOnlyUserWork, useShowOnlyUserWork } from '../lib/workScope';
import { Modal } from './ui';
import { GettingStartedDialog, ProTipsDialog } from './HelpDialogs';
import { GlobalSearchDialog } from './GlobalSearchDialog';

const SLACK_LINK = 'https://joinslack.clear.ml';
const ENTERPRISE_LINK = 'https://clear.ml/pricing';

const sideItems = [
  { to: '/workers-and-queues', label: 'Workers & Queues', iconClass: 'al-ico-queues', matches: ['/workers-and-queues', '/workers', '/queues'] },
  { to: '/endpoints/active', label: 'Model Endpoints', iconClass: 'al-ico-model-endpoints', matches: ['/endpoints', '/serving'] },
  { to: '/datasets', label: 'Datasets', iconClass: 'al-ico-datasets', matches: ['/datasets'] },
  { to: '/dashboard', label: 'Projects', iconClass: 'al-ico-projects', matches: ['/dashboard', '/projects', '/reports', '/experiments', '/models'] },
  { to: '/pipelines', label: 'Pipelines', iconClass: 'al-ico-pipelines', matches: ['/pipelines'] },
];

const headerTabs = [
  { to: '/experiments', label: 'EXPERIMENTS', matches: ['/experiments'] },
  { to: '/models', label: 'MODELS', matches: ['/models'] },
  { to: '/reports', label: 'REPORTS', matches: ['/reports'] },
];

const settingsNames: Record<string, string> = {
  profile: 'Profile',
  'webapp-configuration': 'Configuration',
  'workspace-configuration': 'Workspace',
  'storage-credentials': 'Storage Cleanup',
};

type HelpItem = { label: string; icon: string; href?: string; action?: 'setup' | 'tips' };

const helpItems: HelpItem[] = [
  { label: 'ClearML Python Package setup', icon: 'al-ico-code-file', action: 'setup' },
  { label: 'ClearML on Youtube', icon: 'al-ico-youtube', href: 'https://www.youtube.com/c/ClearML' },
  { label: 'Online Documentation', icon: 'al-ico-documentation', href: 'https://clear.ml/docs' },
  { label: 'Pro Tips', icon: 'al-ico-tips', action: 'tips' },
  { label: 'Contact Us', icon: 'al-ico-email', href: 'mailto:support@clear.ml' },
];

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
    ['/experiments', 'EXPERIMENTS'],
    ['/models', 'MODELS'],
    ['/reports', 'REPORTS'],
    ['/pipelines', 'PIPELINES'],
    ['/endpoints', 'MODEL ENDPOINTS'],
    ['/serving', 'MODEL ENDPOINTS'],
    ['/datasets', 'DATASETS'],
    ['/workers', 'WORKERS & QUEUES'],
    ['/queues', 'WORKERS & QUEUES'],
  ];
  const match = titles.find(([prefix]) => pathname.startsWith(prefix));
  return [{ name: match?.[1] ?? 'CLEARML', last: true }];
}

function useDismiss(open: boolean, close: () => void) {
  const ref = useRef<HTMLDivElement>(null);
  useEffect(() => {
    if (!open) return undefined;
    const onPointerDown = (event: PointerEvent) => {
      if (!ref.current?.contains(event.target as Node)) close();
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

export function Layout({ children }: { children: React.ReactNode }) {
  const { logout } = useAuth();
  const navigate = useNavigate();
  const location = useLocation();
  const [userMenuOpen, setUserMenuOpen] = useState(false);
  const [helpOpen, setHelpOpen] = useState(false);
  const [appearanceOpen, setAppearanceOpen] = useState(false);
  const [searchOpen, setSearchOpen] = useState(false);
  const [helpDialog, setHelpDialog] = useState<'setup' | 'tips' | null>(null);
  const userMenuRef = useDismiss(userMenuOpen, () => setUserMenuOpen(false));
  const helpRef = useDismiss(helpOpen, () => setHelpOpen(false));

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
  const showTabs = pathMatches(location.pathname, ['/experiments', '/models', '/reports']);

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
          <a className="item al-ico-enterprise-rocket lm" href={ENTERPRISE_LINK} target="_blank" rel="noreferrer" title="Explore ClearML Enterprise" aria-label="Explore ClearML Enterprise" />
        </nav>
        <div className="account">
          <a className="item" href={SLACK_LINK} target="_blank" rel="noreferrer" title="Community support on Slack" aria-label="Community support on Slack"><i className="i-slack-mark-color" /></a>
        </div>
      </aside>
      <div className="app-container">
        <header className="sm-header">
          <div className="header-container">
            <div className="left-menu">
              <nav className="breadcrumbs" aria-label="Breadcrumb">
                {crumbs.map((crumb, index) => (
                  <span key={crumb.name} className={`crumb${crumb.last ? ' last' : ''}`}>
                    {index > 0 ? <span className="crumb-separator">/</span> : null}
                    <span className="crumb-name">{crumb.name}</span>
                  </span>
                ))}
              </nav>
              {pathMatches(location.pathname, ['/dashboard']) ? <UserWorkMenu /> : null}
            </div>
            {showTabs ? (
              <nav className="header-tabs" aria-label="Section navigation">
                {headerTabs.map((tab) => (
                  <NavLink key={tab.to} to={tab.to} className={`header-tab${pathMatches(location.pathname, tab.matches) ? ' active' : ''}`}>{tab.label}</NavLink>
                ))}
              </nav>
            ) : <div />}
            <div className="right-buttons">
              <button className="menu-trigger" aria-label="Search all" title="Search all [ctrl + k]" onClick={() => setSearchOpen(true)}>
                <span className="al-ico-search menu-icon" />
              </button>
              <div className="user-menu" ref={helpRef}>
                <button className="menu-trigger" aria-label="Help" aria-haspopup="menu" aria-expanded={helpOpen} onClick={() => setHelpOpen((open) => !open)}>
                  <span className="al-ico-help-outlined menu-icon" />
                </button>
                {helpOpen ? (
                  <div className="user-menu__popover" role="menu">
                    {helpItems.map((item) => (item.href ? (
                      <a key={item.label} role="menuitem" className="menu-item" href={item.href} target={item.href.startsWith('mailto:') ? undefined : '_blank'} rel="noreferrer" onClick={() => setHelpOpen(false)}>
                        <span className={`${item.icon} menu-icon`} /> {item.label}
                      </a>
                    ) : (
                      <button key={item.label} role="menuitem" onClick={() => { setHelpOpen(false); setHelpDialog(item.action ?? null); }}>
                        <span className={`${item.icon} menu-icon`} /> {item.label}
                      </button>
                    )))}
                  </div>
                ) : null}
              </div>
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
                    <hr />
                    <button role="menuitem" onClick={() => { setUserMenuOpen(false); void logout().then(() => navigate('/login')); }}>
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
      {helpDialog === 'setup' ? <GettingStartedDialog onClose={() => setHelpDialog(null)} /> : null}
      {helpDialog === 'tips' ? <ProTipsDialog onClose={() => setHelpDialog(null)} /> : null}
      {appearanceOpen ? <AppearanceDialog onClose={() => setAppearanceOpen(false)} /> : null}
      {searchOpen ? <GlobalSearchDialog onClose={() => setSearchOpen(false)} /> : null}
    </div>
  );
}
