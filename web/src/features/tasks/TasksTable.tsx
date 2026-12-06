import { useCallback, useEffect, useMemo, useRef, useState, type ReactNode } from 'react';
import { Link } from 'react-router-dom';
import { fetchParents, fetchProjectOptions, fetchTaskTags, fetchTaskTypes, fetchUsers } from './api';
import { ColumnFilter, Popover, type FilterOption } from './ColumnFilter';
import { customCellValue, fetchHyperParamValues } from './customCols';
import { Checkbox, TagList, StatusLabel, TypeLabel, cellText, formatRunTime, fullDate, timeAgo } from './TaskCells';
import { STATUS_FILTER_OPTIONS, STATUS_LABELS, TYPE_LABELS, isDevelopment, type FilterValue, type SortField, type TableFilters, type TaskCol, type TaskRow } from './model';
import { routes } from '../../lib/routes';

type Props = {
  rows: TaskRow[];
  cols: TaskCol[];
  loading: boolean;
  hasMore: boolean;
  projectId?: string;
  archived: boolean;
  sort: SortField[];
  filters: TableFilters;
  checked: string[];
  activeRowId?: string | null;
  onLoadMore: () => void;
  onColsChange: (cols: TaskCol[]) => void;
  onColsReordered?: (ids: string[]) => void;
  onSort: (field: string, shift: boolean) => void;
  onFilter: (colId: string, value: FilterValue, matchMode?: 'AND' | 'OR') => void;
  onChecked: (ids: string[]) => void;
  onSelectAllMatching: () => void;
  onRowClick: (task: TaskRow) => void;
  onRowContextMenu: (task: TaskRow, event: React.MouseEvent) => void;
  empty: ReactNode;
};

const ICON_SORT = { 1: 'al-ico-sort-on-up', '-1': 'al-ico-sort-on-down' } as const;

export function useFilterOptions(col: TaskCol | undefined, projectId: string | undefined, archived: boolean, search: string) {
  const [options, setOptions] = useState<FilterOption[] | null>(null);
  const [loading, setLoading] = useState(false);
  const [pageState, setPageState] = useState({ key: '', page: 0 });
  const [noMore, setNoMore] = useState(true);
  const key = `${col?.id}|${projectId}|${search}`;
  const page = pageState.key === key ? pageState.page : 0;
  useEffect(() => {
    if (!col) return undefined;
    let cancelled = false;
    setLoading(true);
    const set = (items: FilterOption[]) => { if (!cancelled) { setOptions(items); setLoading(false); } };
    const fail = () => set([]);
    if (col.custom === 'param') {
      void fetchHyperParamValues(col, projectId ?? '*', search, page).then((values) => {
        if (cancelled) return;
        setNoMore(values.length < 50);
        const items = values.map((value) => ({ value, label: value }));
        setOptions((current) => (page > 0 && current ? [...current, ...items] : [{ value: null, label: '(No Value)' }, ...items]));
        setLoading(false);
      }).catch(fail);
      return () => { cancelled = true; };
    }
    setNoMore(true);
    switch (col.id) {
      case 'type': void fetchTaskTypes(projectId).then((types) => set(types.map((type) => ({ value: type, label: TYPE_LABELS[type] ?? type })))).catch(fail); break;
      case 'status': set(STATUS_FILTER_OPTIONS.map((status) => ({ value: status, label: STATUS_LABELS[status] ?? status }))); break;
      case 'tags': void fetchTaskTags(projectId).then((tags) => set([{ value: null, label: 'No tags' }, ...tags.map((tag) => ({ value: tag, label: tag }))])).catch(fail); break;
      case 'users': void fetchUsers().then((users) => set(users.map((user) => ({ value: user.id, label: user.name })))).catch(fail); break;
      case 'project.name': void fetchProjectOptions(search).then((projects) => set(projects.map((project) => ({ value: project.id, label: project.name })))).catch(fail); break;
      case 'parent.name': void fetchParents(projectId, archived, search).then((parents) => set(parents.map((parent) => ({ value: parent.id, label: parent.project?.name ? `${parent.project.name} / ${parent.name}` : parent.name })))).catch(fail); break;
      default: set([]);
    }
    return () => { cancelled = true; };
  }, [col, projectId, archived, search, page]);
  return { options, loading, noMore, loadMore: () => setPageState({ key, page: page + 1 }) };
}

