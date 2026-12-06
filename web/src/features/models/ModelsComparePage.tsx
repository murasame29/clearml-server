import { useEffect, useMemo, useRef, useState } from 'react';
import { Link, useNavigate, useParams } from 'react-router-dom';
import { useQuery } from '@tanstack/react-query';
import { api } from '../../lib/api';
import { routes } from '../../lib/routes';
import { Button, Modal, useDebouncedValue } from '../../components/ui';
import { fetchModelsByIds, formatModelDate, getProjectsList, fetchModels, type ModelRow } from './api';
import { PlotlyChart } from './ModelCharts';
import { CommonSearch, RefreshButton } from './ModelsHeader';
import { Checkbox, IdBadge, Icon, MenuItem, Popup, Spinner, TagList, ToastHost } from './widgets';
import './models.css';
import { fireAndForget, withFallback } from '../../lib/async';
import { isRecord } from '../../lib/json';
import { parsePlotJson, ChartTrace } from '../../lib/plotly';

const COLORS = ['#5aa3d6', '#e68a3c', '#5cb85c', '#c4547e', '#8c6bc8', '#c9b13b', '#2f9e9e', '#d9534f', '#7a8b99', '#9c7f5b'];
const TABS = [{ id: 'details', label: 'DETAILS' }, { id: 'network', label: 'NETWORK' }, { id: 'scalars', label: 'SCALARS' }, { id: 'plots', label: 'PLOTS' }];
const DETAILS_LIMIT = 10;

type Row = { path: string; section: string; key: string; value: string };
type Section = { name: string; rows: Row[] };

function buildSections(m: ModelRow): Section[] {
  const general: [string, string][] = [
    ['name', m.name], ['id', m.id], ['framework', m.framework ?? ''], ['status', m.ready ? 'Published' : 'Draft'], ['uri', m.uri ?? ''],
    ['created', formatModelDate(m.created)], ['last update', formatModelDate(m.last_update)], ['user', m.user?.name ?? ''],
    ['project', m.project?.name ?? ''], ['archived', m.system_tags?.includes('archived') ? 'Yes' : 'No'], ['description', m.comment ?? ''],
  ];
  const labels = Object.entries(m.labels ?? {}).map(([k, v]): [string, string] => [k, String(v)]);
  const metadata = Object.values(m.metadata ?? {}).map((x): [string, string] => [x.key, `${x.value} (${x.type})`]);
  const lineage: [string, string][] = [['created by', m.task?.name ?? ''], ['task id', m.task?.id ?? '']];
  const mk = (name: string, items: [string, string][]): Section => ({ name, rows: items.map(([key, value]) => ({ path: `${name}.${key}`, section: name, key, value })) });
  return [mk('general', general), mk('labels', labels), mk('metadata', metadata), mk('lineage', lineage)];
}

function designText(m: ModelRow) {
  const d = m.design;
  if (typeof d === 'string') return d;
  if (isRecord(d)) {
    const k = Object.keys(d).find((x) => d[x]) ?? Object.keys(d)[0];
    const value = k ? d[k] : undefined;
    return typeof value === 'string' ? value : JSON.stringify(d, null, 2);
  }
  return '';
}

