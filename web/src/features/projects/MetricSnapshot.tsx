import { useEffect, useMemo, useRef, useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import { useNavigate } from 'react-router-dom';
import Plotly from 'plotly.js-dist-min';
import type { PlotlyHTMLElement } from 'plotly.js-dist-min';
import { Button, Modal } from '../../components/ui';
import { api } from '../../lib/api';
import { routes } from '../../lib/routes';
import { parseJson, fieldOf } from '../../lib/json';
import { fireAndForget } from '../../lib/async';

export type MetricValueType = 'value' | 'min_value' | 'max_value';

export type MetricSelection = {
  metric: string;
  variant: string;
  metricHash: string;
  variantHash: string;
  valueType: MetricValueType;
};

const VALUE_TYPE_NAMES: Record<MetricValueType, string> = { value: '(Last)', max_value: '(Max)', min_value: '(Min)' };
const DELIMITER = '\u203A';
const storageKey = (projectId: string) => `clearml-react-project-overview-metric:${projectId}`;

/** Reads the metric shown on the project cards. */
export function loadMetricSelection(projectId: string): MetricSelection[] {
  try {
    const raw = parseJson<MetricSelection[] | MetricSelection | null>(localStorage.getItem(storageKey(projectId)) ?? 'null');
    if (!raw) return [];
    return Array.isArray(raw) ? raw : [raw];
  } catch {
    return [];
  }
}

/** Saves the metric shown on the project cards. */
export function saveMetricSelection(projectId: string, selection: MetricSelection[]) {
  if (selection.length === 0) localStorage.removeItem(storageKey(projectId));
  else localStorage.setItem(storageKey(projectId), JSON.stringify(selection));
}

const columnId = (selection: MetricSelection) => `last_metrics.${selection.metricHash}.${selection.variantHash}.${selection.valueType}`;
const columnHeader = (selection: MetricSelection) => `${selection.metric} ${DELIMITER} ${selection.variant} ${VALUE_TYPE_NAMES[selection.valueType]}`;

type MetricVariant = { metric: string; metric_hash: string; variant: string; variant_hash: string };

function MetricDialog({ projectId, initial, onClose }: { projectId: string; initial: MetricSelection[]; onClose: (selection?: MetricSelection[]) => void }) {
  const [selection, setSelection] = useState<MetricSelection[]>(initial);
  const [search, setSearch] = useState('');
  const [expanded, setExpanded] = useState<Record<string, boolean>>({});
  const variants = useQuery({
    queryKey: ['project-metric-variants', projectId],
    queryFn: async () => (await api<{ metrics: MetricVariant[] }>('projects.get_unique_metric_variants', { project: projectId, include_subprojects: true })).metrics ?? [],
  });
  const tree = useMemo(() => {
    const term = search.toLowerCase();
    const map = new Map<string, MetricVariant[]>();
    (variants.data ?? []).forEach((item) => {
      if (term && !`${item.metric} ${item.variant}`.toLowerCase().includes(term)) return;
      map.set(item.metric, [...(map.get(item.metric) ?? []), item]);
    });
    return [...map.entries()].sort(([a], [b]) => a.localeCompare(b));
  }, [variants.data, search]);

  const has = (item: MetricVariant, valueType: MetricValueType) => selection.some((entry) => entry.metricHash === item.metric_hash && entry.variantHash === item.variant_hash && entry.valueType === valueType);
  const toggle = (item: MetricVariant, valueType: MetricValueType, on: boolean) => {
    setSelection((current) => {
      const rest = current.filter((entry) => !(entry.metricHash === item.metric_hash && entry.variantHash === item.variant_hash && entry.valueType === valueType));
      return on ? [...rest, { metric: item.metric, variant: item.variant, metricHash: item.metric_hash, variantHash: item.variant_hash, valueType }] : rest;
    });
  };
  const variantChecked = (item: MetricVariant) => selection.some((entry) => entry.metricHash === item.metric_hash && entry.variantHash === item.variant_hash);
  const toggleVariant = (item: MetricVariant, on: boolean) => {
    if (on) toggle(item, 'value', true);
    else setSelection((current) => current.filter((entry) => !(entry.metricHash === item.metric_hash && entry.variantHash === item.variant_hash)));
  };

  return (
    <Modal title="METRIC SNAPSHOT" iconClass="al-ico-no-scatter-graph" width={760} onClose={() => onClose()}>
      <div className="pr-metric-layout">
        <div className="pr-metric-select">
          <input className="pr-input pr-input--thin" placeholder="Search metric" value={search} onChange={(event) => setSearch(event.target.value)} aria-label="Search metric" />
          <div className="pr-metric-tree">
            {variants.isLoading ? <div className="pr-scalars__empty">Loading…</div> : null}
            {!variants.isLoading && tree.length === 0 ? <div className="pr-scalars__empty">No data to show</div> : null}
            {tree.map(([metric, items]) => (
              <div key={metric}>
                <button type="button" className="pr-metric-title" onClick={() => setExpanded((current) => ({ ...current, [metric]: !current[metric] }))}>
                  <span className={`al-icon al-ico-caret-right${search || expanded[metric] ? ' pr-rot' : ''}`} />
                  <span className="ellipsis" title={metric}>{metric}</span>
                  {items.some(variantChecked) ? <span className="pr-has-selected" /> : null}
                </button>
                {search || expanded[metric] ? items.map((item) => (
                  <div className="pr-metric-variant" key={item.variant_hash}>
                    <label className="pr-scalars__row">
                      <input type="checkbox" checked={variantChecked(item)} onChange={(event) => toggleVariant(item, event.target.checked)} />
                      <span>{item.variant}</span>
                    </label>
                    {variantChecked(item) ? (
                      <div className="pr-metric-types">
                        {VALUE_TYPES.map(([type, label]) => (
                          <label key={type}><input type="checkbox" checked={has(item, type)} onChange={(event) => toggle(item, type, event.target.checked)} />{label}</label>
                        ))}
                      </div>
                    ) : null}
                  </div>
                )) : null}
              </div>
            ))}
          </div>
        </div>
        <div className="pr-metric-selected">
          <div className="pr-metric-selected__head"><a href="#clear" onClick={(event) => { event.preventDefault(); setSelection([]); }}>Clear all</a></div>
          {selection.map((entry) => (
            <div className="pr-metric-selected__row" data-id="selectedMetric" key={columnId(entry)}>
              <span className="ellipsis" title={columnHeader(entry)}>{columnHeader(entry)}</span>
              <button type="button" className="pr-icon-btn" aria-label="Remove metric" onClick={() => setSelection((current) => current.filter((item) => columnId(item) !== columnId(entry)))}>
                <span className="al-icon al-ico-dialog-x" />
              </button>
            </div>
          ))}
        </div>
      </div>
      <div className="pr-form__actions pr-form__actions--row">
        <Button variant="outlined" onClick={() => onClose()}>CANCEL</Button>
        <Button variant="primary" onClick={() => onClose(selection)}>APPLY</Button>
      </div>
    </Modal>
  );
}

type Point = { id: string; x: number; y: number; name: string; status: string; user: string; variant: string };

const STATUS_COLORS: Record<string, string> = {
  'Completed or Stopped': '#009aff',
  failed: '#ff001f',
  published: '#d3ff00',
  in_progress: '#14aa8c',
};
const VALUE_TYPES: Array<[MetricValueType, string]> = [['value', 'LAST'], ['min_value', 'MIN'], ['max_value', 'MAX']];
const PRESET_COLORS = ['#009aff', '#ff6f00', '#14aa8c', '#d3ff00', '#ff001f', '#b44cff', '#50e3c2'];

function getByPath(task: unknown, path: string): number | undefined {
  const value = path.split('.').reduce<unknown>((current, key) => (typeof current === 'object' && current !== null ? fieldOf(current, key) : undefined), task);
  return typeof value === 'number' ? value : undefined;
}

function ScatterPlot({ points, selection, onPointClick }: { points: Point[]; selection: MetricSelection[]; onPointClick: (id: string) => void }) {
  const ref = useRef<HTMLDivElement>(null);
  useEffect(() => {
    const el = ref.current;
    if (!el) return undefined;
    const grouped = new Map<string, Point[]>();
    points.forEach((point) => {
      const key = selection.length > 1 ? point.variant : ['stopped', 'completed'].includes(point.status) ? 'Completed or Stopped' : point.status;
      grouped.set(key, [...(grouped.get(key) ?? []), point]);
    });
    const traces = [...grouped.entries()].map(([group, items], index) => {
      const sel = selection.find((entry) => columnId(entry) === group);
      return {
        type: 'scatter' as const,
        mode: 'markers' as const,
        name: sel ? columnHeader(sel) : group,
        x: items.map((point) => new Date(point.x)),
        y: items.map((point) => point.y),
        customdata: items.map((point) => point.id),
        text: items.map((point) => `${point.name}<br>Created By ${point.user}, Finished ${new Date(point.x).toLocaleString()}`),
        hoverinfo: 'text' as const,
        marker: { size: 9, color: sel ? PRESET_COLORS[selection.indexOf(sel) % PRESET_COLORS.length] : STATUS_COLORS[group] ?? PRESET_COLORS[index % PRESET_COLORS.length] },
      };
    });
    const dark = document.documentElement.dataset.theme === 'dark';
    const font = { color: dark ? '#e3e2e6' : '#1a1c1e' };
    const drawn = Plotly.react(el, traces, {
      margin: { l: 56, r: 16, t: 8, b: 36 },
      paper_bgcolor: 'rgba(0,0,0,0)',
      plot_bgcolor: 'rgba(0,0,0,0)',
      font,
      showlegend: true,
      legend: { orientation: 'h', y: -0.2 },
      xaxis: { type: 'date', gridcolor: dark ? '#43474e' : '#e5e8f1' },
      yaxis: { gridcolor: dark ? '#43474e' : '#e5e8f1' },
    }, { displayModeBar: false, responsive: true });
    const scope: { disposed: boolean; plotted: PlotlyHTMLElement | null } = { disposed: false, plotted: null };
    fireAndForget(async () => {
      const plotted = await drawn;
      if (scope.disposed) return;
      scope.plotted = plotted;
      plotted.removeAllListeners('plotly_click');
      plotted.on('plotly_click', (data) => { const id = data.points[0]?.customdata; if (typeof id === 'string') onPointClick(id); });
    });
    return () => { scope.disposed = true; scope.plotted?.removeAllListeners('plotly_click'); };
  }, [points, selection, onPointClick]);
  useEffect(() => {
    const el = ref.current;
    return () => { if (el) Plotly.purge(el); };
  }, []);
  return <div ref={ref} className="pr-overview__chart" data-id="metricSnapshotChart" />;
}

/** Bar chart of a metric across a project's tasks. */
export function MetricSnapshot({ projectId }: { projectId: string }) {
  const navigate = useNavigate();
  const [selection, setSelection] = useState<MetricSelection[]>(() => loadMetricSelection(projectId));
  const [open, setOpen] = useState(() => loadMetricSelection(projectId).length > 0);
  const [dialog, setDialog] = useState(false);

  useEffect(() => { setSelection(loadMetricSelection(projectId)); }, [projectId]);

  const data = useQuery({
    queryKey: ['project-metric-snapshot', projectId, selection.map(columnId)],
    enabled: open && selection.length > 0,
    queryFn: async () => {
      const results = await Promise.all(selection.map(async (col) => {
        const id = columnId(col);
        const res = await api<{ tasks: Array<Record<string, unknown> & { id: string; name: string; status: string; started?: string; active_duration?: number; user?: { name?: string } }> }>('tasks.get_all_ex', {
          project: [projectId],
          only_fields: ['started', 'last_iteration', 'user.name', 'type', 'name', 'status', 'active_duration', id],
          status: ['-draft'],
          order_by: ['-started'],
          system_tags: ['-archived'],
          size: 1000,
        });
        return (res.tasks ?? []).map((task): Point => {
          const started = task.started ? new Date(task.started).getTime() : NaN;
          return {
            id: task.id,
            variant: id,
            y: getByPath(task, id) ?? 0,
            x: started + (task.active_duration ?? 0) * 1000,
            name: `${task.name} (${task.id.slice(0, 6)})`,
            status: task.status,
            user: task.user?.name ?? '',
          };
        });
      }));
      return results.flat().filter((point) => point.y > 0 && Number.isFinite(point.x));
    },
  });

  const label = selection.length === 1 ? columnHeader(selection[0]) : selection.length > 1 ? 'ADD METRICS' : 'Select Metric & Variant';

  return (
    <div className={`pr-overview__panel${open ? ' pr-overview__panel--open' : ''}`}>
      <button type="button" className="pr-overview__panel-header" aria-expanded={open} onClick={() => setOpen((value) => !value)}>
        <span>Metric Snapshot</span>
        <span className={`al-icon al-ico-ico-chevron-${open ? 'up' : 'down'}`} />
      </button>
      {open ? (
        <div className="pr-overview__panel-body">
          {selection.length > 0 ? (
            <>
              <div className="pr-overview__chart-header">
                <button type="button" className="pr-overview__metric-button" onClick={() => setDialog(true)} title={label.length > 30 ? label : undefined}>
                  <span className="al-icon al-ico-plus" /><span className="ellipsis">{label}</span>
                </button>
                <span className="al-icon al-ico-info-circle" title="Use the mouse wheel to zoom. Shift + Click and drag the graph to pan." />
              </div>
              {data.isLoading ? <div className="pr-scalars__empty">Loading…</div> : <ScatterPlot points={data.data ?? []} selection={selection} onPointClick={(id) => { navigate(routes.task(id, projectId)); }} />}
            </>
          ) : (
            <div className="pr-overview__placeholder">
              <i className="al-icon al-ico-no-scatter-graph xxl" />
              <a href="#select" className="pr-no-data-title" onClick={(event) => { event.preventDefault(); setDialog(true); }}>Select Metric &amp; Variant</a>
            </div>
          )}
        </div>
      ) : null}
      {dialog ? (
        <MetricDialog
          projectId={projectId}
          initial={selection}
          onClose={(next) => {
            setDialog(false);
            if (next) { setSelection(next); saveMetricSelection(projectId, next); }
          }}
        />
      ) : null}
    </div>
  );
}
