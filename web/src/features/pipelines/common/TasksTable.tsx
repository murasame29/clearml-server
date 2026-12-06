import { useRef, useState, type MouseEvent as ReactMouseEvent, type ReactNode } from 'react';
import { Checkbox, MenuButton, Tag, timeAgo, Duration, type MenuItem } from './ui';
import { DATASET_STATUS_LABELS, STATUS_LABELS, STATUS_OPTIONS, isReadOnly, type TaskFilters, type TaskRow } from './tasksApi';
import type { Kind } from './kinds';
import { TagFilterBody } from './CardsPage';
import { EXCLUDE } from './api';

export type ColumnId = 'selected' | 'id' | 'name' | 'version' | 'tags' | 'status' | 'project' | 'user' | 'started' | 'run_time' | 'updated' | 'description';

export type Column = {
  id: ColumnId;
  header: string;
  width: number;
  sortField?: string;
  filter?: 'status' | 'tags' | 'user' | 'version' | 'started' | 'run_time' | 'updated';
  hidden?: boolean;
};

/** Table columns for pipelines or datasets. */
export const columnsFor = (kind: Kind): Column[] => [
  { id: 'selected', header: '', width: 70 },
  { id: 'id', header: 'ID', width: 200, hidden: true },
  { id: 'name', header: kind === 'datasets' ? 'VERSION NAME' : 'RUN', width: 400 },
  { id: 'version', header: 'VERSION', width: 200, sortField: 'hyperparams.properties.version.value', filter: 'version' },
  { id: 'tags', header: 'TAGS', width: 300, filter: 'tags' },
  { id: 'status', header: 'STATUS', width: 130, filter: 'status' },
  { id: 'project', header: 'PROJECT', width: 150, hidden: true },
  { id: 'user', header: 'USER', width: 115, filter: 'user' },
  { id: 'started', header: 'STARTED', width: 150, sortField: 'started', filter: 'started' },
  { id: 'run_time', header: 'RUN TIME', width: 150, sortField: 'active_duration', filter: 'run_time', hidden: true },
  { id: 'updated', header: 'UPDATED', width: 150, sortField: 'last_update', filter: 'updated' },
  { id: 'description', header: 'DESCRIPTION', width: 300, sortField: 'comment', hidden: true },
];

export type ClientFilters = { version: string; started: number | null; updated: number | null; run_time: number | null };
export const EMPTY_CLIENT_FILTERS: ClientFilters = { version: '', started: null, updated: null, run_time: null };

/** Project path without the hidden .datasets or .pipelines folder. */
export const cleanPath = (name?: string) => (name ?? '').replace('.datasets/', '').replace('.pipelines/', '');

/** True when a task passes the filters applied in the browser. */
export function matchesClient(task: TaskRow, filters: ClientFilters): boolean {
  const version = task.hyperparams?.properties?.version?.value ?? '';
  if (filters.version && !version.toLowerCase().includes(filters.version.toLowerCase())) return false;
  const within = (value: string | undefined, hours: number | null) => hours == null || (value ? Date.now() - new Date(value).getTime() <= hours * 3600_000 : false);
  if (!within(task.started, filters.started)) return false;
  if (!within(task.last_update, filters.updated)) return false;
  if (filters.run_time != null && !((task.active_duration ?? 0) >= filters.run_time)) return false;
  return true;
}

/** True when any browser-side filter is set. */
export const hasClientFilters = (filters: ClientFilters) => Boolean(filters.version || filters.started != null || filters.updated != null || filters.run_time != null);

const STATUS_ICONS: Record<string, string> = {
  created: 'al-ico-status-draft', draft: 'al-ico-status-draft',
  completed: 'al-ico-completed', stopped: 'al-ico-completed', closed: 'al-ico-completed',
  in_progress: 'al-ico-running', failed: 'al-ico-dialog-x', queued: 'al-ico-pending', pending: 'al-ico-pending', published: 'al-ico-published',
};

/** Run status with its icon. */
export function StatusLabel({ status, kind, card, hideLabel }: { status?: string; kind: Kind; card?: boolean; hideLabel?: boolean }) {
  const label = (kind === 'datasets' && DATASET_STATUS_LABELS[status ?? '']) || STATUS_LABELS[status ?? ''] || status || '';
  return (
    <div className={`dp-status ${status ?? ''}${hideLabel ? ' hide-label' : ''}`} data-id="taskStatus">
      <span className={`al-icon ${STATUS_ICONS[status ?? ''] ?? ''}`} />
      {hideLabel ? null : <div className="ellipsis label">{label}</div>}
      {card ? <div /> : null}
    </div>
  );
}

