import { useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState } from 'react';
import { useLocation, useNavigate, useParams, useSearchParams } from 'react-router-dom';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { api } from '../lib/api';
import { routes } from '../lib/routes';
import { fetchTasks } from '../features/tasks/api';
import { Popover } from '../features/tasks/ColumnFilter';
import { CustomColsMenu } from '../features/tasks/CustomColsMenu';
import { applyColsOrder, customCellValue, loadColsOrder, loadCustomCols, saveColsOrder, saveCustomCols } from '../features/tasks/customCols';
import { TaskCardFilter } from '../features/tasks/TaskCardFilter';
import { TaskCards } from '../features/tasks/TaskCards';
import { TaskDetailPanel } from '../features/task-detail/TaskDetailPanel';
import { DEFAULT_COLS, PAGE_SIZE, type FilterValue, type SortField, type TableFilters, type TaskCol, type TaskRow } from '../features/tasks/model';
import { NewTaskDialog } from '../features/tasks/NewTaskDialog';
import { cellText } from '../features/tasks/TaskCells';
import { TaskMenu } from '../features/tasks/TaskMenu';
import { TasksFooter } from '../features/tasks/TasksFooter';
import { TasksTable } from '../features/tasks/TasksTable';
import { createTask, type CreateTaskData } from '../features/tasks/api';
import { notify } from '../features/tasks/toast';
import type { TaskDoneInfo } from '../features/tasks/useTaskActions';
import '../features/tasks/tasks.css';

const COLS_KEY = 'clearml-react-tasks-cols';
const VIEW_KEY = 'clearml-react-tasks-view';
const SPLIT_KEY = 'clearml-react-tasks-split';
const COLLAPSED_KEY = 'clearml-react-tasks-cards-collapsed';
// Official default: the details panel takes 70% of the width.
const DEFAULT_SPLIT = 70;
const DEFAULT_SORT: SortField[] = [{ field: 'last_update', order: -1 }];
const MAX_DOWNLOAD = 1000;

// Official keeps the list in the store, so returning from the full-screen details does not reload it.
type ListSnapshot = { sig: string; rows: TaskRow[]; scrollId: string | null; hasMore: boolean; checked: string[]; scrollTop: number };
const listSnapshots = new Map<string, ListSnapshot>();
const SCROLLERS = '.tk-table-container, .tk-cards__list';

function loadCols(): TaskCol[] {
  try {
    const saved = JSON.parse(localStorage.getItem(COLS_KEY) ?? 'null') as Array<{ id: string; width: number; hidden?: boolean }> | null;
    if (!saved) return DEFAULT_COLS;
    const byId = new Map(DEFAULT_COLS.map((col) => [col.id, col]));
    const ordered = saved.filter((item) => byId.has(item.id)).map((item) => ({ ...byId.get(item.id)!, width: item.width, hidden: item.hidden ?? false }));
    const missing = DEFAULT_COLS.filter((col) => !saved.some((item) => item.id === col.id));
    return [...ordered, ...missing];
  } catch {
    return DEFAULT_COLS;
  }
}

function loadSplit(): number {
  const value = Number(localStorage.getItem(SPLIT_KEY));
  return value >= 1 && value <= 99 ? value : DEFAULT_SPLIT;
}

function loadView(projectId: string): { sort: SortField[]; filters: TableFilters } {
  try {
    const all = JSON.parse(localStorage.getItem(VIEW_KEY) ?? '{}') as Record<string, { sort?: SortField[]; filters?: TableFilters }>;
    return { sort: all[projectId]?.sort ?? DEFAULT_SORT, filters: all[projectId]?.filters ?? {} };
  } catch {
    return { sort: DEFAULT_SORT, filters: {} };
  }
}

function saveView(projectId: string, sort: SortField[], filters: TableFilters) {
  try {
    const all = JSON.parse(localStorage.getItem(VIEW_KEY) ?? '{}') as Record<string, unknown>;
    all[projectId] = { sort, filters };
    localStorage.setItem(VIEW_KEY, JSON.stringify(all));
  } catch {
    // Persisting the view is best effort.
  }
}

