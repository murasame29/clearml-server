import { useMemo, useRef, useState } from 'react';
import type { Data, Layout } from 'plotly.js-dist-min';
import { useCompare } from './context';
import { useMultiPlots, useMultiTaskMetrics, type MultiPlots } from './data';
import { GraphGroup } from './ScalarGraphs';
import { buildMetricsListFlat, SelectableGroupedFilterList } from './MetricList';
import { EmptyOutput, showToast } from './parts';
import { PlotlyChart } from './PlotlyChart';
import { setCompareState, useCompareState } from './store';

const MERGED_TYPES = ['scatter', 'scattergl', 'bar', 'scatter3d', 'box', 'histogram', 'scatterpolar'];
const HIDDEN_BY_DEFAULT = ['Pipeline - Execution Flow', 'Pipeline Details - Execution Details'];

type Trace = Record<string, any>;
type Chart = { id: string; data: Data[]; layout: Partial<Layout>; config?: Record<string, unknown> };

const sortKey = (value: string) => value.replace(':', '~').toLowerCase();

function parsePlot(text?: string): { data: Trace[]; layout: Record<string, any>; config?: Record<string, unknown> } | null {
  if (!text) return null;
  try {
    return JSON.parse(text.replace(/\bNaN\b/g, 'null').replace(/-?\bInfinity\b/g, 'null'));
  } catch {
    return null;
  }
}

const layoutTitle = (layout: Record<string, any>): string => (typeof layout?.title === 'object' ? layout.title?.text : layout?.title) ?? '';

export function buildPlotCharts(plots: MultiPlots, ids: string[], names: Record<string, string>, colors: Record<string, string>) {
  const groups: Record<string, Chart[]> = {};
  let parsingError = false;
  Object.entries(plots).forEach(([metric, variants]) => {
    Object.entries(variants).forEach(([variant, tasks]) => {
      const key = `${metric} - ${variant}`;
      const charts: Record<string, Chart> = {};
      const taskIds = ids.filter((id) => tasks[id]);
      const showIteration = taskIds.some((id) => Object.keys(tasks[id])[0] !== '0');
      taskIds.forEach((taskId) => {
        const iterKey = Object.keys(tasks[taskId])[0];
        const entry = tasks[taskId][iterKey];
        const parsed = parsePlot(entry?.plots?.[0]?.plot_str);
        if (!parsed) { parsingError = true; return; }
        const taskName = names[taskId] ?? entry.name ?? taskId;
        const iteration = showIteration ? ` (iteration ${iterKey})` : '';
        if (parsed.layout?.images) {
          charts[`${key}-${taskId}`] = { id: `${key}-${taskId}`, data: parsed.data as Data[], layout: { ...parsed.layout, title: { text: `${taskName}${iteration}` } } };
          return;
        }
        parsed.data.forEach((trace, index) => {
          const seriesName: string | undefined = trace.name;
          if (!trace.type || MERGED_TYPES.includes(trace.type)) {
            const chartKey = trace.name ? `${key} - ${trace.name}` : key;
            const merged: Trace = { ...trace, name: `${taskName}${iteration}`, showlegend: true, meta: taskId, legendgroup: taskName, line: { ...(trace.line ?? {}), color: colors[taskId] }, marker: { ...(trace.marker ?? {}), color: trace.type === 'bar' || trace.type === 'box' || trace.type === 'histogram' ? colors[taskId] : (trace.marker?.color ?? colors[taskId]) } };
            if (!charts[chartKey]) {
              charts[chartKey] = { id: chartKey, data: [merged as Data], layout: { ...parsed.layout, title: { text: seriesName ?? `${taskName}${iteration}` } }, config: parsed.config };
            } else {
              charts[chartKey].data.push(merged as Data);
              (charts[chartKey].layout as Record<string, unknown>).title = { text: seriesName ?? '' };
              (charts[chartKey].layout as Record<string, unknown>).barmode = 'group';
            }
          } else {
            const chartKey = `${key} - ${taskName}-${index}`;
            const title = layoutTitle(parsed.layout) || seriesName || taskName;
            charts[chartKey] = { id: chartKey, data: [{ ...trace } as Data], layout: { ...parsed.layout, title: { text: taskIds.length > 1 ? `${title} - ${taskName}${iteration}` : title } }, config: parsed.config };
          }
        });
      });
      if (Object.keys(charts).length) groups[key] = Object.values(charts);
    });
  });
  return { groups, parsingError };
}