function SelectModelsDialog({ selected, onClose, onApply }: { selected: string[]; onClose: () => void; onApply: (ids: string[]) => void }) {
  const [text, setText] = useState('');
  const debounced = useDebouncedValue(text, 250);
  const [models, setModels] = useState<ModelRow[]>([]);
  const [chosen, setChosen] = useState<Set<string>>(new Set(selected));
  useEffect(() => {
    fireAndForget(async () => { const r = await fetchModels({ projectId: '*', archived: false, search: debounced, sort: [{ field: 'last_update', order: -1 }], filters: {}, metadataKeys: [] }, null, 50); setModels(r.models); });
  }, [debounced]);
  const toggle = (id: string) => setChosen((cur) => { const n = new Set(cur); if (n.has(id)) n.delete(id); else n.add(id); return n; });
  return (
    <Modal title="SELECT MODELS TO COMPARE" iconClass="al-ico-compare" onClose={onClose} width={720}
      actions={<><Button variant="primary" disabled={chosen.size === 0} data-id="applyCompare" onClick={() => onApply([...chosen])}>APPLY ({chosen.size})</Button><Button variant="outlined" onClick={onClose}>CANCEL</Button></>}>
      <div className="mdl-select-models">
        <div className="mdl-filter-menu__search"><input autoFocus className="mdl-input" placeholder="Search for models" value={text} onChange={(e) => setText(e.target.value)} /><Icon name="al-ico-search" /></div>
        <div className="mdl-select-models__list">
          {models.map((m) => (
            <div key={m.id} className="mdl-select-models__row" onClick={() => toggle(m.id)}>
              <Checkbox checked={chosen.has(m.id)} onChange={() => toggle(m.id)} />
              <span className="model-name ellipsis" title={m.name}>{m.name}</span>
              <span className="muted ellipsis">{m.project?.name}</span>
              <span className="muted">{m.framework}</span>
            </div>
          ))}
        </div>
      </div>
    </Modal>
  );
}

function DetailsView({ models, hideIdentical, searchText, diffIndex, onDiffCount }: { models: ModelRow[]; hideIdentical: boolean; searchText: string; diffIndex: number; onDiffCount: (n: number) => void }) {
  const shown = useMemo(() => models.slice(0, DETAILS_LIMIT), [models]);
  const trees = useMemo(() => shown.map((m) => buildSections(m)), [shown]);
  const [collapsed, setCollapsed] = useState<Set<string>>(new Set());
  const allPaths = useMemo(() => {
    const map = new Map<string, { section: string; key: string }>();
    trees.forEach((t) => t.forEach((s) => s.rows.forEach((r) => { if (!map.has(r.path)) map.set(r.path, { section: s.name, key: r.key }); })));
    return map;
  }, [trees]);
  const valueOf = (i: number, path: string) => trees[i].flatMap((s) => s.rows).find((r) => r.path === path)?.value;
  const diffPaths = useMemo(() => {
    const valueAt = (tree: Section[] | undefined, path: string) => tree?.flatMap((s) => s.rows).find((r) => r.path === path)?.value;
    return [...allPaths.keys()].filter((p) => trees.some((tree) => valueAt(tree, p) !== valueAt(trees[0], p)));
  }, [allPaths, trees]);
  useEffect(() => onDiffCount(diffPaths.length), [diffPaths.length, onDiffCount]);
  const selectedPath = diffPaths[diffIndex];
  useEffect(() => { if (selectedPath) document.querySelector(`[data-path="${CSS.escape(selectedPath)}"]`)?.scrollIntoView({ block: 'center', behavior: 'smooth' }); }, [selectedPath]);
  const sections = ['general', 'labels', 'metadata', 'lineage'];
  const q = searchText.toLowerCase();
  return (
    <div className="mdl-cmp-cards">
      {shown.map((m, i) => (
        <div className="mdl-cmp-card" key={m.id}>
          <div className="mdl-cmp-card__header">
            <span className="mdl-cmp-dot" style={{ background: COLORS[i % COLORS.length] }} />
            <Link className="model-name ellipsis" to={routes.model(m.id, m.project?.id ?? '*')} target="_blank" title={m.name}>{m.name}</Link>
            <IdBadge id={m.id} />
            <TagList tags={m.tags} />
          </div>
          <div className="mdl-cmp-card__body">
            {sections.map((sec) => {
              const rows = [...allPaths.entries()].filter(([, v]) => v.section === sec);
              const visible = rows.filter(([p]) => !(hideIdentical && !diffPaths.includes(p)));
              if (!visible.length && sec !== 'general') return null;
              return (
                <div key={sec}>
                  <div className="mdl-cmp-section" onClick={() => setCollapsed((c) => { const n = new Set(c); if (n.has(sec)) n.delete(sec); else n.add(sec); return n; })}>
                    <Icon name="al-ico-ico-chevron-down" size="sm" className={collapsed.has(sec) ? 'rotate-right' : ''} /> {sec}
                  </div>
                  {collapsed.has(sec) ? null : visible.map(([path, { key }]) => {
                    const v = valueOf(i, path);
                    const diff = diffPaths.includes(path);
                    const found = q && `${key}${v ?? ''}`.toLowerCase().includes(q);
                    return (
                      <div key={path} data-path={path} className={`mdl-cmp-row${diff ? ' diff-row' : ' equal-row'}${v === undefined ? ' missing' : ''}${found ? ' found' : ''}${path === selectedPath ? ' selected-diff' : ''}`}>
                        <span className="key">{key}:</span> <span className="value" title={v}>{v ?? ''}</span>
                      </div>
                    );
                  })}
                </div>
              );
            })}
          </div>
        </div>
      ))}
    </div>
  );
}

