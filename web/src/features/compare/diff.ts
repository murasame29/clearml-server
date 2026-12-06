// Task detail / hyper-parameter diff model (port of jsonToDiffConvertor + experiment-compare-base).
export type JsonValue = string | number | boolean | null | undefined | JsonValue[] | JsonObject;
export type JsonObject = { [key: string]: JsonValue };
type Container = JsonObject | JsonValue[];
type LinkValue = { dataDictionary: true; link: string; dataValue: string };

export const RENAME_MAP: Record<string, string> = {
  network_design: 'Network Design',
  uncommitted_changes: 'Uncommitted Changes',
  installed_packages: 'Python Packages',
  setup_shell_script: 'Setup Shell Script',
  ' input models': 'Input Models',
  ' output models': 'Output Models',
  model: 'Model',
  source: 'Source',
  ' default': 'Default',
  augmentation: 'Augmentation',
  filtering: 'Filtering',
  iteration: 'Iteration',
  labels_enumeration: 'Labels Enumeration',
  mapping: 'Mapping',
  view: 'View',
  _legacy: 'General',
  container: 'Container',
};

const MAX_ROWS_FOR_SMART_COMPARE = 20000;

/** Tells whether a value is a link cell produced by the details reverter. */
export const isLink = (value: unknown): value is LinkValue =>
  typeof value === 'object' && value !== null && 'dataDictionary' in value && value.dataDictionary === true;

const isContainer = (value: JsonValue): value is Container => value !== null && typeof value === 'object';
const isObject = (value: JsonValue): value is JsonObject => isContainer(value) && !Array.isArray(value);
const childOf = (value: Container, key: string): JsonValue => (Array.isArray(value) ? value[Number(key)] : value[key]);

/** Structural equality of two JSON values. */
export function deepEqual(a: JsonValue, b: JsonValue): boolean {
  if (a === b) return true;
  if (!isContainer(a) || !isContainer(b)) return false;
  if (Array.isArray(a) !== Array.isArray(b)) return false;
  const keysA = Object.keys(a);
  const keysB = Object.keys(b);
  if (keysA.length !== keysB.length) return false;
  return keysA.every((key) => key in b && deepEqual(childOf(a, key), childOf(b, key)));
}

/* eslint-disable no-restricted-syntax -- LCS table walk: index cursors and in-place row building keep 20k-line inputs linear in memory. */
/** Star alignment of line lists against the first list: unmatched lines become undefined so rows line up. */
export function alignLines(lists: string[][]): (string | undefined)[][] {
  if (lists.length < 2) return lists.map((list) => [...list]);
  const base = lists[0];
  if (lists.some((list) => list.length > MAX_ROWS_FOR_SMART_COMPARE) || lists.some((list) => list.length * base.length > 4_000_000)) {
    return lists.map((list) => [...list]);
  }
  const inserts: string[][][] = lists.map(() => Array.from({ length: base.length + 1 }, (): string[] => []));
  const matched: (string | undefined)[][] = lists.map(() => new Array<string | undefined>(base.length).fill(undefined));
  matched[0] = [...base];
  for (let k = 1; k < lists.length; k += 1) {
    const other = lists[k];
    const n = base.length;
    const m = other.length;
    const table = Array.from({ length: n + 1 }, () => new Uint32Array(m + 1));
    for (let i = n - 1; i >= 0; i -= 1) {
      for (let j = m - 1; j >= 0; j -= 1) {
        table[i][j] = base[i] === other[j] ? table[i + 1][j + 1] + 1 : Math.max(table[i + 1][j], table[i][j + 1]);
      }
    }
    let i = 0;
    let j = 0;
    while (i < n && j < m) {
      if (base[i] === other[j]) {
        matched[k][i] = other[j];
        i += 1;
        j += 1;
      } else if (table[i + 1][j] >= table[i][j + 1]) {
        i += 1;
      } else {
        inserts[k][i].push(other[j]);
        j += 1;
      }
    }
    while (j < m) {
      inserts[k][n].push(other[j]);
      j += 1;
    }
  }
  const result: (string | undefined)[][] = lists.map(() => []);
  for (let gap = 0; gap <= base.length; gap += 1) {
    const size = Math.max(...inserts.map((list) => list[gap].length));
    for (let k = 0; k < lists.length; k += 1) {
      for (let s = 0; s < size; s += 1) result[k].push(inserts[k][gap][s]);
    }
    if (gap < base.length) for (let k = 0; k < lists.length; k += 1) result[k].push(matched[k][gap]);
  }
  result.forEach((list) => {
    while (list.length > 0 && list[list.length - 1] === undefined) list.pop();
  });
  return result;
}
/* eslint-enable no-restricted-syntax */

