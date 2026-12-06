import { api } from '../../lib/api';
import { EXCLUDED_KEY, PAGE_SIZE, type SortField, type TableFilters, type TaskCol, type TaskRow } from './model';

export type QueueRef = { id: string; name: string; display_name?: string; system_tags?: string[]; caption?: string };
export type ProjectOption = { id: string; name: string; company?: { id?: string } };
export type BatchResult = { succeeded: Array<{ id: string; fields?: Record<string, unknown>; [key: string]: unknown }>; failed: Array<{ id: string; error?: { msg?: string } }> };

const ANY_FIELDS = ['id', 'name', 'comment', 'system_tags', 'models.output.model', 'models.input.model'];
const MINIMUM_ONLY_FIELDS = ['name', 'status', 'system_tags', 'project.name', 'company', 'last_change', 'last_update', 'started', 'last_iteration', 'tags', 'user.name', 'runtime.progress'];

const escapeRegex = (value: string) => value.replace(/[.*+?^${}()|[\]\\]/g, '\\$&');

export type ListParams = {
  projectId?: string;
  archived: boolean;
  search: string;
  order: SortField[];
  filters: TableFilters;
  cols: TaskCol[];
  ids?: string[];
  scrollId?: string | null;
  refreshScroll?: boolean;
  pageSize?: number;
};

const colQueryField = (col: TaskCol): string[] => {
  if (col.custom) return [col.getter ?? col.id];
  switch (col.id) {
    case 'tags': return ['tags', 'system_tags'];
    case 'users': return ['user.name'];
    case 'parent.name': return ['parent.name', 'parent.project.name'];
    default: return [col.id];
  }
};

export function buildListQuery(params: ListParams): Record<string, unknown> {
  const { projectId, archived, search, order, filters, cols, ids, scrollId, refreshScroll, pageSize = PAGE_SIZE } = params;
  const value = (key: string) => filters[key]?.value;
  const systemTags = [
    ...(archived ? ['__$and', 'archived'] : [EXCLUDED_KEY, 'archived']),
    EXCLUDED_KEY, 'pipeline', EXCLUDED_KEY, 'dataset', EXCLUDED_KEY, 'reports',
  ];
  const extra: Record<string, unknown> = {};
  for (const col of cols) {
    if ((col.filterType || col.custom === 'param') && value(col.id)?.length) extra[col.filterKey ?? col.getter ?? col.id] = value(col.id);
  }
  const projectFilter = value('project.name') as string[] | undefined;
  const tagsFilter = value('tags') as (string | null)[] | undefined;
  const andTags = filters.tags?.matchMode === 'AND';
  const onlyFields = [...new Set([...MINIMUM_ONLY_FIELDS, ...cols.filter((c) => c.id !== 'selected' && !c.hidden).flatMap(colQueryField)])];
  const orderBy = order.map((item) => `${item.order === -1 ? '-' : ''}${cols.find((col) => col.id === item.field)?.getter ?? item.field}`);
  return {
    ...extra,
    id: ids ?? [],
    ...(search && { _any_: { pattern: escapeRegex(search), fields: ANY_FIELDS } }),
    project: projectFilter?.length ? projectFilter : projectId && projectId !== '*' ? [projectId] : undefined,
    scroll_id: scrollId ?? null,
    refresh_scroll: refreshScroll ?? false,
    size: pageSize,
    order_by: orderBy,
    status: value('status')?.length ? value('status') : undefined,
    type: value('type')?.length ? value('type') : [],
    user: value('users')?.length ? value('users') : [],
    ...(value('parent.name')?.length && { parent: value('parent.name') }),
    system_tags: systemTags,
    ...(tagsFilter?.length && {
      filters: {
        tags: {
          [andTags ? 'all' : 'any']: {
            include: tagsFilter.filter((tag) => tag === null || !tag.startsWith(EXCLUDED_KEY)),
            exclude: tagsFilter.filter((tag) => tag?.startsWith(EXCLUDED_KEY)).map((tag) => (tag as string).substring(EXCLUDED_KEY.length)),
          },
        },
      },
    }),
    include_subprojects: false,
    search_hidden: false,
    only_fields: onlyFields,
  };
}

