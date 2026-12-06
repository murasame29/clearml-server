import { api } from '../../../lib/api';
import { EXCLUDE, tagsFilters } from './api';
import type { Kind } from './kinds';

export type TaskRow = {
  id: string;
  name: string;
  type?: string;
  status?: string;
  status_message?: string;
  comment?: string;
  tags?: string[];
  system_tags?: string[];
  project?: { id: string; name?: string };
  company?: { id?: string };
  user?: { id?: string; name?: string };
  started?: string;
  completed?: string;
  last_update?: string;
  created?: string;
  active_duration?: number;
  hyperparams?: Record<string, Record<string, { name: string; value: string }>>;
  runtime?: Record<string, string>;
  execution?: { queue?: { id: string } };
};

export type TaskFilters = {
  status: string[];
  tags: string[];
  tagsAnd: boolean;
  users: string[];
};

export const TASK_FIELDS = [
  'id', 'name', 'type', 'status', 'status_message', 'comment', 'tags', 'system_tags', 'project.id', 'project.name', 'company.id',
  'user.id', 'user.name', 'started', 'completed', 'last_update', 'created', 'active_duration', 'last_iteration', 'parent.name',
  'runtime.version', 'runtime._pipeline_hash', 'execution.queue', 'hyperparams.properties.version',
];

/** Fetches one page of runs or versions. */
export async function fetchTasks(params: {
  kind: Kind;
  projectId?: string;
  archived: boolean;
  search: string;
  orderBy: string;
  desc: boolean;
  filters: TaskFilters;
  size: number;
}): Promise<{ tasks: TaskRow[]; hasMore: boolean }> {
  const { kind, projectId, archived, search, orderBy, desc, filters, size } = params;
  const baseTags = archived ? ['__$and', 'archived'] : [EXCLUDE, 'archived'];
  const systemTags = kind === 'datasets' ? [...baseTags, 'dataset'] : baseTags;
  const body: Record<string, unknown> = {
    ...(search ? { _any_: { pattern: search.replace(/[.*+?^${}()|[\]\\/]/g, '\\$&'), fields: ['id', 'name', 'comment', 'system_tags', 'models.output.model', 'models.input.model'] } } : {}),
    ...(projectId && projectId !== '*' ? { project: [projectId] } : {}),
    page: 0,
    page_size: size,
    order_by: [`${desc ? '-' : ''}${orderBy}`],
    status: filters.status.length ? filters.status : undefined,
    type: kind === 'pipelines' ? ['controller'] : ['data_processing'],
    user: filters.users.length ? filters.users : [],
    system_tags: systemTags,
    ...(filters.tags.length ? { filters: { tags: tagsFilters(filters.tagsAnd, filters.tags) } } : {}),
    only_fields: TASK_FIELDS,
  };
  const res = await api<{ tasks: TaskRow[] }>('tasks.get_all_ex', body);
  const tasks = res.tasks ?? [];
  return { tasks, hasMore: tasks.length >= size };
}

export const STATUS_LABELS: Record<string, string> = {
  created: 'Draft',
  queued: 'Pending',
  in_progress: 'Running',
  completed: 'Completed',
  published: 'Published',
  failed: 'Failed',
  stopped: 'Aborted',
  closed: 'Completed',
};

export const DATASET_STATUS_LABELS: Record<string, string> = { in_progress: 'Uploading', completed: 'Final' };

export const STATUS_OPTIONS = Object.entries(STATUS_LABELS).filter(([key]) => key !== 'closed').map(([value, label]) => ({ value, label }));

/** True for example tasks, which have no company. */
export const isReadOnly = (item?: { id?: string; company?: { id?: string } } | null) => (item?.id === '*' ? false : !item?.company?.id);

/** True when a task is archived. */
export const isArchived = (item?: { system_tags?: string[] } | null) => Boolean(item?.system_tags?.includes('archived'));
