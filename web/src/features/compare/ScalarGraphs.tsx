import { useEffect, useEffectEvent, useMemo, useRef, useState } from 'react';
import { useCompare } from './context';
import { useMultiTaskMetrics, useScalarHistogram, useSingleValues } from './data';
import { buildScalarPlots, baseLayout, scalarTraces, X_LABEL, type ScalarPlot } from './graphs';
import { buildMetricsList, SelectableGroupedFilterList } from './MetricList';
import { EmptyOutput, IconButton, Toggle } from './parts';
import { GraphChart } from '../graphs/GraphChart';
import { GraphViewer, type ViewerSpec } from '../graphs/GraphViewer';
import { copyEmbedCode } from '../graphs/embed';
import { setCompareState, useCompareState, type ScalarSettings } from './store';
import { SelectField, SliderField } from './fields';
import type { Data } from 'plotly.js-dist-min';
import type { ChartTrace } from '../../lib/plotly';

const GROUP_OPTIONS: { value: ScalarSettings['groupBy']; label: string }[] = [{ value: 'metric', label: 'Metric' }, { value: 'none', label: 'Metric + Variant' }];
const AXIS_OPTIONS: { value: ScalarSettings['xAxisType']; label: string }[] = [{ value: 'iter', label: 'Iterations' }, { value: 'timestamp', label: 'Time from start' }, { value: 'iso_time', label: 'Wall time' }];
const SMOOTH_OPTIONS: { value: ScalarSettings['smoothType']; label: string }[] = [{ value: 'any', label: 'No Smoothing' }, { value: 'exponential', label: 'Exp. Moving Average' }, { value: 'gaussian', label: 'Gaussian' }, { value: 'runningAverage', label: 'Running Average' }];

/** Settings for the scalar charts: grouping, axis and smoothing. */
export function ScalarSettingsBar({ settings, onChange }: { settings: ScalarSettings; onChange: (patch: Partial<ScalarSettings>) => void }) {
  const smooth = settings.smoothType;
  return (
    <div className="cmp-settings-bar drawer-settings-bar">
      <div className="x-axis-options vertical-layout">
        <SelectField label="Group by" value={settings.groupBy} options={GROUP_OPTIONS} onChange={(value) => onChange({ groupBy: value })} />
        <SelectField label="Horizontal Axis" value={settings.xAxisType} options={AXIS_OPTIONS} onChange={(value) => onChange({ xAxisType: value })} />
        <SelectField
          label="Smoothing" divider value={smooth} options={SMOOTH_OPTIONS}
          onChange={(value) => onChange({ smoothType: value, smoothWeight: value === 'exponential' ? 0 : value === 'any' ? 0 : 5 })}
        />
        {smooth !== 'any' ? (
          <>
            <SliderField
              label={smooth === 'gaussian' ? 'Kernel' : smooth === 'runningAverage' ? 'Window size' : 'Alpha'}
              min={smooth === 'exponential' ? 0 : 3} max={smooth === 'exponential' ? 0.999 : smooth === 'gaussian' ? 15 : 35} step={smooth === 'exponential' ? 0.001 : 2}
              value={settings.smoothWeight} onChange={(value) => onChange({ smoothWeight: value })}
            />
            {smooth === 'gaussian' ? <SliderField label="Sigma" min={0.5} max={3} step={0.1} value={settings.smoothSigma} onChange={(value) => onChange({ smoothSigma: value })} /> : null}
            <div className="field smooth-slide-field"><Toggle checked={settings.showOriginals} onChange={(value) => onChange({ showOriginals: value })} label="Show Originals" /></div>
          </>
        ) : null}
        <SliderField label="Line Width" min={0.5} max={7} step={0.5} value={settings.lineWidth} onChange={(value) => onChange({ lineWidth: value })} />
      </div>
    </div>
  );
}

/** Collapsible group of charts with a title and an embed button. */
export function GraphGroup({ title, counter, children, onEmbed }: { title: string; counter?: string; children: React.ReactNode; onEmbed?: () => void }) {
  const [open, setOpen] = useState(true);
  return (
    <div className="metric-group-container less-padding">
      <div className="graph-id">
        <div className="metric-group-header">
          <div className="flex-placeholder" />
          <div className="header-text">{title}{counter ? <span className="counter">{counter}</span> : null}</div>
          <div className="d-flex gap-3">
            <IconButton icon="code-square" title="Copy embed code" onClick={onEmbed} />
            <IconButton icon="ico-chevron-down" className={`ms-auto${open ? ' rotate-180' : ''}`} onClick={() => setOpen((state) => !state)} />
          </div>
        </div>
        {open ? <div className="single-graph">{children}</div> : null}
      </div>
    </div>
  );
}

