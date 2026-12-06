import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { useDebouncedValue } from '../components/ui';
import { useNavigate, useParams, useSearchParams } from 'react-router-dom';
import { routes } from '../lib/routes';
import { formatDate, displayValue } from '../lib/format';
import { ModelsTable, type FilterOptions } from '../features/models/ModelsTable';
import { ModelsHeader } from '../features/models/ModelsHeader';
import { ModelsFooter } from '../features/models/ModelsFooter';
import { ModelMenu, useModelActions } from '../features/models/actions';
import { ModelDetailPage } from './ModelDetailPage';
import { useModelsList } from '../features/models/useModelsList';
import { columnsOf, hasActiveFilters, useViewState } from '../features/models/viewState';
import {
  downloadFullTable, fetchAllMatching, getFrameworks, getMetadataKeys, getModelTags, getProjectsList, getProjectUsers, saveBlob,
  type FilterState, type ListQuery, type ModelRow, type SortMeta,
} from '../features/models/api';
import { ToastHost, toast } from '../features/models/widgets';
import '../features/models/models.css';
import { errorMessage } from '../lib/json';
import { fireAndForget } from '../lib/async';

const DEFAULT_SPLIT = 35;

function parseSplat(splat: string) {
  const parts = splat.split('/').filter(Boolean);
  const id = parts[0];
  const maximized = parts[1] === 'output';
  const tab = (maximized ? parts[2] : parts[1]) ?? '';
  return { id, maximized, tab };
}

