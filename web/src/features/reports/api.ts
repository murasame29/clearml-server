import { useInfiniteQuery, useQuery, useQueryClient } from '@tanstack/react-query';
import { api } from '../../lib/api';
import { canModify, useProjectLevel } from '../access/api';
import { EXCLUDED_KEY, escapeRegex, tagFilters, type ProjectRow } from '../projects/api';

const FIRST_PAGE: string | null = null;

export const REPORTS_PAGE_SIZE = 12;

export type ReportStatus = string;

export type IReport = {
  id: string;
  name: string;
  comment?: string;
  company?: { id?: string };
  project?: { id?: string; name?: string } | null;
  user?: { id?: string; name?: string };
  status?: ReportStatus;
  tags?: string[];
  system_tags?: string[];
  last_update?: string;
  report?: string;
  report_assets?: string[];
};

export type ReportSortField = 'last_update' | 'name';

export type ReportsQuery = {
  archive: boolean;
  orderBy: ReportSortField;
  desc: boolean;
  search: string;
  projectId?: string;
  userIds: string[];
  status: string[];
  tags: string[];
  tagsAll: boolean;
  enabled?: boolean;
};

/** Loads report cards page by page. */
export function useReportsPage(query: ReportsQuery) {
  const { archive, orderBy, desc, search, projectId, userIds, status, tags, tagsAll, enabled = true } = query;
  return useInfiniteQuery({
    queryKey: ['reports-page', { archive, orderBy, desc, search, projectId, userIds, status, tags, tagsAll }],
    enabled,
    initialPageParam: FIRST_PAGE,
    queryFn: async ({ pageParam }) => {
      const data = await api<{ tasks: IReport[]; scroll_id?: string }>('reports.get_all_ex', {
        only_fields: ['name', 'comment', 'company', 'tags', 'report', 'project.name', 'user.name', 'status', 'last_update', 'system_tags'],
        size: REPORTS_PAGE_SIZE,
        ...(projectId && projectId !== '*' ? { project: projectId } : {}),
        scroll_id: pageParam,
        allow_public: false,
        system_tags: [archive ? '__$and' : EXCLUDED_KEY, 'archived'],
        ...(userIds.length ? { user: userIds } : {}),
        ...(status.length ? { status } : {}),
        order_by: [desc ? `-${orderBy}` : orderBy],
        ...(tags.length ? { filters: { tags: tagFilters(tags, tagsAll) } } : {}),
        ...(search ? { _any_: { pattern: escapeRegex(search), fields: ['id', 'name', 'tags', 'project', 'comment', 'report'] } } : {}),
      });
      return { reports: data.tasks ?? [], scroll: data.scroll_id ?? null };
    },
    getNextPageParam: (last) => (last.reports.length < REPORTS_PAGE_SIZE ? undefined : last.scroll),
  });
}

/** Lists report tags. */
export function useReportTags() {
  return useQuery({
    queryKey: ['report-tags'],
    queryFn: async () => (await api<{ tags?: string[] }>('reports.get_tags', {})).tags ?? [],
    staleTime: 30_000,
  });
}

/** Loads one report. */
export function useReportDetail(id?: string) {
  return useQuery({
    queryKey: ['report-detail', id],
    enabled: Boolean(id),
    queryFn: async () => {
      const data = await api<{ tasks: IReport[] }>('reports.get_all_ex', {
        id: [id],
        only_fields: ['name', 'status', 'company.id', 'user.id', 'comment', 'report', 'tags', 'system_tags', 'report_assets', 'project.name'],
      });
      return data.tasks?.[0] ?? null;
    },
  });
}

/** Returns a function that refreshes the report queries. */
export function useInvalidateReports() {
  const client = useQueryClient();
  return () => Promise.all([
    client.invalidateQueries({ queryKey: ['reports-page'] }),
    client.invalidateQueries({ queryKey: ['reports'] }),
    client.invalidateQueries({ queryKey: ['report'] }),
    client.invalidateQueries({ queryKey: ['report-detail'] }),
    client.invalidateQueries({ queryKey: ['report-tags'] }),
    client.invalidateQueries({ queryKey: ['reports-projects'] }),
  ]);
}

/** True when a report is archived. */
export const isArchived = (report?: IReport | null) => Boolean(report?.system_tags?.includes('archived'));
/** True for example reports, which have no company. */
export const isExampleReport = (report?: IReport | null) => !report?.company?.id;

/** True when the report cannot be changed: an example, or a project where the caller only has view access. */
export function useReportReadOnly(report?: IReport | null): boolean {
  const level = useProjectLevel(report?.project?.id);
  return isExampleReport(report) || !canModify(level);
}
/** Project path of a report without the hidden .reports folder. */
export const projectPathName = (report: IReport) => (report.project?.name ?? '').replace(/\/?\.reports$/, '') || '';

export const reportsApi = {
  update: (id: string, changes: Partial<IReport>) => api<{ fields?: Partial<IReport> }>('reports.update', { task: id, ...changes }),
  move: (task: string, project: string | undefined, projectName: string | undefined) =>
    api<{ project_id: string }>('reports.move', { task, ...(project ? { project } : {}), ...(projectName ? { project_name: projectName } : {}) }),
  archive: (id: string) => api('reports.archive', { task: id }),
  unarchive: (id: string) => api('reports.unarchive', { task: id }),
  remove: (id: string) => api('reports.delete', { task: id }),
  publish: (id: string) => api<{ fields?: Partial<IReport> }>('reports.publish', { task: id }),
  create: (body: { name: string; comment?: string; project?: string }) => api<{ id: string; project_id: string }>('reports.create', body),
};

export type ReportProjectRow = ProjectRow;

const REPORT_ROOT_FIELDS = ['name', 'company', 'user', 'created', 'default_output_destination', 'basename', 'system_tags'];

/** Nested "Project view" of the reports feature: projects that hold reports (children_type=report). */
export function useReportProjectsPage(params: { parent?: string; search: string; orderBy: 'last_update' | 'basename'; desc: boolean; userIds: string[]; tags: string[]; tagsAll: boolean }) {
  const { parent, search, orderBy, desc, userIds, tags, tagsAll } = params;
  const hasParent = Boolean(parent && parent !== '*');
  return useInfiniteQuery({
    queryKey: ['reports-projects', { parent, search, orderBy, desc, userIds, tags, tagsAll }],
    initialPageParam: FIRST_PAGE,
    queryFn: async ({ pageParam }) => {
      const data = await api<{ projects: ProjectRow[]; scroll_id?: string }>('projects.get_all_ex', {
        ...(tags.length ? { children_tags_filter: tagFilters(tags, tagsAll) } : {}),
        stats_for_state: 'active',
        include_stats: true,
        shallow_search: !search && tags.length === 0,
        ...(!search ? { permission_roots_only: true } : {}),
        scroll_id: pageParam,
        size: 16,
        ...(userIds.length ? { active_users: userIds } : {}),
        order_by: ['featured', desc ? `-${orderBy}` : orderBy],
        only_fields: REPORT_ROOT_FIELDS,
        children_type: 'report',
        stats_with_children: true,
        ...(hasParent ? { parent: [parent] } : {}),
        ...(search ? { _any_: { pattern: escapeRegex(search), fields: ['id', 'basename', 'description'] } } : {}),
      });
      return { projects: data.projects ?? [], scroll: data.scroll_id ?? null };
    },
    getNextPageParam: (last) => (last.projects.length < 16 ? undefined : last.scroll),
  });
}
