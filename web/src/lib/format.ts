import { formatDistanceToNowStrict, parseISO } from 'date-fns';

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

export function formatRelative(value?: string | number | null): string {
  if (!value) return '—';
  const date = typeof value === 'number' ? new Date(value) : parseISO(value);
  if (Number.isNaN(date.getTime())) return '—';
  return `${formatDistanceToNowStrict(date)} ago`;
}

export function formatDuration(seconds?: number | null): string {
  if (!seconds || seconds < 0) return '—';
  const hours = Math.floor(seconds / 3600);
  const minutes = Math.floor((seconds % 3600) / 60);
  const secs = Math.floor(seconds % 60);
  if (hours > 0) return `${hours}h ${minutes}m`;
  if (minutes > 0) return `${minutes}m ${secs}s`;
  return `${secs}s`;
}

export function shortId(id?: string): string {
  return id ? id.slice(0, 8) : '—';
}

export function titleCase(value?: string): string {
  if (!value) return 'Unknown';
  return value
    .replace(/[_-]+/g, ' ')
    .replace(/\b\w/g, (letter) => letter.toUpperCase());
}

export function projectName(ref?: { name?: string; id?: string }): string {
  return ref?.name || (ref?.id ? shortId(ref.id) : '—');
}

export function formatClock(seconds?: number | null): string {
  const total = Math.max(0, Math.floor(seconds ?? 0));
  const hours = Math.floor(total / 3600);
  const minutes = Math.floor((total % 3600) / 60);
  const secs = total % 60;
  return [hours, minutes, secs].map((value) => String(value).padStart(2, '0')).join(':');
}

export function formatTimeShort(value?: string | number | null): string {
  if (!value) return '—';
  const date = typeof value === 'number' ? new Date(value) : parseISO(value);
  if (Number.isNaN(date.getTime())) return '—';
  return date.toLocaleDateString(undefined, { month: 'short', day: 'numeric', year: 'numeric' });
}
