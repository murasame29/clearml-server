import { createContext, useCallback, useContext, useEffect, useLayoutEffect, useRef, useState, type ReactNode } from 'react';
import { createPortal } from 'react-dom';
import { Button, Modal } from '../../components/ui';
import './projects.css';
import { containsTarget, targetElement } from '../../lib/dom';

/* ---------- Menu (mat-menu look: panel #faf9fd, 40px items, 20px icons) ---------- */

type MenuCtx = { close: () => void };
const MenuContext = createContext<MenuCtx>({ close: () => undefined });

/** Card menu. */
export function Menu({
  button,
  children,
  className,
  onOpenChange,
  minWidth,
}: {
  button: (state: { open: boolean; toggle: () => void }) => ReactNode;
  children: ReactNode;
  className?: string;
  onOpenChange?: (open: boolean) => void;
  minWidth?: number;
}) {
  const [open, setOpen] = useState(false);
  const anchor = useRef<HTMLSpanElement>(null);
  const panel = useRef<HTMLDivElement>(null);
  const [pos, setPos] = useState<{ left: number; top: number } | null>(null);

  const set = useCallback((value: boolean) => {
    setOpen(value);
    if (!value) setPos(null);
    onOpenChange?.(value);
  }, [onOpenChange]);

  useLayoutEffect(() => {
    if (!open || !anchor.current || !panel.current) return;
    const a = anchor.current.getBoundingClientRect();
    const p = panel.current.getBoundingClientRect();
    const left = a.left + p.width > window.innerWidth - 8 ? Math.max(8, a.right - p.width) : a.left;
    const top = a.bottom + p.height > window.innerHeight - 8 ? Math.max(8, a.top - p.height) : a.bottom;
    setPos({ left, top });
  }, [open]);

  useEffect(() => {
    if (!open) return undefined;
    const onDown = (event: MouseEvent) => {
      if (containsTarget(panel.current, event.target) || containsTarget(anchor.current, event.target)) return;
      if (targetElement(event.target)?.closest('.pr-menu-panel')) return;
      set(false);
    };
    const onKey = (event: KeyboardEvent) => { if (event.key === 'Escape') set(false); };
    window.addEventListener('mousedown', onDown);
    window.addEventListener('keydown', onKey);
    return () => {
      window.removeEventListener('mousedown', onDown);
      window.removeEventListener('keydown', onKey);
    };
  }, [open, set]);

  return (
    <span className={`pr-menu-anchor${className ? ` ${className}` : ''}`} ref={anchor} onClick={(event) => event.stopPropagation()}>
      {button({ open, toggle: () => set(!open) })}
      {open ? createPortal(
        <MenuContext.Provider value={{ close: () => set(false) }}>
          <div
            ref={panel}
            className="pr-menu-panel"
            style={{ left: pos?.left ?? 0, top: pos?.top ?? 0, visibility: pos ? 'visible' : 'hidden', minWidth }}
            onClick={(event) => event.stopPropagation()}
          >
            <div className="pr-menu-content">{children}</div>
          </div>
        </MenuContext.Provider>,
        document.body,
      ) : null}
    </span>
  );
}

/** Card menu entry. */
export function MenuItem({
  label,
  icon,
  onClick,
  disabled,
  keepOpen,
  checked,
  sortOrder,
  dataId,
}: {
  label: ReactNode;
  icon?: string;
  onClick?: () => void;
  disabled?: boolean;
  keepOpen?: boolean;
  checked?: boolean;
  sortOrder?: 'asc' | 'desc' | false;
  dataId?: string;
}) {
  const { close } = useContext(MenuContext);
  return (
    <button
      type="button"
      className="pr-menu-item"
      disabled={disabled}
      data-id={dataId}
      onClick={() => {
        onClick?.();
        if (!keepOpen) close();
      }}
    >
      {icon !== undefined ? <span className={`al-icon ${icon}`} /> : null}
      <span className="pr-menu-item__label">{label}</span>
      {checked ? <span className="al-icon al-ico-success pr-menu-item__check" /> : null}
      {sortOrder ? <span className={`al-icon ${sortOrder === 'asc' ? 'al-ico-sort-on-up' : 'al-ico-sort-on-down'} pr-menu-item__check`} /> : null}
    </button>
  );
}

/** Card menu divider. */
export function MenuDivider() {
  return <hr className="pr-menu-divider" />;
}

/** Closes the open card menu. */
export function useMenuClose() {
  return useContext(MenuContext).close;
}

/* ---------- Toast (official snackbar via addMessage) ---------- */

type Toast = { id: number; message: string; severity: 'success' | 'error' | 'warn'; action?: { label: string; run: () => void } };
const toastListeners = new Set<(toast: Toast) => void>();
const toastCounter = { last: 0 };

