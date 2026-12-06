import { useEffect, useMemo, useRef, useState } from 'react';
import Plotly from 'plotly.js-dist-min';
import type { Topic } from './stats';
import { humanizeValue } from './utils';
import { fireAndForget } from '../../lib/async';

const DEFAULT_COLORS = ['#a4a1fb', '#ff8a15', '#1da9ff', '#a5dcff', '#3f3f3f', '#464b37', '#848871', '#52489f', '#4c7273', '#ffd4a8'];

function useThemeName(): string {
  const [name, setName] = useState(() => document.documentElement.getAttribute('data-theme') ?? 'light');
  useEffect(() => {
    const observer = new window.MutationObserver(() => setName(document.documentElement.getAttribute('data-theme') ?? 'light'));
    observer.observe(document.documentElement, { attributes: true, attributeFilter: ['data-theme'] });
    return () => observer.disconnect();
  }, []);
  return name;
}

function niceStep(raw: number): number {
  const exp = 10 ** Math.floor(Math.log10(raw));
  const fraction = raw / exp;
  const nice = fraction <= 1 ? 1 : fraction <= 2 ? 2 : fraction <= 5 ? 5 : 10;
  return nice * exp;
}

/** Time series chart of statistics topics, with legend visibility kept across redraws. */
export function LineChart({
  data,
  colors = DEFAULT_COLORS,
  unit,
  yLabel,
  yTickFormatter,
  loading,
  integerTicks = true,
  range,
}: {
  data: Topic[] | null | undefined;
  colors?: string[];
  unit?: string;
  yLabel?: string;
  yTickFormatter?: (value: number) => string;
  loading?: boolean;
  integerTicks?: boolean;
  range?: number;
}) {
  const ref = useRef<HTMLDivElement>(null);
  const theme = useThemeName();
  const dark = theme === 'dark';
  const hidden = useRef<Record<string, boolean>>({});

  const traces = useMemo(() => (data ?? []).map((topic, index) => {
    const color = colors[index % colors.length];
    return {
      type: 'scatter' as const,
      mode: topic.dates.length < 2 ? ('markers' as const) : ('lines' as const),
      name: topic.topicName,
      x: topic.dates.map((point) => point.date),
      y: topic.dates.map((point) => point.value),
      line: { color, width: 1.4 },
      marker: { color, size: 8, line: { color: '#1a1e2c', width: 1 } },
      connectgaps: false,
      hovertemplate: `%{y}<extra>${topic.topicName}</extra>`,
    };
  }), [data, colors]);

  const yValues = useMemo(() => traces.flatMap((trace) => trace.y.filter((v): v is number => typeof v === 'number')), [traces]);
  const yMax = yValues.length ? Math.max(...yValues) : 1;

  useEffect(() => {
    const node = ref.current;
    if (!node) return;
    const textColor = dark ? '#c1cdf3' : '#43474e';
    const gridColor = dark ? '#39405f' : '#e0e0e0';
    const base = yMax > 0 ? yMax : 1;
    const step = integerTicks && !yTickFormatter ? Math.max(1, niceStep(base / 4)) : niceStep(base / 4);
    const top = Math.ceil(Math.max(yMax, step) / step) * step;
    const tickCount = Math.floor((top + step / 1000) / step) + 1;
    const tickvals = Array.from({ length: tickCount }, (_, index) => Number((index * step).toFixed(6)));
    const format = yTickFormatter ?? ((value: number) => humanizeValue(unit, value));
    const layout: Partial<Plotly.Layout> = {
      margin: { l: yTickFormatter ? 150 : yLabel ? 60 : 40, r: 24, t: 12, b: 48 },
      paper_bgcolor: 'rgba(0,0,0,0)',
      plot_bgcolor: 'rgba(0,0,0,0)',
      font: { family: 'Roboto, Heebo, sans-serif', size: 12, color: textColor },
      showlegend: true,
      legend: { orientation: 'h', x: 0.5, xanchor: 'center', y: -0.1, yanchor: 'top', font: { size: 12, color: dark ? '#dce0ee' : '#43474e' } },
      hovermode: 'x unified',
      xaxis: { type: 'date', ...(range && yValues.length === 0 ? { range: [new Date(Date.now() - range * 1000).toISOString(), new Date().toISOString()] } : {}), showgrid: true, gridcolor: gridColor, zeroline: false, linecolor: gridColor, tickfont: { size: 12 }, tickformat: range && range > 86400 ? '%b %d' : '%a %-I:%M %p' },
      yaxis: {
        title: yLabel ? { text: yLabel, font: { size: 12 } } : undefined,
        range: [0, top],
        tickmode: 'array',
        tickvals,
        ticktext: tickvals.map(format),
        showgrid: true,
        gridcolor: gridColor,
        zeroline: false,
        linecolor: gridColor,
        ticks: 'outside',
        ticklen: 4,
        tickcolor: gridColor,
      },
    };
    const visibleTraces = traces.map((trace) => ({ ...trace, visible: hidden.current[trace.name] ? ('legendonly' as const) : true }));
    fireAndForget(async () => {
      const plotted = await Plotly.react(node, visibleTraces, layout, { displayModeBar: false, responsive: true });
      plotted.on('plotly_restyle', () => {
        plotted.data.forEach((trace) => {
          if ('name' in trace && typeof trace.name === 'string') hidden.current[trace.name] = 'visible' in trace && trace.visible === 'legendonly';
        });
      });
    });
  }, [traces, dark, yMax, yValues, yLabel, yTickFormatter, unit, integerTicks, range]);

  useEffect(() => {
    const node = ref.current;
    if (!node) return undefined;
    const observer = new window.ResizeObserver(() => { void Plotly.Plots.resize(node); });
    observer.observe(node);
    return () => {
      observer.disconnect();
      Plotly.purge(node);
    };
  }, []);

  return (
    <div className="orch-chart">
      <div ref={ref} className="orch-chart__plot" />
      {loading ? <div className="orch-chart__overlay"><span className="spinner" aria-hidden="true" /></div> : null}
    </div>
  );
}
