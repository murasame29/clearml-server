import { useEffect, useState } from 'react';
import { Link, useNavigate } from 'react-router-dom';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { api } from '../lib/api';
import { formatRelative, titleCase } from '../lib/format';
import { useProjects, useReports } from '../hooks';
import type { Task } from '../lib/types';
import { useAuth } from '../lib/auth';
import { useShowOnlyUserWork } from '../lib/workScope';
import { Button, Modal, QueryBoundary, TextAreaField, TextField } from '../components/ui';
import { ProjectCard } from './ProjectsPage';
import { routes } from '../lib/routes';

const CARD_WIDTH = 352;
const CARD_GAP = 24;

// Mirrors the official dashboard: as many 352px cards as fit in one row.
function useCardsInRow(): number {
  const compute = () => Math.max(1, Math.floor((window.innerWidth - 64 - 48 + CARD_GAP) / (CARD_WIDTH + CARD_GAP)));
  const [count, setCount] = useState(compute);
  useEffect(() => {
    const onResize = () => setCount(compute());
    window.addEventListener('resize', onResize);
    return () => window.removeEventListener('resize', onResize);
  }, []);
  return count;
}

function formatTaskDate(value?: string): string {
  if (!value) return '—';
  const date = new Date(value);
  if (Number.isNaN(date.getTime())) return '—';
  const month = date.toLocaleString('en-US', { month: 'short' });
  const time = date.toLocaleTimeString('en-GB', { hour: '2-digit', minute: '2-digit' });
  return `${month} ${date.getDate()} ${date.getFullYear()} ${time}`;
}

// Official cards treat entities without a company as built-in examples.
function isExample(item: Task): boolean {
  const company = item.company;
  return typeof company === 'object' ? !company?.id : company === '';
}

function useRecentTasks(userId?: string) {
  return useQuery({
    queryKey: ['tasks', 'recent-dashboard', userId ?? ''],
    queryFn: async () => (await api<{ tasks: Task[] }>('tasks.get_all_ex', {
      page: 0,
      page_size: 5,
      order_by: ['-last_update'],
      status: ['published', 'closed', 'failed', 'stopped', 'in_progress', 'completed'],
      type: ['__$not', 'annotation_manual', '__$not', 'annotation', '__$not', 'dataset_import'],
      only_fields: ['type', 'status', 'created', 'name', 'id', 'last_update', 'started', 'project.name'],
      system_tags: ['-archived', '-pipeline'],
      ...(userId ? { user: [userId] } : {}),
    })).tasks ?? [],
  });
}

function PlusCard({ onClick, label }: { onClick: () => void; label: string }) {
  return (
    <button type="button" className="plus-card" onClick={onClick} aria-label={label}>
      <span className="plus-card__body"><span className="al-icon al-ico-plus plus-icon xl" /></span>
    </button>
  );
}

function CreateProjectModal({ onClose }: { onClose: () => void }) {
  const queryClient = useQueryClient();
  const navigate = useNavigate();
  const [name, setName] = useState('');
  const [description, setDescription] = useState('');
  const [error, setError] = useState('');
  const [saving, setSaving] = useState(false);
  const create = async () => {
    setSaving(true);
    try {
      const data = await api<{ id: string }>('projects.create', { name: name.trim(), description: description.trim() });
      await queryClient.invalidateQueries({ queryKey: ['projects'] });
      onClose();
      navigate(routes.project(data.id));
    } catch (caught) {
      setError(caught instanceof Error ? caught.message : String(caught));
    } finally {
      setSaving(false);
    }
  };
  return (
    <Modal title="NEW PROJECT" onClose={onClose} actions={<><Button onClick={onClose}>Cancel</Button><Button variant="primary" disabled={name.trim().length < 3 || saving} onClick={() => void create()}>{saving ? 'Creating…' : 'Create Project'}</Button></>}>
      {error ? <div className="error-banner" role="alert">{error}</div> : null}
      <TextField label="Project name" value={name} onChange={setName} required autoFocus />
      <TextAreaField label="Description" value={description} onChange={setDescription} />
    </Modal>
  );
}

function CreateReportModal({ onClose }: { onClose: () => void }) {
  const queryClient = useQueryClient();
  const navigate = useNavigate();
  const projects = useProjects();
  const [name, setName] = useState('');
  const [project, setProject] = useState('');
  const [comment, setComment] = useState('');
  const [error, setError] = useState('');
  const [saving, setSaving] = useState(false);
  const create = async () => {
    setSaving(true);
    try {
      const data = await api<{ id: string }>('reports.create', { name: name.trim(), project: project || undefined, comment: comment.trim() || undefined });
      await queryClient.invalidateQueries({ queryKey: ['reports'] });
      onClose();
      navigate(routes.report(data.id));
    } catch (caught) {
      setError(caught instanceof Error ? caught.message : String(caught));
    } finally {
      setSaving(false);
    }
  };
  return (
    <Modal title="NEW REPORT" onClose={onClose} actions={<><Button onClick={onClose}>Cancel</Button><Button variant="primary" disabled={name.trim().length < 3 || saving} onClick={() => void create()}>{saving ? 'Creating…' : 'Create Report'}</Button></>}>
      {error ? <div className="error-banner" role="alert">{error}</div> : null}
      <TextField label="Report name" value={name} onChange={setName} required autoFocus />
      <label className="field">
        <span>Project</span>
        <select className="select" value={project} onChange={(event) => setProject(event.target.value)}>
          <option value="">No project</option>
          {(projects.data ?? []).map((item) => <option key={item.id} value={item.id}>{item.name}</option>)}
        </select>
      </label>
      <TextAreaField label="Description" value={comment} onChange={setComment} />
    </Modal>
  );
}