/** "example" tag of read-only entities. */
export function SysExampleTag() {
  return (
    <span className="dp-sys-tag" title="Example">
      <svg className="cog" xmlns="http://www.w3.org/2000/svg" width="8" height="16" viewBox="0 0 8 16" aria-hidden="true">
        <path d="M0,5v6A3,3,0,0,0,0,5Z" />
        <path d="M8,6.91a.32.32,0,0,0,0-.14.4.4,0,0,0-.33-.23H5.78A5.82,5.82,0,0,0,5.12,5L6.43,3.63a.24.24,0,0,0,.07-.12.32.32,0,0,0,0-.14.33.33,0,0,0,0-.14.83.83,0,0,0-.08-.12L4.89,1.57l-.11-.08-.14,0a.8.8,0,0,0-.15,0l-.11.08L3.06,2.88a5.63,5.63,0,0,0-1.6-.66V.36a.59.59,0,0,0,0-.13A.36.36,0,0,0,1.1,0H0V4a4,4,0,0,1,0,8v4H1.09a.35.35,0,0,0,.26-.11.25.25,0,0,0,.08-.12.32.32,0,0,0,0-.14V13.78a5.88,5.88,0,0,0,1.6-.66l1.31,1.31.12.08.14,0a.36.36,0,0,0,.26-.11l1.54-1.55a.28.28,0,0,0,.08-.11.34.34,0,0,0,0-.14.68.68,0,0,0,0-.14.83.83,0,0,0-.08-.12L5.12,11.06a5.88,5.88,0,0,0,.66-1.6H7.64l.14,0,.11-.08A.42.42,0,0,0,8,9.23a.32.32,0,0,0,0-.14Z" />
      </svg>
      EXAMPLE
    </span>
  );
}

/** Tags of a run or version. */
export function TaskTags({ task }: { task: TaskRow }) {
  return (
    <div className="dp-taglist dp-taglist--row">
      {isReadOnly(task) ? <SysExampleTag /> : null}
      {(task.tags ?? []).map((tag) => <Tag key={tag} caption={tag} />)}
    </div>
  );
}

function SortIcon({ active, desc }: { active: boolean; desc: boolean }) {
  return (
    <span className={`dp-sort${active ? ' active' : ''}`} aria-hidden="true">
      <svg width="10" height="16" viewBox="0 0 10 16">
        <path d="M5 1 9 6H1z" className={active && !desc ? 'on' : ''} />
        <path d="M5 15 1 10h8z" className={active && desc ? 'on' : ''} />
      </svg>
    </span>
  );
}

function ClientFilterMenu({ kind, filters, set }: { kind: 'version' | 'started' | 'updated' | 'run_time'; filters: ClientFilters; set: (filters: ClientFilters) => void }): MenuItem[] {
  if (kind === 'version') {
    return [{
      render: () => (
        <div className="dp-filter" onMouseDown={(event) => event.stopPropagation()}>
          <input autoFocus className="input dp-filter__search" placeholder="Search version" value={filters.version} onChange={(event) => set({ ...filters, version: event.target.value })} data-id="versionFilter" />
        </div>
      ),
    }];
  }
  const options = kind === 'run_time'
    ? [{ label: 'Any', value: null }, { label: 'At least 1 minute', value: 60 }, { label: 'At least 10 minutes', value: 600 }, { label: 'At least 1 hour', value: 3600 }]
    : [{ label: 'Any time', value: null }, { label: 'Last hour', value: 1 }, { label: 'Last 24 hours', value: 24 }, { label: 'Last 7 days', value: 168 }, { label: 'Last 30 days', value: 720 }];
  return options.map((option) => ({
    label: option.label,
    selectable: true,
    checked: filters[kind] === option.value,
    onClick: () => set({ ...filters, [kind]: option.value }),
  }));
}

