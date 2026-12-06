import { api } from '../../lib/api';
import type { MetricValueType, TaskCol, TaskRow } from './model';

export type MetricVariant = { metric: string; metric_hash: string; variant: string; variant_hash: string };
export type HyperParam = { section: string; name: string };

const STORAGE_KEY = 'clearml-react-tasks-custom-cols';
const DELIMITER = '\u203A';
const VALUE_NAMES: Record<MetricValueType, string> = { value: '(Last)', min_value: '(Min)', max_value: '(Max)' };

export const metricColId = (metricHash: string, variantHash: string, valueType: MetricValueType) => `last_metrics.${metricHash}.${variantHash}.${valueType}`;
export const paramColId = (section: string, name: string) => `hyperparams.${section}.${name}`;
// Official encodeHyperParameter: dots inside a parameter name become %2E.
const encodeParam = (section: string, name: string) => `hyperparams.${section}.${name.replace(/\./g, '%2E')}.value`;

export function createMetricCol(variant: MetricVariant, valueType: MetricValueType): TaskCol {
  return {
    id: metricColId(variant.metric_hash, variant.variant_hash, valueType),
    header: `${variant.metric} ${DELIMITER} ${variant.variant} ${VALUE_NAMES[valueType]}`,
    width: 115,
    sortable: true,
    filterable: true,
    filterType: 'duration-numeric',
    custom: 'metric',
    metricHash: variant.metric_hash,
    variantHash: variant.variant_hash,
    valueType,
  };
}

export function createParamCol(section: string, name: string): TaskCol {
  return {
    id: paramColId(section, name),
    header: `${section}.${name}`,
    width: 200,
    sortable: true,
    filterable: true,
    searchableFilter: true,
    asyncFilter: true,
    custom: 'param',
    getter: encodeParam(section, name),
    section,
    paramName: name,
  };
}

export const queryField = (col: TaskCol) => col.getter ?? col.id;

export function customCellValue(task: TaskRow, col: TaskCol): string {
  const record = task as unknown as Record<string, Record<string, Record<string, Record<string, unknown>>>>;
  const value = col.custom === 'metric'
    ? record.last_metrics?.[col.metricHash ?? '']?.[col.variantHash ?? '']?.[col.valueType ?? 'value']
    : record.hyperparams?.[col.section ?? '']?.[col.paramName ?? '']?.value;
  return value === undefined || value === null ? '' : String(value);
}

export async function fetchMetricVariants(projectId: string): Promise<MetricVariant[]> {
  const data = await api<{ metrics: MetricVariant[] }>('projects.get_unique_metric_variants', { project: projectId === '*' ? null : projectId, include_subprojects: false });
  return [...(data.metrics ?? [])].sort((a, b) => a.metric.localeCompare(b.metric));
}

export async function fetchHyperParams(projectId: string): Promise<HyperParam[]> {
  const data = await api<{ parameters: HyperParam[] }>('projects.get_hyper_parameters', { project: projectId === '*' ? null : projectId, page_size: 5000, include_subprojects: false });
  return (data.parameters ?? []).filter((param) => param.section !== 'properties' || param.name !== 'version');
}

const ORDER_KEY = 'clearml-react-tasks-cols-order';

export function loadColsOrder(projectId: string): string[] | undefined {
  try {
    return (JSON.parse(localStorage.getItem(ORDER_KEY) ?? '{}') as Record<string, string[]>)[projectId];
  } catch {
    return undefined;
  }
}

export function saveColsOrder(projectId: string, order: string[] | undefined) {
  try {
    const all = JSON.parse(localStorage.getItem(ORDER_KEY) ?? '{}') as Record<string, string[] | undefined>;
    if (order) all[projectId] = order; else delete all[projectId];
    localStorage.setItem(ORDER_KEY, JSON.stringify(all));
  } catch {
    // Persisting the order is best effort.
  }
}

/** Official table: columns listed in colsOrder first (in that order), the rest keep their position after them. */
export function applyColsOrder(cols: TaskCol[], order: string[] | undefined): TaskCol[] {
  if (!order?.length) return cols;
  const ordered = order.map((id) => cols.find((col) => col.id === id)).filter((col): col is TaskCol => Boolean(col));
  return [...ordered, ...cols.filter((col) => !order.includes(col.id))];
}

export async function fetchHyperParamValues(col: TaskCol, projectId: string, search: string, page: number): Promise<string[]> {
  const data = await api<{ values: Array<string | null> }>('projects.get_hyperparam_values', {
    include_subprojects: false,
    section: col.section,
    name: col.paramName,
    ...(projectId !== '*' && { projects: [projectId] }),
    page,
    page_size: 50,
    pattern: search.replace(/[.*+?^${}()|[\]\\]/g, '\\$&'),
  });
  return (data.values ?? []).filter((value): value is string => value !== null && value !== undefined && value !== '');
}

export function loadCustomCols(projectId: string): TaskCol[] {
  try {
    const all = JSON.parse(localStorage.getItem(STORAGE_KEY) ?? '{}') as Record<string, TaskCol[]>;
    return (all[projectId] ?? []).map((col) => (col.custom === 'metric'
      ? { ...col, filterable: true, filterType: 'duration-numeric' as const }
      : { ...col, filterable: true, searchableFilter: true, asyncFilter: true }));
  } catch {
    return [];
  }
}

export function saveCustomCols(projectId: string, cols: TaskCol[]) {
  try {
    const all = JSON.parse(localStorage.getItem(STORAGE_KEY) ?? '{}') as Record<string, TaskCol[]>;
    all[projectId] = cols.filter((col) => col.custom);
    localStorage.setItem(STORAGE_KEY, JSON.stringify(all));
  } catch {
    // Persisting columns is best effort.
  }
}