export async function fetchTasks(params: ListParams): Promise<{ tasks: TaskRow[]; scrollId: string | null }> {
  const data = await api<{ tasks: TaskRow[]; scroll_id?: string }>('tasks.get_all_ex', buildListQuery(params));
  return { tasks: data.tasks ?? [], scrollId: data.scroll_id ?? null };
}

export async function fetchTaskTypes(projectId?: string): Promise<string[]> {
  const data = await api<{ types: string[] }>('tasks.get_types', { projects: projectId && projectId !== '*' ? [projectId] : [] });
  return data.types ?? [];
}

export async function fetchTaskTags(projectId?: string): Promise<string[]> {
  const data = await api<{ tags: string[] }>('projects.get_task_tags', { projects: projectId && projectId !== '*' ? [projectId] : [] });
  return data.tags ?? [];
}

export async function fetchCompanyTags(): Promise<string[]> {
  const data = await api<{ tags: string[] }>('projects.get_project_tags', { projects: [], include_system: false }).catch(() => ({ tags: [] as string[] }));
  return data.tags ?? [];
}

export async function fetchUsers(): Promise<Array<{ id: string; name: string }>> {
  const data = await api<{ users: Array<{ id: string; name: string }> }>('users.get_all_ex', { order_by: ['name'] }).catch(() => ({ users: [] as Array<{ id: string; name: string }> }));
  return data.users ?? [];
}

export async function fetchParents(projectId: string | undefined, archived: boolean, search: string): Promise<Array<{ id: string; name: string; project?: { name?: string } }>> {
  const data = await api<{ parents: Array<{ id: string; name: string; project?: { name?: string } }> }>('projects.get_task_parents', {
    projects: projectId && projectId !== '*' ? [projectId] : [],
    tasks_state: archived ? 'archived' : 'active',
    ...(search && { task_name: `(?i)${search}` }),
  });
  return data.parents ?? [];
}

export async function fetchProjectOptions(search: string): Promise<ProjectOption[]> {
  const data = await api<{ projects: ProjectOption[] }>('projects.get_all_ex', {
    allow_public: false,
    page_size: 50,
    size: 50,
    order_by: ['name'],
    only_fields: ['name', 'company'],
    search_hidden: false,
    _any_: { pattern: escapeRegex(search), fields: ['name', 'id'] },
  });
  return data.projects ?? [];
}

export async function fetchQueues(): Promise<QueueRef[]> {
  const data = await api<{ queues: QueueRef[] }>('queues.get_all_ex', { only_fields: ['id', 'name', 'display_name', 'system_tags'] });
  return (data.queues ?? []).map((queue) => ({
    ...queue,
    caption: queue.display_name ? `${queue.display_name} (${queue.name})` : queue.name,
  }));
}

export async function fetchTasksForEnqueue(ids: string[]): Promise<TaskRow[]> {
  const data = await api<{ tasks: TaskRow[] }>('tasks.get_all_ex', { id: ids, only_fields: ['status', 'script.repository', 'script.entry_point', 'script.diff'] });
  return data.tasks ?? [];
}

export const enqueueMany = (ids: string[], queue: QueueRef) =>
  api<BatchResult & { queue_watched?: boolean }>('tasks.enqueue_many', {
    ids,
    queue: queue.id,
    ...(!queue.id && { queue_name: queue.name }),
    validate_tasks: true,
    verify_watched_queue: true,
  });

export const dequeueMany = (ids: string[]) => api<BatchResult>('tasks.dequeue_many', { ids });
export const stopMany = (ids: string[], includePipelineSteps = false) => api<BatchResult>('tasks.stop_many', { ids, include_pipeline_steps: includePipelineSteps });
export const publishMany = (ids: string[]) => api<BatchResult>('tasks.publish_many', { ids });
export const archiveMany = (ids: string[]) => api<BatchResult>('tasks.archive_many', { ids, include_pipeline_steps: false });
export const unarchiveMany = (ids: string[]) => api<BatchResult>('tasks.unarchive_many', { ids });
export const updateTags = (ids: string[], tag: string, mode: 'add' | 'remove' = 'add') =>
  api<{ updated: number }>('tasks.update_tags', { ids, ...(mode === 'add' ? { add_tags: [tag] } : { remove_tags: [tag] }) });