function splitLines(value: unknown): string[] {
  return typeof value === 'string' ? value.split('\n') : [];
}

function crc(text: string): string {
  const hash = Array.from({ length: text.length }, (_, i) => text.charCodeAt(i)).reduce((acc, code) => (Math.imul(acc, 31) + code) | 0, 0);
  return (hash >>> 0).toString(16);
}

const NA = 'N/A';

function pad(value: number) {
  return String(value).padStart(2, '0');
}

/** Formats a date like the official details view, "Jan 5 2024 13:07". */
export function formatDetailDate(value?: string | null): string {
  if (!value) return NA;
  const date = new Date(value.endsWith('Z') || /[+-]\d\d:\d\d$/.test(value) ? value : `${value}Z`);
  if (Number.isNaN(date.getTime())) return NA;
  const month = date.toLocaleString('en-US', { month: 'short' });
  return `${month} ${date.getDate()} ${date.getFullYear()} ${date.getHours()}:${pad(date.getMinutes())}`;
}

/** Port of the official duration pipe: the two most significant units, such as "1:05h". */
export function durationPipe(value?: number | null): string {
  if (!value && value !== 0) return '';
  if (value === 0) return '>1 s';
  const days = Math.floor(value / 86400);
  const hours = Math.floor((value % 86400) / 3600) % 100;
  const minutes = Math.floor((value % 3600) / 60) % 100;
  const seconds = Math.floor(value % 60) % 100;
  if (days) return hours ? `${days}:${pad(hours)}d` : `${days}d`;
  if (hours) return minutes ? `${hours}:${pad(minutes)}h` : `${hours}h`;
  if (minutes) return seconds ? `${minutes}:${pad(seconds)}m` : `${minutes}m`;
  return seconds ? `${seconds}s` : 's';
}

// ---- raw API task -> details structure (experiment-details-reverter) ----
type RawModel = { id?: string; name?: string; framework?: string; project?: { id?: string }; design?: JsonValue };
type RawModelRef = { name: string; model?: RawModel };
type RawArtifact = {
  key: string; uri?: string; content_size?: number; hash?: string; timestamp?: number; mode?: string;
  display_data?: [string, JsonValue][]; type_data?: { preview?: string; content_type?: string; data_hash?: string };
  [field: string]: JsonValue;
};
type ConfigItem = { name?: string; type?: string; value?: string; description?: string };

/** Fields of `tasks.get_all_ex` that the details comparison reads. */
export type RawTask = {
  id: string; name: string; status: string; last_iteration?: number; last_update?: string; last_change?: string;
  created?: string; started?: string; completed?: string; active_duration?: number;
  status_message?: string; status_reason?: string; last_worker?: string;
  project?: { id?: string; name?: string }; tags?: string[]; system_tags?: string[];
  user?: { name?: string }; parent?: { name?: string };
  runtime?: Record<string, JsonValue>;
  models?: { input?: RawModelRef[]; output?: RawModelRef[] };
  execution?: { queue?: { name?: string; display_name?: string }; artifacts?: RawArtifact[] };
  script?: {
    binary?: string; repository?: string; working_dir?: string; entry_point?: string; branch?: string; version_num?: string; tag?: string;
    diff?: string | string[]; requirements?: { pip?: string | string[] };
  };
  container?: { image?: string; arguments?: string; setup_shell_script?: string };
  configuration?: Record<string, ConfigItem>;
};

