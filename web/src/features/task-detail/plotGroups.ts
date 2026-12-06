import type Plotly from 'plotly.js-dist-min';
import type { PlotEvent } from '../graphs/GraphViewer';
import { parseJson } from '../../lib/json';

/** Same trace types the official app can merge into one chart (tasks.utils allowedMergedTypes). */
export const ALLOWED_MERGED_TYPES = ['scatter', 'scattergl', 'bar', 'scatter3d', 'box', 'histogram', 'scatterpolar'];
const SDK_FIELDS = ['mode', 'name', 'text', 'type', 'x', 'y'];

type Trace = Record<string, unknown> & { type?: string; name?: string; legendgroup?: string; line?: { color?: unknown }; marker?: { color?: unknown } };
type Parsed = { data: Trace[]; layout: Record<string, unknown>; config?: Record<string, unknown> };
export type GroupedPlot = PlotEvent & { variants: string[] };

export type PlotChart = {
  id: string;
  metric: string;
  variant: string;
  variants: string[];
  iter: number;
  data: Plotly.Data[];
  layout: Partial<Plotly.Layout>;
  title: string;
};

const tryParse = (text: string): Parsed => {
  try {
    const parsed = parseJson<Partial<Parsed>>(text);
    return { data: parsed.data ?? [], layout: parsed.layout ?? {}, ...(parsed.config ? { config: parsed.config } : {}) };
  } catch {
    return { data: [], layout: { title: 'Unknown data' } };
  }
};

const isEqual = (a: unknown, b: unknown) => JSON.stringify(a) === JSON.stringify(b);
const layoutTitle = (layout: Record<string, unknown>) => {
  const title = layout.title as string | { text?: string } | undefined;
  return typeof title === 'string' ? title : title?.text ?? '';
};
const merged = (type?: string) => ALLOWED_MERGED_TYPES.includes(type ?? '');

/** Plots of one metric can share a chart only if the SDK sent plain traces with equal layouts (shouldBeMerged). */
function shouldBeMerged(plots: (Parsed & { metric: string })[]): Record<string, boolean> {
  const result: Record<string, boolean> = {};
  plots.forEach((plot) => { result[plot.metric] = plot.data.length > 0 && plot.data.every((trace) => merged(trace.type)); });
  const clean = (layout: Record<string, unknown>) => ({ ...layout, title: '', xaxis: { ...(layout.xaxis as object), title: '' }, yaxis: { ...(layout.yaxis as object), title: '' } });
  plots.forEach((plot) => {
    result[plot.metric] = result[plot.metric] || isEqual(clean(plots[0].layout), clean(plot.layout));
  });
  return result;
}

/** Port of the official groupIterations: merges variants of one metric and iteration into a single chart. */
export function groupIterations(plots: PlotEvent[]): Record<string, GroupedPlot[]> {
  if (!plots.length) return {};
  const sorted = [...plots].sort((a, b) => a.iter - b.iter);
  const parsed = sorted.map((plot) => ({ ...tryParse(plot.plot_str), metric: plot.metric }));
  const onlySdk: Record<string, boolean> = {};
  parsed.forEach((plot) => { onlySdk[plot.metric] = plot.data.every((trace) => Object.keys(trace).every((field) => SDK_FIELDS.includes(field))); });
  const shouldMerge = shouldBeMerged(parsed);
  let previousMergeable = true;
  const grouped: Record<string, GroupedPlot[]> = {};
  sorted.forEach((plot, i) => {
    const { metric } = plot;
    const list = (grouped[metric] ??= []);
    const index = list.findIndex((existing) => existing.iter === plot.iter);
    const plotParsed = parsed[i];
    if (plotParsed.data[0] && !plotParsed.data[0].name) plotParsed.data[0].name = plot.variant;
    if (index > -1 && plotParsed.data[0] && merged(plotParsed.data[0].type) && previousMergeable) {
      const base = tryParse(list[index].plot_str);
      list[index] = { ...list[index], plot_str: JSON.stringify({ ...base, data: [...base.data, ...plotParsed.data] }), variants: [...list[index].variants, plot.variant] };
    } else {
      const title = layoutTitle(plotParsed.layout);
      if (!merged(plotParsed.data[0]?.type) && title !== plot.variant && !title.endsWith(`/${plot.variant}`) && plot.variant && plot.metric) {
        plotParsed.layout.title = `${title} / ${plot.variant}`;
      }
      list.push({ ...plot, plot_str: JSON.stringify({ data: plotParsed.data, layout: plotParsed.layout, ...(plotParsed.config ? { config: plotParsed.config } : {}) }), variants: [plot.variant] });
    }
    previousMergeable = onlySdk[metric] && shouldMerge[metric] && (index > -1 || (index === -1 && merged(plotParsed.data[0]?.type)));
  });
  return grouped;
}

/** Official checkIfLegendToTitle: a single series chart shows its color dot in the title instead of a legend. */
export function legendToTitle(data: Trace[], layout: Record<string, unknown>): boolean {
  const title = layoutTitle(layout);
  return (data.length === 1 || (new Set(data.map((trace) => trace.legendgroup)).size === 1 && !title))
    && (!data[0]?.name || data[0].name === title || !title) && merged(data[0]?.type);
}

/** Converts a grouped plot event into the chart the tab draws (title text lives in layout.title.text). */
export function toChart(event: GroupedPlot): PlotChart | null {
  const json = tryParse(event.plot_str);
  if (json.data.length === 0 && layoutTitle(json.layout) === 'Unknown data') return null;
  const layout = { ...json.layout } as Record<string, unknown>;
  (['xaxis', 'yaxis'] as const).forEach((key) => {
    const axis = layout[key] as { title?: unknown } | undefined;
    if (typeof axis?.title === 'string') layout[key] = { ...axis, title: { text: axis.title } };
  });
  const title = layoutTitle(layout);
  layout.title = { text: title };
  layout.autosize = true;
  delete layout.height;
  delete layout.width;
  return { id: `${event.metric}/${event.variant}/${event.iter}`, metric: event.metric, variant: event.variant, variants: event.variants ?? [event.variant], iter: event.iter, data: json.data as Plotly.Data[], layout: layout as Partial<Plotly.Layout>, title };
}

const compareTitles = (a: string, b: string) => a.localeCompare(b, undefined, { numeric: true, sensitivity: 'base' });

/** Metric groups sorted like the official experiment-graphs (by title, newest iteration first). */
export function buildPlotGroups(events: PlotEvent[]): Record<string, PlotChart[]> {
  const grouped = groupIterations(events);
  const result: Record<string, PlotChart[]> = {};
  Object.entries(grouped).sort(([a], [b]) => a.localeCompare(b, undefined, { sensitivity: 'base' })).forEach(([metric, list]) => {
    result[metric] = list.map(toChart).filter((chart): chart is PlotChart => Boolean(chart))
      .sort((a, b) => (a.title === b.title ? b.iter - a.iter : compareTitles(a.title, b.title)));
  });
  return result;
}

/** Official addIterationString. */
export function withIteration(name: string, iter: number, graphsNumber: number): string {
  if (!name) return name;
  return name + ((iter || (graphsNumber > 1 && iter === 0)) && !name.includes('(iteration') ? ` - Iteration ${iter}` : '');
}
