import { useEffect, useMemo, useRef, useState } from 'react';
import { useCompare } from './context';
import { useMetricTasks, type LastMetric } from './data';
import { SelectableGroupedFilterList, type GroupedList } from './MetricList';
import { EmptyOutput, Icon, IconButton } from './parts';
import { setCompareState, useCompareState } from './store';
import { displayValue } from '../../lib/format';

const FIELDS = ['last_metrics', 'name', 'status', 'completed', 'last_update', 'last_iteration', 'project.name', 'tags'];
const KEY = { values: 'value', 'min-values': 'min_value', 'max-values': 'max_value' } as const;

type Row = {
  metricId: string; variantId: string; metric: string; variant: string;
  values: Record<string, LastMetric | undefined>;
  min?: number; max?: number; first: boolean; last: boolean;
};

const sortKey = (value: string) => value.replace(':', '~').toLowerCase();

function csvCell(value: unknown): string {
  const text = displayValue(value);
  const safe = /^[=+\-@\t\r]/.test(text) ? `'${text}` : text;
  return /[",\n]/.test(safe) ? `"${safe.replace(/"/g, '""')}"` : safe;
}

/** Table of last, min or max scalar values per task. */
export default function ScalarValues({ mode, registerExport }: { mode: 'values' | 'min-values' | 'max-values'; registerExport: (fn: () => void) => void }) {
  const { ids, tick, colors, names } = useCompare();
  const state = useCompareState();
  const query = useMetricTasks(ids, tick, FIELDS, 'values');
  const [filterText, setFilterText] = useState('');
  const [listSearch, setListSearch] = useState('');
  const [filterOpen, setFilterOpen] = useState(false);
  const [scrolled, setScrolled] = useState(false);
  const valueKey = KEY[mode];
  const tasks = useMemo(() => query.data ?? [], [query.data]);

  const { rows, list } = useMemo(() => {
    const merged: Record<string, Record<string, boolean>> = {};
    tasks.forEach((task) => Object.entries(task.last_metrics ?? {}).forEach(([metricId, variants]) => {
      merged[metricId] = merged[metricId] ?? {};
      Object.keys(variants).forEach((variantId) => { merged[metricId][variantId] = true; });
    }));
    const groupedList: GroupedList = {};
    const all: Row[] = Object.keys(merged).sort((a, b) => (sortKey(a) < sortKey(b) ? -1 : 1)).flatMap((metricId) => Object.keys(merged[metricId]).map((variantId) => {
      const entries = tasks.map((task) => ({ id: task.id, entry: task.last_metrics?.[metricId]?.[variantId] }));
      const values: Row['values'] = Object.fromEntries(entries.map(({ id, entry }) => [id, entry]));
      const named = entries.find(({ entry }) => entry)?.entry;
      const metric = named ? named.metric.replace('Summary', ' Summary') : '';
      const variant = named?.variant ?? '';
      const numbers = entries.map(({ entry }) => entry?.[valueKey]).filter((number) => number !== undefined && number !== null);
      const min = numbers.length ? Math.min(...numbers) : undefined;
      const max = numbers.length ? Math.max(...numbers) : undefined;
      groupedList[metric] = { ...(groupedList[metric] ?? {}), [variant]: {} };
      const row: Row = { metricId, variantId, metric, variant, values, min, max, first: false, last: false };
      return row;
    }));
    return { rows: all, list: groupedList };
  }, [tasks, valueKey]);

  const firstTen = useMemo(() => Object.entries(list).sort((a, b) => (a[0] > b[0] ? -1 : 1)).flatMap(([metric, variants]) => Object.keys(variants).sort().map((variant) => metric + variant)).slice(0, 10), [list]);
  const selected = state.selectedValueMetrics && state.selectedValueMetrics.length > 0 ? state.selectedValueMetrics : firstTen;
  const filtered = useMemo(() => {
    const needle = filterText.toLowerCase();
    const out = rows.filter((row) => selected.includes(row.metric + row.variant)).filter((row) => row.metric.toLowerCase().includes(needle) || row.variant.toLowerCase().includes(needle));
    return out.map((row, index) => ({ ...row, first: row.metric !== out[index - 1]?.metric, last: row.metric !== out[index + 1]?.metric }));
  }, [rows, selected, filterText]);

  const exportRef = useRef<() => void>(() => undefined);
  exportRef.current = () => {
    if (filtered.length === 0) return;
    const header = ['Metric', 'Variant', ...tasks.map((task) => names[task.id] ?? task.name)];
    const lines = filtered.map((row) => [row.metric, row.variant, ...tasks.map((task) => row.values[task.id]?.[valueKey] ?? '')]);
    const csv = [header, ...lines].map((line) => line.map(csvCell).join(',')).join('\n');
    const url = URL.createObjectURL(new Blob([csv], { type: 'text/csv;charset=utf-8' }));
    const link = document.createElement('a');
    link.href = url;
    link.download = 'Scalars compare table.csv';
    link.click();
    URL.revokeObjectURL(url);
  };
  useEffect(() => { registerExport(() => exportRef.current()); }, [registerExport]);

  if (query.isLoading) return null;
  const filteredOut = rows.length > filtered.length;
  const extremes = state.showExtremes;

  return (
    <div className="cmp-scalar-values">
      <div className={`cmp-filter-drawer${filterOpen ? ' open' : ''}`}>
        <div className="head"><IconButton icon="dialog-x" data-id="closeToggleGraph" onClick={() => { setFilterOpen(false); }} /></div>
        <div className="list-container">
          <SelectableGroupedFilterList list={list} nested checked={selected} searchTerm={listSearch} onSearch={setListSearch} onChange={(next) => setCompareState({ selectedValueMetrics: next })} />
        </div>
      </div>
      {filterOpen ? <div className="cmp-filter-backdrop" onClick={() => setFilterOpen(false)} /> : null}
      <div className="table-scroll" onScroll={(event) => setScrolled(event.currentTarget.scrollLeft > 10)}>
        {rows.length === 0 ? <EmptyOutput icon="no-data-table" title="NO METRICS" /> : null}
        {rows.length > 0 && filtered.length === 0 ? <div className="cmp-no-output all-filtered-message">All metrics hidden. <a className="link" onClick={() => { setFilterText(''); setCompareState({ selectedValueMetrics: firstTen }); }}>Clear filters</a></div> : null}
        <table className="cmp-values-table">
          <thead>
            <tr>
              <th className={`filter-header-cell sticky-col c0${scrolled ? ' freeze-divider' : ''}`} colSpan={2}>
                <div className="filter-header">
                  <button type="button" className={`cmp-icon-button${filteredOut ? ' is-filtered' : ''}`} onClick={() => setFilterOpen((open) => !open)} title={filteredOut ? `${filtered.length}/${rows.length} filtered` : undefined}>
                    <Icon name={filteredOut ? 'filter-on' : 'filter-off'} />
                  </button>
                  <div className="cmp-outline-field">
                    <input name="filter" value={filterText} onChange={(event) => setFilterText(event.target.value)} placeholder="Search metric" autoComplete="off" />
                    {filterText ? <IconButton icon="dialog-x" onClick={() => setFilterText('')} /> : null}
                  </div>
                </div>
              </th>
              {tasks.map((task) => (
                <th key={task.id} className="experiment-header">
                  <span className="experiment-color" style={{ backgroundColor: colors[task.id] }} />
                  <span className="experiment-name" title={names[task.id] ?? task.name}>{middleEllipsis(names[task.id] ?? task.name)}</span>
                </th>
              ))}
              <th className="fill" />
            </tr>
          </thead>
          <tbody>
            {filtered.map((row) => (
              <tr key={row.metricId + row.variantId} className={`${row.first ? 'first-row' : ''}${row.last ? ' last-row' : ''}`}>
                <td className="metrics-column sticky-col c0"><span className="ellipsis" title={row.first ? row.metric : ''}>{row.first ? row.metric : ''}</span></td>
                <td className={`variants-column sticky-col c1${scrolled ? ' freeze-divider' : ''}`}>
                  <div className="variant-cell">
                    <span className="ellipsis variant-name" title={row.variant}>{row.variant}</span>
                    {row.min === row.max ? <Icon name="equal-outline" size="sm" className="row-info-icon" title="All scalars have the same value in this row" /> : null}
                  </div>
                </td>
                {tasks.map((task) => {
                  const value = row.values[task.id]?.[valueKey];
                  return (
                    <td key={task.id} className="value-cell">
                      <div className="value">
                        <span className="value-text" title={value === undefined ? undefined : String(value)}>{value}</span>
                        {extremes && row.min !== row.max && value !== undefined && value === row.max ? <span className="tag tag-max">MAX</span> : null}
                        {extremes && row.min !== row.max && value !== undefined && value === row.min ? <span className="tag tag-min">MIN</span> : null}
                      </div>
                    </td>
                  );
                })}
                <td className="fill" />
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    </div>
  );
}

function middleEllipsis(text: string, max = 24): string {
  if (text.length <= max) return text;
  const side = Math.floor((max - 3) / 2);
  return `${text.slice(0, side)} ... ${text.slice(-side)}`;
}