function NetworkView({ models }: { models: ModelRow[] }) {
  const texts = models.map(designText);
  const baseLines = new Set(texts[0]?.split('\n') ?? []);
  return (
    <div className="mdl-cmp-cards">
      {models.map((m, i) => (
        <div className="mdl-cmp-card" key={m.id}>
          <div className="mdl-cmp-card__header"><span className="mdl-cmp-dot" style={{ background: COLORS[i % COLORS.length] }} /><span className="model-name ellipsis">{m.name}</span><IdBadge id={m.id} /></div>
          <pre className="mdl-cmp-design">{texts[i] ? texts[i].split('\n').map((line, n) => <div key={n} className={i > 0 && !baseLines.has(line) ? 'diff-line' : ''}>{line || ' '}</div>) : <div className="muted">No model configuration</div>}</pre>
        </div>
      ))}
    </div>
  );
}

type Scalars = Record<string, Record<string, { x: number[]; y: number[] }>>;
function ScalarsView({ models }: { models: ModelRow[] }) {
  const ids = models.map((m) => m.id);
  const [values, setValues] = useState(false);
  const query = useQuery({
    queryKey: ['cmp-model-scalars', ids],
    queryFn: async () => Promise.all(ids.map((id) => withFallback<Scalars>(api<Scalars>('events.scalar_metrics_iter_histogram', { task: id, key: 'iter', model_events: true }), {}))),
  });
  const data = useMemo(() => query.data ?? [], [query.data]);
  const keys = useMemo(() => {
    const set = new Map<string, Set<string>>();
    data.forEach((s) => Object.entries(s).forEach(([metric, vs]) => { const cur = set.get(metric) ?? new Set<string>(); Object.keys(vs).forEach((v) => cur.add(v)); set.set(metric, cur); }));
    return [...set.entries()].sort(([a], [b]) => a.localeCompare(b));
  }, [data]);
  if (query.isLoading) return <Spinner />;
  if (!keys.length) return <div className="mdl-no-data"><Icon name="al-ico-no-data-graph" size="lg" /><div>NO SCALAR DATA</div></div>;
  return (
    <div className="mdl-cmp-charts">
      <div className="mdl-charts__toolbar"><button className="mdl-icon-btn" title={values ? 'Graphs' : 'Metric values'} onClick={() => setValues((v) => !v)}><Icon name={values ? 'al-ico-charts-view' : 'al-ico-table-view'} /></button></div>
      {values ? (
        <table className="mdl-values-table">
          <thead><tr><th>METRIC</th><th>VARIANT</th>{models.map((m) => <th key={m.id}>{m.name}</th>)}</tr></thead>
          <tbody>{keys.flatMap(([metric, variants]) => [...variants].sort().map((variant) => (
            <tr key={`${metric}/${variant}`}><td>{metric}</td><td>{variant}</td>{data.map((s, i) => { const y = s[metric]?.[variant]?.y; return <td key={models[i].id}>{y?.length ? y[y.length - 1] : ''}</td>; })}</tr>
          )))}</tbody>
        </table>
      ) : keys.map(([metric, variants]) => [...variants].sort().map((variant) => (
        <div className="mdl-chart-card" key={`${metric}/${variant}`}>
          <div className="mdl-chart-card__title">{metric} / {variant}</div>
          <PlotlyChart height={320} layout={{ xaxis: { title: { text: 'Iterations' } } }} data={data.flatMap((s, i): ChartTrace[] => { const v = s[metric]?.[variant]; return v ? [{ x: v.x, y: v.y, type: 'scatter', mode: 'lines', name: models[i].name, line: { color: COLORS[i % COLORS.length], width: 1.5 } }] : []; })} />
        </div>
      )))}
    </div>
  );
}

