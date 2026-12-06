import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import Plotly from 'plotly.js-dist-min';
import type { Data } from 'plotly.js-dist-min';
import { useCompare } from './context';
import { useMetricTasks, type MetricTask } from './data';
import type { ParcoordsDimension, ParcoordsTrace } from '../../lib/plotly';
import { EmptyOutput, Icon, IconButton, showToast, useClickOutside } from './parts';
import { PlotlyChart } from './PlotlyChart';
import { setCompareState, useCompareState, type MetricSel, type ValueType } from './store';

const FIELDS = ['last_metrics', 'name', 'last_iteration', 'hyperparams'];
const SEP = '\u001f';
const VALUE_TYPES: ValueType[] = ['value', 'min_value', 'max_value'];
const VALUE_LABEL: Record<ValueType, string> = { value: '', min_value: '(Min)', max_value: '(Max)' };

type MetricOption = { metric: string; variant: string; path: string };
type ParamOption = { section: string; name: string; diff: boolean };

const encodeParam = (section: string, name: string) => `${section}${SEP}${name}`;
const decodeParam = (key: string) => { const [section, ...rest] = key.split(SEP); return { section, name: rest.join(SEP) }; };
const paramLabel = (key: string) => { const { section, name } = decodeParam(key); return `${section}.${name}`; };

function metricOptions(tasks: MetricTask[]): MetricOption[] {
  const seen = new Map<string, MetricOption>();
  tasks.forEach((task) => Object.entries(task.last_metrics ?? {}).forEach(([metricHash, variants]) => Object.entries(variants).forEach(([variantHash, entry]) => {
    const path = `${metricHash}.${variantHash}`;
    if (!seen.has(path)) seen.set(path, { metric: entry.metric, variant: entry.variant, path });
  })));
  return Array.from(seen.values()).sort((a, b) => a.metric.toLowerCase().localeCompare(b.metric.toLowerCase()) || a.variant.localeCompare(b.variant));
}

function paramOptions(tasks: MetricTask[]): ParamOption[] {
  const values: Record<string, Record<string, string[]>> = {};
  tasks.forEach((task) => Object.values(task.hyperparams ?? {}).forEach((section) => Object.values(section).forEach((param) => {
    values[param.section] = values[param.section] ?? {};
    values[param.section][param.name] = [...(values[param.section][param.name] ?? []), param.value];
  })));
  return Object.entries(values).flatMap(([section, params]) => Object.entries(params).map(([name, list]) => ({
    section, name, diff: list.every((value) => value !== '') && (tasks.length !== list.length || list.some((value) => value !== list[0])),
  }))).sort((a, b) => a.section.localeCompare(b.section) || a.name.localeCompare(b.name));
}

const valueOf = (task: MetricTask, path: string, valueType: ValueType): number | undefined => {
  const [metricHash, variantHash] = path.split('.');
  return task.last_metrics?.[metricHash]?.[variantHash]?.[valueType];
};

function Popover({ trigger, children, className = '' }: { trigger: (toggle: () => void) => React.ReactNode; children: (close: () => void) => React.ReactNode; className?: string }) {
  const [open, setOpen] = useState(false);
  const close = useCallback(() => setOpen(false), []);
  const ref = useClickOutside<HTMLDivElement>(open, close);
  useEffect(() => {
    if (!open) return undefined;
    const onKey = (event: KeyboardEvent) => { if (event.key === 'Escape') close(); };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  }, [open, close]);
  return (
    <div className={`cmp-popover ${className}`} ref={ref}>
      {trigger(() => setOpen((state) => !state))}
      {open ? <div className="cmp-popover__panel">{children(close)}</div> : null}
    </div>
  );
}

