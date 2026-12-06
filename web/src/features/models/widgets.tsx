import { useCallback, useEffect, useLayoutEffect, useRef, useState, useSyncExternalStore, type ReactNode } from 'react';
import { createPortal } from 'react-dom';
import { Button, Modal } from '../../components/ui';
import './models.css';
import { containsTarget } from '../../lib/dom';

/** Icon from the official icon font. */
export const Icon = ({ name, size = '', className = '', ...rest }: { name: string; size?: '' | 'xs' | 'sm' | 'md' | 'lg'; className?: string } & React.HTMLAttributes<HTMLElement>) => (
  <i className={`al-icon ${name} ${size} ${className}`} {...rest} />
);

/** Checkbox operable by mouse and keyboard. */
export function Checkbox({ checked, indeterminate, onChange, label }: { checked: boolean; indeterminate?: boolean; onChange: (checked: boolean, event: React.MouseEvent | React.KeyboardEvent) => void; label?: string }) {
  return (
    <span
      role="checkbox"
      aria-checked={indeterminate ? 'mixed' : checked}
      aria-label={label ?? 'Select'}
      tabIndex={0}
      className={`mdl-chk${checked ? ' checked' : ''}${indeterminate ? ' indeterminate' : ''}`}
      onClick={(event) => { event.stopPropagation(); onChange(!checked, event); }}
      onKeyDown={(event) => { if (event.key === ' ') { event.preventDefault(); onChange(!checked, event); } }}
    />
  );
}

function hashColor(text: string) {
  const h = Array.from({ length: text.length }, (_, i) => text.charCodeAt(i)).reduce((acc, code) => (acc * 31 + code) >>> 0, 0);
  const palette = [['#8b2f2f', '#fff'], ['#212121', '#fff'], ['#2b5797', '#fff'], ['#1f6f50', '#fff'], ['#6a3d9a', '#fff'], ['#b25e00', '#fff'], ['#455a64', '#fff'], ['#00695c', '#fff']];
  return palette[h % palette.length];
}

/** Colored user tag. */
export function Tag({ caption, onRemove, onClick, title }: { caption: string; onRemove?: (tag: string) => void; onClick?: () => void; title?: string }) {
  const [bg, fg] = hashColor(caption);
  return (
    <span className="mdl-tag" title={title ?? caption} onClick={onClick} data-id="tagName">
      <span className="mdl-tag__content" style={{ background: bg, color: fg }}>{caption}</span>
      {onRemove ? <i className="al-icon al-ico-dialog-x sm mdl-tag__remove" style={{ color: fg }} data-id="TagCrossButton" onClick={(e) => { e.stopPropagation(); onRemove(caption); }} /> : null}
      <span className="mdl-tag__arrow" style={{ background: bg }} />
    </span>
  );
}

/** System and user tags with optional add and remove actions. */
export function TagList({ tags, sysTags, onRemove, onAdd, max }: { tags?: string[]; sysTags?: string[]; onRemove?: (tag: string) => void; onAdd?: (event: React.MouseEvent<HTMLElement>) => void; max?: number }) {
  const list = max ? (tags ?? []).slice(0, max) : tags ?? [];
  return (
    <div className="mdl-tag-list">
      {(sysTags ?? []).map((tag) => (
        <span className="mdl-sys-tag" key={`sys-${tag}`} data-id="tagIcon">
          <svg className="cog" width="8" height="16" viewBox="0 0 8 16"><path d="M0,5v6A3,3,0,0,0,0,5Z" /><path d="M8,6.91a.32.32,0,0,0,0-.14.4.4,0,0,0-.33-.23H5.78A5.82,5.82,0,0,0,5.12,5L6.43,3.63a.24.24,0,0,0,.07-.12.32.32,0,0,0,0-.14.33.33,0,0,0,0-.14.83.83,0,0,0-.08-.12L4.89,1.57l-.11-.08-.14,0a.8.8,0,0,0-.15,0l-.11.08L3.06,2.88a5.63,5.63,0,0,0-1.6-.66V.36a.59.59,0,0,0,0-.13A.36.36,0,0,0,1.1,0H0V4a4,4,0,0,1,0,8v4H1.09a.35.35,0,0,0,.26-.11.25.25,0,0,0,.08-.12.32.32,0,0,0,0-.14V13.78a5.88,5.88,0,0,0,1.6-.66l1.31,1.31.12.08.14,0a.36.36,0,0,0,.26-.11l1.54-1.55a.28.28,0,0,0,.08-.11.34.34,0,0,0,0-.14.68.68,0,0,0,0-.14.83.83,0,0,0-.08-.12L5.12,11.06a5.88,5.88,0,0,0,.66-1.6H7.64l.14,0,.11-.08A.42.42,0,0,0,8,9.23a.32.32,0,0,0,0-.14Z" /></svg>
          {tag}
        </span>
      ))}
      {list.map((tag) => <Tag key={tag} caption={tag} onRemove={onRemove} />)}
      {onAdd ? (
        <span className="mdl-tag mdl-tag--add" onClick={onAdd} data-id="addTag">
          <span className="mdl-tag__content"><i className="al-icon al-ico-add xs" /> ADD TAG</span>
          <span className="mdl-tag__arrow" />
        </span>
      ) : null}
    </div>
  );
}

