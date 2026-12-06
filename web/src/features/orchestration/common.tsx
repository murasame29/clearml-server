import { useEffect, useLayoutEffect, useRef, useState, type ReactNode } from 'react';
import { createPortal } from 'react-dom';
import { NavLink, useLocation } from 'react-router-dom';
import { Button, Modal } from '../../components/ui';
import { SORT_ASC, type SortField } from './utils';
import { containsTarget } from '../../lib/dom';
import { fireAndForget } from '../../lib/async';

/** Workers and queues page tabs. */
export function HeaderTabs({ tabs }: { tabs: { to: string; label: string }[] }) {
  const [host, setHost] = useState<Element | null>(null);
  const location = useLocation();
  useLayoutEffect(() => {
    setHost(document.querySelector('.sm-header .header-container > div:nth-child(2)'));
  }, [location.pathname]);
  if (!host) return null;
  return createPortal(
    <nav className="header-tabs" role="tablist" aria-label="Section navigation">
      {tabs.map((tab) => (
        <NavLink key={tab.to} to={tab.to} role="tab" className={({ isActive }) => `header-tab${isActive ? ' active' : ''}`}>{tab.label}</NavLink>
      ))}
    </nav>,
    host,
  );
}

export type Column<T> = {
  id: string;
  header: string;
  width?: number;
  sortable?: boolean;
  className?: string;
  filtered?: boolean;
  filterContent?: ReactNode;
  render?: (row: T) => ReactNode;
};

type ColumnHeader = Pick<Column<unknown>, 'id' | 'header' | 'sortable' | 'filtered' | 'filterContent'>;

function FilterPopover({ column }: { column: ColumnHeader }) {
  const [open, setOpen] = useState(false);
  const ref = useRef<HTMLDivElement>(null);
  useEffect(() => {
    if (!open) return undefined;
    const close = (event: Event) => { if (!containsTarget(ref.current, event.target)) setOpen(false); };
    document.addEventListener('pointerdown', close);
    return () => document.removeEventListener('pointerdown', close);
  }, [open]);
  return (
    <div className="orch-filter" ref={ref}>
      <button type="button" className={`orch-sort__btn filter${column.filtered ? ' on' : ''}`} aria-label={`Filter ${column.header}`} aria-expanded={open} onClick={() => setOpen((v) => !v)}>
        <span className={`al-icon ${column.filtered ? 'al-ico-filter-on' : 'al-ico-filter-off'}`} />
      </button>
      {open ? <div className="orch-filter__panel">{column.filterContent}</div> : null}
    </div>
  );
}

/** Column header with sort and filter controls. */
export function SortHeader({ column, sort, onSort }: { column: ColumnHeader; sort: SortField[]; onSort: (id: string, shift: boolean) => void }) {
  const order = sort.find((field) => field.field === column.id)?.order;
  const icon = !order ? 'al-ico-sort-off' : order === SORT_ASC ? 'al-ico-sort-on-up' : 'al-ico-sort-on-down';
  return (
    <div className="orch-sort">
      {column.sortable ? (
        <button type="button" className="orch-sort__btn" aria-label={`Sort by ${column.header}`} onClick={(event) => onSort(column.id, event.shiftKey)}>
          <span className={`al-icon ${icon}`}>{order ? <><span className="path1" /><span className="path2" /></> : null}</span>
        </button>
      ) : null}
      <span
        className={`orch-sort__label${order ? ' active' : ''}${column.sortable ? ' orch-pointer' : ''}`}
        onClick={column.sortable ? (event) => onSort(column.id, event.shiftKey) : undefined}
      >{column.header}</span>
      {column.filterContent ? <FilterPopover column={column} /> : null}
    </div>
  );
}