function MetricSelector({ title, options, selected, multi, skipValueType, onChange, like }: {
  title: string; options: MetricOption[]; selected: MetricSel[]; multi: boolean; skipValueType: boolean; onChange: (next: MetricSel[]) => void; like?: string;
}) {
  const [search, setSearch] = useState('');
  const [valueType, setValueType] = useState<ValueType>('value');
  const grouped = useMemo(() => {
    const needle = search.toLowerCase();
    const out: Record<string, MetricOption[]> = {};
    options.filter((option) => option.metric.toLowerCase().includes(needle) || option.variant.toLowerCase().includes(needle)).forEach((option) => { out[option.metric] = [...(out[option.metric] ?? []), option]; });
    return out;
  }, [options, search]);
  const isSelected = (option: MetricOption, type: ValueType) => selected.some((item) => item.path === option.path && (skipValueType || item.valueType === type));
  const toggle = (option: MetricOption) => {
    const type = skipValueType ? 'value' : valueType;
    const entry: MetricSel = { metric: option.metric, variant: option.variant, path: option.path, valueType: type };
    if (!multi) onChange([entry]);
    else if (isSelected(option, type)) onChange(selected.filter((item) => !(item.path === option.path && (skipValueType || item.valueType === type))));
    else onChange([...selected, entry]);
  };
  const menu = (close: () => void) => (
    <div className="metric-menu">
      <div className="search"><input autoFocus placeholder="Search" value={search} onChange={(event) => setSearch(event.target.value)} /><Icon name="search" /></div>
      {!skipValueType ? (
        <div className="value-types">
          {VALUE_TYPES.map((type) => (
            <label key={type}><input type="radio" checked={valueType === type} onChange={() => setValueType(type)} />{type === 'value' ? 'Last' : type === 'min_value' ? 'Min' : 'Max'}</label>
          ))}
        </div>
      ) : null}
      <div className="list">
        {Object.entries(grouped).map(([metric, items]) => (
          <div key={metric}>
            <div className="group-title">{metric}</div>
            {items.map((option) => (
              <div key={option.path} className={`item${isSelected(option, valueType) ? ' selected' : ''}`} onClick={() => { toggle(option); if (!multi) close(); }}>
                {multi ? <input type="checkbox" readOnly checked={isSelected(option, valueType)} /> : null}
                <span className="ellipsis">{option.variant}</span>
              </div>
            ))}
          </div>
        ))}
        {Object.keys(grouped).length === 0 ? <div className="item empty">No metrics</div> : null}
      </div>
      <div className="footer"><button type="button" className="cmp-text-button" onClick={() => { onChange([]); close(); }}>CLEAR SELECTION</button></div>
    </div>
  );
  if (multi) {
    return (
      <>
        <Popover className="selector" trigger={(toggleMenu) => (
          <div className="title-container" onClick={toggleMenu}><span className="param-selector-title pointer">{title}</span><i className="al-icon al-ico-dropdown-arrow" /></div>
        )}>{menu}</Popover>
        {selected.length > 0 ? selected.map((item) => (
          <div key={item.path + item.valueType} className="multi-selected-parameter" title={`${item.metric} / ${item.variant} ${VALUE_LABEL[item.valueType]}`}>
            <span className="multi-selected-parameter-name ellipsis">{item.metric} / {item.variant} {VALUE_LABEL[item.valueType]}</span>
            <i className="al-icon sm al-ico-dialog-x pointer" onClick={() => onChange(selected.filter((entry) => !(entry.path === item.path && entry.valueType === item.valueType)))} />
          </div>
        )) : <div className="no-data">No metrics selected</div>}
      </>
    );
  }
  return (
    <Popover className="selector" trigger={(toggleMenu) => (
      <div className="like-select pointer" onClick={toggleMenu}>
        <span className="selected-parameter ellipsis">{selected[0] ? `${selected[0].metric} / ${selected[0].variant} ${VALUE_LABEL[selected[0].valueType]}` : (like ?? 'Select Metric')}</span>
        <i className="al-icon al-ico-dropdown-arrow" />
      </div>
    )}>{menu}</Popover>
  );
}

