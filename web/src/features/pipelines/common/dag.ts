import { parseJson } from '../../../lib/json';

export type StepStatus = 'queued' | 'pending' | 'skipped' | 'executed' | 'running' | 'failed' | 'aborted' | 'completed';

export type StepData = {
  parents: string[];
  job_id?: string;
  job_type?: string;
  status?: string;
  job_started?: number | null;
  job_ended?: number | null;
  stage?: string;
  job_code_section?: string;
  job_size?: number;
  last_update?: number;
  name?: string;
  version?: string;
  isStage?: boolean;
  numberOfStepsInStage?: number;
  statusCount?: Record<string, number>;
  computingTime?: number;
};

export type DagItem = {
  id: string;
  stepId: number;
  parentIds: number[];
  name: string;
  data: StepData;
};

const uniq = <T,>(values: T[]) => [...new Set(values)];

function convertToStages(steps: Record<string, StepData>): Record<string, StepData> {
  const merged: Record<string, StepData> = {};
  Object.keys(steps).forEach((key) => {
    const stage = steps[key].stage;
    if (stage) {
      merged[stage] = { parents: [...(merged[stage]?.parents ?? []), ...(steps[key].parents ?? [])], isStage: true };
    } else {
      merged[key] = steps[key];
    }
  });
  Object.keys(merged).forEach((key) => {
    const inStage = Object.entries(steps).filter(([, step]) => step.stage === key);
    const count = (status: string) => inStage.filter(([, step]) => step.status === status).length;
    merged[key] = {
      ...merged[key],
      parents: uniq((merged[key].parents ?? []).map((parent) => steps[parent]?.stage ?? parent).filter((stage) => stage !== key)),
      ...(merged[key].isStage
        ? {
            numberOfStepsInStage: inStage.length,
            statusCount: {
              queued: count('queued'), pending: count('pending'), skipped: count('skipped'), executed: count('executed'),
              running: count('running'), failed: count('failed'), aborted: count('aborted'), completed: count('completed'),
            },
            computingTime: inStage.map(([, step]) => (step.job_ended ?? 0) - (step.job_started ?? 0)).reduce((a, b) => a + b, 0),
          }
        : {}),
    };
  });
  return merged;
}

function parseSteps(json: string | undefined): Record<string, StepData> | null {
  try {
    const parsed = parseJson<Record<string, StepData> | null>(json ?? '');
    return parsed && typeof parsed === 'object' ? parsed : null;
  } catch {
    return null;
  }
}

/** Mirrors PipelineControllerInfoComponent.convertPipelineToDagModel + DagManagerUnsortedService. */
export function buildDag(json: string | undefined, options: { staging: boolean; focusStage?: string | null; resetRuntime?: boolean }) {
  const parsed = parseSteps(json);
  if (!parsed) return { items: [], rows: [], hasStages: false };
  const hasStages = Object.values(parsed).some((value) => Boolean(value?.stage));
  const focused = Object.entries(parsed).reduce<Record<string, StepData>>((acc, [key, val]) => {
    if (!options.focusStage || val.stage === options.focusStage) {
      acc[key] = {
        ...val,
        parents: (val.parents ?? []).map((parent) => `${parent}`).filter((parent) => !options.focusStage || parsed[parent]?.stage === options.focusStage),
        isStage: false,
      };
    }
    return acc;
  }, {});
  const staged = options.staging ? convertToStages(focused) : focused;
  const steps = options.resetRuntime
    ? Object.fromEntries(Object.entries(staged).map(([key, step]) => [key, { ...step, job_started: null, job_ended: null, status: 'pending' }]))
    : staged;

  // Repeatedly takes the first step whose parents are all placed; leftovers (cycles) go last.
  const topoSort = (remaining: string[], sorted: string[]): string[] => {
    const index = remaining.findIndex((key) => (steps[key]?.parents ?? []).filter((parent) => steps[parent]).every((parent) => sorted.includes(parent)));
    return index < 0 ? [...sorted, ...remaining] : topoSort(remaining.toSpliced(index, 1), [...sorted, remaining[index]]);
  };
  const sorted = topoSort(Object.keys(steps).reverse(), []);

  const items: DagItem[] = sorted.map((key, index) => ({
    id: key,
    stepId: index + 1,
    parentIds: [0].concat((steps[key]?.parents ?? []).map((parent) => sorted.indexOf(parent) + 1)),
    name: key,
    data: steps[key],
  }));

  const children = new Map<number, number[]>();
  items.forEach((item) => item.parentIds.forEach((pid) => children.set(pid, [...(children.get(pid) ?? []), item.stepId])));
  const levels = new Map<number, number>();
  const assign = (item: DagItem, level: number) => {
    const existing = levels.get(item.stepId);
    if (existing === undefined || existing < level) {
      levels.set(item.stepId, level);
      items.filter((candidate) => item.parentIds.includes(candidate.stepId)).forEach((parent) => assign(parent, level + 1));
    }
  };
  items.forEach((item) => {
    if (!children.has(item.stepId)) assign(item, 0);
  });
  const maxLevel = Math.max(0, ...levels.values());
  const rows = Array.from({ length: maxLevel + 1 }, (_, level) => items.filter((item) => maxLevel - (levels.get(item.stepId) ?? 0) === level));
  return { items, rows: rows.filter((row) => row.length > 0), hasStages };
}

export type Arrow = { path: string; head: string; sourceId: number; targetId: number };

/** Straight when aligned; otherwise leaves the facing side of the source and enters the target vertically. */
export function arrowBetween(from: { x: number; y: number; w: number; h: number }, to: { x: number; y: number; w: number; h: number }, gap = 14) {
  const up = to.y + to.h <= from.y;
  const fromCenter = from.x + from.w / 2;
  const ex = to.x + to.w / 2;
  const aligned = Math.abs(ex - fromCenter) < 1;
  const sx = aligned ? fromCenter : ex > fromCenter ? from.x + from.w : from.x;
  const sy = aligned ? (up ? from.y : from.y + from.h) : from.y + from.h / 2;
  const ey = up ? to.y + to.h + gap : to.y - gap;
  const path = aligned
    ? `M${sx} ${sy} L${ex} ${ey}`
    : `M${sx} ${sy} C${sx + (ex - sx) * 0.55} ${sy}, ${ex} ${sy + (ey - sy) * 0.45}, ${ex} ${ey}`;
  return { path, head: `translate(${ex},${ey}) rotate(${up ? -90 : 90})` };
}
