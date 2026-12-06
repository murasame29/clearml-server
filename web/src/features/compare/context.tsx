import { createContext, useContext } from 'react';
import type { LegendTask } from './data';

export type CompareCtx = {
  projectId: string;
  ids: string[];
  view: string;
  tick: number;
  legend: LegendTask[];
  colors: Record<string, string>;
  names: Record<string, string>;
  highlighted: string | null;
  setHighlighted: (id: string | null) => void;
  setIds: (ids: string[]) => void;
  previewColor: (id: string, hex: string | null) => void;
  saveColor: (key: string, rgb: [number, number, number]) => Promise<void>;
  slots: { nextDiff: HTMLElement | null; searchDiff: HTMLElement | null };
};

export const CompareContext = createContext<CompareCtx | null>(null);

/** Returns the compare page context. */
export function useCompare(): CompareCtx {
  const ctx = useContext(CompareContext);
  if (!ctx) throw new Error('CompareContext missing');
  return ctx;
}

/** Reads project, task ids and view from a compare URL. */
export function parseCompareUrl(pathname: string): { projectId: string; ids: string[]; view: string } | null {
  const match = /^\/projects\/([^/]+)\/compare-tasks(?:;ids=([^/;]*))?[^/]*(?:\/(.*))?$/.exec(decodeURIComponent(pathname));
  if (!match) return null;
  return { projectId: match[1], ids: (match[2] ?? '').split(',').filter(Boolean), view: (match[3] ?? '').replace(/\/$/, '') };
}

/** Builds a compare URL. */
export function compareUrl(projectId: string, ids: string[], view: string): string {
  const scope = encodeURIComponent(projectId || '*').replace('%2A', '*');
  return `/projects/${scope}/compare-tasks;ids=${ids.join(',')}/${view}`;
}
