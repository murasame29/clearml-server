import { useEffect, useMemo, useState } from 'react';
import { Link, useSearchParams } from 'react-router-dom';
import { useQueryClient } from '@tanstack/react-query';
import { Button, EmptyState, Modal, QueryBoundary, TextAreaField, TextField } from '../components/ui';
import { api } from '../lib/api';
import { formatClock } from '../lib/format';
import { useProjects } from '../hooks';
import type { Project } from '../lib/types';
import { routes } from '../lib/routes';

function projectBase(project: Project): string {
  return project.basename || project.name.split('/').filter(Boolean).at(-1) || project.name;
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

export function ProjectCard({ project, title, to }: { project?: Project; title?: string; to: string }) {
  const isAllTasks = title === 'All Tasks';
  const stats = project?.stats?.active;
  const status = stats?.status_count ?? {};
  const subProjects = project?.sub_projects?.length ?? 0;
  const total: number | string = isAllTasks ? '∞' : stats?.total_tasks ?? 0;
  const running: number | string = isAllTasks ? '∞' : status.in_progress ?? 0;
  const completed: number | string = isAllTasks ? '∞' : status.completed ?? 0;
  const runtime = isAllTasks ? 0 : stats?.total_runtime ?? 0;
  return (
    <Link className="project-card" to={to}>
      <div className="folder-tab">
        <div className={`first-tab-parts${subProjects ? '' : ' hide-second-tab'}`}>
          <svg width="64" height="20" viewBox="0 0 64 20" aria-hidden="true">
            {subProjects ? <path className="project-tab" d="M30.06,0H64V20H30.06C29.93,19.78,30.06,11.93,30.06,0Z" /> : null}
            <path className="project-tab" d="M35.61,0H6A6,6,0,0,0,0,6V20H60C44.82,12.36,49.37,0,35.61,0Z" />
          </svg>
        </div>
        {subProjects ? (
          <>
            <div className="second-tab text">{subProjects} sub projects</div>
            <div className="second-tab">
              <svg width="28" height="20" viewBox="0 0 28 20" aria-hidden="true">
                <path className="project-tab" d="M3.61,0C17.37,0,12.82,12.36,28,20H0V0Z" />
              </svg>
            </div>
          </>
        ) : null}
      </div>
      <div className="card-container is-folder">
        <div className="tab-container first-tab-container is-folder">
          <header>
            <div>
              <div className="card-name"><span className="project-name">{title ?? (project ? projectBase(project) : '')}</span></div>
            </div>
          </header>
          <div className="line" />
          <div className="card-body">
            <div className="project-card__stats-row">
              <Counter label="TOTAL" value={total} variant={isAllTasks ? 'total' : 'empty'} />
              <Counter label="RUNNING" value={running} variant={isAllTasks ? 'running' : 'empty'} />
              <Counter label="COMPLETED" value={completed} underLabel="(24 hrs)" variant={isAllTasks ? 'completed' : 'empty'} />
            </div>
          </div>
          <footer>
            <div className="d-flex-center">
              <div className="tag" />
              <div className="footer-title">{`COMPUTE TIME:  ${formatClock(runtime)}`}</div>
              <div className="tag" />
            </div>
            {project && !project.company?.id ? <div className="ribbon"><div className="txt">EXAMPLE</div></div> : null}
          </footer>
        </div>
      </div>
    </Link>
  );
}

export function ProjectsPage() {
  const [searchParams, setSearchParams] = useSearchParams();
  const [search, setSearch] = useState(searchParams.get('search') ?? '');
  const [searchOpen, setSearchOpen] = useState(Boolean(search));
  const projects = useProjects(search);
  const queryClient = useQueryClient();
  const [creating, setCreating] = useState(false);
  const [name, setName] = useState('');
  const [description, setDescription] = useState('');
  const [saving, setSaving] = useState(false);

  useEffect(() => {
    setCreating(searchParams.get('new') === '1');
  }, [searchParams]);

  const items = useMemo(() => projects.data ?? [], [projects.data]);

  const closeCreate = () => {
    setCreating(false);
    setName('');
    setDescription('');
    if (searchParams.has('new')) {
      searchParams.delete('new');
      setSearchParams(searchParams, { replace: true });
    }
  };

  const create = async () => {
    if (!name.trim()) return;
    setSaving(true);
    try {
      const data = await api<{ id: string }>('projects.create', { name: name.trim(), description: description.trim() });
      await queryClient.invalidateQueries({ queryKey: ['projects'] });
      closeCreate();
      window.location.assign(routes.project(data.id));
    } finally {
      setSaving(false);
    }
  };

  return (
    <>
      <div className="projects-grid">
        <div className="projects-header">
          <div className="projects-header__left">
            <button className="projects-recent" onClick={() => void queryClient.invalidateQueries({ queryKey: ['projects'] })}>
              RECENT <span className="al-ico-dropdown-arrow" />
            </button>
            <button className="icon-button projects-filter-button" aria-label="Filter projects" onClick={() => setSearchOpen(true)}>
              <span className="al-ico-filter-off" />
            </button>
            <button className="icon-button projects-search-button" aria-label="Search" onClick={() => setSearchOpen(true)}>
              <span className="al-ico-search" />
            </button>
            {searchOpen ? (
              <input
                className="projects-search"
                value={search}
                onChange={(event) => setSearch(event.target.value)}
                placeholder="Search projects"
                aria-label="Search projects"
                autoFocus
              />
            ) : null}
          </div>
          <Button className="projects-new" variant="primary" icon={<span className="al-ico-add" />} onClick={() => setCreating(true)}>NEW PROJECT</Button>
        </div>
        <QueryBoundary loading={projects.isLoading} error={projects.error}>
          {items.length === 0 ? (
            <div style={{ gridColumn: '1 / -1' }}>
              <EmptyState title="No projects found" description="Create a project to start organizing experiments, models, and reports." />
            </div>
          ) : (
            <>
              <ProjectCard title="All Tasks" to={routes.tasks()} />
              {items.map((project) => <ProjectCard key={project.id} project={project} to={routes.project(project.id)} />)}
            </>
          )}
        </QueryBoundary>
      </div>
      {creating ? (
        <Modal
          title="New Project"
          onClose={closeCreate}
          actions={<><Button onClick={closeCreate}>Cancel</Button><Button variant="primary" onClick={() => void create()} disabled={!name.trim() || saving}>{saving ? 'Creating…' : 'Create'}</Button></>}
        >
          <TextField label="Project name" value={name} onChange={setName} required autoFocus placeholder="e.g. image-classification" />
          <TextAreaField label="Description" value={description} onChange={setDescription} placeholder="Optional project description" />
        </Modal>
      ) : null}
    </>
  );
}
