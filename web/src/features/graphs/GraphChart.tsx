import { useEffect, useMemo, useRef, useState } from 'react';
import type Plotly from 'plotly.js-dist-min';
import type { Config, Data, Layout, ModeBarButton } from 'plotly.js-dist-min';
import { ICON_PATHS } from './icons';
import './graphs.css';
import { fireAndForget } from '../../lib/async';
import { legendTraceIndex, restyleOpacity, traceField, traceMeta, traceOpacity, ModeBarIcon } from '../../lib/plotly';

export type HoverMode = 'x' | 'closest' | 'x unified';

export const PLOT_FONT = { family: 'Heebo, "Open Sans", verdana, arial, sans-serif', color: '#43474e' };

export type GraphChartProps = {
  data: Data[];
  layout: Partial<Layout>;
  config?: Partial<Config>;
  height?: number;
  className?: string;
  highlighted?: string | null;
  hoverMode?: HoverMode;
  /** Adds the log-scale button (scalar charts). */
  scalar?: boolean;
  /** Uses the smaller Plotly bundle for charts built from scatter and bar traces. */
  basic?: boolean;
  exportName?: string;
  onEmbed?: () => void;
  onMaximize?: () => void;
  /** HTML title above the plot (official .graph-title); the Plotly title is then left empty. */
  title?: string;
  /** Color dot shown before the title of single series charts. */
  titleColor?: string | null;
  onTitleColor?: (event: { x: number; y: number }) => void;
  /** Indices of traces hidden through the legend (official hiddenTracesChanged). */
  onHiddenChange?: (indices: number[]) => void;
  /** Click on a legend swatch (official color picker entry point). */
  onLegendColor?: (index: number, event: { x: number; y: number }) => void;
  onReady?: (element: HTMLDivElement) => void;
};

const HOVER_TITLE: Record<HoverMode, string> = { x: 'Hover: X', closest: 'Hover: Closest', 'x unified': 'Hover: X unified' };
const HOVER_PATH: Record<HoverMode, string> = { x: ICON_PATHS.hx, 'x unified': ICON_PATHS.hxu, closest: ICON_PATHS.hc };
const NEXT_HOVER: Record<HoverMode, HoverMode> = { closest: 'x', x: 'x unified', 'x unified': 'closest' };

function opacityForTask(trace: Data, highlighted?: string | null): number {
  const opacity = traceOpacity(trace);
  return highlighted && traceMeta(trace) !== highlighted ? opacity * 0.2 : opacity;
}

function download(content: string, name: string) {
  const anchor = document.createElement('a');
  anchor.href = content;
  anchor.download = name;
  anchor.click();
}

