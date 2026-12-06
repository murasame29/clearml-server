import { useCallback, useRef, useState, type ReactNode } from 'react';
import { useNavigate } from 'react-router-dom';
import { useQueryClient } from '@tanstack/react-query';
import { Modal } from '../../components/ui';
import { routes } from '../../lib/routes';
import {
  archiveMany, cloneTask, deleteMany, dequeueMany, enqueueMany, exportTask, fetchQueueNameForTask, fetchQueueOfTask, fetchRunningChildren, fetchWorkerOfTask,
  moveTasks, publishMany, resetMany, stopMany, unarchiveMany, updateTags, type BatchResult, type CloneData, type QueueRef,
} from './api';
import {
  AbortChildrenDialog, CloneDialog, ConfirmDialog, DeleteResetDialog, DialogButtons, DIALOG_MD, MoveDialog, SelectQueueDialog, setPreviouslyUsedQueue, StrokedButton, TaskNames,
} from './dialogs';
import { isArchived, type TaskRow } from './model';
import { forAbort, forAbortAllChildren, forArchive, forDelete, forDequeue, forEnqueue, forMoveTo, forPublish, forReset, forRetry } from './selection';
import { notify } from './toast';
import { parseJson } from '../../lib/json';

export type TaskActionType =
  | 'enqueue' | 'dequeue' | 'abort' | 'publish' | 'reset' | 'archive' | 'restore' | 'delete' | 'move' | 'clone' | 'tag' | 'untag';

export type TaskDoneInfo = {
  type: TaskActionType;
  ids: string[];
  changes?: Array<{ id: string; fields?: Record<string, unknown> }>;
  reload?: boolean;
  tag?: string;
};

const NEVER_SHOW_KEY = 'clearml-react-never-show-popups';
const readNever = (): string[] => {
  try { return parseJson<string[]>(localStorage.getItem(NEVER_SHOW_KEY) ?? '[]'); } catch { return []; }
};
const addNever = (id: string) => localStorage.setItem(NEVER_SHOW_KEY, JSON.stringify([...new Set([...readNever(), id])]));

const PAST: Record<string, string> = { abort: 'aborted', archive: 'archived', restore: 'restored', delete: 'deleted', dequeue: 'dequeued', enqueue: 'enqueued', reset: 'reset', publish: 'published' };

function failureReason(item: { id: string; error?: { msg?: string } }) {
  return item.error?.msg ?? 'Unknown error';
}