function HeaderCell({ col, index, sort, filters, projectId, archived, onSort, onFilter, onResize, dragProps }: {
  col: TaskCol; index: number; sort: SortField[]; filters: TableFilters; projectId?: string; archived: boolean;
  onSort: Props['onSort']; onFilter: Props['onFilter']; onResize: (id: string, width: number) => void;
  dragProps: React.HTMLAttributes<HTMLTableCellElement>;
}) {
  const [open, setOpen] = useState<DOMRect | null>(null);
  const [search, setSearch] = useState('');
  const debounced = useDebounce(search);
  const { options, loading, noMore, loadMore } = useFilterOptions(open ? col : undefined, projectId, archived, debounced);
  const sorted = sort.find((item) => item.field === col.id);
  const value = filters[col.id]?.value ?? [];
  const filtered = value.length > 0;
  const startResize = (event: React.MouseEvent) => {
    event.preventDefault();
    event.stopPropagation();
    const startX = event.clientX;
    const startWidth = col.width;
    const move = (e: MouseEvent) => onResize(col.id, Math.max(60, startWidth + e.clientX - startX));
    const up = () => { window.removeEventListener('mousemove', move); window.removeEventListener('mouseup', up); };
    window.addEventListener('mousemove', move);
    window.addEventListener('mouseup', up);
  };
  return (
    <th style={{ width: col.width, minWidth: col.width }} data-col={col.id} data-index={index} className={col.fixed ? 'disable-drag' : ''} {...dragProps}>
      <div className="tk-filter-sort">
        {col.sortable ? (
          <button type="button" className="tk-sort-button" data-id="sortTableColumn" onClick={(event) => onSort(col.id, event.shiftKey)}>
            <span className={`al-icon ${sorted ? ICON_SORT[String(sorted.order) as '1' | '-1'] : 'al-ico-sort-off'} sm`} />
          </button>
        ) : null}
        <div
          className={`tk-col-title${col.sortable ? ' pointer' : ''}${sorted || filtered ? ' active' : ''}`}
          title={col.header}
          onClick={(event) => col.sortable && onSort(col.id, event.shiftKey)}
        >{col.header}</div>
        {col.filterable ? (
          <button
            type="button"
            className="tk-filter-button"
            data-id="OpenMenu"
            onClick={(event) => setOpen(open ? null : (event.currentTarget as HTMLElement).getBoundingClientRect())}
          >
            <span className={`al-icon ${filtered ? 'al-ico-filter-on' : 'al-ico-filter-off'} sm`}><span className="path1" /><span className="path2" /></span>
          </button>
        ) : null}
      </div>
      {open ? (
        <Popover anchorRect={open} onClose={() => setOpen(null)} className="tk-filter-popover">
          <ColumnFilter
            col={col}
            value={value}
            options={options}
            loading={loading}
            search={search}
            onSearch={setSearch}
            matchMode={filters[col.id]?.matchMode}
            onMatchMode={(mode) => onFilter(col.id, value, mode)}
            onChange={(next) => onFilter(col.id, next, filters[col.id]?.matchMode)}
            noMore={noMore}
            onLoadMore={loadMore}
          />
        </Popover>
      ) : null}
      {!col.fixed ? <span className="tk-resizer" onMouseDown={startResize} onClick={(event) => event.stopPropagation()} /> : null}
    </th>
  );
}

export function useDebounce<T>(value: T, delay = 250) {
  const [debounced, setDebounced] = useState(value);
  useEffect(() => { const timer = window.setTimeout(() => setDebounced(value), delay); return () => window.clearTimeout(timer); }, [value, delay]);
  return debounced;
}

