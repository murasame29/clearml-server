import { useInfiniteQuery, useQuery, useQueryClient } from '@tanstack/react-query';
import { api } from '../../lib/api';
import type { Project } from '../../lib/types';

const FIRST_PAGE: string | null = null;

export const PROJECTS_PAGE_SIZE = 16;

export type SubProject = { id: string; name?: string };

export type ProjectRow = Omit<Project, 'sub_projects'> & {
  sub_projects?: Array<string | SubProject> | null;
  default_output_destination?: string;
  hidden?: boolean;
  isRoot?: boolean;
  own_tasks?: number;
  own_models?: number;
  stats?: Project['stats'] & { active?: { status_count?: Record<string, number> } };
};

export type SortField = 'last_update' | 'basename' | 'name';

export type ProjectsQuery = {
  parent?: string;
  search: string;
  orderBy: SortField;
  desc: boolean;
  userIds: string[];
  tags: string[];
  tagsAll: boolean;
  showHidden: boolean;
  enabled?: boolean;
};

export const EXCLUDED_KEY = '__$not';

/** getTagsFilters from tableParamEncode: excluded tags carry the "__$not" prefix. */
export function tagFilters(tags: string[], all: boolean) {
  return {
    [all ? 'all' : 'any']: {
      include: tags.filter((tag) => !tag.startsWith(EXCLUDED_KEY)),
      exclude: tags.filter((tag) => tag.startsWith(EXCLUDED_KEY)).map((tag) => tag.slice(EXCLUDED_KEY.length)),
    },
  };
}

/** Escapes regular expression characters. */
export function escapeRegex(value: string) {
  return value.replace(/[.*+?^${}()|[\]\\]/g, '\\$&');
}

const ROOT_ONLY_FIELDS = ['name', 'company', 'user', 'created', 'default_output_destination', 'basename', 'system_tags'];

/** Mirrors CommonProjectsEffects.getAllProjects (webapp-common/projects). */
export function useProjectsPage(query: ProjectsQuery) {
  const { parent, search, orderBy, desc, userIds, tags, tagsAll, showHidden, enabled = true } = query;
  const hasParent = Boolean(parent && parent !== '*');
  return useInfiniteQuery({
    queryKey: ['projects-page', { parent, search, orderBy, desc, userIds, tags, tagsAll, showHidden }],
    enabled,
    initialPageParam: FIRST_PAGE,
    queryFn: async ({ pageParam }) => {
      const statsFilter = showHidden ? undefined : { system_tags: ['-pipeline', '-dataset', '-Annotation', '-report'] };
      const filterTags = tags.length > 0;
      const data = await api<{ projects: ProjectRow[]; scroll_id?: string }>('projects.get_all_ex', {
        ...(filterTags ? { filters: { tags: tagFilters(tags, tagsAll) } } : {}),
        stats_for_state: 'active',
        include_stats: true,
        ...(statsFilter ? { include_stats_filter: statsFilter } : {}),
        shallow_search: !search && !filterTags,
        ...(!search ? { permission_roots_only: true } : {}),
        ...(hasParent ? { parent: [parent] } : {}),
        scroll_id: pageParam,
        size: PROJECTS_PAGE_SIZE,
        ...(userIds.length ? { active_users: userIds } : {}),
        ...(showHidden ? { search_hidden: true } : {}),
        order_by: ['featured', desc ? `-${orderBy}` : orderBy],
        only_fields: ROOT_ONLY_FIELDS,
        ...(search ? { _any_: { pattern: escapeRegex(search), fields: ['id', 'basename', 'description'] } } : {}),
      });
      return { projects: data.projects ?? [], scroll: data.scroll_id ?? null };
    },
    getNextPageParam: (last) => (last.projects.length < PROJECTS_PAGE_SIZE ? undefined : last.scroll),
  });
}

/** The selected project's own stats card, shown first ("[Project]" folder) in the official list. */
export function useProjectDetail(id?: string, ownOnly = false, enabled = true) {
  return useQuery({
    queryKey: ['project-ex', id, ownOnly],
    enabled: enabled && Boolean(id) && id !== '*',
    queryFn: async () => {
      const data = await api<{ projects: ProjectRow[] }>('projects.get_all_ex', {
        id: [id],
        include_stats: true,
        stats_for_state: 'active',
        check_own_contents: true,
        ...(ownOnly ? { stats_with_children: false } : {}),
        include_stats_filter: { system_tags: ['-pipeline', '-dataset', '-Annotation', '-report'] },
      });
      return data.projects?.[0];
    },
  });
}

/** Lists project tags. */
export function useProjectTags() {
  return useQuery({
    queryKey: ['project-tags'],
    queryFn: async () => (await api<{ tags?: string[] }>('projects.get_project_tags', {})).tags ?? [],
    staleTime: 60_000,
  });
}

