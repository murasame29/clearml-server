import { formatDistanceToNowStrict, parseISO } from 'date-fns';

/** Formats a timestamp as a local date and time. */
export function formatDate(value?: string | number | null): string {
  if (!value) return '—';
  const date = typeof value === 'number' ? new Date(value) : parseISO(value);
  if (Number.isNaN(date.getTime())) return '—';
  return date.toLocaleString(undefined, {
    year: 'numeric',
    month: 'short',
    day: '2-digit',
    hour: '2-digit',
    minute: '2-digit',
  });
}

/** Formats a timestamp relative to now, such as "5 minutes ago". */
export function formatRelative(value?: string | number | null): string {
  if (!value) return '—';
  const date = typeof value === 'number' ? new Date(value) : parseISO(value);
  if (Number.isNaN(date.getTime())) return '—';
  return `${formatDistanceToNowStrict(date)} ago`;
}

/** Formats a duration in seconds as a compact human string. */
export function formatDuration(seconds?: number | null): string {
  if (!seconds || seconds < 0) return '—';
  const hours = Math.floor(seconds / 3600);
  const minutes = Math.floor((seconds % 3600) / 60);
  const secs = Math.floor(seconds % 60);
  if (hours > 0) return `${hours}h ${minutes}m`;
  if (minutes > 0) return `${minutes}m ${secs}s`;
  return `${secs}s`;
}

/** Shortens an id for display. */
export function shortId(id?: string): string {
  return id ? id.slice(0, 8) : '—';
}

/** Converts snake_case or lower case text to Title Case. */
export function titleCase(value?: string): string {
  if (!value) return 'Unknown';
  return value
    .replace(/[_-]+/g, ' ')
    .replace(/\b\w/g, (letter) => letter.toUpperCase());
}

/** Returns the display name of a project reference. */
export function projectName(ref?: { name?: string; id?: string }): string {
  return ref?.name || (ref?.id ? shortId(ref.id) : '—');
}

/** Formats seconds as HH:MM:SS. */
export function formatClock(seconds?: number | null): string {
  const total = Math.max(0, Math.floor(seconds ?? 0));
  const hours = Math.floor(total / 3600);
  const minutes = Math.floor((total % 3600) / 60);
  const secs = total % 60;
  return [hours, minutes, secs].map((value) => String(value).padStart(2, '0')).join(':');
}

/** Formats a timestamp as a short time of day. */
export function formatTimeShort(value?: string | number | null): string {
  if (!value) return '—';
  const date = typeof value === 'number' ? new Date(value) : parseISO(value);
  if (Number.isNaN(date.getTime())) return '—';
  return date.toLocaleDateString(undefined, { month: 'short', day: 'numeric', year: 'numeric' });
}

/** Converts a cell value of unknown type to display text; objects are shown as JSON. */
export function displayValue(value: unknown): string {
  if (value === null || value === undefined) return '';
  if (typeof value === 'string') return value;
  if (typeof value === 'number' || typeof value === 'boolean' || typeof value === 'bigint') return value.toString();
  return JSON.stringify(value) ?? '';
}
