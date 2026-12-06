import { api } from '../../../lib/api';
import { KINDS, PAGE_SIZE, type Kind } from './kinds';

export const EXCLUDE = '__$not';

export type SubProject = { id: string; name: string };

export type FeatureProject = {
  id: string;
  name: string;
  basename?: string;
  company?: { id?: string };
  tags?: string[];
  system_tags?: string[];
  last_update?: string;
  user?: { id: string; name?: string };
  sub_projects?: SubProject[] | null;
  stats?: {
    active?: {
      total_tasks?: number;
      completed_tasks_24h?: number;
      last_task_run?: string;
      status_count?: Record<string, number>;
    };
    datasets?: { count?: number; tags?: string[] };
  };
  dataset_stats?: { file_count?: number; total_size?: number };
  isRoot?: boolean;
};

export type ListParams = {
  kind: Kind;
  nested: boolean;
  projectId?: string;
  projectName?: string;
  orderBy: string;
  desc: boolean;
  search: string;
  tags: string[];
  tagsAnd: boolean;
  users: string[];
  size: number;
};

/** True for example projects, which have no company. */
export const isExample = (project?: { company?: { id?: string } }) => !project?.company?.id;

/** Tag filter of a `get_all_ex` request. */
export const tagsFilters = (and: boolean, tags: string[]) => ({
  [and ? 'all' : 'any']: {
    include: tags.filter((tag) => !tag.startsWith(EXCLUDE)),
    exclude: tags.filter((tag) => tag.startsWith(EXCLUDE)).map((tag) => tag.substring(EXCLUDE.length)),
  },
});

const escapeRegex = (value: string) => value.replace(/[.*+?^${}()|[\]\\/]/g, '\\$&');

function featureRequest(kind: Kind, nested: boolean, name: string | undefined, id: string | undefined) {
  const info = KINDS[kind];
  if (nested) {
    return {
      children_type: info.childrenType,
      shallow_search: true,
      ...(name ? { parent: [id] } : {}),
      search_hidden: false,
      stats_with_children: true,
    };
  }
  return {
    search_hidden: true,
    shallow_search: false,
    name: name ? `^${name}/${info.hiddenFolder}/` : `/\\${info.hiddenFolder}/`,
    system_tags: [info.systemTag],
    include_stats_filter: { system_tags: [info.systemTag], type: [info.taskType] },
    ...(kind === 'datasets' ? { include_dataset_stats: true } : {}),
    stats_with_children: false,
  };
}

/** Loads the name of a project. */
export async function fetchProjectName(id: string): Promise<{ id: string; name: string; basename?: string } | undefined> {
  const res = await api<{ projects: { id: string; name: string; basename?: string }[] }>('projects.get_all_ex', {
    id: [id],
    only_fields: ['name', 'basename'],
  });
  return res.projects?.[0];
}

/** Lists dataset or pipeline projects, with the selected project's own entry when nested. */
export async function fetchFeatureProjects(params: ListParams): Promise<{ projects: FeatureProject[]; hasMore: boolean }> {
  const { kind, nested, projectId, projectName, orderBy, desc, search, tags, tagsAnd, users, size } = params;
  const info = KINDS[kind];
  const selected = projectId && projectId !== '*' ? projectName : undefined;
  const body: Record<string, unknown> = {
    ...(!nested && tags.length > 0 ? { filters: { tags: tagsFilters(tagsAnd, tags) } } : {}),
    ...(nested && tags.length > 0 ? { children_tags_filter: tagsFilters(tagsAnd, tags) } : {}),
    stats_for_state: 'active',
    include_stats: true,
    ...(nested && !search ? { permission_roots_only: true } : {}),
    page: 0,
    page_size: size,
    ...(users.length > 0 ? { active_users: users } : {}),
    order_by: ['featured', `${desc ? '-' : ''}${orderBy}`],
    only_fields: ['name', 'company', 'user', 'created', 'default_output_destination', 'basename', 'system_tags', 'tags', 'last_update'],
    ...(search ? { _any_: { pattern: escapeRegex(search), fields: ['id', 'basename', 'description'] } } : {}),
    ...featureRequest(kind, nested, selected, projectId),
  };
  if (!nested && !search && tags.length === 0) body.shallow_search = false;
  const res = await api<{ projects: FeatureProject[] }>('projects.get_all_ex', body);
  const ownRoot = async (name: string): Promise<FeatureProject | undefined> => {
    const own = await api<{ projects: FeatureProject[] }>('projects.get_all_ex', {
      name: `^${escapeRegex(name)}/\\${info.hiddenFolder}$`,
      search_hidden: true,
      children_type: info.childrenType,
      include_stats: true,
      stats_with_children: true,
      stats_for_state: 'active',
      check_own_contents: true,
      only_fields: ['name', 'company', 'user', 'created', 'default_output_destination'],
    });
    return own.projects?.[0];
  };
  const fetched = res.projects ?? [];
  const root = nested && selected && !search ? await ownRoot(selected) : undefined;
  const base = selected?.split('/').at(-1);
  const projects = root ? [{ ...root, id: projectId ?? '', isRoot: true, sub_projects: null, name: `[${selected}]`, basename: `[${base}]` }, ...fetched] : fetched;
  return { projects, hasMore: (res.projects?.length ?? 0) >= size && size >= PAGE_SIZE };
}

/** Lists the tags of dataset or pipeline projects. */
export async function fetchProjectTags(kind: Kind, projectId?: string): Promise<string[]> {
  const res = await api<{ tags: string[] }>('projects.get_project_tags', {
    filter: { system_tags: [KINDS[kind].entity] },
    ...(projectId ? { projects: projectId === '*' ? [] : [projectId] } : {}),
  });
  return res.tags ?? [];
}

/** Lists users. */
export async function fetchUsers(): Promise<{ id: string; name: string }[]> {
  const res = await api<{ users: { id: string; name: string }[] }>('projects.get_user_names', { projects: [] });
  return res.users ?? [];
}

/** Updates project fields. */
export const updateProject = (id: string, changes: Record<string, unknown>) =>
  api('projects.update', { project: id, ...changes });

export type DeleteStats = {
  tasks: number;
  non_archived_tasks: number;
  models: number;
  non_archived_models: number;
  reports: number;
  non_archived_reports: number;
  pipelines: number;
  datasets: number;
};

/** Counts what deleting a project would remove. */
export const validateDelete = (id: string) => api<DeleteStats>('projects.validate_delete', { project: id });

/** Deletes a project. */
export const deleteProject = (id: string, deleteArtifacts: boolean) =>
  api<{ urls?: Record<string, string[]> }>('projects.delete', { project: id, delete_contents: true, delete_external_artifacts: deleteArtifacts });