export default function PlotsView() {
  const { ids, tick, names, colors, highlighted } = useCompare();
  const state = useCompareState();
  const metricsQuery = useMultiTaskMetrics(ids, 'plot', tick);
  const metrics = useMemo(() => metricsQuery.data ?? [], [metricsQuery.data]);
  const list = useMemo(() => buildMetricsListFlat(metrics), [metrics]);
  const [search, setSearch] = useState('');
  const container = useRef<HTMLDivElement>(null);

  const sortedNames = useMemo(() => Object.keys(list).sort((a, b) => (sortKey(a) < sortKey(b) ? -1 : 1)), [list]);
  const defaults = useMemo(() => sortedNames.filter((name) => !HIDDEN_BY_DEFAULT.includes(name)).slice(0, 8), [sortedNames]);
  const stored = state.selectedPlots;
  const selected = stored && stored.some((name) => sortedNames.includes(name)) ? stored : defaults;

  const requested = useMemo(() => {
    const byMetric: Record<string, string[]> = {};
    metrics.forEach((entry) => {
      if (selected.includes(`${entry.metric} - ${entry.variant}`)) byMetric[entry.metric] = [...(byMetric[entry.metric] ?? []), entry.variant];
    });
    return Object.entries(byMetric).map(([metric, variants]) => ({ metric, variants }));
  }, [metrics, selected]);
  const plotsQuery = useMultiPlots(ids, requested, tick);
  const built = useMemo(() => (plotsQuery.data ? buildPlotCharts(plotsQuery.data, ids, names, colors) : null), [plotsQuery.data, ids, names, colors]);
  const shownKeys = useMemo(() => (built ? Object.keys(built.groups).filter((key) => selected.includes(key)).sort((a, b) => (sortKey(a) < sortKey(b) ? -1 : 1)) : []), [built, selected]);

  const scrollTo = (id: string) => container.current?.querySelector(`[data-graph-id="${CSS.escape(id)}"]`)?.scrollIntoView({ block: 'start' });

  return (
    <div className="cmp-graphs-layout plots">
      <aside className="cmp-drawer-side plots-list">
        <div className="list-container">
          <SelectableGroupedFilterList
            list={list} nested={false} checked={selected} searchTerm={search} placeholder="Find plots" onSearch={setSearch}
            onChange={(next) => setCompareState({ selectedPlots: next })} onSelectItem={scrollTo}
          />
        </div>
      </aside>
      <div className="cmp-graphs-container" ref={container}>
        {metricsQuery.isSuccess && metrics.length === 0 ? <EmptyOutput icon="no-data-graph" title="NO PLOTS" /> : null}
        {built?.parsingError ? <div className="cmp-parse-warning">{`Couldn't read all plots. Please make sure all plots are properly formatted (NaN & Inf aren't supported).`}</div> : null}
        {shownKeys.map((key) => (
          <GraphGroup key={key} title={key} onEmbed={() => showToast('Embed code copied to clipboard')}>
            {(built?.groups[key] ?? []).map((chart) => (
              <div key={chart.id} className="single-graph-container" data-graph-id={key}>
                <PlotlyChart
                  data={chart.data}
                  layout={{ ...chart.layout, margin: { l: 60, r: 30, t: 70, b: 70, ...(chart.layout.margin ?? {}) }, hovermode: 'x unified', title: { text: (chart.layout.title as { text?: string } | undefined)?.text ?? '', font: { size: 16, color: '#43474e' } }, legend: { orientation: 'h', x: 0.02, y: -0.2, font: { size: 12 } } }}
                  config={chart.config}
                  highlighted={highlighted}
                />
              </div>
            ))}
          </GraphGroup>
        ))}
      </div>
    </div>
  );
}
