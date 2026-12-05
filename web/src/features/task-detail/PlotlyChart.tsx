import { useEffect, useRef } from 'react';
import Plotly from 'plotly.js-dist-min';

export const PLOT_COLORS = {
  font: '#1a1c1e',
  lines: '#dee1ed',
  tick: '#666',
  icon: '#0060a8',
  iconActive: '#00152c',
};

type Props = {
  data: Plotly.Data[];
  layout: Partial<Plotly.Layout>;
  config?: Partial<Plotly.Config>;
  height?: number | string;
  className?: string;
  onHiddenChange?: (hidden: string[]) => void;
};

/** Plotly wrapper: draws with react() and resizes with its container. */
export function PlotlyChart({ data, layout, config, height = 450, className = '' }: Props) {
  const ref = useRef<HTMLDivElement>(null);

  useEffect(() => {
    const el = ref.current;
    if (!el) return;
    try {
      Plotly.react(el, data, layout, { displaylogo: false, responsive: true, displayModeBar: 'hover', ...config }).catch(() => undefined);
    } catch {
      // A malformed plot must not unmount the whole page.
    }
  }, [data, layout, config]);

  useEffect(() => {
    const el = ref.current;
    if (!el) return undefined;
    const observer = new ResizeObserver(() => { if (el.clientWidth > 0) Plotly.Plots.resize(el); });
    observer.observe(el);
    return () => {
      observer.disconnect();
      Plotly.purge(el);
    };
  }, []);

  return <div ref={ref} className={`td-plotly ${className}`} style={{ height }} />;
}

/** Axis/legend styling shared by scalar and plot charts (mirrors the official light theme). */
export function themedLayout(layout: Partial<Plotly.Layout>): Partial<Plotly.Layout> {
  const axis = (a?: Partial<Plotly.LayoutAxis>): Partial<Plotly.LayoutAxis> => ({
    color: PLOT_COLORS.tick,
    gridcolor: PLOT_COLORS.lines,
    zerolinecolor: PLOT_COLORS.lines,
    linecolor: PLOT_COLORS.lines,
    tickfont: { color: PLOT_COLORS.tick },
    ...a,
  });
  const next: Record<string, unknown> = { ...layout };
  for (const key of Object.keys(layout)) {
    if (/^[xy]axis\d*$/.test(key)) next[key] = axis((layout as Record<string, Partial<Plotly.LayoutAxis>>)[key]);
  }
  if (!next.xaxis) next.xaxis = axis();
  if (!next.yaxis) next.yaxis = axis();
  next.paper_bgcolor = (layout as { paper_bgcolor?: string }).paper_bgcolor ?? 'rgba(0,0,0,0)';
  next.plot_bgcolor = (layout as { plot_bgcolor?: string }).plot_bgcolor ?? 'rgba(0,0,0,0)';
  next.font = { color: PLOT_COLORS.font, ...(layout.font ?? {}) };
  next.modebar = { color: PLOT_COLORS.icon, activecolor: PLOT_COLORS.iconActive };
  return next as Partial<Plotly.Layout>;
}
