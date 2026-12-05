import { useEffect, useMemo, useState } from 'react';
import { useNavigate, useParams, useSearchParams } from 'react-router-dom';
import { useQueryClient } from '@tanstack/react-query';
import { FlaskConical, Plus } from 'lucide-react';
import { Button, EmptyState, Modal, PageHeader, QueryBoundary, SearchInput, StatusBadge, Tags, TextField, useDebouncedValue } from '../components/ui';
import { api } from '../lib/api';
import { formatDuration, formatTimeShort, projectName } from '../lib/format';
import { useProjects, useTasks } from '../hooks';
import { routes } from '../lib/routes';

export function ExperimentsPage() {
  const [searchParams, setSearchParams] = useSearchParams();
  const navigate = useNavigate();
  const queryClient = useQueryClient();
  const { projectId } = useParams<{ projectId: string }>();
  const initialProject = searchParams.get('project') ?? (projectId && projectId !== '*' ? projectId : '');
  const [project, setProject] = useState(initialProject);
  const [search, setSearch] = useState(searchParams.get('search') ?? '');
  const debounced = useDebouncedValue(search);
  const tasks = useTasks({ search: debounced, project: project || undefined });
  const projects = useProjects();
  const [creating, setCreating] = useState(false);
  const [name, setName] = useState('');
  const [newProject, setNewProject] = useState(initialProject);
  const [saving, setSaving] = useState(false);

  useEffect(() => {
    if (searchParams.get('search')) setSearch(searchParams.get('search') ?? '');
    if (searchParams.get('project')) setProject(searchParams.get('project') ?? '');
    if (searchParams.get('new') === '1') setCreating(true);
  }, [searchParams]);

  const items = useMemo(() => tasks.data ?? [], [tasks.data]);
  const close = () => {
    setCreating(false);
    setName('');
    if (searchParams.has('new')) {
      searchParams.delete('new');
      setSearchParams(searchParams, { replace: true });
    }
  };

  const create = async () => {
    if (!name.trim() || !newProject) return;
    setSaving(true);
    try {
      const data = await api<{ id: string }>('tasks.create', {
        name: name.trim(),
        project: newProject,
        type: 'training',
      });
      await queryClient.invalidateQueries({ queryKey: ['tasks'] });
      close();
      navigate(routes.task(data.id));
    } finally {
      setSaving(false);
    }
  };

  return (
    <>
      <PageHeader
        title="Experiments"
        subtitle={`${items.length} experiments`}
        actions={<Button variant="primary" icon={<Plus size={17} />} onClick={() => setCreating(true)}>New experiment</Button>}
      />
      <div className="toolbar">
        <SearchInput value={search} onChange={setSearch} placeholder="Search experiments" />
        <select className="select" style={{ maxWidth: 280 }} value={project} onChange={(event) => setProject(event.target.value)} aria-label="Filter by project">
          <option value="">All projects</option>
          {(projects.data ?? []).map((item) => <option key={item.id} value={item.id}>{item.name}</option>)}
        </select>
      </div>
      <QueryBoundary loading={tasks.isLoading} error={tasks.error}>
        {items.length === 0 ? (
          <EmptyState icon={<FlaskConical size={42} />} title="No experiments found" description="Create an experiment or adjust the current filters." />
        ) : (
          <div className="table-container">
            <table className="data-table">
              <thead>
                <tr><th>Name</th><th>Project</th><th>Status</th><th>Type</th><th>Duration</th><th>Iteration</th><th>Tags</th><th>Last update</th></tr>
              </thead>
              <tbody>
                {items.map((task) => (
                  <tr key={task.id} data-row-link="true" onClick={() => navigate(routes.task(task.id))}>
                    <td className="cell-primary">{task.name}</td>
                    <td>{projectName(task.project)}</td>
                    <td><StatusBadge status={task.status} /></td>
                    <td>{task.type || '—'}</td>
                    <td>{formatDuration(task.active_duration)}</td>
                    <td>{task.last_iteration ?? 0}</td>
                    <td><Tags values={task.tags} /></td>
                    <td>{formatTimeShort(task.last_update)}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </QueryBoundary>
      {creating ? (
        <Modal
          title="New Experiment"
          onClose={close}
          actions={<><Button onClick={close}>Cancel</Button><Button variant="primary" onClick={() => void create()} disabled={!name.trim() || !newProject || saving}>{saving ? 'Creating…' : 'Create'}</Button></>}
        >
          <TextField label="Experiment name" value={name} onChange={setName} required autoFocus placeholder="e.g. train-resnet50" />
          <label className="field">
            <span>Project</span>
            <select className="select" value={newProject} onChange={(event) => setNewProject(event.target.value)} required>
              <option value="">Select a project</option>
              {(projects.data ?? []).map((item) => <option key={item.id} value={item.id}>{item.name}</option>)}
            </select>
          </label>
        </Modal>
      ) : null}
    </>
  );
}