/** Published or draft label of a model. */
export function StatusLabel({ ready, showLabel = true }: { ready?: boolean; showLabel?: boolean }) {
  return (
    <span className={`mdl-status ${ready ? 'published' : 'draft'}`}>
      <i className={`al-icon ${ready ? 'al-ico-published' : 'al-ico-status-draft'}`} />
      {showLabel ? <span>{ready ? 'Published' : 'Draft'}</span> : null}
    </span>
  );
}

/** Shortened id that copies the full id on click. */
export function IdBadge({ id }: { id: string }) {
  return (
    <span className="mdl-id-badge" title={`Click to copy ID: ${id}`} onClick={() => { void navigator.clipboard?.writeText(id); toast('success', 'Model ID copied to clipboard'); }}>
      <span className="mdl-id-badge__label">ID</span>
      <span className="mdl-id-badge__id">{id.length > 9 ? `${id.slice(0, 7)}...` : id}</span>
    </span>
  );
}

// ---- toasts ----
type Toast = { id: number; severity: 'success' | 'error' | 'warn'; text: string; action?: { name: string; run: () => void } };
const toastStore: { toasts: Toast[]; next: number } = { toasts: [], next: 1 };
const dropToast = (id: number) => { toastStore.toasts = toastStore.toasts.filter((t) => t.id !== id); };
const listeners = new Set<() => void>();
const emit = () => listeners.forEach((l) => l());
/** Shows a toast with an optional action. */
export function toast(severity: Toast['severity'], text: string, action?: Toast['action']) {
  const item = { id: toastStore.next, severity, text, action };
  toastStore.next += 1;
  toastStore.toasts = [...toastStore.toasts, item];
  emit();
  window.setTimeout(() => { dropToast(item.id); emit(); }, severity === 'error' ? 8000 : 5000);
}
/** Renders the model page toasts. */
export function ToastHost() {
  const list = useSyncExternalStore((cb) => { listeners.add(cb); return () => listeners.delete(cb); }, () => toastStore.toasts);
  return createPortal(
    <div className="mdl-toasts">
      {list.map((t) => (
        <div key={t.id} className={`mdl-toast ${t.severity}`}>
          <span>{t.text}</span>
          {t.action ? <button onClick={() => { t.action?.run(); dropToast(t.id); emit(); }}>{t.action.name}</button> : null}
          <button aria-label="Close" onClick={() => { dropToast(t.id); emit(); }}><i className="al-icon al-ico-dialog-x sm" /></button>
        </div>
      ))}
    </div>,
    document.body,
  );
}

// ---- popup menu ----
/** Floating menu positioned at an element or a point. */
export function Popup({ anchor, onClose, children, className = '', align = 'left', width }: { anchor: { x: number; y: number } | HTMLElement | null; onClose: () => void; children: ReactNode; className?: string; align?: 'left' | 'right'; width?: number }) {
  const ref = useRef<HTMLDivElement>(null);
  const [pos, setPos] = useState<{ left: number; top: number } | null>(null);
  useLayoutEffect(() => {
    if (!anchor || !ref.current) return;
    const rect = ref.current.getBoundingClientRect();
    const a = anchor instanceof HTMLElement ? anchor.getBoundingClientRect() : null;
    const startLeft = a ? (align === 'right' ? a.right - rect.width : a.left) : anchor instanceof HTMLElement ? 0 : anchor.x;
    const startTop = a ? a.bottom + 2 : anchor instanceof HTMLElement ? 0 : anchor.y;
    const left = Math.max(8, Math.min(startLeft, window.innerWidth - rect.width - 8));
    const top = Math.max(8, Math.min(startTop, window.innerHeight - rect.height - 8));
    setPos({ left, top });
  }, [anchor, align, children]);
  useEffect(() => {
    if (!anchor) return undefined;
    const down = (event: MouseEvent) => { if (ref.current && !containsTarget(ref.current, event.target)) onClose(); };
    const key = (event: KeyboardEvent) => { if (event.key === 'Escape') onClose(); };
    document.addEventListener('mousedown', down, true);
    document.addEventListener('keydown', key);
    return () => { document.removeEventListener('mousedown', down, true); document.removeEventListener('keydown', key); };
  }, [anchor, onClose]);
  if (!anchor) return null;
  return createPortal(
    <div ref={ref} className={`mdl-popup ${className}`} style={{ left: pos?.left ?? -9999, top: pos?.top ?? -9999, width }} role="menu">{children}</div>,
    document.body,
  );
}

