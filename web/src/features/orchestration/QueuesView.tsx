import { useCallback, useMemo, useState } from 'react';
import { Link, useSearchParams } from 'react-router-dom';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { api } from '../../lib/api';
import { ConfirmDialog, ContextMenu, DataTable, Dash, Ellipsis, SearchBox, type Column, type MenuItemDef } from './common';
import { QueueFormDialog, SelectQueueDialog } from './QueueDialogs';
import { QueueStats } from './QueueStats';
import { fetchQueue, fetchQueues, type QueueEntry, type QueueRow } from './model';
import { errorMessage, showToast } from './toast';
import { nextSort, projectIdOf, sortRows, timeAgo, SORT_ASC, type SortField } from './utils';
import { fireAndForget } from '../../lib/async';

const REFRESH_INTERVAL = 30000;

type Dialog =
  | { type: 'create' }
  | { type: 'update'; queue: QueueRow }
  | { type: 'delete'; queue: QueueRow }
  | { type: 'clear'; queue: QueueRow }
  | { type: 'move'; entry: QueueEntry };

function searchExpression(source: string): RegExp | null {
  try {
    return new RegExp(source, 'i');
  } catch {
    return null;
  }
}

/** Queues table with the selected queue's tasks. */
export function QueuesView() {
  const [params, setParams] = useSearchParams();
  const queueId = params.get('id');
  const client = useQueryClient();
  const [sort, setSort] = useState<SortField[]>([{ field: 'caption', order: SORT_ASC }]);
  const [search, setSearch] = useState('');
  const [regExp, setRegExp] = useState(false);
  const [menu, setMenu] = useState<{ queue: QueueRow; x: number; y: number } | null>(null);
  const [dialog, setDialog] = useState<Dialog | null>(null);
  const [statsKey, setStatsKey] = useState(0);

  const queues = useQuery({ queryKey: ['orch-queues'], queryFn: fetchQueues, refetchInterval: REFRESH_INTERVAL });
  const selected = useQuery({
    queryKey: ['orch-queue', queueId],
    queryFn: () => fetchQueue(queueId ?? ''),
    enabled: !!queueId,
    refetchInterval: REFRESH_INTERVAL,
  });

  const rows = useMemo(() => {
    const all = queues.data ?? [];
    const expression = search ? searchExpression(regExp ? search : search.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')) : null;
    const list = expression ? all.filter((queue) => [queue.id, queue.name, queue.display_name].some((value) => expression.test(value ?? ''))) : all;
    return sortRows(list, sort);
  }, [queues.data, search, regExp, sort]);

  const refresh = useCallback(async () => {
    await Promise.all([client.invalidateQueries({ queryKey: ['orch-queues'] }), client.invalidateQueries({ queryKey: ['orch-queue'] })]);
  }, [client]);

  const select = (id: string | null) => {
    const next = new URLSearchParams(params);
    if (id) next.set('id', id);
    else next.delete('id');
    setParams(next);
  };

  const run = async (label: string, action: () => Promise<unknown>, after?: () => void) => {
    try {
      await action();
      after?.();
      await refresh();
    } catch (error) {
      showToast('error', `${label}: ${errorMessage(error)}`);
      await refresh();
    }
  };

  const columns: Column<QueueRow>[] = [
    {
      id: 'caption',
      header: 'QUEUE',
      sortable: true,
      width: queueId ? 250 : 600,
      render: (queue) => (
        <div className="id-cell">
          <div className="queue-name" title={queue.caption}>{queue.caption}</div>
          <div className="copy-btn">
            <CopyMenuButton queue={queue} />
          </div>
        </div>
      ),
    },
    { id: 'workers.length', header: 'WORKERS', sortable: true, width: 100, render: (queue) => <Ellipsis>{queue.workers?.length ?? 0}</Ellipsis> },
    { id: 'entries[0].task.name', header: 'NEXT TASK', sortable: true, width: queueId ? 250 : 500, render: (queue) => (queue.entries?.[0]?.task?.name ? <Ellipsis title={queue.entries[0].task.name}>{queue.entries[0].task.name}</Ellipsis> : <Dash />) },
    { id: 'last_update', header: 'LAST UPDATED', sortable: true, width: 180, render: (queue) => (queue.last_update ? <Ellipsis>{timeAgo(queue.last_update)}</Ellipsis> : <Dash />) },
    { id: 'entries_count', header: 'IN QUEUE', sortable: true, width: 150, render: (queue) => (queue.entries_count === 0 || queue.entries_count === undefined ? <Dash /> : <Ellipsis>{queue.entries_count}</Ellipsis>) },
  ];

  const menuItems = (queue: QueueRow): MenuItemDef[] => [
    { label: 'Delete', disabled: (queue.entries_count ?? 0) > 0, onClick: () => setDialog({ type: 'delete', queue }) },
    { label: 'Update', disabled: !!queue.profile_connection, onClick: () => setDialog({ type: 'update', queue }) },
    { label: 'Clear', disabled: !queue.entries_count, onClick: () => setDialog({ type: 'clear', queue }) },
  ];

  const detail = selected.data && selected.data.id === queueId ? selected.data : null;
  const caption = detail?.caption;
  const moveTask = (call: string, body: Record<string, unknown>, failure: string) => run(failure, () => api(call, { queue: queueId, ...body }));

  return (
    <div className="orch-page orch-queues">
      <div className="orch-queues__stats">
        <QueueStats queueId={queueId} caption={queueId ? caption : undefined} refreshKey={statsKey} />
      </div>
      <div className="queues-header">
        <SearchBox value={search} onChange={setSearch} regExp={regExp} onRegExp={setRegExp} placeholder="Search for queues" />
        <button type="button" className="orch-new-queue" onClick={() => setDialog({ type: 'create' })}>
          <span className="al-icon al-ico-add" aria-hidden="true" />
          <span>NEW QUEUE</span>
        </button>
      </div>
      <div className="orch-split">
        <div className="orch-split__main">
          <DataTable
            columns={columns}
            rows={rows}
            rowKey={(queue) => queue.id}
            sort={sort}
            onSort={(id, shift) => setSort((old) => nextSort(old, id, shift))}
            selectedId={queueId}
            contextId={menu?.queue.id}
            fillColumn={!queueId}
            onRowClick={(queue) => select(queue.id)}
            onRowContextMenu={(queue, event) => {
              event.preventDefault();
              setMenu({ queue, x: event.clientX, y: event.clientY });
            }}
            empty={queues.isLoading ? null : <span className="orch-empty-text">No data to show</span>}
          />
        </div>
        {queueId ? (
          <div className="orch-split__side">
            <QueueInfo
              queue={detail}
              onClose={() => select(null)}
              onMoveToTop={(entry) => void moveTask('queues.move_task_to_front', { task: entry.task.id }, 'Move Task failed')}
              onMoveToBottom={(entry) => void moveTask('queues.move_task_to_back', { task: entry.task.id }, 'Move Task failed')}
              onRemove={(entry) => void moveTask('queues.remove_task', { task: entry.task.id, update_task_status: true }, 'Remove Queue failed')}
              onMoveToQueue={(entry) => setDialog({ type: 'move', entry })}
              onReorder={(entry, current, previous) => void moveTask('queues.move_task_backward', { task: entry.task.id, count: current - previous }, 'Move Queue failed')}
            />
          </div>
        ) : null}
      </div>

      {menu ? <ContextMenu position={{ x: menu.x, y: menu.y }} items={menuItems(menu.queue)} onClose={() => setMenu(null)} /> : null}

      {dialog?.type === 'create' ? (
        <QueueFormDialog onClose={() => setDialog(null)} onDone={() => { setDialog(null); void refresh(); }} />
      ) : null}
      {dialog?.type === 'update' ? (
        <QueueFormDialog queue={dialog.queue} onClose={() => setDialog(null)} onDone={() => { setDialog(null); void refresh(); }} />
      ) : null}
      {dialog?.type === 'delete' ? (
        <ConfirmDialog
          title="Delete Queue"
          iconClass="al-ico-trash"
          yes="Delete"
          danger
          onClose={() => setDialog(null)}
          onConfirm={() => {
            const { queue } = dialog;
            setDialog(null);
            void run('Delete Queue failed', () => api('queues.delete', { queue: queue.id }), () => { if (queue.id === queueId) select(null); });
          }}
        >
          <div className="centered">Are you sure you would like to delete the &quot;<b>{dialog.queue.caption}</b>&quot; queue?</div>
        </ConfirmDialog>
      ) : null}
      {dialog?.type === 'clear' ? (
        <ConfirmDialog
          title="Clear all pending tasks"
          iconClass="al-ico-alert"
          iconColor="var(--color-warning)"
          yes="Clear Queue"
          onClose={() => setDialog(null)}
          onConfirm={() => {
            const { queue } = dialog;
            setDialog(null);
            void run('Clear queue failed', () => api('queues.clear_queue', { queue: queue.id }), () => setStatsKey((key) => key + 1));
          }}
        >
          <div>Are you sure you want to dequeue the {dialog.queue.entries_count} task{(dialog.queue.entries_count ?? 0) > 1 ? 's' : ''} currently pending on the <b>{dialog.queue.caption}</b> queue?</div>
        </ConfirmDialog>
      ) : null}
      {dialog?.type === 'move' ? (
        <SelectQueueDialog
          taskName={dialog.entry.task.name}
          excludeQueueId={queueId ?? undefined}
          onClose={() => setDialog(null)}
          onSelect={(target) => {
            const { entry } = dialog;
            setDialog(null);
            void moveTask('queues.move_task_to_queue', { task: entry.task.id, target_queue: target.id }, 'Failed to move task');
          }}
        />
      ) : null}
    </div>
  );
}

function CopyMenuButton({ queue }: { queue: QueueRow }) {
  const [pos, setPos] = useState<{ x: number; y: number } | null>(null);
  return (
    <>
      <button
        type="button"
        className="orch-icon-btn"
        aria-label="Copy"
        aria-haspopup="menu"
        onClick={(event) => {
          event.stopPropagation();
          const rect = event.currentTarget.getBoundingClientRect();
          setPos({ x: rect.left, y: rect.bottom });
        }}
      ><span className="al-icon al-ico-copy-to-clipboard sm" /></button>
      {pos ? (
        <ContextMenu
          position={pos}
          onClose={() => setPos(null)}
          items={[
            { label: 'ID', icon: 'al-ico-copy-to-clipboard', onClick: () => fireAndForget(async () => { await navigator.clipboard?.writeText(queue.id); showToast('success', 'Queue ID copied to clipboard'); }) },
            { label: 'Name', icon: 'al-ico-copy-to-clipboard', onClick: () => fireAndForget(async () => { await navigator.clipboard?.writeText(queue.name); showToast('success', 'Queue name copied to clipboard'); }) },
          ]}
        />
      ) : null}
    </>
  );
}

function QueueInfo({
  queue,
  onClose,
  onMoveToTop,
  onMoveToBottom,
  onMoveToQueue,
  onRemove,
  onReorder,
}: {
  queue: QueueRow | null;
  onClose: () => void;
  onMoveToTop: (entry: QueueEntry) => void;
  onMoveToBottom: (entry: QueueEntry) => void;
  onMoveToQueue: (entry: QueueEntry) => void;
  onRemove: (entry: QueueEntry) => void;
  onReorder: (entry: QueueEntry, current: number, previous: number) => void;
}) {
  const [tab, setTab] = useState<'tasks' | 'workers'>('tasks');
  const [menu, setMenu] = useState<{ entry: QueueEntry; x: number; y: number } | null>(null);
  const [drag, setDrag] = useState<{ from: number; over: number } | null>(null);
  const entries = queue?.entries ?? [];

  return (
    <div className="orch-info queue-info">
      <button type="button" className="orch-info__close" aria-label="Close" onClick={onClose}><span className="al-icon al-ico-dialog-x" /></button>
      <div className="orch-info__tabs" role="tablist">
        <button type="button" role="tab" aria-selected={tab === 'tasks'} className={tab === 'tasks' ? 'active' : ''} onClick={() => setTab('tasks')}>TASKS</button>
        <button type="button" role="tab" aria-selected={tab === 'workers'} className={tab === 'workers' ? 'active' : ''} onClick={() => setTab('workers')}>WORKERS</button>
      </div>
      {tab === 'tasks' ? (
        entries.length === 0 ? <div className="orch-info__empty">No tasks currently enqueued</div> : (
          <div className="orch-simple-table experiments-table">
            {entries.map((entry, index) => (
              <div
                className={`orch-simple-table__row${drag?.over === index && drag.from !== index ? (drag.from < index ? ' drop-after' : ' drop-before') : ''}`}
                key={`${entry.task.id}-${index}`}
                draggable
                onDragStart={(event) => { event.dataTransfer.effectAllowed = 'move'; setDrag({ from: index, over: index }); }}
                onDragOver={(event) => { event.preventDefault(); setDrag((d) => (d ? { ...d, over: index } : d)); }}
                onDragEnd={() => setDrag(null)}
                onDrop={(event) => {
                  event.preventDefault();
                  if (drag && drag.from !== index) onReorder(entries[drag.from], index, drag.from);
                  setDrag(null);
                }}
              >
                <span className="al-icon al-ico-drag" aria-hidden="true" />
                <div>{index + 1}</div>
                <Link className="ellipsis" to={`/projects/${projectIdOf(entry.task)}/tasks/${entry.task.id}`} title={entry.task.name || entry.task.id}>{entry.task.name || entry.task.id}</Link>
                <button type="button" className="menu orch-icon-btn" aria-label="Task actions" onClick={(event) => { event.preventDefault(); setMenu({ entry, x: event.clientX, y: event.clientY }); }}>
                  <span className="al-icon al-ico-dots-v-menu" />
                </button>
              </div>
            ))}
          </div>
        )
      ) : (queue?.workers ?? []).length === 0 ? (
        <div className="orch-info__empty">No workers currently assigned to this queue</div>
      ) : (
        <div className="orch-simple-table queue-workers">
          <div className="orch-simple-table__head"><div>NAME</div><div>IP</div><div>CURRENTLY EXECUTING</div></div>
          {(queue?.workers ?? []).map((worker) => (
            <div className="orch-simple-table__row" key={worker.name}>
              <Link className="link ellipsis" to={`/workers-and-queues/workers?id=${encodeURIComponent(worker.name)}`} title={worker.name}>{worker.name}</Link>
              <div className="ellipsis" title={worker.ip}>{worker.ip}</div>
              {worker.task?.id ? (
                <Link className="link ellipsis" to={`/projects/${projectIdOf(worker.task)}/tasks/${worker.task.id}`} title={worker.task.name}>{worker.task.name}</Link>
              ) : <span className="ellipsis">{worker.task?.name}</span>}
            </div>
          ))}
        </div>
      )}
      {menu ? (
        <ContextMenu
          dark
          position={{ x: menu.x, y: menu.y }}
          onClose={() => setMenu(null)}
          items={[
            { label: 'Move to top', icon: 'al-ico-arrow-to-top', disabled: entries.length <= 0, onClick: () => onMoveToTop(menu.entry) },
            { label: 'Move to bottom', icon: 'al-ico-arrow-to-bottom', disabled: entries.length <= 0, onClick: () => onMoveToBottom(menu.entry) },
            { label: 'Move to queue...', icon: 'al-ico-arrow-from-left', disabled: entries.length <= 0, onClick: () => onMoveToQueue(menu.entry) },
            { label: 'Remove from queue', icon: 'al-ico-trash', disabled: entries.length <= 0, onClick: () => onRemove(menu.entry) },
          ]}
        />
      ) : null}
    </div>
  );
}
