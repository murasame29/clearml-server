import { useState } from 'react';
import { useNavigate } from 'react-router-dom';
import { Database } from 'lucide-react';
import { useTasks } from '../hooks';
import { EmptyState, PageHeader, QueryBoundary, SearchInput, StatusBadge, useDebouncedValue } from '../components/ui';
import { formatDate, projectName } from '../lib/format';
import { routes } from '../lib/routes';

export function DatasetsPage() {
  const [search, setSearch] = useState('');
  const debounced = useDebouncedValue(search);
  const datasets = useTasks({ search: debounced, type: ['data_processing'], pageSize: 100 });
  const navigate = useNavigate();
  const items = datasets.data ?? [];

  return (
    <>
      <PageHeader title="Datasets" subtitle={`${items.length} datasets`} />
      <div className="toolbar"><SearchInput value={search} onChange={setSearch} placeholder="Search datasets" /></div>
      <QueryBoundary loading={datasets.isLoading} error={datasets.error}>
        {items.length === 0 ? <EmptyState icon={<Database size={42} />} title="No datasets found" description="Datasets created with ClearML Data will appear here." /> : (
          <div className="table-container">
            <table className="data-table">
              <thead><tr><th>Name</th><th>Project</th><th>Status</th><th>Last iteration</th><th>Last update</th></tr></thead>
              <tbody>
                {items.map((dataset) => (
                  <tr key={dataset.id} data-row-link="true" onClick={() => navigate(routes.task(dataset.id))}>
                    <td className="cell-primary">{dataset.name}</td>
                    <td>{projectName(dataset.project)}</td>
                    <td><StatusBadge status={dataset.status} /></td>
                    <td>{dataset.last_iteration ?? 0}</td>
                    <td>{formatDate(dataset.last_update)}</td>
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
