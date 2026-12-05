import { useEffect, useMemo, useState } from 'react';
import { Link, useSearchParams } from 'react-router-dom';
import { useQueryClient } from '@tanstack/react-query';
import { FolderPlus } from 'lucide-react';
import { Button, EmptyState, Modal, PageHeader, QueryBoundary, SearchInput, Tags, TextAreaField, TextField, useDebouncedValue } from '../components/ui';
import { api } from '../lib/api';
import { formatDate } from '../lib/format';
import { useProjects } from '../hooks';

export function ProjectsPage() {
  const [searchParams, setSearchParams] = useSearchParams();
  const [search, setSearch] = useState(searchParams.get('search') ?? '');
  const debounced = useDebouncedValue(search);
  const projects = useProjects(debounced);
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
      window.location.assign(`/projects/${data.id}`);
    } finally {
      setSaving(false);
    }
  };

  return (
    <>
      <PageHeader title="Projects" subtitle={`${items.length} projects`} actions={<Button variant="primary" icon={<FolderPlus size={17} />} onClick={() => setCreating(true)}>New project</Button>} />
      <div className="toolbar">
        <SearchInput value={search} onChange={setSearch} placeholder="Search projects" />
      </div>
      <QueryBoundary loading={projects.isLoading} error={projects.error}>
        {items.length === 0 ? (
          <EmptyState title="No projects found" description="Create a project to start organizing experiments, models, and reports." />
        ) : (
          <div className="page-body">
            <div className="card-grid">
              {items.map((project) => (
                <Link className="card card--link" to={`/projects/${project.id}`} key={project.id}>
                  <h3 className="card__title">{project.name}</h3>
                  <p className="card__description">{project.description || 'No description provided.'}</p>
                  <Tags values={project.tags} />
                  <div className="card__meta" style={{ marginTop: 14 }}>
                    <span>Updated {formatDate(project.last_update)}</span>
                  </div>
                </Link>
              ))}
            </div>
          </div>
        )}
      </QueryBoundary>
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