/** Task actions shared by the menus and the footer, with their dialogs and toasts. */
export function useTaskActions({ projectId, onDone }: { projectId?: string | null; onDone?: (info: TaskDoneInfo) => void }) {
  const navigate = useNavigate();
  const queryClient = useQueryClient();
  const [dialog, setDialog] = useState<ReactNode>(null);
  const doneRef = useRef(onDone);
  doneRef.current = onDone;

  const show = useCallback(<T,>(render: (resolve: (value: T) => void) => ReactNode) => new Promise<T>((resolve) => {
    setDialog(render((value) => { setDialog(null); resolve(value); }));
  }), []);

  const finish = useCallback((info: TaskDoneInfo) => {
    void queryClient.invalidateQueries({ queryKey: ['tasks'] });
    void queryClient.invalidateQueries({ queryKey: ['task'] });
    doneRef.current?.(info);
  }, [queryClient]);

  const moreInfo = useCallback((operation: string, tasks: TaskRow[], res: BatchResult) => {
    void show<void>((close) => (
      <Modal title="More info" iconClass="al-ico-alert" width={DIALOG_MD} onClose={() => close()}>
        <div className="tk-dialog-text">Failed to {operation} the following tasks:</div>
        <ul className="tk-failed-list">
          {res.failed.map((item) => <li key={item.id}><div>{tasks.find((task) => task.id === item.id)?.name ?? item.id}</div><div className="tk-error-reason">{failureReason(item)}</div></li>)}
        </ul>
        <DialogButtons><StrokedButton onClick={() => close()}>CLOSE</StrokedButton></DialogButtons>
      </Modal>
    ));
  }, [show]);

  const notifyBatch = useCallback((res: BatchResult, operation: string, tasks: TaskRow[], undo?: () => void) => {
    const failed = res.failed?.length ?? 0;
    const succeeded = res.succeeded?.length ?? 0;
    const total = failed + succeeded;
    const message = succeeded === 0
      ? `${total === 1 ? '' : total} task${total > 1 ? 's' : ''} failed to ${operation}`
      : `${total === 1 ? '' : succeeded} ${total > succeeded ? `of ${total}` : ''} task${succeeded > 1 ? 's' : ''} ${PAST[operation] ?? operation} successfully`;
    const actions = [
      ...(failed > 0 ? [{ name: 'More info', run: () => moreInfo(operation, tasks, res) }] : []),
      ...(undo && succeeded > 0 ? [{ name: 'Undo', run: undo }] : []),
    ];
    notify(failed > 0 ? 'error' : 'success', message.replace(/\s+/g, ' ').trim(), actions);
  }, [moreInfo]);

  const fail = useCallback((message: string, error: unknown) => {
    notify('error', `${message}${error instanceof Error ? `\n${error.message}` : ''}`);
  }, []);

  const archive = useCallback(async (tasks: TaskRow[], skipUndo = false): Promise<void> => {
    const selected = forArchive(tasks).selected;
    if (selected.length === 0) return;
    const restoring = isArchived(selected[0]);
    try {
      if (restoring) {
        const res = await unarchiveMany(selected.map((task) => task.id));
        notifyBatch(res, 'restore', selected, skipUndo || res.succeeded.length === 0 ? undefined : () => void archive(selected, true));
        finish({ type: 'restore', ids: res.succeeded.map((item) => item.id), reload: true });
        return;
      }
      const shared = selected.some((task) => task.system_tags?.includes('shared')) && !readNever().includes('archive-shared-task');
      const running = selected.some((task) => ['queued', 'in_progress'].includes(task.status ?? ''));
      if (shared || running) {
        const result = await show<{ yes: boolean; never?: boolean }>((resolve) => (
          <ConfirmDialog
            title={shared ? 'ARCHIVE A PUBLICLY SHARED TASK' : 'ARCHIVE A RUNNING TASK'}
            iconClass="al-ico-archive"
            yes="OK"
            extra={shared}
            onResult={(yes, never) => resolve({ yes, never })}
          >
            {shared
              ? <>This task is accessible through a public access link. Archiving will disable public access</>
              : <>Some of the tasks you are about to archive are running or queued.<br />Archiving running tasks will also <b>RESET</b> them.<br />Archive tasks?</>}
          </ConfirmDialog>
        ));
        if (!result.yes) return;
        if (result.never) addNever('archive-shared-task');
      }
      const res = await archiveMany(selected.map((task) => task.id));
      notifyBatch(res, 'archive', selected, skipUndo || res.succeeded.length === 0 ? undefined : () => void archive(selected.map((task) => ({ ...task, system_tags: [...(task.system_tags ?? []), 'archived'] })), true));
      finish({ type: 'archive', ids: res.succeeded.map((item) => item.id), reload: true });
    } catch (error) {
      fail(`Failed To ${restoring ? 'Restore' : 'Archive'} Tasks`, error);
    }
  }, [fail, finish, notifyBatch, show]);

  const enqueue = useCallback(async (tasks: TaskRow[], retry = false) => {
    const selected = (retry ? forRetry(tasks) : forEnqueue(tasks)).selected;
    if (selected.length === 0) return;
    const queue = await show<QueueRef | null>((resolve) => <SelectQueueDialog tasks={selected} retry={retry} onResult={resolve} />);
    if (!queue) return;
    setPreviouslyUsedQueue(queue);
    try {
      const res = await enqueueMany(selected.map((task) => task.id), queue);
      notifyBatch(res, 'enqueue', selected);
      finish({ type: 'enqueue', ids: res.succeeded.map((item) => item.id), changes: res.succeeded.map((item) => ({ id: item.id, fields: item.fields })) });
      if (res.queue_watched === false) {
        const never = readNever().includes('orphanedQueue');
        if (!never) {
          await show<{ yes: boolean; never?: boolean }>((resolve) => (
            <ConfirmDialog title="NO WORKERS IN QUEUE" iconClass="al-ico-alert" yes="OK" no="Close" extra onResult={(yes, neverAgain) => { if (neverAgain) addNever('orphanedQueue'); resolve({ yes }); }}>
              There are no workers listening to the queue <b>{queue.display_name || queue.name}</b>. The task will remain pending until a worker is assigned to it.
            </ConfirmDialog>
          ));
        }
      }
    } catch (error) {
      fail('Enqueue failed', error);
    }
  }, [fail, finish, notifyBatch, show]);

  const dequeue = useCallback(async (tasks: TaskRow[]) => {
    const selected = forDequeue(tasks).selected;
    if (selected.length === 0) return;
    const queueName = await fetchQueueNameForTask(selected[0].id);
    const yes = await show<boolean>((resolve) => (
      <ConfirmDialog title="Dequeue Task" iconClass="al-ico-alert" yes="Dequeue" onResult={(value) => resolve(value)}>
        <div><TaskNames tasks={selected} /> will be removed from the {queueName ? <b>{queueName}</b> : null} execution queue.</div>
      </ConfirmDialog>
    ));
    if (!yes) return;
    try {
      const res = await dequeueMany(selected.map((task) => task.id));
      notifyBatch(res, 'dequeue', selected);
      finish({ type: 'dequeue', ids: res.succeeded.map((item) => item.id), changes: res.succeeded.map((item) => ({ id: item.id, fields: item.fields })) });
    } catch (error) {
      fail('Dequeue failed', error);
    }
  }, [fail, finish, notifyBatch, show]);

  const abort = useCallback(async (tasks: TaskRow[], includePipelineSteps = false, skipConfirm = false) => {
    const selected = forAbort(tasks).selected;
    if (selected.length === 0) return;
    if (!skipConfirm) {
      const yes = await show<boolean>((resolve) => (
        <ConfirmDialog title="ABORT" iconClass="al-ico-abort" yes="Abort" onResult={(value) => resolve(value)}>
          <div><TaskNames tasks={selected} /> will be stopped and additional model updates will not be allowed.</div>
        </ConfirmDialog>
      ));
      if (!yes) return;
    }
    try {
      const res = await stopMany(selected.map((task) => task.id), includePipelineSteps);
      notifyBatch(res, 'abort', selected);
      finish({ type: 'abort', ids: res.succeeded.map((item) => item.id), changes: res.succeeded.map((item) => ({ id: item.id, fields: item.fields })) });
    } catch (error) {
      fail('Abort failed', error);
    }
  }, [fail, finish, notifyBatch, show]);

  const abortAllChildren = useCallback(async (tasks: TaskRow[]) => {
    const selected = forAbortAllChildren(tasks).selected;
    if (selected.length === 0) return;
    const children = await fetchRunningChildren(selected.map((task) => task.id));
    const yes = await show<boolean>((resolve) => <AbortChildrenDialog shouldBeAborted={children} onResult={resolve} />);
    if (yes) await abort(selected, false, true);
  }, [abort, show]);

  const publish = useCallback(async (tasks: TaskRow[]) => {
    const selected = forPublish(tasks).selected;
    if (selected.length === 0) return;
    const yes = await show<boolean>((resolve) => (
      <ConfirmDialog title="PUBLISH TASKS" iconClass="al-ico-publish" yes="Publish" onResult={(value) => resolve(value)}>
        <div className="tk-dialog-text"><TaskNames tasks={selected} /> status will be set to Published.</div>
        <div>Published tasks are read-only and cannot be reset. The task&apos;s output, including models will also be published so that other tasks can use it.</div>
      </ConfirmDialog>
    ));
    if (!yes) return;
    try {
      const res = await publishMany(selected.map((task) => task.id));
      notifyBatch(res, 'publish', selected);
      finish({ type: 'publish', ids: res.succeeded.map((item) => item.id), changes: res.succeeded.map((item) => ({ id: item.id, fields: item.fields })) });
    } catch (error) {
      fail('Publish failed', error);
    }
  }, [fail, finish, notifyBatch, show]);

  const reset = useCallback(async (tasks: TaskRow[]) => {
    const selected = forReset(tasks).selected;
    if (selected.length === 0) return;
    const ok = await show<boolean>((resolve) => (
      <DeleteResetDialog
        tasks={selected}
        resetMode
        onResult={resolve}
        run={async (deleteArtifacts) => {
          const res = await resetMany(selected.map((task) => task.id), deleteArtifacts);
          finish({ type: 'reset', ids: res.succeeded.map((item) => item.id), changes: res.succeeded.map((item) => ({ id: item.id, fields: item.fields })), reload: true });
          return (res.failed ?? []).map((item) => ({ id: item.id, message: failureReason(item) }));
        }}
      />
    ));
    void ok;
  }, [finish, show]);

  const remove = useCallback(async (tasks: TaskRow[]) => {
    const selected = forDelete(tasks).selected;
    if (selected.length === 0) return;
    await show<boolean>((resolve) => (
      <DeleteResetDialog
        tasks={selected}
        resetMode={false}
        onResult={resolve}
        run={async (deleteArtifacts) => {
          const res = await deleteMany(selected.map((task) => task.id), deleteArtifacts);
          finish({ type: 'delete', ids: res.succeeded.map((item) => item.id), reload: true });
          return (res.failed ?? []).map((item) => ({ id: item.id, message: failureReason(item) }));
        }}
      />
    ));
  }, [finish, show]);

  const move = useCallback(async (tasks: TaskRow[]) => {
    const selected = forMoveTo(tasks).selected;
    if (selected.length === 0) return;
    const project = await show<{ id?: string | null; name?: string } | null>((resolve) => <MoveDialog tasks={selected} onResult={resolve} />);
    if (!project) return;
    try {
      const res = await moveTasks(selected.map((task) => task.id), project);
      const target = project.id || res.project_id || '*';
      notify('success', `Task moved successfully to ${project.name ?? 'Projects root'}`);
      finish({ type: 'move', ids: selected.map((task) => task.id), reload: true });
      navigate(`${routes.tasks(target)}`);
    } catch (error) {
      fail('Failed to move tasks', error);
    }
  }, [fail, finish, navigate, show]);

  const clone = useCallback(async (task: TaskRow) => {
    const data = await show<CloneData | null>((resolve) => <CloneDialog task={task} onResult={resolve} />);
    if (!data) return;
    try {
      const res = await cloneTask(task, data);
      finish({ type: 'clone', ids: [res.id], reload: true });
      navigate(routes.task(res.id, data.project.value || res.new_project?.id || '*'));
    } catch (error) {
      fail('Clone Task failed', error);
    }
  }, [fail, finish, navigate, show]);

  const addTag = useCallback(async (tasks: TaskRow[], tag: string) => {
    const targets = tasks.filter((task) => task.company);
    try {
      const res = await updateTags(targets.map((task) => task.id), tag);
      if (res.updated === targets.length) {
        finish({
          type: 'tag',
          ids: targets.map((task) => task.id),
          tag,
          changes: targets.map((task) => ({ id: task.id, fields: { tags: [...new Set([...(task.tags ?? []), tag])].sort() } })),
        });
      } else {
        notify('error', 'Not all tags were applied');
      }
    } catch {
      notify('error', 'Failed to apply tags');
    }
  }, [finish]);

  const removeTag = useCallback(async (tasks: TaskRow[], tag: string) => {
    try {
      await updateTags(tasks.map((task) => task.id), tag, 'remove');
      finish({ type: 'untag', ids: tasks.map((task) => task.id), tag, changes: tasks.map((task) => ({ id: task.id, fields: { tags: (task.tags ?? []).filter((item) => item !== tag) } })) });
      notify('success', `“${tag}” tag has been removed from “${tasks[0]?.name}” task`, [{ name: 'Undo', run: () => void addTag(tasks, tag) }]);
    } catch (error) {
      fail('Failed to remove tag', error);
    }
  }, [addTag, fail, finish]);

  const manageQueue = useCallback(async (task: TaskRow) => {
    const queue = await fetchQueueOfTask(task.id);
    navigate(`${routes.queues()}?id=${queue ?? ''}`);
  }, [navigate]);

  const viewWorker = useCallback(async (task: TaskRow) => {
    const worker = await fetchWorkerOfTask(task.id);
    navigate(`${routes.workers()}?id=${encodeURIComponent(worker ?? '')}`);
  }, [navigate]);

  const compare = useCallback((tasks: TaskRow[]) => { navigate(routes.compareTasks(projectId, tasks.map((task) => task.id))); }, [navigate, projectId]);
  const details = useCallback((task: TaskRow) => { navigate(routes.task(task.id, projectId ?? task.project?.id)); }, [navigate, projectId]);
  const fullScreen = useCallback((task: TaskRow) => { navigate(routes.task(task.id, projectId ?? task.project?.id, 'output')); }, [navigate, projectId]);

  return {
    dialog,
    actions: { archive, enqueue, dequeue, abort, abortAllChildren, publish, reset, remove, move, clone, addTag, removeTag, manageQueue, viewWorker, compare, details, fullScreen, exportTask },
  };
}

export type TaskActions = ReturnType<typeof useTaskActions>['actions'];
