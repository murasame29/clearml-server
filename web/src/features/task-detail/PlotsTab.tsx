import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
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
import { buildPlotGroups, legendToTitle, withIteration, type PlotChart } from './plotGroups';
import { useTraceColors } from './traceColors';
import './plots.css';

const BREAK_POINT = 700;

type TraceLike = { name?: string; line?: { color?: unknown }; marker?: { color?: unknown }; seriesName?: string };

function PlotCard({ chart, graphsNumber, perRow, hidden, onHidden, colorize, openPicker, onEmbed, onMaximize }: {
  chart: PlotChart;
  graphsNumber: number;
  perRow: number;
  hidden: number[];
  onHidden: (indices: number[]) => void;
  colorize: (data: Plotly.Data[]) => Plotly.Data[];
  openPicker: (name: string | undefined, color: string, position: { x: number; y: number }) => void;
  onEmbed: () => void;
  onMaximize: (hidden: number[]) => void;
}) {
  const toTitle = useMemo(() => legendToTitle(chart.data as never, chart.layout as never), [chart]);
  const data = useMemo(() => colorize(chart.data).map((trace, i) => ({ ...trace, visible: hidden.includes(i) ? 'legendonly' : true } as Plotly.Data)), [chart.data, colorize, hidden]);
  const layout = useMemo(() => {
    const themed = themedLayout(chart.layout) as Record<string, unknown>;
    const showlegend = Object.hasOwn(chart.layout, 'showlegend') ? chart.layout.showlegend : !toTitle;
    return { ...themed, showlegend } as Partial<Plotly.Layout>;
  }, [chart.layout, toTitle]);
  const first = data[0] as TraceLike | undefined;
  const dot = toTitle && first && typeof first.line?.color === 'string' && !Array.isArray(first.marker?.color) ? first.line.color : null;
  const base = withIteration(chart.title.trim(), chart.iter, graphsNumber);
  const title = toTitle ? base || first?.name || '' : base;
  const table = (chart.data[0] as { type?: string } | undefined)?.type === 'table';
  return (
    <div className={`td-chart td-chart--plot ${perRow > 1 && !table ? 'td-chart--half' : ''}`} data-id="plotChart">
      <GraphChart
        data={data}
        layout={layout}
        height={450}
        hoverMode="x unified"
        title={title}
        titleColor={dot}
        onTitleColor={(position) => openPicker(first?.name, dot ?? '', position)}
        onLegendColor={(index, position) => {
          const trace = chart.data[index] as TraceLike | undefined;
          const color = (data[index] as TraceLike | undefined)?.line?.color;
          openPicker(trace?.name, typeof color === 'string' ? color : '', position);
        }}
        onHiddenChange={onHidden}
        exportName={title || `${chart.metric} - ${chart.variant}`}
        onEmbed={onEmbed}
        onMaximize={() => onMaximize(hidden)}
      />
    </div>
  );
}

