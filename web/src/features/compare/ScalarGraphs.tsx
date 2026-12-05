import { useEffect, useMemo, useRef, useState } from 'react';
import { useCompare } from './context';
import { useMultiTaskMetrics, useScalarHistogram, useSingleValues } from './data';
import { buildScalarPlots, baseLayout, scalarTraces, X_LABEL, type ScalarPlot } from './graphs';
import { buildMetricsList, SelectableGroupedFilterList } from './MetricList';
import { EmptyOutput, IconButton, showToast, Toggle } from './parts';
import { PlotlyChart } from './PlotlyChart';
import { setCompareState, useCompareState, type ScalarSettings } from './store';
import { SelectField, SliderField } from './fields';
import type { Data } from 'plotly.js-dist-min';

const GROUP_OPTIONS = [{ value: 'metric', label: 'Metric' }, { value: 'none', label: 'Metric + Variant' }];
const AXIS_OPTIONS = [{ value: 'iter', label: 'Iterations' }, { value: 'timestamp', label: 'Time from start' }, { value: 'iso_time', label: 'Wall time' }];
const SMOOTH_OPTIONS = [{ value: 'any', label: 'No Smoothing' }, { value: 'exponential', label: 'Exp. Moving Average' }, { value: 'gaussian', label: 'Gaussian' }, { value: 'runningAverage', label: 'Running Average' }];

export function ScalarSettingsBar({ settings, onChange }: { settings: ScalarSettings; onChange: (patch: Partial<ScalarSettings>) => void }) {
  const smooth = settings.smoothType;
  return (
    <div className="cmp-settings-bar drawer-settings-bar">
      <div className="x-axis-options vertical-layout">
        <SelectField label="Group by" value={settings.groupBy} options={GROUP_OPTIONS} onChange={(value) => onChange({ groupBy: value as ScalarSettings['groupBy'] })} />
        <SelectField label="Horizontal Axis" value={settings.xAxisType} options={AXIS_OPTIONS} onChange={(value) => onChange({ xAxisType: value as ScalarSettings['xAxisType'] })} />
        <SelectField
          label="Smoothing" divider value={smooth} options={SMOOTH_OPTIONS}
          onChange={(value) => onChange({ smoothType: value as ScalarSettings['smoothType'], smoothWeight: value === 'exponential' ? 0 : value === 'any' ? 0 : 5 })}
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

export default function ScalarGraphs() {
  const { ids, tick, colors, names, highlighted } = useCompare();
  const state = useCompareState();
  const settings = state.scalar;
  const metricsQuery = useMultiTaskMetrics(ids, 'training_stats_scalar', tick);
  const metrics = useMemo(() => metricsQuery.data ?? [], [metricsQuery.data]);
  const list = useMemo(() => buildMetricsList(metrics), [metrics]);
  const [search, setSearch] = useState('');
  const container = useRef<HTMLDivElement>(null);

  const defaults = useMemo(() => {
    if (metrics.length === 0) return [] as string[];
    let cols = metrics.slice(0, 8);
    if (settings.groupBy === 'metric') {
      const unique = Array.from(new Set(metrics.map((entry) => entry.metric)));
      const fifth = unique[8] ?? unique.at(-1);
      cols = metrics.slice(0, Math.max(0, metrics.findIndex((entry) => entry.metric === fifth)) || 8);
    }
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
    const out: { metric: string; plots: ScalarPlot[] }[] = [];
    plots.forEach((plot) => {
      const group = out.find((entry) => entry.metric === plot.metric);
      if (group) group.plots.push(plot);
      else out.push({ metric: plot.metric, plots: [plot] });
    });
    return out;
  }, [plots]);

  const summaryPlots = useMemo(() => {
    const out: { id: string; title: string; data: Data[] }[] = [];
    (singles.data ?? []).forEach((task) => task.values.forEach((entry) => {
      let plot = out.find((item) => item.title === entry.variant);
      if (!plot) {
        plot = { id: `summary-${entry.variant}`, title: entry.variant, data: [] };
        out.push(plot);
      }
      plot.data.push({ type: 'bar', x: [names[task.task] ?? task.task], y: [entry.value], name: names[task.task] ?? task.task, marker: { color: colors[task.task] }, meta: task.task } as Data);
    }));
    return out;
  }, [singles.data, names, colors]);

  const patch = (change: Partial<ScalarSettings>) => setCompareState({ scalar: { ...settings, ...change } });
  useEffect(() => {
    if (settings.selected === null && defaults.length > 0) patch({ selected: defaults });
  }, [defaults]); // eslint-disable-line react-hooks/exhaustive-deps

  const totalFor = (metric: string) => Object.keys(list[metric] ?? {}).length;
  const scrollTo = (id: string) => {
    const element = container.current?.querySelector(`[data-graph-id="${CSS.escape(id)}"]`);
    element?.scrollIntoView({ block: 'center' });
  };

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
        {empty ? <EmptyOutput icon="no-data-graph" title="NO SCALAR DATA" /> : null}
        {noneSelected ? <EmptyOutput icon="no-data-graph" title="NO DATA TO SHOW"><div className="sub-title">Select metrics to show</div></EmptyOutput> : null}
        {groups.map((group) => (
          <GraphGroup key={group.metric} title={group.metric} counter={settings.groupBy === 'none' ? ` (${group.plots.length} of ${totalFor(group.metric)} plots)` : undefined} onEmbed={() => showToast('Embed code copied to clipboard')}>
            {group.plots.map((plot) => (
              <div key={plot.id} className="single-graph-container" data-graph-id={plot.id}>
                <PlotlyChart
                  data={scalarTraces(plot.series, settings, colors, plot.multiVariant)}
                  layout={baseLayout(plot.title, X_LABEL[settings.xAxisType])}
                  highlighted={highlighted}
                />
              </div>
            ))}
          </GraphGroup>
        ))}
        {summaryPlots.length ? (
          <GraphGroup title=" Summary" counter={` (${summaryPlots.length} of ${summaryPlots.length} plots)`}>
            {summaryPlots.map((plot) => (
              <div key={plot.id} className="single-graph-container" data-graph-id={plot.id}>
                <PlotlyChart data={plot.data} layout={{ ...baseLayout(plot.title, ''), barmode: 'group' }} highlighted={highlighted} />
              </div>
            ))}
          </GraphGroup>
        ) : null}
      </div>
    </div>
  );
}