function revertModelInput(model: RawModelRef): JsonObject {
  return {
    name: model.model?.name,
    id: { dataDictionary: true, link: `/projects/${model.model?.project?.id || '*'}/models/${model.model?.id}`, dataValue: model.model?.id },
    framework: model.model?.framework,
  };
}

function revertNetworkDesign(model: RawModel | undefined): JsonValue {
  const nested = isObject(model?.design) ? model.design.design : undefined;
  const design = nested ?? model?.design;
  return typeof design === 'string' ? design.split('\n') : {};
}

function revertModels(models: RawModelRef[] = []): JsonObject {
  return Object.fromEntries(models.map((model) => [model.name, { model: revertModelInput(model), network_design: revertNetworkDesign(model.model) }]));
}

const tooLarge = (lines: string[], source: string): string[] =>
  (lines.length < 3000 && (lines[0]?.length ?? 0) < 3000 ? lines : [`** Content is too large to display. Hash: ${crc(source)}`]);

function revertArtifact(artifact: RawArtifact): JsonObject {
  const { uri, content_size: size, hash, display_data: display, type_data: typeData, timestamp: _t, mode: _m, key: _k, ...rest } = artifact;
  const preview = typeData?.preview ? typeData.preview.trim().split('\n') : [];
  const typed: JsonObject = typeData
    ? { 'content type': typeData.content_type || '', preview: tooLarge(preview, typeData.preview ?? ''), 'data hash': typeData.data_hash || '' }
    : {};
  return {
    ...rest, 'file size': size, 'file hash': hash, 'file path': { dataDictionary: true, link: uri, dataValue: uri },
    ...typed,
    ...Object.fromEntries(display ?? []),
  };
}

const toLines = (value: string | string[]): string[] => (Array.isArray(value) ? value : value.split('\n'));

function revertExecution(task: RawTask): JsonObject {
  const rawPip = task.script?.requirements?.pip;
  const pip = rawPip === undefined ? undefined : toLines(rawPip).filter((row) => !row.startsWith('#') && row.length > 0);
  const rawDiff = task.script?.diff;
  const diff = rawDiff ? tooLarge(toLines(rawDiff), Array.isArray(rawDiff) ? rawDiff.join(',') : rawDiff) : rawDiff;
  const script = task.script;
  return {
    source: script ? { binary: script.binary, repository: script.repository, working_dir: script.working_dir, script_path: script.entry_point, branch: script.branch, commit_id: script.version_num, tag_name: script.tag || '' } : undefined,
    uncommitted_changes: diff,
    installed_packages: pip,
    container: { image: task.container?.image || '', arguments: task.container?.arguments || '', setup_shell_script: task.container?.setup_shell_script?.split('\n') || [] },
  };
}

function revertInfo(task: RawTask): JsonObject {
  const runtime = Object.fromEntries(Object.entries(task.runtime ?? {}).filter(([key]) => !key.startsWith('_')).map(([key, value]) => [key.replace(/_/g, ' '), value]));
  return {
    archive: (task.system_tags ?? []).includes('archived') ? 'Yes' : 'No',
    'changed at': formatDetailDate(task.last_change),
    'last iteration': task.last_iteration || NA,
    'status message': task.status_message || NA,
    'status reason': task.status_reason || NA,
    'created at': formatDetailDate(task.created),
    'started at': formatDetailDate(task.started),
    'last update at': formatDetailDate(task.last_update),
    'completed at': formatDetailDate(task.completed),
    'run time': durationPipe(task.active_duration) || NA,
    queue: task.execution?.queue?.display_name || task.execution?.queue?.name || NA,
    worker: task.last_worker || NA,
    'created by': task.user?.name || NA,
    'parent task': task.parent?.name || NA,
    project: task.project?.name || NA,
    ...runtime,
  };
}