function ParamSelector({ title, options, selected, single, hideIdentical, onChange }: { title: string; options: ParamOption[]; selected: string[]; single: boolean; hideIdentical: boolean; onChange: (next: string[]) => void }) {
  const [search, setSearch] = useState('');
  const sections = useMemo(() => {
    const needle = search.toLowerCase();
    const out: Record<string, ParamOption[]> = {};
    options.filter((option) => (!hideIdentical || option.diff) && `${option.section}.${option.name}`.toLowerCase().includes(needle)).forEach((option) => { out[option.section] = [...(out[option.section] ?? []), option]; });
    return out;
  }, [options, search, hideIdentical]);
  const toggle = (key: string, close: () => void) => {
    if (single) { onChange([key]); close(); return; }
    if (selected.includes(key)) onChange(selected.filter((item) => item !== key));
    else if (selected.length >= 50) showToast('You can select up to 50 parameters');
    else onChange([...selected, key]);
  };
  const menu = (close: () => void) => (
    <div className="metric-menu">
      <div className="search"><input autoFocus placeholder="Search" value={search} onChange={(event) => setSearch(event.target.value)} /><Icon name="search" /></div>
      <div className="list">
        {Object.entries(sections).map(([section, items]) => (
          <div key={section}>
            <div className="group-title">{section}</div>
            {items.map((option) => {
              const key = encodeParam(option.section, option.name);
              return (
                <div key={key} className={`item${selected.includes(key) ? ' selected' : ''}`} onClick={() => toggle(key, close)}>
                  {single ? null : <input type="checkbox" readOnly checked={selected.includes(key)} />}
                  <span className="ellipsis">{option.name}</span>
                </div>
              );
            })}
          </div>
        ))}
        {Object.keys(sections).length === 0 ? <div className="item empty">No parameters</div> : null}
      </div>
      <div className="footer"><button type="button" className="cmp-text-button" onClick={() => { onChange([]); close(); }}>CLEAR SELECTION</button></div>
    </div>
  );
  if (single) {
    return (
      <Popover className="selector" trigger={(toggleMenu) => (
        <div className="like-select pointer" onClick={toggleMenu}><span className="selected-parameter ellipsis">{selected[0] ? paramLabel(selected[0]) : 'Select Parameter'}</span><i className="al-icon al-ico-dropdown-arrow" /></div>
      )}>{menu}</Popover>
    );
  }
  return (
    <>
      <Popover className="selector" trigger={(toggleMenu) => (
        <div className="title-container" onClick={toggleMenu}><span className="param-selector-title pointer">{title}</span><i className="al-icon al-ico-dropdown-arrow" /></div>
      )}>{menu}</Popover>
      {selected.length > 0 ? (
        <div className="selected-parameters">
          {selected.map((key) => (
            <div key={key} className="selected-parameter"><span className="ellipsis parameter-name" title={paramLabel(key)}>{paramLabel(key)}</span><i className="al-icon sm al-ico-dialog-x pointer" onClick={() => onChange(selected.filter((item) => item !== key))} /></div>
          ))}
        </div>
      ) : <div className="no-data">No parameters selected</div>}
    </>
  );
}

const hyperValue = (task: MetricTask, key: string): string | undefined => {
  const { section, name } = decodeParam(key);
  return task.hyperparams?.[section]?.[name]?.value;
};

const dimensionLabel = (dimension: unknown): string => (typeof dimension === 'object' && dimension !== null && 'label' in dimension && typeof dimension.label === 'string' ? dimension.label : '');

const naturalCompare = (a: string, b: string) => {
  const fa = parseFloat(a);
  const fb = parseFloat(b);
  if (!Number.isNaN(fa) && !Number.isNaN(fb)) return fa - fb;
  return new Intl.Collator(undefined, { numeric: true, sensitivity: 'base' }).compare(a, b);
};