/** Filter menu of a table column. */
export function HeaderFilter({
  column, filters, setFilters, clientFilters, setClientFilters, allTags, users,
}: {
  column: Column;
  filters: TaskFilters;
  setFilters: (filters: TaskFilters) => void;
  clientFilters: ClientFilters;
  setClientFilters: (filters: ClientFilters) => void;
  allTags: string[];
  users: { id: string; name: string }[];
}) {
  const menu = ((): { active: boolean; items: MenuItem[] } => {
  if (column.filter === 'status') {
    return { active: filters.status.length > 0, items: STATUS_OPTIONS.map((option) => ({
      label: option.label,
      selectable: true,
      checked: filters.status.includes(option.value),
      keepOpen: true,
      onClick: () => setFilters({ ...filters, status: filters.status.includes(option.value) ? filters.status.filter((item) => item !== option.value) : [...filters.status, option.value] }),
    })) };
  } else if (column.filter === 'user') {
    return { active: filters.users.length > 0, items: users.map((user) => ({
      label: user.name,
      selectable: true,
      checked: filters.users.includes(user.id),
      keepOpen: true,
      onClick: () => setFilters({ ...filters, users: filters.users.includes(user.id) ? filters.users.filter((item) => item !== user.id) : [...filters.users, user.id] }),
    })) };
  } else if (column.filter === 'tags') {
    const state = (tag: string) => (filters.tags.includes(tag) ? 'include' : filters.tags.includes(EXCLUDE + tag) ? 'exclude' : 'none');
    return { active: filters.tags.length > 0, items: [{
      render: () => (
        <TagFilterBody
          allTags={allTags}
          state={state}
          cycle={(tag) => {
            const current = state(tag);
            const rest = filters.tags.filter((item) => item !== tag && item !== EXCLUDE + tag);
            setFilters({ ...filters, tags: current === 'none' ? [...rest, tag] : current === 'include' ? [...rest, EXCLUDE + tag] : rest });
          }}
          and={filters.tagsAnd}
          setAnd={(value) => setFilters({ ...filters, tagsAnd: value })}
        />
      ),
    }] };
  } else if (column.filter) {
    const key = column.filter;
    return {
      active: key === 'version' ? Boolean(clientFilters.version) : clientFilters[key] != null,
      items: ClientFilterMenu({ kind: key, filters: clientFilters, set: setClientFilters }),
    };
  }
  return { active: false, items: [] };
  })();
  const { active, items } = menu;
  return (
    <MenuButton className="dp-th-filter" items={items} title={`Filter ${column.header}`} testId={`filter-${column.id}`}>
      <span className={`al-icon ${active ? 'al-ico-filter-on' : 'al-ico-filter-off'}`} />
    </MenuButton>
  );
}