export type TaskDetails = {
  id: string; name: string; status: string; last_iteration?: number; last_update?: string;
  project?: { id?: string; name?: string }; tags: string[]; system_tags: string[];
  execution: JsonObject; artifacts: JsonObject; configuration: Record<string, ConfigItem>; info: JsonObject;
};

/** Converts a raw task into the sections shown by the details comparison. */
export function revertTaskDetails(task: RawTask): TaskDetails {
  const artifacts: JsonObject = {
    ' input models': revertModels(task.models?.input),
    ' output models': revertModels(task.models?.output),
    ...Object.fromEntries((task.execution?.artifacts ?? []).map((artifact) => [artifact.key, revertArtifact(artifact)])),
  };
  const configuration = Object.fromEntries(Object.entries(task.configuration ?? {}).map(([key, value]) => [key === 'design' && value.type === 'legacy' ? 'General' : key, value]));
  return {
    id: task.id, name: task.name, status: task.status, last_iteration: task.last_iteration, last_update: task.last_update,
    project: task.project, tags: task.tags ?? [], system_tags: task.system_tags ?? [],
    execution: revertExecution(task), artifacts, configuration, info: revertInfo(task),
  };
}

// ---- converted structure used for diffing ----
function convertInstalledPackages(packages: JsonValue): JsonValue {
  if (!packages) return {};
  if (!Array.isArray(packages)) return packages;
  return Object.fromEntries(packages.map((row) => {
    const [key, value] = (typeof row === 'string' ? row : '').split(/ *== */);
    return [`hash_${key}`, `${key} : ${value || ''}`];
  }));
}

function convertUncommitted(diff: JsonValue): JsonValue {
  if (!diff) return {};
  if (!Array.isArray(diff)) return diff;
  const rows = diff.map(String);
  const headers = rows.flatMap((row, index) => (row.startsWith('diff --git') ? [index] : []));
  const preamble = rows.slice(0, headers[0] ?? rows.length).map((row, index): [string, string] => (
    row.startsWith('** Content is too large to display.') ? ['a_hash_', row] : [`hash_${String(index).padStart(6, '0')}`, row]
  ));
  const files = headers.map((start, n): [string, string[]] => [rows[start], rows.slice(start + 1, headers[n + 1] ?? rows.length)]);
  return { ...Object.fromEntries(preamble), ...Object.fromEntries(files) };
}

const keepOrder = (key: string) => ['augmentation', 'mapping', 'network_design', 'file content', 'preview', 'design', 'hyper-params'].includes(key);

function convertGeneric(value: JsonObject): JsonObject {
  return Object.fromEntries(Object.entries(value).map(([key, item]): [string, JsonValue] => {
    if (key === 'installed_packages') return [key, convertInstalledPackages(item)];
    if (key === 'uncommitted_changes') return [key, convertUncommitted(item)];
    if (key === 'network_design') return [key, item || []];
    if (isLink(item)) return [key, item];
    if (Array.isArray(item) && keepOrder(key)) return [key, item];
    if (Array.isArray(item) && item.every((entry) => !isContainer(entry))) return [key, item];
    if (isObject(item)) return [key, convertGeneric(item)];
    return [key, item];
  }));
}

type ConvertedTask = { id: string; execution: JsonObject; artifacts: JsonObject; configuration: JsonObject; info: JsonObject };