export type UrlsResult = { succeeded: Array<{ id: string; urls?: { artifact_urls?: string[]; event_urls?: string[]; model_urls?: string[] } }>; failed: Array<{ id: string; error?: { msg?: string } }> };

export const resetMany = (ids: string[], deleteArtifacts: boolean) =>
  api<UrlsResult>('tasks.reset_many', { ids, delete_external_artifacts: deleteArtifacts, delete_output_models: deleteArtifacts, return_file_urls: true, force: true });

export const deleteMany = (ids: string[], deleteArtifacts: boolean) =>
  api<UrlsResult>('tasks.delete_many', { ids, delete_external_artifacts: deleteArtifacts, delete_output_models: deleteArtifacts, return_file_urls: true, force: true });

export const moveTasks = (ids: string[], project: { id?: string | null; name?: string }) =>
  api<{ project_id?: string }>('tasks.move', { ids, project: project.id ?? undefined, ...(project.name && { project_name: project.name }) });

export type CloneData = { name: string; comment: string; forceParent: boolean; project: { value: string; label: string }; forceOriginalPackages?: boolean };

export async function cloneTask(origin: TaskRow, data: CloneData) {
  let scriptOverrides: Record<string, unknown> | undefined;
  if (data.forceOriginalPackages) {
    const full = await api<{ tasks: TaskRow[] }>('tasks.get_all_ex', { id: [origin.id], only_fields: ['script.requirements.*'] });
    const requirements = (full.tasks?.[0]?.script?.requirements ?? {}) as { pip?: string; org_pip?: string; conda?: string; org_conda?: string };
    scriptOverrides = {
      requirements: {
        ...(requirements.pip && requirements.org_pip && { pip: requirements.org_pip }),
        ...(requirements.conda && requirements.org_conda && { conda: requirements.org_conda }),
      },
    };
  }
  return api<{ id: string; new_project?: { id?: string } }>('tasks.clone', {
    task: origin.id,
    ...(data.project.value && { new_task_project: data.project.value }),
    new_task_comment: data.comment,
    new_task_name: data.name,
    ...(!data.project.value && { new_project_name: data.project.label }),
    ...(data.forceParent && { new_task_parent: origin.id }),
    ...(scriptOverrides && { script_overrides: scriptOverrides }),
  });
}

export async function fetchWorkerOfTask(id: string): Promise<string | undefined> {
  const data = await api<{ tasks: Array<{ last_worker?: string }> }>('tasks.get_by_id_ex', { id: [id], only_fields: ['last_worker'] });
  return data.tasks?.[0]?.last_worker;
}

export async function fetchQueueOfTask(id: string): Promise<string | undefined> {
  const data = await api<{ tasks: Array<{ execution?: { queue?: { id?: string } } }> }>('tasks.get_all_ex', { id: [id], only_fields: ['execution.queue.id'] });
  return data.tasks?.[0]?.execution?.queue?.id;
}

export async function fetchQueueNameForTask(id: string): Promise<string | undefined> {
  const data = await api<{ queue?: { name?: string; display_name?: string } }>('queues.get_by_task_id', { task: id }).catch(() => undefined);
  return data?.queue?.display_name || data?.queue?.name;
}

export async function fetchRunningChildren(parents: string[]): Promise<TaskRow[]> {
  const data = await api<{ tasks: TaskRow[] }>('tasks.get_all_ex', { page_size: 2000, only_fields: ['name', 'status'], status: ['queued', 'in_progress'], parent: parents }).catch(() => ({ tasks: [] as TaskRow[] }));
  return data.tasks ?? [];
}