export function DashboardPage() {
  const navigate = useNavigate();
  const { user } = useAuth();
  const onlyMine = useShowOnlyUserWork();
  const userId = onlyMine ? user?.id : undefined;
  const cardsInRow = useCardsInRow();
  const projects = useProjects('', cardsInRow, userId);
  const reports = useReports('', cardsInRow, userId);
  const tasks = useRecentTasks(userId);
  const [creatingProject, setCreatingProject] = useState(false);
  const [creatingReport, setCreatingReport] = useState(false);
  const projectItems = (projects.data ?? []).slice(0, cardsInRow);
  const reportItems = (reports.data ?? []).slice(0, cardsInRow);
  const rowWidth = cardsInRow * CARD_WIDTH + (cardsInRow - 1) * CARD_GAP;

  return (
    <div className="dashboard-body">
      <div className="recent">
        <section className="sm-card-list-layout dashboard-cards">
          <div className="sm-card-list-header">
            <div className="recent-title">
              RECENT PROJECTS
              <Link className="btn view-all" to="/projects">VIEW ALL</Link>
            </div>
            <Button className="projects-new" variant="primary" icon={<span className="al-ico-add" />} onClick={() => setCreatingProject(true)}>NEW PROJECT</Button>
          </div>
          <QueryBoundary loading={projects.isLoading} error={projects.error}>
            {projectItems.map((project) => <ProjectCard key={project.id} project={project} to={routes.project(project.id)} />)}
          </QueryBoundary>
        </section>

        <section className="sm-card-list-layout dashboard-cards">
          <div className="sm-card-list-header">
            <div className="recent-title">
              RECENT REPORTS
              <Link className="btn view-all" to="/reports">VIEW ALL</Link>
            </div>
            <Button className="projects-new" variant="primary" icon={<span className="al-ico-add" />} onClick={() => setCreatingReport(true)}>NEW REPORT</Button>
          </div>
          <QueryBoundary loading={reports.isLoading} error={reports.error}>
            {reportItems.map((report) => (
              <Link className="report-card" to={routes.report(report.id)} key={report.id}>
                <div className="report-card__container">
                  <header>
                    <div className="card-name"><span className="report-name">{report.name}</span></div>
                    <div className="sub-title">{report.user?.name ?? ''}</div>
                    <div className="sub-title sub-title--row">
                      <span>{report.last_update ? `Updated ${formatRelative(report.last_update)}` : ''}</span>
                      {report.status === 'published' ? <span className="report-status"><span className="al-icon al-ico-published" />Published</span> : null}
                    </div>
                  </header>
                  <div className="line" />
                  <div className="report-card__body"><div className="comment">{report.comment || ''}</div></div>
                  <footer className="report-card__footer">
                    {(report.tags ?? []).slice(0, 3).map((tag) => <span className="tag" key={tag}>{tag}</span>)}
                    {isExample(report) ? <div className="ribbon"><div className="txt">EXAMPLE</div></div> : null}
                  </footer>
                </div>
              </Link>
            ))}
            {reportItems.length < cardsInRow ? <PlusCard label="Create new report" onClick={() => setCreatingReport(true)} /> : null}
          </QueryBoundary>
        </section>

        <section className="recent-tasks" style={{ width: rowWidth }}>
          <div className="recent-header">
            <div className="recent-title">RECENT TASKS</div>
            <Button className="projects-new" variant="primary" icon={<span className="al-ico-queues" />} onClick={() => navigate(routes.workers())}>MANAGE WORKERS AND QUEUES</Button>
          </div>
          <div className="table-container">
            <QueryBoundary loading={tasks.isLoading} error={tasks.error}>
              <table className="data-table recent-tasks-table">
                <thead><tr><th>TYPE</th><th>TITLE</th><th>PROJECT</th><th>STARTED</th><th>UPDATED</th><th>STATUS</th></tr></thead>
                <tbody>
                  {(tasks.data ?? []).map((task) => (
                    <tr key={task.id} data-row-link="true" onClick={() => navigate(routes.task(task.id))}>
                      <td><span className="task-type"><span className={`al-icon al-ico-type-${(task.type ?? 'training').replace(/_/g, '-')}`} /><span>{titleCase(task.type)}</span></span></td>
                      <td><div className="experiment-name">{task.name}</div></td>
                      <td><div className="experiment-name">{task.project?.name ?? ''}</div></td>
                      <td>{formatTaskDate(task.started)}</td>
                      <td>{formatTaskDate(task.last_update)}</td>
                      <td><span className={`task-status ${task.status ?? ''}`}><span className={`al-icon al-ico-status-${task.status}`} />{titleCase(task.status)}</span></td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </QueryBoundary>
          </div>
        </section>
      </div>
      {creatingProject ? <CreateProjectModal onClose={() => setCreatingProject(false)} /> : null}
      {creatingReport ? <CreateReportModal onClose={() => setCreatingReport(false)} /> : null}
    </div>
  );
}