function ParallelGraph({ tasks, metrics, params, colors, names }: { tasks: MetricTask[]; metrics: MetricSel[]; params: string[]; colors: Record<string, string>; names: Record<string, string> }) {
  const [hidden, setHidden] = useState<string[]>([]);
  const [hover, setHover] = useState<string | null>(null);
  const [maximized, setMaximized] = useState(false);
  const ref = useRef<HTMLDivElement>(null);
  const order = useRef<string[] | null>(null);

  const visible = useMemo(() => tasks.filter((task) => (hover ? task.id === hover : !hidden.includes(task.id))), [tasks, hidden, hover]);
  const trace = useMemo(() => {
    if (visible.length === 0) return null;
    const paramDimensions = params.map((key): ParcoordsDimension => {
      const all = tasks.map((task) => hyperValue(task, key));
      const present = all.filter((value): value is string => value !== undefined && value !== '');
      const sorted = Array.from(new Set(present)).sort(naturalCompare);
      const ticktext = all.length > present.length ? ['N/A', ...sorted] : sorted;
      const lookup = Object.fromEntries(ticktext.map((text, index) => [text, index]));
      return {
        label: paramLabel(key), ticktext, tickvals: ticktext.map((_, index) => index),
        values: visible.map((task) => { const value = hyperValue(task, key); return lookup[value === undefined || value === '' ? 'N/A' : value]; }),
        range: [0, Math.max(0, ticktext.length - 1)],
      };
    });
    const metricDimensions = metrics.map((metric): ParcoordsDimension => {
      const all = tasks.map((task) => valueOf(task, metric.path, metric.valueType));
      const present = all.filter((value): value is number => value !== undefined);
      const max = present.length ? Math.max(...present) : 0;
      const min = present.length ? Math.min(...present) : 0;
      const na = present.length === 0 ? 0 : max === min ? min - 1 : min - (max - min) / present.length;
      const ticktext = Array.from(new Set(all.map((value) => (value !== undefined ? value : 'N/A'))));
      const tickvals = ticktext.map((text) => (text === 'N/A' ? na : text));
      return {
        label: `${metric.metric}/${metric.variant}${VALUE_LABEL[metric.valueType] ? ` ${VALUE_LABEL[metric.valueType]}` : ''}`,
        ticktext: ticktext.map(String), tickvals,
        values: visible.map((task) => valueOf(task, metric.path, metric.valueType) ?? na),
        range: [Math.min(...tickvals), Math.max(...tickvals)],
      };
    });
    const saved = order.current;
    const dimensions = [...paramDimensions, ...metricDimensions];
    const ordered = saved ? dimensions.toSorted((a, b) => saved.indexOf(a.label) - saved.indexOf(b.label)) : dimensions;
    const line = visible.length > 1
      ? { color: visible.map((_, index) => index / (visible.length - 1)), colorscale: visible.map((task, index): [number, string] => [index / (visible.length - 1), colors[task.id]]) }
      : { color: colors[visible[0].id] };
    const parcoords: ParcoordsTrace = { type: 'parcoords', labelangle: 30, dimensions: ordered, line };
    return parcoords;
  }, [visible, tasks, params, metrics, colors]);

  const download = () => {
    if (ref.current) void Plotly.downloadImage(ref.current, { format: 'png', filename: `Hyperparameters ${metrics[0]?.metric ?? ''} ${metrics[0]?.variant ?? ''}`, width: ref.current.clientWidth, height: ref.current.clientHeight });
  };
  useEffect(() => { order.current = null; }, [params, metrics]);

  return (
    <div className={`cmp-parallel${maximized ? ' maximized' : ''}`}>
      <div className="actions">
        <IconButton icon="code" title="Copy embed code" onClick={() => showToast('Embed code copied to clipboard')} />
        <IconButton icon="download" title="Download as PNG" onClick={download} />
        <IconButton icon={maximized ? 'dialog-x' : 'maximize'} title={maximized ? '' : 'Maximize'} onClick={() => setMaximized((state) => !state)} />
      </div>
      <div className="graph-container">
        <div className="parallel-graph">
          {trace ? (
            <PlotlyChart
              height={Math.min(Math.max((maximized ? window.innerHeight - 220 : 520), 300), 600)}
              data={[trace]}
              layout={{ margin: { l: 120, r: 120, b: 60, t: 60 } }}
              config={{ displayModeBar: false }}
              onReady={(element) => {
                const first = element.data[0];
                if (first && 'dimensions' in first && Array.isArray(first.dimensions)) order.current = first.dimensions.map(dimensionLabel);
              }}
            />
          ) : <EmptyOutput icon="no-data-graph" title="NO DATA TO SHOW" />}
        </div>
        <div className="legend-container">
          {tasks.map((task) => (
            <div key={task.id} className="experiment-name">
              <span className="dot-container"><span className="dot" style={{ backgroundColor: colors[task.id] }} /></span>
              <span
                className={`task-name pointer ellipsis${hidden.includes(task.id) ? ' hide' : ''}`}
                title={names[task.id] ?? task.name}
                onClick={() => setHidden((state) => (state.includes(task.id) ? state.filter((id) => id !== task.id) : [...state, task.id]))}
                onMouseEnter={() => setHover(task.id)}
                onMouseLeave={() => setHover(null)}
              >{names[task.id] ?? task.name}</span>
            </div>
          ))}
        </div>
      </div>
    </div>
  );
}