/** Sortable, filterable table of the orchestration pages. */
export function DataTable<T>({
  columns,
  rows,
  rowKey,
  sort,
  onSort,
  selectedId,
  contextId,
  onRowClick,
  onRowContextMenu,
  empty,
  emptyHeader,
  fillColumn,
  rowClassName,
}: {
  columns: Column<T>[];
  rows: T[];
  rowKey: (row: T) => string;
  sort: SortField[];
  onSort: (id: string, shift: boolean) => void;
  selectedId?: string | null;
  contextId?: string | null;
  onRowClick?: (row: T) => void;
  onRowContextMenu?: (row: T, event: React.MouseEvent) => void;
  empty?: ReactNode;
  emptyHeader?: boolean;
  fillColumn?: boolean;
  rowClassName?: (row: T) => string;
}) {
  return (
    <div className="orch-table">
      <table>
        <colgroup>
          {columns.map((column) => <col key={column.id} style={column.width ? { width: column.width } : undefined} />)}
          {fillColumn ? <col /> : null}
        </colgroup>
        <thead>
          <tr>
            {columns.map((column, index) => (
              <th key={column.id} className={index === 0 ? 'first' : undefined}>
                <SortHeader column={column} sort={sort} onSort={onSort} />
              </th>
            ))}
            {fillColumn ? <th /> : null}
          </tr>
        </thead>
        {rows.length > 0 || emptyHeader === false ? (
          <tbody>
            {rows.map((row) => {
              const id = rowKey(row);
              return (
                <tr
                  key={id}
                  className={`${selectedId === id ? 'selected ' : ''}${contextId === id ? 'context ' : ''}${rowClassName?.(row) ?? ''}`}
                  onClick={onRowClick ? () => onRowClick(row) : undefined}
                  onContextMenu={onRowContextMenu ? (event) => onRowContextMenu(row, event) : undefined}
                >
                  {columns.map((column, index) => (
                    <td key={column.id} className={index === 0 ? 'first' : undefined}>{column.render ? column.render(row) : null}</td>
                  ))}
                  {fillColumn ? <td /> : null}
                </tr>
              );
            })}
          </tbody>
        ) : null}
      </table>
      {rows.length === 0 && empty ? <div className="orch-table__empty">{empty}</div> : null}
    </div>
  );
}

/** Placeholder dash for an empty cell. */
export function Dash() {
  return <span>&mdash;</span>;
}

/** Text truncated with an ellipsis and a title. */
export function Ellipsis({ children, title }: { children: ReactNode; title?: string }) {
  return <span className="ellipsis" title={title}>{children}</span>;
}

export type MenuItemDef = { label: string; disabled?: boolean; icon?: string; onClick: () => void };

/** Context menu at a point. */
export function ContextMenu({ position, items, onClose, dark }: { position: { x: number; y: number }; items: MenuItemDef[]; onClose: () => void; dark?: boolean }) {
  const ref = useRef<HTMLDivElement>(null);
  useEffect(() => {
    const close = (event: Event) => {
      if (!containsTarget(ref.current, event.target)) onClose();
    };
    const key = (event: KeyboardEvent) => event.key === 'Escape' && onClose();
    document.addEventListener('pointerdown', close);
    document.addEventListener('keydown', key);
    window.addEventListener('blur', onClose);
    return () => {
      document.removeEventListener('pointerdown', close);
      document.removeEventListener('keydown', key);
      window.removeEventListener('blur', onClose);
    };
  }, [onClose]);
  const left = Math.min(position.x, window.innerWidth - 220);
  const top = Math.min(position.y, window.innerHeight - items.length * 40 - 16);
  return createPortal(
    <div ref={ref} className={`orch-menu${dark ? ' dark' : ''}`} role="menu" style={{ left, top }}>
      {items.map((item) => (
        <button
          key={item.label}
          type="button"
          role="menuitem"
          className="orch-menu__item"
          disabled={item.disabled}
          onClick={() => { onClose(); item.onClick(); }}
        >
          {item.icon ? <span className={`al-icon ${item.icon}`} /> : null}
          {item.label}
        </button>
      ))}
    </div>,
    document.body,
  );
}

/** Search field with an optional regular expression toggle. */
export function SearchBox({ value, onChange, regExp, onRegExp, placeholder }: { value: string; onChange: (value: string) => void; regExp: boolean; onRegExp: (value: boolean) => void; placeholder: string }) {
  return (
    <div className="orch-search">
      <input value={value} onChange={(event) => onChange(event.target.value)} placeholder={placeholder} aria-label={placeholder} />
      {value ? (
        <button type="button" className="orch-search__btn" aria-label="Clear search" onClick={() => onChange('')}><span className="al-icon al-ico-dialog-x sm" /></button>
      ) : null}
      <button type="button" className={`orch-search__btn reg${regExp ? ' on' : ''}`} aria-pressed={regExp} title="Use regular expression" onClick={() => onRegExp(!regExp)}>.*</button>
      <span className="orch-search__icon al-icon al-ico-search" aria-hidden="true" />
    </div>
  );
}

