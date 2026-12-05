import { keepPreviousData, useQuery } from '@tanstack/react-query';
import { api } from '../../lib/api';
import { convertDetails, convertParams, revertTaskDetails, type Dict, type HyperParams, type TaskDetails } from './diff';

export type HyperParamsMap = HyperParams;

export const LIMITED_VIEW_LIMIT = 10;

const DETAILS_FIELDS = [
  'id', 'name', 'type', 'status', 'last_update', 'project.name', 'models.input.name', 'models.output.name',
  'models.output.model.name', 'models.output.model.uri', 'models.output.model.framework', 'models.output.model.design',
  'models.input.model.name', 'models.input.model.uri', 'models.input.model.framework', 'models.input.model.labels',
  'models.input.model.design', 'execution.artifacts', 'container', 'script', 'tags', 'system_tags', 'published',
  'last_iteration', 'configuration', 'last_change', 'completed', 'created', 'user.name', 'parent.name',
  'execution.queue.name', 'execution.queue.display_name', 'active_duration', 'started', 'status_message', 'status_reason',
  'last_worker', 'runtime',
];

const PARAMS_FIELDS = ['id', 'name', 'type', 'status', 'last_iteration', 'last_update', 'project.name', 'completed', 'tags', 'hyperparams'];

export type LegendTask = {
  id: string;
  name: string;
  tags?: string[];
  system_tags?: string[];
  project?: { id?: string; name?: string };
  last_update?: string;
  created?: string;
};

type TasksResponse = { tasks: Dict[] };

const inOrder = <T extends { id: string }>(ids: string[], tasks: T[]) =>
  ids.map((id) => tasks.find((task) => task.id === id)).filter((task): task is T => Boolean(task));

export function useLegendTasks(ids: string[], tick: number) {
  return useQuery({
    queryKey: ['compare', 'legend', ids, tick],
    enabled: ids.length > 0,
    placeholderData: keepPreviousData,
    queryFn: async () => {
      const data = await api<TasksResponse>('tasks.get_all_ex', {
        id: ids,
        only_fields: ['name', 'tags', 'project', 'system_tags', 'last_update', 'created'],
      });
      return inOrder(ids, data.tasks as LegendTask[]);
    },
  });
}

export function useDetailsRaw(ids: string[], tick: number) {
  const limited = ids.slice(0, LIMITED_VIEW_LIMIT);
  return useQuery({
    queryKey: ['compare', 'details', limited, tick],
    enabled: limited.length > 0,
    placeholderData: keepPreviousData,
    queryFn: async () => {
      const data = await api<TasksResponse>('tasks.get_all_ex', { id: limited, only_fields: DETAILS_FIELDS });
      const tasks = inOrder(limited, data.tasks as { id: string }[]) as Dict[];
      const reverted: TaskDetails[] = tasks.map(revertTaskDetails);
      return { reverted, converted: convertDetails(reverted) };
    },
  });
}

export type ParamsTask = { id: string; name: string; status: string; last_iteration?: number; last_update?: string; project?: { name?: string }; tags: string[]; hyperparams: HyperParams };

export function useParamsRaw(ids: string[], tick: number) {
  const limited = ids.slice(0, LIMITED_VIEW_LIMIT);
  return useQuery({
    queryKey: ['compare', 'params', limited, tick],
    enabled: limited.length > 0,
    placeholderData: keepPreviousData,
    queryFn: async () => {
      const data = await api<TasksResponse>('tasks.get_all_ex', { id: limited, only_fields: PARAMS_FIELDS });
      const tasks = inOrder(limited, data.tasks as { id: string }[]).map((task) => {
        const raw = task as Dict;
        return { id: raw.id, name: raw.name, status: raw.status, last_iteration: raw.last_iteration, last_update: raw.last_update, project: raw.project, tags: raw.tags ?? [], hyperparams: (raw.hyperparams ?? {}) as HyperParams };
      }) as ParamsTask[];
      return { tasks, converted: convertParams(tasks) };
    },
  });
}

export type LastMetric = { metric: string; variant: string; value?: number; min_value?: number; max_value?: number };
export type MetricTask = {
  id: string; name: string; status?: string; tags?: string[]; project?: { name?: string };
  last_iteration?: number; last_update?: string; completed?: string;
  last_metrics?: Record<string, Record<string, LastMetric>>;
  hyperparams?: HyperParams;
};

export function useMetricTasks(ids: string[], tick: number, fields: string[], key: string) {
  return useQuery({
    queryKey: ['compare', key, ids, tick],
    enabled: ids.length > 0,
    placeholderData: keepPreviousData,
    queryFn: async () => {
      const data = await api<TasksResponse>('tasks.get_all_ex', { id: ids, only_fields: fields });
      return inOrder(ids, data.tasks as MetricTask[]);
    },
  });
}

