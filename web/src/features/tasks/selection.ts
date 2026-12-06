import { isArchived, isReadOnly, type TaskRow } from './model';

export type Availability = { available: number; disable: boolean; selected: TaskRow[] };

const pick = (tasks: TaskRow[], predicate: (task: TaskRow) => boolean): Availability => {
  const selected = tasks.filter((task) => predicate(task) && !isReadOnly(task));
  return { selected, available: selected.length, disable: selected.length === 0 };
};

const manual = (task: TaskRow) => task.type === 'manual_annotation';
const canEnqueue = (task: TaskRow) => (task.status === 'created' || task.status === 'stopped') && !manual(task);
const canRetry = (task: TaskRow) => task.status === 'failed' && !manual(task);
const canDequeue = (task: TaskRow) => task.status === 'queued';

/** Tasks that can be aborted. */
export const forAbort = (tasks: TaskRow[]) => pick(tasks, (task) => ['queued', 'in_progress'].includes(task.status ?? ''));
/** Tasks that can be published. */
export const forPublish = (tasks: TaskRow[]) => pick(tasks, (task) => ['stopped', 'closed', 'completed', 'failed'].includes(task.status ?? ''));
/** Tasks that can be reset. */
export const forReset = (tasks: TaskRow[]) => pick(tasks, (task) => !['created', 'published', 'publishing'].includes(task.status ?? ''));
/** Pipeline tasks whose children can be aborted. */
export const forAbortAllChildren = (tasks: TaskRow[]) => pick(tasks, (task) => ['controller', 'optimizer'].includes(task.type ?? ''));
/** Tasks that can be deleted (archived ones). */
export const forDelete = (tasks: TaskRow[]) => pick(tasks, isArchived);
/** Tasks that can be moved. */
export const forMoveTo = (tasks: TaskRow[]) => pick(tasks, () => true);
/** Tasks that can be archived or restored. */
export const forArchive = (tasks: TaskRow[]) => pick(tasks, () => true);
/** Tasks whose tags can be edited. */
export const forTags = (tasks: TaskRow[]) => pick(tasks, () => true);
/** Tasks that can be enqueued. */
export const forEnqueue = (tasks: TaskRow[]) => pick(tasks, canEnqueue);
/** Tasks that can be retried. */
export const forRetry = (tasks: TaskRow[]) => pick(tasks, canRetry);
/** Tasks that can be dequeued. */
export const forDequeue = (tasks: TaskRow[]) => pick(tasks, canDequeue);

/** Whether the queue of the selection can be opened. */
export const forQueue = (tasks: TaskRow[]): Availability => {
  if (tasks.length > 1) return { selected: [], available: 0, disable: true };
  return pick(tasks, (task) => task.status === 'queued');
};

/** Whether the worker of the selection can be opened. */
export const forViewWorker = (tasks: TaskRow[]): Availability => {
  if (tasks.length > 1) return { selected: [], available: 0, disable: true };
  return pick(tasks, (task) => task.status === 'in_progress');
};

export type Availabilities = ReturnType<typeof computeAvailabilities>;

/** Availability of every menu action for the selected tasks. */
export function computeAvailabilities(tasks: TaskRow[]) {
  return {
    queue: forQueue(tasks),
    viewWorker: forViewWorker(tasks),
    delete: forDelete(tasks),
    archive: forArchive(tasks),
    enqueue: forEnqueue(tasks),
    retry: forRetry(tasks),
    dequeue: forDequeue(tasks),
    reset: forReset(tasks),
    abort: forAbort(tasks),
    abortAllChildren: forAbortAllChildren(tasks),
    publish: forPublish(tasks),
    tags: forTags(tasks),
    moveTo: forMoveTo(tasks),
  };
}

/** True when every task is archived. */
export const allArchived = (tasks: TaskRow[]) => tasks.length > 0 && tasks.every(isArchived);
/** True when any task is a read-only example. */
export const hasReadOnly = (tasks: TaskRow[]) => tasks.some((task) => isReadOnly(task));
/** True when every task is a read-only example. */
export const allReadOnly = (tasks: TaskRow[]) => tasks.length > 0 && tasks.every((task) => isReadOnly(task));

/** Menu label with the number of tasks it applies to. */
export const menuText = (count: number, name: string, multiple: boolean) =>
  multiple && count > 0 ? `${name} (${count} item${count > 1 ? 's' : ''}) ` : name;

/** Tags that all tasks share. */
export const commonTags = (tasks: TaskRow[]): string[] => {
  const counts = new Map<string, number>();
  tasks.forEach((task) => task.tags?.forEach((tag) => counts.set(tag, (counts.get(tag) ?? 0) + 1)));
  return [...counts.entries()].filter(([, count]) => count === tasks.length).map(([tag]) => tag);
};
