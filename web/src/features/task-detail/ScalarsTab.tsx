import { useEffect, useMemo, useRef, useState } from 'react';
import { createPortal } from 'react-dom';
import { useQuery } from '@tanstack/react-query';
import type Plotly from 'plotly.js-dist-min';
import { api } from '../../lib/api';
import { Icon, IconButton } from './widgets';
import { themedLayout } from './plotTheme';
import type { TaskFull } from './api';
import { useTaskDetailContext } from './context';
import { GraphChart } from '../graphs/GraphChart';
import { GraphViewer, viewerTitle, type ViewerScalarSettings, type ViewerSpec } from '../graphs/GraphViewer';
import { copyEmbedCode, type EmbedConf } from '../graphs/embed';
import { seriesColor, useTraceColors } from './traceColors';
import { legendToTitle } from './plotGroups';
import './scalars.css';
import { containsTarget } from '../../lib/dom';
import { parseJson, isRecord, optionOf } from '../../lib/json';

type Histogram = Record<string, Record<string, { name: string; x: number[]; y: number[] }>>;
type XAxis = 'iter' | 'timestamp' | 'iso_time';
type SmoothType = 'exponential' | 'runningAverage' | 'gaussian' | 'any';
type GroupBy = 'metric' | 'none';

type Settings = {
  smoothType: SmoothType;
  weight: number;
  sigma: number;
  xAxis: XAxis;
  groupBy: GroupBy;
  showOriginals: boolean;
};

const DEFAULTS: Settings = { smoothType: 'exponential', weight: 0, sigma: 2, xAxis: 'iter', groupBy: 'metric', showOriginals: true };
const SETTINGS_KEY = 'clearml-react-scalar-settings';
const SMOOTH_LABELS: Record<SmoothType, string> = {
  exponential: 'Exp. Moving Average',
  runningAverage: 'Running Average',
  gaussian: 'Gaussian',
  any: 'No Smoothing',
};
const X_LABELS: Record<XAxis, string> = { iter: 'Iterations', timestamp: 'Time from start', iso_time: 'Wall time' };
const X_AXES: XAxis[] = ['iter', 'timestamp', 'iso_time'];
const SMOOTH_TYPES: SmoothType[] = ['exponential', 'runningAverage', 'gaussian', 'any'];

function loadSettings(): Settings {
  try {
    return { ...DEFAULTS, ...(parseJson<Partial<Settings>>(localStorage.getItem(SETTINGS_KEY) ?? '{}')) };
  } catch {
    return DEFAULTS;
  }
}

const isSeries = (value: unknown): value is { x: number[]; y: number[] } =>
  isRecord(value) && Array.isArray(value.x) && Array.isArray(value.y);
/** Checks the viewer's full-resolution data, which GraphViewer passes through untyped. */
const isScalarRows = (value: unknown): value is Record<string, { x: number[]; y: number[] }> =>
  isRecord(value) && Object.values(value).every(isSeries);

function gaussian(data: number[], sigma: number, size: number): number[] {
  const center = Math.floor(size / 2);
  const kernel = Array.from({ length: size }, (_, x) => Math.exp(-((x - center) ** 2) / (2 * sigma * sigma)));
  const sum = kernel.reduce((a, v) => a + v, 0);
  return data.map((_, i) => kernel.reduce((acc, k, j) => acc + data[Math.max(0, Math.min(data.length - 1, i + j - center))] * (k / sum), 0));
}

function smooth(y: number[], s: Settings): number[] {
  if (s.smoothType === 'exponential') {
    const scan = { last: 0 };
    return y.map((d, i) => {
      scan.last = scan.last * s.weight + (1 - s.weight) * d;
      return i === 0 ? d : scan.last / (s.weight < 1 ? 1 - s.weight ** (i + 1) : 1);
    });
  }
  if (s.smoothType === 'runningAverage' && y.length > 5) {
    return y.map((_, i) => {
      const window = y.slice(Math.max(0, i - s.weight + 1), i + 1);
      return window.reduce((a, v) => a + v, 0) / window.length;
    });
  }
  if (s.smoothType === 'gaussian' && y.length > 5) return gaussian(y, s.sigma, s.weight);
  return y;
}

