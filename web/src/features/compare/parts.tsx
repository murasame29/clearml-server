import { useEffect, useRef, useState, type ReactNode } from 'react';
import { containsTarget } from '../../lib/dom';

/** Icon from the official icon font. */
export const Icon = ({ name, className = '', size, onClick, title }: { name: string; className?: string; size?: 'sm' | 'md' | 'lg' | 'xl' | 'xxl'; onClick?: (event: React.MouseEvent) => void; title?: string }) => (
  <i className={`al-icon al-ico-${name}${size ? ` ${size}` : ''}${className ? ` ${className}` : ''}`} onClick={onClick} title={title} />
);

/** Icon-only button. */
export function IconButton({ icon, title, onClick, disabled, small, className = '', ...rest }: { icon: string; title?: string; onClick?: (event: React.MouseEvent<HTMLButtonElement>) => void; disabled?: boolean; small?: boolean; className?: string } & Record<string, unknown>) {
  return (
    <button type="button" className={`cmp-icon-button${small ? ' sm' : ''}${className ? ` ${className}` : ''}`} title={title} onClick={onClick} disabled={disabled} {...rest}>
      <i className={`al-icon al-ico-${icon}`} />
    </button>
  );
}

/** Labeled switch. */
export function Toggle({ checked, onChange, label }: { checked: boolean; onChange: (value: boolean) => void; label: ReactNode }) {
  return (
    <label className="cmp-toggle">
      <button type="button" role="switch" aria-checked={checked} className={`cmp-switch${checked ? ' on' : ''}`} onClick={() => onChange(!checked)}>
        <span className="cmp-switch__track" />
        <span className="cmp-switch__handle">
          <svg viewBox="0 0 24 24" width="12" height="12" aria-hidden="true">
            {checked ? <path d="M19.69,5.23L8.96,15.96l-4.23-4.23L2.96,13.5l6,6L21.46,7L19.69,5.23z" /> : <path d="M20 13H4v-2h16v2z" />}
          </svg>
        </span>
      </button>
      <span className="cmp-toggle__label" onClick={() => onChange(!checked)}>{label}</span>
    </label>
  );
}

/** Calls `close` on a click outside the returned element or on Escape. */
export function useClickOutside<T extends HTMLElement>(open: boolean, close: () => void) {
  const ref = useRef<T>(null);
  useEffect(() => {
    if (!open) return undefined;
    const handler = (event: MouseEvent) => {
      if (!containsTarget(ref.current, event.target)) close();
    };
    document.addEventListener('mousedown', handler);
    return () => document.removeEventListener('mousedown', handler);
  }, [open, close]);
  return ref;
}

/** Shortened id that copies the full id on click. */
export function IdBadge({ id, onCopied }: { id: string; onCopied?: () => void }) {
  return (
    <div
      className="cmp-id-badge"
      title={id}
      onClick={() => {
        void navigator.clipboard?.writeText(id);
        onCopied?.();
      }}
    >
      <svg width="22" height="18" viewBox="0 0 22 18" aria-hidden="true">
        <path d="M4 0h18v18H4a4 4 0 0 1-4-4V4a4 4 0 0 1 4-4z" fill="#0060a7" />
        <text x="11" y="13" textAnchor="middle" fontSize="9" fontWeight="700" fill="#fff" fontFamily="Heebo, sans-serif">ID</text>
      </svg>
      <span className="hash">{id.slice(0, 8)}<span className="three-dots">...</span></span>
    </div>
  );
}

const STATUS_ICON: Record<string, string> = {
  published: 'published', completed: 'completed', closed: 'completed', in_progress: 'running', failed: 'failed', stopped: 'abort', queued: 'queue', created: 'status-draft', unknown: 'status-draft',
};

/** Task status label. */
export function StatusLabel({ status }: { status?: string }) {
  const value = status ?? 'unknown';
  const labels: Record<string, string> = { in_progress: 'Running', created: 'Draft', published: 'Published', completed: 'Completed', closed: 'Closed', failed: 'Failed', stopped: 'Aborted', queued: 'Pending' };
  const label = labels[value] ?? value.charAt(0).toUpperCase() + value.slice(1);
  return (
    <div className={`cmp-status ${value}`}>
      <i className={`al-icon al-ico-${STATUS_ICON[value] ?? 'status-draft'}`} />
      <div className="label">{label}</div>
    </div>
  );
}

/** Tag chips. */
export function TagList({ tags }: { tags?: string[] }) {
  if (!tags?.length) return <div className="cmp-tag-list" />;
  return (
    <div className="cmp-tag-list">
      {tags.map((tag) => <span key={tag} className="cmp-tag" title={tag}>{tag}</span>)}
    </div>
  );
}

const toastState: { timer?: number } = {};

function toastElement(): HTMLElement {
  const existing = document.getElementById('cmp-toast');
  if (existing) return existing;
  const el = document.createElement('div');
  el.id = 'cmp-toast';
  el.className = 'cmp-toast';
  document.body.appendChild(el);
  return el;
}

/** Shows a short message in the compare page toast. */
export function showToast(message: string) {
  const el = toastElement();
  el.textContent = message;
  el.classList.add('show');
  window.clearTimeout(toastState.timer);
  toastState.timer = window.setTimeout(() => el.classList.remove('show'), 3000);
}

/** Dropdown menu of string options. */
export function Dropdown<T extends string>({ value, options, onChange, trigger, className = '' }: {
  value: T;
  options: { value: T; label: string; icon?: string }[];
  onChange: (value: T) => void;
  trigger: ReactNode;
  className?: string;
}) {
  const [open, setOpen] = useState(false);
  const ref = useClickOutside<HTMLDivElement>(open, () => setOpen(false));
  return (
    <div className={`cmp-select ${className}${open ? ' open' : ''}`} ref={ref}>
      <button type="button" className="cmp-select__trigger" onClick={() => setOpen((state) => !state)} aria-haspopup="listbox" aria-expanded={open}>
        <span className="cmp-select__value">{trigger}</span>
        <span className="cmp-select__arrow" />
      </button>
      {open ? (
        <div className="cmp-select__panel" role="listbox">
          {options.map((option) => (
            <button key={option.value} type="button" role="option" aria-selected={option.value === value} className={`cmp-select__option${option.value === value ? ' selected' : ''}`} onClick={() => { onChange(option.value); setOpen(false); }}>
              {option.icon ? <i className={`al-icon al-ico-${option.icon}`} /> : null}{option.label}
            </button>
          ))}
        </div>
      ) : null}
    </div>
  );
}

/** Placeholder for an empty chart area. */
export function EmptyOutput({ icon, title, children }: { icon: string; title: string; children?: ReactNode }) {
  return (
    <div className="cmp-no-output">
      <i className={`al-icon al-ico-${icon} xxl`} />
      <h4>{title}</h4>
      {children}
    </div>
  );
}