type PlotEvent = { metric: string; variant: string; iter?: number; plot_str?: string };
function PlotsView({ models }: { models: ModelRow[] }) {
  const ids = models.map((m) => m.id);
  const query = useQuery({
    queryKey: ['cmp-model-plots', ids],
    queryFn: async () => Promise.all(ids.map(async (id) => (await withFallback(api<{ plots?: PlotEvent[] }>('events.get_task_plots', { task: id, model_events: true, iters: 1 }), {})).plots ?? [])),
  });
  const data = useMemo(() => query.data ?? [], [query.data]);
  const keys = useMemo(() => [...new Set(data.flatMap((p) => p.map((e) => `${e.metric}\u0000${e.variant}`)))].sort(), [data]);
  if (query.isLoading) return <Spinner />;
  if (!keys.length) return <div className="mdl-no-data"><Icon name="al-ico-no-data-graph" size="lg" /><div>NO PLOT DATA</div></div>;
  return (
    <div className="mdl-cmp-charts">
      {keys.map((key) => {
        const [metric, variant] = key.split('\u0000');
        return (
          <div className="mdl-chart-card" key={key}>
            <div className="mdl-chart-card__title">{metric} / {variant}</div>
            <div className="mdl-cmp-plot-row">
              {data.map((plots, i) => {
                const ev = plots.find((e) => e.metric === metric && e.variant === variant);
                const frame = parsePlotJson(ev?.plot_str) ?? { data: [], layout: {} };
                return <div key={models[i].id} className="mdl-cmp-plot"><div className="mdl-cmp-plot__name"><span className="mdl-cmp-dot" style={{ background: COLORS[i % COLORS.length] }} />{models[i].name}</div>{ev ? <PlotlyChart data={frame.data} layout={{ ...frame.layout, title: undefined }} height={300} /> : <div className="mdl-no-output centered"><span>No data</span></div>}</div>;
              })}
            </div>
          </div>
        );
      })}
    </div>
  );
}

