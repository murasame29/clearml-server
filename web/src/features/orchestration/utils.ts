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

/** Port of DurationPipe (webapp-common/shared/pipes/duration.pipe.ts). */
export const formatDuration = durationText;

/** Formats a number with thousands separators. */
export const formatNumber = (value?: number | null) => (value === undefined || value === null ? '' : value.toLocaleString('en-US'));

const HOUR = 3600;
const DAY = HOUR * 24;

export const timeFrameOptions = [
  { label: '3 Hours', value: String(3 * HOUR) },
  { label: '6 Hours', value: String(6 * HOUR) },
  { label: '12 Hours', value: String(12 * HOUR) },
  { label: '1 Day', value: String(DAY) },
  { label: '1 Week', value: String(DAY * 7) },
  { label: '1 Month', value: String(DAY * 30) },
];

// Port of humanizeUsage for byte-like units used by the charts.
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

