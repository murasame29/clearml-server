import { RefreshButton } from './RefreshButton';
import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { useNavigate, useParams } from 'react-router-dom';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { api } from '../../../lib/api';
import { fetchProjectTags, fetchUsers, isExample } from './api';
import { ConfirmDialog, DeleteDialog } from './Dialogs';
import { InfoPane } from './InfoPane';
import { KINDS, kindRoutes, type Kind } from './kinds';
import { RunPipelineDialog, type RunResult } from './RunDialog';
import {
  archiveMany, deleteRuns, deleteVersions, downloadCsv, enqueueMany, publishMany, runningChildren, startPipeline, stopMany, unarchiveMany, updateTags,
} from './ops';
import { Checkbox, ContextMenu, MenuButton, ToggleGroup, tagColors, timeAgo, type MenuItem } from './ui';
import { TagPicker } from './CardsPage';
import { EMPTY_CLIENT_FILTERS, TaskTags, StatusLabel, columnsFor, hasClientFilters, matchesClient, TasksTable, type ClientFilters, type ColumnId } from './TasksTable';
import { fetchTasks, isArchived, isReadOnly, type TaskFilters, type TaskRow } from './tasksApi';


const PAGE = 50;
const DEFAULT_FILTERS: TaskFilters = { status: [], tags: [], tagsAnd: false, users: [] };

const colKey = (kind: Kind) => `clearml-react-${kind}-columns`;

function loadHidden(kind: Kind): Record<string, boolean> {
  try {
    return JSON.parse(localStorage.getItem(colKey(kind)) ?? '{}') as Record<string, boolean>;
  } catch {
    return {};
  }
}

type Toast = { message: string; action?: { label: string; run: () => void } };

