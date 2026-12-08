import { format, parseISO } from 'date-fns';
import { api, apiUrl, getToken } from '../../lib/api';
import { withFallback } from '../../lib/async';

export type ModelRow = {
  id: string;
  name: string;
  comment?: string;
  framework?: string;
  uri?: string;
  ready?: boolean;
  created?: string;
  last_update?: string;
  last_change?: string;
  tags?: string[];
  system_tags?: string[];
  company?: { id?: string } | string;
  user?: { id?: string; name?: string };
  project?: { id?: string; name?: string };
  task?: { id?: string; name?: string; project?: { id?: string } };
  labels?: Record<string, number>;
  design?: unknown;
  parent?: { id?: string } | string;
  metadata?: Record<string, { key: string; type: string; value: string }>;
  [key: string]: unknown;
};

export type SortMeta = { field: string; order: 1 | -1 };
export type FilterState = Record<string, { value: string[]; matchMode?: 'AND' | 'OR' }>;

export const MODELS_PAGE_SIZE = 30;
export const EXCLUDED_PREFIX = '__$not';

const ONLY_FIELDS = ['company', 'created', 'last_change', 'last_update', 'framework', 'id', 'labels', 'name', 'ready', 'tags', 'system_tags', 'task.name', 'uri', 'user.name', 'parent', 'comment', 'project.name'];
const INFO_ONLY_FIELDS = [...ONLY_FIELDS, 'task.project', 'design', 'metadata'];

export type ListQuery = {
  projectId?: string;
  archived: boolean;
  search: string;
  sort: SortMeta[];
  filters: FilterState;
  metadataKeys: string[];
  ids?: string[];
};

/** Builds the `models.get_all_ex` request of the models list. */
export function buildListQuery(q: ListQuery, extra: Record<string, unknown> = {}) {
  const f = q.filters;
  const tags = f.tags?.value ?? [];
  const sysTags = f.system_tags?.value ?? [];
  const ready = f.ready?.value ?? [];
  const presetMs: Record<string, number> = { '1h': 3600e3, '24h': 86400e3, '7d': 7 * 86400e3, '30d': 30 * 86400e3 };
  const date = (f.last_update?.value ?? []).map((v) => (v.startsWith('preset:') ? `>=${new Date(Date.now() - (presetMs[v.slice(7)] ?? 0)).toISOString()}` : v));
  const body: Record<string, unknown> = {
    id: q.ids ?? [],
    ...(q.search ? { _any_: { pattern: q.search.replace(/[.*+?^${}()|[\]\\]/g, '\\$&'), fields: ['id', 'name', 'comment', 'system_tags'] } } : {}),
    project: f['project.name']?.value?.length ? f['project.name'].value : (!q.projectId || q.projectId === '*' ? undefined : [q.projectId]),
    size: MODELS_PAGE_SIZE,
    order_by: q.sort.map((s) => `${s.order === -1 ? '-' : ''}${s.field}`),
    system_tags: [q.archived ? 'archived' : '-archived', ...sysTags],
    only_fields: [...new Set([...ONLY_FIELDS, ...q.metadataKeys.map((k) => `metadata.${k}.value`)])],
    allow_public: false,
    include_subprojects: !f['project.name']?.value?.length,
    ...(tags.length ? { filters: { tags: { [f.tags?.matchMode === 'AND' ? 'all' : 'any']: { include: tags.filter((t) => !t.startsWith(EXCLUDED_PREFIX)), exclude: tags.filter((t) => t.startsWith(EXCLUDED_PREFIX)).map((t) => t.slice(EXCLUDED_PREFIX.length)) } } } } : {}),
    ...(f.framework?.value?.length ? { framework: f.framework.value } : {}),
    ...(f.users?.value?.length ? { user: f.users.value } : {}),
    ...(ready.length === 1 ? { ready: ready[0] === 'true' } : {}),
    ...(date.length ? { last_update: date } : {}),
    ...extra,
  };
  return body;
}

export type FetchResult = { models: ModelRow[]; scrollId: string | null; all?: ModelRow[] };

const isScrollBug = (error: unknown) => error instanceof Error && /Integer size parameter greater than 1/.test(error.message);

