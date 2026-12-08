import { useCallback, useEffect, useEffectEvent, useLayoutEffect, useMemo, useRef, useState } from 'react';
import { createPortal } from 'react-dom';
import type { Data, Layout } from 'plotly.js-dist-min';
import { api } from '../../lib/api';
import { GraphChart } from './GraphChart';
import './graphs.css';
import { fireAndForget } from '../../lib/async';
import { optionOf } from '../../lib/json';
import { layoutTitleText } from '../../lib/plotly';

export type XAxis = 'iter' | 'timestamp' | 'iso_time';
export type SmoothType = 'exponential' | 'runningAverage' | 'gaussian' | 'any';

export type ViewerScalarSettings = { xAxis: XAxis; smoothType: SmoothType; weight: number; sigma: number; showOriginals: boolean };
export type ViewerChart = { id: string; metric: string; variant: string; iter: number; data: Data[]; layout: Partial<Layout>; variants?: string[] };
export type PlotEvent = { metric: string; variant: string; iter: number; plot_str: string; timestamp?: number };

type Common = { title: string; exportName?: string; onEmbed?: () => void };
export type ScalarViewerSpec = Common & {
  kind: 'scalar';
  /** Compare view: no horizontal axis selector and no refresh. */
  compare?: boolean;
  initial: ViewerScalarSettings;
  render: (settings: ViewerScalarSettings, full: unknown) => { data: Data[]; layout: Partial<Layout> };
  /** Full resolution reload for the task scalars viewer. */
  loadFull?: (xAxis: XAxis) => Promise<unknown>;
};
export type PlotViewerSpec = Common & {
  kind: 'plot';
  taskId: string;
  metric: string;
  variant: string;
  iter: number;
  initial: ViewerChart;
  /** Groups and converts the events of one iteration like the plots tab does. */
  convertAll: (events: PlotEvent[]) => ViewerChart[];
  /** Indices of traces hidden in the opened chart; the viewer keeps them hidden while navigating. */
  hidden?: number[];
  showLegend?: boolean;
  /** Dot color for single series charts, shown before the header title. */
  titleColor?: (chart: ViewerChart) => string | null;
};
export type StaticViewerSpec = Common & { kind: 'static'; data: Data[]; layout: Partial<Layout>; basic?: boolean };
export type ViewerSpec = ScalarViewerSpec | PlotViewerSpec | StaticViewerSpec;

/** Header title of the official GraphViewerComponent outside compare. */
export function viewerTitle(metric: string, title: string, variant: string | undefined, variants: string[]): string {
  const head = `${metric}${metric !== title ? (metric && title ? ' - ' : '') + title : ''}`;
  return `${head}${variants.length > 0 && variant !== title ? ` - ${variants.join(', ')}` : ''}`;
}

const X_OPTIONS: { value: XAxis; label: string }[] = [{ value: 'iter', label: 'Iterations' }, { value: 'timestamp', label: 'Time from start' }, { value: 'iso_time', label: 'Wall time' }];
const SMOOTH_OPTIONS: { value: SmoothType; label: string }[] = [
  { value: 'any', label: 'No Smoothing' },
  { value: 'exponential', label: 'Exp. Moving Average' },
  { value: 'runningAverage', label: 'Running Average' },
  { value: 'gaussian', label: 'Gaussian' },
];

const defaultWeight = (type: SmoothType) => (type === 'gaussian' ? 7 : type === 'runningAverage' ? 5 : 0);
const sliderRange = (type: SmoothType) => (type === 'exponential' ? { min: 0, max: 0.999, step: 0.001 } : { min: 3, max: type === 'gaussian' ? 15 : 35, step: 2 });

function ViewerSelect<T extends string>({ value, options, onChange, disabled, testId, className = '' }: { value: T; options: { value: T; label: string }[]; onChange: (value: T) => void; disabled?: boolean; testId?: string; className?: string }) {
  return (
    <select className={`gr-select ${className}`} value={value} disabled={disabled} data-id={testId} onChange={(event) => onChange(optionOf(options.map((option) => option.value), event.target.value, value))}>
      {options.map((option) => <option key={option.value} value={option.value}>{option.label}</option>)}
    </select>
  );
}

