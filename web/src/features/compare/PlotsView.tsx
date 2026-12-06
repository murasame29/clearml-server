import { useMemo, useRef, useState } from 'react';
import type { Layout } from 'plotly.js-dist-min';
import { layoutTitleText, parsePlotJson, type ChartTrace } from '../../lib/plotly';
import { fieldOf } from '../../lib/json';
import { useCompare } from './context';
import { useMultiPlots, useMultiTaskMetrics, type MultiPlots } from './data';
import { GraphGroup } from './ScalarGraphs';
import { buildMetricsListFlat, SelectableGroupedFilterList } from './MetricList';
import { EmptyOutput } from './parts';
import { GraphChart } from '../graphs/GraphChart';
import { GraphViewer, type ViewerSpec } from '../graphs/GraphViewer';
import { copyEmbedCode } from '../graphs/embed';
import { setCompareState, useCompareState } from './store';

const MERGED_TYPES = ['scatter', 'scattergl', 'bar', 'scatter3d', 'box', 'histogram', 'scatterpolar'];
const HIDDEN_BY_DEFAULT = ['Pipeline - Execution Flow', 'Pipeline Details - Execution Details'];

type Trace = ChartTrace;
type Chart = { id: string; metric: string; variant: string; tasks: string[]; seriesName?: string; data: Trace[]; layout: Partial<Layout>; config?: Record<string, unknown> };
type Placed = { chartKey: string; seriesName?: string; trace: Trace };

const sortKey = (value: string) => value.replace(':', '~').toLowerCase();

const axisDomain = (layout: Partial<Layout>, id: string | undefined, axis: 'x' | 'y'): string => {
  const layoutKey = !id || id === axis ? `${axis}axis` : `${axis}axis${id.replace(axis, '')}`;
  const domain = fieldOf(fieldOf(layout, layoutKey) ?? null, 'domain');
  return Array.isArray(domain) ? domain.join(',') : '';
};

type PlotContext = { key: string; taskId: string; taskName: string; iteration: string; color: string; variantsSplit: boolean; hasSubplots: boolean; sameDomain: boolean; allWithoutName: boolean };

function placeTrace(trace: Trace, index: number, ctx: PlotContext): Placed {
  const originalName = trace.name;
  if (!trace.type || MERGED_TYPES.includes(trace.type)) {
    const chartKey = (originalName && !ctx.hasSubplots) || (ctx.hasSubplots && ctx.sameDomain) ? `${ctx.key} - ${originalName}` : ctx.key;
    const seriesName = (ctx.variantsSplit && !ctx.hasSubplots) || (ctx.hasSubplots && ctx.sameDomain) ? originalName : undefined;
    const name = ctx.allWithoutName ? `${ctx.taskName} ${ctx.iteration.trim()}${index ? ` ${index}` : ''}` : `${ctx.taskName}${ctx.iteration}`;
    const solid = trace.type === 'bar' || trace.type === 'box' || trace.type === 'histogram';
    const markerColor = solid ? ctx.color : (trace.marker?.color ?? ctx.color);
    return { chartKey, seriesName, trace: { ...trace, name, showlegend: true, meta: ctx.taskId, legendgroup: ctx.taskName, line: { ...(trace.line ?? {}), color: ctx.color }, marker: { ...(trace.marker ?? {}), color: markerColor } } };
  }
  const chartKey = `${ctx.key} - ${ctx.taskName}`;
  return { chartKey, seriesName: trace.type === 'table' ? undefined : originalName, trace: { ...trace, name: ctx.taskName, meta: ctx.taskId } };
}

function hasSharedDomain(layout: Partial<Layout>, traces: Trace[]): boolean {
  const keys = traces.filter((trace) => Boolean(trace.xaxis)).map((trace) => `${axisDomain(layout, trace.xaxis, 'x')}|${axisDomain(layout, trace.yaxis, 'y')}`);
  return new Set(keys).size < keys.length;
}