function IconButton({ icon, title, onClick, disabled, active, testId }: { icon: string; title: string; onClick?: (event: React.MouseEvent<HTMLButtonElement>) => void; disabled?: boolean; active?: boolean; testId?: string }) {
  return (
    <button type="button" className={`tk-header-icon${active ? ' menu-opened' : ''}`} title={title} aria-label={title} disabled={disabled} data-id={testId} onClick={onClick}>
      <span className={`al-icon ${icon}`} />
    </button>
  );
}

function csvEscape(value: string) {
  return /[",\n]/.test(value) ? `"${value.replace(/"/g, '""')}"` : value;
}

function downloadCsv(rows: TaskRow[], cols: TaskCol[], fileName: string) {
  const used = cols.filter((col) => !col.hidden && col.id !== 'selected');
  const text = (row: TaskRow, col: TaskCol) => (col.custom ? customCellValue(row, col) : col.id === 'tags' ? (row.tags ?? []).join(' ') : cellText(row, col.id));
  const lines = [used.map((col) => csvEscape(col.header)).join(','), ...rows.map((row) => used.map((col) => csvEscape(text(row, col))).join(','))];
  const url = URL.createObjectURL(new Blob([lines.join('\n')], { type: 'text/csv' }));
  const link = document.createElement('a');
  link.href = url;
  link.download = `${fileName}.csv`;
  link.click();
  URL.revokeObjectURL(url);
}

export function ExperimentsPage() {
  const { projectId = '*' } = useParams<{ projectId: string }>();
  return <ExperimentsView key={projectId} projectId={projectId} />;
}

function ExperimentsView({ projectId }: { projectId: string }) {
  const { '*': splat = '' } = useParams<{ '*': string }>();
  const [searchParams, setSearchParams] = useSearchParams();
  const navigate = useNavigate();
  const location = useLocation();
  const [selectedId = '', ...tabSegments] = splat.split('/').filter(Boolean);
  const minimized = Boolean(selectedId);
  const queryClient = useQueryClient();
  const archived = searchParams.get('archive') === 'true';

  const [cols, setCols] = useState<TaskCol[]>(() => applyColsOrder([...loadCols(), ...loadCustomCols(projectId)], loadColsOrder(projectId)));
  const [splitSize, setSplitSize] = useState(loadSplit);
  const [dragging, setDragging] = useState(false);
  const [cardsCollapsed, setCardsCollapsed] = useState(() => localStorage.getItem(COLLAPSED_KEY) === 'true');
  const bodyRef = useRef<HTMLDivElement>(null);
  const [{ sort, filters }, setView] = useState(() => loadView(projectId));
  const [search, setSearch] = useState(searchParams.get('search') ?? '');
  const [searchOpen, setSearchOpen] = useState(Boolean(searchParams.get('search')));
  const restored = useRef(listSnapshots.get(projectId));
  const [rows, setRows] = useState<TaskRow[]>(() => restored.current?.rows ?? []);
  const [scrollId, setScrollId] = useState<string | null>(() => restored.current?.scrollId ?? null);
  const [hasMore, setHasMore] = useState(() => restored.current?.hasMore ?? true);
  const [loading, setLoading] = useState(() => !restored.current);
  const [error, setError] = useState<string | null>(null);
  const [checked, setChecked] = useState<string[]>(() => restored.current?.checked ?? []);
  const [showAllSelected, setShowAllSelected] = useState(false);
  const [menu, setMenu] = useState<{ task: TaskRow; x: number; y: number } | null>(null);
  const [creating, setCreating] = useState(false);
  const [colsMenu, setColsMenu] = useState<DOMRect | null>(null);
  const [csvMenu, setCsvMenu] = useState<DOMRect | null>(null);
  const [refreshMenu, setRefreshMenu] = useState<DOMRect | null>(null);
  const [autoRefresh, setAutoRefresh] = useState(true);
  const cache = useRef(new Map<string, TaskRow>(restored.current?.rows.map((row) => [row.id, row]) ?? []));
  const scrollTop = useRef(restored.current?.scrollTop ?? 0);
  const generation = useRef(0);
  const debouncedSearch = useDebounced(search);
  const selectedIds = showAllSelected ? checked : undefined;

  const viewProject = useRef(projectId);
  useEffect(() => {
    if (viewProject.current === projectId) return;
    viewProject.current = projectId;
    setView(loadView(projectId)); setChecked([]); setShowAllSelected(false);
  }, [projectId]);
  useEffect(() => { localStorage.setItem(COLLAPSED_KEY, String(cardsCollapsed)); }, [cardsCollapsed]);
  useEffect(() => { saveView(projectId, sort, filters); }, [projectId, sort, filters]);
  useEffect(() => {
    localStorage.setItem(COLS_KEY, JSON.stringify(cols.filter((col) => !col.custom).map((col) => ({ id: col.id, width: col.width, hidden: col.hidden ?? false }))));
    saveCustomCols(projectId, cols);
  }, [cols, projectId]);

  const params = useMemo(() => ({ projectId, archived, search: debouncedSearch, order: sort, filters, cols, ids: selectedIds }), [projectId, archived, debouncedSearch, sort, filters, cols, selectedIds]);
  const paramsRef = useRef(params);
  paramsRef.current = params;

  const remember = (tasks: TaskRow[]) => tasks.forEach((task) => cache.current.set(task.id, task));

  const loadFirst = useCallback(async (quiet = false) => {
    const current = ++generation.current;
    if (!quiet) setLoading(true);
    try {
      const result = await fetchTasks({ ...paramsRef.current, scrollId: null });
      if (current !== generation.current) return;
      remember(result.tasks);
      setRows(result.tasks);
      setScrollId(result.scrollId);
      setHasMore(result.tasks.length >= PAGE_SIZE);
      setError(null);
    } catch (err) {
      if (current === generation.current) setError(err instanceof Error ? err.message : String(err));
    } finally {
      if (current === generation.current) setLoading(false);
    }
  }, []);

  const loadMore = useCallback(async () => {
    if (loading || !hasMore) return;
    const current = generation.current;
    setLoading(true);
    try {
      const result = await fetchTasks({ ...paramsRef.current, scrollId });
      if (current !== generation.current) return;
      remember(result.tasks);
      setRows((existing) => {
        const known = new Set(existing.map((row) => row.id));
        return [...existing, ...result.tasks.filter((task) => !known.has(task.id))];
      });
      setScrollId(result.scrollId ?? scrollId);
      setHasMore(result.tasks.length >= PAGE_SIZE);
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
      setHasMore(false);
    } finally {
      if (current === generation.current) setLoading(false);
    }
  }, [hasMore, loading, scrollId]);

  const sig = JSON.stringify({ ...params, cols: params.cols.map((col) => [col.id, Boolean(col.hidden)]) });
  const loadedSig = useRef(restored.current?.sig ?? null);
  useEffect(() => {
    if (loadedSig.current === sig) return;
    loadedSig.current = sig;
    void loadFirst();
  }, [sig, loadFirst]);

  const snapshot = useRef<ListSnapshot | null>(null);
  snapshot.current = { sig, rows, scrollId, hasMore, checked, scrollTop: scrollTop.current };
  useEffect(() => () => {
    if (snapshot.current && snapshot.current.rows.length > 0) listSnapshots.set(projectId, { ...snapshot.current, scrollTop: scrollTop.current });
    else listSnapshots.delete(projectId);
  }, [projectId]);
  useLayoutEffect(() => {
    if (!restored.current) return;
    const el = bodyRef.current?.querySelector<HTMLElement>(SCROLLERS);
    if (el) el.scrollTop = restored.current.scrollTop;
    restored.current = undefined;
  }, []);

  useEffect(() => {
    if (!autoRefresh) return undefined;
    const timer = window.setInterval(() => {
      if (document.visibilityState === 'visible' && !menu) void refreshLoaded();
    }, 30_000);
    return () => window.clearInterval(timer);
  // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [autoRefresh, menu, rows.length]);

  const refreshLoaded = useCallback(async () => {
    const loaded = rows.length;
    if (loaded === 0) { await loadFirst(true); return; }
    const current = generation.current;
    try {
      const result = await fetchTasks({ ...paramsRef.current, scrollId: null, pageSize: Math.max(PAGE_SIZE, loaded) });
      if (current !== generation.current) return;
      remember(result.tasks);
      setRows(result.tasks);
      setScrollId(result.scrollId);
      setHasMore(result.tasks.length >= loaded);
    } catch {
      // Silent: the next refresh will retry.
    }
  }, [loadFirst, rows.length]);

  const onDone = useCallback((info: TaskDoneInfo) => {
    if (info.reload) {
      setChecked((current) => current.filter((id) => !info.ids.includes(id) || info.type === 'reset'));
      void refreshLoaded();
      return;
    }
    if (info.changes?.length) {
      void (async () => {
        const ids = info.changes!.map((change) => change.id);
        const direct = new Map(info.changes!.filter((change) => change.fields && info.type === 'tag').map((change) => [change.id, change.fields!]));
        if (direct.size > 0) {
          setRows((existing) => existing.map((row) => (direct.has(row.id) ? { ...row, ...direct.get(row.id) } : row)));
          return;
        }
        try {
          const fresh = await fetchTasks({ ...paramsRef.current, ids, scrollId: null, pageSize: ids.length });
          remember(fresh.tasks);
          const map = new Map(fresh.tasks.map((task) => [task.id, task]));
          setRows((existing) => existing.map((row) => map.get(row.id) ?? row));
        } catch {
          void refreshLoaded();
        }
      })();
    }
  }, [refreshLoaded]);

  const updateView = (patch: Partial<{ sort: SortField[]; filters: TableFilters }>) => setView((current) => ({ ...current, ...patch }));
  const onSort = (field: string, shift: boolean) => {
    const existing = sort.find((item) => item.field === field);
    const nextOrder: 1 | -1 | null = !existing ? 1 : existing.order === 1 ? -1 : null;
    if (shift) {
      const others = sort.filter((item) => item.field !== field);
      updateView({ sort: nextOrder ? [...others, { field, order: nextOrder }] : others });
    } else {
      updateView({ sort: nextOrder ? [{ field, order: nextOrder }] : DEFAULT_SORT });
    }
  };
  const onFilter = (colId: string, value: FilterValue, matchMode?: 'AND' | 'OR') => {
    const next = { ...filters };
    if (value.length === 0) delete next[colId];
    else next[colId] = { value, ...(matchMode && { matchMode }) };
    updateView({ filters: next });
  };
  const hasFilters = Object.keys(filters).length > 0;
  const clearFilters = () => updateView({ filters: {} });

  const setArchived = (value: boolean) => {
    const next = new URLSearchParams(searchParams);
    if (value) next.set('archive', 'true'); else next.delete('archive');
    setSearchParams(next, { replace: true });
    setChecked([]);
  };
  const onSearch = (value: string) => {
    setSearch(value);
    const next = new URLSearchParams(searchParams);
    if (value) next.set('search', value); else next.delete('search');
    setSearchParams(next, { replace: true });
  };

  // eslint-disable-next-line react-hooks/exhaustive-deps
  const checkedTasks = useMemo(() => checked.map((id) => cache.current.get(id)).filter(Boolean) as TaskRow[], [checked, rows]);

  const selectAllMatching = async () => {
    const ids: string[] = [];
    let scroll: string | null = null;
    for (let page = 0; page < 20; page += 1) {
      const result = await fetchTasks({ ...paramsRef.current, ids: undefined, scrollId: scroll, pageSize: 500 });
      remember(result.tasks);
      ids.push(...result.tasks.filter((task) => task.company).map((task) => task.id));
      scroll = result.scrollId;
      if (result.tasks.length < 500) break;
    }
    setChecked(ids);
  };

  const downloadFull = async () => {
    const collected: TaskRow[] = [];
    let scroll: string | null = null;
    while (collected.length < MAX_DOWNLOAD) {
      const result = await fetchTasks({ ...paramsRef.current, ids: undefined, scrollId: scroll, pageSize: 500 });
      collected.push(...result.tasks);
      scroll = result.scrollId;
      if (result.tasks.length < 500) break;
    }
    downloadCsv(collected.slice(0, MAX_DOWNLOAD), cols, `ClearML ${projectId === '*' ? 'All' : 'Project'} Experiments`);
  };

  const create = async (result: { action: 'save' | 'run'; data: CreateTaskData } | null) => {
    setCreating(false);
    if (!result) return;
    try {
      const created = await createTask(projectId, result.data);
      void queryClient.invalidateQueries({ queryKey: ['tasks'] });
      notify('success', `Successfully created task ${result.data.name}`, [{ name: 'open task', run: () => navigate(routes.task(created.id, projectId)) }]);
      if (created.queueWatched === false) notify('warn', `There are no workers listening to the queue ${result.data.queue?.name ?? ''}`);
      void refreshLoaded();
    } catch (err) {
      notify('error', `Failed to create tasks.\n${err instanceof Error ? err.message : String(err)}`);
    }
  };

  const toggleHidden = (id: string) => setCols((current) => current.map((col) => (col.id === id ? { ...col, hidden: !col.hidden } : col)));
  const addCol = (col: TaskCol) => setCols((current) => (current.some((item) => item.id === col.id) ? current : [...current, col]));
  const removeCol = (id: string) => {
    saveColsOrder(projectId, loadColsOrder(projectId)?.filter((colId) => colId !== id));
    setCols((current) => current.filter((col) => col.id !== id));
    if (sort.some((item) => item.field === id)) {
      const rest = sort.filter((item) => item.field !== id);
      updateView({ sort: rest.length ? rest : DEFAULT_SORT });
    }
  };
  const clearParams = () => {
    const ids = cols.filter((col) => col.custom === 'param').map((col) => col.id);
    setCols((current) => current.filter((col) => col.custom !== 'param'));
    if (sort.some((item) => ids.includes(item.field))) updateView({ sort: DEFAULT_SORT });
  };

  const withSearch = (pathname: string) => ({ pathname, search: location.search });
  const openTask = (task: TaskRow) => {
    const tab = tabSegments.length > 0 ? `/${tabSegments.join('/')}` : '';
    navigate(withSearch(`${routes.tasks(projectId)}/${task.id}${tab}`));
  };
  const closePanel = () => navigate(withSearch(routes.tasks(projectId)));
  const showDetails = () => {
    const id = checked[0] ?? first?.id;
    if (id) navigate(withSearch(`${routes.tasks(projectId)}/${id}`));
  };
  const onGutterDown = (event: React.MouseEvent) => {
    event.preventDefault();
    const body = bodyRef.current;
    if (!body) return;
    const rect = body.getBoundingClientRect();
    let latest = splitSize;
    setDragging(true);
    const move = (e: MouseEvent) => {
      latest = Math.min(99, Math.max(1, 100 - ((e.clientX - rect.left) / rect.width) * 100));
      setSplitSize(latest);
    };
    const up = () => {
      window.removeEventListener('mousemove', move);
      window.removeEventListener('mouseup', up);
      localStorage.setItem(SPLIT_KEY, String(latest));
      setDragging(false);
    };
    window.addEventListener('mousemove', move);
    window.addEventListener('mouseup', up);
  };
  const first = rows[0];
  const compareIds = checked.length > 0 ? checked : first ? [first.id] : [];
  // Official isExample(): projects without a company are read-only examples.
  const projectInfo = useQuery({
    queryKey: ['project-company', projectId],
    enabled: Boolean(projectId) && projectId !== '*',
    queryFn: async () => (await api<{ project: { company?: { id?: string } | string } }>('projects.get_by_id', { project: projectId })).project,
  });
  const company = projectInfo.data?.company;
  const exampleProject = Boolean(projectInfo.data) && (typeof company === 'object' ? !company?.id : !company);
  const footerVisible = (checked.length > 1 || showAllSelected) && rows.length >= 0;
  const menuTasks = menu ? (checked.length > 1 && checked.includes(menu.task.id) ? checkedTasks : [menu.task]) : undefined;

  return (
    <div className="tk-page">
      <div className={`tk-header${archived ? ' archive-mode' : ''}`}>
        <div className="tk-header__left">
          {projectId !== '*' ? (
            <button type="button" className="tk-new-button" data-id="New Experiment" disabled={archived || exampleProject} onClick={() => setCreating(true)}>
              <span className="al-icon al-ico-add" /><span>NEW TASK</span>
            </button>
          ) : null}
          <button type="button" className="tk-archive-button" data-id="Open Archive" onClick={() => setArchived(!archived)}>
            <span className={`al-icon ${archived ? 'al-ico-exit-archive' : 'al-ico-archive'}`} />
            <span>{archived ? 'EXIT' : 'OPEN'} ARCHIVE</span>
          </button>
          <div className="tk-button-toggle tk-view-toggle" role="group">
            <button type="button" className={minimized ? undefined : 'checked'} title="Table view" aria-label="Table view" disabled={rows.length === 0} onClick={closePanel}><span className="al-icon al-ico-table-view" /></button>
            <button type="button" className={minimized ? 'checked' : undefined} title="Details view" aria-label="Details view" disabled={!first} onClick={showDetails}><span className="al-icon al-ico-experiment-view" /></button>
            <button type="button" title="Compare view" aria-label="Compare view" disabled={!first} onClick={() => navigate(routes.compareTasks(projectId, compareIds))}><span className="al-icon al-ico-charts-view" /></button>
          </div>
          <div className={`tk-search${searchOpen ? ' expanded' : ''}`}>
            <button type="button" className="tk-search__icon" aria-label="Search" onClick={() => setSearchOpen(true)}><span className="al-icon al-ico-search" /></button>
            {searchOpen ? (
              <input
                className="tk-search__input"
                autoFocus
                placeholder="Search tasks"
                value={search}
                onChange={(event) => onSearch(event.target.value)}
                onBlur={() => !search && setSearchOpen(false)}
                onKeyDown={(event) => { if (event.key === 'Escape') { onSearch(''); setSearchOpen(false); } }}
              />
            ) : null}
            {searchOpen && search ? <button type="button" className="tk-search__clear" aria-label="Clear search" onClick={() => { onSearch(''); setSearchOpen(false); }}><span className="al-icon al-ico-dialog-x sm" /></button> : null}
          </div>
        </div>
        <div className="tk-header__right">
          {!minimized ? (
            <button type="button" className="tk-header-icon" title="Clear all filters" aria-label="Clear all filters" data-id="Clear All Filter" disabled={!hasFilters} onClick={clearFilters}>
              <span className="al-icon al-ico-filter-reset"><span className="path1" /><span className="path2" /></span>
            </button>
          ) : null}
          <IconButton icon="al-ico-download" title="Download table as CSV" disabled={rows.length === 0} testId="downloadCSV" active={Boolean(csvMenu)} onClick={(event) => setCsvMenu(csvMenu ? null : event.currentTarget.getBoundingClientRect())} />
          {!minimized ? <IconButton icon="al-ico-settings" title="Customize table" testId="CustomizeColumn" active={Boolean(colsMenu)} onClick={(event) => setColsMenu(colsMenu ? null : event.currentTarget.getBoundingClientRect())} /> : null}
          <button
            type="button"
            className={`tk-header-icon${refreshMenu ? ' menu-opened' : ''}`}
            title="Refresh"
            aria-label="Refresh"
            data-id="Auto Refresh"
            onClick={() => { void loadFirst(); }}
            onMouseEnter={(event) => { const rect = event.currentTarget.getBoundingClientRect(); window.setTimeout(() => setRefreshMenu((current) => current ?? rect), 300); }}
          >
            <span className={`al-icon ${autoRefresh ? 'al-ico-auto-refresh-play' : 'al-ico-auto-refresh-pause'}`} />
          </button>
        </div>
      </div>
      <div
        className={`tk-body tk-split${minimized ? ' tk-split--open' : ''}${dragging ? ' tk-split--dragging' : ''}`}
        ref={bodyRef}
        onScrollCapture={(event) => { if ((event.target as HTMLElement).matches?.(SCROLLERS)) scrollTop.current = (event.target as HTMLElement).scrollTop; }}
      >
        {error ? <div className="error-banner" role="alert">{error}</div> : null}
        <div className="tk-split__list" style={minimized ? { width: `${100 - splitSize}%` } : undefined}>
          {minimized ? (
            <TaskCards
              rows={rows}
              cols={cols}
              loading={loading}
              hasMore={hasMore}
              checked={checked}
              selectedId={selectedId}
              activeRowId={menu?.task.id}
              collapsed={cardsCollapsed}
              sort={sort}
              onLoadMore={() => void loadMore()}
              onChecked={setChecked}
              onCardClick={openTask}
              onCardContextMenu={(task, event) => setMenu({ task, x: event.clientX, y: event.clientY })}
              onToggleCollapsed={() => setCardsCollapsed((value) => !value)}
              onSort={onSort}
              filterSlot={<TaskCardFilter cols={cols} filters={filters} projectId={projectId} archived={archived} onFilter={onFilter} onClearAll={clearFilters} />}
              empty={hasFilters || search ? (
                <span>No matching results. <button type="button" className="tk-link" data-id="clearFiltersButton" onClick={() => { clearFilters(); onSearch(''); }}>Clear filters</button></span>
              ) : <span>No data to show</span>}
            />
          ) : (
            <TasksTable
              rows={rows}
              cols={cols}
              loading={loading}
              hasMore={hasMore}
              projectId={projectId}
              archived={archived}
              sort={sort}
              filters={filters}
              checked={checked}
              activeRowId={menu?.task.id}
              onLoadMore={() => void loadMore()}
              onColsChange={setCols}
              onColsReordered={(ids) => saveColsOrder(projectId, ids)}
              onSort={onSort}
              onFilter={onFilter}
              onChecked={setChecked}
              onSelectAllMatching={() => void selectAllMatching()}
              onRowClick={openTask}
              onRowContextMenu={(task, event) => setMenu({ task, x: event.clientX, y: event.clientY })}
              empty={hasFilters || search ? (
                <span>No matching results. <button type="button" className="tk-link" data-id="clearFiltersButton" onClick={() => { clearFilters(); onSearch(''); }}>Clear filters</button></span>
              ) : <span>No data to show</span>}
            />
          )}
        </div>
        {minimized ? <div className="tk-split__gutter" data-id="splitGutter" onMouseDown={onGutterDown} onDoubleClick={closePanel} /> : null}
        {minimized ? (
          <div className="tk-split__detail" style={{ width: `${splitSize}%` }}>
            <TaskDetailPanel key={selectedId} taskId={selectedId} projectId={projectId} minimized onClose={closePanel} />
          </div>
        ) : null}
      </div>
      <TaskMenu
        task={menu?.task}
        tasks={menuTasks}
        projectId={projectId}
        anchor={menu ? { x: menu.x, y: menu.y } : null}
        onClose={() => setMenu(null)}
        onDone={onDone}
      />
      <TasksFooter
        tasks={checkedTasks}
        projectId={projectId}
        visible={footerVisible}
        showAllActive={showAllSelected}
        onToggleShowAll={() => setShowAllSelected((value) => !value)}
        onDone={onDone}
      />
      {creating ? <NewTaskDialog onResult={(result) => void create(result)} /> : null}
      {colsMenu ? (
        <Popover anchorRect={colsMenu} onClose={() => setColsMenu(null)} className="tk-cols-menu">
          <CustomColsMenu cols={cols} projectId={projectId} onToggle={toggleHidden} onRemove={removeCol} onAdd={addCol} onClearParams={clearParams} />
        </Popover>
      ) : null}
      {csvMenu ? (
        <Popover anchorRect={csvMenu} onClose={() => setCsvMenu(null)}>
          <button type="button" className="tk-menu__item" onClick={() => { downloadCsv(rows, cols, `ClearML ${projectId === '*' ? 'All' : 'Project'} Experiments`); setCsvMenu(null); }}><span className="tk-menu__text">Download on screen items</span></button>
          <button type="button" className="tk-menu__item" onClick={() => { setCsvMenu(null); void downloadFull(); }}><span className="tk-menu__text">Download first {MAX_DOWNLOAD} items</span></button>
        </Popover>
      ) : null}
      {refreshMenu ? (
        <Popover anchorRect={refreshMenu} onClose={() => setRefreshMenu(null)}>
          <label className="tk-menu__item tk-cols-item" data-id="autoRefreshToggle"><input type="checkbox" checked={autoRefresh} onChange={(event) => setAutoRefresh(event.target.checked)} /><span className="tk-menu__text">AUTO REFRESH</span></label>
          <button type="button" className="tk-menu__item" data-id="refreshButton" onClick={() => { void loadFirst(); setRefreshMenu(null); }}><span className="tk-menu__text">REFRESH</span></button>
        </Popover>
      ) : null}
    </div>
  );
}

function useDebounced<T>(value: T, delay = 300) {
  const [debounced, setDebounced] = useState(value);
  useEffect(() => { const timer = window.setTimeout(() => setDebounced(value), delay); return () => window.clearTimeout(timer); }, [value, delay]);
  return debounced;
}
