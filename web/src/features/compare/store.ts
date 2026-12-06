import { useSyncExternalStore } from 'react';

export type ScalarSettings = {
  smoothWeight: number;
  smoothSigma: number;
  smoothType: 'any' | 'exponential' | 'gaussian' | 'runningAverage';
  xAxisType: 'iter' | 'timestamp' | 'iso_time';
  groupBy: 'metric' | 'none';
  showOriginals: boolean;
  lineWidth: number;
  selected: string[] | null;
};

export type ValueType = 'value' | 'min_value' | 'max_value';
export type MetricSel = { metric: string; variant: string; path: string; valueType: ValueType };

export type CompareState = {
  hideIdentical: boolean;
  showExtremes: boolean;
  showLegend: boolean;
  viewMode: Record<string, string>;
  scalar: ScalarSettings;
  selectedValueMetrics: string[] | null;
  selectedPlots: string[] | null;
  filters: { search: string; archived: boolean };
  hyper: { metrics: MetricSel[]; params: string[]; scatterMetric: MetricSel | null; scatterParam: string | null; hoverMetrics: MetricSel[]; hoverParams: string[] };
};

const store: { state: CompareState } = { state: {
  hideIdentical: false,
  showExtremes: false,
  showLegend: false,
  viewMode: { 'hyper-params': 'values', scalars: 'graph' },
  scalar: { smoothWeight: 0, smoothSigma: 2, smoothType: 'any', xAxisType: 'iter', groupBy: 'none', showOriginals: true, lineWidth: 1, selected: null },
  selectedValueMetrics: null,
  selectedPlots: null,
  filters: { search: '', archived: false },
  hyper: { metrics: [], params: [], scatterMetric: null, scatterParam: null, hoverMetrics: [], hoverParams: [] },
} };

const listeners = new Set<() => void>();

/** Merges a change into the compare page state and notifies subscribers. */
export function setCompareState(patch: Partial<CompareState>): void {
  store.state = { ...store.state, ...patch };
  listeners.forEach((listener) => listener());
}

/** Returns the current compare page state. */
export const getCompareState = () => store.state;

/** Subscribes to the compare page state. */
export function useCompareState(): CompareState {
  return useSyncExternalStore(
    (listener) => {
      listeners.add(listener);
      return () => { listeners.delete(listener); };
    },
    () => store.state,
  );
}