/** Model comparison page: details, network, scalars and plots. */
export function ModelsComparePage() {
  const { projectId = '*', section = '', '*': splat = '' } = useParams<{ projectId: string; section: string; '*': string }>();
  const navigate = useNavigate();
  const idsFromUrl = useMemo(() => {
    const m = /ids=([^;/]*)/.exec(section);
    return m ? decodeURIComponent(m[1]).split(',').filter(Boolean) : [];
  }, [section]);
  const tabRaw = splat.split('/')[0];
  const tab = TABS.some((t) => t.id === tabRaw) ? tabRaw : tabRaw === 'models-details' ? 'details' : 'details';
  const [ids, setIds] = useState(idsFromUrl);
  useEffect(() => setIds(idsFromUrl), [idsFromUrl]);
  const [refreshKey, setRefreshKey] = useState(0);
  const [auto, setAuto] = useState(false);
  const [hideIdentical, setHideIdentical] = useState(false);
  const [searchText, setSearchText] = useState('');
  const [diffIndex, setDiffIndex] = useState(0);
  const [diffCount, setDiffCount] = useState(0);
  const [select, setSelect] = useState(false);
  const [menu, setMenu] = useState<HTMLElement | null>(null);
  const query = useQuery({ queryKey: ['cmp-models', ids, refreshKey], queryFn: () => fetchModelsByIds(ids), enabled: ids.length > 0 });
  const models = useMemo(() => query.data ?? [], [query.data]);
  useEffect(() => {
    if (!auto) return undefined;
    const t = window.setInterval(() => setRefreshKey((k) => k + 1), 10000);
    return () => window.clearInterval(t);
  }, [auto]);
  const go = (nextIds: string[], nextTab = tab) => { navigate(`${routes.compareModels(projectId, nextIds)}/${nextTab}`); };
  const prevProjects = useRef(false);
  useEffect(() => { if (!prevProjects.current) { prevProjects.current = true; fireAndForget(() => getProjectsList()); } }, []);
  return (
    <div className="mdl-page mdl-compare">
      <div className="mdl-cmp-tabs" role="tablist">
        {TABS.map((t) => <button key={t.id} role="tab" aria-selected={t.id === tab} className={t.id === tab ? 'active' : ''} data-id={`cmp-tab-${t.id}`} onClick={() => go(ids, t.id)}>{t.label}</button>)}
      </div>
      <div className="mdl-header">
        <div className="mdl-header__left">
          <div className="mdl-cmp-models-btn">
            <button className="mdl-pill-left" data-id="compareModelsButton" onClick={(e) => setMenu(e.currentTarget)}>MODELS{models.length ? ` (${models.length})` : ''}</button>
            <button className="mdl-pill-right" aria-label="Add models" data-id="addModels" onClick={() => setSelect(true)}><Icon name="al-ico-plus" /></button>
          </div>
          {tab === 'details' ? (
            <>
              <button className="mdl-icon-btn" title="Previous diff" data-id="previousDiffButton" onClick={() => setDiffIndex((i) => Math.max(0, i - 1))}><Icon name="al-ico-arrow-up" /></button>
              <button className="mdl-icon-btn" title="Next diff" data-id="nextDiffButton" onClick={() => setDiffIndex((i) => Math.min(Math.max(diffCount - 1, 0), i + 1))}><Icon name="al-ico-arrow-down" /></button>
              <label className="mdl-switch"><input type="checkbox" checked={hideIdentical} onChange={(e) => setHideIdentical(e.target.checked)} /><span className="track" /><span className="toggle-label">Hide Identical Fields</span></label>
            </>
          ) : null}
        </div>
        {tab === 'details' ? <div className="mdl-header__center"><CommonSearch value={searchText} onChange={setSearchText} /></div> : null}
        <div className="mdl-header__right"><RefreshButton auto={auto} onAuto={setAuto} onRefresh={() => setRefreshKey((k) => k + 1)} /></div>
      </div>
      <div className="mdl-cmp-body">
        {ids.length === 0 ? <div className="mdl-no-output centered"><span>No models selected. Use the + button to choose models to compare.</span></div> : query.isLoading ? <Spinner /> : tab === 'details' ? <DetailsView models={models} hideIdentical={hideIdentical} searchText={searchText} diffIndex={diffIndex} onDiffCount={setDiffCount} /> : tab === 'network' ? <NetworkView models={models} /> : tab === 'scalars' ? <ScalarsView models={models} /> : <PlotsView models={models} />}
      </div>
      <Popup anchor={menu} onClose={() => setMenu(null)} className="mdl-ctx">
        {models.map((m, i) => (
          <MenuItem key={m.id} onClick={() => { setMenu(null); if (models.length > 1) go(ids.filter((id) => id !== m.id)); }} trailing={<Icon name="al-ico-dialog-x" size="sm" />}>
            <span className="mdl-cmp-dot" style={{ background: COLORS[i % COLORS.length] }} /> {m.name}
          </MenuItem>
        ))}
      </Popup>
      {select ? <SelectModelsDialog selected={ids} onClose={() => setSelect(false)} onApply={(next) => { setSelect(false); go(next); }} /> : null}
      <ToastHost />
    </div>
  );
}
