import { api } from '../../lib/api';

export type TaskRef = { id: string; name?: string; project?: { id?: string } | string; running_time?: number; last_iteration?: number };

export type WorkerQueue = { id: string; name: string; display_name?: string; next_task?: { id?: string; name?: string }; num_tasks?: number };

export type WorkerRow = {
  id: string;
  name: string;
  ip?: string;
  task?: TaskRef;
  queues?: WorkerQueue[];
  last_report_time?: string;
  last_activity_time?: string;
};

export type QueueWorker = { name: string; ip?: string; task?: TaskRef };
export type QueueEntry = { task: TaskRef; added?: string };

export type QueueRow = {
  id: string;
  name: string;
  display_name?: string;
  caption: string;
  last_update?: string;
  tags?: string[];
  entries?: QueueEntry[];
  entries_count?: number;
  workers?: QueueWorker[];
  profile_connection?: unknown;
};

const queueFields = ['display_name', 'last_update', 'name', 'tags', 'workers', 'entries'];

const withCaption = (queues: QueueRow[]): QueueRow[] => queues.map((queue) => ({ ...queue, caption: queue.display_name || queue.name }));

/** Lists workers. */
export async function fetchWorkers(): Promise<WorkerRow[]> {
  const res = await api<{ workers: WorkerRow[] }>('workers.get_all', {});
  return (res.workers ?? []).map((worker) => ({ ...worker, name: worker.id }));
}

/** Lists queues with their stats. */
export async function fetchQueues(): Promise<QueueRow[]> {
  const res = await api<{ queues: QueueRow[] }>('queues.get_all_ex', { only_fields: queueFields, count_task_entries: true, max_task_entries: 1 });
  return withCaption(res.queues ?? []);
}

/** Loads one queue with its entries. */
export async function fetchQueue(id: string): Promise<QueueRow | null> {
  const res = await api<{ queues?: QueueRow[] }>('queues.get_all_ex', { id: [id] });
  const queue = withCaption(res.queues ?? [])[0];
  if (!queue) return null;
  const missing = (queue.entries ?? []).filter((entry) => entry.task?.id && !entry.task.name).map((entry) => entry.task.id);
  if (missing.length) {
    const tasks = await api<{ tasks?: { id: string; name: string; project?: { id?: string } }[] }>('tasks.get_all_ex', { id: missing, only_fields: ['name', 'project'] });
    const byId = new Map((tasks.tasks ?? []).map((task) => [task.id, task]));
    queue.entries = (queue.entries ?? []).map((entry) => ({ ...entry, task: { ...entry.task, ...byId.get(entry.task.id) } }));
  }
  return queue;
}

/** Lists queue ids and names. */
export async function fetchQueueNames(): Promise<QueueRow[]> {
  const res = await api<{ queues: QueueRow[] }>('queues.get_all_ex', { only_fields: ['name', 'display_name', 'id'] });
  return withCaption(res.queues ?? []);
}
