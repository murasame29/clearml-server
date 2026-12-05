import { useState } from 'react';
import { useNavigate } from 'react-router-dom';
import { Workflow } from 'lucide-react';
import { useTasks } from '../hooks';
import { EmptyState, PageHeader, QueryBoundary, SearchInput, StatusBadge, useDebouncedValue } from '../components/ui';
import { formatDate, formatDuration, projectName } from '../lib/format';
import { routes } from '../lib/routes';

export function PipelinesPage() {
  const [search, setSearch] = useState('');
  const debounced = useDebouncedValue(search);
  const pipelines = useTasks({ search: debounced, type: ['controller'], pageSize: 100 });
  const navigate = useNavigate();
  const items = pipelines.data ?? [];

  return (
    <>
      <PageHeader title="Pipelines" subtitle={`${items.length} pipeline controllers`} />
      <div className="toolbar"><SearchInput value={search} onChange={setSearch} placeholder="Search pipelines" /></div>
      <QueryBoundary loading={pipelines.isLoading} error={pipelines.error}>
        {items.length === 0 ? <EmptyState icon={<Workflow size={42} />} title="No pipelines found" description="Pipeline controllers appear here after they are created or run." /> : (
          <div className="table-container">
            <table className="data-table">
              <thead><tr><th>Pipeline</th><th>Project</th><th>Status</th><th>Duration</th><th>Last iteration</th><th>Last update</th></tr></thead>
              <tbody>
                {items.map((pipeline) => (
                  <tr key={pipeline.id} data-row-link="true" onClick={() => navigate(routes.task(pipeline.id))}>
                    <td className="cell-primary">{pipeline.name}</td>
                    <td>{projectName(pipeline.project)}</td>
                    <td><StatusBadge status={pipeline.status} /></td>
                    <td>{formatDuration(pipeline.active_duration)}</td>
                    <td>{pipeline.last_iteration ?? 0}</td>
                    <td>{formatDate(pipeline.last_update)}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </QueryBoundary>
    </>
  );
}
