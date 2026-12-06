export type Kind = 'pipelines' | 'datasets';

export const PAGE_SIZE = 16;

type KindInfo = {
  kind: Kind;
  title: string;
  entity: string;
  newLabel: string;
  icon: string;
  childrenType: 'pipeline' | 'dataset';
  hiddenFolder: '.pipelines' | '.datasets';
  taskType: 'controller' | 'data_processing';
  systemTag: 'pipeline' | 'dataset';
  itemName: string;
  root: string;
};

export const KINDS: Record<Kind, KindInfo> = {
  pipelines: {
    kind: 'pipelines',
    title: 'PIPELINES',
    entity: 'pipeline',
    newLabel: 'NEW PIPELINE',
    icon: 'al-ico-pipelines',
    childrenType: 'pipeline',
    hiddenFolder: '.pipelines',
    taskType: 'controller',
    systemTag: 'pipeline',
    itemName: 'run',
    root: '/pipelines',
  },
  datasets: {
    kind: 'datasets',
    title: 'DATASETS',
    entity: 'dataset',
    newLabel: 'NEW DATASET',
    icon: 'al-ico-datasets',
    childrenType: 'dataset',
    hiddenFolder: '.datasets',
    taskType: 'data_processing',
    systemTag: 'dataset',
    itemName: 'version',
    root: '/datasets',
  },
};

const scope = (id?: string | null) => encodeURIComponent(id || '*').replace('%2A', '*');

export const kindRoutes = {
  /** Flat or project-scoped list of pipelines/datasets. */
  list: (kind: Kind, projectId?: string | null) => {
    if (!projectId) return KINDS[kind].root;
    return kind === 'datasets' ? `/datasets/simple/${scope(projectId)}/datasets` : `/pipelines/${scope(projectId)}/pipelines`;
  },
  nested: (kind: Kind, projectId?: string | null) =>
    kind === 'datasets' ? `/datasets/simple/${scope(projectId)}/projects` : `/pipelines/${scope(projectId)}/projects`,
  tasks: (kind: Kind, projectId?: string | null, taskId?: string) => {
    const base = kind === 'datasets' ? `/datasets/simple/${scope(projectId)}/tasks` : `/pipelines/${scope(projectId)}/tasks`;
    return taskId ? `${base}/${taskId}` : base;
  },
  compare: (kind: Kind, projectId: string | null | undefined, ids: string[]) =>
    `${kind === 'datasets' ? `/datasets/simple/${scope(projectId)}` : `/pipelines/${scope(projectId)}`}/compare-tasks;ids=${ids.join(',')}`,
};

const NESTED_KEY = (kind: Kind) => `clearml-react-nested-${kind}`;
/** Reads whether the cards page opens in nested mode. */
export const getDefaultNested = (kind: Kind) => localStorage.getItem(NESTED_KEY(kind)) === 'true';
/** Saves whether the cards page opens in nested mode. */
export const setDefaultNested = (kind: Kind, value: boolean) => localStorage.setItem(NESTED_KEY(kind), String(value));
