import { useEffect, useRef, useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import { Link, NavLink } from 'react-router-dom';
import { api } from '../lib/api';
import { routes } from '../lib/routes';
import { containsTarget } from '../lib/dom';

// Official sm-breadcrumbs + sm-header-navbar-tabs for project-scoped pages.
type Scope = { section: 'projects' | 'datasets' | 'pipelines' | 'reports'; projectId: string; page: string };

const sectionRoot: Record<Scope['section'], { label: string; to: string }> = {
  projects: { label: 'PROJECTS', to: '/projects' },
  datasets: { label: 'DATASETS', to: '/datasets' },
  pipelines: { label: 'PIPELINES', to: '/pipelines' },
  reports: { label: 'REPORTS', to: '/reports' },
};

/** Extracts the project scope of a project-scoped URL, or null for other pages. */
export function parseScope(pathname: string): Scope | null {
  const parts = pathname.split('/').filter(Boolean);
  if (parts[0] === 'projects' && parts[1]) return { section: 'projects', projectId: decodeURIComponent(parts[1]), page: (parts[2] ?? '').split(';')[0] };
  if (parts[0] === 'datasets' && parts[1] === 'simple' && parts[2]) return { section: 'datasets', projectId: decodeURIComponent(parts[2]), page: parts[3] ?? '' };
  if (parts[0] === 'pipelines' && parts[1]) return { section: 'pipelines', projectId: decodeURIComponent(parts[1]), page: parts[2] ?? '' };
  if (parts[0] === 'reports' && parts[1] && parts[2]) return { section: 'reports', projectId: decodeURIComponent(parts[1]), page: parts[2] };
  return null;
}

type ProjectInfo = { id: string; name: string; basename?: string; path?: string[] };
type Ancestor = { id: string; name: string; basename?: string };

function useProjectTrail(projectId: string) {
  return useQuery({
    queryKey: ['project-trail', projectId],
    enabled: projectId !== '*',
    queryFn: async () => {
      const project = (await api<{ project: ProjectInfo }>('projects.get_by_id', { project: projectId })).project;
      const ids = project.path ?? [];
      const ancestors = ids.length
        ? (await api<{ projects: Ancestor[] }>('projects.get_all_ex', { id: ids, only_fields: ['id', 'name', 'basename'], search_hidden: true })).projects ?? []
        : [];
      const ordered = ids.map((id) => ancestors.find((item) => item.id === id)).filter((item): item is Ancestor => Boolean(item));
      return { project, ancestors: ordered };
    },
  });
}

function AncestorsMenu({ ancestors, section }: { ancestors: Ancestor[]; section: Scope['section'] }) {
  const [open, setOpen] = useState(false);
  const ref = useRef<HTMLSpanElement>(null);
  useEffect(() => {
    if (!open) return undefined;
    const onDown = (event: PointerEvent) => { if (!containsTarget(ref.current, event.target)) setOpen(false); };
    document.addEventListener('pointerdown', onDown);
    return () => document.removeEventListener('pointerdown', onDown);
  }, [open]);
  const link = (id: string) => (section === 'projects' ? routes.subProjects(id) : section === 'reports' ? routes.reportsInProject(id) : sectionRoot[section].to);
  return (
    <span className="crumb-ancestors" ref={ref}>
      <button type="button" className="crumb-ancestors__trigger" aria-label="Parent projects" aria-haspopup="menu" aria-expanded={open} onClick={() => setOpen((value) => !value)}>
        <span className={`al-icon msm crumb-ancestors__icon ${open ? 'al-ico-d-menu-up' : 'al-ico-d-menu-down'}`} />
      </button>
      {open ? (
        <div className="user-menu__popover crumb-ancestors__menu" role="menu">
          {ancestors.map((item) => (
            <Link key={item.id} role="menuitem" className="menu-item" to={link(item.id)} onClick={() => setOpen(false)}>
              {item.basename || item.name.split('/').at(-1)}
            </Link>
          ))}
        </div>
      ) : null}
    </span>
  );
}

/** Breadcrumbs "SECTION / ancestors / project" like the official sm-breadcrumbs. */
export function ProjectBreadcrumbs({ scope }: { scope: Scope }) {
  const trail = useProjectTrail(scope.projectId);
  const root = sectionRoot[scope.section];
  const all = scope.projectId === '*';
  // Hidden SDK containers (".pipelines", ".datasets") are not shown in the official trail.
  const ancestors = (trail.data?.ancestors ?? []).filter((item) => !(item.basename ?? item.name.split('/').at(-1) ?? '').startsWith('.'));
  const comparing = scope.page === 'compare-tasks';
  const lastName = comparing
    ? 'Compare Tasks'
    : all
      ? (scope.page === 'models' ? 'All Models' : 'All Tasks')
      : trail.data?.project.basename || trail.data?.project.name.split('/').at(-1) || '';
  const menuItems = comparing && trail.data ? [...ancestors, trail.data.project] : ancestors;
  return (
    <nav className="breadcrumbs" aria-label="Breadcrumb">
      <Link className="crumb crumb--root" to={root.to}>{root.label}</Link>
      {menuItems.length ? (
        <>
          <span className="al-icon al-ico-slash crumb-slash" />
          <AncestorsMenu ancestors={menuItems} section={scope.section} />
        </>
      ) : null}
      {lastName ? (
        <>
          <span className="al-icon al-ico-slash crumb-slash" />
          <span className="crumb last"><span className="crumb-name" title={lastName}>{lastName}</span></span>
        </>
      ) : null}
    </nav>
  );
}

const projectTabs = [
  { page: 'overview', label: 'OVERVIEW', to: routes.projectOverview },
  { page: 'workloads', label: 'WORKLOADS', to: (id: string) => `/projects/${id}/workloads` },
  { page: 'tasks', label: 'TASKS', to: (id: string) => routes.tasks(id) },
  { page: 'models', label: 'MODELS', to: (id: string) => routes.models(id) },
];

/** Tells whether the page shows the project navbar tabs. */
export function hasProjectTabs(scope: Scope | null): scope is Scope {
  return Boolean(scope && scope.section === 'projects' && projectTabs.some((tab) => tab.page === scope.page));
}

/** Project navbar tabs: overview, workloads, tasks and models. */
export function ProjectTabs({ scope }: { scope: Scope }) {
  const tabs = scope.projectId === '*' ? projectTabs.filter((tab) => tab.page === 'tasks' || tab.page === 'models') : projectTabs;
  return (
    <nav className="header-tabs project-tabs" aria-label="Project sections">
      {tabs.map((tab) => (
        <NavLink key={tab.page} to={tab.to(scope.projectId)} className={`header-tab${scope.page === tab.page ? ' active' : ''}`}>{tab.label}</NavLink>
      ))}
    </nav>
  );
}
