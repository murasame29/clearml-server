import { useMemo } from 'react';
import { type CardTask } from './CardList';
import { useCompare } from './context';
import { useDetailsRaw, useParamsRaw } from './data';
import { buildDetailsRows, buildParamRows } from './diff';
import { EmptyOutput } from './parts';
import { TreeCompare } from './TreeCompare';

/** Details comparison tree. */
export function DetailsView() {
  const { ids, tick, setIds } = useCompare();
  const query = useDetailsRaw(ids, tick);
  const rows = useMemo(() => (query.data ? buildDetailsRows(query.data.converted) : []), [query.data]);
  if (query.isError) return <EmptyOutput icon="no-data-table" title="FAILED TO LOAD TASKS" />;
  if (!query.data) return null;
  const tasks: CardTask[] = query.data.reverted.map((task) => ({
    id: task.id, name: task.name, status: task.status, last_iteration: task.last_iteration, last_update: task.last_update, project: task.project, tags: task.tags, system_tags: task.system_tags,
  }));
  return <div className="cmp-view tree-view"><TreeCompare mode="details" tasks={tasks} rows={rows} totalIds={ids.length} onChange={setIds} /></div>;
}

/** Hyper-parameter comparison tree. */
export function ParamsView() {
  const { ids, tick, setIds } = useCompare();
  const query = useParamsRaw(ids, tick);
  const rows = useMemo(() => (query.data ? buildParamRows(query.data.converted) : []), [query.data]);
  if (query.isError) return <EmptyOutput icon="no-data-table" title="FAILED TO LOAD TASKS" />;
  if (!query.data) return null;
  const tasks: CardTask[] = query.data.tasks.map((task) => ({
    id: task.id, name: task.name, status: task.status, last_iteration: task.last_iteration, last_update: task.last_update, project: task.project, tags: task.tags,
  }));
  return <div className="cmp-view tree-view"><TreeCompare mode="params" tasks={tasks} rows={rows} totalIds={ids.length} onChange={setIds} /></div>;
}
