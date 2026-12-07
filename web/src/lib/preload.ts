import { fireAndForget } from './async';

// Starts the chunks the first screen needs while sign-in runs, instead of after each lazy level renders.
// The import() targets match the lazy() calls, so the bundler shares the chunks.
const rules: [RegExp, () => Promise<unknown>][] = [
  [/^\/dashboard/, () => import('../pages/DashboardPage')],
  [/^\/projects\//, () => import('../routes/ProjectRoutes')],
  [/^\/reports/, () => import('../routes/ReportsRoutes')],
  [/^\/datasets/, () => import('../routes/DatasetsRoutes')],
  [/^\/pipelines/, () => import('../routes/PipelinesRoutes')],
  [/^\/workers-and-queues/, () => import('../routes/WorkersQueuesRoutes')],
  [/^\/endpoints/, () => import('../routes/EndpointsRoutes')],
  [/^\/settings/, () => import('../pages/SettingsPage')],
  [/\/tasks\/[^/]+\/(output\/)?scalars/, () => import('../features/task-detail/ScalarsTab')],
  [/\/tasks\/[^/]+\/(output\/)?plots/, () => import('../features/task-detail/PlotsTab')],
  [/\/compare-(tasks|experiments)/, () => import('../features/compare/ComparePage')],
  [/\/compare-(tasks|experiments)[^/]*\/scalars\/graph/, () => import('../features/compare/ScalarGraphs')],
  // Screens that draw plotly charts on first paint.
  [/\/tasks\/[^/]+\/(output\/)?(scalars|plots)|\/compare-[^/]*\/(scalars\/graph|plots|hyper-params\/graph)|\/overview$|\/workloads$|^\/workers-and-queues|^\/endpoints/, () => import('plotly.js-dist-min')],
];

/** Begins loading the code for `path` without waiting for it. */
export function preloadForPath(path: string): void {
  for (const [pattern, load] of rules) if (pattern.test(path)) fireAndForget(load);
}
