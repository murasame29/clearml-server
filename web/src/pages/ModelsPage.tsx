import { useMemo, useState } from 'react';
import { useNavigate } from 'react-router-dom';
import { Box } from 'lucide-react';
import { EmptyState, PageHeader, QueryBoundary, SearchInput, Tags, useDebouncedValue } from '../components/ui';
import { formatTimeShort, projectName } from '../lib/format';
import { useModels } from '../hooks';
import { routes } from '../lib/routes';

export function ModelsPage() {
  const [search, setSearch] = useState('');
  const debounced = useDebouncedValue(search);
  const models = useModels(debounced);
  const navigate = useNavigate();
  const items = useMemo(() => models.data ?? [], [models.data]);

  return (
    <>
      <PageHeader title="Models" subtitle={`${items.length} models`} />
      <div className="toolbar"><SearchInput value={search} onChange={setSearch} placeholder="Search models" /></div>
      <QueryBoundary loading={models.isLoading} error={models.error}>
        {items.length === 0 ? (
          <EmptyState icon={<Box size={42} />} title="No models found" description="Models produced by experiments will appear here." />
        ) : (
          <div className="table-container">
            <table className="data-table">
              <thead><tr><th>Name</th><th>Project</th><th>Framework</th><th>Ready</th><th>Tags</th><th>Created</th></tr></thead>
              <tbody>
                {items.map((model) => (
                  <tr key={model.id} data-row-link="true" onClick={() => navigate(routes.model(model.id))}>
                    <td className="cell-primary">{model.name}</td>
                    <td>{projectName(model.project)}</td>
                    <td>{model.framework || '—'}</td>
                    <td>{model.ready ? 'Yes' : 'No'}</td>
                    <td><Tags values={model.tags} /></td>
                    <td>{formatTimeShort(model.created)}</td>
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