const defaultWeight = (type: SmoothType) => (type === 'exponential' ? 0 : type === 'gaussian' ? 5 : type === 'runningAverage' ? 5 : 0);

function timeUnit(spanMs: number) {
  if (spanMs > 3600_000 * 2) return { time: 3600_000, str: 'Hours' };
  if (spanMs > 60_000 * 2) return { time: 60_000, str: 'Minutes' };
  return { time: 1000, str: 'Seconds' };
}

type Trace = { name: string; variant: string; x: number[]; y: number[] };
type ChartSpec = { id: string; metric: string; title: string; traces: Trace[] };

/** Builds one scalar chart from histogram data and the chart settings. */
export function buildChart(spec: ChartSpec, settings: Settings, minimized: boolean, colorFor: (name: string) => string = seriesColor): { data: Plotly.Data[]; layout: Partial<Plotly.Layout> } {
  const xAxisOf = (): { xTitle: string; allX: (number | string)[][] } => {
    if (settings.xAxis === 'timestamp') {
      const span = Math.max(...spec.traces.map((t) => (t.x.length ? t.x[t.x.length - 1] - t.x[0] : 0)));
      const unit = timeUnit(span);
      return { xTitle: `${unit.str} From Start`, allX: spec.traces.map((t) => t.x.map((v) => (v - t.x[0]) / unit.time)) };
    }
    if (settings.xAxis === 'iso_time') {
      return { xTitle: 'Wall Time', allX: spec.traces.map((t) => t.x.map((v) => new Date(v).toISOString().replace('T', ' ').slice(0, 19))) };
    }
    return { xTitle: 'Iterations', allX: spec.traces.map((t) => t.x) };
  };
  const { xTitle, allX } = xAxisOf();
  const smoothed = settings.smoothType !== 'any' && settings.weight > 0;
  const data = spec.traces.flatMap((trace, index): Plotly.Data[] => {
    const color = colorFor(trace.name);
    const x = allX[index];
    // Without smoothing there is no mode, like the official traces: Plotly then adds markers to series with fewer than 20 points.
    if (!smoothed) return [{ x, y: trace.y, name: trace.name, type: 'scatter', marker: { color }, line: { width: 1, color } }];
    const smoothedTrace: Plotly.Data = { x, y: smooth(trace.y, settings), name: trace.name, type: 'scatter', mode: 'lines', legendgroup: trace.name, line: { width: 1, color } };
    if (!settings.showOriginals) return [smoothedTrace];
    const original: Plotly.Data = {
      x, y: trace.y, name: trace.name, type: 'scatter', mode: 'lines', showlegend: false, hoverinfo: 'skip', legendgroup: trace.name,
      line: { width: 1, color: color.replace('rgb', 'rgba').replace(')', ', 0.25)') },
    };
    return [original, smoothedTrace];
  });
  const layout = themedLayout({
    hovermode: 'x',
    title: { text: spec.title, font: { size: 17 } },
    xaxis: { title: { text: xTitle }, showspikes: true, spikemode: 'across', spikesnap: 'cursor', spikethickness: 1, spikedash: 'solid', spikecolor: '#000000FF' },
    yaxis: {},
    legend: { orientation: 'h', x: 0, y: -0.2, xanchor: 'left', yanchor: 'top', bgcolor: 'transparent', font: { size: 12, family: 'sans-serif' } },
    margin: { l: 70, r: 50, t: 80, b: 90, pad: 0 },
    showlegend: true,
    uirevision: minimized ? 'min' : 'max',
  });
  return { data, layout };
}

type RawScalars = { variants?: Record<string, Record<string, number[]>>; total?: number; returned?: number; scroll_id?: string };