export function TasksPage({ kind }: { kind: Kind }) {
  const info = KINDS[kind];
  const { projectId, taskId } = useParams<{ projectId: string; taskId?: string }>();
  const navigate = useNavigate();
  const queryClient = useQueryClient();
  const [archived, setArchived] = useState(false);
  const [search, setSearch] = useState('');
  const [searchOpen, setSearchOpen] = useState(false);
  const [debouncedSearch, setDebouncedSearch] = useState('');
  const [sort, setSort] = useState({ field: 'last_update', desc: true });
  const [filters, setFilters] = useState<TaskFilters>(DEFAULT_FILTERS);
  const [clientFilters, setClientFilters] = useState<ClientFilters>(EMPTY_CLIENT_FILTERS);
  const [size, setSize] = useState(PAGE);
  const [checked, setChecked] = useState<Set<string>>(new Set());
  const [hidden, setHidden] = useState<Record<string, boolean>>(() => loadHidden(kind));
  const [widths, setWidths] = useState<Record<string, number>>({});
  const [context, setContext] = useState<{ task: TaskRow; x: number; y: number } | null>(null);
  const [toast, setToast] = useState<Toast | null>(null);
  const toastTimer = useRef<number | undefined>(undefined);
  const [autoRefresh, setAutoRefresh] = useState(true);
  const [cardsCollapsed, setCardsCollapsed] = useState(false);
  const [splitSize, setSplitSize] = useState(70);
  const [run, setRun] = useState<{ task: TaskRow | null; createNew: boolean } | null>(null);
  const [abort, setAbort] = useState<{ tasks: TaskRow[]; children: { id: string; name: string }[] } | null>(null);
  const [publish, setPublish] = useState<TaskRow[] | null>(null);
  const [remove, setRemove] = useState<TaskRow[] | null>(null);
  const [queueWarning, setQueueWarning] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const splitRef = useRef<HTMLDivElement>(null);

  const selectedProject = useQuery({
    queryKey: ['dp-project-name-full', projectId],
    enabled: Boolean(projectId && projectId !== '*'),
    queryFn: async () => {
      const res = await api<{ projects: { id: string; name: string; basename?: string; company?: { id?: string } }[] }>('projects.get_all_ex', { id: [projectId], only_fields: ['name', 'basename', 'company'] });
      return res.projects?.[0];
    },
  });
  const exampleProject = Boolean(selectedProject.data && isExample(selectedProject.data));

  useEffect(() => {
    const timer = window.setTimeout(() => setDebouncedSearch(search), 300);
    return () => window.clearTimeout(timer);
  }, [search]);
  useEffect(() => setSize(PAGE), [debouncedSearch, sort, filters, archived, projectId]);
  useEffect(() => setChecked(new Set()), [projectId, archived]);

  const tasksQuery = useQuery({
    queryKey: ['dp-tasks', kind, projectId, archived, debouncedSearch, sort, filters, size],
    queryFn: () => fetchTasks({ kind, projectId, archived, search: debouncedSearch, orderBy: sort.field, desc: sort.desc, filters, size }),
    placeholderData: (previous) => previous,
    refetchInterval: autoRefresh ? 15_000 : false,
  });
  const allTags = useQuery({ queryKey: ['dp-task-tags', kind, projectId], queryFn: () => fetchProjectTags(kind === 'datasets' ? 'datasets' : 'pipelines', projectId) });
  const users = useQuery({ queryKey: ['dp-users'], queryFn: fetchUsers });

  const tasks = useMemo(() => (tasksQuery.data?.tasks ?? []).filter((task) => matchesClient(task, clientFilters)), [tasksQuery.data, clientFilters]);
  const columns = useMemo(() => columnsFor(kind).map((col) => ({ ...col, hidden: hidden[col.id] ?? col.hidden })), [kind, hidden]);
  const visibleColumns = columns.filter((col) => !col.hidden);
  const minimized = Boolean(taskId);

  const refresh = useCallback(() => {
    void queryClient.invalidateQueries({ queryKey: ['dp-tasks'] });
    void queryClient.invalidateQueries({ queryKey: ['dp-task-info'] });
  }, [queryClient]);
  const showToast = useCallback((message: string, action?: Toast['action']) => {
    setToast({ message, action });
    window.clearTimeout(toastTimer.current);
    toastTimer.current = window.setTimeout(() => setToast(null), 6000);
  }, []);

  // Datasets auto-select the first version, like the official page.
  useEffect(() => {
    if (kind === 'datasets' && !taskId && tasks.length > 0 && !archived && tasksQuery.isSuccess) {
      navigate(kindRoutes.tasks(kind, projectId, tasks[0].id), { replace: true });
    }
  }, [kind, taskId, tasks, archived, tasksQuery.isSuccess, projectId, navigate]);

  const wrap = async (action: () => Promise<void>) => {
    setError(null);
    try {
      await action();
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    }
  };

  const targets = (task: TaskRow): TaskRow[] => (checked.has(task.id) && checked.size > 1 ? tasks.filter((item) => checked.has(item.id)) : [task]);
  const writable = (items: TaskRow[]) => items.filter((item) => !isReadOnly(item));

  const doArchive = (items: TaskRow[]) => wrap(async () => {
    const list = writable(items);
    if (!list.length) return;
    const res = await archiveMany(list.map((item) => item.id), kind === 'pipelines');
    const ok = list.length - (res.failed?.length ?? 0);
    refresh();
    setChecked(new Set());
    if (taskId && list.some((item) => item.id === taskId)) navigate(kindRoutes.tasks(kind, projectId));
    showToast(`${ok} ${info.itemName}${ok > 1 ? 's' : ''} archived`, {
      label: 'Undo',
      run: () => { void unarchiveMany(list.map((item) => item.id)).then(refresh); },
    });
  });
  const doRestore = (items: TaskRow[]) => wrap(async () => {
    const list = writable(items);
    if (!list.length) return;
    await unarchiveMany(list.map((item) => item.id));
    refresh();
    setChecked(new Set());
    showToast(`${list.length} ${info.itemName}${list.length > 1 ? 's' : ''} restored`);
  });
  const doTag = (items: TaskRow[], tag: string) => wrap(async () => {
    const list = writable(items).filter((item) => !(item.tags ?? []).includes(tag));
    if (!list.length) return;
    await updateTags(list.map((item) => ({ id: item.id, tags: [...(item.tags ?? []), tag] })));
    refresh();
    void queryClient.invalidateQueries({ queryKey: ['dp-task-tags'] });
  });
  const doContinue = (items: TaskRow[]) => wrap(async () => {
    for (const item of items) {
      if (item.execution?.queue?.id) await enqueueMany([item.id], item.execution.queue.id);
    }
    refresh();
    showToast('Pipeline continued');
  });
  const askAbort = (items: TaskRow[]) => wrap(async () => {
    const list = items.filter((item) => ['queued', 'in_progress'].includes(item.status ?? '') && !isReadOnly(item));
    const children = await runningChildren(list.map((item) => item.id)).catch(() => []);
    setAbort({ tasks: list, children });
  });
  const exportTask = (task: TaskRow) => {
    const blob = new Blob([JSON.stringify(task, null, 2)], { type: 'application/json' });
    const url = URL.createObjectURL(blob);
    const link = document.createElement('a');
    link.href = url;
    link.download = `${task.name}.json`;
    link.click();
    URL.revokeObjectURL(url);
  };

  const selectedFiltered = (items: TaskRow[], pred: (task: TaskRow) => boolean) => items.filter((item) => pred(item) && !isReadOnly(item));
  const countLabel = (label: string, count: number, multiple: boolean) => (multiple && count > 0 ? `${label} (${count} item${count > 1 ? 's' : ''}) ` : label);

  const menuFor = (task: TaskRow, tableMode: boolean): MenuItem[] => {
    const items = targets(task);
    const multiple = items.length > 1;
    const archivedMode = archived;
    const tagAvailable = writable(items);
    const tagItems: MenuItem = {
      label: countLabel('Add Tag', tagAvailable.length, multiple),
      icon: 'al-ico-tag',
      disabled: tagAvailable.length === 0,
      testId: 'addTagButton',
      children: [{ render: (close) => (
        <TagPicker allTags={allTags.data ?? []} current={multiple ? [] : task.tags ?? []} onPick={(tag) => { close(); void doTag(items, tag); }} />
      ) }],
    };
    const archiveAvailable = writable(items);
    const archiveItem: MenuItem = {
      label: countLabel(archivedMode ? 'Restore from Archive' : 'Archive', archiveAvailable.length, multiple),
      icon: archivedMode ? 'al-ico-restore' : 'al-ico-archive',
      disabled: archiveAvailable.length === 0,
      testId: 'archiveButton',
      onClick: () => void (archivedMode ? doRestore(items) : doArchive(items)),
    };
    const deleteAvailable = selectedFiltered(items, isArchived);
    const deleteItem: MenuItem[] = archivedMode ? [{
      label: countLabel('Delete', deleteAvailable.length, multiple),
      icon: 'al-ico-trash',
      disabled: deleteAvailable.length === 0,
      testId: 'deleteButton',
      onClick: () => setRemove(deleteAvailable),
    }] : [];
    const details: MenuItem[] = tableMode ? [
      { label: 'Details', icon: 'al-ico-experiment-view', testId: 'detailsButton', onClick: () => navigate(kindRoutes.tasks(kind, projectId, task.id)) },
      { divider: true },
    ] : [];
    if (kind === 'datasets') {
      const publishable = selectedFiltered(items, (item) => ['stopped', 'closed', 'completed', 'failed'].includes(item.status ?? ''));
      return [
        ...details,
        tagItems,
        { label: countLabel('Publish', publishable.length, multiple), icon: 'al-ico-publish', disabled: publishable.length === 0, testId: 'Publish Option', onClick: () => setPublish(publishable) },
        archiveItem,
        ...deleteItem,
      ];
    }
    const abortable = selectedFiltered(items, (item) => ['queued', 'in_progress'].includes(item.status ?? ''));
    const continuable = selectedFiltered(items, (item) => ['created', 'stopped'].includes(item.status ?? '') && Boolean(item.execution?.queue));
    return [
      ...details,
      { label: 'Run', icon: 'al-ico-run', disabled: multiple, testId: 'runButton', onClick: () => setRun({ task, createNew: false }) },
      { label: 'Run in New Pipeline', icon: 'al-ico-add', disabled: multiple, testId: 'newPipelineButton', onClick: () => setRun({ task, createNew: true }) },
      { label: countLabel('Abort', abortable.length, multiple), icon: 'al-ico-abort', disabled: abortable.length === 0, testId: 'abortButton', onClick: () => void askAbort(items) },
      ...(archivedMode ? [] : [{ label: countLabel('Continue', continuable.length, multiple), icon: 'al-ico-refresh', disabled: continuable.length === 0, testId: 'continueButton', onClick: () => void doContinue(continuable) }]),
      tagItems,
      archiveItem,
      ...deleteItem,
      { divider: true },
      { label: 'Export', icon: 'al-ico-export', testId: 'exportPipelineButton', onClick: () => exportTask(task) },
    ];
  };

  const onSort = (field: string) => setSort((current) => (current.field === field ? { field, desc: !current.desc } : { field, desc: field !== 'comment' && !field.includes('version') }));
  const hasFilters = filters.status.length > 0 || filters.tags.length > 0 || filters.users.length > 0 || hasClientFilters(clientFilters);

  const checkedTasks = tasks.filter((task) => checked.has(task.id));
  const toggleMode = (mode: 'table' | 'info' | 'compare') => {
    if (mode === 'table') navigate(kindRoutes.tasks(kind, projectId));
    else if (mode === 'info') navigate(kindRoutes.tasks(kind, projectId, taskId ?? checkedTasks[0]?.id ?? tasks[0]?.id));
    else {
      const ids = checkedTasks.length ? checkedTasks.map((task) => task.id) : taskId ? [taskId] : tasks.slice(0, 2).map((task) => task.id);
      navigate(kindRoutes.compare(kind, projectId, ids));
    }
  };

  const downloadTable = () => {
    const rows = [visibleColumns.filter((col) => col.id !== 'selected').map((col) => col.header)];
    tasks.forEach((task) => rows.push(visibleColumns.filter((col) => col.id !== 'selected').map((col) => {
      switch (col.id as ColumnId) {
        case 'id': return task.id;
        case 'name': return task.name;
        case 'version': return task.hyperparams?.properties?.version?.value ?? '';
        case 'tags': return (task.tags ?? []).join(', ');
        case 'status': return task.status ?? '';
        case 'project': return task.project?.name ?? '';
        case 'user': return task.user?.name ?? '';
        case 'started': return task.started ?? '';
        case 'run_time': return String(task.active_duration ?? '');
        case 'updated': return task.last_update ?? '';
        case 'description': return task.comment ?? '';
        default: return '';
      }
    })));
    downloadCsv(`ClearML ${selectedProject.data?.basename?.substring(0, 60) ?? 'All'} ${kind === 'datasets' ? 'Datasets' : 'Pipelines'}.csv`, rows);
  };

  const gutterDown = (event: React.MouseEvent) => {
    event.preventDefault();
    const box = splitRef.current?.getBoundingClientRect();
    if (!box) return;
    const move = (e: MouseEvent) => setSplitSize(Math.min(99, Math.max(1, ((box.right - e.clientX) / box.width) * 100)));
    const up = () => {
      document.removeEventListener('mousemove', move);
      document.removeEventListener('mouseup', up);
    };
    document.addEventListener('mousemove', move);
    document.addEventListener('mouseup', up);
  };

  const newRunDisabled = archived || exampleProject;
  const selectAllMenu: MenuItem[] = [
    { label: 'All', onClick: () => setChecked(new Set(tasks.map((task) => task.id))) },
    { label: 'None', onClick: () => setChecked(new Set()) },
  ];

  const tableView = (
    <TasksTable
      kind={kind}
      tasks={tasks}
      columns={visibleColumns}
      widths={widths}
      setWidth={(id, width) => setWidths((current) => ({ ...current, [id]: width }))}
      sort={sort}
      onSort={onSort}
      filters={filters}
      setFilters={setFilters}
      clientFilters={clientFilters}
      setClientFilters={setClientFilters}
      allTags={allTags.data ?? []}
      users={users.data ?? []}
      checked={checked}
      setChecked={setChecked}
      selectedId={taskId}
      onRowClick={(task) => navigate(kindRoutes.tasks(kind, projectId, task.id))}
      onContext={(task, x, y) => setContext({ task, x, y })}
      rowMenu={(task) => menuFor(task, true)}
      hasMore={Boolean(tasksQuery.data?.hasMore)}
      onLoadMore={() => setSize((value) => value + PAGE)}
      loading={tasksQuery.isLoading}
      contextRowId={context?.task.id}
      selectAllMenu={selectAllMenu}
      empty="No data to show"
    />
  );

  const sortLabel = sort.field === 'name' ? 'NAME' : sort.field === 'started' ? 'STARTED' : 'RECENT';
  const cardsView = (
    <div className="dp-cards" data-id="tasksCards">
      <div className="dp-cards__header">
        <Checkbox
          checked={tasks.length > 0 && tasks.every((task) => checked.has(task.id))}
          indeterminate={tasks.some((task) => checked.has(task.id)) && !tasks.every((task) => checked.has(task.id))}
          onChange={(value) => setChecked(value ? new Set(tasks.map((task) => task.id)) : new Set())}
          testId="selectAll"
        />
        <MenuButton className="dp-th-arrow al-icon al-ico-dropdown-arrow" items={selectAllMenu} title="Selection options" />
        <span className="dp-cards__title" data-id="tableHeader">{kind === 'datasets' ? 'VERSIONS LIST' : 'RUNS LIST'}</span>
        <span className={`dp-cards__collapse al-icon al-ico-compact-view${cardsCollapsed ? ' active' : ''}`} data-id="collapseButton" onClick={() => setCardsCollapsed((value) => !value)} />
        <div className="dp-cards__actions">
          <MenuButton
            className="dp-cards__sort"
            items={[
              { label: 'Recent', selectable: true, checked: sortLabel === 'RECENT', onClick: () => setSort({ field: 'last_update', desc: true }) },
              { label: 'Name', selectable: true, checked: sortLabel === 'NAME', onClick: () => setSort({ field: 'name', desc: false }) },
              { label: 'Started', selectable: true, checked: sortLabel === 'STARTED', onClick: () => setSort({ field: 'started', desc: true }) },
            ]}
          >
            SORTED BY<span className="al-icon al-ico-dropdown-arrow" />
          </MenuButton>
          <MenuButton className="dp-th-filter" title="Filter" items={[
            ...['status'].map((): MenuItem => ({
              label: 'Status',
              selectable: true,
              checked: filters.status.length > 0,
              children: ['created', 'queued', 'in_progress', 'completed', 'published', 'failed', 'stopped'].map((status) => ({
                label: status,
                selectable: true,
                checked: filters.status.includes(status),
                keepOpen: true,
                onClick: () => setFilters((current) => ({ ...current, status: current.status.includes(status) ? current.status.filter((item) => item !== status) : [...current.status, status] })),
              })),
            })),
            { divider: true },
            { label: 'Clear all', disabled: !hasFilters, onClick: () => { setFilters(DEFAULT_FILTERS); setClientFilters(EMPTY_CLIENT_FILTERS); } },
          ]}>
            <span className={`al-icon ${hasFilters ? 'al-ico-filter-on' : 'al-ico-filter-off'}`} />
          </MenuButton>
        </div>
      </div>
      <div className="dp-cards__list">
        {tasks.map((task) => {
          const version = task.runtime?.version || task.hyperparams?.properties?.version?.value;
          const tags = task.tags ?? [];
          return (
            <div
              key={task.id}
              className={`dp-task-card${taskId === task.id ? ' selected' : ''}${checked.has(task.id) && taskId !== task.id ? ' checked' : ''}${cardsCollapsed ? ' collapsed' : ''}`}
              data-id="cardPanel"
              onClick={() => navigate(kindRoutes.tasks(kind, projectId, task.id))}
              onContextMenu={(event) => { event.preventDefault(); setContext({ task, x: event.clientX, y: event.clientY }); }}
            >
              <div className="dp-task-card__inner">
                <div className="dp-task-card__cbx">
                  <Checkbox checked={checked.has(task.id)} onChange={(value) => {
                    const next = new Set(checked);
                    if (value) next.add(task.id); else next.delete(task.id);
                    setChecked(next);
                  }} />
                </div>
                <div className="dp-task-card__name-row">
                  <div className="dp-task-card__name-container">
                    <div className="dp-task-card__name" title={task.name}>{task.name}</div>
                    {version ? <div className="dp-task-card__version"><span className="dot">●</span>{' '}v {version}</div> : null}
                  </div>
                  <div className="dp-task-card__right">
                    {cardsCollapsed && tags.length > 0 ? (
                      <div className="dp-task-card__mini-tags">
                        {tags.slice(0, 10).map((tag) => <span key={tag} className="dp-task-card__mini-tag" title={tag} style={{ ['--tag-bg' as string]: tagColors(tag).background }} />)}
                        {tags.length > 10 ? <span>+{tags.length - 10}</span> : null}
                      </div>
                    ) : null}
                    <StatusLabel status={task.status} kind={kind} card hideLabel={cardsCollapsed} />
                  </div>
                </div>
                {!cardsCollapsed ? <div className="dp-task-card__tags"><TaskTags task={task} /></div> : null}
                {!cardsCollapsed ? (
                  <div className="dp-task-card__data">
                    <span className="ellipsis">Updated {timeAgo(task.last_update)}<span className="dot">●</span>Created by {task.user?.name || 'Unknown User'}</span>
                  </div>
                ) : null}
              </div>
            </div>
          );
        })}
        {tasks.length === 0 && !tasksQuery.isLoading ? <div className="dp-table-empty">No data to show</div> : null}
        {tasksQuery.data?.hasMore ? <div className="dp-table-more"><button type="button" className="btn btn--outlined" onClick={() => setSize((value) => value + PAGE)}>LOAD MORE</button></div> : null}
      </div>
    </div>
  );

  const view: 'table' | 'info' = taskId ? 'info' : 'table';
  const footerVisible = checked.size > 1;
  const footerItems = (() => {
    const items = checkedTasks;
    const abortable = selectedFiltered(items, (item) => ['queued', 'in_progress'].includes(item.status ?? ''));
    const publishable = selectedFiltered(items, (item) => ['stopped', 'closed', 'completed', 'failed'].includes(item.status ?? ''));
    const deletable = selectedFiltered(items, isArchived);
    return { abortable, publishable, deletable, writableItems: writable(items) };
  })();

  return (
    <div className={`dp-tasks dp-tasks--${kind}${minimized ? ' minimized' : ''}`}>
      <div className="dp-toolbar" data-id="experimentHeader">
        <div className="dp-toolbar__left">
          {kind === 'pipelines' ? (
            <span className="dp-new-run">
              <button type="button" className="dp-new-run__main" disabled={newRunDisabled} data-id="newRunButton" onClick={() => setRun({ task: null, createNew: false })}>
                <span className="al-icon al-ico-add" />NEW RUN
              </button>
              <MenuButton
                className="dp-new-run__arrow"
                disabled={newRunDisabled}
                testId="addExperimentButton"
                title="More run options"
                items={[{ label: 'Run in New Pipeline', icon: 'al-ico-add', testId: 'newPipelineButton', disabled: newRunDisabled, onClick: () => setRun({ task: null, createNew: true }) }]}
              >
                <span className="al-icon al-ico-dropdown-arrow" />
              </MenuButton>
            </span>
          ) : null}
          <button type="button" className="dp-archive-toggle" data-id="Open Archive" onClick={() => setArchived((value) => !value)}>
            <span className={`al-icon ${archived ? 'al-ico-exit-archive' : 'al-ico-archive'}`} />{archived ? 'EXIT' : 'OPEN'} ARCHIVE
          </button>
          <ToggleGroup<'table' | 'info' | 'compare'>
            className="dp-view-toggle dp-view-toggle--tasks"
            value={view}
            options={[
              { value: 'table', icon: 'al-ico-table-view', label: 'Table view' },
              { value: 'info', icon: 'al-ico-experiment-view', label: 'Details view' },
              ...(kind === 'pipelines' ? [{ value: 'compare' as const, icon: 'al-ico-charts-view', label: 'Compare view' }] : []),
            ]}
            onChange={toggleMode}
          />
          <div className={`dp-search${searchOpen || search ? ' open' : ''}`}>
            <button type="button" className="dp-icon-button" aria-label="Search" title="Search" onClick={() => setSearchOpen((value) => !value)}>
              <span className="al-icon al-ico-search" />
            </button>
            {searchOpen || search ? (
              <input className="dp-search__input" autoFocus value={search} placeholder={`Search for ${info.itemName}s`} aria-label="Search" onChange={(event) => setSearch(event.target.value)} onBlur={() => !search && setSearchOpen(false)} />
            ) : null}
          </div>
        </div>
        <div className="dp-toolbar__right">
          {!minimized ? (
            <button type="button" className="dp-icon-button" disabled={!hasFilters} title="Clear filters" aria-label="Clear filters" data-id="clearFilters" onClick={() => { setFilters(DEFAULT_FILTERS); setClientFilters(EMPTY_CLIENT_FILTERS); }}>
              <span className="al-icon al-ico-filter-reset" />
            </button>
          ) : null}
          <MenuButton
            className="dp-icon-button"
            disabled={tasks.length === 0}
            title="Download table as CSV"
            testId="downloadCSV"
            align="end"
            items={[
              { label: 'Download on screen items', onClick: downloadTable },
              { label: 'Download first 1000 items', onClick: downloadTable },
            ]}
          >
            <span className="al-icon al-ico-download" />
          </MenuButton>
          {!minimized ? (
            <MenuButton
              className="dp-icon-button"
              title="Customize table"
              testId="customColumns"
              align="end"
              items={[
                { render: () => <div className="dp-menu__title">Customize columns</div> },
                ...columns.filter((col) => col.id !== 'selected' && col.id !== 'name').map((col): MenuItem => ({
                  label: col.header,
                  selectable: true,
                  checked: !col.hidden,
                  keepOpen: true,
                  onClick: () => setHidden((current) => {
                    const next = { ...current, [col.id]: !(current[col.id] ?? col.hidden ?? false) };
                    localStorage.setItem(colKey(kind), JSON.stringify(next));
                    return next;
                  }),
                })),
              ]}
            >
              <span className="al-icon al-ico-settings" />
            </MenuButton>
          ) : null}
          <RefreshButton auto={autoRefresh} onAuto={setAutoRefresh} onRefresh={refresh} />
        </div>
      </div>
      {error ? <div className="error-banner dp-tasks__error" role="alert">{error}</div> : null}
      <div className="dp-body" ref={splitRef}>
        {minimized ? (
          <>
            <div className="dp-body__left" style={{ width: `${100 - splitSize}%` }}>{cardsView}</div>
            <div className="dp-gutter" onMouseDown={gutterDown} onDoubleClick={() => navigate(kindRoutes.tasks(kind, projectId))} role="separator" aria-orientation="vertical" />
            <div className="dp-body__right" style={{ width: `${splitSize}%` }}>
              {taskId ? <InfoPane kind={kind} taskId={taskId} onRefresh={refresh} /> : null}
            </div>
          </>
        ) : (
          <div className="dp-body__left" style={{ width: '100%' }}>{tableView}</div>
        )}
      </div>
      {footerVisible ? (
        <div className="dp-footer" data-id="entityFooter">
          <span className="dp-footer__count">{checked.size} {info.itemName}s selected</span>
          {kind === 'pipelines' ? (
            <button type="button" className="dp-footer__btn" onClick={() => toggleMode('compare')}><span className="al-icon al-ico-compare" />COMPARE</button>
          ) : null}
          <span className="dp-footer__divider" />
          <button type="button" className="dp-footer__btn" disabled={footerItems.writableItems.length === 0} onClick={() => void (archived ? doRestore(checkedTasks) : doArchive(checkedTasks))}>
            <span className={`al-icon ${archived ? 'al-ico-restore' : 'al-ico-archive'}`} />{archived ? 'RESTORE' : 'ARCHIVE'} ({footerItems.writableItems.length})
          </button>
          {archived ? (
            <button type="button" className="dp-footer__btn" disabled={footerItems.deletable.length === 0} onClick={() => setRemove(footerItems.deletable)}><span className="al-icon al-ico-trash" />DELETE ({footerItems.deletable.length})</button>
          ) : null}
          {kind === 'pipelines' ? (
            <button type="button" className="dp-footer__btn" disabled={footerItems.abortable.length === 0} onClick={() => void askAbort(checkedTasks)}><span className="al-icon al-ico-abort" />ABORT ({footerItems.abortable.length})</button>
          ) : (
            <button type="button" className="dp-footer__btn" disabled={footerItems.publishable.length === 0} onClick={() => setPublish(footerItems.publishable)}><span className="al-icon al-ico-publish" />PUBLISH ({footerItems.publishable.length})</button>
          )}
          <span className="dp-footer__divider" />
          <MenuButton className="dp-footer__btn" items={[{ render: (close) => <TagPicker allTags={allTags.data ?? []} current={[]} onPick={(tag) => { close(); void doTag(checkedTasks, tag); }} /> }]}>
            <span className="al-icon al-ico-tag" />ADD TAG
          </MenuButton>
          <button type="button" className="dp-footer__btn dp-footer__clear" onClick={() => setChecked(new Set())}>CLEAR SELECTION</button>
        </div>
      ) : null}
      {context ? <ContextMenu at={context} items={menuFor(context.task, !minimized)} onClose={() => setContext(null)} /> : null}
      {run ? (
        <RunPipelineDialog
          task={run.task ? { id: run.task.id, name: run.task.name } : null}
          projectId={projectId}
          createNewPipeline={run.createNew}
          onClose={() => setRun(null)}
          onConfirm={async (result: RunResult) => {
            const res = await startPipeline(result);
            setRun(null);
            refresh();
            if (res.queue_watched === false) setQueueWarning(true);
            const target = result.createNewPipeline && !result.existingPipeline && res.new_project?.id ? res.new_project.id : projectId;
            navigate(kindRoutes.tasks('pipelines', target, res.pipeline));
          }}
        />
      ) : null}
      {abort ? (
        <ConfirmDialog
          title={`ABORT PIPELINE RUN${abort.tasks.length > 1 ? 'S' : ''}`}
          iconClass="al-ico-abort"
          yes="ABORT"
          onClose={() => setAbort(null)}
          onYes={() => {
            const list = abort.tasks;
            setAbort(null);
            void wrap(async () => {
              await stopMany(list.map((item) => item.id), true);
              refresh();
            });
          }}
        >
          <div>This will abort the execution of {abort.tasks.length > 1 ? abort.tasks.length : 'the '}{abort.tasks.length === 1 ? <b>&quot;{abort.tasks[0]?.name}&quot; </b> : null}pipeline run{abort.tasks.length > 1 ? 's' : ''}</div>
        </ConfirmDialog>
      ) : null}
      {publish ? (
        <ConfirmDialog
          title="PUBLISH DATASET VERSION"
          iconClass="al-ico-publish"
          yes="Publish"
          no="Cancel"
          onClose={() => setPublish(null)}
          onYes={() => {
            const list = publish;
            setPublish(null);
            void wrap(async () => {
              await publishMany(list.map((item) => item.id));
              refresh();
            });
          }}
        >
          <div className="dp-publish">
            {publish.length === 1 ? <span className="ellipsis inline" title={publish[0].name}><b>{publish[0].name}</b></span> : <b>{publish.length} dataset versions</b>}{' '}
            <span>status will be set to Published.</span>
          </div>
        </ConfirmDialog>
      ) : null}
      {remove ? (
        <DeleteDialog
          header={`Delete ${kind === 'pipelines' ? 'pipeline run' : 'version'}${remove.length > 1 ? 's' : ''}`}
          name={remove[0]?.name ?? ''}
          numSelected={remove.length}
          message={kind === 'pipelines' ? 'This will also remove all captured logs, results, artifacts and debug samples.' : undefined}
          onDelete={(artifacts) => (kind === 'pipelines' ? deleteRuns(remove.map((item) => item.id), remove[0]?.project?.id ?? (projectId as string)) : deleteVersions(remove.map((item) => item.id), artifacts))}
          onClose={(deleted) => {
            setRemove(null);
            if (deleted) {
              refresh();
              setChecked(new Set());
              if (taskId && remove.some((item) => item.id === taskId)) navigate(kindRoutes.tasks(kind, projectId));
            }
          }}
        />
      ) : null}
      {queueWarning ? (
        <ConfirmDialog title="No workers on queue" iconClass="al-ico-alert" no="OK" onClose={() => setQueueWarning(false)}>
          The selected queue has no workers listening to it, the pipeline will stay pending until a worker is attached.
        </ConfirmDialog>
      ) : null}
      {toast ? (
        <div className="dp-toast" role="status">
          {toast.message}
          {toast.action ? <button type="button" onClick={() => { toast.action?.run(); setToast(null); }}>{toast.action.label}</button> : null}
        </div>
      ) : null}
    </div>
  );
}

