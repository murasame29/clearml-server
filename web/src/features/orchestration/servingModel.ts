import { api } from '../../lib/api';
import { uuidV5Url } from './uuid5';

export type Endpoint = {
  id: string;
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

export type LoadingInstance = {
  id: string;
  model?: string;
  age_sec?: number;
  preprocess_artifact?: string;
  input_type?: string;
  input_size?: number;
};

export type InstanceRef = { type: string; value: string };
export type EndpointInstance = {
  id: string;
  uptime_sec?: number;
  requests?: number;
  requests_min?: number;
  cpu_count?: number;
  gpu_count?: number;
  latency_ms?: number;
  reference?: InstanceRef[];
};

export type EndpointDetails = Endpoint & {
  model_source?: string;
  preprocess_artifact?: string;
  input_type?: string;
  input_size?: number;
  instances: EndpointInstance[];
};

export type HistorySeries = { title?: string; dates?: number[]; values?: number[] };
export type HistoryResponse = { total?: HistorySeries; instances?: Record<string, HistorySeries> };

/** Lists active model endpoints. */
export async function fetchEndpoints(): Promise<Endpoint[]> {
  const res = await api<{ endpoints?: Endpoint[] }>('serving.get_endpoints', {});
  return (res.endpoints ?? []).map((endpoint) => ({ ...endpoint, id: uuidV5Url(endpoint.url ?? '') }));
}

/** Lists model instances that are still loading. */
export async function fetchLoadingInstances(): Promise<LoadingInstance[]> {
  const res = await api<{ instances?: LoadingInstance[] }>('serving.get_loading_instances', {});
  return res.instances ?? [];
}

/** Loads one endpoint with its instances. */
export const fetchEndpointDetails = (url: string) => api<EndpointDetails>('serving.get_endpoint_details', { endpoint_url: url });
