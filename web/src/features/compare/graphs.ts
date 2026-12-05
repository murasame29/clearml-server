import type { Data, Layout } from 'plotly.js-dist-min';
import type { HistogramData } from './data';
import type { ScalarSettings } from './store';

export const averageDebiased = (arr: number[], weight: number): number[] => {
  let last = arr.length ? 0 : NaN;
  let validPoints = 0;
  return arr.map((d, i) => {
    if (!Number.isFinite(last)) return NaN;
    last = last * weight + (1 - weight) * d;
    validPoints += 1;
    if (i === 0) return d;
    const debias = i > 0 && weight < 1 ? 1 - weight ** validPoints : 1;
    return last / debias;
  });
};

const movingAverage = (data: number[], windowSize: number): number[] =>
  data.map((_, i) => {
    const window = i < windowSize - 1 ? data.slice(0, i + 1) : data.slice(i - windowSize + 1, i + 1);
    return window.reduce((sum, value) => sum + value, 0) / window.length;
  });

const gaussian = (data: number[], sigma: number, kernelSize: number): number[] => {
  const size = kernelSize % 2 === 0 ? kernelSize + 1 : kernelSize;
  const center = Math.floor(size / 2);
  const kernel = Array.from({ length: size }, (_, x) => Math.exp(-((x - center) ** 2) / (2 * sigma * sigma)));
  const total = kernel.reduce((sum, value) => sum + value, 0);
  const normalized = kernel.map((value) => value / total);
  return data.map((_, i) => normalized.reduce((sum, weight, j) => sum + data[Math.max(0, Math.min(data.length - 1, i + j - center))] * weight, 0));
};

export const getSmoothedLine = (arr: number[], weight: number, type: string, sigma: number): number[] => {
  switch (type) {
    case 'runningAverage': return arr.length > 5 ? movingAverage(arr, weight) : arr;
    case 'gaussian': return arr.length > 5 ? gaussian(arr, sigma, weight) : arr;
    case 'exponential': return averageDebiased(arr, weight);
    default: return arr;
  }
};

export const X_LABEL: Record<ScalarSettings['xAxisType'], string> = { iter: 'Iterations', timestamp: 'Time from start (hours)', iso_time: 'Wall time' };

type Series = { task: string; taskName: string; variant: string; x: number[]; y: number[] };

export const baseLayout = (title: string, xTitle: string): Partial<Layout> => ({
  title: { text: title, font: { size: 16, color: '#43474e' }, y: 0.93, yanchor: 'top' },
  margin: { l: 56, r: 24, t: 70, b: 80 },
  xaxis: { title: { text: xTitle }, gridcolor: '#e5e8f1', zerolinecolor: '#e5e8f1', linecolor: '#e5e8f1', tickfont: { size: 12 } },
  yaxis: { gridcolor: '#e5e8f1', zerolinecolor: '#e5e8f1', linecolor: '#e5e8f1', tickfont: { size: 12 } },
  legend: { orientation: 'h', x: 0.02, y: -0.28, font: { size: 12 } },
  hovermode: 'x',
});

export function scalarTraces(series: Series[], settings: ScalarSettings, colors: Record<string, string>, multiVariant: boolean): Data[] {
  const smoothing = settings.smoothType !== 'any' && settings.smoothWeight > 0;
  const traces: Data[] = [];
  series.forEach((entry, index) => {
    const color = colors[entry.task] ?? '#888';
    const dash = multiVariant ? (['solid', 'dash', 'dot', 'dashdot'] as const)[index % 4] : 'solid';
    let x: (number | string)[] = entry.x;
    if (settings.xAxisType === 'timestamp') {
      const min = Math.min(...entry.x);
      x = entry.x.map((value) => (value - min) / 3600000);
    } else if (settings.xAxisType === 'iso_time') {
      x = entry.x.map((value) => new Date(value).toISOString());
    }
    const name = multiVariant ? `${entry.variant} - ${entry.taskName}` : entry.taskName;
    const y = smoothing ? getSmoothedLine(entry.y, settings.smoothWeight, settings.smoothType, settings.smoothSigma) : entry.y;
    if (smoothing && settings.showOriginals) {
      traces.push({ type: 'scatter', mode: 'lines', x, y: entry.y, name: `${name} (original)`, showlegend: false, hoverinfo: 'skip', opacity: 0.3, line: { color, width: settings.lineWidth, dash }, meta: entry.task } as Data);
    }
    traces.push({
      type: 'scatter', mode: entry.x.length > 1 ? 'lines+markers' : 'markers', x, y, name,
      line: { color, width: settings.lineWidth, dash }, marker: { color, size: 5 }, meta: entry.task,
    } as Data);
  });
  return traces;
}

export type ScalarPlot = { id: string; metric: string; title: string; series: Series[]; multiVariant: boolean };

export function buildScalarPlots(histogram: HistogramData, groupBy: 'metric' | 'none', selected: string[], order: { metric: string; variant: string }[]): ScalarPlot[] {
  const plots: ScalarPlot[] = [];
  const metricOrder = Array.from(new Set(order.map((entry) => entry.metric)));
  metricOrder.forEach((metric) => {
    const variantsData = histogram[metric] ?? histogram[metric.replace(' Summary', 'Summary')];
    if (!variantsData) return;
    const variants = order.filter((entry) => entry.metric === metric).map((entry) => entry.variant);
    const toSeries = (variant: string): Series[] => Object.entries(variantsData[variant] ?? {}).map(([task, data]) => ({ task, taskName: data.name, variant, x: data.x, y: data.y }));
    if (groupBy === 'metric') {
      if (!selected.includes(metric)) return;
      const series = variants.flatMap(toSeries);
      if (series.length) plots.push({ id: metric, metric, title: metric, series, multiVariant: variants.length > 1 });
    } else {
      variants.forEach((variant) => {
        if (!selected.includes(metric + variant)) return;
        const series = toSeries(variant);
        if (series.length) plots.push({ id: metric + variant, metric, title: variant, series, multiVariant: false });
      });
    }
  });
  return plots;
}
