export type Kind = 'pipelines';

export const PAGE_SIZE = 16;

type KindInfo = {
  kind: Kind;
  title: string;
  entity: string;
  newLabel: string;
  icon: string;
  childrenType: 'pipeline';
  hiddenFolder: '.pipelines';
  taskType: 'controller';
  systemTag: 'pipeline';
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
};

const scope = (id?: string | null) => encodeURIComponent(id || '*').replace('%2A', '*');

export const kindRoutes = {
  /** Flat or project-scoped list of pipelines. */
  list: (projectId?: string | null) => {
    if (!projectId) return KINDS.pipelines.root;
    return `/pipelines/${scope(projectId)}/pipelines`;
  },
  nested: (projectId?: string | null) =>
    `/pipelines/${scope(projectId)}/projects`,
  tasks: (projectId?: string | null, taskId?: string) => {
    const base = `/pipelines/${scope(projectId)}/tasks`;
    return taskId ? `${base}/${taskId}` : base;
  },
  compare: (projectId: string | null | undefined, ids: string[]) =>
    `/pipelines/${scope(projectId)}/compare-tasks;ids=${ids.join(',')}`,
};

const NESTED_KEY = (kind: Kind) => `clearml-react-nested-${kind}`;
/** Reads whether the cards page opens in nested mode. */
export const getDefaultNested = (kind: Kind) => localStorage.getItem(NESTED_KEY(kind)) === 'true';
/** Saves whether the cards page opens in nested mode. */
export const setDefaultNested = (kind: Kind, value: boolean) => localStorage.setItem(NESTED_KEY(kind), String(value));