/** Builds the per-task trees compared by the details view, with multi-line values aligned line by line. */
export function convertDetails(tasks: TaskDetails[]): ConvertedTask[] {
  const base = tasks[0];
  const configKey = (key: string) => (key in base.configuration ? ' ' : '') + key;
  const keys = [...new Set(tasks.flatMap((task) => Object.keys(task.configuration)))];
  const alignedConfig = new Map(keys.map((key) => [key, alignLines(tasks.map((task) => splitLines(task.configuration[key]?.value)))]));
  const scripts = alignLines(tasks.map((task) => {
    const container = task.execution.container;
    const script = isObject(container) ? container.setup_shell_script : undefined;
    return Array.isArray(script) ? script.map(String) : [];
  }));
  const sections = [' input models', ' output models'] as const;
  const modelsOf = (task: TaskDetails, section: string): JsonObject => {
    const models = task.artifacts[section];
    return isObject(models) ? models : {};
  };
  const designOf = (task: TaskDetails, section: string, modelKey: string): string[] => {
    const model = modelsOf(task, section)[modelKey];
    const design = isObject(model) ? model.network_design : undefined;
    return Array.isArray(design) ? design.map(String) : [];
  };
  const alignedDesigns = new Map(sections.flatMap((section) => {
    const modelKeys = [...new Set(tasks.flatMap((task) => Object.keys(modelsOf(task, section))))];
    return modelKeys.map((modelKey): [string, (string | undefined)[][]] => [`${section}/${modelKey}`, alignLines(tasks.map((task) => designOf(task, section, modelKey)))]);
  }));

  return tasks.map((task, index) => {
    const configuration = Object.fromEntries([
      ...Object.entries(task.configuration).map(([name, item]): [string, JsonValue] => [configKey(name), item.value ? item.value.split('\n') : undefined]),
      ...keys.map((key): [string, JsonValue] => [configKey(key), alignedConfig.get(key)?.[index]]),
    ]);
    const execution = convertGeneric(task.execution);
    const container = execution.container;
    const withScript = isObject(container) ? { ...execution, container: { ...container, setup_shell_script: scripts[index] } } : execution;
    const artifacts = convertGeneric(task.artifacts);
    const alignedArtifacts = Object.fromEntries(Object.entries(artifacts).map(([section, models]): [string, JsonValue] => {
      if (!sections.some((name) => name === section) || !isObject(models)) return [section, models];
      return [section, Object.fromEntries(Object.entries(models).map(([modelKey, model]): [string, JsonValue] => (
        isObject(model) && 'network_design' in model ? [modelKey, { ...model, network_design: alignedDesigns.get(`${section}/${modelKey}`)?.[index] }] : [modelKey, model]
      )))];
    }));
    return { id: task.id, execution: withScript, artifacts: alignedArtifacts, configuration, info: convertGeneric(task.info) };
  });
}

export type HyperParams = Record<string, Record<string, { section: string; name: string; value: string; type?: string; description?: string }>>;

/** Builds the per-task hyper-parameter trees; keys missing from the base task get no leading space. */
export function convertParams(tasks: { id: string; hyperparams: HyperParams }[]): ConvertedParams[] {
  const base = tasks[0];
  return tasks.map((task) => ({
    id: task.id,
    hyperparams: Object.fromEntries(Object.entries(task.hyperparams ?? {}).map(([sectionName, section]) => [
      sectionName,
      Object.fromEntries(Object.entries(section).map(([paramName, param]) => {
        const inBase = Boolean(base.hyperparams?.[sectionName]?.[paramName]);
        return [(inBase ? ' ' : '') + paramName, param.value];
      })),
    ])),
  }));
}

type ConvertedParams = { id: string; hyperparams: JsonObject };

// ---- tree ----
const sortKeys = (obj: JsonObject) => Object.keys(obj).sort((a, b) => a.toLowerCase().localeCompare(b.toLowerCase()));

function mergeKeys(target: JsonObject, source: JsonValue): JsonObject {
  if (!isContainer(source) || isLink(source)) return target;
  Object.keys(source).forEach((key) => {
    const item = childOf(source, key);
    if (isContainer(item) && !isLink(item)) {
      const existing = target[key];
      target[key] = mergeKeys(isObject(existing) && !isLink(existing) ? existing : {}, item);
    } else if (!(key in target)) {
      target[key] = true;
    }
  });
  return target;
}

function sortedTemplate(template: JsonObject): JsonObject {
  return Object.fromEntries(sortKeys(template).map((key) => {
    const item = template[key];
    return [key, isObject(item) ? sortedTemplate(item) : item];
  }));
}