/** Task plots tab. */
export function PlotsTab({ task, refreshKey }: { task: TaskFull; refreshKey: number }) {
  const { minimized } = useTaskDetailContext();
  const [drawerOpen, setDrawerOpen] = useState(false);
  const [hidden, setHidden] = useState<Set<string>>(new Set());
  const [collapsed, setCollapsed] = useState<Set<string>>(new Set());
  const [hiddenTraces, setHiddenTraces] = useState<Record<string, number[]>>({});
  const [search, setSearch] = useState('');
  const [viewer, setViewer] = useState<ViewerSpec | null>(null);
  const [width, setWidth] = useState(0);
  const scrollRef = useRef<HTMLDivElement>(null);
  const { colorize, openPicker, picker } = useTraceColors();

  const query = useQuery({
    queryKey: ['task-plots', task.id, refreshKey],
    queryFn: async () => {
      const plots: PlotEvent[] = [];
      let scrollId: string | undefined;
      for (let i = 0; i < 20; i += 1) {
        const page = await api<{ plots: PlotEvent[]; scroll_id?: string; returned?: number }>('events.get_task_plots', { task: task.id, iters: 1, ...(scrollId ? { scroll_id: scrollId } : {}) });
        plots.push(...(page.plots ?? []));
        scrollId = page.scroll_id;
        if (!page.plots?.length || !scrollId) break;
      }
      const unique = new Map<string, PlotEvent>();
      plots.forEach((plot) => unique.set(`${plot.metric}\u0000${plot.variant}\u0000${plot.iter}`, plot));
      return [...unique.values()];
    },
  });

  const groups = useMemo(() => buildPlotGroups(query.data ?? []), [query.data]);
  const metrics = Object.keys(groups).sort((a, b) => a.localeCompare(b, undefined, { sensitivity: 'base' }));
  const graphsNumber = useMemo(() => new Set(Object.values(groups).flat().map((chart) => chart.iter).filter((iter) => Number.isInteger(iter))).size, [groups]);
  const allSingle = metrics.length > 0 && metrics.every((metric) => groups[metric].length === 1);

  const wide = !minimized;
  const ready = !query.isLoading && metrics.length > 0;
  useEffect(() => {
    const element = scrollRef.current;
    if (!element) return undefined;
    const update = () => setWidth(element.clientWidth);
    update();
    const observer = new ResizeObserver(update);
    observer.observe(element);
    return () => observer.disconnect();
  }, [ready, wide, drawerOpen]);
  const perRow = allSingle ? 1 : width > BREAK_POINT ? 2 : 1;

  const embed = useCallback((metric: string, variants: string[], group = false, series: (string | undefined)[] = []) => {
    void copyEmbedCode({ type: 'plot', objects: [task.id], objectType: 'task', metrics: [metric], variants, seriesName: series.length ? series : variants.map(() => undefined), ...(group ? { group: true } : {}) });
  }, [task.id]);

  const openViewer = (chart: PlotChart, hiddenIndices: number[]) => {
    const toTitle = legendToTitle(chart.data as never, chart.layout as never);
    setViewer({
      kind: 'plot',
      title: `${chart.metric} - ${chart.variant}`,
      taskId: task.id,
      metric: chart.metric,
      variant: chart.variant,
      iter: chart.iter,
      hidden: hiddenIndices,
      showLegend: Object.hasOwn(chart.layout, 'showlegend') ? chart.layout.showlegend !== false : !toTitle,
      titleColor: (current) => {
        const trace = colorize(current.data)[0] as TraceLike | undefined;
        return legendToTitle(current.data as never, current.layout as never) && typeof trace?.line?.color === 'string' ? trace.line.color : null;
      },
      initial: { id: chart.id, metric: chart.metric, variant: chart.variant, iter: chart.iter, data: colorize(chart.data), layout: chart.layout },
      convertAll: (events) => Object.values(buildPlotGroups(events))[0]?.map((item) => ({ ...item, data: colorize(item.data) })) ?? [],
      onEmbed: () => embed(chart.metric, chart.variants),
    });
  };

  if (query.isLoading) return <div className="td-loading">Loading…</div>;
  if (!metrics.length) return <div className="td-no-output"><Icon name="no-data-graph" className="td-xxl" /><h4>NO PLOT DATA</h4></div>;
  const visibleMetrics = metrics.filter((m) => !hidden.has(m));

  return (
    <div className={`td-scalars ${wide ? 'td-scalars--max' : ''}`}>
      {viewer ? <GraphViewer spec={viewer} onClose={() => setViewer(null)} /> : null}
      {picker}
      {wide || drawerOpen ? (
        <aside className={`td-scalars__drawer ${wide ? 'td-scalars__drawer--side' : ''}`}>
          <div className="td-find"><input placeholder="Find plots" value={search} onChange={(event) => setSearch(event.target.value)} /><Icon name="search" /></div>
          <button type="button" className="td-link-btn" onClick={() => setHidden(hidden.size >= metrics.length ? new Set() : new Set(metrics))}>{hidden.size >= metrics.length ? 'Show all' : 'Hide all'}</button>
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
      <div className="td-scalars__graphs" ref={scrollRef}>
        {!wide ? (
          <button type="button" className="td-btn td-btn--flat td-btn--icon td-eye" title="Toggle Graphs" data-id="eyeIcon" onClick={() => setDrawerOpen(true)}><Icon name="eye-outline" /></button>
        ) : null}
        {!visibleMetrics.length ? (
          <div className="td-no-output"><Icon name="no-data-graph" className="td-xxl" /><h4>ALL CHARTS ARE HIDDEN</h4></div>
        ) : null}
        {visibleMetrics.map((metric) => {
          const charts = groups[metric];
          const variants = Array.from(new Set(charts.map((chart) => chart.variant)));
          return (
            <section key={metric} className="td-plot-group" data-id="plotGroup">
              <div role="button" tabIndex={0} className="td-plot-header" data-id="plotGroupHeader" onClick={() => setCollapsed((current) => {
                const next = new Set(current);
                if (next.has(metric)) next.delete(metric); else next.add(metric);
                return next;
              })}>
                <div className="td-plot-header__placeholder" />
                <div className="td-plot-header__text">{metric}{variants.length > 1 ? <span className="td-plot-header__counter"> ({variants.length} of {variants.length} plots)</span> : null}</div>
                <div className="td-plot-header__actions">
                  <button type="button" className="td-icon-btn" title="Copy group embed code" data-id="copyGroupEmbedCode" onClick={(event) => { event.stopPropagation(); embed(metric, variants, true, charts.map((chart) => (chart.data[0] as TraceLike | undefined)?.seriesName)); }}><Icon name="code-square" /></button>
                  <button type="button" className="td-icon-btn td-plot-header__chevron" data-id="expandCollapsePlotGroup"><Icon name="ico-chevron-down" className={collapsed.has(metric) ? '' : 'is-open'} /></button>
                </div>
              </div>
              {!collapsed.has(metric) ? (
                <div className="td-plot-group__body">
                  {charts.map((chart) => (
                    <PlotCard
                      key={chart.id}
                      chart={chart}
                      graphsNumber={graphsNumber}
                      perRow={perRow}
                      hidden={hiddenTraces[chart.id] ?? []}
                      onHidden={(indices) => setHiddenTraces((current) => ({ ...current, [chart.id]: indices }))}
                      colorize={colorize}
                      openPicker={openPicker}
                      onEmbed={() => embed(chart.metric, chart.variants, false, [(chart.data[0] as TraceLike | undefined)?.seriesName])}
                      onMaximize={(indices) => openViewer(chart, indices)}
                    />
                  ))}
                </div>
              ) : null}
            </section>
          );
        })}
      </div>
    </div>
  );
}
