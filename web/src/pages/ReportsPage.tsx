import { useEffect, useMemo, useState } from 'react';
import { useNavigate, useSearchParams } from 'react-router-dom';
import { useQueryClient } from '@tanstack/react-query';
import { FilePlus2 } from 'lucide-react';
import { api } from '../lib/api';
import { useProjects, useReports } from '../hooks';
import { Button, EmptyState, Modal, PageHeader, QueryBoundary, SearchInput, TextAreaField, TextField, useDebouncedValue } from '../components/ui';
import { formatTimeShort, projectName } from '../lib/format';
import { routes } from '../lib/routes';

export function ReportsPage() {
  const [searchParams, setSearchParams] = useSearchParams();
  const [search, setSearch] = useState('');
  const debounced = useDebouncedValue(search);
  const reports = useReports(debounced);
  const projects = useProjects();
  const queryClient = useQueryClient();
  const navigate = useNavigate();
  const [creating, setCreating] = useState(false);
  const [name, setName] = useState('');
  const [project, setProject] = useState('');
  const [comment, setComment] = useState('');
  const [saving, setSaving] = useState(false);

  useEffect(() => {
    if (searchParams.get('new') === '1') setCreating(true);
  }, [searchParams]);

  const items = useMemo(() => reports.data ?? [], [reports.data]);
  const close = () => {
    setCreating(false);
    setName('');
    setProject('');
    setComment('');
    if (searchParams.has('new')) {
      searchParams.delete('new');
      setSearchParams(searchParams, { replace: true });
    }
  };

  const create = async () => {
    if (!name.trim()) return;
    setSaving(true);
    try {
      const data = await api<{ id: string }>('reports.create', {
        name: name.trim(),
        project: project || undefined,
        comment: comment.trim() || undefined,
      });
      await queryClient.invalidateQueries({ queryKey: ['reports'] });
      close();
      navigate(routes.report(data.id));
    } finally {
      setSaving(false);
    }
  };

  return (
    <>
      <PageHeader title="Reports" subtitle={`${items.length} reports`} actions={<Button variant="primary" icon={<FilePlus2 size={17} />} onClick={() => setCreating(true)}>New report</Button>} />
      <div className="toolbar"><SearchInput value={search} onChange={setSearch} placeholder="Search reports" /></div>
      <QueryBoundary loading={reports.isLoading} error={reports.error}>
        {items.length === 0 ? <EmptyState title="No reports found" description="Create a report to share experiment results and notes." /> : (
          <div className="page-body">
            <div className="card-grid">
              {items.map((report) => (
                <article className="card card--link" key={report.id} onClick={() => navigate(routes.report(report.id))}>
                  <h3 className="card__title">{report.name}</h3>
                  <p className="card__description">{report.comment || 'ClearML report'}</p>
                  <div className="card__meta"><span>{projectName(report.project)}</span><span>{formatTimeShort(report.last_update)}</span></div>
                </article>
              ))}
            </div>
          </div>
        )}
      </QueryBoundary>
      {creating ? (
        <Modal
          title="New Report"
          onClose={close}
          actions={<><Button onClick={close}>Cancel</Button><Button variant="primary" onClick={() => void create()} disabled={!name.trim() || saving}>{saving ? 'Creating…' : 'Create'}</Button></>}
        >
          <TextField label="Report name" value={name} onChange={setName} required autoFocus placeholder="e.g. weekly-training-summary" />
          <label className="field">
            <span>Project</span>
            <select className="select" value={project} onChange={(event) => setProject(event.target.value)}>
              <option value="">No project</option>
              {(projects.data ?? []).map((item) => <option key={item.id} value={item.id}>{item.name}</option>)}
            </select>
          </label>
          <TextAreaField label="Description" value={comment} onChange={setComment} placeholder="Optional report description" />
        </Modal>
      ) : null}
    </>
  );
}
