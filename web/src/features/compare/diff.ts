// Task detail / hyper-parameter diff model (port of jsonToDiffConvertor + experiment-compare-base).
export type Json = unknown;
export type Dict = Record<string, any>;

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

export const isLink = (value: unknown): value is { dataDictionary: true; link: string; dataValue: string } =>
  Boolean(value) && typeof value === 'object' && (value as Dict).dataDictionary === true;

const isObj = (value: unknown): value is Dict => value !== null && typeof value === 'object';

export function deepEqual(a: unknown, b: unknown): boolean {
  if (a === b) return true;
  if (!isObj(a) || !isObj(b)) return false;
  if (Array.isArray(a) !== Array.isArray(b)) return false;
  const keysA = Object.keys(a);
  const keysB = Object.keys(b);
  if (keysA.length !== keysB.length) return false;
  return keysA.every((key) => key in b && deepEqual(a[key], b[key]));
}

/** Star alignment of line lists against the first list: unmatched lines become undefined so rows line up. */
export function alignLines(lists: string[][]): (string | undefined)[][] {
  if (lists.length < 2) return lists.map((list) => [...list]);
  const base = lists[0];
  if (lists.some((list) => list.length > MAX_ROWS_FOR_SMART_COMPARE) || lists.some((list) => list.length * base.length > 4_000_000)) {
    return lists.map((list) => [...list]);
  }
  const inserts: string[][][] = lists.map(() => Array.from({ length: base.length + 1 }, () => [] as string[]));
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

function splitLines(value: unknown): string[] {
  return typeof value === 'string' ? value.split('\n') : [];
}

function crc(text: string): string {
  let hash = 0;
  for (let i = 0; i < text.length; i += 1) hash = (Math.imul(hash, 31) + text.charCodeAt(i)) | 0;
  return (hash >>> 0).toString(16);
}

const NA = 'N/A';

function pad(value: number) {
  return String(value).padStart(2, '0');
}

export function formatDetailDate(value?: string | null): string {
  if (!value) return NA;
  const date = new Date(value.endsWith('Z') || /[+-]\d\d:\d\d$/.test(value) ? value : `${value}Z`);
  if (Number.isNaN(date.getTime())) return NA;
  const month = date.toLocaleString('en-US', { month: 'short' });
  return `${month} ${date.getDate()} ${date.getFullYear()} ${date.getHours()}:${pad(date.getMinutes())}`;
}

export function durationPipe(value?: number | null): string {
  if (!value && value !== 0) return '';
  if (value === 0) return '>1 s';
  const result: string[] = [];
  let units = 's';
  let rest = value;
  const days = Math.floor(rest / 86400);
  if (days) {
    units = 'd';
    result.push(String(days));
  }
  rest %= 86400;
  const hours = Math.floor(rest / 3600) % 100;
  if (days && !hours) return `${result}${units}`;
  if (hours) {
    result.push(units === 'd' ? pad(hours) : String(hours));
    if (result.length === 2) return `${result.join(':')}${units}`;
    units = 'h';
  }
  rest %= 3600;
  const minutes = Math.floor(rest / 60) % 100;
  if (hours && !minutes) return `${result}${units}`;
  if (minutes) {
    result.push(result.length > 0 ? pad(minutes) : String(minutes));
    if (result.length === 2) return `${result.join(':')}${units}`;
    units = 'm';
  }
  rest %= 60;
  const seconds = Math.floor(rest) % 100;
  if (seconds) {
    result.push(result.length > 0 ? pad(seconds) : String(seconds));
    if (result.length === 2) return `${result.join(':')}${units}`;
    units = 's';
  }
  return `${result.join(':')}${units}`;
}

// ---- raw API task -> details structure (experiment-details-reverter) ----
export type RawTask = Dict;

function revertModelInput(model: Dict) {
  return {
    name: model?.model?.name,
    id: { dataDictionary: true, link: `/projects/${model?.model?.project?.id || '*'}/models/${model?.model?.id}`, dataValue: model?.model?.id },
    framework: model?.model?.framework,
  };
}

function revertNetworkDesign(model: Dict | undefined) {
  const design = model?.design?.design ?? model?.design;
  return typeof design === 'string' ? design.split('\n') : {};
}

function revertModels(models: Dict[] = []) {
  return models.reduce<Dict>((acc, model) => {
    acc[model.name] = { model: revertModelInput(model), network_design: revertNetworkDesign(model.model) };
    return acc;
  }, {});
}

function revertArtifact(artifact: Dict) {
  const { uri, content_size: size, hash, display_data: display, type_data: typeData, timestamp: _t, mode: _m, key: _k, ...rest } = artifact;
  const result: Dict = { ...rest, 'file size': size, 'file hash': hash, 'file path': { dataDictionary: true, link: uri, dataValue: uri } };
  if (typeData) {
    const preview: string[] = (typeData.preview && String(typeData.preview).trim().split('\n')) || [];
    result['content type'] = typeData.content_type || '';
    result.preview = preview.length < 3000 && (preview[0]?.length ?? 0) < 3000 ? preview : [`** Content is too large to display. Hash: ${crc(String(typeData.preview))}`];
    result['data hash'] = typeData.data_hash || '';
  }
  (display ?? []).forEach((pair: [string, unknown]) => { result[pair[0]] = pair[1]; });
  return result;
}

function revertExecution(task: RawTask) {
  let pip = task.script?.requirements?.pip;
  pip = pip === undefined || Array.isArray(pip) ? pip : String(pip).split('\n');
  pip = (pip as string[] | undefined)?.filter((row) => !row.startsWith('#') && row.length > 0);
  let diff = task.script?.diff;
  if (diff) {
    diff = Array.isArray(diff) ? diff : String(diff).split('\n');
    diff = diff.length < 3000 && (diff[0]?.length ?? 0) < 3000 ? diff : [`** Content is too large to display. Hash: ${crc(String(task.script.diff))}`];
  }
  const script = task.script;
  return {
    source: script ? { binary: script.binary, repository: script.repository, working_dir: script.working_dir, script_path: script.entry_point, branch: script.branch, commit_id: script.version_num, tag_name: script.tag || '' } : undefined,
    uncommitted_changes: diff,
    installed_packages: pip,
    container: { image: task.container?.image || '', arguments: task.container?.arguments || '', setup_shell_script: task.container?.setup_shell_script?.split('\n') || [] },
  };
}

function revertInfo(task: RawTask) {
  const runtime = Object.entries(task.runtime ?? {}).filter(([key]) => !key.startsWith('_')).reduce<Dict>((acc, [key, value]) => {
    acc[key.replace(/_/g, ' ')] = value;
    return acc;
  }, {});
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
  execution: Dict; artifacts: Dict; configuration: Dict; info: Dict;
};

export function revertTaskDetails(task: RawTask): TaskDetails {
  const artifacts: Dict = { ' input models': revertModels(task.models?.input), ' output models': revertModels(task.models?.output) };
  (task.execution?.artifacts ?? []).forEach((artifact: Dict) => { artifacts[artifact.key] = revertArtifact(artifact); });
  const configuration = Object.entries(task.configuration ?? {}).reduce<Dict>((acc, [key, value]: [string, any]) => {
    acc[key === 'design' && value?.type === 'legacy' ? 'General' : key] = value;
    return acc;
  }, {});
  return {
    id: task.id, name: task.name, status: task.status, last_iteration: task.last_iteration, last_update: task.last_update,
    project: task.project, tags: task.tags ?? [], system_tags: task.system_tags ?? [],
    execution: revertExecution(task), artifacts, configuration, info: revertInfo(task),
  };
}

// ---- converted structure used for diffing ----
function convertInstalledPackages(packages?: string[]): Dict {
  if (!packages) return {};
  if (!Array.isArray(packages)) return packages;
  return packages.reduce<Dict>((acc, row) => {
    const [key, value] = row.split(/ *== */);
    acc[`hash_${key}`] = `${key} : ${value || ''}`;
    return acc;
  }, {});
}

function convertUncommitted(diff?: string[]): Dict {
  if (!diff) return {};
  if (!Array.isArray(diff)) return diff;
  let current: string | null = null;
  return diff.reduce<Dict>((acc, row, index) => {
    if (row.startsWith('diff --git')) {
      current = row;
      acc[row] = [];
    } else if (current === null) {
      if (row.startsWith('** Content is too large to display.')) acc.a_hash_ = row;
      else acc[`hash_${String(index).padStart(6, '0')}`] = row;
    } else {
      acc[current].push(row);
    }
    return acc;
  }, {});
}

const keepOrder = (key: string) => ['augmentation', 'mapping', 'network_design', 'file content', 'preview', 'design', 'hyper-params'].includes(key);

function convertGeneric(value: Dict, parentKey = ''): Dict {
  const out: Dict = {};
  Object.keys(value).forEach((key) => {
    const item = value[key];
    if (key === 'installed_packages') out[key] = convertInstalledPackages(item);
    else if (key === 'uncommitted_changes') out[key] = convertUncommitted(item);
    else if (key === 'network_design') out[key] = item || [];
    else if (isLink(item)) out[key] = item;
    else if (Array.isArray(item) && keepOrder(key)) out[key] = item;
    else if (Array.isArray(item) && item.every((entry) => !isObj(entry))) out[key] = item;
    else if (isObj(item)) out[key] = convertGeneric(item, key);
    else out[key] = item;
  });
  void parentKey;
  return out;
}

export function convertDetails(tasks: TaskDetails[]): Dict[] {
  const base = tasks[0];
  const converted = tasks.map((task) => {
    const configuration = Object.entries(task.configuration).reduce<Dict>((acc, [name, item]: [string, any]) => {
      const inBase = name in base.configuration;
      acc[(inBase ? ' ' : '') + name] = item?.value ? String(item.value).split('\n') : undefined;
      return acc;
    }, {});
    return {
      id: task.id,
      execution: convertGeneric(task.execution),
      artifacts: convertGeneric(task.artifacts),
      configuration,
      info: convertGeneric(task.info),
    } as Dict;
  });
  // smart line alignment for configuration, network design and setup script
  const keys = new Set<string>();
  tasks.forEach((task) => Object.keys(task.configuration).forEach((key) => keys.add(key)));
  keys.forEach((key) => {
    const lists = tasks.map((task) => splitLines((task.configuration[key] as Dict | undefined)?.value));
    const aligned = alignLines(lists);
    converted.forEach((task, index) => {
      const inBase = key in base.configuration;
      const name = (inBase ? ' ' : '') + key;
      task.configuration[name] = aligned[index];
    });
  });
  const scripts = alignLines(tasks.map((task) => (task.execution.container?.setup_shell_script as string[]) ?? []));
  converted.forEach((task, index) => { if (task.execution.container) task.execution.container.setup_shell_script = scripts[index]; });
  ([' input models', ' output models'] as const).forEach((section) => {
    const modelKeys = new Set<string>();
    tasks.forEach((task) => Object.keys(task.artifacts[section] ?? {}).forEach((key) => modelKeys.add(key)));
    modelKeys.forEach((modelKey) => {
      const lists = tasks.map((task) => {
        const design = task.artifacts[section]?.[modelKey]?.network_design;
        return Array.isArray(design) ? (design as string[]) : [];
      });
      const aligned = alignLines(lists);
      converted.forEach((task, index) => {
        const model = task.artifacts[section]?.[modelKey];
        if (model && 'network_design' in model) model.network_design = aligned[index];
      });
    });
  });
  return converted;
}

export type HyperParams = Record<string, Record<string, { section: string; name: string; value: string; type?: string; description?: string }>>;

export function convertParams(tasks: { id: string; hyperparams: HyperParams }[]): Dict[] {
  const base = tasks[0];
  return tasks.map((task) => ({
    id: task.id,
    hyperparams: Object.entries(task.hyperparams ?? {}).reduce<Dict>((result, [sectionName, section]) => {
      result[sectionName] = Object.entries(section).reduce<Dict>((acc, [paramName, param]) => {
        const inBase = Boolean(base.hyperparams?.[sectionName]?.[paramName]);
        acc[(inBase ? ' ' : '') + paramName] = param.value;
        return acc;
      }, {});
      return result;
    }, {}),
  }));
}

// ---- tree ----
const sortKeys = (obj: Dict) => Object.keys(obj).sort((a, b) => a.toLowerCase().localeCompare(b.toLowerCase()));

function mergeKeys(target: Dict, source: unknown): Dict {
  if (!isObj(source) || isLink(source)) return target;
  Object.keys(source).forEach((key) => {
    const item = (source as Dict)[key];
    if (isObj(item) && !isLink(item)) {
      target[key] = mergeKeys(isObj(target[key]) && !isLink(target[key]) ? target[key] : {}, item);
    } else if (!(key in target)) {
      target[key] = true;
    }
  });
  return target;
}

function sortedTemplate(template: Dict): Dict {
  const out: Dict = {};
  sortKeys(template).forEach((key) => {
    out[key] = isObj(template[key]) ? sortedTemplate(template[key]) : template[key];
  });
  return out;
}

export type CompareRow = {
  key: string;
  path: string;
  level: number;
  hasChildren: boolean;
  parentPath: string;
  perTask: {
    value: unknown;
    existOnOrigin: boolean;
    existOnCompared: boolean;
    equalToOrigin: boolean;
    emptyCollapse: boolean;
  }[];
};

const has = (obj: unknown, path: string[]): boolean => {
  let current: any = obj;
  for (const key of path) {
    if (!isObj(current) || !(key in current)) return false;
    current = current[key];
  }
  return true;
};

const getIn = (obj: unknown, path: string[]): unknown => {
  let current: any = obj;
  for (const key of path) {
    if (!isObj(current)) return undefined;
    current = current[key];
  }
  return current;
};

const isEmptyValue = (value: unknown): boolean => {
  if (!isObj(value) || isLink(value)) return value === undefined;
  if (Object.keys(value).length === 0) return true;
  return !Array.isArray(value) && Object.values(value).every((item) => item === undefined);
};

function collectRows(tasks: Dict[], template: Dict, keysOf: (node: Dict, level: number) => string[]): CompareRow[] {
  const rows: CompareRow[] = [];
  const walk = (node: Dict, path: string[], level: number) => {
    keysOf(node, level).forEach((key) => {
      const fullPath = [...path, key];
      const child = node[key];
      const hasChildren = isObj(child) && !isLink(child);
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
      rows.push({ key, path: fullPath.join(','), level, hasChildren, parentPath: path.join(','), perTask });
      if (hasChildren) walk(child as Dict, fullPath, level + 1);
    });
  };
  walk(template, [], 0);
  return rows;
}

const DETAIL_SECTIONS = ['artifacts', 'execution', 'configuration', 'info'];

export function buildDetailsRows(tasks: Dict[]): CompareRow[] {
  const merged: Dict = {};
  DETAIL_SECTIONS.forEach((section) => { merged[section] = {}; tasks.forEach((task) => mergeKeys(merged[section], task[section])); });
  const template: Dict = {};
  DETAIL_SECTIONS.forEach((section) => { template[section] = sortedTemplate(merged[section]); });
  return collectRows(tasks, template, (node, level) => (level === 0 ? DETAIL_SECTIONS : Object.keys(node)));
}

/** Rows start at the hyper-parameter sections (the `hyperparams` root node is dropped like the official tree). */
export function buildParamRows(tasks: Dict[]): CompareRow[] {
  const merged: Dict = {};
  tasks.forEach((task) => mergeKeys(merged, { hyperparams: task.hyperparams }));
  const template = sortedTemplate(merged);
  return collectRows(tasks, template, (node) => Object.keys(node)).slice(1).map((row) => ({ ...row, level: row.level - 1 }));
}

/** True when any compared task differs from the base on this row (official `allPaths`). */
export const rowHasDiff = (row: CompareRow) => row.perTask.some((entry, index) => index > 0 && !entry.equalToOrigin);

export function hideHash(key: string): string {
  return key.startsWith('hash_') || key.startsWith('a_hash_') || key === '' ? '' : `${key} : `;
}

export const hideHashTitle = (key: string) => key.replace(/^.{0,5}hash_/, '');