export type CreateTaskData = {
  name: string;
  taskType: string;
  repo: string;
  type: 'branch' | 'commit' | 'tag';
  branch: string;
  commit: string;
  tag: string;
  directory: string;
  script: string;
  binary: string;
  uncommited?: string;
  taskInit: boolean;
  args: Array<{ key: string; value: string }>;
  poetry: boolean;
  venvType: 'discover' | 'manual';
  venv: string;
  requirements: 'skip' | 'text' | 'manual';
  pip: string;
  vars: Array<{ key: string; value: string }>;
  docker: { image: string; args: string; script: string };
  output: string;
  queue?: QueueRef | null;
};

export async function createTask(projectId: string, data: CreateTaskData) {
  const response = await api<{ id: string }>('tasks.create', {
    project: projectId === '*' ? undefined : projectId,
    name: data.name,
    type: data.taskType ?? 'training',
    script: {
      repository: data.repo,
      ...(data.type === 'branch' ? { branch: data.branch ?? 'master' } : data.type === 'tag' ? { tag: data.tag } : { version_num: data.commit }),
      working_dir: data.directory,
      entry_point: data.script,
      binary: data.binary,
      requirements: data.requirements === 'manual' ? { pip: data.pip } : null,
      diff: data.uncommited,
    },
    hyperparams: {
      Args: data.args.filter((arg) => arg.key?.length > 0).reduce<Record<string, unknown>>((acc, arg) => {
        const name = arg.key.startsWith('--') ? arg.key.slice(2) : arg.key;
        acc[name] = { name, value: arg.value, section: 'Args' };
        return acc;
      }, {}),
    },
    ...(data.output && { output_dest: data.output }),
    container: {
      ...(data.docker.image && { image: data.docker.image, setup_shell_script: data.docker.script }),
      arguments: `${data.docker.args ?? ''}${data.taskInit ? ' -e CLEARML_AGENT_FORCE_TASK_INIT=1' : ''}${data.poetry ? ' -e CLEARML_AGENT_FORCE_POETRY' : ''}${data.venvType === 'manual' ? ` -e CLEARML_AGENT_SKIP_PIP_VENV_INSTALL=${data.venv}` : ''}${data.requirements === 'skip' ? ' -e CLEARML_AGENT_SKIP_PYTHON_ENV_INSTALL=1' : ''}`
        .concat(data.vars?.map((item) => ` -e ${item.key}:${item.value}`).join('') ?? '')
        .trimStart(),
    },
  });
  let queueWatched: boolean | undefined;
  if (data.queue) {
    const enq = await api<{ queue_watched?: boolean }>('tasks.enqueue', { queue: data.queue.id, task: response.id, verify_watched_queue: true });
    queueWatched = enq.queue_watched;
  }
  return { id: response.id, queueWatched };
}

export const EXPORT_FIELDS = [
  'id', 'name', 'user.name', 'parent.name', 'parent.project.name', 'project.name', 'company', 'type', 'status', 'status_changed', 'status_message', 'status_reason',
  'comment', 'user', 'created', 'started', 'completed', 'published', 'last_update', 'last_change', 'active_duration', 'tags', 'system_tags', 'container', 'runtime',
  'execution.queue', 'script.repository', 'script.tag', 'script.version_num', 'script.branch', 'script.entry_point', 'script.working_dir', 'script.binary',
  'script.requirements', 'script.diff', 'hyperparams', 'configuration', 'models.output.name', 'models.output.model.name', 'models.output.model.design',
  'models.output.model.uri', 'models.output.model.framework', 'models.output.model.created', 'models.input.name', 'models.input.model.name',
  'models.input.model.design', 'models.input.model.uri', 'models.input.model.framework', 'models.input.model.created', 'models.input.model.task.id',
  'models.input.model.task.name', 'models.input.model.task.project.id', 'last_iteration', 'last_worker',
];

export async function exportTask(id: string) {
  const data = await api<{ tasks: TaskRow[] }>('tasks.get_all_ex', { id: [id], only_fields: EXPORT_FIELDS });
  const task = data.tasks?.[0];
  if (!task) return;
  const blob = new Blob([JSON.stringify(task, null, 2)], { type: 'application/json' });
  const url = URL.createObjectURL(blob);
  const link = document.createElement('a');
  link.href = url;
  link.download = `${task.name || id}.json`;
  link.click();
  URL.revokeObjectURL(url);
}
