import { useEffect, useRef } from 'react';
import Plotly from 'plotly.js-dist-min';
import type { Config, Data, Layout } from 'plotly.js-dist-min';

export const PLOT_FONT = { family: 'Heebo, "Open Sans", verdana, arial, sans-serif', color: '#43474e' };

export type ChartProps = {
  data: Data[];
  layout: Partial<Layout>;
  config?: Partial<Config>;
  className?: string;
  height?: number;
  highlighted?: string | null;
  onReady?: (element: HTMLDivElement) => void;
};

const BASE_CONFIG: Partial<Config> = { displaylogo: false, displayModeBar: 'hover', responsive: false, modeBarButtonsToRemove: ['toggleHover'] };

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
      void Plotly.react(element, data, { font: PLOT_FONT, paper_bgcolor: 'rgba(0,0,0,0)', plot_bgcolor: 'rgba(0,0,0,0)', autosize: false, width, height, ...layout }, { ...BASE_CONFIG, ...config }).then(() => onReady?.(element));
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
    if (!element || data.length === 0 || !(element as { data?: unknown }).data) return;
    const opacities = data.map((trace) => {
      const { opacity = 1, meta } = trace as { opacity?: number; meta?: unknown };
      if (!highlighted) return opacity;
      return meta === highlighted ? opacity : opacity * 0.2;
    });
    void Plotly.restyle(element, { opacity: opacities } as never);
  }, [highlighted, data]);

  return <div ref={ref} className={`cmp-plot ${className}`} style={{ height }} />;
}