/** Models list of a project with table, cards and the detail panel. */
export function ModelsPage() {
  const { projectId = '*', '*': splat = '' } = useParams<{ projectId: string; '*': string }>();
  const { id: modelId, maximized, tab: tabFromUrl } = parseSplat(splat);
  const navigate = useNavigate();
  const [search, setSearch] = useSearchParams();
  const archived = search.get('archive') === 'true';
  const [state, updateState] = useViewState(projectId);
  const [searchText, setSearchText] = useState('');
  const debounced = useDebouncedValue(searchText, 300);
  const [checked, setChecked] = useState<Map<string, ModelRow>>(new Map());
  const [showAll, setShowAll] = useState(false);
  const [highlight, setHighlight] = useState<string | undefined>();
  const [auto, setAuto] = useState(false);
  const [refreshKey, setRefreshKey] = useState(0);
  const [options, setOptions] = useState<FilterOptions>({ frameworks: [], tags: [], users: [], projects: [] });
  const [metadataKeys, setMetadataKeys] = useState<string[]>([]);
  const [ctx, setCtx] = useState<{ model: ModelRow; anchor: { x: number; y: number } | HTMLElement } | null>(null);
  const [split, setSplit] = useState(() => Number(localStorage.getItem('clearml-react-models-split')) || DEFAULT_SPLIT);

  const cols = useMemo(() => columnsOf(state).filter((c) => !state.hidden.includes(c.id)), [state]);
  const allCols = useMemo(() => columnsOf(state), [state]);
  const metaIds = state.metadataCols;

  const checkedIds = useMemo(() => [...checked.keys()], [checked]);
  const query: ListQuery = useMemo(() => ({
    projectId, archived, search: debounced, sort: state.sort, filters: state.filters, metadataKeys: metaIds, ids: showAll ? checkedIds : undefined,
  }), [projectId, archived, debounced, state.sort, state.filters, metaIds, showAll, checkedIds]);
  const list = useModelsList(query);

  useEffect(() => {
    fireAndForget(async () => { const frameworks = await getFrameworks(projectId); setOptions((o) => ({ ...o, frameworks })); });
    fireAndForget(async () => { const tags = await getModelTags(projectId); setOptions((o) => ({ ...o, tags })); });
    fireAndForget(async () => { const users = await getProjectUsers(projectId); setOptions((o) => ({ ...o, users })); });
    fireAndForget(async () => { const projects = await getProjectsList(); setOptions((o) => ({ ...o, projects: projects.filter((p) => !p.name.startsWith('.')) })); });
    fireAndForget(async () => { setMetadataKeys(await getMetadataKeys(projectId)); });
  }, [projectId]);

  useEffect(() => { setChecked(new Map()); setShowAll(false); setHighlight(undefined); }, [projectId, archived]);

  useEffect(() => {
    if (!auto) return undefined;
    const t = window.setInterval(() => { if (!document.hidden) { void list.refresh(); setRefreshKey((k) => k + 1); } }, 10000);
    return () => window.clearInterval(t);
  }, [auto, list]);

  const listUrl = useCallback((extra?: Record<string, string>) => {
    const params = new URLSearchParams(search);
    Object.entries(extra ?? {}).forEach(([k, v]) => params.set(k, v));
    const qs = params.toString();
    return `${routes.models(projectId)}${qs ? `?${qs}` : ''}`;
  }, [projectId, search]);

  const openModel = useCallback((model: ModelRow, replace = false) => {
    const qs = search.toString();
    navigate(`${routes.model(model.id, projectId, tabFromUrl || 'general')}${qs ? `?${qs}` : ''}`, { replace });
  }, [navigate, projectId, tabFromUrl, search]);
  const closePanel = useCallback(() => { navigate(listUrl()); }, [navigate, listUrl]);

  const onChanged = useCallback((info: { ids: string[]; changes?: Partial<ModelRow>; removed?: boolean; moved?: { id?: string; name?: string } }) => {
    if (info.removed) {
      const models = list.models;
      const idx = models.findIndex((m) => info.ids.includes(m.id));
      const next = models.find((m, i) => i > idx && !info.ids.includes(m.id)) ?? models.find((m) => !info.ids.includes(m.id));
      list.remove(info.ids);
      setChecked((cur) => { const n = new Map(cur); info.ids.forEach((id) => n.delete(id)); return n; });
      if (modelId && info.ids.includes(modelId)) {
        if (next && !info.moved) navigate(`${routes.model(next.id, projectId, tabFromUrl || 'general')}${search.toString() ? `?${search.toString()}` : ''}`, { replace: true });
        else navigate(listUrl(), { replace: true });
      }
      void list.refresh();
    } else if (info.changes) {
      list.patch(info.ids, info.changes);
      setChecked((cur) => { const n = new Map(cur); info.ids.forEach((id) => { const m = n.get(id); if (m) n.set(id, { ...m, ...info.changes }); }); return n; });
      if (modelId && info.ids.includes(modelId)) setRefreshKey((k) => k + 1);
    }
  }, [list, modelId, navigate, projectId, tabFromUrl, search, listUrl]);
  const actions = useModelActions({ onChanged });

  const selectedModels = useMemo(() => [...checked.values()], [checked]);
  const current = modelId ? list.models.find((m) => m.id === modelId) : undefined;
  const tableMode: 'table' | 'info' = modelId ? 'info' : 'table';
  const minimizedView = Boolean(modelId) && !maximized;
  const hasFilters = hasActiveFilters(state.filters);

  const setSort = (field: string, shift: boolean) => updateState((s) => {
    const existing = s.sort.find((x) => x.field === field);
    const next: SortMeta = { field, order: existing ? (existing.order === 1 ? -1 : 1) : 1 };
    if (shift) return { sort: [...s.sort.filter((x) => x.field !== field), next] };
    return { sort: [next] };
  });
  const setFilter = (id: string, value: string[], matchMode?: 'AND' | 'OR') => updateState((s) => {
    const filters: FilterState = { ...s.filters, [id]: { value, matchMode } };
    if (!value.length) delete filters[id];
    return { filters };
  });
  const clearFilters = () => { updateState({ filters: {} }); setSearchText(''); };

  const onCheck = (m: ModelRow, value: boolean, event: React.MouseEvent | React.KeyboardEvent) => {
    setChecked((cur) => {
      const n = new Map(cur);
      if (event.shiftKey && highlight) {
        const a = list.models.findIndex((x) => x.id === highlight);
        const b = list.models.findIndex((x) => x.id === m.id);
        if (a >= 0 && b >= 0) { list.models.slice(Math.min(a, b), Math.max(a, b) + 1).forEach((x) => (value ? n.set(x.id, x) : n.delete(x.id))); return n; }
      }
      if (value) n.set(m.id, m); else n.delete(m.id);
      return n;
    });
    setHighlight(m.id);
  };
  const onHeaderCheck = (value: boolean) => setChecked(() => (value ? new Map(list.models.map((m) => [m.id, m])) : new Map()));
  const onSelectAll = async (kind: 'all' | 'none' | 'filtered') => {
    if (kind === 'none') { setChecked(new Map()); return; }
    try {
      const all = await fetchAllMatching(query, kind === 'filtered');
      setChecked(new Map(all.map((m) => [m.id, m])));
    } catch (error) { toast('error', `Fetch models failed: ${errorMessage(error)}`); }
  };

  const moveSelection = (dir: 1 | -1) => {
    const idx = list.models.findIndex((m) => m.id === (modelId ?? highlight));
    const next = list.models[Math.max(0, Math.min(list.models.length - 1, idx + dir))];
    if (!next) return;
    if (modelId) openModel(next, true); else setHighlight(next.id);
  };

  const downloadScreen = () => {
    const columns = cols.filter((c) => c.id !== 'selected');
    const val = (m: ModelRow, id: string) => {
      switch (id) {
        case 'users': return m.user?.name ?? '';
        case 'project.name': return m.project?.name ?? '';
        case 'task.name': return m.task?.name ?? '';
        case 'ready': return m.ready ? 'Published' : 'Draft';
        case 'tags': return (m.tags ?? []).join(', ');
        case 'last_update': return formatDate(m.last_update);
        default: return id.startsWith('metadata.') ? m.metadata?.[id.split('.')[1]]?.value ?? '' : displayValue(m[id]);
      }
    };
    const esc = (v: string) => `"${v.replace(/"/g, '""')}"`;
    const csv = [columns.map((c) => esc(c.header)).join(','), ...list.models.map((m) => columns.map((c) => esc(val(m, c.id))).join(','))].join('\n');
    saveBlob(new Blob([csv], { type: 'text/csv' }), 'table-view.csv');
  };
  const downloadFull = async () => {
    try {
      await downloadFullTable(query, cols.filter((c) => c.id !== 'selected').map((c) => ({ field: c.id === 'users' ? 'user.name' : c.id, name: c.header })));
    } catch (error) { toast('error', errorMessage(error)); }
  };

  const onGutter = (event: React.MouseEvent) => {
    event.preventDefault();
    const parent = event.currentTarget.parentElement;
    if (!parent) return;
    const container = parent.getBoundingClientRect();
    const move = (e: MouseEvent) => {
      const pct = Math.max(1, Math.min(99, ((e.clientX - container.left) / container.width) * 100));
      setSplit(pct);
    };
    const up = () => { window.removeEventListener('mousemove', move); window.removeEventListener('mouseup', up); };
    window.addEventListener('mousemove', move);
    window.addEventListener('mouseup', up);
  };
  useEffect(() => { localStorage.setItem('clearml-react-models-split', String(split)); }, [split]);

  const ctxModels = ctx ? (checked.has(ctx.model.id) && checked.size > 1 ? selectedModels : [ctx.model]) : [];
  const footerVisible = (checked.size > 1) || showAll;
  const tableRef = useRef<HTMLDivElement>(null);

  return (
    <div className={`mdl-page${maximized ? ' maximized' : ''}${footerVisible ? ' with-footer' : ''}`} ref={tableRef}>
      {!maximized ? (
        <ModelsHeader
          archived={archived}
          minimized={minimizedView}
          tableMode={tableMode}
          noData={list.models.length === 0}
          search={searchText}
          hasFilters={hasFilters}
          auto={auto}
          state={state}
          cols={allCols}
          metadataKeys={metadataKeys}
          maxDownload={1000}
          onArchived={(v) => setSearch((p) => { const n = new URLSearchParams(p); if (v) n.set('archive', 'true'); else n.delete('archive'); return n; }, { replace: false })}
          onMode={(m) => { if (m === 'table') closePanel(); else { const target = list.models.find((x) => x.id === highlight) ?? list.models[0]; if (target) openModel(target); } }}
          onSearch={setSearchText}
          onClearFilters={clearFilters}
          onDownloadScreen={downloadScreen}
          onDownloadFull={() => void downloadFull()}
          onAuto={setAuto}
          onRefresh={() => { void list.refresh(false); setRefreshKey((k) => k + 1); }}
          onState={updateState}
        />
      ) : null}
      <div className="mdl-body" style={minimizedView ? { gridTemplateColumns: `${split}% 1px minmax(0, 1fr)` } : undefined}>
        {!maximized ? (
          <div className="mdl-body__left">
            <ModelsTable
              models={list.models}
              cols={cols}
              sort={state.sort}
              filters={state.filters}
              options={options}
              minimized={minimizedView}
              cardsCollapsed={state.cardsCollapsed}
              selectedId={modelId ?? highlight}
              checked={new Set(checkedIds)}
              noMore={list.noMore}
              loading={list.loading}
              hasFilters={hasFilters || Boolean(debounced)}
              contextId={ctx?.model.id}
              onRowClick={(m) => { if (minimizedView) openModel(m); else setHighlight(m.id); }}
              onRowDoubleClick={(m) => openModel(m)}
              onCheck={onCheck}
              onSelectAll={(k) => void onSelectAll(k)}
              onHeaderCheck={onHeaderCheck}
              onSort={setSort}
              onFilter={setFilter}
              onResize={(id, width) => updateState((s) => ({ widths: { ...s.widths, [id]: width } }))}
              onReorder={(from, to) => updateState((s) => {
                const rest = columnsOf(s).map((c) => c.id).filter((id) => id !== from);
                return { order: rest.toSpliced(rest.indexOf(to), 0, from) };
              })}
              onLoadMore={() => void list.loadMore()}
              onContext={(model, point) => setCtx({ model, anchor: point })}
              onRowMenu={(model, el) => setCtx({ model, anchor: el })}
              onClearFilters={clearFilters}
              onToggleCards={() => updateState((s) => ({ cardsCollapsed: !s.cardsCollapsed }))}
              onMoveSelection={moveSelection}
            />
          </div>
        ) : null}
        {minimizedView ? <div className="mdl-gutter" onMouseDown={onGutter} onDoubleClick={closePanel} role="separator" aria-orientation="vertical" /> : null}
        {modelId ? (
          <div className="mdl-body__right">
            <ModelDetailPage
              projectId={projectId}
              modelId={modelId}
              tab={tabFromUrl || 'general'}
              maximized={maximized}
              listModel={current}
              actions={actions}
              refreshKey={refreshKey}
              onChange={onChanged}
              onClose={closePanel}
            />
          </div>
        ) : null}
      </div>
      <ModelsFooter
        selected={selectedModels}
        visible={footerVisible}
        showAll={showAll}
        onShowAll={() => setShowAll((v) => !v)}
        onCompare={() => { navigate(routes.compareModels(projectId, selectedModels.map((m) => m.id))); }}
        actions={actions}
        projectId={projectId}
      />
      {ctx ? (
        <ModelMenu
          anchor={ctx.anchor}
          onClose={() => setCtx(null)}
          models={ctxModels}
          current={ctx.model}
          tableMode={!minimizedView}
          multiple={ctxModels.length > 1}
          actions={actions}
          projectId={projectId}
          onDetails={() => openModel(ctx.model)}
          align={ctx.anchor instanceof HTMLElement ? 'right' : 'left'}
        />
      ) : null}
      {actions.dialogs}
      <ToastHost />
    </div>
  );
}