/** Plotly chart with the official modebar extras: hover mode, log scale, legend, JSON, embed code and maximize. */
export function GraphChart({ data, layout, config, height = 450, className = '', highlighted, hoverMode = 'x', scalar, basic, exportName = 'graph', onEmbed, onMaximize, title, titleColor, onTitleColor, onHiddenChange, onLegendColor, onReady }: GraphChartProps) {
  const ref = useRef<HTMLDivElement>(null);
  const plotlyRef = useRef<typeof Plotly>(undefined);
  const highlightedRef = useRef(highlighted);
  highlightedRef.current = highlighted;
  const [hover, setHover] = useState<HoverMode>(hoverMode);
  const [log, setLog] = useState(false);
  const [legend, setLegend] = useState<boolean | null>(null);
  // Like the official @defer (on viewport): a chart is drawn once it first scrolls into view.
  const [seen, setSeen] = useState(typeof IntersectionObserver === 'undefined');
  useEffect(() => {
    const element = ref.current;
    if (seen || !element) return undefined;
    const observer = new IntersectionObserver((entries) => { if (entries.some((entry) => entry.isIntersecting)) setSeen(true); });
    observer.observe(element);
    return () => observer.disconnect();
  }, [seen]);
  const embedRef = useRef(onEmbed);
  const maximizeRef = useRef(onMaximize);
  embedRef.current = onEmbed;
  maximizeRef.current = onMaximize;
  const hiddenRef = useRef(onHiddenChange);
  hiddenRef.current = onHiddenChange;
  const legendColorRef = useRef(onLegendColor);
  legendColorRef.current = onLegendColor;
  const hasEmbed = Boolean(onEmbed);
  const hasMaximize = Boolean(onMaximize);
  const dataRef = useRef(data);
  dataRef.current = data;
  const layoutShowLegend = layout.showlegend !== false;
  const showLegend = legend ?? layoutShowLegend;
  const first = data.at(0);
  const firstType = first && 'type' in first ? first.type : undefined;
  const noLegendButton = firstType === 'table' || firstType === 'parcoords';

  const modeBarButtonsToAdd = useMemo(() => {
    const logIcon: ModeBarIcon = { width: 1000, path: log ? ICON_PATHS.logOn : ICON_PATHS.logOff, ascent: 1000, descent: 0, transform: 'translate(0, -100)' };
    const legendIcon: ModeBarIcon = { width: 24, height: 24, path: ICON_PATHS.legend, fill: showLegend ? 'rgb(143, 157, 201)' : 'rgb(77, 102, 255)' };
    const embedIcon: ModeBarIcon = { width: 24, height: 24, path: ICON_PATHS.embed, fill: 'rgb(77, 102, 255)' };
    const maximizeIcon: ModeBarIcon = { width: 1000, height: 1000, path: ICON_PATHS.maximize, ascent: 1000, descent: 0, transform: 'translate(0, -100)', fill: 'rgb(77, 102, 255)' };
    const hoverButton: ModeBarButton = {
      name: 'Hover mode',
      title: HOVER_TITLE[hover],
      icon: { width: 24, height: 24, path: HOVER_PATH[hover] },
      click: () => setHover((current) => NEXT_HOVER[current]),
    };
    const logButton: ModeBarButton = {
      name: 'Log view',
      title: `Switch to ${log ? 'Linear' : 'Logarithmic'} scale`,
      icon: logIcon,
      click: () => setLog((current) => !current),
    };
    const legendButton: ModeBarButton = {
      name: 'Hide legend',
      title: showLegend ? 'Hide legend' : 'Show legend',
      icon: legendIcon,
      click: () => setLegend(!showLegend),
    };
    const jsonButton: ModeBarButton = {
      name: 'Download JSON',
      title: 'Download JSON',
      icon: { width: 24, height: 24, path: ICON_PATHS.json },
      click: () => download(`data:text/json;charset=utf-8,${encodeURIComponent(JSON.stringify(dataRef.current))}`, `${exportName}.json`),
    };
    const embedButton: ModeBarButton = {
      name: 'Embed',
      title: 'Copy embed code',
      attr: 'plotly-embedded-modebar-button',
      icon: embedIcon,
      click: () => embedRef.current?.(),
    };
    const maximizeButton: ModeBarButton = {
      name: 'Maximize',
      title: 'Maximize Graph',
      icon: maximizeIcon,
      click: () => maximizeRef.current?.(),
    };
    return [
      hoverButton,
      ...(scalar ? [logButton] : []),
      ...(noLegendButton ? [] : [legendButton]),
      jsonButton,
      ...(hasEmbed ? [embedButton] : []),
      ...(hasMaximize ? [maximizeButton] : []),
    ];
  }, [hover, log, showLegend, noLegendButton, scalar, hasEmbed, hasMaximize, exportName]);

  useEffect(() => {
    const element = ref.current;
    if (!element) return undefined;
    const scope = { disposed: false, width: 0 };
    if (!seen) return undefined;
    const draw = () => {
      if (scope.disposed || !element.isConnected) return;
      const width = element.clientWidth;
      if (width === 0 || width === scope.width) return;
      scope.width = width;
      const yaxis = scalar && log ? { ...(layout.yaxis ?? {}), type: 'log' as const } : layout.yaxis;
      // A chart that cannot be drawn (for example without WebGL) must not unmount the page.
      fireAndForget(async () => {
        const { default: plotly } = await (basic ? import('plotly.js-basic-dist-min') : import('plotly.js-dist-min'));
        if (scope.disposed || !element.isConnected || width !== scope.width) return;
        if (plotlyRef.current !== plotly) {
          plotlyRef.current?.purge(element);
          plotlyRef.current = plotly;
        }
        const activeTask = highlightedRef.current;
        const traces = activeTask ? data.map((trace) => ({ ...trace, opacity: opacityForTask(trace, activeTask) })) : data;
        const plotted = await plotly.react(
          element,
          traces,
          {
            font: PLOT_FONT, paper_bgcolor: 'rgba(0,0,0,0)', plot_bgcolor: 'rgba(0,0,0,0)', autosize: false, width, height, uirevision: 'static', hoverlabel: { namelength: -1 },
            margin: { l: 70, r: 50, t: 80, b: 90, pad: 0 },
            ...layout,
            legend: { traceorder: 'normal', xanchor: 'left', yanchor: 'top', orientation: 'h', y: -0.2, borderwidth: 2, valign: 'top', bgcolor: 'transparent', bordercolor: 'transparent', font: { size: 12, family: 'sans-serif', color: PLOT_FONT.color }, ...(layout.legend ?? {}) },
            ...(title !== undefined ? { title: { text: '' } } : {}),
            hovermode: hover, showlegend: showLegend, ...(yaxis ? { yaxis } : {}),
          },
          { displaylogo: false, displayModeBar: 'hover', responsive: false, modeBarButtonsToRemove: ['toggleHover', 'sendDataToCloud', 'hoverClosestCartesian', 'hoverCompareCartesian'], modeBarButtonsToAdd, toImageButtonOptions: { filename: exportName, scale: 3 }, ...config },
        );
        if (scope.disposed || width !== scope.width) return;
        plotted.removeAllListeners('plotly_restyle');
        plotted.on('plotly_restyle', ([change]) => {
          if (!('visible' in change) || !hiddenRef.current) return;
          const hiddenTraces = plotted.data.flatMap((trace, i) => (traceField(trace, 'visible') === 'legendonly' && !traceField(trace, 'isSmoothed') ? [i] : []));
          hiddenRef.current(hiddenTraces);
        });
        // Official subscribeColorButtons: raise the swatch above the legend toggle and open the color picker on click.
        element.querySelectorAll<SVGGElement>('.legend .traces').forEach((entry) => {
          const layers = entry.querySelector<SVGGElement>(':scope > .layers');
          if (!layers || layers.dataset.grColor) return;
          layers.dataset.grColor = '1';
          entry.appendChild(layers);
          layers.addEventListener('click', (event) => {
            const index = legendTraceIndex(entry);
            if (index === undefined || !legendColorRef.current) return;
            event.stopPropagation();
            legendColorRef.current(index, { x: event.clientX, y: event.clientY });
          });
        });
        onReady?.(element);
      });
    };
    draw();
    const observer = new ResizeObserver(() => draw());
    observer.observe(element);
    return () => {
      scope.disposed = true;
      observer.disconnect();
    };
  }, [seen, data, layout, config, height, hover, log, showLegend, scalar, basic, modeBarButtonsToAdd, exportName, onReady, title]);

  useEffect(() => {
    const element = ref.current;
    return () => {
      if (element) plotlyRef.current?.purge(element);
      plotlyRef.current = undefined;
    };
  }, []);

  useEffect(() => {
    const element = ref.current;
    const plotly = plotlyRef.current;
    if (!element || !plotly || data.length === 0 || !('data' in element)) return;
    const opacities = data.map((trace) => opacityForTask(trace, highlighted));
    fireAndForget(() => restyleOpacity(plotly, element, opacities));
  }, [highlighted, data]);

  return (
    <div className="gr-graph" style={{ height }}>
      {title !== undefined ? (
        <div className="gr-graph-title" data-id="graphTitle">
          {titleColor ? <span className="gr-title-color" data-id="graphTitleColor" style={{ backgroundColor: titleColor }} onClick={(event) => onTitleColor?.({ x: event.clientX, y: event.clientY })} /> : null}
          <div className="ellipsis" title={title} data-id="graphTitleName">{title}</div>
        </div>
      ) : null}
      <div ref={ref} className={`gr-plot ${className}`} style={{ height }} />
    </div>
  );
}