/** Groups the latest plot of each task into charts the way the official compare view merges variants. */
export function buildPlotCharts(plots: MultiPlots, ids: string[], names: Record<string, string>, colors: Record<string, string>) {
  const built = Object.entries(plots).flatMap(([metric, variants]) => Object.entries(variants).map(([variant, tasks]) => {
    const key = `${metric} - ${variant}`;
    const taskIds = ids.filter((id) => tasks[id]);
    const showIteration = taskIds.some((id) => Object.keys(tasks[id])[0] !== '0');
    const entries = taskIds.map((taskId) => {
      const iterKey = Object.keys(tasks[taskId])[0];
      const entry = tasks[taskId][iterKey];
      return { taskId, iterKey, entry, parsed: parsePlotJson(entry?.plots?.[0]?.plot_str) };
    });
    const charts = entries.reduce<Record<string, Chart>>((acc, { taskId, iterKey, entry, parsed }) => {
      if (!parsed) return acc;
      const taskName = names[taskId] ?? entry.name ?? taskId;
      const iteration = showIteration ? ` (iteration ${iterKey})` : '';
      if (parsed.layout.images) {
        const id = `${key}-${taskId}`;
        return { ...acc, [id]: { id, metric, variant, tasks: [taskId], data: parsed.data, layout: { ...parsed.layout, title: { text: `${taskName}${iteration}` } } } };
      }
      // Split conditions of the official seperateMultiplotsVariants.
      const hasSubplots = Boolean(parsed.layout.xaxis && parsed.layout.xaxis2);
      const ctx: PlotContext = {
        key, taskId, taskName, iteration, color: colors[taskId],
        variantsSplit: new Set(parsed.data.map((trace) => trace.name)).size > 1,
        hasSubplots,
        sameDomain: hasSubplots && hasSharedDomain(parsed.layout, parsed.data),
        allWithoutName: parsed.data.length > 1 && parsed.data.some((trace) => !trace.name),
      };
      return parsed.data.map((trace, index) => placeTrace(trace, index, ctx)).reduce<Record<string, Chart>>((byKey, { chartKey, seriesName, trace }) => {
        const existing = byKey[chartKey];
        const chart: Chart = existing
          ? {
            ...existing,
            data: [...existing.data, trace].map((item, i, all) => ({ ...item, showlegend: all.findIndex((other) => other.meta === item.meta) === i })),
            tasks: existing.tasks.includes(taskId) ? existing.tasks : [...existing.tasks, taskId],
            layout: { ...existing.layout, barmode: 'group' },
          }
          : { id: chartKey, metric, variant, tasks: [taskId], seriesName, data: [trace], layout: { ...parsed.layout }, config: parsed.config };
        const titleText = ctx.hasSubplots && !ctx.sameDomain ? layoutTitleText(parsed.layout) : seriesName || (existing ? '' : trace.name) || '';
        return { ...byKey, [chartKey]: { ...chart, layout: { ...chart.layout, title: { text: titleText } } } };
      }, acc);
    }, {});
    return { key, charts: Object.values(charts), failed: entries.some((item) => !item.parsed) };
  }));
  const groups = Object.fromEntries(built.filter((item) => item.charts.length > 0).map((item) => [item.key, item.charts]));
  return { groups, parsingError: built.some((item) => item.failed) };
}

/** Plot comparison of the selected tasks. */
export default function PlotsView() {
  const { ids, tick, names, colors, highlighted } = useCompare();
  const state = useCompareState();
  const metricsQuery = useMultiTaskMetrics(ids, 'plot', tick);
  const metrics = useMemo(() => metricsQuery.data ?? [], [metricsQuery.data]);
  const list = useMemo(() => buildMetricsListFlat(metrics), [metrics]);
  const [search, setSearch] = useState('');
  const container = useRef<HTMLDivElement>(null);
  const [viewer, setViewer] = useState<ViewerSpec | null>(null);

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

  const chartLayout = useMemo(() => {
    const result: Record<string, Partial<Layout>> = {};
    Object.values(built?.groups ?? {}).flat().forEach((chart) => {
      result[chart.id] = { ...chart.layout, margin: { l: 60, r: 30, t: 70, b: 70, ...(chart.layout.margin ?? {}) }, title: { text: layoutTitleText(chart.layout), font: { size: 16, color: '#43474e' } }, legend: { orientation: 'h', x: 0.02, y: -0.2, font: { size: 12 } } };
    });
    return result;
  }, [built]);
  const embedCharts = (charts: Chart[], group: boolean) => {
    const first = charts[0];
    const tasks = charts.flatMap((chart) => chart.tasks);
    void copyEmbedCode({
      type: 'plot',
      objects: group ? tasks : charts[0].data.length < 2 ? [first.tasks[0]] : first.tasks,
      objectType: 'task',
      metrics: [first.metric],
      variants: charts.map((chart) => chart.variant),
      seriesName: charts.map((chart) => chart.seriesName),
      ...(group ? { group: true } : {}),
    });
  };
  const openViewer = (chart: Chart) => setViewer({
    kind: 'static',
    title: `${chart.metric} - ${chart.variant}`,
    data: chart.data,
    layout: chartLayout[chart.id],
    onEmbed: () => embedCharts([chart], false),
  });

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
        {viewer ? <GraphViewer spec={viewer} onClose={() => setViewer(null)} /> : null}
        {metricsQuery.isSuccess && metrics.length === 0 ? <EmptyOutput icon="no-data-graph" title="NO PLOTS" /> : null}
        {built?.parsingError ? <div className="cmp-parse-warning">{`Couldn't read all plots. Please make sure all plots are properly formatted (NaN & Inf aren't supported).`}</div> : null}
        {shownKeys.map((key) => (
          <GraphGroup key={key} title={key} onEmbed={() => embedCharts(built?.groups[key] ?? [], true)}>
            {(built?.groups[key] ?? []).map((chart) => (
              <div key={chart.id} className="single-graph-container" data-graph-id={key}>
                <GraphChart
                  data={chart.data}
                  layout={chartLayout[chart.id]}
                  config={chart.config}
                  highlighted={highlighted}
                  hoverMode="x unified"
                  exportName={`${chart.metric} - ${chart.variant}`}
                  onEmbed={() => embedCharts([chart], false)}
                  onMaximize={() => openViewer(chart)}
                />
              </div>
            ))}
          </GraphGroup>
        ))}
      </div>
    </div>
  );
}