/** Shows a toast with an optional undo action. */
export function toast(message: string, severity: Toast['severity'] = 'success', action?: Toast['action']) {
  toastCounter.last += 1;
  const item = { id: toastCounter.last, message, severity, action };
  toastListeners.forEach((listener) => listener(item));
}

/** Renders the project page toasts. */
export function ToastHost() {
  const [items, setItems] = useState<Toast[]>([]);
  useEffect(() => {
    const listener = (item: Toast) => {
      setItems((current) => [...current, item]);
      window.setTimeout(() => setItems((current) => current.filter((entry) => entry.id !== item.id)), 5000);
    };
    toastListeners.add(listener);
    return () => { toastListeners.delete(listener); };
  }, []);
  return createPortal(
    <div className="pr-toast-host">
      {items.map((item) => (
        <div key={item.id} className={`pr-toast pr-toast--${item.severity}`} role="status">
          <span>{item.message}</span>
          {item.action ? (
            <button type="button" className="pr-toast__action" onClick={() => { item.action?.run(); setItems((current) => current.filter((entry) => entry.id !== item.id)); }}>
              {item.action.label}
            </button>
          ) : null}
        </div>
      ))}
    </div>,
    document.body,
  );
}

/* ---------- Confirm dialog (official ConfirmDialogComponent) ---------- */

/** Confirmation dialog. */
export function ConfirmDialog({
  title,
  body,
  yes = 'OK',
  no = 'CANCEL',
  iconClass,
  onClose,
  hideNo,
}: {
  title: string;
  body: ReactNode;
  yes?: string;
  no?: string;
  iconClass?: string;
  hideNo?: boolean;
  onClose: (confirmed: boolean) => void;
}) {
  return (
    <Modal
      title={title}
      iconClass={iconClass}
      onClose={() => onClose(false)}
      width={430}
      actions={<>
        {hideNo ? null : <Button variant="outlined" onClick={() => onClose(false)} data-id="CancelButton">{no}</Button>}
        <Button variant="primary" onClick={() => onClose(true)} data-id="ConfirmButton">{yes}</Button>
      </>}
    >
      <div className="pr-confirm-body">{body}</div>
    </Modal>
  );
}

/* ---------- Load-more sentinel (sm-dots-load-more) ---------- */

/** "Load more" dots at the end of a card list. */
export function DotsLoadMore({ loading, onLoadMore }: { loading: boolean; onLoadMore: () => void }) {
  const ref = useRef<HTMLDivElement>(null);
  const callback = useRef(onLoadMore);
  callback.current = onLoadMore;
  useEffect(() => {
    const el = ref.current;
    if (!el || typeof IntersectionObserver === 'undefined') return undefined;
    const observer = new IntersectionObserver((entries) => {
      if (entries.some((entry) => entry.isIntersecting)) callback.current();
    }, { rootMargin: '200px' });
    observer.observe(el);
    return () => observer.disconnect();
  }, []);
  return (
    <div className="pr-load-more" ref={ref}>
      <div className={`pr-dots${loading ? ' pr-dots--loading' : ''}`}><span /><span /><span /></div>
    </div>
  );
}

/* ---------- Outlined field (mat-form-field outline) ---------- */

/** Outlined form field with a floating label. */
export function OutlinedField({
  label,
  required,
  error,
  children,
  focused,
}: {
  label: string;
  required?: boolean;
  error?: string | null;
  children: ReactNode;
  focused?: boolean;
}) {
  return (
    <div className={`pr-field${error ? ' pr-field--error' : ''}${focused ? ' pr-field--focused' : ''}`}>
      <label className="pr-field__label">{label}{required ? <span className="pr-field__req">*</span> : null}</label>
      {children}
      <div className="pr-field__error">{error ?? ''}</div>
    </div>
  );
}

/* ---------- Tag list (sm-tag-list) ---------- */

/** Tag chips. */
export function TagList({ tags, onRemove, onAdd }: { tags?: string[]; onRemove?: (tag: string) => void; onAdd?: () => void }) {
  return (
    <div className="pr-tag-list" onClick={(event) => event.stopPropagation()}>
      {(tags ?? []).map((tag) => (
        <span className="pr-tag" key={tag} title={tag}>
          <span className="pr-tag__text">{tag}</span>
          {onRemove ? <button type="button" className="pr-tag__remove" aria-label={`Remove ${tag}`} onClick={() => onRemove(tag)}><span className="al-icon al-ico-dialog-x" /></button> : null}
        </span>
      ))}
      {onAdd ? <button type="button" className="pr-tag pr-tag--add" onClick={onAdd}><span className="al-icon al-ico-add" /></button> : null}
    </div>
  );
}