function Frame({ title, titleColor, center, loading, onRefresh, onClose, controls, children, containerRef }: {
  title: string;
  titleColor?: string | null;
  center?: React.ReactNode;
  loading?: boolean;
  onRefresh?: () => void;
  onClose: () => void;
  controls?: React.ReactNode;
  children: React.ReactNode;
  containerRef: React.RefObject<HTMLDivElement | null>;
}) {
  return (
    <div className="gr-dialog-backdrop" data-id="graphViewer" onMouseDown={(event) => { if (event.target === event.currentTarget) onClose(); }}>
      <div className="gr-dialog" ref={containerRef}>
        <div className="gr-viewer-header">
          <div className="gr-viewer-title ellipsis" title={title} data-id="graphViewerTitle">
            {titleColor ? <span className="gr-title-color" data-id="graphViewerDot" style={{ backgroundColor: titleColor }} /> : null}
            <span>{title}</span>
          </div>
          <div className="gr-viewer-iteration">{center}</div>
          <div className="gr-viewer-actions">
            {loading ? <div className="gr-spinner" /> : null}
            {!loading && onRefresh ? <button type="button" className="gr-icon-btn" title="Refresh" data-id="graphViewerRefresh" onClick={onRefresh}><i className="al-icon al-ico-refresh" /></button> : null}
            <button type="button" className="gr-icon-btn" title="Close" data-id="graphViewerClose" onClick={onClose}><i className="al-icon al-ico-dialog-x" /></button>
          </div>
        </div>
        {controls}
        {children}
      </div>
    </div>
  );
}

function useBodySize(containerRef: React.RefObject<HTMLDivElement | null>) {
  const [size, setSize] = useState({ width: 0, height: 0 });
  useLayoutEffect(() => {
    const element = containerRef.current;
    if (!element) return undefined;
    const update = () => setSize({ width: element.clientWidth, height: Math.max(element.clientHeight - 80, 200) });
    update();
    const observer = new ResizeObserver(update);
    observer.observe(element);
    return () => observer.disconnect();
  }, [containerRef]);
  return size;
}

function useEscape(onClose: () => void, handler?: (event: KeyboardEvent) => void) {
  useEffect(() => {
    const listener = (event: KeyboardEvent) => {
      if (event.key === 'Escape') onClose();
      else handler?.(event);
    };
    document.addEventListener('keydown', listener);
    return () => document.removeEventListener('keydown', listener);
  }, [onClose, handler]);
}