function ScatterGraph({ tasks, metric, param, hoverMetrics, hoverParams }: { tasks: MetricTask[]; metric: MetricSel; param: string; hoverMetrics: MetricSel[]; hoverParams: string[] }) {
  const ref = useRef<HTMLDivElement>(null);
  const points = useMemo(() => tasks.map((task) => ({ task, raw: hyperValue(task, param) })).filter((entry) => entry.raw !== undefined), [tasks, param]);
  const scalar = !points.some((entry) => Number.isNaN(parseFloat(entry.raw ?? '')));
  const data = useMemo((): Data[] => [{
    type: 'scatter', mode: 'markers',
    x: points.map((entry) => (scalar ? parseFloat(entry.raw ?? '') : entry.raw ?? null)),
    y: points.map((entry) => valueOf(entry.task, metric.path, metric.valueType) ?? null),
    text: points.map(({ task }) => {
      const extra = [
        ...hoverParams.map((key) => `${paramLabel(key)}: ${hyperValue(task, key)}`),
        ...hoverMetrics.map((item) => { const [m, v] = item.path.split('.'); const entry = task.last_metrics?.[m]?.[v]; return `${item.metric}/${item.variant}: value: ${entry?.value}, min: ${entry?.min_value}, max: ${entry?.max_value}`; }),
      ];
      return [task.name, `${metric.metric}/${metric.variant}: ${valueOf(task, metric.path, metric.valueType)}`, `${paramLabel(param)}: ${hyperValue(task, param)}`, ...(extra.length ? ['', 'Additional info:', ...extra] : ['', 'To see more info here please add additional data point information'])].join('<br>');
    }),
    hovertemplate: '%{text}<extra></extra>',
    marker: { color: '#14aa8c', size: 10, line: { color: '#5de0c3', width: 1 } },
  }], [points, scalar, metric, hoverMetrics, hoverParams, param]);
  return (
    <div className="cmp-scatter" ref={ref}>
      <div className="buttons"><IconButton icon="download" title="Download" onClick={() => { if (ref.current) { const plot = ref.current.querySelector<HTMLElement>('.cmp-plot'); if (plot) void Plotly.downloadImage(plot, { format: 'png', filename: `Hyperparam scatter ${paramLabel(param)} x ${metric.metric}/${metric.variant}`, width: plot.clientWidth, height: plot.clientHeight }); } }} /></div>
      <PlotlyChart
        height={Math.max(400, window.innerHeight - 220)} data={data}
        layout={{ margin: { l: 70, r: 40, t: 40, b: 70 }, xaxis: { title: { text: paramLabel(param) }, type: scalar ? 'linear' : 'category', gridcolor: '#e5e8f1' }, yaxis: { title: { text: metric.metric }, rangemode: 'tozero', gridcolor: '#e5e8f1' }, hovermode: 'closest' }}
      />
    </div>
  );
}

