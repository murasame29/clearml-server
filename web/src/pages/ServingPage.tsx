import { useQuery } from '@tanstack/react-query';
import { Network } from 'lucide-react';
import { api } from '../lib/api';
import { EmptyState, PageHeader, QueryBoundary } from '../components/ui';

type Endpoint = {
  endpoint?: string;
  model?: string;
  url?: string;
  instances?: number;
  uptime_sec?: number;
  requests?: number;
  requests_min?: number;
  latency_ms?: number;
  last_update?: string;
};

export function ServingPage() {
  const endpoints = useQuery({
    queryKey: ['serving-endpoints'],
    queryFn: async () => (await api<{ endpoints: Endpoint[] }>('serving.get_endpoints', {})).endpoints ?? [],
    refetchInterval: 15_000,
  });
  const items = endpoints.data ?? [];

  return (
    <>
      <PageHeader title="Model Endpoints" subtitle={`${items.length} endpoints`} />
      <QueryBoundary loading={endpoints.isLoading} error={endpoints.error}>
        {items.length === 0 ? <EmptyState icon={<Network size={42} />} title="No model endpoints" description="Deploy a model endpoint to serve predictions and monitor it here." /> : (
          <div className="table-container">
            <table className="data-table">
              <thead><tr><th>Endpoint</th><th>URL</th><th>Model</th><th>Instances</th><th>Requests</th><th>Latency</th></tr></thead>
              <tbody>
                {items.map((endpoint, index) => (
                  <tr key={endpoint.url ?? index}>
                    <td className="cell-primary">{endpoint.endpoint || endpoint.url}</td>
                    <td>{endpoint.url || '—'}</td>
                    <td>{endpoint.model || '—'}</td>
                    <td>{endpoint.instances ?? 0}</td>
                    <td>{endpoint.requests ?? 0}</td>
                    <td>{endpoint.latency_ms ?? 0} ms</td>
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
