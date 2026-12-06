import { useEffect, useMemo, useState } from 'react';
import { useNavigate, useSearchParams } from 'react-router-dom';
import { useQuery } from '@tanstack/react-query';
import { DataTable, Dash, Ellipsis, RefreshButton, type Column } from './common';
import { EndpointInfo } from './EndpointInfo';
import { fetchEndpoints, fetchLoadingInstances, type Endpoint, type LoadingInstance } from './servingModel';
import { formatDuration, formatNumber, humanizeValue, nextSort, sortRows, type SortField } from './utils';
import { fieldOf } from '../../lib/json';
import { displayValue } from '../../lib/format';

const REFRESH_INTERVAL = 30000;

type RangeFilter = [number | null, number | null];
type Filters = Record<string, string[] | RangeFilter>;

const textFilter = (filter?: string[] | RangeFilter): string[] => (filter && isTextFilter(filter) ? filter : []);
const rangeFilterOf = (filter?: string[] | RangeFilter): RangeFilter => (filter && !isTextFilter(filter) ? filter : [null, null]);

const formatSize = (value?: number | null) => (!value && value !== 0 ? '' : humanizeValue('Byte', value));

function EmptyState({ loading }: { loading?: boolean }) {
  return (
    <div className="serving-empty">
      <span className="al-icon al-ico-model-endpoints xxl" aria-hidden="true" />
      {loading ? (
        <span className="message">NO MODEL ENDPOINTS CURRENTLY BEING SET UP</span>
      ) : (
        <>
          <span className="message">NO ACTIVE MODEL ENDPOINTS</span>
          <span className="sub-message">
            Monitor models deployed with <a href="https://github.com/clearml/clearml-serving" target="_blank" rel="noreferrer">clearml-serving</a>
            {' '}or the <a href="https://github.com/clearml/clearml" target="_blank" rel="noreferrer">ClearML</a> HttpRouter class
          </span>
        </>
      )}
    </div>
  );
}

function ListFilter({ options, value, onChange }: { options: string[]; value: string[]; onChange: (value: string[]) => void }) {
  const [query, setQuery] = useState('');
  const shown = options.filter((option) => option.toLowerCase().includes(query.toLowerCase()));
  return (
    <div className="orch-filter__list">
      <input placeholder="Search" aria-label="Search filter options" value={query} onChange={(event) => setQuery(event.target.value)} />
      <div className="orch-filter__options">
        {shown.map((option) => (
          <label key={option}>
            <input type="checkbox" checked={value.includes(option)} onChange={(event) => onChange(event.target.checked ? [...value, option] : value.filter((v) => v !== option))} />
            <span className="ellipsis" title={option}>{option}</span>
          </label>
        ))}
        {shown.length === 0 ? <div className="orch-filter__none">No options</div> : null}
      </div>
    </div>
  );
}

function RangeFilterInput({ unit, value, onChange }: { unit: string; value: RangeFilter; onChange: (value: RangeFilter) => void }) {
  const set = (index: 0 | 1, text: string) => {
    const next: RangeFilter = [value[0], value[1]];
    next[index] = text === '' ? null : Number(text);
    onChange(next);
  };
  return (
    <div className="orch-filter__range">
      <label>Min {unit}<input type="number" value={value[0] ?? ''} onChange={(event) => set(0, event.target.value)} /></label>
      <label>Max {unit}<input type="number" value={value[1] ?? ''} onChange={(event) => set(1, event.target.value)} /></label>
    </div>
  );
}

const isTextFilter = (filter: string[] | RangeFilter): filter is string[] => filter.every((item) => typeof item === 'string');

function matches(row: object, filters: Filters): boolean {
  return Object.entries(filters).every(([key, filter]) => {
    const value = fieldOf(row, key);
    if (filter.length === 0) return true;
    if (isTextFilter(filter)) return filter.includes(displayValue(value));
    const [min, max] = filter;
    const num = Number(value);
    return num >= (min ?? -Infinity) && num <= (max ?? Infinity);
  });
}

