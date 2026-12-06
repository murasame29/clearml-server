import { useMemo, useState } from 'react';
import { Link, useSearchParams } from 'react-router-dom';
import { useQuery } from '@tanstack/react-query';
import { CopyButton, DataTable, Dash, Ellipsis, type Column } from './common';
import { fetchWorkers, type WorkerRow } from './model';
import { WorkersStats } from './WorkersStats';
import { formatRunTime, nextSort, projectIdOf, sortRows, timeAgo, SORT_ASC, type SortField } from './utils';
import { routes } from '../../lib/routes';

const REFRESH_INTERVAL = 30000;

/** Workers table with the selected worker's details. */
export function WorkersView() {
  const [params, setParams] = useSearchParams();
  const activeId = params.get('id');
  const [sort, setSort] = useState<SortField[]>([{ field: 'id', order: SORT_ASC }]);
  const workers = useQuery({ queryKey: ['orch-workers'], queryFn: fetchWorkers, refetchInterval: REFRESH_INTERVAL });
  const rows = useMemo(() => sortRows(workers.data ?? [], sort), [workers.data, sort]);
  const active = rows.find((worker) => worker.id === activeId) ?? null;

  const select = (worker: WorkerRow | null) => {
    const next = new URLSearchParams(params);
    if (worker) next.set('id', worker.id);
    else next.delete('id');
    setParams(next, { replace: true });
  };

  const columns: Column<WorkerRow>[] = [
    { id: 'id', header: 'AVAILABLE WORKERS', sortable: true, width: 200, render: (w) => <Ellipsis title={w.name}>{w.name}</Ellipsis> },
    { id: 'task.name', header: 'CURRENTLY RUNNING TASK', sortable: true, width: 200, render: (w) => (w.task?.name ? <Ellipsis title={w.task.name}>{w.task.name}</Ellipsis> : <Dash />) },
    { id: 'task.running_time', header: 'TASK RUNNING TIME', sortable: true, width: 160, render: (w) => (w.task?.running_time ? <Ellipsis>{formatRunTime(w.task.running_time)}</Ellipsis> : <Dash />) },
    { id: 'task.last_iteration', header: 'ITERATION', sortable: true, width: 100, render: (w) => (w.task?.last_iteration !== undefined && w.task?.last_iteration !== null ? <Ellipsis>{w.task.last_iteration}</Ellipsis> : <Dash />) },
  ];

  return (
    <div className="orch-page orch-workers">
      <div className="orch-workers__graph"><WorkersStats workerId={active?.id ?? null} /></div>
      <div className="orch-split">
        <div className="orch-split__main">
          <DataTable
            columns={columns}
            rows={rows}
            rowKey={(w) => w.id}
            sort={sort}
            onSort={(id, shift) => setSort((old) => nextSort(old, id, shift))}
            selectedId={active?.id}
            onRowClick={select}
            empty={workers.isLoading ? null : <h3>No data to show</h3>}
          />
        </div>
        {active ? <div className="orch-split__side"><WorkerInfo worker={active} onClose={() => select(null)} /></div> : null}
      </div>
    </div>
  );
}

function LabeledRow({ label, children, title }: { label: string; children: React.ReactNode; title?: string }) {
  return (
    <div className="orch-labeled-row">
      <div className="orch-labeled-row__label">{label}</div>
      <div className="orch-labeled-row__value" title={title}>{children}</div>
    </div>
  );
}

function WorkerInfo({ worker, onClose }: { worker: WorkerRow; onClose: () => void }) {
  const [tab, setTab] = useState<'info' | 'queues'>('info');
  const task = worker.task;
  return (
    <div className="orch-info">
      <button type="button" className="orch-info__close" aria-label="Close" onClick={onClose}><span className="al-icon al-ico-dialog-x" /></button>
      <div className="orch-info__tabs" role="tablist">
        <button type="button" role="tab" aria-selected={tab === 'info'} className={tab === 'info' ? 'active' : ''} onClick={() => setTab('info')}>INFO</button>
        <button type="button" role="tab" aria-selected={tab === 'queues'} className={tab === 'queues' ? 'active' : ''} onClick={() => setTab('queues')}>QUEUES</button>
      </div>
      {tab === 'info' ? (
        <div className="worker-info-container">
          <div className="info-column">
            <LabeledRow label="Worker Name" title={worker.name}>{worker.name ?? '—'}</LabeledRow>
            <LabeledRow label="Update Time">{timeAgo(worker.last_report_time)}</LabeledRow>
            <LabeledRow label="Current Task" title={task?.name}>
              {task?.name ? <a href={`/projects/${projectIdOf(task)}/tasks/${task.id}`} target="_blank" rel="noreferrer">{task.name}</a> : '—'}
            </LabeledRow>
          </div>
          <div className="info-column">
            <LabeledRow label="Tasks Run Time">{task?.running_time ? formatRunTime(task.running_time) : '—'}</LabeledRow>
            <LabeledRow label="Tasks Iteration">{task?.last_iteration ? task.last_iteration : '—'}</LabeledRow>
          </div>
        </div>
      ) : (worker.queues ?? []).length === 0 ? (
        <div className="orch-info__empty">No queues currently assigned to this worker</div>
      ) : (
        <div className="orch-simple-table worker-queues">
          <div className="orch-simple-table__head"><div>QUEUE</div><div>NEXT TASK</div><div>IN QUEUE</div></div>
          {(worker.queues ?? []).map((queue) => (
            <div className="orch-simple-table__row" key={queue.id}>
              <div className="id-cell">
                <Link className="link ellipsis" to={`${routes.queues()}?id=${queue.id}`} title={queue.display_name || queue.name}>{queue.display_name || queue.name}</Link>
                <span className="copy-btn"><CopyButton text={queue.id} label="Copy Queue ID" /></span>
              </div>
              <div className="ellipsis" title={queue.next_task?.name}>{queue.next_task?.name}</div>
              <div>{queue.num_tasks}</div>
            </div>
          ))}
        </div>
      )}
    </div>
  );
}
