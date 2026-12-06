import { keepPreviousData, useQuery } from '@tanstack/react-query';
import { api } from './lib/api';
import type { Model, Project, Queue, ServerInfo, Task, Worker } from './lib/types';

function matches(value: string | undefined, search: string): boolean {
  return !search || (value ?? '').toLowerCase().includes(search.toLowerCase());
}

/** Lists projects with stats, filtered client-side by name or description. */
export function useProjects(search = '', pageSize = 100, userId?: string) {
  return useQuery({
    queryKey: ['projects', pageSize, 'stats', userId ?? ''],
    queryFn: async () => {
      const data = await api<{ projects: Project[] }>('projects.get_all_ex', {
        page: 0,
        page_size: pageSize,
        order_by: ['featured', '-last_update'],
        stats_for_state: 'active',
        include_stats: true,
        check_own_contents: true,
        include_stats_filter: { system_tags: ['-pipeline'] },
        ...(userId ? { active_users: [userId] } : {}),
      });
      return data.projects ?? [];
    },
    placeholderData: keepPreviousData,
    select: (projects) => projects.filter((project) => matches(project.name, search) || matches(project.description, search)),
  });
}

/** Loads one project by id. */
export function useProject(id?: string) {
  return useQuery({
    queryKey: ['project', id],
    enabled: Boolean(id),
    queryFn: async () => {
      const data = await api<{ project: Project }>('projects.get_by_id', { project: id });
      return data.project;
    },
  });
}

/** Lists tasks for the given filters. */
export function useTasks({
  search = '',
  project,
  pageSize = 100,
  type,
}: {
  search?: string;
  project?: string;
  pageSize?: number;
  type?: string[];
} = {}) {
  return useQuery({
    queryKey: ['tasks', project, pageSize, type],
    queryFn: async () => {
      const data = await api<{ tasks: Task[] }>('tasks.get_all_ex', {
        page: 0,
        page_size: pageSize,
        order_by: ['-last_update'],
        ...(project ? { project: [project] } : {}),
        ...(type ? { type } : {}),
      });
      return data.tasks ?? [];
    },
    placeholderData: keepPreviousData,
    select: (tasks) => tasks.filter((task) => matches(task.name, search) || matches(task.comment, search)),
  });
}

/** Loads one task by id. */
export function useTask(id?: string) {
  return useQuery({
    queryKey: ['task', id],
    enabled: Boolean(id),
    queryFn: async () => {
      const data = await api<{ tasks: Task[] }>('tasks.get_by_id_ex', { id });
      return data.tasks?.[0];
    },
  });
}

/** Lists models filtered client-side by name. */
export function useModels(search = '', pageSize = 100) {
  return useQuery({
    queryKey: ['models', pageSize],
    queryFn: async () => {
      const data = await api<{ models: Model[] }>('models.get_all_ex', {});
      return (data.models ?? []).slice(0, pageSize);
    },
    placeholderData: keepPreviousData,
    select: (models) => models.filter((model) => matches(model.name, search) || matches(model.framework, search)),
  });
}

/** Loads one model by id. */
export function useModel(id?: string) {
  return useQuery({
    queryKey: ['model', id],
    enabled: Boolean(id),
    queryFn: async () => {
      const data = await api<{ models: Model[] }>('models.get_by_id_ex', { id });
      return data.models?.[0];
    },
  });
}

/** Lists all queues. */
export function useQueues() {
  return useQuery({
    queryKey: ['queues'],
    queryFn: async () => {
      const data = await api<{ queues: Queue[] }>('queues.get_all', {});
      return data.queues ?? [];
    },
    refetchInterval: 15_000,
  });
}

/** Lists all workers. */
export function useWorkers() {
  return useQuery({
    queryKey: ['workers'],
    queryFn: async () => {
      const data = await api<{ workers: Worker[] }>('workers.get_all', {});
      return data.workers ?? [];
    },
    refetchInterval: 15_000,
  });
}

/** Lists reports, optionally limited to one user. */
export function useReports(search = '', pageSize = 100, userId?: string) {
  return useQuery({
    queryKey: ['reports', pageSize, userId ?? ''],
    queryFn: async () => {
      const data = await api<{ tasks: Task[] }>('reports.get_all_ex', { order_by: ['-last_update'], page: 0, page_size: pageSize, only_fields: ['name', 'comment', 'company', 'tags', 'report_assets', 'status', 'user.name', 'system_tags', 'last_update', 'project.name'], ...(userId ? { user: [userId] } : {}) });
      return (data.tasks ?? [])
        .slice()
        .sort((a, b) => Date.parse(b.last_update ?? '') - Date.parse(a.last_update ?? ''))
        .slice(0, pageSize);
    },
    placeholderData: keepPreviousData,
    select: (reports) => reports.filter((report) => matches(report.name, search) || matches(report.comment, search)),
  });
}

/** Loads one report by id. */
export function useReport(id?: string) {
  return useQuery({
    queryKey: ['report', id],
    enabled: Boolean(id),
    queryFn: async () => {
      const data = await api<{ tasks: Task[] }>('tasks.get_by_id_ex', { id });
      return data.tasks?.[0];
    },
  });
}

/** Reads the server version information. */
export function useServerInfo() {
  return useQuery({
    queryKey: ['server-info'],
    queryFn: () => api<ServerInfo>('server.info', {}),
    staleTime: 5 * 60_000,
  });
}
