import { useState, type MouseEvent } from 'react';
import { Link, useNavigate } from 'react-router-dom';
import { api } from '../../lib/api';
import { routes } from '../../lib/routes';
import { shortName, type ProjectRow, type SubProject } from './api';
import { Menu, MenuItem } from './widgets';
import { atLeast, type AccessLevel } from '../access/api';
import './projects.css';

const OVERVIEW_METRIC_KEY = 'clearml-react-project-overview-metric';

/** Formats seconds as "1d 2h 3m" for the run time counter. */
export function convertSecToDaysHrsMinsSec(secs?: number | null): string {
  const total = Math.max(0, Math.floor(secs ?? 0));
  const dayInSec = 60 * 60 * 24;
  const hourInSec = 60 * 60;
  const d = Math.floor(total / dayInSec);
  const h = Math.floor((total - d * dayInSec) / hourInSec);
  const m = Math.floor((total - (d * dayInSec + h * hourInSec)) / 60);
  const s = total % 60;
  const pad = (value: number) => (value < 10 ? `0${value}` : String(value));
  return `${d === 1 ? `${d} DAY ` : d > 1 ? `${d} DAYS ` : ''} ${pad(h)}:${pad(m)}:${pad(s)}`;
}

/** projectRedirectGuard: a project with a description (or a chosen overview metric) opens Overview, otherwise Tasks. */
export async function projectLandingRoute(projectId: string): Promise<string> {
  try {
    const data = await api<{ project: { description?: string } }>('projects.get_by_id', { project: projectId });
    const metric = localStorage.getItem(`${OVERVIEW_METRIC_KEY}:${projectId}`);
    return data.project?.description || metric ? routes.projectOverview(projectId) : routes.tasks(projectId);
  } catch {
    return routes.tasks(projectId);
  }
}

/** Opens a project on its sub projects, overview or tasks page. */
export function useOpenProject() {
  const navigate = useNavigate();
  return async (project: { id: string; sub_projects?: unknown[] | null }) => {
    if (project.sub_projects && project.sub_projects.length > 0) {
      navigate(routes.subProjects(project.id));
      return;
    }
    navigate(await projectLandingRoute(project.id));
  };
}

function Counter({ label, value, underLabel, variant }: { label: string; value: number | string; underLabel?: string; variant: string }) {
  return (
    <div className="counter-container">
      <div className={`circle-counter ${variant}`}><div className="counter">{value}</div></div>
      <div className="counter-label">{label}</div>
      {underLabel ? <div className="counter-label leave-space">{underLabel}</div> : null}
    </div>
  );
}

function subName(sub: string | SubProject): { id: string; name: string } {
  return typeof sub === 'string' ? { id: sub, name: sub } : { id: sub.id, name: sub.name ?? sub.id };
}

function breadcrumbsEllipsis(name: string) {
  const parts = name.split('/');
  if (parts.length < 2) return <span className="sub-path">{name}</span>;
  return (
    <>
      {parts.slice(0, -1).map((part, index) => <span key={`${part}-${index}`} className="sub-path">{part}<span className="sub-sep">/</span></span>)}
      <span className="sub-path double-width">{parts.at(-1)}</span>
    </>
  );
}

export type ProjectCardProps = {
  project?: ProjectRow;
  title?: string;
  to: string;
  hideMenu?: boolean;
  onOpen?: (project: ProjectRow | undefined) => void;
  onOpenSub?: (id: string) => void;
  onNewProject?: (project: ProjectRow) => void;
  onMoveTo?: (project: ProjectRow) => void;
  onDelete?: (project: ProjectRow) => void;
  onSettings?: (project: ProjectRow) => void;
  /** The caller's effective level; `none` renders a name-only row. Omitted when RBAC is off. */
  level?: AccessLevel;
};

