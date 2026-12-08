import type Plotly from 'plotly.js-dist-min';
import { isRecord } from '../../lib/json';

const PLOT_COLORS = {
  font: '#1a1c1e',
  lines: '#dee1ed',
  tick: '#666',
  icon: '#0060a8',
  iconActive: '#00152c',
};

/** Axis/legend styling shared by scalar and plot charts (mirrors the official light theme). */
export function themedLayout(layout: Partial<Plotly.Layout>): Partial<Plotly.Layout> {
  const axis = (a?: object): Partial<Plotly.LayoutAxis> => ({
    color: PLOT_COLORS.tick,
    gridcolor: PLOT_COLORS.lines,
    zerolinecolor: PLOT_COLORS.lines,
    linecolor: PLOT_COLORS.lines,
    tickfont: { color: PLOT_COLORS.tick },
    ...a,
  });
  const axes = Object.fromEntries(Object.entries(layout).flatMap(([key, value]) => (/^[xy]axis\d*$/.test(key) ? [[key, axis(isRecord(value) ? value : undefined)]] : [])));
  return {
    ...layout,
    ...axes,
    xaxis: axis(layout.xaxis),
    yaxis: axis(layout.yaxis),
    paper_bgcolor: layout.paper_bgcolor ?? 'rgba(0,0,0,0)',
    plot_bgcolor: layout.plot_bgcolor ?? 'rgba(0,0,0,0)',
    font: { color: PLOT_COLORS.font, ...(layout.font ?? {}) },
    modebar: { color: PLOT_COLORS.icon, activecolor: PLOT_COLORS.iconActive },
  };
}
