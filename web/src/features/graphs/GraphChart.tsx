import { useEffect, useMemo, useRef, useState } from 'react';
import Plotly from 'plotly.js-dist-min';
import type { Config, Data, Layout, ModeBarButton } from 'plotly.js-dist-min';
import { ICON_PATHS } from './icons';
import './graphs.css';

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

function download(content: string, name: string) {
  const anchor = document.createElement('a');
  anchor.href = content;
  anchor.download = name;
  anchor.click();
}

/** Plotly chart with the official modebar extras: hover mode, log scale, legend, JSON, embed code and maximize. */
export function GraphChart({ data, layout, config, height = 450, className = '', highlighted, hoverMode = 'x', scalar, exportName = 'graph', onEmbed, onMaximize, title, titleColor, onTitleColor, onHiddenChange, onLegendColor, onReady }: GraphChartProps) {
  const ref = useRef<HTMLDivElement>(null);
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
  const firstType = (data[0] as { type?: string } | undefined)?.type;
  const noLegendButton = firstType === 'table' || firstType === 'parcoords';

  const modeBarButtonsToAdd = useMemo(() => {
    const buttons: ModeBarButton[] = [];
    buttons.push({
      name: 'Hover mode',
      title: HOVER_TITLE[hover],
      icon: { width: 24, height: 24, path: HOVER_PATH[hover] },
      click: () => setHover((current) => NEXT_HOVER[current]),
    });
    if (scalar) {
      buttons.push({
        name: 'Log view',
        title: `Switch to ${log ? 'Linear' : 'Logarithmic'} scale`,
        icon: { width: 1000, path: log ? ICON_PATHS.logOn : ICON_PATHS.logOff, ascent: 1000, descent: 0, transform: 'translate(0, -100)' } as never,
        click: () => setLog((current) => !current),
      });
    }
    if (!noLegendButton) {
      buttons.push({
        name: 'Hide legend',
        title: showLegend ? 'Hide legend' : 'Show legend',
        icon: { width: 24, height: 24, path: ICON_PATHS.legend, fill: showLegend ? 'rgb(143, 157, 201)' : 'rgb(77, 102, 255)' } as never,
        click: () => setLegend(!showLegend),
      });
    }
    buttons.push({
      name: 'Download JSON',
      title: 'Download JSON',
      icon: { width: 24, height: 24, path: ICON_PATHS.json },
      click: () => download(`data:text/json;charset=utf-8,${encodeURIComponent(JSON.stringify(dataRef.current))}`, `${exportName}.json`),
    });
    if (hasEmbed) {
      buttons.push({
        name: 'Embed',
        title: 'Copy embed code',
        attr: 'plotly-embedded-modebar-button',
        icon: { width: 24, height: 24, path: ICON_PATHS.embed, fill: 'rgb(77, 102, 255)' } as never,
        click: () => embedRef.current?.(),
      });
    }
    if (hasMaximize) {
      buttons.push({
        name: 'Maximize',
        title: 'Maximize Graph',
        icon: { width: 1000, height: 1000, path: ICON_PATHS.maximize, ascent: 1000, descent: 0, transform: 'translate(0, -100)', fill: 'rgb(77, 102, 255)' } as never,
        click: () => maximizeRef.current?.(),
      });
    }
    return buttons;
  }, [hover, log, showLegend, noLegendButton, scalar, hasEmbed, hasMaximize, exportName]);

  useEffect(() => {
    const element = ref.current;
    if (!element) return undefined;
    let disposed = false;
    if (!seen) return undefined;
    const draw = () => {
      if (disposed || !element.isConnected) return;
      const width = element.clientWidth;
      if (width === 0) return;
      const yaxis = scalar && log ? { ...(layout.yaxis ?? {}), type: 'log' as const } : layout.yaxis;
      try {
      void Plotly.react(
        element,
        data,
        {
          font: PLOT_FONT, paper_bgcolor: 'rgba(0,0,0,0)', plot_bgcolor: 'rgba(0,0,0,0)', autosize: false, width, height, uirevision: 'static', hoverlabel: { namelength: -1 },
          margin: { l: 70, r: 50, t: 80, b: 90, pad: 0 },
          ...layout,
          legend: { traceorder: 'normal', xanchor: 'left', yanchor: 'top', orientation: 'h', y: -0.2, borderwidth: 2, valign: 'top', bgcolor: 'transparent', bordercolor: 'transparent', font: { size: 12, family: 'sans-serif', color: PLOT_FONT.color }, ...(layout.legend ?? {}) },
          ...(title !== undefined ? { title: { text: '' } } : {}),
          hovermode: hover, showlegend: showLegend, ...(yaxis ? { yaxis } : {}),
        },
        { displaylogo: false, displayModeBar: 'hover', responsive: false, modeBarButtonsToRemove: ['toggleHover', 'sendDataToCloud', 'hoverClosestCartesian', 'hoverCompareCartesian'], modeBarButtonsToAdd, toImageButtonOptions: { filename: exportName, scale: 3 }, ...config },
      ).then(() => {
        if (disposed) return;
        const gd = element as unknown as { on?: (name: string, cb: (data: unknown[]) => void) => void; removeAllListeners?: (name: string) => void };
        gd.removeAllListeners?.('plotly_restyle');
        gd.on?.('plotly_restyle', (restyle) => {
          const change = restyle[0] as { visible?: unknown } | undefined;
          if (!change || !('visible' in change) || !hiddenRef.current) return;
          const traces = (element as unknown as { data?: { visible?: unknown; isSmoothed?: boolean }[] }).data ?? [];
          hiddenRef.current(traces.map((trace, i) => ({ trace, i })).filter(({ trace }) => trace.visible === 'legendonly' && !trace.isSmoothed).map(({ i }) => i));
        });
        element.querySelectorAll<SVGGElement>('.legend .traces').forEach((entry) => {
          if (entry.dataset.grColor) return;
          entry.dataset.grColor = '1';
          entry.addEventListener('click', (event) => {
            const layers = entry.querySelector<SVGGElement>('.layers');
            if (!layers || !legendColorRef.current) return;
            const box = layers.getBoundingClientRect();
            const inside = event.clientX >= box.left && event.clientX <= box.right && event.clientY >= box.top && event.clientY <= box.bottom;
            const index = (entry as unknown as { __data__?: { trace?: { index?: number } }[] }).__data__?.[0]?.trace?.index;
            if (!inside || index === undefined) return;
            event.stopPropagation();
            legendColorRef.current(index, { x: event.clientX, y: event.clientY });
          }, true);
        });
        onReady?.(element);
      }).catch(() => undefined);
      } catch {
        // A chart that cannot be drawn (for example without WebGL) must not unmount the page.
      }
    };
    draw();
    const observer = new ResizeObserver(() => draw());
    observer.observe(element);
    return () => {
      disposed = true;
      observer.disconnect();
    };
  }, [seen, data, layout, config, height, hover, log, showLegend, scalar, modeBarButtonsToAdd, exportName, onReady]);

  useEffect(() => () => {
    if (ref.current) Plotly.purge(ref.current);
  }, []);

  useEffect(() => {
    const element = ref.current;
    if (!element || data.length === 0 || !(element as { data?: unknown }).data) return;
    const opacities = data.map((trace) => {
      const { opacity = 1, meta } = trace as { opacity?: number; meta?: unknown };
      if (!highlighted) return opacity;
      return meta === highlighted ? opacity : opacity * 0.2;
    });
    void Plotly.restyle(element, { opacity: opacities } as never);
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
