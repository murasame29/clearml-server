import { formatDistanceToNowStrict, parseISO } from 'date-fns';
import { STATUS_ICONS, STATUS_LABELS, TYPE_LABELS, type TaskRow } from './model';
import { displayValue } from '../../lib/format';
import { fieldOf } from '../../lib/json';

/** Checkbox with an indeterminate state, operable by mouse and keyboard. */
export function Checkbox({ checked, indeterminate, onChange, disabled, title, testId }: {
  checked: boolean; indeterminate?: boolean; onChange?: (checked: boolean, event: React.MouseEvent | React.KeyboardEvent) => void; disabled?: boolean; title?: string; testId?: string;
}) {
  return (
    <span
      role="checkbox"
      aria-checked={indeterminate ? 'mixed' : checked}
      aria-disabled={disabled}
      tabIndex={0}
      title={title}
      data-id={testId}
      className={`tk-checkbox-box${checked || indeterminate ? ' checked' : ''}${indeterminate ? ' mixed' : ''}${disabled ? ' disabled' : ''}`}
      onClick={(event) => { event.stopPropagation(); if (!disabled) onChange?.(!checked, event); }}
      onKeyDown={(event) => { if (event.key === ' ' || event.key === 'Enter') { event.preventDefault(); if (!disabled) onChange?.(!checked, event); } }}
    >
      {indeterminate ? <span className="tk-checkbox-box__mixed" /> : checked ? (
        <svg viewBox="0 0 24 24" focusable="false"><path fill="none" stroke="currentColor" strokeWidth="3.12" d="M1.73,12.91 8.1,19.28 22.79,4.59" /></svg>
      ) : null}
    </span>
  );
}

const PALETTE = ['#023f5c', '#34506d', '#4a3c6e', '#6b3a4a', '#7a4b1e', '#2e5e4e', '#5b5b1f', '#3e4a89', '#6a2c5a', '#8c5a00', '#2f5f7a', '#51543b'];
const hashColor = (value: string) => {
  const hash = Array.from({ length: value.length }, (_, index) => value.charCodeAt(index)).reduce((acc, code) => (acc * 31 + code) >>> 0, 0);
  return PALETTE[hash % PALETTE.length];
};

/** System and user tags of a task. */
export function TagList({ tags, systemTags }: { tags?: string[]; systemTags?: string[] }) {
  const sys = (systemTags ?? []).filter((tag) => !['archived', 'development', 'pipeline', 'dataset'].includes(tag));
  return (
    <div className="tk-tag-list">
      {sys.map((tag) => (
        <span className="tk-sys-tag" key={`s-${tag}`} title={tag}>
          <svg viewBox="0 0 8 16" focusable="false" aria-hidden="true"><path d="M1 5l2 2.5L1 10" fill="none" stroke="currentColor" strokeWidth="1.4" /></svg>
          {tag}
        </span>
      ))}
      {(tags ?? []).map((tag) => (
        <span className="tk-user-tag" key={tag} style={{ '--tag-color': hashColor(tag) }} title={tag}>
          <span className="tk-user-tag__content">{tag}</span>
          <span className="tk-user-tag__arrow" />
        </span>
      ))}
    </div>
  );
}

/** Task status with its icon and an optional progress value. */
export function StatusLabel({ status, progress, showLabel = true }: { status?: string; progress?: number; showLabel?: boolean }) {
  const key = status ?? 'unknown';
  return (
    <div className={`tk-status tk-status--${key}${showLabel ? '' : ' tk-status--icon-only'}`} title={showLabel ? undefined : STATUS_LABELS[key] ?? key}>
      <span className={`al-icon ${STATUS_ICONS[key] ?? 'al-ico-status-draft'} inline`} />
      {showLabel ? <span className="tk-status__label">{STATUS_LABELS[key] ?? key}</span> : null}
      {showLabel && key === 'in_progress' && progress ? <span className="tk-status__progress">{Math.round(progress)}%</span> : showLabel ? <span /> : null}
    </div>
  );
}

/** Task type with its icon. */
export function TypeLabel({ type }: { type?: string }) {
  const key = (type ?? 'training').replace(/_/g, '-');
  return (
    <div className="tk-type">
      <span className={`al-icon al-ico-type-${key} sm`} />
      <span>{TYPE_LABELS[type ?? 'training'] ?? type}</span>
    </div>
  );
}

/** "x minutes ago" text of a timestamp. */
export const timeAgo = (value?: string) => {
  if (!value) return '';
  const date = parseISO(value);
  if (Number.isNaN(date.getTime())) return '';
  return `${formatDistanceToNowStrict(date)} ago`;
};

/** Full local date and time of a timestamp. */
export const fullDate = (value?: string) => {
  if (!value) return undefined;
  const date = parseISO(value);
  return Number.isNaN(date.getTime()) ? undefined : date.toLocaleString();
};

/** Run time of a task in the official table format. */
export const formatRunTime = (seconds?: number) => {
  if (!seconds || seconds < 0) return '';
  const days = Math.floor(seconds / 86400);
  const hours = Math.floor((seconds % 86400) / 3600);
  const minutes = Math.floor((seconds % 3600) / 60);
  const secs = Math.floor(seconds % 60);
  const parts = [days && `${days}d`, hours && `${hours}h`, minutes && `${minutes}m`, (secs || !(days || hours || minutes)) && `${secs}s`].filter(Boolean);
  return parts.join(' ');
};

/** Plain text of a table cell, used for CSV export. */
export function cellText(task: TaskRow, id: string): string {
  switch (id) {
    case 'users': return task.user?.name ?? 'Unknown User';
    case 'project.name': return task.project?.name ?? '';
    default: return displayValue(fieldOf(task, id));
  }
}