/** Fetches one page of the models list. */
export async function fetchModels(q: ListQuery, scrollId?: string | null, size = MODELS_PAGE_SIZE, refresh = false): Promise<FetchResult> {
  try {
    const data = await api<{ models: ModelRow[]; scroll_id?: string }>('models.get_all_ex', buildListQuery(q, { scroll_id: scrollId ?? null, refresh_scroll: refresh, size }));
    return { models: data.models ?? [], scrollId: data.scroll_id ?? null };
  } catch (error) {
    // Go server rejects numeric size when scroll_id is present; fall back to one unpaged request and page on the client.
    if (!isScrollBug(error)) throw error;
    const body = buildListQuery(q);
    delete body.size;
    const data = await api<{ models: ModelRow[] }>('models.get_all_ex', body);
    const all = data.models ?? [];
    return { models: all.slice(0, size), scrollId: null, all };
  }
}

/** Fetches every model matching the list query, for "select all". */
export async function fetchAllMatching(q: ListQuery, filtered: boolean) {
  const query: ListQuery = filtered ? q : { ...q, search: '', filters: {} };
  const onlyFields = ['name', 'ready', 'company.id', 'system_tags', 'uri', 'project.name', 'tags'];
  const listBody: Record<string, unknown> = { ...buildListQuery({ ...query, sort: [{ field: 'last_update', order: -1 }] }, { scroll_id: null, size: 1000 }), only_fields: onlyFields };
  const fetchPage = async (page: number, scroll: string | null, collected: ModelRow[]): Promise<ModelRow[]> => {
    const body = { ...buildListQuery({ ...query, sort: [{ field: 'last_update', order: -1 }] }, { scroll_id: scroll, size: 1000 }), only_fields: onlyFields };
    const res = await api<{ models: ModelRow[]; scroll_id?: string }>('models.get_all_ex', body);
    const all = [...collected, ...(res.models ?? [])];
    return (res.models?.length ?? 0) < 1000 || page + 1 >= 50 ? all : fetchPage(page + 1, res.scroll_id ?? null, all);
  };
  try {
    return await fetchPage(0, null, []);
  } catch (error) {
    if (!isScrollBug(error)) throw error;
    const { scroll_id: _scroll, size: _size, refresh_scroll: _refresh, ...plain } = listBody;
    return (await api<{ models: ModelRow[] }>('models.get_all_ex', plain)).models ?? [];
  }
}

/** Loads one model with all its fields. */
export async function fetchModelInfo(id: string) {
  const data = await api<{ models: ModelRow[] }>('models.get_by_id_ex', { id: [id], only_fields: INFO_ONLY_FIELDS });
  return data.models?.[0] ?? null;
}

/** Loads models by id, in the requested order. */
export async function fetchModelsByIds(ids: string[]) {
  const data = await api<{ models: ModelRow[] }>('models.get_by_id_ex', { id: ids, only_fields: [...INFO_ONLY_FIELDS, 'project', 'task'] });
  const map = new Map((data.models ?? []).map((m) => [m.id, m]));
  return ids.map((id) => map.get(id)).filter((m): m is ModelRow => Boolean(m));
}

/** Lists the frameworks used in a project. */
export const getFrameworks = async (projectId?: string) => (await api<{ frameworks: string[] }>('models.get_frameworks', { projects: projectId && projectId !== '*' ? [projectId] : [] })).frameworks ?? [];
/** Lists the model tags used in a project. */
export const getModelTags = async (projectId?: string) => (await api<{ tags: string[] }>('projects.get_model_tags', { projects: projectId && projectId !== '*' ? [projectId] : [] })).tags ?? [];
/** Lists the company tags, or none if they cannot be read. */
export const getCompanyTags = async () => (await withFallback(api<{ tags: string[] }>('organization.get_tags', {}), { tags: [] })).tags ?? [];
/** Lists the model metadata keys used in a project. */
export const getMetadataKeys = async (projectId?: string) => (await api<{ keys: string[] }>('projects.get_model_metadata_keys', projectId && projectId !== '*' ? { project: projectId, include_subprojects: true } : { include_subprojects: true })).keys ?? [];
/** Lists the users that created models in a project. */
export const getProjectUsers = async (projectId?: string) => (await api<{ users: { id: string; name: string }[] }>('projects.get_user_names', { projects: projectId && projectId !== '*' ? [projectId] : [], include_subprojects: true, active_only: false })).users ?? [];
/** Lists projects by name, for project pickers. */
export const getProjectsList = async (name?: string) => (await api<{ projects: { id: string; name: string }[] }>('projects.get_all_ex', { page: 0, page_size: 500, order_by: ['name'], only_fields: ['name'], ...(name ? { name } : {}), search_hidden: false })).projects ?? [];

