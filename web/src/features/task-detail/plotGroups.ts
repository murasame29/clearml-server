import type Plotly from 'plotly.js-dist-min';
import type { PlotEvent } from '../graphs/GraphViewer';
import { parseJson } from '../../lib/json';
import { layoutTitleText, MERGEABLE_TRACE_TYPES, traceField, type ChartTrace } from '../../lib/plotly';

/** Same trace types the official app can merge into one chart (tasks.utils allowedMergedTypes). */
export const ALLOWED_MERGED_TYPES = MERGEABLE_TRACE_TYPES;
const SDK_FIELDS = ['mode', 'name', 'text', 'type', 'x', 'y'];

type Trace = ChartTrace & { legendgroup?: string };
type Parsed = { data: Trace[]; layout: Partial<Plotly.Layout>; config?: Record<string, unknown> };
export type GroupedPlot = PlotEvent & { variants: string[] };

export type PlotChart = {
  id: string;
  metric: string;
  variant: string;
  variants: string[];
  iter: number;
  data: ChartTrace[];
  layout: Partial<Plotly.Layout>;
  title: string;
};

const tryParse = (text: string): Parsed => {
  try {
    const parsed = parseJson<Partial<Parsed>>(text);
    return { data: parsed.data ?? [], layout: parsed.layout ?? {}, ...(parsed.config ? { config: parsed.config } : {}) };
  } catch {
    return { data: [], layout: { title: { text: 'Unknown data' } } };
  }
};

const isEqual = (a: unknown, b: unknown) => JSON.stringify(a) === JSON.stringify(b);
const merged = (type?: string) => ALLOWED_MERGED_TYPES.includes(type ?? '');

/** Plots of one metric can share a chart only if the SDK sent plain traces with equal layouts (shouldBeMerged). */
function shouldBeMerged(plots: (Parsed & { metric: string })[]): Record<string, boolean> {
  const plain = Object.fromEntries(plots.map((plot) => [plot.metric, plot.data.length > 0 && plot.data.every((trace) => merged(trace.type))]));
  const clean = (layout: Partial<Plotly.Layout>) => ({ ...layout, title: '', xaxis: { ...layout.xaxis, title: '' }, yaxis: { ...layout.yaxis, title: '' } });
  return plots.reduce<Record<string, boolean>>((result, plot) => ({ ...result, [plot.metric]: Boolean(result[plot.metric]) || isEqual(clean(plots[0].layout), clean(plot.layout)) }), plain);
}

type Grouping = { grouped: Record<string, GroupedPlot[]>; previousMergeable: boolean };

/** Port of the official groupIterations: merges variants of one metric and iteration into a single chart. */
export function groupIterations(plots: PlotEvent[]): Record<string, GroupedPlot[]> {
  if (!plots.length) return {};
  const sorted = [...plots].sort((a, b) => a.iter - b.iter);
  const parsed = sorted.map((plot) => ({ ...tryParse(plot.plot_str), metric: plot.metric }));
  const onlySdk = Object.fromEntries(parsed.map((plot) => [plot.metric, plot.data.every((trace) => Object.keys(trace).every((field) => SDK_FIELDS.includes(field)))]));
  const shouldMerge = shouldBeMerged(parsed);
  const result = sorted.reduce<Grouping>(({ grouped, previousMergeable }, plot, i) => {
    const { metric } = plot;
    const list = grouped[metric] ?? [];
    const index = list.findIndex((existing) => existing.iter === plot.iter);
    const raw = parsed[i];
    const [first, ...rest] = raw.data;
    const data = first && !first.name ? [{ ...first, name: plot.variant }, ...rest] : raw.data;
    const firstType = data[0]?.type;
    const mergeable = Boolean(onlySdk[metric]) && Boolean(shouldMerge[metric]) && (index > -1 || merged(firstType));
    if (index > -1 && data[0] && merged(firstType) && previousMergeable) {
      const base = tryParse(list[index].plot_str);
      const updated = { ...list[index], plot_str: JSON.stringify({ ...base, data: [...base.data, ...data] }), variants: [...list[index].variants, plot.variant] };
      return { grouped: { ...grouped, [metric]: list.map((item, n) => (n === index ? updated : item)) }, previousMergeable: mergeable };
    }
    const title = layoutTitleText(raw.layout);
    const retitle = !merged(firstType) && title !== plot.variant && !title.endsWith(`/${plot.variant}`) && plot.variant && plot.metric;
    const layout = retitle ? { ...raw.layout, title: { text: `${title} / ${plot.variant}` } } : raw.layout;
    const entry = { ...plot, plot_str: JSON.stringify({ data, layout, ...(raw.config ? { config: raw.config } : {}) }), variants: [plot.variant] };
    return { grouped: { ...grouped, [metric]: [...list, entry] }, previousMergeable: mergeable };
  }, { grouped: {}, previousMergeable: true });
  return result.grouped;
}

/** Official checkIfLegendToTitle: a single series chart shows its color dot in the title instead of a legend. */
export function legendToTitle(data: Plotly.Data[], layout: Partial<Plotly.Layout>): boolean {
  const title = layoutTitleText(layout);
  const firstName = data[0] ? traceField(data[0], 'name') : undefined;
  const firstType = data[0] ? traceField(data[0], 'type') : undefined;
  return (data.length === 1 || (new Set(data.map((trace) => traceField(trace, 'legendgroup'))).size === 1 && !title))
    && (!firstName || firstName === title || !title) && merged(typeof firstType === 'string' ? firstType : undefined);
}

/** Converts a grouped plot event into the chart the tab draws (title text lives in layout.title.text). */
export function toChart(event: GroupedPlot): PlotChart | null {
  const json = tryParse(event.plot_str);
  const title = layoutTitleText(json.layout);
  if (json.data.length === 0 && title === 'Unknown data') return null;
  const axisWithTitle = (axis: Partial<Plotly.LayoutAxis> | undefined) => {
    const axisTitle: unknown = axis?.title;
    return typeof axisTitle === 'string' ? { ...axis, title: { text: axisTitle } } : axis;
  };
  const { height: _height, width: _width, ...rest } = json.layout;
  const layout: Partial<Plotly.Layout> = { ...rest, xaxis: axisWithTitle(json.layout.xaxis), yaxis: axisWithTitle(json.layout.yaxis), title: { text: title }, autosize: true };
  return { id: `${event.metric}/${event.variant}/${event.iter}`, metric: event.metric, variant: event.variant, variants: event.variants ?? [event.variant], iter: event.iter, data: json.data, layout, title };
}

const compareTitles = (a: string, b: string) => a.localeCompare(b, undefined, { numeric: true, sensitivity: 'base' });

/** Metric groups sorted like the official experiment-graphs (by title, newest iteration first). */
export function buildPlotGroups(events: PlotEvent[]): Record<string, PlotChart[]> {
  const grouped = groupIterations(events);
  return Object.fromEntries(Object.entries(grouped).sort(([a], [b]) => a.localeCompare(b, undefined, { sensitivity: 'base' })).map(([metric, list]) => [
    metric,
    list.map(toChart).filter((chart): chart is PlotChart => Boolean(chart))
      .sort((a, b) => (a.title === b.title ? b.iter - a.iter : compareTitles(a.title, b.title))),
  ]));
}

/** Official addIterationString. */
export function withIteration(name: string, iter: number, graphsNumber: number): string {
  if (!name) return name;
  return name + ((iter || (graphsNumber > 1 && iter === 0)) && !name.includes('(iteration') ? ` - Iteration ${iter}` : '');
}