export type MetricVariant = { metric: string; variant: string };

export function useMultiTaskMetrics(ids: string[], eventType: 'training_stats_scalar' | 'plot', tick: number) {
  return useQuery({
    queryKey: ['compare', 'metrics', eventType, ids, tick],
    enabled: ids.length > 0,
    placeholderData: keepPreviousData,
    queryFn: async () => {
      const data = await api<{ metrics: { metric: string; variants: string[] }[] }>('events.get_multi_task_metrics', {
        tasks: ids, event_type: eventType, model_events: false,
      });
      const list: MetricVariant[] = data.metrics.flatMap((entry) => entry.variants.map((variant) => ({ metric: entry.metric.replace(/^Summary$/, ' Summary'), variant })));
      return list.sort((a, b) => a.metric.localeCompare(b.metric, undefined, { sensitivity: 'base' }));
    },
  });
}

export type HistogramData = Record<string, Record<string, Record<string, { name: string; x: number[]; y: number[] }>>>;

export function useScalarHistogram(ids: string[], metrics: { metric: string; variants: string[] }[], key: string, tick: number) {
  return useQuery({
    queryKey: ['compare', 'histogram', ids, metrics, key, tick],
    enabled: ids.length > 0 && metrics.length > 0,
    placeholderData: keepPreviousData,
    queryFn: async () => {
      const data = await api<{ metrics: HistogramData }>('events.multi_task_scalar_metrics_iter_histogram', {
        tasks: ids, metrics, model_events: false, key,
      });
      return data.metrics ?? {};
    },
  });
}

export type SingleValueTask = { task: string; values: { metric: string; variant: string; value: number; timestamp?: number }[] };

export function useSingleValues(ids: string[], metrics: { metric: string; variants: string[] }[], tick: number) {
  return useQuery({
    queryKey: ['compare', 'single', ids, metrics, tick],
    enabled: ids.length > 0 && metrics.length > 0,
    placeholderData: keepPreviousData,
    queryFn: async () => {
      const data = await api<{ tasks: SingleValueTask[] }>('events.get_task_single_value_metrics', { tasks: ids, metrics, model_events: false });
      return data.tasks ?? [];
    },
  });
}

export type MultiPlots = Record<string, Record<string, Record<string, Record<string, { name?: string; plots: { plot_str?: string; iter?: number; metric?: string; variant?: string; task?: string }[] }>>>>;

export function useMultiPlots(ids: string[], metrics: { metric: string; variants: string[] }[], tick: number) {
  return useQuery({
    queryKey: ['compare', 'plots', ids, metrics, tick],
    enabled: ids.length > 0 && metrics.length > 0,
    placeholderData: keepPreviousData,
    queryFn: async () => {
      type Page = { plots: MultiPlots; returned: number; total: number; scroll_id?: string };
      const merged: MultiPlots = {};
      let scrollId: string | undefined;
      for (let page = 0; page < 20; page += 1) {
        const data = await api<Page>('events.get_multi_task_plots', {
          tasks: ids, model_events: false, metrics, last_iters_per_task_metric: true, iters: 1, ...(scrollId ? { scroll_id: scrollId } : {}),
        });
        Object.entries(data.plots ?? {}).forEach(([metric, variants]) => {
          merged[metric] = merged[metric] ?? {};
          Object.entries(variants).forEach(([variant, tasks]) => { merged[metric][variant] = { ...(merged[metric][variant] ?? {}), ...tasks }; });
        });
        scrollId = data.scroll_id;
        if (!(data.total < 10000 && data.returned > 0)) break;
      }
      return merged;
    },
  });
}

export type DebugSample = { task: string; metric: string; variant: string; iter: number; url: string; timestamp?: number; key?: string; type?: string };
export type DebugMetric = { metric: string; variants: { variant: string; iterations: { iter: number; events: DebugSample[] }[] }[] };

export function useDebugMetrics(ids: string[], tick: number) {
  return useQuery({
    queryKey: ['compare', 'debug-metrics', ids, tick],
    enabled: ids.length > 0,
    placeholderData: keepPreviousData,
    queryFn: async () => {
      const data = await api<{ metrics: { metric: string; variants: string[] }[] }>('events.get_multi_task_metrics', { tasks: ids, event_type: 'training_debug_image', model_events: false });
      return data.metrics;
    },
  });
}

export type ProjectLite = { id: string; name: string };
