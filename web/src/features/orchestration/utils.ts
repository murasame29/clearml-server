import { formatDistance } from 'date-fns';

export const SORT_ASC = 1;
export const SORT_DESC = -1;

export type SortField = { field: string; order: number };

// Port of addMultipleSortColumns (webapp-common/shared/utils/shared-utils.ts).
export function nextSort(old: SortField[], colId: string, isShift: boolean): SortField[] {
  const current = old.find((field) => field.field === colId);
  const next = { field: colId, order: current?.order ? current.order * -1 : SORT_DESC };
  if (!isShift) return [next];
  return current ? old.map((field) => (field.field === colId ? next : field)) : [...old, next];
}

export function getPath(entry: unknown, path: string): unknown {
  const parts = path.replace(/\[(\d+)\]/g, '.$1').split('.');
  let value: unknown = entry;
  for (const part of parts) {
    if (value === null || value === undefined) return undefined;
    value = (value as Record<string, unknown>)[part];
  }
  return value;
}

export function sortRows<T>(rows: T[], fields: SortField[]): T[] {
  const keyOf = (row: T, field: string) => {
    const value = getPath(row, field);
    return typeof value === 'string' ? value.toLowerCase() : value;
  };
  return [...rows].sort((a, b) => {
    for (const { field, order } of fields) {
      const av = keyOf(a, field) as number | string | undefined | null;
      const bv = keyOf(b, field) as number | string | undefined | null;
      if (av === bv) continue;
      if (av === undefined || av === null) return 1;
      if (bv === undefined || bv === null) return -1;
      if (av < bv) return -order;
      if (av > bv) return order;
    }
    return 0;
  });
}

// Port of TimeAgoPipe (moment-style fromNow).
export function timeAgo(value?: string | number | null): string | null {
  if (value === undefined || value === null || value === '') return null;
  let date: Date;
  if (typeof value === 'number') date = new Date(value);
  else if (Date.parse(value) > 0) date = new Date(/(\+00:00|Z)$/.test(value) ? value : `${value}+00:00`);
  else return value;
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
export function formatRunTime(ms?: number | null): string {
  if (!ms) return '';
  const pad = (n: number) => String(n).padStart(2, '0');
  const seconds = Math.floor((ms / 1000) % 60);
  const minutes = Math.floor((ms / 60000) % 60);
  const hours = Math.floor((ms / 3600000) % 24);
  const days = Math.floor(ms / 86400000);
  const parts: string[] = [];
  if (days) parts.push(`${pad(days)}d`);
  if (days || hours) parts.push(`${pad(hours)}h`);
  if (days || hours || minutes) parts.push(`${pad(minutes)}m`);
  parts.push(`${pad(seconds)}s`);
  return parts.join(' ');
}

// Port of DurationPipe (webapp-common/shared/pipes/duration.pipe.ts).
export function formatDuration(value?: number | null): string {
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
    result.push(units === 'd' ? String(hours).padStart(2, '0') : String(hours));
    if (result.length === 2) return `${result.join(':')}${units}`;
    units = 'h';
  }
  rest %= 3600;
  const minutes = Math.floor(rest / 60) % 100;
  if (hours && !minutes) return `${result}${units}`;
  if (minutes) {
    result.push(result.length > 0 ? String(minutes).padStart(2, '0') : String(minutes));
    if (result.length === 2) return `${result.join(':')}${units}`;
    units = 'm';
  }
  rest %= 60;
  const seconds = Math.floor(rest) % 100;
  if (seconds) {
    result.push(result.length > 0 ? String(seconds).padStart(2, '0') : String(seconds));
    if (result.length === 2) return `${result.join(':')}${units}`;
    units = 's';
  }
  return `${result.join(':')}${units}`;
}

export const formatNumber = (value?: number | null) => (value === undefined || value === null ? '' : value.toLocaleString('en-US'));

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
export function humanizeValue(unit: string | undefined, value: number): string {
  if (unit === 'Byte' || unit === 'B/s') {
    const suffix = unit === 'B/s' ? '/s' : '';
    const steps = ['B', 'KB', 'MB', 'GB', 'TB'];
    let v = value;
    let i = 0;
    while (Math.abs(v) >= 1024 && i < steps.length - 1) {
      v /= 1024;
      i += 1;
    }
    return `${Number(v.toFixed(2))} ${steps[i]}${suffix}`;
  }
  const abs = Math.abs(value);
  const suffixes: [number, string][] = [[1e9, 'B'], [1e6, 'M'], [1e3, 'K']];
  for (const [limit, symbol] of suffixes) {
    if (abs >= limit) return `${Number((value / limit).toFixed(3))} ${symbol}`.trim();
  }
  return `${Number(value.toFixed(3))}`;
}

export const projectIdOf = (task?: { project?: { id?: string } | string } | null): string => {
  const project = task?.project;
  if (!project) return '*';
  return typeof project === 'string' ? project : project.id || '*';
};
