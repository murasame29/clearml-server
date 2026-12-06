import type { Task } from '../../lib/types';

export type TaskRow = Task & {
  parent?: { id?: string; name?: string; project?: { id?: string; name?: string } };
  runtime?: { progress?: number } & Record<string, unknown>;
  execution?: { queue?: { id?: string; name?: string; display_name?: string } } & Record<string, unknown>;
  script?: { diff?: string; repository?: string; entry_point?: string; requirements?: { pip?: string | string[]; org_pip?: string | string[]; conda?: string | string[]; org_conda?: string | string[] } } & Record<string, unknown>;
  last_worker?: string;
};

export type SortField = { field: string; order: 1 | -1 };
export type FilterValue = (string | number | null)[];
export type TableFilters = Record<string, { value: FilterValue; matchMode?: 'AND' | 'OR' }>;
export type FilterType = 'duration' | 'duration-numeric' | 'duration-date';

export type TaskCol = {
  id: string;
  header: string;
  width: number;
  sortable?: boolean;
  filterable?: boolean;
  filterType?: FilterType;
  searchableFilter?: boolean;
  asyncFilter?: boolean;
  showInCardFilters?: boolean;
  andFilter?: boolean;
  excludeFilter?: boolean;
  filterKey?: string;
  hidden?: boolean;
  fixed?: boolean;
  /** Custom column kind: a scalar value (last/min/max) or a hyper-parameter. */
  custom?: 'metric' | 'param';
  /** Field path sent in only_fields/order_by when it differs from the id. */
  getter?: string;
  metricHash?: string;
  variantHash?: string;
  valueType?: MetricValueType;
  section?: string;
  paramName?: string;
};

export type MetricValueType = 'value' | 'min_value' | 'max_value';

export const PAGE_SIZE = 30;
export const EXCLUDED_KEY = '__$not';

export const DEFAULT_COLS: TaskCol[] = [
  { id: 'selected', header: '', width: 70, fixed: true },
  { id: 'id', header: 'ID', width: 100, hidden: true },
  { id: 'type', header: 'TYPE', width: 115, sortable: true, filterable: true, showInCardFilters: true },
  { id: 'name', header: 'NAME', width: 400, sortable: true },
  { id: 'tags', header: 'TAGS', width: 300, filterable: true, searchableFilter: true, andFilter: true, excludeFilter: true, showInCardFilters: true },
  { id: 'status', header: 'STATUS', width: 130, filterable: true, showInCardFilters: true },
  { id: 'project.name', header: 'PROJECT', width: 150, filterable: true, searchableFilter: true, showInCardFilters: true },
  { id: 'users', header: 'USER', width: 115, filterable: true, searchableFilter: true, filterKey: 'user', showInCardFilters: true },
  { id: 'started', header: 'STARTED', width: 150, sortable: true, filterable: true, filterType: 'duration-date' },
  { id: 'last_update', header: 'UPDATED', width: 150, sortable: true, filterable: true, filterType: 'duration-date' },
  { id: 'last_iteration', header: 'ITERATION', width: 115, sortable: true, filterable: true, filterType: 'duration-numeric' },
  { id: 'comment', header: 'DESCRIPTION', width: 300, sortable: true, hidden: true },
  { id: 'active_duration', header: 'RUN TIME', width: 150, sortable: true, filterable: true, filterType: 'duration', hidden: true },
  { id: 'parent.name', header: 'PARENT TASK', width: 200, filterable: true, searchableFilter: true, filterKey: 'parent', hidden: true, showInCardFilters: true },
];

export const TYPE_LABELS: Record<string, string> = {
  training: 'Training',
  testing: 'Testing',
  inference: 'Inference',
  data_processing: 'Data Processing',
  application: 'Application',
  monitor: 'Monitor',
  controller: 'Controller',
  optimizer: 'Optimizer',
  service: 'Service',
  qc: 'Qc',
  custom: 'Custom',
};

export const TASK_TYPES = ['training', 'testing', 'inference', 'data_processing', 'application', 'monitor', 'controller', 'optimizer', 'service', 'qc', 'custom'];

export const STATUS_LABELS: Record<string, string> = {
  created: 'Draft',
  queued: 'Pending',
  in_progress: 'Running',
  completed: 'Completed',
  published: 'Published',
  failed: 'Failed',
  stopped: 'Aborted',
  closed: 'Closed',
  publishing: 'Publishing',
  unknown: 'Unknown',
};

export const STATUS_ICONS: Record<string, string> = {
  created: 'al-ico-status-draft',
  queued: 'al-ico-status-pending',
  in_progress: 'al-ico-status-running',
  completed: 'al-ico-status-completed',
  closed: 'al-ico-status-completed',
  published: 'al-ico-status-published',
  failed: 'al-ico-status-failed',
  stopped: 'al-ico-status-aborted',
};

export const STATUS_FILTER_OPTIONS = ['created', 'queued', 'in_progress', 'stopped', 'published', 'publishing', 'closed', 'failed', 'completed', 'unknown'];

export const ICONS = {
  details: 'al-ico-experiment-view',
  chart: 'al-ico-info-max',
  queued: 'al-ico-manage-queue',
  worker: 'al-ico-workers',
  remove: 'al-ico-trash',
  restore: 'al-ico-restore',
  archive: 'al-ico-archive',
  enqueue: 'al-ico-enqueue',
  retry: 'al-ico-retry',
  dequeue: 'al-ico-dequeue',
  reset: 'al-ico-reset',
  abort: 'al-ico-abort',
  abortAll: 'al-ico-abort-all',
  publish: 'al-ico-publish',
  tag: 'al-ico-tag',
  clone: 'al-ico-clone',
  moveTo: 'al-ico-move-to',
  compare: 'al-ico-compare',
};

/** True for example entities, which have no company. */
export const isReadOnly = (item?: { id?: string; company?: unknown; readOnly?: boolean } | null): boolean => {
  if (item?.id === '*') return false;
  const company = item?.company;
  const companyId = typeof company === 'string' ? company : typeof company === 'object' && company !== null && 'id' in company && typeof company.id === 'string' ? company.id : undefined;
  return !companyId || Boolean(item?.readOnly);
};

/** True when a task is archived. */
export const isArchived = (task?: Task | null) => Boolean(task?.system_tags?.includes('archived'));
/** True for development tasks. */
export const isDevelopment = (task?: Task | null) => Boolean(task?.system_tags?.includes('development'));