/** Full resolution points for the scalar viewer (events.scalar_metrics_iter_raw, paged). */
async function loadFullScalars(task: string, metric: string, xAxis: XAxis): Promise<Record<string, { x: number[]; y: number[] }>> {
  const key = xAxis === 'iter' ? 'iter' : 'timestamp';
  type Rows = Record<string, { x: number[]; y: number[] }>;
  const fetchPage = async (page: number, scrollId: string | undefined, received: number, rows: Rows): Promise<Rows> => {
    const res = await api<RawScalars>('events.scalar_metrics_iter_raw', { task, metric: { metric }, key, count_total: true, batch_size: 200000, ...(scrollId ? { scroll_id: scrollId } : {}) });
    const merged = Object.entries(res.variants ?? {}).reduce<Rows>((acc, [variant, values]) => {
      const row = acc[variant] ?? { x: [], y: [] };
      return { ...acc, [variant]: { x: [...row.x, ...(values[key] ?? [])], y: [...row.y, ...(values.y ?? [])] } };
    }, rows);
    const total = received + (res.returned ?? 0);
    return !res.returned || total >= (res.total ?? 0) || page + 1 >= 50 ? merged : fetchPage(page + 1, res.scroll_id, total, merged);
  };
  return fetchPage(0, undefined, 0, {});
}

function SelectField<T extends string>({ value, options, onChange, testId, className = '' }: { value: T; options: { value: T; label: string }[]; onChange: (value: T) => void; testId?: string; className?: string }) {
  return (
    <select className={`sc-select ${className}`} value={value} onChange={(event) => onChange(optionOf(options.map((option) => option.value), event.target.value, value))} data-id={testId}>
      {options.map((option) => <option key={option.value} value={option.value}>{option.label}</option>)}
    </select>
  );
}

/** Official graph-settings-bar (vertical layout in the side panel and the settings menu). */
function SettingsBar({ settings, onChange, vertical }: { settings: Settings; onChange: (next: Partial<Settings>) => void; vertical?: boolean }) {
  const range = settings.smoothType === 'exponential' ? { min: 0, max: 0.999, step: 0.001, label: 'Alpha' }
    : settings.smoothType === 'runningAverage' ? { min: 3, max: 35, step: 2, label: 'Window size' }
      : { min: 3, max: 15, step: 2, label: 'Kernel' };
  return (
    <div className={`sc-settings ${vertical ? 'sc-settings--vertical' : ''}`} data-id="scalarSettings">
      <div className="sc-field">
        <span className="sc-label" data-id="GroupBytext">Group by</span>
        <SelectField value={settings.groupBy} testId="GroupByField" onChange={(groupBy) => onChange({ groupBy })} options={[{ value: 'metric', label: 'Metric' }, { value: 'none', label: 'None' }]} />
      </div>
      <div className="sc-field">
        <span className="sc-label" data-id="HorizontalAxisText">Horizontal Axis</span>
        <SelectField value={settings.xAxis} testId="HorizontalAxisField" onChange={(xAxis) => onChange({ xAxis })} options={X_AXES.map((value) => ({ value, label: X_LABELS[value] }))} />
      </div>
      <div className="sc-field sc-divider">
        <span className="sc-label" data-id="SmoothingText">Smoothing</span>
        <SelectField
          value={settings.smoothType}
          testId="SmoothingInputField"
          onChange={(smoothType) => onChange({ smoothType, weight: defaultWeight(smoothType) })}
          options={SMOOTH_TYPES.map((value) => ({ value, label: SMOOTH_LABELS[value] }))}
        />
      </div>
      {settings.smoothType !== 'any' ? (
        <>
          <div className="sc-field">
            <div className="sc-spacer" />
            <span className="sc-label sc-smoothing-label">{range.label}</span>
            <div className="sc-slider">
              <input type="range" min={range.min} max={range.max} step={range.step} value={settings.weight} onChange={(event) => onChange({ weight: Number(event.target.value) })} />
              <div className="sc-weight">{settings.weight}</div>
            </div>
          </div>
          {settings.smoothType === 'gaussian' ? (
            <div className="sc-field">
              <div className="sc-spacer" />
              <span className="sc-label sc-smoothing-label">Sigma</span>
              <div className="sc-slider">
                <input type="range" min={0.5} max={3} step={0.1} value={settings.sigma} onChange={(event) => onChange({ sigma: Number(event.target.value) })} />
                <div className="sc-weight">{settings.sigma}</div>
              </div>
            </div>
          ) : null}
          <label className="sc-toggle-field">
            <span>Show Originals</span>
            <span className="sc-toggle">
              <input type="checkbox" checked={settings.showOriginals} onChange={(event) => onChange({ showOriginals: event.target.checked })} />
              <span className="sc-toggle__track"><span className="sc-toggle__thumb"><i className="al-icon al-ico-success" /></span></span>
            </span>
          </label>
        </>
      ) : null}
    </div>
  );
}