function SelectionHeader({ rows, checked, onChecked, onSelectAllMatching }: { rows: TaskRow[]; checked: string[]; onChecked: (ids: string[]) => void; onSelectAllMatching: () => void }) {
  const [anchor, setAnchor] = useState<DOMRect | null>(null);
  const loadedChecked = rows.filter((row) => checked.includes(row.id)).length;
  const all = rows.length > 0 && loadedChecked === rows.length;
  const some = loadedChecked > 0 && !all;
  const selectable = rows.filter((row) => row.company);
  return (
    <div className="tk-select-header">
      <Checkbox checked={all} indeterminate={some} testId="Select All Loaded Tasks" onChange={() => onChecked(all || some ? [] : selectable.map((row) => row.id))} />
      <button type="button" className="tk-dropdown-arrow al-icon al-ico-dropdown-arrow" data-id="Checkbox Dropdown" disabled={rows.length === 0} onClick={(event) => setAnchor(anchor ? null : (event.currentTarget as HTMLElement).getBoundingClientRect())} aria-label="Selection options" />
      {anchor ? (
        <Popover anchorRect={anchor} onClose={() => setAnchor(null)} className="tk-selection-menu">
          <div className="tk-menu__title">Select from project</div>
          <button type="button" className="tk-menu__item" data-id="All Option" onClick={() => { onChecked(selectable.map((row) => row.id)); setAnchor(null); }}><span className="tk-menu__text">All</span></button>
          <button type="button" className="tk-menu__item" data-id="None Option" onClick={() => { onChecked([]); setAnchor(null); }}><span className="tk-menu__text">None</span></button>
          <button type="button" className="tk-menu__item" data-id="All Matching Filter Option" onClick={() => { onSelectAllMatching(); setAnchor(null); }}><span className="tk-menu__text">All matching filter</span></button>
        </Popover>
      ) : null}
    </div>
  );
}

