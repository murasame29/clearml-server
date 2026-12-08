import { useEffect, useRef } from 'react';
import Plotly from 'plotly.js-dist-min';
import type { Config, Data, Layout, PlotlyHTMLElement } from 'plotly.js-dist-min';
import { restyleOpacity, traceMeta, traceOpacity } from '../../lib/plotly';
import { fireAndForget } from '../../lib/async';

export const PLOT_FONT = { family: 'Heebo, "Open Sans", verdana, arial, sans-serif', color: '#43474e' };

export type ChartProps = {
  data: Data[];
  layout: Partial<Layout>;
  config?: Partial<Config>;
  className?: string;
  height?: number;
  highlighted?: string | null;
  onReady?: (element: PlotlyHTMLElement) => void;
};

const BASE_CONFIG: Partial<Config> = { displaylogo: false, displayModeBar: 'hover', responsive: false, modeBarButtonsToRemove: ['toggleHover'] };

/** Plotly chart that redraws on data, layout or size changes and dims non-highlighted tasks. */
export function PlotlyChart({ data, layout, config, className = '', height = 450, highlighted, onReady }: ChartProps) {
  const ref = useRef<HTMLDivElement>(null);

  useEffect(() => {
    const element = ref.current;
    if (!element) return undefined;
    const scope = { disposed: false };
    const draw = () => {
      if (scope.disposed || !element.isConnected) return;
      const width = element.clientWidth;
      if (width === 0) return;
      fireAndForget(async () => {
        const plotted = await Plotly.react(element, data, { font: PLOT_FONT, paper_bgcolor: 'rgba(0,0,0,0)', plot_bgcolor: 'rgba(0,0,0,0)', autosize: false, width, height, ...layout }, { ...BASE_CONFIG, ...config });
        onReady?.(plotted);
      });
    };
    draw();
    const observer = new ResizeObserver(() => draw());
    observer.observe(element);
    return () => {
      scope.disposed = true;
      observer.disconnect();
    };
  }, [data, layout, config, height, onReady]);

  useEffect(() => () => {
    if (ref.current) Plotly.purge(ref.current);
  }, []);

  useEffect(() => {
    const element = ref.current;
    if (!element || data.length === 0 || !('data' in element)) return;
    const opacities = data.map((trace) => {
      const opacity = traceOpacity(trace);
      if (!highlighted) return opacity;
      return traceMeta(trace) === highlighted ? opacity : opacity * 0.2;
    });
    fireAndForget(() => restyleOpacity(Plotly, element, opacities));
  }, [highlighted, data]);

  return <div ref={ref} className={`cmp-plot ${className}`} style={{ height }} />;
}