function ScalarSettingsControls({ spec, settings, onChange, disabled }: { spec: ScalarViewerSpec; settings: ViewerScalarSettings; onChange: (patch: Partial<ViewerScalarSettings>) => void; disabled: boolean }) {
  const range = sliderRange(settings.smoothType);
  return (
    <div className="gr-graph-controls" data-id="graphViewerControls">
      {!spec.compare ? (
        <div className="gr-field">
          <span className="gr-label" data-id="HorizontalAxisText">Horizontal Axis</span>
          <ViewerSelect value={settings.xAxis} options={X_OPTIONS} disabled={disabled} className="gr-select--axis" testId="viewerXAxis" onChange={(xAxis) => onChange({ xAxis })} />
        </div>
      ) : null}
      <div className={`gr-smooth-options${spec.compare ? '' : ' separator'}`}>
        <div className="gr-field">
          <span className="gr-label">Smoothing</span>
          <ViewerSelect value={settings.smoothType} options={SMOOTH_OPTIONS} className="gr-select--smooth" testId="viewerSmoothType" onChange={(smoothType) => onChange({ smoothType, weight: defaultWeight(smoothType) })} />
        </div>
        {settings.smoothType !== 'any' ? (
          <div className="gr-field">
            <span className="gr-label gr-slider-label">{settings.smoothType === 'gaussian' ? 'Kernel size:' : settings.smoothType === 'runningAverage' ? 'Window size:' : 'Alpha:'}</span>
            <div className="gr-slider">
              <input type="range" {...range} value={settings.weight} data-id="viewerSmoothWeight" onChange={(event) => onChange({ weight: Number(event.target.value) })} />
              <span className="gr-weight">{settings.weight}</span>
            </div>
          </div>
        ) : null}
        {settings.smoothType === 'gaussian' ? (
          <div className="gr-field">
            <span className="gr-label gr-slider-label">Sigma:</span>
            <div className="gr-slider">
              <input type="range" min={0.5} max={3} step={0.1} value={settings.sigma} onChange={(event) => onChange({ sigma: Number(event.target.value) })} />
              <span className="gr-weight">{settings.sigma}</span>
            </div>
          </div>
        ) : null}
        {settings.smoothType !== 'any' ? (
          <div className="gr-field gr-field--toggle">
            <span className="gr-label">Show Originals:</span>
            <label className="gr-toggle"><input type="checkbox" checked={settings.showOriginals} onChange={(event) => onChange({ showOriginals: event.target.checked })} /><span className="gr-toggle__track" /></label>
          </div>
        ) : null}
      </div>
    </div>
  );
}

function ScalarViewer({ spec, onClose }: { spec: ScalarViewerSpec; onClose: () => void }) {
  const containerRef = useRef<HTMLDivElement>(null);
  const size = useBodySize(containerRef);
  const [settings, setSettings] = useState(spec.initial);
  const [full, setFull] = useState<unknown>(null);
  const [loading, setLoading] = useState(Boolean(spec.loadFull));
  const [reload, setReload] = useState(0);
  const loadFull = spec.loadFull;
  const xAxisKey = settings.xAxis === 'iter' ? 'iter' : 'time';
  // The raw data only depends on whether x is iteration or time based, so the exact axis is read without being a dependency.
  const currentAxis = useEffectEvent(() => settings.xAxis);

  useEffect(() => {
    if (!loadFull) return undefined;
    const scope = { cancelled: false };
    setLoading(true);
    fireAndForget(async () => {
      try {
        const result = await loadFull(currentAxis());
        if (!scope.cancelled) setFull(result);
      } finally {
        if (!scope.cancelled) setLoading(false);
      }
    });
    return () => { scope.cancelled = true; };
  }, [loadFull, xAxisKey, reload]);

  useEscape(onClose);
  const built = useMemo(() => spec.render(settings, full), [spec, settings, full]);
  const layout = useMemo(() => ({ ...built.layout, title: { text: '' }, margin: { l: 70, r: 50, t: 40, b: 100, pad: 0 } }), [built.layout]);

  return (
    <Frame
      title={spec.title}
      loading={loading}
      onClose={onClose}
      onRefresh={loadFull && !spec.compare ? () => setReload((value) => value + 1) : undefined}
      containerRef={containerRef}
      controls={<ScalarSettingsControls spec={spec} settings={settings} disabled={loading} onChange={(patch) => setSettings((current) => ({ ...current, ...patch }))} />}
    >
      <div className="gr-graph-container">
        {size.width > 0 ? <GraphChart basic data={built.data} layout={layout} height={size.height} scalar exportName={spec.exportName ?? spec.title} onEmbed={spec.onEmbed} hoverMode="x" /> : null}
      </div>
    </Frame>
  );
}

type PlotState = { charts: ViewerChart[]; index: number; min: number; max: number; scrollId: string | null };
type SampleResponse = { events?: PlotEvent[]; min_iteration?: number; max_iteration?: number; scroll_id?: string };

