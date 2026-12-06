import { useMemo, useState } from 'react';
import { Link, useNavigate, useParams } from 'react-router-dom';
import { useQuery } from '@tanstack/react-query';
import { api } from '../../../lib/api';
import { routes } from '../../../lib/routes';
import { StatusLabel } from './TasksTable';
import { kindRoutes, type Kind } from './kinds';
import { timeAgo } from './ui';
import type { TaskInfo } from './Panels';

type Tab = 'details' | 'hyperparams' | 'metrics';

const idsFrom = (segment?: string) => (segment?.match(/ids=([^;/]*)/)?.[1] ?? '').split(',').filter(Boolean);

const TABS: Tab[] = ['details', 'hyperparams', 'metrics'];

/** Comparison of pipeline runs or dataset versions. */
export function ComparePage({ kind }: { kind: Kind }) {
  const { projectId, segment } = useParams<{ projectId: string; segment: string }>();
  const navigate = useNavigate();
  const ids = useMemo(() => idsFrom(segment), [segment]);
  const [tab, setTab] = useState<Tab>('details');
  const [differencesOnly, setDifferencesOnly] = useState(false);
  const tasks = useQuery({
    queryKey: ['dp-compare', ids],
    enabled: ids.length > 0,
    queryFn: async () => {
      const res = await api<{ tasks: TaskInfo[] }>('tasks.get_by_id_ex', { id: ids });
      return ids.flatMap((id) => (res.tasks ?? []).filter((task) => task.id === id).slice(0, 1));
    },
  });
  const list = useMemo(() => tasks.data ?? [], [tasks.data]);

  const rows = useMemo(() => {
    type Row = { section: string; key: string; values: (string | undefined)[] };
    const paramRows = (): Row[] => {
      const keys = new Set(list.flatMap((task) => Object.entries(task.hyperparams ?? {}).flatMap(([section, params]) => Object.keys(params).map((name) => `${section}\u0000${name}`))));
      return [...keys].sort().map((composite) => {
        const [section, key] = composite.split('\u0000');
        return { section, key, values: list.map((task) => task.hyperparams?.[section]?.[key]?.value) };
      });
    };
    const metricRows = (): Row[] => {
      const keys = new Set(list.flatMap((task) => Object.values(task.last_metrics ?? {}).flatMap((variants) => Object.values(variants).map((v) => `${v.metric}\u0000${v.variant}`))));
      return [...keys].sort().map((composite) => {
        const [metric, variant] = composite.split('\u0000');
        return {
          section: metric,
          key: variant,
          values: list.map((task) => {
            const found = Object.values(task.last_metrics ?? {}).flatMap((variants) => Object.values(variants)).find((v) => v.metric === metric && v.variant === variant);
            return found ? String(found.value) : undefined;
          }),
        };
      });
    };
    const out = tab === 'hyperparams' ? paramRows() : tab === 'metrics' ? metricRows() : [];
    return differencesOnly ? out.filter((row) => new Set(row.values).size > 1) : out;
  }, [list, tab, differencesOnly]);

  return (
    <div className="dp-compare" data-id="compare">
      <div className="dp-toolbar">
        <div className="dp-toolbar__left">
          <button type="button" className="dp-archive-toggle" onClick={() => { navigate(kindRoutes.tasks(kind, projectId)); }}><span className="al-icon al-ico-arrow-left" />BACK</button>
          <div className="dp-tabs" role="tablist">
            {TABS.map((value) => (
              <button key={value} type="button" role="tab" aria-selected={tab === value} className={tab === value ? 'active' : ''} onClick={() => setTab(value)}>
                {value === 'details' ? 'DETAILS' : value === 'hyperparams' ? 'HYPER PARAMETERS' : 'SCALARS'}
              </button>
            ))}
          </div>
        </div>
        <div className="dp-toolbar__right">
          {tab !== 'details' ? (
            <label className="dp-compare__diff"><input type="checkbox" checked={differencesOnly} onChange={(event) => setDifferencesOnly(event.target.checked)} /> Show differences only</label>
          ) : null}
        </div>
      </div>
      <div className="dp-compare__body">
        {tasks.isLoading ? <div className="dp-no-output"><span className="spinner" /></div> : null}
        {ids.length === 0 ? <div className="dp-table-empty">Select {kind === 'datasets' ? 'versions' : 'runs'} to compare</div> : null}
        {list.length > 0 ? (
          <table className="dp-compare__table">
            <thead>
              <tr>
                <th />
                {list.map((task) => (
                  <th key={task.id}><Link to={kindRoutes.tasks(kind, projectId, task.id)} title={task.name}>{task.name}</Link></th>
                ))}
              </tr>
            </thead>
            <tbody>
              {tab === 'details' ? (
                <>
                  <tr><td>ID</td>{list.map((task) => <td key={task.id}><code>{task.id}</code></td>)}</tr>
                  <tr><td>Status</td>{list.map((task) => <td key={task.id}><StatusLabel status={task.status} kind={kind} /></td>)}</tr>
                  <tr><td>User</td>{list.map((task) => <td key={task.id}>{task.user?.name}</td>)}</tr>
                  <tr><td>Started</td>{list.map((task) => <td key={task.id}>{timeAgo(task.started)}</td>)}</tr>
                  <tr><td>Updated</td>{list.map((task) => <td key={task.id}>{timeAgo(task.last_update)}</td>)}</tr>
                  <tr><td>Project</td>{list.map((task) => <td key={task.id}>{task.project?.name}</td>)}</tr>
                  <tr><td>Task</td>{list.map((task) => <td key={task.id}><Link to={routes.task(task.id, task.project?.id)} target="_blank">Open task</Link></td>)}</tr>
                </>
              ) : rows.length === 0 ? (
                <tr><td colSpan={list.length + 1}><div className="dp-table-empty">No data to show</div></td></tr>
              ) : rows.map((row) => (
                <tr key={`${row.section}/${row.key}`} className={new Set(row.values).size > 1 ? 'diff' : ''}>
                  <td><span className="dp-compare__section">{row.section}</span> / {row.key}</td>
                  {row.values.map((value, index) => <td key={list[index].id}>{value ?? '—'}</td>)}
                </tr>
              ))}
            </tbody>
          </table>
        ) : null}
      </div>
    </div>
  );
}