/** Publishes models. */
export const publishModels = (ids: string[]) => api<{ succeeded?: unknown[]; failed?: { id: string; error?: { msg?: string; codes?: number[] } }[] }>('models.publish_many', { ids });
/** Archives models. */
export const archiveModels = (ids: string[]) => api<{ succeeded?: unknown[]; failed?: { id: string }[] }>('models.archive_many', { ids });
/** Restores models from the archive. */
export const unarchiveModels = (ids: string[]) => api<{ succeeded?: unknown[]; failed?: { id: string }[] }>('models.unarchive_many', { ids });
/** Moves models to an existing or a new project. */
export const moveModels = (ids: string[], project: { id?: string; name?: string }) => api<{ project_id?: string }>('models.move', { ids, project: project.id, project_name: project.name });
/** Deletes models. */
export const deleteModels = (ids: string[], force = false) => api<{ succeeded?: unknown[]; failed?: { id: string; error?: { msg?: string } }[] }>('models.delete_many', { ids, force });
/** Updates model fields with `models.update`. */
export const updateModel = (id: string, changes: Record<string, unknown>) => api<{ updated?: number; fields?: Record<string, unknown> }>('models.update', { model: id, ...changes });
/** Edits model fields with `models.edit`. */
export const editModel = (id: string, changes: Record<string, unknown>) => api<{ updated?: number }>('models.edit', { model: id, ...changes });
/** Adds or removes model tags. */
export const updateTags = (ids: string[], add?: string[], remove?: string[]) => api<{ updated?: number }>('models.update_tags', { ids, ...(add ? { add_tags: add } : {}), ...(remove ? { remove_tags: remove } : {}) });

/** Returns a download URL for a model file; no signing is needed for the file server. */
export function signedUrl(url: string): Promise<string> {
  return Promise.resolve(url);
}

/** True for model URIs on the local file system. */
export const isLocalFile = (uri?: string) => Boolean(uri && /^file:|^\/|^[a-zA-Z]:\\/.test(uri));
/** Company id of a model, or undefined for examples. */
export const companyId = (m?: ModelRow | null) => (typeof m?.company === 'string' ? m.company : m?.company?.id);
/** True when a model is archived. */
export const isArchived = (m?: ModelRow | null) => Boolean(m?.system_tags?.includes('archived'));

/** Adds an "s" when the count is not one. */
export function plural(n: number, word: string) {
  return `${n} ${word}${n === 1 ? '' : 's'}`;
}

export type DownloadCol = { field: string; name: string };
/** Downloads the full models table as CSV. */
export async function downloadFullTable(q: ListQuery, cols: DownloadCol[], maxItems = 1000) {
  const prep = await api<{ prepare_id: string }>('organization.prepare_download_for_get_all', {
    entity_type: 'model', only_fields: [], field_mappings: cols, ...buildListQuery(q, { size: maxItems, scroll_id: null }),
  });
  const token = getToken();
  const res = await fetch(`${apiUrl('organization.download_for_get_all')}?prepare_id=${encodeURIComponent(prep.prepare_id)}`, { headers: token ? { Authorization: `Bearer ${token}` } : {} });
  if (!res.ok) throw new Error(`Download failed (${res.status})`);
  saveBlob(await res.blob(), 'full-table.csv');
}

/** Saves a blob as a downloaded file. */
export function saveBlob(blob: Blob, name: string) {
  const url = URL.createObjectURL(blob);
  const a = document.createElement('a');
  a.href = url;
  a.download = name;
  a.click();
  window.setTimeout(() => URL.revokeObjectURL(url), 1000);
}

/** Formats a model timestamp like the official table. */
export function formatModelDate(value?: string | null) {
  if (!value) return 'NA';
  const date = parseISO(value);
  return Number.isNaN(date.getTime()) ? 'NA' : format(date, 'MMM d yyyy HH:mm');
}