function PlotViewer({ spec, onClose }: { spec: PlotViewerSpec; onClose: () => void }) {
  const containerRef = useRef<HTMLDivElement>(null);
  const size = useBodySize(containerRef);
  const [state, setState] = useState<PlotState>({ charts: [spec.initial], index: 0, min: spec.iter, max: spec.iter, scrollId: null });
  const [loaded, setLoaded] = useState(false);
  const [beginning, setBeginning] = useState(false);
  const [end, setEnd] = useState(false);
  const [iteration, setIteration] = useState(spec.iter);
  const forward = useRef(true);
  const stateRef = useRef(state);
  stateRef.current = state;
  const debounce = useRef<number>(0);
  const { taskId, convertAll } = spec;
  const [hidden, setHidden] = useState<number[]>(spec.hidden ?? []);

  const apply = useCallback((res: SampleResponse, keep?: { metric: string; variant: string }) => {
    const charts = convertAll(res.events ?? []);
    if (charts.length === 0) return false;
    const found = keep ? charts.findIndex((chart) => chart.metric === keep.metric && chart.variant === keep.variant) : Math.max(charts.findIndex((chart) => chart.variant === spec.variant), 0);
    const index = found === -1 ? (forward.current ? 0 : charts.length - 1) : found;
    setState({ charts, index, min: res.min_iteration ?? 0, max: res.max_iteration ?? 0, scrollId: res.scroll_id ?? null });
    setIteration(charts[index].iter);
    setLoaded(true);
    return true;
  }, [convertAll, spec.variant]);

  useEffect(() => {
    const scope = { cancelled: false };
    fireAndForget(async () => { const res = await api<SampleResponse>('events.get_plot_sample', { task: taskId, iteration: spec.iter, metric: spec.metric, scroll_id: null, navigate_current_metric: false }); if (!scope.cancelled && !apply(res)) setLoaded(true); }, () => { if (!scope.cancelled) setLoaded(true); });
    return () => { scope.cancelled = true; };
  }, [taskId, spec.iter, spec.metric, apply]);

  const current = state.charts[state.index];

  const navigate = useCallback(async (earlier: boolean, byIteration: boolean) => {
    const snapshot = stateRef.current;
    forward.current = !earlier;
    const res = await api<SampleResponse>('events.next_plot_sample', { task: taskId, scroll_id: snapshot.scrollId, navigate_earlier: earlier, ...(byIteration ? { next_iteration: true } : {}) });
    if (!res.events?.length) {
      if (earlier) setBeginning(true); else setEnd(true);
      return;
    }
    const last = snapshot.charts[snapshot.index];
    apply(res, byIteration ? undefined : { metric: last.metric, variant: last.variant });
    if (earlier) setEnd(false); else setBeginning(false);
  }, [taskId, apply]);

  const next = useCallback(() => {
    if (!loaded) return;
    const snapshot = stateRef.current;
    forward.current = true;
    if (snapshot.charts[snapshot.index + 1]) {
      setState({ ...snapshot, index: snapshot.index + 1 });
      setBeginning(false);
    } else if (!end) void navigate(false, false);
  }, [loaded, end, navigate]);

  const previous = useCallback(() => {
    if (!loaded) return;
    const snapshot = stateRef.current;
    forward.current = false;
    if (snapshot.charts[snapshot.index - 1]) {
      setState({ ...snapshot, index: snapshot.index - 1 });
      setEnd(false);
    } else if (!beginning) void navigate(true, false);
  }, [loaded, beginning, navigate]);

  const nextIteration = useCallback(() => { if (loaded && !end) void navigate(false, true); }, [loaded, end, navigate]);
  const previousIteration = useCallback(() => { if (loaded && !beginning) void navigate(true, true); }, [loaded, beginning, navigate]);

  const onKey = useCallback((event: KeyboardEvent) => {
    if (event.key === 'ArrowRight') next();
    else if (event.key === 'ArrowLeft') previous();
    else if (event.key === 'ArrowUp') nextIteration();
    else if (event.key === 'ArrowDown') previousIteration();
  }, [next, previous, nextIteration, previousIteration]);
  useEscape(onClose, onKey);

  const changeIteration = (value: number) => {
    setIteration(value);
    window.clearTimeout(debounce.current);
    debounce.current = window.setTimeout(() => {
      const snapshot = stateRef.current;
      const chart = snapshot.charts[snapshot.index];
      fireAndForget(async () => { const res = await api<SampleResponse>('events.get_plot_sample', { task: taskId, iteration: value, metric: chart.metric, scroll_id: snapshot.scrollId, navigate_current_metric: false }); forward.current = true; apply(res, { metric: chart.metric, variant: chart.variant }); setBeginning(false); setEnd(false); }, () => undefined);
    }, 100);
  };

  const layout = useMemo(() => {
    const base = current?.layout ?? {};
    const viewerLayout: Partial<Layout> = { ...base, title: { text: '' }, showlegend: spec.showLegend ?? false, margin: { ...(base.margin ?? {}), t: 80 } };
    return viewerLayout;
  }, [current, spec.showLegend]);
  const data = useMemo(() => (current?.data ?? []).map((trace, i) => ({ ...trace, visible: hidden.includes(i) ? ('legendonly' as const) : true })), [current, hidden]);
  const dotColor = current && spec.titleColor ? spec.titleColor(current) : null;
  const header = current ? viewerTitle(current.metric, layoutTitleText(current.layout), current.variant, current.variants ?? [current.variant]) : spec.title;
  const showIteration = state.max !== state.min || state.min > 0;

  return (
    <Frame
      title={header}
      titleColor={dotColor}
      onClose={onClose}
      containerRef={containerRef}
      center={showIteration ? (
        <div data-id="iterationPanel">
          <span>Iteration <span className="gr-number" data-id="iterationCount">{iteration}</span></span>
          {state.max !== state.min ? <input type="range" className="gr-iter-slider" min={state.min} max={state.max} step={1} value={iteration} data-id="iterationSlider" onChange={(event) => changeIteration(Number(event.target.value))} /> : null}
        </div>
      ) : null}
    >
      <div className="gr-graph-container">
        {current && size.width > 0 ? <GraphChart key={current.id} data={data} layout={layout} height={size.height} exportName={spec.exportName ?? header} onEmbed={spec.onEmbed} onHiddenChange={setHidden} hoverMode="x unified" /> : null}
        <div className="gr-navigation">
          <button type="button" className={`gr-nav gr-nav--next${end ? ' disabled' : ''}`} data-id="nextButton" onClick={next}><i className="al-icon al-ico-next" /></button>
          <button type="button" className={`gr-nav gr-nav--previous${beginning ? ' disabled' : ''}`} data-id="previousButton" onClick={previous}><i className="al-icon al-ico-previous" /></button>
        </div>
      </div>
    </Frame>
  );
}

