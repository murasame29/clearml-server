// URL builders mirroring the official webapp routes (app.routes.ts, experiment-routes.ts).
const ALL = '*';

const scope = (projectId?: string | null) => encodeURIComponent(projectId || ALL).replace('%2A', '*');

export const routes = {
  dashboard: () => '/dashboard',
  projects: () => '/projects',
  project: (projectId?: string | null) => `/projects/${scope(projectId)}`,
  subProjects: (projectId: string) => `/projects/${scope(projectId)}/projects`,
  projectOverview: (projectId: string) => `/projects/${scope(projectId)}/overview`,
  tasks: (projectId?: string | null) => `/projects/${scope(projectId)}/tasks`,
  task: (taskId: string, projectId?: string | null, tab = 'execution') => `/projects/${scope(projectId)}/tasks/${taskId}/${tab}`,
  compareTasks: (projectId: string | null | undefined, ids: string[]) => `/projects/${scope(projectId)}/compare-tasks;ids=${ids.join(',')}`,
  models: (projectId?: string | null) => `/projects/${scope(projectId)}/models`,
  model: (modelId: string, projectId?: string | null, tab = 'general') => `/projects/${scope(projectId)}/models/${modelId}/${tab}`,
  compareModels: (projectId: string | null | undefined, ids: string[]) => `/projects/${scope(projectId)}/compare-models;ids=${ids.join(',')}`,
  reports: () => '/reports',
  reportsInProject: (projectId: string) => `/reports/${scope(projectId)}/reports`,
  report: (reportId: string, projectId?: string | null) => `/reports/${scope(projectId)}/${reportId}`,
  datasets: () => '/datasets',
  dataset: (projectId: string) => `/datasets/simple/${scope(projectId)}/tasks`,
  pipelines: () => '/pipelines',
  pipeline: (projectId: string) => `/pipelines/${scope(projectId)}/tasks`,
  workers: () => '/workers-and-queues/workers',
  queues: () => '/workers-and-queues/queues',
  endpoints: () => '/endpoints/active',
  endpoint: (endpointId: string) => `/endpoints/active/${encodeURIComponent(endpointId)}`,
  settings: (section = 'profile') => `/settings/${section}`,
};