/** Hyper-parameter comparison as parallel coordinates or a scatter plot. */
export default function HyperParamsGraph({ scatter }: { scatter: boolean }) {
  const { ids, tick, colors, names } = useCompare();
  const state = useCompareState();
  const hyper = state.hyper;
  const query = useMetricTasks(ids, tick, FIELDS, 'hyper');
  const tasks = useMemo(() => query.data ?? [], [query.data]);
  const metricOpts = useMemo(() => metricOptions(tasks), [tasks]);
  const paramOpts = useMemo(() => paramOptions(tasks), [tasks]);
  const set = (patch: Partial<typeof hyper>) => setCompareState({ hyper: { ...hyper, ...patch } });
  const hide = state.hideIdentical;

  const hasPlot = tasks.length > 1 && (scatter ? Boolean(hyper.scatterMetric && hyper.scatterParam) : hyper.metrics.length > 0 && hyper.params.length > 0);

  return (
    <div className="cmp-hyper">
      <div className="list-container">
        {scatter ? (
          <>
            <div className="metric-title">Plot axes</div>
            <div className="label">Y-axis</div>
            <div className="param-selector"><MetricSelector title="Metric" options={metricOpts} selected={hyper.scatterMetric ? [hyper.scatterMetric] : []} multi={false} skipValueType={false} onChange={(next) => set({ scatterMetric: next[0] ?? null })} /></div>
            <div className="label">X-axis</div>
            <div className="param-selector"><ParamSelector title="Hyperparameters" options={paramOpts} selected={hyper.scatterParam ? [hyper.scatterParam] : []} single hideIdentical={hide} onChange={(next) => set({ scatterParam: next[0] ?? null })} /></div>
            <hr className="separate-margins" />
            <div className="metric-title">Additional data point information</div>
            <div className="param-selector"><MetricSelector title="Metrics" options={metricOpts} selected={hyper.hoverMetrics} multi skipValueType onChange={(next) => set({ hoverMetrics: next })} /></div>
            <div className="param-selector"><ParamSelector title="Hyperparameters" options={paramOpts} selected={hyper.hoverParams} single={false} hideIdentical={hide} onChange={(next) => set({ hoverParams: next })} /></div>
          </>
        ) : (
          <>
            <div className="metric-title">Coordinates</div>
            <div className="param-selector"><MetricSelector title="Performance Metrics" options={metricOpts} selected={hyper.metrics} multi skipValueType={false} onChange={(next) => set({ metrics: next })} /></div>
            <div className="param-selector"><ParamSelector title="Hyperparameters" options={paramOpts} selected={hyper.params} single={false} hideIdentical={hide} onChange={(next) => set({ params: next })} /></div>
          </>
        )}
      </div>
      <div className="graphs-container">
        {tasks.length > 1 && hasPlot ? (
          scatter && hyper.scatterMetric && hyper.scatterParam
            ? <ScatterGraph tasks={tasks} metric={hyper.scatterMetric} param={hyper.scatterParam} hoverMetrics={hyper.hoverMetrics} hoverParams={hyper.hoverParams} />
            : <ParallelGraph tasks={tasks} metrics={hyper.metrics} params={hyper.params} colors={colors} names={names} />
        ) : tasks.length > 1 ? (
          <div className="no-data d-flex-center">
            <EmptyOutput icon="no-data-graph" title="NO DATA TO SHOW"><div className="sub-title">Please select hyperparameters &amp; metrics</div></EmptyOutput>
          </div>
        ) : null}
      </div>
    </div>
  );
}