/** Scalar charts of the compared tasks. */
export default function ScalarGraphs() {
  const { ids, tick, colors, names, highlighted } = useCompare();
  const state = useCompareState();
  const settings = state.scalar;
  const metricsQuery = useMultiTaskMetrics(ids, 'training_stats_scalar', tick);
  const metrics = useMemo(() => metricsQuery.data ?? [], [metricsQuery.data]);
  const list = useMemo(() => buildMetricsList(metrics), [metrics]);
  const [search, setSearch] = useState('');
  const [viewer, setViewer] = useState<ViewerSpec | null>(null);
  const container = useRef<HTMLDivElement>(null);

  const defaults = useMemo(() => {
    if (metrics.length === 0) return [];
    const unique = Array.from(new Set(metrics.map((entry) => entry.metric)));
    const fifth = unique[8] ?? unique.at(-1);
    const cols = settings.groupBy === 'metric'
      ? metrics.slice(0, Math.max(0, metrics.findIndex((entry) => entry.metric === fifth)) || 8)
      : metrics.slice(0, 8);
    return [...cols.map((entry) => entry.metric + entry.variant), ...Array.from(new Set(cols.map((entry) => entry.metric)))];
  }, [metrics, settings.groupBy]);
  const selected = settings.selected ?? defaults;

  const requested = useMemo(() => {
    const byMetric: Record<string, string[]> = {};
    metrics.forEach((entry) => {
      const picked = settings.groupBy === 'none' ? selected.includes(entry.metric + entry.variant) : selected.includes(entry.metric);
      if (!picked || entry.metric === ' Summary') return;
      byMetric[entry.metric] = [...(byMetric[entry.metric] ?? []), entry.variant];
    });
    return Object.entries(byMetric).map(([metric, variants]) => ({ metric, variants: settings.groupBy === 'metric' ? [] : variants }));
  }, [metrics, selected, settings.groupBy]);
  const histogram = useScalarHistogram(ids, requested, settings.xAxisType === 'iso_time' ? 'timestamp' : settings.xAxisType, tick);
  const summaryRequested = useMemo(() => {
    const variants = metrics.filter((entry) => entry.metric === ' Summary' && selected.includes(entry.metric + entry.variant)).map((entry) => entry.variant);
    return variants.length ? [{ metric: 'Summary', variants }] : [];
  }, [metrics, selected]);
  const singles = useSingleValues(ids, summaryRequested, tick);

  const plots = useMemo(() => (histogram.data ? buildScalarPlots(histogram.data, settings.groupBy, selected, metrics.filter((entry) => entry.metric !== ' Summary')) : []), [histogram.data, settings.groupBy, selected, metrics]);
  const groups = useMemo(() => {
    const order = [...new Set(plots.map((plot) => plot.metric))];
    return order.map((metric) => ({ metric, plots: plots.filter((plot) => plot.metric === metric) }));
  }, [plots]);

  const summaryPlots = useMemo(() => {
    const bars = (singles.data ?? []).flatMap((task) => task.values.map((entry) => {
      const bar: ChartTrace = { type: 'bar', x: [names[task.task] ?? task.task], y: [entry.value], name: names[task.task] ?? task.task, marker: { color: colors[task.task] }, meta: task.task };
      return { variant: entry.variant, bar };
    }));
    const variants = [...new Set(bars.map((item) => item.variant))];
    return variants.map((variant): { id: string; title: string; data: Data[] } => ({ id: `summary-${variant}`, title: variant, data: bars.filter((item) => item.variant === variant).map((item) => item.bar) }));
  }, [singles.data, names, colors]);

  const patch = (change: Partial<ScalarSettings>) => setCompareState({ scalar: { ...settings, ...change } });
  const selectDefaults = useEffectEvent(() => {
    if (settings.selected === null && defaults.length > 0) patch({ selected: defaults });
  });
  useEffect(() => { selectDefaults(); }, [defaults]);

  const totalFor = (metric: string) => Object.keys(list[metric] ?? {}).length;
  const scrollTo = (id: string) => {
    const element = container.current?.querySelector(`[data-graph-id="${CSS.escape(id)}"]`);
    element?.scrollIntoView({ block: 'center' });
  };

  const chartData = useMemo(() => {
    const result: Record<string, { data: Data[]; layout: ReturnType<typeof baseLayout> }> = {};
    plots.forEach((plot) => { result[plot.id] = { data: scalarTraces(plot.series, settings, colors, plot.multiVariant), layout: baseLayout(plot.title, X_LABEL[settings.xAxisType]) }; });
    return result;
  }, [plots, settings, colors]);
  const summaryLayout = useMemo(() => (title: string) => ({ ...baseLayout(title, ''), barmode: 'group' as const }), []);
  const xaxis = settings.xAxisType;
  const embedPlot = (plot: ScalarPlot) => {
    void copyEmbedCode({ type: 'scalar', objects: ids, objectType: 'task', metrics: [plot.metric], variants: Array.from(new Set(plot.series.map((entry) => entry.variant))), xaxis });
  };
  const embedGroup = (group: { metric: string; plots: ScalarPlot[] }) => {
    const variants = Array.from(new Set(group.plots.flatMap((plot) => plot.series.map((entry) => entry.variant))));
    void copyEmbedCode({ type: 'scalar', objects: ids, objectType: 'task', metrics: [group.metric], variants, seriesName: variants.map(() => undefined), xaxis, group: true });
  };
  const embedSingle = () => { void copyEmbedCode({ type: 'single', objects: ids.length > 1 ? ids : [...ids, ''], objectType: 'task', xaxis }); };
  const openViewer = (plot: ScalarPlot) => setViewer({
    kind: 'scalar',
    compare: true,
    title: plot.metric !== plot.title ? `${plot.metric} - ${plot.title}` : plot.title,
    exportName: plot.title,
    initial: { xAxis: settings.xAxisType, smoothType: settings.smoothType, weight: settings.smoothWeight, sigma: settings.smoothSigma, showOriginals: settings.showOriginals },
    onEmbed: () => embedPlot(plot),
    render: (viewerSettings) => ({
      data: scalarTraces(plot.series, { ...settings, smoothType: viewerSettings.smoothType, smoothWeight: viewerSettings.weight, smoothSigma: viewerSettings.sigma, showOriginals: viewerSettings.showOriginals }, colors, plot.multiVariant),
      layout: baseLayout(plot.title, X_LABEL[settings.xAxisType]),
    }),
  });
  const openSummaryViewer = (plot: { title: string; data: Data[] }) => setViewer({ kind: 'static', basic: true, title: plot.title, data: plot.data, layout: { ...baseLayout(plot.title, ''), barmode: 'group' }, onEmbed: embedSingle });

  const empty = ids.length > 0 && metricsQuery.isSuccess && metrics.length === 0;
  const noneSelected = metrics.length > 0 && plots.length === 0 && summaryPlots.length === 0 && !histogram.isFetching;

  return (
    <div className="cmp-graphs-layout">
      <aside className="cmp-drawer-side">
        <div className="list-container">
          <ScalarSettingsBar settings={settings} onChange={patch} />
          <SelectableGroupedFilterList
            list={list} nested={settings.groupBy === 'none'} checked={selected} searchTerm={search} onSearch={setSearch}
            onChange={(next) => patch({ selected: next })} onSelectItem={scrollTo}
          />
        </div>
      </aside>
      <div className="cmp-graphs-container" ref={container}>
        {viewer ? <GraphViewer spec={viewer} onClose={() => setViewer(null)} /> : null}
        {empty ? <EmptyOutput icon="no-data-graph" title="NO SCALAR DATA" /> : null}
        {noneSelected ? <EmptyOutput icon="no-data-graph" title="NO DATA TO SHOW"><div className="sub-title">Select metrics to show</div></EmptyOutput> : null}
        {groups.map((group) => (
          <GraphGroup key={group.metric} title={group.metric} counter={settings.groupBy === 'none' ? ` (${group.plots.length} of ${totalFor(group.metric)} plots)` : undefined} onEmbed={() => embedGroup(group)}>
            {group.plots.map((plot) => (
              <div key={plot.id} className="single-graph-container" data-graph-id={plot.id}>
                <GraphChart
                  data={chartData[plot.id].data}
                  layout={chartData[plot.id].layout}
                  highlighted={highlighted}
                  scalar
                  basic
                  exportName={plot.title}
                  onEmbed={() => embedPlot(plot)}
                  onMaximize={() => openViewer(plot)}
                />
              </div>
            ))}
          </GraphGroup>
        ))}
        {summaryPlots.length ? (
          <GraphGroup title=" Summary" counter={` (${summaryPlots.length} of ${summaryPlots.length} plots)`} onEmbed={embedSingle}>
            {summaryPlots.map((plot) => (
              <div key={plot.id} className="single-graph-container" data-graph-id={plot.id}>
                <GraphChart basic data={plot.data} layout={summaryLayout(plot.title)} highlighted={highlighted} exportName={plot.title} onEmbed={embedSingle} onMaximize={() => openSummaryViewer(plot)} />
              </div>
            ))}
          </GraphGroup>
        ) : null}
      </div>
    </div>
  );
}