export function TasksTable(props: Props) {
  const { rows, cols, loading, hasMore, projectId, archived, sort, filters, checked, activeRowId, onLoadMore, onColsChange, onColsReordered, onSort, onFilter, onChecked, onSelectAllMatching, onRowClick, onRowContextMenu, empty } = props;
  const visible = useMemo(() => cols.filter((col) => !col.hidden), [cols]);
  const containerRef = useRef<HTMLDivElement>(null);
  const [dragId, setDragId] = useState<string | null>(null);
  const totalWidth = visible.reduce((sum, col) => sum + col.width, 0);

  const maybeLoadMore = useCallback(() => {
    const el = containerRef.current;
    if (!el || loading || !hasMore) return;
    if (el.scrollHeight - el.scrollTop - el.clientHeight < 200) onLoadMore();
  }, [hasMore, loading, onLoadMore]);
  useEffect(() => { maybeLoadMore(); }, [rows.length, maybeLoadMore]);

  const resize = (id: string, width: number) => onColsChange(cols.map((col) => (col.id === id ? { ...col, width } : col)));
  const move = (from: string, to: string) => {
    if (from === to) return;
    const next = [...cols];
    const fromIndex = next.findIndex((col) => col.id === from);
    const toIndex = next.findIndex((col) => col.id === to);
    if (fromIndex < 0 || toIndex < 0 || next[toIndex].fixed) return;
    const [item] = next.splice(fromIndex, 1);
    next.splice(toIndex, 0, item);
    onColsChange(next);
    onColsReordered?.(next.filter((col) => !col.hidden).map((col) => col.id));
  };

  const toggleRow = (task: TaskRow, value: boolean) => onChecked(value ? [...checked, task.id] : checked.filter((id) => id !== task.id));
  const renderCell = (task: TaskRow, col: TaskCol): ReactNode => {
    switch (col.id) {
      case 'selected': return <Checkbox checked={checked.includes(task.id)} disabled={!task.company} onChange={(value) => toggleRow(task, value)} testId="Select Task" />;
      case 'id': return <div className="tk-ellipsis" title={task.id}>{task.id}</div>;
      case 'type': return <TypeLabel type={task.type} />;
      case 'name': return (
        <div className="tk-name">
          <Link
            className={`tk-ellipsis experiment-name${isDevelopment(task) ? ' italic' : ''}`}
            title={task.name}
            to={routes.task(task.id, projectId ?? task.project?.id)}
            onClick={(event) => event.stopPropagation()}
          >{task.name}</Link>
          {task.system_tags?.includes('shared') ? <span className="al-icon al-ico-link sm ms-2" /> : null}
        </div>
      );
      case 'tags': return <TagList tags={task.tags} systemTags={task.system_tags} />;
      case 'status': return <StatusLabel status={task.status} progress={task.runtime?.progress} />;
      case 'project.name': return <span className="tk-ellipsis" title={task.project?.name}>{task.project?.name}</span>;
      case 'users': return <span className="tk-ellipsis" title={cellText(task, 'users')}>{cellText(task, 'users')}</span>;
      case 'started': return <span className="tk-ellipsis" title={fullDate(task.started)}>{timeAgo(task.started)}</span>;
      case 'last_update': return <span className="tk-ellipsis" title={fullDate(task.last_update)}>{timeAgo(task.last_update)}</span>;
      case 'last_iteration': return <span className="tk-ellipsis">{task.last_iteration ?? ''}</span>;
      case 'comment': return <span className="tk-ellipsis" title={task.comment}>{task.comment}</span>;
      case 'active_duration': return <span className="tk-ellipsis">{formatRunTime(task.active_duration)}</span>;
      case 'parent.name': return task.parent?.id ? <span className="tk-ellipsis" title={task.parent.project?.name ? `${task.parent.project.name} / ${task.parent.name}` : task.parent.name}>{task.parent.name}</span> : null;
      default: return col.custom ? <span className="tk-ellipsis" title={customCellValue(task, col)}>{customCellValue(task, col)}</span> : null;
    }
  };

  return (
    <div className="tk-table-container" ref={containerRef} onScroll={maybeLoadMore}>
      <table className="tk-table" style={{ width: totalWidth }}>
        <thead>
          <tr className="header">
            {visible.map((col, index) => col.id === 'selected' ? (
              <th key={col.id} style={{ width: col.width, minWidth: col.width }} className="disable-drag selected-col-header">
                <SelectionHeader rows={rows} checked={checked} onChecked={onChecked} onSelectAllMatching={onSelectAllMatching} />
              </th>
            ) : (
              <HeaderCell
                key={col.id}
                col={col}
                index={index}
                sort={sort}
                filters={filters}
                projectId={projectId}
                archived={archived}
                onSort={onSort}
                onFilter={onFilter}
                onResize={resize}
                dragProps={{
                  draggable: !col.fixed,
                  onDragStart: () => setDragId(col.id),
                  onDragOver: (event) => { if (dragId) event.preventDefault(); },
                  onDrop: () => { if (dragId) move(dragId, col.id); setDragId(null); },
                  onDragEnd: () => setDragId(null),
                }}
              />
            ))}
          </tr>
        </thead>
        <tbody>
          {rows.map((task) => (
            <tr
              key={task.id}
              data-id={task.id}
              data-row-link="true"
              className={`${checked.includes(task.id) ? 'checked ' : ''}${activeRowId === task.id ? 'context-active' : ''}`}
              onClick={() => onRowClick(task)}
              onContextMenu={(event) => { event.preventDefault(); onRowContextMenu(task, event); }}
            >
              {visible.map((col) => <td key={col.id} className={col.id === 'selected' ? 'selected-col-body type-col' : undefined}>{renderCell(task, col)}</td>)}
            </tr>
          ))}
        </tbody>
      </table>
      {loading ? <div className="tk-loading-more"><span className="spinner" /></div> : null}
      {!loading && rows.length === 0 ? <div className="tk-no-data">{empty}</div> : null}
    </div>
  );
}
