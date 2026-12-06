import { lazy, Suspense, useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { createPortal } from 'react-dom';
import { Link, Navigate, useLocation, useNavigate } from 'react-router-dom';
import { routes } from '../../lib/routes';
import { AddTasksDialog } from './AddTasksDialog';
import { CompareContext, compareUrl, parseCompareUrl, type CompareCtx } from './context';
import { useLegendTasks, type LegendTask } from './data';
import { DetailsView, ParamsView } from './TreeViews';
import { Dropdown, EmptyOutput, Icon, IconButton, Toggle, showToast, useClickOutside } from './parts';
import { getCompareState, setCompareState, useCompareState } from './store';
import { taskColor, taskColorKey } from './colors';
import { ColorPicker } from './ColorPicker';
import { hexToRgb, rgbaToHex, useColorPreferences } from './colorPrefs';
import './compare.css';
import {  } from '../../lib/dom';

const ScalarValues = lazy(() => import('./ScalarValues'));
const ScalarGraphs = lazy(() => import('./ScalarGraphs'));
const PlotsView = lazy(() => import('./PlotsView'));
const HyperParamsGraph = lazy(() => import('./HyperParamsGraph'));
const DebugImagesView = lazy(() => import('./DebugImagesView'));

const TABS = [
  { label: 'DETAILS', page: 'details', to: 'details' },
  { label: 'HYPERPARAMETERS', page: 'hyper-params', to: 'hyper-params' },
  { label: 'SCALARS', page: 'scalars', to: 'scalars' },
  { label: 'PLOTS', page: 'metrics-plots', to: 'metrics-plots' },
  { label: 'DEBUG SAMPLES', page: 'debug-images', to: 'debug-images' },
];

const pageOf = (view: string) => view.split('/')[0];

function normalizeView(view: string): string | null {
  if (view === '' || view === 'details') return 'details';
  if (view === 'metrics-values') return 'scalars/values';
  if (view === 'metrics-charts') return 'scalars/graph';
  if (view === 'network') return 'hyper-params/values';
  const state = getCompareState();
  if (view === 'hyper-params') return `hyper-params/${state.viewMode['hyper-params']}`;
  if (view === 'scalars') return `scalars/${state.viewMode.scalars}`;
  const known = ['hyper-params/values', 'hyper-params/graph', 'hyper-params/scatter', 'scalars/values', 'scalars/max-values', 'scalars/min-values', 'scalars/graph', 'metrics-plots', 'debug-images'];
  return known.includes(view) ? view : null;
}

function useHeaderNode(selector: string): HTMLElement | null {
  const [node, setNode] = useState<HTMLElement | null>(null);
  useEffect(() => {
    const pending = { frame: 0 };
    const find = () => {
      const element = document.querySelector<HTMLElement>(selector);
      if (element) setNode(element);
      else pending.frame = window.requestAnimationFrame(find);
    };
    find();
    return () => window.cancelAnimationFrame(pending.frame);
  }, [selector]);
  return node;
}

function HeaderPortals({ projectId, ids, view }: { projectId: string; ids: string[]; view: string }) {
  const tabs = useHeaderNode('.sm-header .header-container > :nth-child(2)');
  useEffect(() => {
    document.documentElement.classList.add('compare-active');
    return () => document.documentElement.classList.remove('compare-active');
  }, []);
  const page = pageOf(view);
  return (
    <>
      {tabs ? createPortal(
        <nav className="cmp-header-tabs" aria-label="Compare sections">
          {TABS.map((tab) => (
            <Link key={tab.page} to={compareUrl(projectId, ids, tab.to)} className={`cmp-header-tab${page === tab.page || (tab.page === 'details' && page === 'details') ? ' active' : ''}`} data-id={tab.to}>
              <span>{tab.label}</span>
            </Link>
          ))}
        </nav>,
        tabs,
      ) : null}
    </>
  );
}

function RefreshButton({ onRefresh, auto, setAuto }: { onRefresh: () => void; auto: boolean; setAuto: (value: boolean) => void }) {
  const [menu, setMenu] = useState(false);
  const [rotate, setRotate] = useState(false);
  const timer = useRef<number>(undefined);
  const ref = useClickOutside<HTMLDivElement>(menu, () => setMenu(false));
  const refresh = () => {
    onRefresh();
    setRotate(true);
    window.setTimeout(() => setRotate(false), 1000);
  };
  return (
    <div
      className={`cmp-refresh${menu ? ' show-menu' : ''}`}
      ref={ref}
      onMouseEnter={() => { window.clearTimeout(timer.current); timer.current = window.setTimeout(() => setMenu(true), 300); }}
      onMouseLeave={() => { window.clearTimeout(timer.current); timer.current = window.setTimeout(() => setMenu(false), 500); }}
    >
      <button type="button" className="cmp-icon-button refresh" data-id="Auto Refresh" onClick={refresh}>
        <span className={`arrows${rotate ? ' rotate' : ''}`}>
          <svg width="24" height="24" viewBox="0 0 24 24"><path className="path_arrows" d="M13.79,19.79l1.61,1.61c-1.06.38-2.2.6-3.4.6-5.52,0-10-4.48-10-10,0-1.97.58-3.8,1.56-5.35l-.93-.93c-.27-.27-.08-.72.3-.72h3.64c.23,0,.42.19.42.42v3.64c0,.38-.46.57-.72.3l-1.25-1.25c-.65,1.15-1.02,2.48-1.02,3.89,0,4.41,3.59,8,8,8,.62,0,1.21-.08,1.79-.21ZM20.03,17.94c1.23-1.66,1.97-3.71,1.97-5.94,0-5.52-4.48-10-10-10-1.19,0-2.33.22-3.4.6l1.61,1.61c.58-.13,1.17-.21,1.79-.21,4.41,0,8,3.59,8,8,0,1.67-.52,3.22-1.4,4.51l-.87-.87c-.27-.27-.72-.08-.72.3v3.64c0,.23.19.42.42.42h3.64c.38,0,.57-.46.3-.72l-1.34-1.34Z" /></svg>
        </span>
        <span className="play">
          <svg width="24" height="24" viewBox="0 0 24 24">
            {auto ? <path className="path_play" d="M14.89,12.29l-3.99,3.05c-.33.26-.9.07-.9-.29v-6.09c0-.36.57-.54.9-.29l3.99,3.05c.15.14.15.44,0,.57Z" /> : <path className="path_play" d="M15,10v4c0,.55-.45,1-1,1s-1-.45-1-1v-4c0-.55.45-1,1-1s1,.45,1,1ZM10,9c-.55,0-1,.45-1,1v4c0,.55.45,1,1,1s1-.45,1-1v-4c0-.55-.45-1-1-1Z" />}
          </svg>
        </span>
      </button>
      {menu ? (
        <>
          <div className="tooltip-container">
            <Toggle checked={auto} onChange={setAuto} label={<span className={`toggle-label${auto ? ' enabled' : ''}`}>AUTO REFRESH</span>} />
            <div className="dot">•</div>
            <button type="button" className="cmp-text-button" onClick={refresh} data-id="refreshButton">REFRESH</button>
          </div>
          <div className="tip" />
        </>
      ) : null}
    </div>
  );
}

const SCALAR_VIEWS = [
  { value: 'values', label: 'Last Values', icon: 'description' },
  { value: 'min-values', label: 'Min Values', icon: 'description' },
  { value: 'max-values', label: 'Max Values', icon: 'description' },
  { value: 'graph', label: 'Graph', icon: 'charts-view' },
];
const HYPER_VIEWS = [
  { value: 'values', label: 'Values', icon: 'description' },
  { value: 'graph', label: 'Parallel Coordinates', icon: 'charts-view' },
  { value: 'scatter', label: 'Scatter Plot', icon: 'scatter-view' },
];

function Toolbar({ ctx, onAdd, autoRefresh, setAutoRefresh, onRefresh, onExport, onSlot }: { ctx: CompareCtx; onAdd: () => void; autoRefresh: boolean; setAutoRefresh: (value: boolean) => void; onRefresh: () => void; onExport: () => void; onSlot: (name: 'nextDiff' | 'searchDiff', element: HTMLElement | null) => void }) {
  const navigate = useNavigate();
  const state = useCompareState();
  const [page, mode] = ctx.view.split('/');
  const hasMode = page === 'hyper-params' || page === 'scalars';
  const options = page === 'scalars' ? SCALAR_VIEWS : HYPER_VIEWS;
  const current = options.find((option) => option.value === (page === 'scalars' && mode === 'values' ? 'values' : mode)) ?? options[0];
  const showHide = ['details', 'hyper-params'].includes(page);
  const graphMode = mode === 'graph' || mode === 'scatter';
  return (
    <div className="cmp-toolbar header-container">
      <div className="actions-container">
        <span className="d-flex">
          <button type="button" className={`add-experiment${state.showLegend ? ' rotated' : ''}`} data-id="entity" onClick={() => setCompareState({ showLegend: !state.showLegend })}>
            <span>TASKS</span>
            <Icon name="dropdown-arrow" size="sm" />
          </button>
          <button type="button" className="add-experiment plus icon-only" title="Add/Remove tasks to comparison" onClick={onAdd}>
            <Icon name="add" className="add-icon" />
          </button>
        </span>
        {hasMode ? (
          <Dropdown
            className="view-mode-select"
            value={current.value}
            options={options}
            onChange={(value) => {
              setCompareState({ viewMode: { ...state.viewMode, [page]: value } });
              navigate(compareUrl(ctx.projectId, ctx.ids, `${page}/${value}`));
            }}
            trigger={<><Icon name={current.icon} className="me-2" /><span>{current.label}</span></>}
          />
        ) : null}
        <div id="nextDiff" className="next-diff" ref={(element) => onSlot('nextDiff', element)} />
        {showHide ? <Toggle checked={state.hideIdentical} onChange={(value) => setCompareState({ hideIdentical: value })} label={`Hide Identical ${graphMode ? 'Parameters' : 'Fields'}`} /> : null}
        {page === 'scalars' && mode !== 'graph' ? <Toggle checked={state.showExtremes} onChange={(value) => setCompareState({ showExtremes: value })} label="Show row extremes" /> : null}
      </div>
      <div id="searchDiff" ref={(element) => onSlot('searchDiff', element)} />
      <div className="settings gap-3">
        {page === 'scalars' && mode !== 'graph' ? <IconButton icon="download" title="Export to CSV" onClick={onExport} /> : null}
        <RefreshButton onRefresh={onRefresh} auto={autoRefresh} setAuto={setAutoRefresh} />
      </div>
    </div>
  );
}

function Legend({ ctx, onRemove }: { ctx: CompareCtx; onRemove: (id: string) => void }) {
  const state = useCompareState();
  const [menu, setMenu] = useState<{ task: LegendTask; x: number; y: number } | null>(null);
  const [picker, setPicker] = useState<{ task: LegendTask; x: number; y: number } | null>(null);
  const ref = useClickOutside<HTMLDivElement>(Boolean(menu), () => setMenu(null));
  const duplicates = useMemo(() => {
    const counts: Record<string, number> = {};
    ctx.legend.forEach((task) => { counts[task.name] = (counts[task.name] ?? 0) + 1; });
    return counts;
  }, [ctx.legend]);
  return (
    <>
      <div className={`global-legend-container${state.showLegend ? ' show' : ''}`} data-id="globalLegendContainer">
        <div className="global-legend">
          {ctx.legend.length === 0 ? <span className="d-flex align-items-center">No task selected</span> : null}
          {ctx.legend.map((task) => (
            <div key={task.id} className="legend-experiment" data-id="experimentLegend" onMouseEnter={() => ctx.setHighlighted(task.id)} onMouseLeave={() => ctx.setHighlighted(null)}>
              <span className="experiment-color" style={{ backgroundColor: ctx.colors[task.id] }} data-id="experimentLegendColor" onClick={(event) => { const rect = event.currentTarget.getBoundingClientRect(); setPicker({ task, x: rect.left, y: rect.top }); }} />
              <span className="experiment-name">
                <Link className="experiment-name-button ellipsis" to={`${routes.task(task.id, task.project?.id ?? '*')}${task.system_tags?.includes('archived') ? '?archive=true' : ''}`} title={duplicates[task.name] > 1 ? `${task.name} - ${task.id}` : 'View task'}>{task.name}</Link>
              </span>
              <IconButton icon="bars-menu" small data-id="closeLegend" onClick={(event) => { const rect = event.currentTarget.getBoundingClientRect(); setMenu({ task, x: rect.left, y: rect.bottom + 4 }); }} />
            </div>
          ))}
        </div>
        <IconButton icon="dialog-x" data-id="closeLegend" onClick={() => setCompareState({ showLegend: false })} />
      </div>
      {picker ? (
        <ColorPicker
          key={picker.task.id}
          top={picker.y}
          left={picker.x}
          color={ctx.colors[picker.task.id]}
          onChange={(hex) => ctx.previewColor(picker.task.id, hex)}
          onClose={() => { ctx.previewColor(picker.task.id, null); setPicker(null); }}
          onApply={(hex) => { void ctx.saveColor(taskColorKey(picker.task), hexToRgb(hex)); ctx.previewColor(picker.task.id, null); setPicker(null); }}
        />
      ) : null}
      {menu ? (
        <div className="cmp-menu" style={{ left: menu.x, top: menu.y }} ref={ref}>
          <button type="button" data-id="editColor" onClick={() => { setPicker({ task: menu.task, x: menu.x, y: menu.y }); setMenu(null); }}><Icon name="palette" />Edit Color</button>
          <button type="button" onClick={() => { window.open(`${routes.task(menu.task.id, menu.task.project?.id ?? '*')}`, '_blank'); setMenu(null); }}><Icon name="details" />View task in new tab</button>
          {ctx.legend.length > 1 ? (
            <>
              <hr />
              <button type="button" onClick={() => { onRemove(menu.task.id); setMenu(null); }}><Icon name="minus" />Remove from comparison</button>
            </>
          ) : null}
        </div>
      ) : null}
    </>
  );
}

/** Task comparison page with details, parameters, scalars, plots and debug images. */
export function ComparePage() {
  const location = useLocation();
  const navigate = useNavigate();
  const parsed = parseCompareUrl(location.pathname);
  const [tick, setTick] = useState(0);
  const [auto, setAuto] = useState(false);
  const [adding, setAdding] = useState(false);
  const [highlighted, setHighlighted] = useState<string | null>(null);
  const [slots, setSlots] = useState<CompareCtx['slots']>({ nextDiff: null, searchDiff: null });
  const exportRef = useRef<(() => void) | null>(null);
  const onSlot = useCallback((name: 'nextDiff' | 'searchDiff', element: HTMLElement | null) => {
    if (element) setSlots((state) => (state[name] === element ? state : { ...state, [name]: element }));
  }, []);

  const projectId = parsed?.projectId ?? '*';
  // Keyed by the joined ids so a new URL with the same tasks keeps the same array.
  const idsKey = parsed?.ids.join(',') ?? '';
  const ids = useMemo(() => (idsKey ? idsKey.split(',') : []), [idsKey]);
  const view = normalizeView(parsed?.view ?? '');
  const { prefs, saveColor } = useColorPreferences();
  const [preview, setPreview] = useState<Record<string, string>>({});
  const previewColor = useCallback((id: string, hex: string | null) => setPreview((state) => {
    const next = { ...state };
    if (hex) next[id] = hex; else delete next[id];
    return next;
  }), []);
  const legendQuery = useLegendTasks(ids, tick);
  const legend = useMemo(() => legendQuery.data ?? [], [legendQuery.data]);

  useEffect(() => {
    if (!auto) return undefined;
    const timer = window.setInterval(() => setTick((value) => value + 1), 10000);
    return () => window.clearInterval(timer);
  }, [auto]);

  const setIds = useCallback((next: string[]) => {
    navigate(compareUrl(projectId, next, view ?? 'details'));
  }, [navigate, projectId, view]);

  const ctx: CompareCtx = useMemo(() => {
    const colors: Record<string, string> = {};
    const names: Record<string, string> = {};
    const counts: Record<string, number> = {};
    legend.forEach((task) => { counts[task.name] = (counts[task.name] ?? 0) + 1; });
    legend.forEach((task) => {
      colors[task.id] = preview[task.id] ?? (prefs[taskColorKey(task)] ? rgbaToHex(prefs[taskColorKey(task)]) : taskColor(taskColorKey(task)));
      names[task.id] = counts[task.name] > 1 ? `${task.name}.${task.id.slice(0, 6)}` : task.name;
    });
    return { projectId, ids, view: view ?? 'details', tick, legend, colors, names, highlighted, setHighlighted, setIds, slots, previewColor, saveColor };
  }, [projectId, ids, view, tick, legend, highlighted, setIds, slots, prefs, preview, previewColor, saveColor]);

  if (!parsed) return <div className="empty-state"><h3>{location.pathname.includes('compare-models') ? 'Compare models' : 'Not found'}</h3></div>;
  if (ids.length === 0) return <Navigate to={routes.tasks(projectId)} replace />;
  if (view === null) return <Navigate to={compareUrl(projectId, ids, 'details')} replace />;
  if (view !== parsed.view) return <Navigate to={compareUrl(projectId, ids, view)} replace />;

  const page = pageOf(view);
  const mode = view.split('/')[1];
  const valuesMode = mode === 'min-values' || mode === 'max-values' ? mode : 'values';
  const body = page === 'details' ? <DetailsView />
    : page === 'hyper-params' ? (mode === 'values' ? <ParamsView /> : <HyperParamsGraph scatter={mode === 'scatter'} />)
      : page === 'scalars' ? (mode === 'graph' ? <ScalarGraphs /> : <ScalarValues mode={valuesMode} registerExport={(fn) => { exportRef.current = fn; }} />)
        : page === 'metrics-plots' ? <PlotsView /> : <DebugImagesView />;

  return (
    <CompareContext.Provider value={ctx}>
      <div className="experiment-compare-container light-theme">
        <HeaderPortals projectId={projectId} ids={ids} view={view} />
        <Toolbar
          ctx={ctx}
          onAdd={() => setAdding(true)}
          autoRefresh={auto}
          setAutoRefresh={setAuto}
          onSlot={onSlot}
          onRefresh={() => setTick((value) => value + 1)}
          onExport={() => { if (exportRef.current) exportRef.current(); else showToast('Nothing to export'); }}
        />
        <div className="experiment-compare-body">
          <Legend ctx={ctx} onRemove={(id) => setIds(ids.filter((value) => value !== id))} />
          <Suspense fallback={<EmptyOutput icon="no-data-table" title="LOADING" />}>{body}</Suspense>
        </div>
        {adding ? <AddTasksDialog projectId={projectId} selected={ids} onClose={() => setAdding(false)} onApply={(next) => { setAdding(false); setIds(next); }} /> : null}
      </div>
    </CompareContext.Provider>
  );
}