export type CompareRow = {
  key: string;
  path: string;
  level: number;
  hasChildren: boolean;
  parentPath: string;
  perTask: {
    value: JsonValue;
    existOnOrigin: boolean;
    existOnCompared: boolean;
    equalToOrigin: boolean;
    emptyCollapse: boolean;
  }[];
};

const getIn = (obj: JsonValue, path: string[]): JsonValue =>
  path.reduce<JsonValue>((current, key) => (isContainer(current) ? childOf(current, key) : undefined), obj);

const has = (obj: JsonValue, path: string[]): boolean =>
  path.every((key, index) => {
    const parent = getIn(obj, path.slice(0, index));
    return isContainer(parent) && key in parent;
  });

const isEmptyValue = (value: JsonValue): boolean => {
  if (!isContainer(value) || isLink(value)) return value === undefined;
  if (Object.keys(value).length === 0) return true;
  return !Array.isArray(value) && Object.values(value).every((item) => item === undefined);
};

function collectRows(tasks: JsonValue[], template: JsonObject, keysOf: (node: JsonObject, level: number) => string[]): CompareRow[] {
  const walk = (node: JsonObject, path: string[], level: number): CompareRow[] => keysOf(node, level).flatMap((key) => {
    const fullPath = [...path, key];
    const child = node[key];
    const hasChildren = isContainer(child) && !isLink(child);
    const origin = getIn(tasks[0], fullPath);
    const existOnOrigin = has(tasks[0], fullPath);
    const perTask = tasks.map((task, index) => {
      const value = getIn(task, fullPath);
      const existOnCompared = has(task, fullPath);
      return {
        value,
        existOnOrigin,
        existOnCompared,
        equalToOrigin: index === 0 || (deepEqual(value, origin) && existOnOrigin === existOnCompared),
        emptyCollapse: hasChildren && isEmptyValue(value),
      };
    });
    const row: CompareRow = { key, path: fullPath.join(','), level, hasChildren, parentPath: path.join(','), perTask };
    return isObject(child) && hasChildren ? [row, ...walk(child, fullPath, level + 1)] : [row];
  });
  return walk(template, [], 0);
}

const DETAIL_SECTIONS = ['artifacts', 'execution', 'configuration', 'info'] as const;

/** Rows of the details comparison tree for the converted tasks. */
export function buildDetailsRows(tasks: ConvertedTask[]): CompareRow[] {
  const template = Object.fromEntries(DETAIL_SECTIONS.map((section) => [
    section,
    sortedTemplate(tasks.reduce<JsonObject>((merged, task) => mergeKeys(merged, task[section]), {})),
  ]));
  return collectRows(tasks, template, (node, level) => (level === 0 ? [...DETAIL_SECTIONS] : Object.keys(node)));
}

/** Rows start at the hyper-parameter sections (the `hyperparams` root node is dropped like the official tree). */
export function buildParamRows(tasks: ConvertedParams[]): CompareRow[] {
  const merged = tasks.reduce<JsonObject>((acc, task) => mergeKeys(acc, { hyperparams: task.hyperparams }), {});
  const template = sortedTemplate(merged);
  return collectRows(tasks, template, (node) => Object.keys(node)).slice(1).map((row) => ({ ...row, level: row.level - 1 }));
}

/** True when any compared task differs from the base on this row (official `allPaths`). */
export const rowHasDiff = (row: CompareRow) => row.perTask.some((entry, index) => index > 0 && !entry.equalToOrigin);

/** Key prefix shown before a value; synthetic `hash_` keys show no prefix. */
export function hideHash(key: string): string {
  return key.startsWith('hash_') || key.startsWith('a_hash_') || key === '' ? '' : `${key} : `;
}

/** Title text of a key without the synthetic hash prefix. */
export const hideHashTitle = (key: string) => key.replace(/^.{0,5}hash_/, '');