/** Menu entry. */
export function MenuItem({ icon, children, disabled, onClick, dataId, trailing }: { icon?: string; children: ReactNode; disabled?: boolean; onClick?: (event: React.MouseEvent) => void; dataId?: string; trailing?: ReactNode }) {
  return (
    <button className="mdl-menu-item" role="menuitem" disabled={disabled} data-id={dataId} onClick={onClick}>
      {icon ? <i className={`al-icon ${icon}`} /> : null}
      <span className="mdl-menu-item__text">{children}</span>
      {trailing}
    </button>
  );
}

/** Confirmation dialog. */
export function ConfirmDialog({ title, body, yes, no = 'Cancel', iconClass, danger, onClose, centerText = true }: { title: string; body: ReactNode; yes: string; no?: string; iconClass?: string; danger?: boolean; onClose: (confirmed: boolean) => void; centerText?: boolean }) {
  const close = useCallback(() => onClose(false), [onClose]);
  return (
    <Modal
      title={title}
      iconClass={iconClass}
      onClose={close}
      actions={<><Button variant="outlined" onClick={close} data-id="cancel">{no}</Button><Button variant={danger ? 'danger' : 'primary'} onClick={() => onClose(true)} data-id="confirm">{yes}</Button></>}
    >
      <div className={`mdl-confirm-body${centerText ? ' center' : ''}`}>{body}</div>
    </Modal>
  );
}

/** Text that turns into an input when edited. */
export function InlineEdit({ value, editable = true, multiline, required, minLength = 0, onSave, onActiveChange, children, placeholder }: { value: string; editable?: boolean; multiline?: boolean; required?: boolean; minLength?: number; onSave: (value: string) => void; onActiveChange?: (active: boolean) => void; children: ReactNode; placeholder?: string }) {
  const [editing, setEditing] = useState(false);
  const [draft, setDraft] = useState(value);
  useEffect(() => { if (!editing) setDraft(value); }, [value, editing]);
  const start = () => { setEditing(true); onActiveChange?.(true); };
  const stop = () => { setEditing(false); onActiveChange?.(false); };
  const valid = (!required || draft.trim().length > 0) && draft.trim().length >= minLength;
  const save = () => { if (!valid) return; stop(); if (draft !== value) onSave(draft); };
  if (!editing) {
    return (
      <span className="mdl-inline-edit">
        {children}
        {editable ? <button className="mdl-icon-btn mdl-inline-edit__btn" aria-label="Edit" data-id="editButton" onClick={start}><i className="al-icon al-ico-edit" /></button> : null}
      </span>
    );
  }
  return (
    <span className={`mdl-inline-edit editing${multiline ? ' multiline' : ''}`}>
      {multiline ? (
        <textarea autoFocus className="mdl-input" value={draft} placeholder={placeholder} onChange={(e) => setDraft(e.target.value)} onKeyDown={(e) => { if (e.key === 'Escape') { setDraft(value); stop(); } }} />
      ) : (
        <input autoFocus className="mdl-input" value={draft} placeholder={placeholder} onChange={(e) => setDraft(e.target.value)} onKeyDown={(e) => { if (e.key === 'Enter') save(); if (e.key === 'Escape') { setDraft(value); stop(); } }} />
      )}
      <button className="mdl-icon-btn" aria-label="Save" data-id="saveButton" disabled={!valid} onClick={save}><i className="al-icon al-ico-success" /></button>
      <button className="mdl-icon-btn" aria-label="Cancel" data-id="cancelButton" onClick={() => { setDraft(value); stop(); }}><i className="al-icon al-ico-dialog-x" /></button>
    </span>
  );
}

/** Button that copies text to the clipboard. */
export function CopyButton({ text }: { text: string }) {
  return <button className="mdl-icon-btn" aria-label="Copy" title="Copy to clipboard" onClick={() => { void navigator.clipboard?.writeText(text); toast('success', 'Copied to clipboard'); }}><i className="al-icon al-ico-copy-to-clipboard" /></button>;
}

/** Loading spinner. */
export function Spinner() {
  return <div className="mdl-spinner" role="status"><span className="spinner" /></div>;
}
