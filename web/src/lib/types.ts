export type EntityRef = {
  id: string;
  name?: string;
};

export type User = {
  id: string;
  name?: string;
  role?: string;
  company?: EntityRef;
};

export type Project = {
  id: string;
  name: string;
  company?: { id?: string };
  basename?: string;
  description?: string;
  created?: string;
  last_update?: string;
  tags?: string[];
  system_tags?: string[];
  user?: EntityRef;
  featured?: number;
  sub_projects?: string[];
  stats?: {
    active?: {
      total_tasks?: number;
      completed_tasks_24h?: number;
      total_runtime?: number;
      status_count?: Record<string, number>;
    };
  };
};

export type Task = {
  id: string;
  name: string;
  company?: { id?: string } | string;
  type?: string;
  status?: string;
  status_message?: string;
  project?: EntityRef;
  created?: string;
  started?: string;
  completed?: string;
  last_update?: string;
  last_iteration?: number;
  active_duration?: number;
  tags?: string[];
  system_tags?: string[];
  comment?: string;
  report?: string;
  hyperparams?: Record<string, Record<string, HyperParam>>;
  configuration?: Record<string, unknown>;
  execution?: Record<string, unknown>;
  script?: Record<string, unknown>;
  output?: Record<string, unknown>;
  models?: { input?: Model[]; output?: Model[] };
  last_metrics?: Record<string, Record<string, LastMetricValue>>;
  metric_stats?: Record<string, { metric?: string; event_stats_by_type?: Record<string, unknown> }>;
  user?: EntityRef;
};

export type Model = {
  id: string;
  name: string;
  project?: EntityRef;
  task?: EntityRef;
  framework?: string;
  uri?: string;
  ready?: boolean;
  created?: string;
  last_update?: string;
  tags?: string[];
  system_tags?: string[];
  metadata?: Record<string, unknown>;
  labels?: Record<string, unknown>;
};

export type Queue = {
  id: string;
  name: string;
  display_name?: string;
  entries?: { task: string; added?: string }[];
  created?: string;
  last_update?: string;
  tags?: string[];
  metadata?: Record<string, unknown>;
};

export type Worker = {
  id: string;
  ip?: string;
  queues?: EntityRef[];
  last_activity_time?: string;
  task?: EntityRef;
  resources?: Record<string, unknown>;
};

export type ServerInfo = {
  version: string;
  build: string;
  commit: string;
  api_version: string;
};

export type ScalarSeries = {
  metric: string;
  variant: string;
  points: { x: number; y: number }[];
};

export type Plot = {
  metric?: string;
  variant?: string;
  plot?: unknown;
  plot_str?: string;
  iters?: number[];
  timestamps?: number[];
  task?: string;
};

export type DebugImage = {
  task?: string;
  metric?: string;
  variant?: string;
  iter?: number;
  timestamp?: number;
  url?: string;
};

/** One hyper-parameter of a task section. */
export type HyperParam = { section?: string; name?: string; value?: string; type?: string; description?: string };

/** Last reported values of one metric variant. */
export type LastMetricValue = { metric?: string; variant?: string; value?: number; min_value?: number; max_value?: number; [field: string]: unknown };