function MetricValuesTable({ task }: { task: TaskFull }) {
  const lastMetrics = task.last_metrics ?? {};
  const rows = Object.values(lastMetrics).flatMap((variants) => Object.values(variants)).sort((a, b) => `${a.metric}${a.variant}`.localeCompare(`${b.metric}${b.variant}`));
  if (!rows.length) return <div className="td-no-output"><Icon name="no-data-table" className="td-xxl" /><h4>NO METRIC DATA</h4></div>;
  return (
    <div className="td-metric-table">
      <table>
        <thead><tr><th>METRIC</th><th>VARIANT</th><th>LAST</th><th>MIN</th><th>MAX</th></tr></thead>
        <tbody>
          {rows.map((row) => (
            <tr key={`${row.metric}/${row.variant}`}><td>{row.metric}</td><td>{row.variant}</td><td>{row.value}</td><td>{row.min_value}</td><td>{row.max_value}</td></tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}

/** Task scalars tab. */
export function ScalarsTab({ task, refreshKey }: { task: TaskFull; refreshKey: number }) {
  const { minimized, navExtra } = useTaskDetailContext();
  const [settings, setSettings] = useState<Settings>(loadSettings);
  const { colorFor, openPicker, picker } = useTraceColors();
  const [tableView, setTableView] = useState(false);
  const [settingsOpen, setSettingsOpen] = useState(false);
  const [drawerOpen, setDrawerOpen] = useState(false);
  const [hidden, setHidden] = useState<Set<string>>(new Set());
  const [search, setSearch] = useState('');
  const [collapsed, setCollapsed] = useState<Set<string>>(new Set());
  const menuRef = useRef<HTMLDivElement>(null);
  const [viewer, setViewer] = useState<ViewerSpec | null>(null);
  const update = (next: Partial<Settings>) => setSettings((current) => {
    const merged = { ...current, ...next };
    localStorage.setItem(SETTINGS_KEY, JSON.stringify(merged));
    return merged;
  });

  const apiKey = settings.xAxis === 'iso_time' ? 'timestamp' : settings.xAxis;
  const query = useQuery({
    queryKey: ['task-scalars', task.id, apiKey, refreshKey],
    queryFn: () => api<Histogram>('events.scalar_metrics_iter_histogram', { task: task.id, key: apiKey }),
  });

  useEffect(() => {
    if (!settingsOpen) return undefined;
    const close = (event: MouseEvent) => { if (!containsTarget(menuRef.current, event.target)) setSettingsOpen(false); };
    document.addEventListener('mousedown', close);
    return () => document.removeEventListener('mousedown', close);
  }, [settingsOpen]);

  const metrics = useMemo(() => Object.keys(query.data ?? {}).sort((a, b) => Number(a.startsWith(':')) - Number(b.startsWith(':')) || a.localeCompare(b)), [query.data]);
  const charts = useMemo(() => {
    const result: Record<string, ChartSpec[]> = {};
    for (const metric of metrics) {
      const variants = Object.entries(query.data?.[metric] ?? {}).sort((a, b) => (a[0] > b[0] ? 1 : -1));
      if (settings.groupBy === 'none') {
        result[metric] = variants.map(([variant, trace]) => ({ id: `${metric}/${variant}`, metric, title: variant, traces: [{ name: trace.name || variant, variant, x: trace.x, y: trace.y }] }));
      } else {
        result[metric] = [{ id: metric, metric, title: metric, traces: variants.map(([variant, trace]) => ({ name: trace.name || variant, variant, x: trace.x, y: trace.y })) }];
      }
    }
    return result;
  }, [metrics, query.data, settings.groupBy]);


  const embed = (metric: string, variants: string[], group = false) => {
    const conf: EmbedConf = { type: 'scalar', objects: [task.id], objectType: 'task', metrics: [metric], variants, xaxis: settings.xAxis, ...(group ? { group: true, seriesName: variants.map(() => undefined) } : {}) };
    void copyEmbedCode(conf);
  };
  const openViewer = (spec: ChartSpec) => {
    const toSettings = (viewerSettings: ViewerScalarSettings): Settings => ({ ...settings, smoothType: viewerSettings.smoothType, weight: viewerSettings.weight, sigma: viewerSettings.sigma, xAxis: viewerSettings.xAxis, showOriginals: viewerSettings.showOriginals });
    setViewer({
      kind: 'scalar',
      title: viewerTitle(spec.metric, spec.title, settings.groupBy === 'none' ? spec.traces[0]?.variant : undefined, spec.traces.map((trace) => trace.variant)),
      exportName: spec.title,
      initial: { xAxis: settings.xAxis, smoothType: settings.smoothType, weight: settings.weight, sigma: settings.sigma, showOriginals: settings.showOriginals },
      onEmbed: () => embed(spec.metric, spec.traces.map((trace) => trace.variant)),
      loadFull: (xAxis) => loadFullScalars(task.id, spec.metric, xAxis),
      render: (viewerSettings, full) => {
        const rows = isScalarRows(full) ? full : null;
        const traces = spec.traces.map((trace) => (rows?.[trace.variant] ? { ...trace, x: rows[trace.variant].x, y: rows[trace.variant].y } : trace));
        return buildChart({ ...spec, traces }, toSettings(viewerSettings), false);
      },
    });
  };
  const built_ = useMemo(() => {
    const result: Record<string, ReturnType<typeof buildChart>> = {};
    Object.values(charts).flat().forEach((spec) => {
      const built = buildChart(spec, settings, minimized, (name) => colorFor(name));
      const toTitle = legendToTitle(built.data, { title: { text: spec.title } });
      result[spec.id] = toTitle ? { ...built, layout: { ...built.layout, showlegend: false } } : built;
    });
    return result;
  }, [charts, settings, minimized, colorFor]);
  const visibleMetrics = metrics.filter((metric) => !hidden.has(metric));
  const toolbar = navExtra ? createPortal(
    <div className="td-scalar-buttons">
      <IconButton icon={tableView ? 'charts-view' : 'table-view'} title={tableView ? 'Graphs' : 'Metric values'} onClick={() => setTableView((v) => !v)} />
      {!tableView && minimized ? (
        <div className="td-popover-host" ref={menuRef}>
          <IconButton icon="tune" title="Settings" className={settingsOpen ? 'is-open' : ''} onClick={() => setSettingsOpen((v) => !v)} dataId="scalar settings" />
          {settingsOpen ? <div className="td-popover td-popover--settings"><SettingsBar settings={settings} onChange={update} vertical /></div> : null}
        </div>
      ) : null}
    </div>,
    navExtra,
  ) : null;

  if (query.isLoading) return <><div className="td-loading">Loading…</div>{toolbar}</>;
  if (tableView) return <>{toolbar}<MetricValuesTable task={task} /></>;
  const wide = !minimized;
  const listed = metrics.filter((metric) => metric.toLowerCase().includes(search.toLowerCase()));

  return (
    <div className={`td-scalars ${wide ? 'td-scalars--max' : ''}`}>
      {toolbar}
      {picker}
      {viewer ? <GraphViewer spec={viewer} onClose={() => setViewer(null)} /> : null}
      {wide || drawerOpen ? (
        <aside className={`td-scalars__drawer ${wide ? 'td-scalars__drawer--side' : ''}`}>
          {wide ? <SettingsBar settings={settings} onChange={update} vertical /> : null}
          <div className="td-find"><input placeholder="Find scalars" value={search} onChange={(event) => setSearch(event.target.value)} /><Icon name="search" /></div>
          <button type="button" className="td-link-btn" onClick={() => setHidden(hidden.size >= metrics.length ? new Set() : new Set(metrics))}>{hidden.size >= metrics.length ? 'Show all' : 'Hide all'}</button>
          <div className="td-scalars__list">
            {listed.map((metric) => (
              <div key={metric} className="td-check-row">
                <span className="td-ellipsis" title={metric}>{metric}</span>
                <IconButton icon={hidden.has(metric) ? 'hide' : 'eye-outline'} title={hidden.has(metric) ? 'Show' : 'Hide'} className="td-icon-btn--sm" onClick={() => setHidden((current) => {
                  const next = new Set(current);
                  if (next.has(metric)) next.delete(metric); else next.add(metric);
                  return next;
                })} />
              </div>
            ))}
          </div>
          {!wide ? <IconButton icon="dialog-x" className="td-scalars__drawer-close" title="Close" onClick={() => setDrawerOpen(false)} dataId="closeToggleGraph" /> : null}
        </aside>
      ) : null}
      <div className="td-scalars__graphs">
        {!wide ? (
          <button type="button" className="td-btn td-btn--flat td-btn--icon td-eye" title="Toggle Graphs" data-id="eyeIcon" onClick={() => setDrawerOpen(true)}>
            <Icon name="eye-outline" />
          </button>
        ) : null}
        {!metrics.length ? (
          <div className="td-no-output"><Icon name="no-data-graph" className="td-xxl" /><h4>NO CHART DATA</h4></div>
        ) : !visibleMetrics.length ? (
          <div className="td-no-output"><Icon name="no-data-graph" className="td-xxl" /><h4>ALL CHARTS ARE HIDDEN</h4></div>
        ) : (
          <div className={`td-metric-groups ${settings.groupBy === 'none' ? 'td-metric-groups--grouped' : ''}`}>
            {visibleMetrics.map((metric) => (
              <section key={metric} className="td-metric-group">
                {settings.groupBy === 'none' ? (
                  <button type="button" className="td-metric-group__header" onClick={() => setCollapsed((current) => {
                    const next = new Set(current);
                    if (next.has(metric)) next.delete(metric); else next.add(metric);
                    return next;
                  })}>
                    <span className="td-metric-group__title">{metric}</span>
                    <span className="td-metric-group__actions">
                      <span role="button" tabIndex={0} className="td-icon-btn" title="Copy group embed code" data-id="copyGroupEmbedCode" onClick={(event) => { event.stopPropagation(); embed(metric, (charts[metric] ?? []).flatMap((spec) => spec.traces.map((trace) => trace.variant)), true); }}><Icon name="code-square" /></span>
                      <Icon name="ico-chevron-down" className={collapsed.has(metric) ? 'is-collapsed' : ''} />
                    </span>
                  </button>
                ) : null}
                {!collapsed.has(metric) ? (
                  <div className={settings.groupBy === 'none' ? 'td-chart-grid' : 'td-chart-single'}>
                    {charts[metric]?.map((spec) => {
                      const built = built_[spec.id];
                      return (
                        <div className="td-chart" key={spec.id} data-id="scalarChart">
                          <GraphChart
                            data={built.data}
                            layout={built.layout}
                            height={450}
                            scalar
                            basic
                            title={spec.title}
                            titleColor={built.layout.showlegend === false ? colorFor(spec.traces[0].name) : null}
                            onTitleColor={(position) => openPicker(spec.traces[0].name, colorFor(spec.traces[0].name), position)}
                            onLegendColor={(index, position) => { const trace = spec.traces[Math.min(index, spec.traces.length - 1)]; openPicker(trace.name, colorFor(trace.name), position); }}
                            exportName={spec.title}
                            onEmbed={() => embed(spec.metric, spec.traces.map((trace) => trace.variant))}
                            onMaximize={() => openViewer(spec)}
                          />
                        </div>
                      );
                    })}
                  </div>
                ) : null}
              </section>
            ))}
          </div>
        )}
      </div>
    </div>
  );
}