/** Lists users. */
export function useUsers() {
  return useQuery({
    queryKey: ['users-all'],
    queryFn: async () => (await api<{ users: Array<{ id: string; name?: string }> }>('users.get_all_ex', {})).users ?? [],
    staleTime: 60_000,
  });
}

/** Project path options for the "Create in" / "Move to" selectors (getTablesFilterProjectsOptions). */
export function useProjectOptions(search: string, enabled = true) {
  return useInfiniteQuery({
    queryKey: ['project-options', search],
    enabled,
    initialPageParam: FIRST_PAGE,
    queryFn: async ({ pageParam }) => {
      const data = await api<{ projects: Array<{ id: string; name: string; company?: { id?: string } }>; scroll_id?: string }>('projects.get_all_ex', {
        order_by: ['name'],
        size: 15,
        scroll_id: pageParam,
        only_fields: ['name', 'company'],
        allow_public: false,
        search_hidden: false,
        ...(search ? { _any_: { pattern: escapeRegex(search), fields: ['name'] } } : {}),
      });
      return { projects: data.projects ?? [], scroll: data.scroll_id ?? null };
    },
    getNextPageParam: (last) => (last.projects.length < 15 ? undefined : last.scroll),
  });
}

/** Returns a function that refreshes the project queries. */
export function useInvalidateProjects() {
  const client = useQueryClient();
  return () => Promise.all([
    client.invalidateQueries({ queryKey: ['projects-page'] }),
    client.invalidateQueries({ queryKey: ['projects'] }),
    client.invalidateQueries({ queryKey: ['project'] }),
    client.invalidateQueries({ queryKey: ['project-ex'] }),
    client.invalidateQueries({ queryKey: ['project-options'] }),
  ]);
}

export type DeleteStats = {
  experiments: { total: number; archived: number; unarchived: number };
  models: { total: number; archived: number; unarchived: number };
  reports: { total: number; archived: number; unarchived: number };
  pipelines: { total: number; archived?: number; unarchived: number };
  datasets: { total: number; archived?: number; unarchived: number };
};

type ValidateDeleteResponse = {
  tasks: number; non_archived_tasks: number;
  models: number; non_archived_models: number;
  reports: number; non_archived_reports: number;
  pipelines: number; datasets: number;
};

/** Counts what deleting a project would remove. */
export async function validateProjectDelete(project: string): Promise<DeleteStats> {
  const res = await api<ValidateDeleteResponse>('projects.validate_delete', { project });
  return {
    experiments: { total: res.tasks, archived: res.tasks - res.non_archived_tasks, unarchived: res.non_archived_tasks },
    models: { total: res.models, archived: res.models - res.non_archived_models, unarchived: res.non_archived_models },
    reports: { total: res.reports, archived: res.reports - res.non_archived_reports, unarchived: res.non_archived_reports },
    pipelines: { total: res.pipelines, unarchived: res.pipelines },
    datasets: { total: res.datasets, unarchived: res.datasets },
  };
}

/** True when a project has no unarchived tasks or models. */
export const isDeletableProject = (stats: DeleteStats) => stats.experiments.unarchived + stats.models.unarchived === 0;

/** Text listing what a project delete would remove. */
export function deleteStatsBreakdown(stats: DeleteStats, subset: 'archived' | 'unarchived' | 'total', experimentCaption: string) {
  const errors = [
    stats.experiments[subset] > 0 ? `${stats.experiments[subset]} ${experimentCaption}${stats.experiments[subset] > 1 ? 's' : ''} ` : null,
    stats.models[subset] > 0 ? `${stats.models[subset]} models ` : null,
    (stats.pipelines[subset] ?? 0) > 0 ? `${stats.pipelines[subset]} pipelines ` : null,
    (stats.datasets[subset] ?? 0) > 0 ? `${stats.datasets[subset]} datasets ` : null,
    stats.reports[subset] > 0 ? `${stats.reports[subset]} reports` : null,
  ].filter((entry): entry is string => entry !== null);
  const first = errors.slice(0, -2);
  const last = errors.slice(-2);
  return [...first, last.join(' and ')].join(', ');
}

/** Last part of a project path. */
export const shortName = (name: string) => name.split('/').filter(Boolean).at(-1) ?? name;
/** Parent path of a project, or "Projects root". */
export const locationOf = (name: string) => {
  const parts = name.split('/').filter(Boolean);
  return parts.length > 1 ? parts.slice(0, -1).join('/') : 'Projects root';
};

export const OUTPUT_DEST_PATTERN = /^(s3:\/\/[^/\s]+(\/.*)?|gs:\/\/[^/\s]+(\/.*)?|azure:\/\/.+|file:\/\/.+|https?:\/\/.+|\/.+|[a-zA-Z]:\\.+)$/;
