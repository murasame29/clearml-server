import { useMemo, useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import type Plotly from 'plotly.js-dist-min';
import { api } from '../../lib/api';
import { Icon } from './widgets';
import { themedLayout } from './PlotlyChart';
import { GraphChart } from '../graphs/GraphChart';
import { GraphViewer, type PlotEvent, type ViewerSpec } from '../graphs/GraphViewer';
import { copyEmbedCode } from '../graphs/embed';
import type { TaskFull } from './api';
import { useTaskDetailContext } from './context';

type Parsed = { id: string; metric: string; variant: string; iter: number; data: Plotly.Data[]; layout: Partial<Plotly.Layout>; title: string };

export function parsePlot(event: PlotEvent): Parsed | null {
  try {
    const json = JSON.parse(event.plot_str) as { data?: Plotly.Data[]; layout?: Partial<Plotly.Layout> };
    const layout = { ...(json.layout ?? {}) } as Record<string, unknown>;
    const title = `${event.metric} / ${event.variant}`;
    const xaxis = layout.xaxis as { title?: unknown } | undefined;
    const yaxis = layout.yaxis as { title?: unknown } | undefined;
    if (typeof xaxis?.title === 'string') layout.xaxis = { ...xaxis, title: { text: xaxis.title } };
    if (typeof yaxis?.title === 'string') layout.yaxis = { ...yaxis, title: { text: yaxis.title } };
    layout.title = { text: typeof layout.title === 'string' && layout.title !== event.metric ? layout.title : title };
    layout.autosize = true;
    delete layout.height;
    delete layout.width;
    return { id: `${event.metric}/${event.variant}`, metric: event.metric, variant: event.variant, iter: event.iter, data: json.data ?? [], layout: layout as Partial<Plotly.Layout>, title };
  } catch {
    return null;
  }
}

export function PlotsTab({ task, refreshKey }: { task: TaskFull; refreshKey: number }) {
  const { minimized } = useTaskDetailContext();
  const [drawerOpen, setDrawerOpen] = useState(false);
  const [hidden, setHidden] = useState<Set<string>>(new Set());
  const [collapsed, setCollapsed] = useState<Set<string>>(new Set());
  const [search, setSearch] = useState('');
  const [viewer, setViewer] = useState<ViewerSpec | null>(null);

  const query = useQuery({
    queryKey: ['task-plots', task.id, refreshKey],
    queryFn: async () => {
      const plots: PlotEvent[] = [];
      let scrollId: string | undefined;
      for (let i = 0; i < 20; i += 1) {
        const page = await api<{ plots: PlotEvent[]; scroll_id?: string; returned?: number }>('events.get_task_plots', { task: task.id, iters: 1, ...(scrollId ? { scroll_id: scrollId } : {}) });
        plots.push(...(page.plots ?? []));
        scrollId = page.scroll_id;
        if (!page.plots?.length) break;
      }
      return plots;
    },
  });

  const groups = useMemo(() => {
    const byKey = new Map<string, Parsed>();
    for (const event of query.data ?? []) {
      const parsed = parsePlot(event);
      if (parsed) byKey.set(parsed.id, parsed);
    }
    const result: Record<string, Parsed[]> = {};
    [...byKey.values()].sort((a, b) => a.id.localeCompare(b.id)).forEach((plot) => { (result[plot.metric] ??= []).push(plot); });
    return result;
  }, [query.data]);
  const metrics = Object.keys(groups).sort((a, b) => a.localeCompare(b, undefined, { sensitivity: 'base' }));

  const themed = useMemo(() => {
    const result: Record<string, Partial<Plotly.Layout>> = {};
    Object.values(groups).flat().forEach((plot) => { result[plot.id] = themedLayout(plot.layout); });
    return result;
  }, [groups]);
  const embed = (metric: string, variants: string[], group = false) => {
    void copyEmbedCode({ type: 'plot', objects: [task.id], objectType: 'task', metrics: [metric], variants, ...(group ? { group: true, seriesName: variants.map(() => undefined) } : {}) });
  };
  const openViewer = (plot: Parsed) => setViewer({
    kind: 'plot',
    title: `${plot.metric} - ${plot.variant}`,
    taskId: task.id,
    metric: plot.metric,
    variant: plot.variant,
    iter: plot.iter,
    initial: { id: plot.id, metric: plot.metric, variant: plot.variant, iter: plot.iter, data: plot.data, layout: plot.layout },
    convert: parsePlot,
    onEmbed: () => embed(plot.metric, [plot.variant]),
  });

  if (query.isLoading) return <div className="td-loading">Loading…</div>;
  if (!metrics.length) return <div className="td-no-output"><Icon name="no-data-graph" className="td-xxl" /><h4>NO PLOT DATA</h4></div>;
  const wide = !minimized;

  return (
    <div className={`td-scalars ${wide ? 'td-scalars--max' : ''}`}>
      {viewer ? <GraphViewer spec={viewer} onClose={() => setViewer(null)} /> : null}
      {wide || drawerOpen ? (
        <aside className={`td-scalars__drawer ${wide ? 'td-scalars__drawer--side' : ''}`}>
          <div className="td-find"><input placeholder="Find plots" value={search} onChange={(event) => setSearch(event.target.value)} /><Icon name="search" /></div>
          <div className="td-scalars__list">
            {metrics.filter((m) => m.toLowerCase().includes(search.toLowerCase())).map((metric) => (
              <div key={metric} className="td-check-row">
                <span className="td-ellipsis" title={metric}>{metric}</span>
                <button type="button" className="td-icon-btn td-icon-btn--sm" aria-label={hidden.has(metric) ? 'Show' : 'Hide'} onClick={() => setHidden((current) => {
                  const next = new Set(current);
                  if (next.has(metric)) next.delete(metric); else next.add(metric);
                  return next;
                })}><Icon name={hidden.has(metric) ? 'hide' : 'eye-outline'} /></button>
              </div>
            ))}
          </div>
          {!wide ? <button type="button" className="td-icon-btn td-scalars__drawer-close" onClick={() => setDrawerOpen(false)} aria-label="Close"><Icon name="dialog-x" /></button> : null}
        </aside>
      ) : null}
      <div className="td-scalars__graphs">
        {!wide ? (
          <button type="button" className="td-btn td-btn--flat td-btn--icon td-eye" title="Toggle Graphs" data-id="eyeIcon" onClick={() => setDrawerOpen(true)}><Icon name="eye-outline" /></button>
        ) : null}
        {metrics.filter((m) => !hidden.has(m)).map((metric) => (
          <section key={metric} className="td-plot-group">
            <button type="button" className="td-metric-group__header td-plot-group__header" onClick={() => setCollapsed((current) => {
              const next = new Set(current);
              if (next.has(metric)) next.delete(metric); else next.add(metric);
              return next;
            })}>
              <span className="td-metric-group__title">{metric}</span>
              <span className="td-metric-group__actions">
                <span role="button" tabIndex={0} className="td-icon-btn" title="Copy group embed code" data-id="copyGroupEmbedCode" onClick={(event) => { event.stopPropagation(); embed(metric, groups[metric].map((plot) => plot.variant), true); }}><Icon name="code-square" /></span>
                <Icon name="ico-chevron-down" className={collapsed.has(metric) ? 'is-collapsed' : ''} />
              </span>
            </button>
            {!collapsed.has(metric) ? (
              <div className="td-plot-group__body">
                {groups[metric].map((plot) => (
                  <div className="td-chart td-chart--plot" key={plot.id}>
                    <GraphChart data={plot.data} layout={themed[plot.id]} height={450} hoverMode="x unified" exportName={`${plot.metric} - ${plot.variant}`} onEmbed={() => embed(plot.metric, [plot.variant])} onMaximize={() => openViewer(plot)} />
                  </div>
                ))}
              </div>
            ) : null}
          </section>
        ))}
      </div>
    </div>
  );
}
