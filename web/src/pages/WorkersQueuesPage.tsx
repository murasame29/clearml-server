import { useState } from 'react';
import { useNavigate, useParams } from 'react-router-dom';
import { useQueryClient } from '@tanstack/react-query';
import { ListPlus, Server, Trash2 } from 'lucide-react';
import { api } from '../lib/api';
import { useQueues, useWorkers } from '../hooks';
import { Button, EmptyState, ErrorBanner, Modal, PageHeader, QueryBoundary, Tabs, Tags, TextField } from '../components/ui';
import { formatDate } from '../lib/format';

export function WorkersQueuesPage() {
  const { tab: tabParam } = useParams<{ tab: string }>();
  const navigate = useNavigate();
  const tab = tabParam === 'queues' ? 'queues' : 'workers';
  const [error, setError] = useState<unknown>(null);
  const queues = useQueues();
  const workers = useWorkers();
  const queryClient = useQueryClient();
  const [creating, setCreating] = useState(false);
  const [name, setName] = useState('');
  const [displayName, setDisplayName] = useState('');
  const [saving, setSaving] = useState(false);

  const changeTab = (value: string) => {
    navigate(`/workers-and-queues/${value}`);
  };

  const create = async () => {
    if (!name.trim()) return;
    setSaving(true);
    try {
      await api('queues.create', { name: name.trim(), display_name: displayName.trim() || undefined });
      await queryClient.invalidateQueries({ queryKey: ['queues'] });
      setCreating(false);
      setName('');
      setDisplayName('');
    } catch (caught) {
      setError(caught);
    } finally {
      setSaving(false);
    }
  };

  const remove = async (id: string, queueName: string) => {
    if (!window.confirm(`Delete queue "${queueName}"?`)) return;
    try {
      await api('queues.delete', { queue: id });
      await queryClient.invalidateQueries({ queryKey: ['queues'] });
    } catch (caught) {
      setError(caught);
    }
  };

  return (
    <>
      <PageHeader
        title="Workers & Queues"
        subtitle={tab === 'workers' ? `${workers.data?.length ?? 0} workers` : `${queues.data?.length ?? 0} queues`}
        actions={tab === 'queues' ? <Button variant="primary" icon={<ListPlus size={17} />} onClick={() => setCreating(true)}>New queue</Button> : undefined}
      />
      <Tabs tabs={[{ value: 'workers', label: 'WORKERS' }, { value: 'queues', label: 'QUEUES' }]} value={tab} onChange={changeTab} />
      <ErrorBanner error={error} />
      {tab === 'queues' ? (
        <QueryBoundary loading={queues.isLoading} error={queues.error}>
          {!queues.data?.length ? <EmptyState icon={<Server size={42} />} title="No queues" description="Create a queue to route experiments to workers." /> : (
            <div className="table-container">
              <table className="data-table">
                <thead><tr><th>Name</th><th>Display name</th><th>Entries</th><th>Tags</th><th>Last update</th><th /></tr></thead>
                <tbody>
                  {queues.data.map((queue) => (
                    <tr key={queue.id}>
                      <td className="cell-primary">{queue.name}</td>
                      <td>{queue.display_name || '—'}</td>
                      <td>{queue.entries?.length ?? 0}</td>
                      <td><Tags values={queue.tags} /></td>
                      <td>{formatDate(queue.last_update)}</td>
                      <td style={{ textAlign: 'right' }}><Button variant="icon" aria-label={`Delete ${queue.name}`} onClick={() => void remove(queue.id, queue.name)}><Trash2 size={16} /></Button></td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}
        </QueryBoundary>
      ) : (
        <QueryBoundary loading={workers.isLoading} error={workers.error}>
          {!workers.data?.length ? <EmptyState icon={<Server size={42} />} title="No workers" description="Start a ClearML Agent to make workers available." /> : (
            <div className="table-container">
              <table className="data-table">
                <thead><tr><th>Worker</th><th>IP</th><th>Queues</th><th>Current task</th><th>Last activity</th></tr></thead>
                <tbody>
                  {workers.data.map((worker) => (
                    <tr key={worker.id}>
                      <td className="cell-primary">{worker.id}</td>
                      <td>{worker.ip || '—'}</td>
                      <td>{worker.queues?.map((queue) => queue.name).join(', ') || '—'}</td>
                      <td>{worker.task?.name || '—'}</td>
                      <td>{formatDate(worker.last_activity_time)}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}
        </QueryBoundary>
      )}
      {creating ? (
        <Modal
          title="New Queue"
          onClose={() => { setCreating(false); setName(''); setDisplayName(''); }}
          actions={<><Button onClick={() => { setCreating(false); setName(''); setDisplayName(''); }}>Cancel</Button><Button variant="primary" onClick={() => void create()} disabled={!name.trim() || saving}>{saving ? 'Creating…' : 'Create'}</Button></>}
        >
          <TextField label="Queue name" value={name} onChange={setName} required autoFocus placeholder="e.g. gpu-training" />
          <TextField label="Display name" value={displayName} onChange={setDisplayName} placeholder="Optional display name" />
        </Modal>
      ) : null}
    </>
  );
}
