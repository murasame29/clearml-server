import { useCallback, useEffect, useState } from 'react';
import type { FilterState, SortMeta } from './api';
import { parseJson } from '../../lib/json';

export type ColDef = {
  id: string;
  header: string;
  width: number;
  sortable?: boolean;
  filterable?: boolean;
  fixed?: boolean;
  hiddenByDefault?: boolean;
  label?: string;
  metadataKey?: string;
};

export const MODEL_COLS: ColDef[] = [
  { id: 'selected', header: '', width: 70, fixed: true },
  { id: 'id', header: 'ID', width: 100, hiddenByDefault: true },
  { id: 'framework', header: 'FRAMEWORK', width: 100, sortable: true, filterable: true },
  { id: 'name', header: 'NAME', width: 300, sortable: true },
  { id: 'tags', header: 'TAGS', width: 240, filterable: true },
  { id: 'ready', header: 'STATUS', width: 135, sortable: true, filterable: true },
  { id: 'project.name', header: 'PROJECT', width: 135, filterable: true },
  { id: 'users', header: 'USER', width: 240, filterable: true },
  { id: 'task.name', header: 'TASK', width: 240 },
  { id: 'last_update', header: 'UPDATED', label: 'Updated', width: 150, sortable: true, filterable: true },
  { id: 'comment', header: 'DESCRIPTION', width: 240, sortable: true, hiddenByDefault: true },
];

export type ViewState = {
  hidden: string[];
  order: string[];
  widths: Record<string, number>;
  sort: SortMeta[];
  filters: FilterState;
  metadataCols: string[];
  cardsCollapsed: boolean;
};

const DEFAULT: ViewState = {
  hidden: MODEL_COLS.filter((c) => c.hiddenByDefault).map((c) => c.id),
  order: MODEL_COLS.map((c) => c.id),
  widths: {},
  sort: [{ field: 'created', order: -1 }],
  filters: {},
  metadataCols: [],
  cardsCollapsed: false,
};

const key = (projectId: string) => `clearml-react-models-view:${projectId || '*'}`;

function load(projectId: string): ViewState {
  try {
    const raw = localStorage.getItem(key(projectId));
    if (raw) return { ...DEFAULT, ...(parseJson<Partial<ViewState>>(raw)) };
  } catch {
    // ignore corrupt prefs
  }
  return DEFAULT;
}

/** Columns, sort and filters of the models table, saved per project. */
export function useViewState(projectId: string) {
  const [state, setState] = useState<ViewState>(() => load(projectId));
  useEffect(() => { setState(load(projectId)); }, [projectId]);
  const update = useCallback((patch: Partial<ViewState> | ((s: ViewState) => Partial<ViewState>)) => {
    setState((current) => {
      const next = { ...current, ...(typeof patch === 'function' ? patch(current) : patch) };
      try { localStorage.setItem(key(projectId), JSON.stringify(next)); } catch { /* storage full */ }
      return next;
    });
  }, [projectId]);
  return [state, update] as const;
}

/** Visible column definitions in their saved order and widths. */
export function columnsOf(state: ViewState): ColDef[] {
  const meta: ColDef[] = state.metadataCols.map((k) => ({ id: `metadata.${k}.value`, header: k, width: 160, metadataKey: k, sortable: true }));
  const all = [...MODEL_COLS, ...meta];
  const order = state.order.filter((id) => all.some((c) => c.id === id));
  const missing = all.filter((c) => !order.includes(c.id)).map((c) => c.id);
  const ordered = [...order, ...missing].flatMap((id) => all.filter((c) => c.id === id).slice(0, 1));
  const selected = ordered.filter((c) => c.id === 'selected');
  const rest = ordered.filter((c) => c.id !== 'selected');
  return [...selected, ...rest].map((c) => ({ ...c, width: state.widths[c.id] ?? c.width }));
}

/** True when any column filter is set. */
export function hasActiveFilters(filters: FilterState) {
  return Object.values(filters).some((f) => f.value?.length);
}
