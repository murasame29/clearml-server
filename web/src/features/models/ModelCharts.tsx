import { useEffect, useMemo, useRef, useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import Plotly from 'plotly.js-dist-min';
import { api } from '../../lib/api';
import { Checkbox, Icon, Spinner } from './widgets';

type Series = { x: (number | string)[]; y: number[]; name?: string; x_axis_label?: string };
type Scalars = Record<string, Record<string, Series>>;
type PlotEvent = { metric: string; variant: string; iter?: number; plot_str?: string; type?: string; timestamp?: number };

const COLORS = ['#5aa3d6', '#e68a3c', '#5cb85c', '#c4547e', '#8c6bc8', '#c9b13b', '#2f9e9e', '#d9534f', '#7a8b99', '#9c7f5b'];

function cssVar(name: string, fallback: string) {
  return getComputedStyle(document.documentElement).getPropertyValue(name).trim() || fallback;
}

export function PlotlyChart({ data, layout, height = 360, className = '' }: { data: unknown[]; layout?: Record<string, unknown>; height?: number; className?: string }) {
  const ref = useRef<HTMLDivElement>(null);
  useEffect(() => {
    const el = ref.current;
    if (!el) return undefined;
    const fg = cssVar('--color-on-surface', '#1a1c1e');
    const merged = {
      autosize: true,
      height,
      margin: { l: 55, r: 20, t: 40, b: 40 },
      paper_bgcolor: 'rgba(0,0,0,0)',
      plot_bgcolor: 'rgba(0,0,0,0)',
      font: { color: fg, family: 'Heebo, sans-serif', size: 12 },
      legend: { orientation: 'h', y: -0.25 },
      ...layout,
    };
    void Plotly.react(el, data as Plotly.Data[], merged as Partial<Plotly.Layout>, { displaylogo: false, responsive: true });
    const observer = new ResizeObserver(() => { if (el.offsetParent) Plotly.Plots.resize(el); });
    observer.observe(el);
    return () => { observer.disconnect(); };
  }, [data, layout, height]);
  useEffect(() => () => { if (ref.current) Plotly.purge(ref.current); }, []);
  return <div ref={ref} className={`mdl-plotly ${className}`} style={{ height }} />;
}

function smooth(y: number[], weight: number) {
  if (weight <= 0) return y;
  let last = y[0];
  return y.map((v, i) => { if (i === 0) return v; last = last * weight + (1 - weight) * v; return last; });
}

function MetricFilter({ items, hidden, onChange, search, onSearch, onSelect }: { items: Record<string, string[]>; hidden: Set<string>; onChange: (hidden: Set<string>) => void; search: string; onSearch: (s: string) => void; onSelect: (metric: string) => void }) {
  const toggleVariant = (metric: string, variant: string) => {
    const next = new Set(hidden);
    const key = `${metric}${variant}`;
    if (next.has(key)) next.delete(key); else next.add(key);
    onChange(next);
  };
  const toggleMetric = (metric: string, variants: string[]) => {
    const next = new Set(hidden);
    const allVisible = variants.every((v) => !next.has(`${metric}${v}`));
    variants.forEach((v) => (allVisible ? next.add(`${metric}${v}`) : next.delete(`${metric}${v}`)));
    onChange(next);
  };
  const q = search.toLowerCase();
  return (
    <div className="mdl-metric-filter">
      <div className="mdl-filter-menu__search"><input className="mdl-input" placeholder="Find metrics" value={search} onChange={(e) => onSearch(e.target.value)} /><Icon name="al-ico-search" /></div>
      <div className="mdl-metric-filter__list">
        {Object.entries(items).filter(([m, vs]) => m.toLowerCase().includes(q) || vs.some((v) => v.toLowerCase().includes(q))).map(([metric, variants]) => (
          <div key={metric}>
            <div className="mdl-metric-filter__group" onClick={() => onSelect(metric)}>
              <Checkbox checked={variants.every((v) => !hidden.has(`${metric}${v}`))} indeterminate={variants.some((v) => hidden.has(`${metric}${v}`)) && variants.some((v) => !hidden.has(`${metric}${v}`))} onChange={() => toggleMetric(metric, variants)} />
              <span className="ellipsis" title={metric}>{metric}</span>
            </div>
            {variants.filter((v) => v.toLowerCase().includes(q) || metric.toLowerCase().includes(q)).map((variant) => (
              <div className="mdl-metric-filter__item" key={variant}>
                <Checkbox checked={!hidden.has(`${metric}${variant}`)} onChange={() => toggleVariant(metric, variant)} />
                <span className="ellipsis" title={variant}>{variant}</span>
              </div>
            ))}
          </div>
        ))}
      </div>
    </div>
  );
}

export function ScalarsView({ modelId, minimized, refreshKey }: { modelId: string; minimized: boolean; refreshKey?: number }) {
  const [xAxis, setXAxis] = useState<'iter' | 'timestamp' | 'iso_time'>('iter');
  const [weight, setWeight] = useState(0);
  const [groupBy, setGroupBy] = useState<'metric' | 'none'>('metric');
  const [showOrigin, setShowOrigin] = useState(true);
  const [tableView, setTableView] = useState(false);
  const [hidden, setHidden] = useState<Set<string>>(new Set());
  const [search, setSearch] = useState('');
  const [drawer, setDrawer] = useState(!minimized);
  const [settings, setSettings] = useState(false);
  const query = useQuery({
    queryKey: ['model-scalars', modelId, xAxis, refreshKey],
    queryFn: () => api<Scalars>('events.scalar_metrics_iter_histogram', { task: modelId, key: xAxis === 'iso_time' ? 'timestamp' : xAxis, model_events: true }),
  });
  useEffect(() => { setHidden(new Set()); setSearch(''); }, [modelId]);
  const scalars = query.data ?? {};
  const items = useMemo(() => Object.fromEntries(Object.entries(scalars).sort(([a], [b]) => a.localeCompare(b)).map(([m, vs]) => [m, Object.keys(vs).sort()])), [scalars]);
  const charts = useMemo(() => {
    const out: { key: string; title: string; data: unknown[]; xTitle: string }[] = [];
    const xTitle = xAxis === 'iter' ? 'Iterations' : xAxis === 'timestamp' ? 'Time from start' : 'Wall time';
    const trace = (s: Series, idx: number, label: string) => {
      const x = xAxis === 'timestamp' ? s.x.map((v) => ((v as number) - (s.x[0] as number)) / 3600000) : xAxis === 'iso_time' ? s.x.map((v) => new Date(v as number)) : s.x;
      const color = COLORS[idx % COLORS.length];
      const base = { x, type: 'scatter', mode: 'lines', name: label, line: { color, width: 1 }, hovertemplate: `${label}<br>%{y:.4g}<extra></extra>` };
      if (weight > 0) {
        return [
          ...(showOrigin ? [{ ...base, name: `${label} (orig)`, line: { color, width: 1 }, opacity: 0.3, y: s.y, showlegend: false }] : []),
          { ...base, y: smooth(s.y, weight), line: { color, width: 2 } },
        ];
      }
      return [{ ...base, y: s.y }];
    };
    Object.entries(scalars).sort(([a], [b]) => a.localeCompare(b)).forEach(([metric, variants]) => {
      const visible = Object.entries(variants).filter(([v]) => !hidden.has(`${metric}${v}`)).sort(([a], [b]) => a.localeCompare(b));
      if (!visible.length) return;
      if (groupBy === 'metric') {
        out.push({ key: metric, title: metric, xTitle, data: visible.flatMap(([v, s], i) => trace(s, i, v)) });
      } else {
        visible.forEach(([v, s], i) => out.push({ key: `${metric}/${v}`, title: `${metric} / ${v}`, xTitle, data: trace(s, i, v) }));
      }
    });
    return out;
  }, [scalars, hidden, xAxis, weight, groupBy, showOrigin]);

  const tableRows = useMemo(() => Object.entries(scalars).flatMap(([metric, variants]) => Object.entries(variants).filter(([v]) => !hidden.has(`${metric}${v}`)).map(([variant, s]) => {
    const y = s.y.filter((v) => Number.isFinite(v));
    return { metric, variant, last: s.y[s.y.length - 1], min: y.length ? Math.min(...y) : NaN, max: y.length ? Math.max(...y) : NaN };
  })), [scalars, hidden]);

  if (query.isLoading) return <Spinner />;
  const empty = Object.keys(scalars).length === 0;
  return (
    <div className={`mdl-charts${drawer ? ' with-drawer' : ''}`}>
      <div className="mdl-charts__toolbar">
        <button className="mdl-icon-btn" title="Toggle Graphs" data-id="eyeIcon" onClick={() => setDrawer((v) => !v)}><Icon name="al-ico-eye-outline" /></button>
        <button className="mdl-icon-btn" title={tableView ? 'Graphs' : 'Metric values'} data-id="metricValuesView" onClick={() => setTableView((v) => !v)}><Icon name={tableView ? 'al-ico-charts-view' : 'al-ico-table-view'} /></button>
        {!tableView ? <button className={`mdl-icon-btn${settings ? ' active' : ''}`} title="Settings" data-id="scalar settings" onClick={() => setSettings((v) => !v)}><Icon name="al-ico-tune" /></button> : null}
      </div>
      {settings && !tableView ? (
        <div className="mdl-graph-settings">
          <label>Smoothness <input type="range" min={0} max={0.99} step={0.01} value={weight} onChange={(e) => setWeight(Number(e.target.value))} /> <span>{weight.toFixed(2)}</span></label>
          <label>X-Axis
            <select className="mdl-select" value={xAxis} onChange={(e) => setXAxis(e.target.value as typeof xAxis)}>
              <option value="iter">Iterations</option><option value="timestamp">Time from start</option><option value="iso_time">Wall time</option>
            </select>
          </label>
          <label>Group by
            <select className="mdl-select" value={groupBy} onChange={(e) => setGroupBy(e.target.value as typeof groupBy)}>
              <option value="metric">Metric</option><option value="none">None</option>
            </select>
          </label>
          <label className="row"><Checkbox checked={showOrigin} onChange={setShowOrigin} /> Show original</label>
        </div>
      ) : null}
      <div className="mdl-charts__main">
        {drawer ? (
          <aside className="mdl-charts__drawer">
            <MetricFilter items={items} hidden={hidden} onChange={setHidden} search={search} onSearch={setSearch} onSelect={(m) => document.getElementById(`mdl-chart-${modelId}-${m}`)?.scrollIntoView({ behavior: 'smooth' })} />
          </aside>
        ) : null}
        <div className="mdl-charts__content">
          {empty ? <div className="mdl-no-data"><Icon name="al-ico-no-data-graph" size="lg" /><div>NO SCALAR DATA</div></div> : tableView ? (
            <table className="mdl-values-table">
              <thead><tr><th>METRIC</th><th>VARIANT</th><th>LAST</th><th>MIN</th><th>MAX</th></tr></thead>
              <tbody>{tableRows.map((r) => <tr key={`${r.metric}/${r.variant}`}><td>{r.metric}</td><td>{r.variant}</td><td>{r.last}</td><td>{r.min}</td><td>{r.max}</td></tr>)}</tbody>
            </table>
          ) : charts.map((c) => (
            <div className="mdl-chart-card" key={c.key} id={`mdl-chart-${modelId}-${c.key}`}>
              <div className="mdl-chart-card__title">{c.title}</div>
              <PlotlyChart data={c.data} layout={{ xaxis: { title: { text: c.xTitle } }, showlegend: true }} height={320} />
            </div>
          ))}
        </div>
      </div>
    </div>
  );
}

export function PlotsView({ modelId, minimized, refreshKey }: { modelId: string; minimized: boolean; refreshKey?: number }) {
  const [hidden, setHidden] = useState<Set<string>>(new Set());
  const [search, setSearch] = useState('');
  const [drawer, setDrawer] = useState(!minimized);
  const query = useQuery({
    queryKey: ['model-plots', modelId, refreshKey],
    queryFn: async () => {
      const all: PlotEvent[] = [];
      let scroll: string | undefined;
      for (let i = 0; i < 20; i += 1) {
        const res: { plots?: PlotEvent[]; total?: number; scroll_id?: string } = await api('events.get_task_plots', scroll ? { task: modelId, iters: 1, scroll_id: scroll } : { task: modelId, model_events: true, iters: 1 });
        all.push(...(res.plots ?? []));
        scroll = res.scroll_id;
        if (!res.plots?.length || all.length >= (res.total ?? 0)) break;
      }
      return all;
    },
  });
  useEffect(() => { setHidden(new Set()); setSearch(''); }, [modelId]);
  const plots = useMemo(() => query.data ?? [], [query.data]);
  const items = useMemo(() => {
    const out: Record<string, string[]> = {};
    plots.forEach((p) => { (out[p.metric] ??= []); if (!out[p.metric].includes(p.variant)) out[p.metric].push(p.variant); });
    return Object.fromEntries(Object.entries(out).sort(([a], [b]) => a.localeCompare(b)));
  }, [plots]);
  const parsed = useMemo(() => plots.filter((p) => !hidden.has(`${p.metric}${p.variant}`)).sort((a, b) => a.metric.localeCompare(b.metric) || a.variant.localeCompare(b.variant)).map((p) => {
    let frame: { data?: unknown[]; layout?: Record<string, unknown> } = {};
    try { frame = JSON.parse(p.plot_str ?? '{}'); } catch { frame = {}; }
    return { key: `${p.metric}/${p.variant}/${p.iter}`, p, frame };
  }), [plots, hidden]);
  if (query.isLoading) return <Spinner />;
  return (
    <div className={`mdl-charts${drawer ? ' with-drawer' : ''}`}>
      <div className="mdl-charts__toolbar"><button className="mdl-icon-btn" title="Toggle Graphs" data-id="eyeIcon" onClick={() => setDrawer((v) => !v)}><Icon name="al-ico-eye-outline" /></button></div>
      <div className="mdl-charts__main">
        {drawer ? <aside className="mdl-charts__drawer"><MetricFilter items={items} hidden={hidden} onChange={setHidden} search={search} onSearch={setSearch} onSelect={(m) => document.getElementById(`mdl-plot-${modelId}-${m}`)?.scrollIntoView({ behavior: 'smooth' })} /></aside> : null}
        <div className="mdl-charts__content">
          {plots.length === 0 ? <div className="mdl-no-data"><Icon name="al-ico-no-data-graph" size="lg" /><div>NO PLOT DATA</div></div> : parsed.map(({ key, p, frame }) => (
            <div className="mdl-chart-card" key={key} id={`mdl-plot-${modelId}-${p.metric}`}>
              <div className="mdl-chart-card__title">{p.metric} / {p.variant}{p.iter !== undefined ? <span className="mdl-chart-card__iter"> Iteration {p.iter}</span> : null}</div>
              <PlotlyChart data={frame.data ?? []} layout={{ ...(frame.layout ?? {}), title: undefined }} height={360} />
            </div>
          ))}
        </div>
      </div>
    </div>
  );
}
