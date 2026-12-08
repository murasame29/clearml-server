import { fireAndForget } from './async';

// Starts the chunks the first screen needs while sign-in runs, instead of after each lazy level renders.
// The import() targets match the lazy() calls, so the bundler shares the chunks.
const rules: [RegExp, () => Promise<unknown>][] = [
  [/^\/dashboard/, () => import('../pages/DashboardPage')],
  [/^\/projects\//, () => import('../routes/ProjectRoutes')],
  [/^\/reports/, () => import('../routes/ReportsRoutes')],
  [/^\/pipelines/, () => import('../routes/PipelinesRoutes')],
  [/^\/settings/, () => import('../pages/SettingsPage')],
  [/\/tasks\/[^/]+\/(output\/)?scalars/, () => import('../features/task-detail/ScalarsTab')],
  [/\/tasks\/[^/]+\/(output\/)?plots/, () => import('../features/task-detail/PlotsTab')],
  [/\/compare-(tasks|experiments)/, () => import('../features/compare/ComparePage')],
  [/\/compare-(tasks|experiments)[^/]*\/scalars\/graph/, () => import('../features/compare/ScalarGraphs')],
  [/\/tasks\/[^/]+\/(output\/)?scalars|\/compare-(tasks|experiments)[^/]*\/scalars\/graph/, () => import('plotly.js-basic-dist-min')],
];

/** Begins loading the code for `path` without waiting for it. */
export function preloadForPath(path: string): void {
  for (const [pattern, load] of rules) if (pattern.test(path)) fireAndForget(load);
}