function StaticViewer({ spec, onClose }: { spec: StaticViewerSpec; onClose: () => void }) {
  const containerRef = useRef<HTMLDivElement>(null);
  const size = useBodySize(containerRef);
  useEscape(onClose);
  const layout = useMemo((): Partial<Layout> => ({ ...spec.layout, title: { text: '' }, margin: { ...(spec.layout.margin ?? {}), t: 60 } }), [spec.layout]);
  return (
    <Frame title={spec.title} onClose={onClose} containerRef={containerRef}>
      <div className="gr-graph-container">
        {size.width > 0 ? <GraphChart basic={spec.basic} data={spec.data} layout={layout} height={size.height} exportName={spec.exportName ?? spec.title} onEmbed={spec.onEmbed} hoverMode="x unified" /> : null}
      </div>
    </Frame>
  );
}

/** Full-screen graph dialog (official GraphViewerComponent). */
export function GraphViewer({ spec, onClose }: { spec: ViewerSpec; onClose: () => void }) {
  return createPortal(
    spec.kind === 'scalar' ? <ScalarViewer spec={spec} onClose={onClose} /> : spec.kind === 'plot' ? <PlotViewer spec={spec} onClose={onClose} /> : <StaticViewer spec={spec} onClose={onClose} />,
    document.body,
  );
}