/** Runs or versions table with sorting, filtering and resizing. */
export function TasksTable({
  kind, tasks, columns, widths, setWidth, sort, onSort, filters, setFilters, clientFilters, setClientFilters, allTags, users,
  checked, setChecked, selectedId, onRowClick, onContext, rowMenu, hasMore, onLoadMore, loading, empty, selectAllMenu, contextRowId,
}: {
  kind: Kind;
  tasks: TaskRow[];
  columns: Column[];
  widths: Record<string, number>;
  setWidth: (id: string, width: number) => void;
  sort: { field: string; desc: boolean };
  onSort: (field: string) => void;
  filters: TaskFilters;
  setFilters: (filters: TaskFilters) => void;
  clientFilters: ClientFilters;
  setClientFilters: (filters: ClientFilters) => void;
  allTags: string[];
  users: { id: string; name: string }[];
  checked: Set<string>;
  setChecked: (ids: Set<string>) => void;
  selectedId?: string;
  onRowClick: (task: TaskRow) => void;
  onContext: (task: TaskRow, x: number, y: number) => void;
  rowMenu: (task: TaskRow) => MenuItem[];
  hasMore: boolean;
  onLoadMore: () => void;
  loading: boolean;
  empty: ReactNode;
  selectAllMenu: MenuItem[];
  contextRowId?: string;
}) {
  const [hovered, setHovered] = useState<string | null>(null);
  const [picked, setPicked] = useState<string | null>(null);
  const resizing = useRef(false);
  const allChecked = tasks.length > 0 && tasks.every((task) => checked.has(task.id));
  const someChecked = tasks.some((task) => checked.has(task.id));
  const total = columns.reduce((sum, col) => sum + (widths[col.id] ?? col.width), 0);

  const startResize = (event: ReactMouseEvent, col: Column) => {
    event.preventDefault();
    event.stopPropagation();
    resizing.current = true;
    const startX = event.clientX;
    const startWidth = widths[col.id] ?? col.width;
    const move = (e: MouseEvent) => setWidth(col.id, Math.max(60, startWidth + e.clientX - startX));
    const up = () => {
      document.removeEventListener('mousemove', move);
      document.removeEventListener('mouseup', up);
      window.setTimeout(() => { resizing.current = false; }, 0);
    };
    document.addEventListener('mousemove', move);
    document.addEventListener('mouseup', up);
  };

  const cell = (task: TaskRow, col: Column): ReactNode => {
    switch (col.id) {
      case 'selected':
        return <Checkbox checked={checked.has(task.id)} onChange={(value) => {
          const next = new Set(checked);
          if (value) next.add(task.id); else next.delete(task.id);
          setChecked(next);
        }} testId="rowCheckbox" />;
      case 'id': return <code title={task.id}>{task.id}</code>;
      case 'name': return <div className="d-flex ellipsis"><div className="experiment-name" title={task.name}>{task.name}</div></div>;
      case 'version': return <span className="ellipsis">{task.hyperparams?.properties?.version?.value ?? ''}</span>;
      case 'tags': return <TaskTags task={task} />;
      case 'status': return <StatusLabel status={task.status} kind={kind} />;
      case 'project': return <span className="ellipsis" title={cleanPath(task.project?.name)}>{cleanPath(task.project?.name)}</span>;
      case 'user': return <span className="ellipsis">{task.user?.name}</span>;
      case 'started': return <span className="ellipsis" title={task.started ? new Date(task.started).toLocaleString() : ''}>{timeAgo(task.started)}</span>;
      case 'run_time': return <span className="ellipsis"><Duration seconds={task.active_duration} /></span>;
      case 'updated': return <span className="ellipsis" title={task.last_update ? new Date(task.last_update).toLocaleString() : ''}>{timeAgo(task.last_update)}</span>;
      case 'description': return <span className="ellipsis" title={task.comment}>{task.comment}</span>;
      default: return null;
    }
  };

  return (
    <div className="dp-table-wrap" data-id="tasksTable">
      <table className="dp-table" style={{ width: total, minWidth: '100%' }}>
        <colgroup>{columns.map((col) => <col key={col.id} style={{ width: widths[col.id] ?? col.width }} />)}<col style={{ width: 0 }} /></colgroup>
        <thead>
          <tr className="header">
            {columns.map((col) => (
              <th key={col.id} className={col.id === 'selected' ? 'selected-col-header' : ''}>
                {col.id === 'selected' ? (
                  <div className="d-flex ai-center">
                    <Checkbox checked={allChecked} indeterminate={!allChecked && someChecked} onChange={(value) => setChecked(value ? new Set(tasks.map((task) => task.id)) : new Set())} testId="selectAll" />
                    <MenuButton className="dp-th-arrow al-icon al-ico-dropdown-arrow" items={selectAllMenu} title="Selection options" />
                  </div>
                ) : (
                  <div className="dp-th">
                    {col.sortField ? (
                      <button type="button" className="dp-th-sort" aria-label={`Sort by ${col.header}`} onClick={() => { if (!resizing.current && col.sortField) onSort(col.sortField); }}>
                        <SortIcon active={sort.field === col.sortField} desc={sort.desc} />
                      </button>
                    ) : null}
                    <div className="dp-th-title" data-id={`header-${col.id}`}>{col.header}</div>
                    {col.filter ? (
                      <HeaderFilter column={col} filters={filters} setFilters={setFilters} clientFilters={clientFilters} setClientFilters={setClientFilters} allTags={allTags} users={users} />
                    ) : null}
                  </div>
                )}
                {col.id !== 'selected' ? <span className="dp-th-resizer" onMouseDown={(event) => startResize(event, col)} /> : null}
              </th>
            ))}
            <th className="dp-row-menu-cell" />
          </tr>
        </thead>
        <tbody>
          {tasks.map((task) => (
            <tr
              key={task.id}
              className={`${selectedId === task.id || picked === task.id ? 'selected' : ''}${contextRowId === task.id ? ' context-menu-opened' : ''}`}
              data-id="taskRow"
              onMouseEnter={() => setHovered(task.id)}
              onMouseLeave={() => setHovered(null)}
              onClick={() => setPicked(task.id)}
              onDoubleClick={() => onRowClick(task)}
              onContextMenu={(event) => {
                event.preventDefault();
                onContext(task, event.clientX, event.clientY);
              }}
            >
              {columns.map((col) => <td key={col.id}>{cell(task, col)}</td>)}
              <td className="dp-row-menu-cell">
                <div className={`dp-row-menu${hovered === task.id || selectedId === task.id || picked === task.id || contextRowId === task.id ? ' visible' : ''}`}>
                  <MenuButton className="dp-row-menu__button al-icon al-ico-dots-v-menu" items={rowMenu(task)} title="Row menu" align="end" testId="rowMenuButton">{null}</MenuButton>
                </div>
              </td>
            </tr>
          ))}
          {tasks.length === 0 && !loading ? (
            <tr className="no-data-row"><td colSpan={columns.length + 1}><div className="dp-table-empty">{empty}</div></td></tr>
          ) : null}
        </tbody>
      </table>
      {hasMore ? <div className="dp-table-more"><button type="button" className="btn btn--outlined" onClick={onLoadMore}>LOAD MORE</button></div> : null}
      {loading && tasks.length === 0 ? <div className="dp-table-loading"><span className="spinner" /></div> : null}
    </div>
  );
}