/** Project card with counters, tags and a menu. */
export function ProjectCard({ project, title, to, hideMenu, onOpen, onOpenSub, onNewProject, onMoveTo, onDelete, onSettings, level }: ProjectCardProps) {
  const nameOnly = level === 'none';
  const canEdit = level === undefined || atLeast(level, 'edit');
  const canManage = level === undefined || atLeast(level, 'manage');
  const [activeTab, setActiveTab] = useState<1 | 2>(1);
  const isAllTasks = title === 'All Tasks';
  const isRoot = Boolean(project?.isRoot);
  const stats = project?.stats?.active;
  const status = stats?.status_count ?? {};
  const subProjects = project?.sub_projects ?? [];
  const subCount = isAllTasks || isRoot ? 0 : subProjects.length;
  const infinite = isAllTasks && !project?.stats;
  const total: number | string = infinite ? '∞' : stats?.total_tasks ?? 0;
  const running: number | string = infinite ? '∞' : status.in_progress ?? 0;
  const completed: number | string = infinite ? '∞' : stats?.completed_tasks_24h ?? status.completed ?? 0;
  const isExample = Boolean(project) && !isAllTasks && !isRoot && !project?.company?.id;
  const showMenu = Boolean(project) && !isAllTasks && !isRoot && !isExample && !hideMenu && !nameOnly && Boolean(onSettings || onNewProject || onMoveTo || onDelete);
  const name = title ?? (project ? (project.basename || shortName(project.name)) : '');
  const hidden = Boolean(project?.hidden || project?.system_tags?.includes('hidden'));
  const runtime = infinite ? 0 : stats?.total_runtime ?? 0;
  const counterVariant = (value: number | string, variant: string) => (infinite ? variant : Number(value) === 0 ? 'empty' : variant);

  const handleClick = (event: MouseEvent<HTMLAnchorElement>) => {
    if (!onOpen) return;
    event.preventDefault();
    onOpen(project);
  };

  return (
    <Link className={`project-card${nameOnly ? ' project-card--restricted' : ''}`} to={to} onClick={handleClick} data-id="projectCard">
      <div className="folder-tab" onClick={(event) => { if (subCount > 0) { event.preventDefault(); event.stopPropagation(); } }}>
        <div className={`first-tab-parts${subCount ? '' : ' hide-second-tab'}`} onClick={() => setActiveTab(1)}>
          <svg width="64" height="20" viewBox="0 0 64 20" aria-hidden="true">
            {subCount ? <path className={`project-tab ${activeTab === 2 ? 'first-tab' : 'second-tab-fill'}`} d="M30.06,0H64V20H30.06C29.93,19.78,30.06,11.93,30.06,0Z" /> : null}
            <path className={`project-tab${activeTab === 1 ? ' active' : ''}`} d="M35.61,0H6A6,6,0,0,0,0,6V20H60C44.82,12.36,49.37,0,35.61,0Z" />
            {activeTab === 2 ? <path className="project-tab second-tab-fill" d="M64,0V20H30C45.18,12.36,40.63,0,54.39,0Z" /> : null}
          </svg>
        </div>
        {subCount ? (
          <>
            <div className={`second-tab text${activeTab === 2 ? ' active' : ''}`} onClick={() => setActiveTab(2)}>{subCount} sub projects</div>
            <div className={`second-tab${activeTab === 2 ? ' active' : ''}`} onClick={() => setActiveTab(2)}>
              <svg width="28" height="20" viewBox="0 0 28 20" aria-hidden="true">
                <path className="project-tab" d="M3.61,0C17.37,0,12.82,12.36,28,20H0V0Z" />
              </svg>
            </div>
          </>
        ) : null}
      </div>
      <div className="card-container is-folder">
        {activeTab === 2 ? (
          <div className="tab-container second-tab-container">
            <div className="sub-projects-list" onClick={(event) => { event.preventDefault(); event.stopPropagation(); }}>
              {subProjects.map((sub) => {
                const item = subName(sub);
                return (
                  <a
                    key={item.id}
                    href={routes.project(item.id)}
                    title={item.name}
                    onClick={(event) => { event.preventDefault(); event.stopPropagation(); onOpenSub?.(item.id); }}
                  >{breadcrumbsEllipsis(item.name)}</a>
                );
              })}
            </div>
          </div>
        ) : (
          <div className="tab-container first-tab-container is-folder">
            <header>
              <div>
                <div className="card-name">
                  <span className="project-name" title={project?.name?.includes('/') ? project.name : undefined}>{name}</span>
                  {showMenu && project?.default_output_destination ? <span className="al-icon al-ico-info-circle sm info-icon" title={`Default output destination: ${project.default_output_destination}`} /> : null}
                  {project?.system_tags?.includes('default') ? <span className="project-tag">Sample</span> : null}
                  {showMenu && project ? (
                    <Menu
                      className="menu-wrapper"
                      button={({ open, toggle }) => (
                        <button type="button" className={`pr-card-menu-button${open ? ' menu-opened' : ''}`} aria-label="Project menu" onClick={(event) => { event.preventDefault(); toggle(); }}>
                          <span className="al-icon al-ico-bars-menu" />
                        </button>
                      )}
                    >
                      <MenuItem label="Project Settings" icon="al-ico-settings" dataId="Edit" disabled={!project.company?.id} onClick={() => onSettings?.(project)} />
                      <MenuItem label="New Project" icon="al-ico-add" dataId="New Project" disabled={!canEdit} onClick={() => onNewProject?.(project)} />
                      <MenuItem label="Move to" icon="al-ico-move-to" dataId="Move To" disabled={!canManage} onClick={() => onMoveTo?.(project)} />
                      <MenuItem label="Delete" icon="al-ico-trash" dataId="Delete" disabled={!canManage} onClick={() => onDelete?.(project)} />
                    </Menu>
                  ) : null}
                </div>
              </div>
            </header>
            <div className="line" />
            {nameOnly ? <div className="card-body"><div className="cell-secondary" title="Open to see the sub projects you can use">Restricted</div></div> : <div className="card-body">
              <div className="project-card__stats-row">
                <Counter label="TOTAL" value={total} variant={counterVariant(total, 'total')} />
                <Counter label="RUNNING" value={running} variant={counterVariant(running, 'running')} />
                <Counter label="COMPLETED" value={completed} underLabel="(24 hrs)" variant={counterVariant(completed, 'completed')} />
              </div>
            </div>}
            <footer>
              <div className="d-flex-center">
                <div className="tag">{hidden ? <span className="al-icon al-ico-ghost sm-md" /> : null}</div>
                <div className="footer-title">{`COMPUTE TIME: ${convertSecToDaysHrsMinsSec(runtime)}`}</div>
                <div className="tag" />
              </div>
              {isExample ? <div className="ribbon"><div className="txt">EXAMPLE</div></div> : null}
            </footer>
          </div>
        )}
      </div>
    </Link>
  );
}
