import { formatDistance } from 'date-fns';
import { durationText } from '../../lib/format';
import { fieldOf } from '../../lib/json';

export const SORT_ASC = 1;
export const SORT_DESC = -1;

export type SortField = { field: string; order: number };

// Port of addMultipleSortColumns (webapp-common/shared/utils/shared-utils.ts).
/** Next sort order after a header click; shift adds a secondary sort. */
export function nextSort(old: SortField[], colId: string, isShift: boolean): SortField[] {
  const current = old.find((field) => field.field === colId);
  const next = { field: colId, order: current?.order ? current.order * -1 : SORT_DESC };
  if (!isShift) return [next];
  return current ? old.map((field) => (field.field === colId ? next : field)) : [...old, next];
}

/** Reads a nested value by a dotted path such as "a.b[0].c". */
export function getPath(entry: unknown, path: string): unknown {
  const parts = path.replace(/\[(\d+)\]/g, '.$1').split('.');
  return parts.reduce<unknown>((value, part) => (typeof value === 'object' && value !== null ? fieldOf(value, part) : undefined), entry);
}

/** Sorts rows by several fields; missing values go last. */
export function sortRows<T>(rows: T[], fields: SortField[]): T[] {
  const keyOf = (row: T, field: string): string | number | undefined => {
    const value = getPath(row, field);
    if (typeof value === 'string') return value.toLowerCase();
    if (typeof value === 'number') return value;
    return typeof value === 'boolean' ? Number(value) : undefined;
  };
  return [...rows].sort((a, b) => {
    for (const { field, order } of fields) {
      const av = keyOf(a, field);
      const bv = keyOf(b, field);
      if (av === bv) continue;
      if (av === undefined) return 1;
      if (bv === undefined) return -1;
      if (av < bv) return -order;
      if (av > bv) return order;
    }
    return 0;
  });
}

// Port of TimeAgoPipe (moment-style fromNow).
/** "x minutes ago" text like the official TimeAgoPipe. */
export function timeAgo(value?: string | number | null): string | null {
  if (value === undefined || value === null || value === '') return null;
  if (typeof value === 'string' && !(Date.parse(value) > 0)) return value;
  const date = typeof value === 'number' ? new Date(value) : new Date(/(\+00:00|Z)$/.test(value) ? value : `${value}+00:00`);
  const seconds = Math.round((Date.now() - date.getTime()) / 1000);
  const minutes = Math.round(seconds / 60);
  const hours = Math.round(minutes / 60);
  const days = Math.round(hours / 24);
  const months = Math.round(days / 30.4);
  const years = Math.round(days / 365);
  if (seconds < 45) return 'a few seconds ago';
  if (seconds < 90) return 'a minute ago';
  if (minutes < 45) return `${minutes} minutes ago`;
  if (minutes < 90) return 'an hour ago';
  if (hours < 22) return `${hours} hours ago`;
  if (hours < 36) return 'a day ago';
  if (days < 26) return `${days} days ago`;
  if (days < 46) return 'a month ago';
  if (days < 320) return `${months} months ago`;
  if (days < 548) return 'a year ago';
  return `${years} years ago`;
}

// Port of DurationFormaterPipe 'ms' + 'ddhhmmss'.
/** Formats milliseconds as "01d 02h 03m 04s". */
export function formatRunTime(ms?: number | null): string {
  if (!ms) return '';
  const pad = (n: number) => String(n).padStart(2, '0');
  const seconds = Math.floor((ms / 1000) % 60);
  const minutes = Math.floor((ms / 60000) % 60);
  const hours = Math.floor((ms / 3600000) % 24);
  const days = Math.floor(ms / 86400000);
  return [
    days ? `${pad(days)}d` : '',
    days || hours ? `${pad(hours)}h` : '',
    days || hours || minutes ? `${pad(minutes)}m` : '',
    `${pad(seconds)}s`,
  ].filter(Boolean).join(' ');
}

/** Port of DurationPipe (webapp-common/shared/pipes/duration.pipe.ts). */
export const formatDuration = durationText;

/** Formats a number with thousands separators. */
export const formatNumber = (value?: number | null) => (value === undefined || value === null ? '' : value.toLocaleString('en-US'));

/** Human wait time, such as "5 minutes". */
export const waitTimeFormatter = (value: number) => formatDistance(0, value * 1000, { includeSeconds: true });

const HOUR = 3600;
export const TIME_INTERVALS = { HOUR, DAY: HOUR * 24, WEEK: HOUR * 24 * 7, MONTH: HOUR * 24 * 30 };

export const timeFrameOptions = [
  { label: '3 Hours', value: String(3 * HOUR) },
  { label: '6 Hours', value: String(6 * HOUR) },
  { label: '12 Hours', value: String(12 * HOUR) },
  { label: '1 Day', value: String(TIME_INTERVALS.DAY) },
  { label: '1 Week', value: String(TIME_INTERVALS.WEEK) },
  { label: '1 Month', value: String(TIME_INTERVALS.MONTH) },
];

// Port of humanizeUsage for byte-like units used by the worker charts.
/** Formats a value with byte or K/M/B units. */
export function humanizeValue(unit: string | undefined, value: number): string {
  if (unit === 'Byte' || unit === 'B/s') {
    const suffix = unit === 'B/s' ? '/s' : '';
    const steps = ['B', 'KB', 'MB', 'GB', 'TB'];
    const abs = Math.abs(value);
    const i = abs >= 1024 ? Math.min(steps.length - 1, Math.floor(Math.log2(abs) / 10)) : 0;
    return `${Number((value / 1024 ** i).toFixed(2))} ${steps[i]}${suffix}`;
  }
  const abs = Math.abs(value);
  const suffixes: [number, string][] = [[1e9, 'B'], [1e6, 'M'], [1e3, 'K']];
  for (const [limit, symbol] of suffixes) {
    if (abs >= limit) return `${Number((value / limit).toFixed(3))} ${symbol}`.trim();
  }
  return `${Number(value.toFixed(3))}`;
}

/** Project id of a task reference, or "*". */
export const projectIdOf = (task?: { project?: { id?: string } | string } | null): string => {
  const project = task?.project;
  if (!project) return '*';
  return typeof project === 'string' ? project : project.id || '*';
};
