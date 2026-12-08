import type Plotly from 'plotly.js-dist-min';
import type { Data, Layout, PlotData } from 'plotly.js-dist-min';
import { fieldOf, isRecord, parseJson } from './json';

/** One axis of a parallel-coordinates trace (not modeled by @types/plotly.js). */
export type ParcoordsDimension = { label: string; ticktext: string[]; tickvals: number[]; values: number[]; range: number[] };

/** Parallel-coordinates trace; it extends the scatter trace type that @types/plotly.js provides. */
export type ParcoordsTrace = Partial<PlotData> & { dimensions: ParcoordsDimension[]; labelangle: number };

/** A trace as the charts use it: plotly's scatter-like trace plus the `meta` field, which carries the task id. */
export type ChartTrace = Partial<PlotData> & { meta?: unknown; seriesName?: string; isSmoothed?: boolean };

/** A plot as stored in a `plot` event: traces, layout and an optional config. */
export type PlotJson = { data: ChartTrace[]; layout: Partial<Layout>; config?: Record<string, unknown> };

/** Parses a `plot_str` event body; NaN and Infinity, which the SDK may emit, become null. */
export function parsePlotJson(text?: string): PlotJson | null {
  if (!text) return null;
  try {
    const plot = parseJson<Partial<PlotJson>>(text.replace(/\bNaN\b/g, 'null').replace(/-?\bInfinity\b/g, 'null'));
    return { data: plot.data ?? [], layout: plot.layout ?? {}, config: plot.config };
  } catch {
    return null;
  }
}

/** Reads a trace's opacity, defaulting to fully opaque. */
export const traceOpacity = (trace: Data): number => ('opacity' in trace && typeof trace.opacity === 'number' ? trace.opacity : 1);

/** Reads a trace's `meta` value, which the charts use to carry the task id. */
export const traceMeta = (trace: Data): unknown => ('meta' in trace ? trace.meta : undefined);

/** Reads the title text of a layout whose title may be a string or an object. */
export function layoutTitleText(layout: Partial<Layout> | undefined): string {
  const title: unknown = layout?.title;
  if (typeof title === 'string') return title;
  if (typeof title === 'object' && title !== null && 'text' in title && typeof title.text === 'string') return title.text;
  return '';
}

/** Sets one opacity per trace, one restyle call per distinct value. */
export async function restyleOpacity(plotly: typeof Plotly, root: HTMLElement, opacities: number[]): Promise<void> {
  const groups = new Map<number, number[]>();
  opacities.forEach((opacity, index) => {
    const traces = groups.get(opacity);
    // eslint-disable-next-line no-restricted-syntax -- avoid copying a growing trace group for each index.
    if (traces) traces.push(index);
    else groups.set(opacity, [index]);
  });
  for (const [opacity, traces] of groups) await plotly.restyle(root, { opacity }, traces);
}

/** Mode bar icon; plotly also reads `fill`, which @types/plotly.js does not declare. */
export type ModeBarIcon = { width?: number; height?: number; path?: string; ascent?: number; descent?: number; transform?: string; fill?: string };

/** Index of the trace a legend entry belongs to, read from the d3 data plotly binds to it. */
export function legendTraceIndex(entry: Element): number | undefined {
  const bound = fieldOf(entry, '__data__');
  const first: unknown = Array.isArray(bound) ? bound[0] : undefined;
  const trace = isRecord(first) ? first.trace : undefined;
  return isRecord(trace) && typeof trace.index === 'number' ? trace.index : undefined;
}

/** Reads a trace attribute that the trace type may not declare, such as `visible` or the app's `isSmoothed`. */
export const traceField = (trace: Data, key: string): unknown => fieldOf(trace, key);

/** Trace types the official app can merge into one chart and recolor (tasks.utils allowedMergedTypes). */
export const MERGEABLE_TRACE_TYPES: readonly string[] = ['scatter', 'scattergl', 'bar', 'scatter3d', 'box', 'histogram', 'scatterpolar'];

/** Narrows a trace to the scatter-like trace shape when its type is one of the mergeable types. */
export function isMergeableTrace(trace: Data): trace is ChartTrace {
  const type = traceField(trace, 'type');
  return typeof type === 'string' && MERGEABLE_TRACE_TYPES.includes(type);
}

/** Line color of a trace, when it has one. */
export function traceLineColor(trace: Data): unknown {
  const line = traceField(trace, 'line');
  return isRecord(line) ? line.color : undefined;
}