const isEmptyFilter = (filter?: string[] | RangeFilter) => !filter || filter.length === 0 || filter.every((v) => v === null);

function visibleRows<T extends object>(list: T[], search: string, filters: Filters, sort: SortField[]): T[] {
  const needle = search.toLowerCase();
  const searched = search ? list.filter((row) => ['endpoint', 'model', 'id'].some((key) => displayValue(fieldOf(row, key)).toLowerCase().includes(needle))) : list;
  return sortRows(searched.filter((row) => matches(row, filters)), sort);
}

function csvText<T extends object>(cols: Column<T>[], rows: T[]): string {
  const escape = (value: unknown) => `"${displayValue(value).replace(/"/g, '""')}"`;
  return [cols.map((c) => escape(c.header)).join(','), ...rows.map((row) => cols.map((c) => escape(fieldOf(row, c.id))).join(','))].join('\n');
}

/** Active and loading model endpoints tables. */
export function ServingView({ mode, endpointId, subTab }: { mode: 'active' | 'loading'; endpointId?: string; subTab?: string }) {
  const navigate = useNavigate();
  const [params, setParams] = useSearchParams();
  const [sort, setSort] = useState<SortField[]>([]);
  const [filters, setFilters] = useState<Filters>({});
  const [autoRefresh, setAutoRefresh] = useState(true);
  const [view, setView] = useState<'table' | 'info'>('table');
  const [searchOpen, setSearchOpen] = useState(false);
  const search = params.get('q') ?? '';

  const active = useQuery({ queryKey: ['orch-endpoints'], queryFn: fetchEndpoints, enabled: mode === 'active', refetchInterval: autoRefresh ? REFRESH_INTERVAL : false });
  const loading = useQuery({ queryKey: ['orch-loading'], queryFn: fetchLoadingInstances, enabled: mode === 'loading', refetchInterval: autoRefresh ? REFRESH_INTERVAL : false });
  const source = mode === 'active' ? active.data : loading.data;
  const isLoading = mode === 'active' ? active.isLoading : loading.isLoading;

  const setSearch = (value: string) => {
    const next = new URLSearchParams(params);
    if (value) next.set('q', value);
    else next.delete('q');
    setParams(next, { replace: true });
  };

  const activeRows = useMemo(() => visibleRows(active.data ?? [], search, filters, sort), [active.data, search, filters, sort]);
  const loadingRows = useMemo(() => visibleRows(loading.data ?? [], search, filters, sort), [loading.data, search, filters, sort]);

  const selected = mode === 'active' && endpointId ? active.data?.find((endpoint) => endpoint.id === endpointId) ?? null : null;
  const minimized = mode === 'active' && !!endpointId && view === 'info';

  useEffect(() => {
    if (endpointId) setView('info');
    else setView('table');
  }, [endpointId]);

  const options = (key: string) => [...new Set((source ?? []).map((row) => displayValue(fieldOf(row, key))).filter(Boolean))];
  const listFilter = (key: string) => ({
    filtered: !isEmptyFilter(filters[key]),
    filterContent: <ListFilter options={options(key)} value={textFilter(filters[key])} onChange={(value) => setFilters((f) => ({ ...f, [key]: value }))} />,
  });
  const rangeFilter = (key: string, unit: string) => ({
    filtered: !isEmptyFilter(filters[key]),
    filterContent: <RangeFilterInput unit={unit} value={rangeFilterOf(filters[key])} onChange={(value) => setFilters((f) => ({ ...f, [key]: value }))} />,
  });

  const activeColumns: Column<Endpoint>[] = [
    { id: 'endpoint', header: 'ENDPOINT', sortable: true, width: 300, render: (e) => <Ellipsis title={e.endpoint}>{e.endpoint}</Ellipsis> },
    { id: 'model', header: 'MODEL', sortable: true, width: 135, ...listFilter('model'), render: (e) => <Ellipsis title={e.model}>{e.model}</Ellipsis> },
    { id: 'url', header: 'URL', sortable: true, width: 340, render: (e) => <Ellipsis title={e.url}>{e.url}</Ellipsis> },
    { id: 'instances', header: '# INSTANCES', sortable: true, width: 150, render: (e) => <Ellipsis>{formatNumber(e.instances)}</Ellipsis> },
    { id: 'uptime_sec', header: 'UPTIME', sortable: true, width: 240, ...rangeFilter('uptime_sec', '(sec)'), render: (e) => <Ellipsis>{formatDuration(e.uptime_sec)}</Ellipsis> },
    { id: 'requests', header: '# REQUESTS', sortable: true, width: 150, ...rangeFilter('requests', ''), render: (e) => <Ellipsis>{formatNumber(e.requests)}</Ellipsis> },
    { id: 'requests_min', header: 'REQUEST / MIN (avg)', sortable: true, width: 240, ...rangeFilter('requests_min', ''), render: (e) => <Ellipsis>{formatNumber(e.requests_min)}</Ellipsis> },
    { id: 'latency_ms', header: 'LATENCY (avg)', sortable: true, width: 150, ...rangeFilter('latency_ms', '(ms)'), render: (e) => <Ellipsis>{e.latency_ms}ms</Ellipsis> },
  ];
  const loadingColumns: Column<LoadingInstance>[] = [
    { id: 'id', header: 'INSTANCE ID', sortable: true, width: 200, render: (e) => <Ellipsis title={e.id}>{e.id}</Ellipsis> },
    { id: 'model', header: 'MODEL', sortable: true, width: 400, ...listFilter('model'), render: (e) => <Ellipsis title={e.model}>{e.model}</Ellipsis> },
    { id: 'age_sec', header: 'AGE', sortable: true, width: 240, ...rangeFilter('age_sec', '(sec)'), render: (e) => <Ellipsis>{formatDuration(e.age_sec)}</Ellipsis> },
    { id: 'preprocess_artifact', header: 'PREPROCESS ARTIFACT', sortable: true, width: 340, ...listFilter('preprocess_artifact'), render: (e) => (e.preprocess_artifact ? <Ellipsis title={e.preprocess_artifact}>{e.preprocess_artifact}</Ellipsis> : <Dash />) },
    { id: 'input_type', header: 'INPUT TYPE', sortable: true, width: 250, ...listFilter('input_type'), render: (e) => (e.input_type ? <Ellipsis>{e.input_type}</Ellipsis> : <Dash />) },
    { id: 'input_size', header: 'INPUT SIZE', sortable: true, width: 340, ...rangeFilter('input_size', '(bytes)'), render: (e) => (e.input_size !== undefined ? <Ellipsis>{formatSize(e.input_size)}</Ellipsis> : <Dash />) },
  ];

  const anyFilter = Object.values(filters).some((filter) => !isEmptyFilter(filter)) || !!search;
  const noData = !source || source.length === 0;

  const downloadCsv = () => {
    const text = mode === 'active' ? csvText(activeColumns, activeRows) : csvText(loadingColumns, loadingRows);
    const url = URL.createObjectURL(new Blob([text], { type: 'text/csv' }));
    const link = document.createElement('a');
    link.href = url;
    link.download = mode === 'active' ? 'ClearML Active Endpoints.csv' : 'ClearML All Endpoints.csv';
    link.click();
    URL.revokeObjectURL(url);
  };

  const refetch = () => (mode === 'active' ? active.refetch() : loading.refetch());
  const selectEndpoint = (endpoint: Endpoint) => { navigate(`/endpoints/active/${endpoint.id}/${subTab || 'general'}${params.toString() ? `?${params}` : ''}`); };
  const closePanel = () => { navigate(`/endpoints/active${params.toString() ? `?${params}` : ''}`); };

  const emptyNode = isLoading ? null : anyFilter && !noData ? (
    <span>No matching results. <a className="link" href="#clear" onClick={(event) => { event.preventDefault(); setFilters({}); setSearch(''); }}>Clear filters</a></span>
  ) : <EmptyState loading={mode === 'loading'} />;

  return (
    <div className="orch-serving">
      <div className="orch-entity-header">
        <div className="left">
          {mode === 'active' ? (
            <div className="orch-toggle" role="group" aria-label="View mode">
              <button type="button" className={view === 'table' ? 'active' : ''} aria-label="Table view" title="Table view" disabled={noData} onClick={() => { setView('table'); if (endpointId) closePanel(); }}><span className="al-icon al-ico-table-view" /></button>
              <button type="button" className={view === 'info' ? 'active' : ''} aria-label="Details view" title="Details view" disabled={noData} onClick={() => { setView('info'); if (!endpointId && activeRows[0]) selectEndpoint(activeRows[0]); }}><span className="al-icon al-ico-experiment-view" /></button>
            </div>
          ) : null}
          {searchOpen || search ? (
            <div className="orch-search small">
              <input autoFocus placeholder="Search for endpoints" aria-label="Search for endpoints" value={search} onChange={(event) => setSearch(event.target.value)} onBlur={() => setSearchOpen(false)} />
              <span className="orch-search__icon al-icon al-ico-search" aria-hidden="true" />
            </div>
          ) : (
            <button type="button" className="orch-round-btn" aria-label="Search" title="Search" onClick={() => setSearchOpen(true)}><span className="al-icon al-ico-search" /></button>
          )}
        </div>
        <div className="right">
          {!minimized ? (
            <button type="button" className="orch-round-btn" aria-label="Clear filters" title="Clear filters" disabled={!anyFilter} onClick={() => { setFilters({}); setSearch(''); }}><span className="al-icon al-ico-filter-reset"><span className="path1" /><span className="path2" /></span></button>
          ) : null}
          <button type="button" className="orch-round-btn" aria-label="Download table as CSV" title="Download table as CSV" disabled={noData} onClick={downloadCsv}><span className="al-icon al-ico-download" /></button>
          <RefreshButton auto={autoRefresh} onClick={() => { setAutoRefresh((v) => !v); void refetch(); }} />
        </div>
      </div>
      <div className={`orch-split serving-body${minimized ? ' minimized' : ''}`}>
        <div className="orch-split__main">
          {minimized ? (
            <div className="serving-cards">
              <div className="serving-cards__title">ENDPOINTS LIST</div>
              {activeRows.map((endpoint) => (
                <button type="button" key={endpoint.id} className={`serving-card${endpoint.id === endpointId ? ' selected' : ''}`} onClick={() => selectEndpoint(endpoint)}>
                  <span className="serving-card__name ellipsis" title={endpoint.endpoint}>{endpoint.endpoint}</span>
                  <span className="serving-card__row"><span className="model-name ellipsis">{endpoint.model}</span><span className="uptime">Uptime: {formatDuration(endpoint.uptime_sec)}</span></span>
                </button>
              ))}
            </div>
          ) : mode === 'active' ? (
            <DataTable
              columns={activeColumns}
              rows={activeRows}
              rowKey={(e) => e.id}
              sort={sort}
              onSort={(id, shift) => setSort((old) => nextSort(old, id, shift))}
              selectedId={endpointId}
              onRowClick={selectEndpoint}
              empty={emptyNode}
            />
          ) : (
            <DataTable columns={loadingColumns} rows={loadingRows} rowKey={(e) => e.id} sort={sort} onSort={(id, shift) => setSort((old) => nextSort(old, id, shift))} empty={emptyNode} />
          )}
        </div>
        {minimized ? (
          <div className="orch-split__side">
            <EndpointInfo endpoint={selected} subTab={subTab === 'monitor' ? 'monitor' : 'general'} onTab={(tab) => { navigate(`/endpoints/active/${endpointId}/${tab}${params.toString() ? `?${params}` : ''}`); }} onClose={closePanel} missing={!isLoading && !selected} />
          </div>
        ) : null}
      </div>
    </div>
  );
}
