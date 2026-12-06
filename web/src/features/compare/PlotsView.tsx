import { useMemo, useRef, useState } from 'react';
import type { Data, Layout } from 'plotly.js-dist-min';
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

type Trace = Record<string, any>;
type Chart = { id: string; metric: string; variant: string; tasks: string[]; seriesName?: string; data: Data[]; layout: Partial<Layout>; config?: Record<string, unknown> };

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
          charts[`${key}-${taskId}`] = { id: `${key}-${taskId}`, metric, variant, tasks: [taskId], data: parsed.data as Data[], layout: { ...parsed.layout, title: { text: `${taskName}${iteration}` } } };
          return;
        }
        // Split conditions of the official seperateMultiplotsVariants.
        const variantsSplit = new Set(parsed.data.map((trace) => trace.name)).size > 1;
        const hasSubplots = Boolean(parsed.layout?.xaxis && parsed.layout?.xaxis2);
        const domain = (id: string | undefined, axis: 'x' | 'y') => {
          const layoutKey = !id || id === axis ? `${axis}axis` : `${axis}axis${id.replace(axis, '')}`;
          return (parsed.layout?.[layoutKey]?.domain ?? []).join(',');
        };
        const seen = new Set<string>();
        const sameDomain = hasSubplots && parsed.data.filter((trace) => Boolean(trace.xaxis)).some((trace) => {
          const domainKey = `${domain(trace.xaxis, 'x')}|${domain(trace.yaxis, 'y')}`;
          if (seen.has(domainKey)) return true;
          seen.add(domainKey);
          return false;
        });
        const allWithoutName = parsed.data.length > 1 && parsed.data.some((trace) => !trace.name);
        parsed.data.forEach((trace, index) => {
          const originalName: string | undefined = trace.name;
          let chartKey: string;
          let seriesName: string | undefined;
          let merged: Trace;
          if (!trace.type || MERGED_TYPES.includes(trace.type)) {
            chartKey = (originalName && !hasSubplots) || (hasSubplots && sameDomain) ? `${key} - ${originalName}` : key;
            if ((variantsSplit && !hasSubplots) || (hasSubplots && sameDomain)) seriesName = originalName;
            const name = allWithoutName ? `${taskName} ${iteration.trim()}${index ? ` ${index}` : ''}` : `${taskName}${iteration}`;
            merged = { ...trace, name, showlegend: true, meta: taskId, legendgroup: taskName, line: { ...(trace.line ?? {}), color: colors[taskId] }, marker: { ...(trace.marker ?? {}), color: trace.type === 'bar' || trace.type === 'box' || trace.type === 'histogram' ? colors[taskId] : (trace.marker?.color ?? colors[taskId]) } };
          } else if (trace.type === 'table') {
            chartKey = `${key} - ${taskName}`;
            merged = { ...trace, name: taskName, meta: taskId };
          } else {
            chartKey = `${key} - ${taskName}`;
            seriesName = originalName;
            merged = { ...trace, name: taskName, meta: taskId };
          }
          const multiple = Boolean(charts[chartKey]);
          if (!charts[chartKey]) {
            charts[chartKey] = { id: chartKey, metric, variant, tasks: [taskId], seriesName, data: [merged as Data], layout: { ...parsed.layout }, config: parsed.config };
          } else {
            const chart = charts[chartKey];
            chart.data.push(merged as Data);
            chart.data.forEach((item, i) => { (item as Trace).showlegend = chart.data.findIndex((other) => (other as Trace).meta === (item as Trace).meta) === i; });
            if (!chart.tasks.includes(taskId)) chart.tasks.push(taskId);
            (chart.layout as Record<string, unknown>).barmode = 'group';
          }
          const titleText = hasSubplots && !sameDomain ? layoutTitle(parsed.layout) : seriesName || (multiple ? '' : (merged.name as string)) || '';
          (charts[chartKey].layout as Record<string, unknown>).title = { text: titleText };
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
      result[chart.id] = { ...chart.layout, margin: { l: 60, r: 30, t: 70, b: 70, ...(chart.layout.margin ?? {}) }, title: { text: (chart.layout.title as { text?: string } | undefined)?.text ?? '', font: { size: 16, color: '#43474e' } }, legend: { orientation: 'h', x: 0.02, y: -0.2, font: { size: 12 } } };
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