/** Dropdown select. */
export function SelectBox({ value, options, onChange, label, className }: { value: string; options: { label: string; value: string }[]; onChange: (value: string) => void; label: string; className?: string }) {
  return (
    <label className={`orch-select${className ? ` ${className}` : ''}`}>
      <select aria-label={label} value={value} onChange={(event) => onChange(event.target.value)}>
        {options.map((option) => <option key={option.value} value={option.value}>{option.label}</option>)}
      </select>
      <span className="orch-select__arrow" aria-hidden="true" />
    </label>
  );
}

/** Button that copies text to the clipboard. */
export function CopyButton({ text, label }: { text: string; label: string }) {
  const [copied, setCopied] = useState(false);
  return (
    <button
      type="button"
      className="orch-icon-btn"
      title={label}
      aria-label={label}
      onClick={(event) => {
        event.stopPropagation();
        fireAndForget(async () => {
          await navigator.clipboard?.writeText(text);
          setCopied(true);
          window.setTimeout(() => setCopied(false), 1200);
        });
      }}
    >
      <span className={`al-icon ${copied ? 'al-ico-success' : 'al-ico-copy-to-clipboard'} sm`} />
    </button>
  );
}

/** Confirmation dialog. */
export function ConfirmDialog({
  title,
  iconClass,
  iconColor,
  yes,
  no = 'Cancel',
  danger,
  onClose,
  onConfirm,
  children,
}: {
  title: string;
  iconClass: string;
  iconColor?: string;
  yes: string;
  no?: string;
  danger?: boolean;
  onClose: () => void;
  onConfirm: () => void;
  children: ReactNode;
}) {
  return (
    <Modal
      title={title}
      iconClass={iconClass}
      onClose={onClose}
      actions={(
        <div className="orch-dialog-buttons">
          <Button className="btn--stroked" variant="outlined" onClick={onClose}>{no}</Button>
          <Button className={`btn--flat${danger ? ' orch-danger' : ''}`} variant="primary" onClick={onConfirm}>{yes}</Button>
        </div>
      )}
    >
      <div className="orch-dialog-body" style={iconColor ? { '--dialog-icon-color': iconColor } : undefined}>{children}</div>
    </Modal>
  );
}

/** Auto-refresh toggle button. */
export function RefreshButton({ auto, onClick }: { auto: boolean; onClick: () => void }) {
  return (
    <button type="button" className="orch-round-btn" aria-label="Refresh" title={auto ? 'Auto refresh on (click to pause)' : 'Auto refresh off'} onClick={onClick}>
      <svg width="24" height="24" viewBox="0 0 24 24" aria-hidden="true">
        <path fill="currentColor" d="M13.79,19.79l1.61,1.61c-1.06.38-2.2.6-3.4.6-5.52,0-10-4.48-10-10,0-1.97.58-3.8,1.56-5.35l-.93-.93c-.27-.27-.08-.72.3-.72h3.64c.23,0,.42.19.42.42v3.64c0,.38-.46.57-.72.3l-1.25-1.25c-.65,1.15-1.02,2.48-1.02,3.89,0,4.41,3.59,8,8,8,.62,0,1.21-.08,1.79-.21ZM20.03,17.94c1.23-1.66,1.97-3.71,1.97-5.94,0-5.52-4.48-10-10-10-1.19,0-2.33.22-3.4.6l1.61,1.61c.58-.13,1.17-.21,1.79-.21,4.41,0,8,3.59,8,8,0,1.67-.52,3.22-1.4,4.51l-.87-.87c-.27-.27-.72-.08-.72.3v3.64c0,.23.19.42.42.42h3.64c.38,0,.57-.46.3-.72l-1.34-1.34Z" />
        {auto ? <path fill="currentColor" d="M14.89,12.29l-3.99,3.05c-.33.26-.9.07-.9-.29v-6.09c0-.36.57-.54.9-.29l3.99,3.05c.15.14.15.44,0,.57Z" /> : <path fill="currentColor" d="M10 9h1.5v6H10zM12.5 9H14v6h-1.5z" />}
      </svg>
    </button>
  );
}
