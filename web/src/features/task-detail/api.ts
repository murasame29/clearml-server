import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { api } from '../../lib/api';

export type HyperParam = { section: string; name: string; value: string; type?: string; description?: string };
export type ConfigObject = { name: string; value?: string; type?: string; description?: string };

export type Artifact = {
  key: string;
  type?: string;
  mode?: string;
  uri?: string;
  hash?: string;
  content_size?: number;
  timestamp?: number;
  type_data?: { content_type?: string; preview?: string };
  display_data?: [string, string][];
};

export type TaskModelRef = { name?: string; model?: string | { id?: string }; type?: string };
/** Model id of a task model reference. */
export const refModelId = (ref: TaskModelRef): string | undefined => (typeof ref.model === 'string' ? ref.model : ref.model?.id);

export type TaskFull = {
  id: string;
  name: string;
  type?: string;
  status?: string;
  status_message?: string;
  status_reason?: string;
  status_changed?: string;
  comment?: string;
  company?: { id?: string };
  user?: { id?: string; name?: string };
  project?: { id?: string; name?: string };
  parent?: { id?: string; name?: string };
  tags?: string[];
  system_tags?: string[];
  created?: string;
  started?: string;
  completed?: string;
  last_update?: string;
  last_iteration?: number;
  last_worker?: string;
  active_duration?: number;
  runtime?: Record<string, unknown>;
  hyperparams?: Record<string, Record<string, HyperParam>>;
  configuration?: Record<string, ConfigObject>;
  script?: {
    repository?: string;
    branch?: string;
    tag?: string;
    version_num?: string;
    entry_point?: string;
    working_dir?: string;
    binary?: string;
    diff?: string;
    requirements?: { pip?: string | string[]; conda?: string | string[]; org_pip?: string | string[]; org_conda?: string | string[] };
  };
  execution?: {
    artifacts?: Artifact[];
    queue?: { id?: string; name?: string; display_name?: string };
    docker_cmd?: string;
  };
  container?: { image?: string; arguments?: string; setup_shell_script?: string };
  output?: { destination?: string; model?: string };
  models?: { input?: TaskModelRef[]; output?: TaskModelRef[] };
  last_metrics?: Record<string, Record<string, { metric: string; variant: string; value: number; min_value: number; max_value: number }>>;
};

/** True for example tasks, which have no company. */
export const isExample = (task?: TaskFull) => Boolean(task?.company) && !task?.company?.id;
/** True when a task is a draft the user may edit. */
export const isEditable = (task?: TaskFull) => task?.status === 'created' && !isExample(task);

export const TASK_INFO_FIELDS = [
  'id', 'name', 'user.name', 'company', 'type', 'status', 'status_changed', 'status_message', 'status_reason', 'comment', 'created',
  'last_update', 'last_change', 'completed', 'started', 'parent.name', 'parent.project.name', 'project.name', 'output', 'hyperparams',
  'execution.queue', 'execution.artifacts', 'script', 'system_tags', 'published', 'last_iteration',
  'last_worker', 'tags', 'active_duration', 'container', 'runtime', 'models', 'configuration', 'last_metrics',
];

/** Loads a task with all its fields. */
export function useTaskFull(id?: string) {
  return useQuery({
    queryKey: ['task-detail', id],
    enabled: Boolean(id),
    queryFn: async () => {
      const data = await api<{ tasks: TaskFull[] }>('tasks.get_by_id_ex', { id: [id], only_fields: TASK_INFO_FIELDS });
      return data.tasks?.[0] ?? null;
    },
  });
}

/** Returns a function that refreshes a task's queries. */
export function useRefreshTask(id?: string) {
  const client = useQueryClient();
  return () => Promise.all([
    client.invalidateQueries({ queryKey: ['task-detail', id] }),
    client.invalidateQueries({ queryKey: ['task', id] }),
    client.invalidateQueries({ queryKey: ['tasks'] }),
  ]);
}

/** Mutation that edits a task and refreshes it. */
export function useTaskMutation<T>(id: string | undefined, fn: (input: T) => Promise<unknown>) {
  const refresh = useRefreshTask(id);
  return useMutation({ mutationFn: fn, onSuccess: refresh });
}

/** Edits task fields. */
export const tasksEdit = (task: string, changes: Record<string, unknown>) => api('tasks.edit', { task, ...changes });

/** Requirements as text, joining line arrays. */
export const requirementText = (value?: string | string[]) => (Array.isArray(value) ? value.join('\n') : value ?? '');

/** Formats a timestamp like the official details view. */
export function formatTime(value?: string | number) {
  if (value === undefined || value === null || value === '') return '';
  const d = new Date(value);
  if (Number.isNaN(d.getTime())) return '';
  const month = d.toLocaleString('en-US', { month: 'short' });
  return `${month} ${d.getDate()} ${d.getFullYear()} ${String(d.getHours()).padStart(2, '0')}:${String(d.getMinutes()).padStart(2, '0')}`;
}

/** Formats a run time like the official details view. */
export function formatRunTime(seconds?: number) {
  if (!seconds && seconds !== 0) return '';
  const s = Math.round(seconds);
  const d = Math.floor(s / 86400);
  const h = Math.floor((s % 86400) / 3600);
  const m = Math.floor((s % 3600) / 60);
  if (d) return `${d}d ${h}h`;
  if (h) return `${h}:${String(m).padStart(2, '0')}h`;
  if (m) return `${m}:${String(s % 60).padStart(2, '0')}m`;
  return `${s}s`;
}
