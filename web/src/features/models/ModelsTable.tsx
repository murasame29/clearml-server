import { useEffect, useMemo, useRef, useState } from 'react';
import { formatRelative, formatDate, displayValue } from '../../lib/format';
import type { FilterState, ModelRow, SortMeta } from './api';
import { companyId, EXCLUDED_PREFIX } from './api';
import { Checkbox, Icon, MenuItem, Popup, StatusLabel, TagList } from './widgets';
import type { ColDef } from './viewState';

export type FilterOptions = {
  frameworks: string[];
  tags: string[];
  users: { id: string; name: string }[];
  projects: { id: string; name: string }[];
};

export const DATE_PRESETS: { id: string; label: string; ms: number }[] = [
  { id: '1h', label: 'Last hour', ms: 3600e3 },
  { id: '24h', label: 'Last 24 hours', ms: 24 * 3600e3 },
  { id: '7d', label: 'Last 7 days', ms: 7 * 24 * 3600e3 },
  { id: '30d', label: 'Last 30 days', ms: 30 * 24 * 3600e3 },
];

/** System tags shown for a model. */
export const sysTagsOf = (m: ModelRow) => (m.system_tags ?? []).filter((t) => t !== 'archived' && t !== 'shared' && t !== 'example').concat(companyId(m) ? [] : ['example']);

const STATUS_OPTIONS = [{ value: 'true', label: 'Published' }, { value: 'false', label: 'Draft' }];

function FilterMenu({ col, anchor, onClose, filters, options, onChange }: { col: ColDef; anchor: HTMLElement | null; onClose: () => void; filters: FilterState; options: FilterOptions; onChange: (id: string, value: string[], matchMode?: 'AND' | 'OR') => void }) {
  const [search, setSearch] = useState('');
  useEffect(() => setSearch(''), [anchor]);
  const current = filters[col.id]?.value ?? [];
  const andMode = filters[col.id]?.matchMode === 'AND';
  const itemsOf = (): { value: string; label: string }[] => {
    switch (col.id) {
      case 'framework': return options.frameworks.filter(Boolean).map((v) => ({ value: v, label: v }));
      case 'tags': return options.tags.filter(Boolean).map((v) => ({ value: v, label: v }));
      case 'ready': return STATUS_OPTIONS;
      case 'users': return options.users.map((u) => ({ value: u.id, label: u.name }));
      case 'project.name': return options.projects.map((p) => ({ value: p.id, label: p.name }));
      default: return [];
    }
  };
  const items = itemsOf();
  if (col.id === 'last_update') {
    return (
      <Popup anchor={anchor} onClose={onClose} className="mdl-filter-menu" width={220}>
        <div className="mdl-filter-menu__list">
          {DATE_PRESETS.map((p) => (
            <button key={p.id} className="mdl-menu-item" onClick={() => onChange(col.id, current[0] === `preset:${p.id}` ? [] : [`preset:${p.id}`])}>
              <Checkbox checked={current[0] === `preset:${p.id}`} onChange={() => onChange(col.id, current[0] === `preset:${p.id}` ? [] : [`preset:${p.id}`])} /> <span className="mdl-menu-item__text">{p.label}</span>
            </button>
          ))}
        </div>
        <div className="mdl-filter-menu__footer"><button className="mdl-link-btn" disabled={!current.length} onClick={() => onChange(col.id, [])}>CLEAR</button></div>
      </Popup>
    );
  }
  const isTags = col.id === 'tags';
  const shown = items.filter((i) => i.label.toLowerCase().includes(search.toLowerCase()));
  const toggle = (value: string) => {
    if (isTags) {
      const ex = `${EXCLUDED_PREFIX}${value}`;
      if (current.includes(value)) onChange(col.id, current.map((v) => (v === value ? ex : v)), andMode ? 'AND' : 'OR');
      else if (current.includes(ex)) onChange(col.id, current.filter((v) => v !== ex), andMode ? 'AND' : 'OR');
      else onChange(col.id, [...current, value], andMode ? 'AND' : 'OR');
    } else {
      onChange(col.id, current.includes(value) ? current.filter((v) => v !== value) : [...current, value]);
    }
  };
  return (
    <Popup anchor={anchor} onClose={onClose} className="mdl-filter-menu" width={260}>
      {col.id !== 'ready' ? (
        <div className="mdl-filter-menu__search">
          <input autoFocus className="mdl-input" placeholder="Search" value={search} onChange={(e) => setSearch(e.target.value)} />
          <Icon name={search ? 'al-ico-dialog-x' : 'al-ico-search'} onClick={() => setSearch('')} />
        </div>
      ) : null}
      {isTags ? <div className="mdl-filter-menu__explain">Click to include tag. Click again to exclude.</div> : null}
      <div className="mdl-filter-menu__list">
        {shown.map((item) => {
          const included = current.includes(item.value);
          const excluded = current.includes(`${EXCLUDED_PREFIX}${item.value}`);
          return (
            <button key={item.value} className="mdl-menu-item" data-id="filterOption" onClick={() => toggle(item.value)}>
              <span className={`mdl-chk${included ? ' checked' : ''}${excluded ? ' excluded' : ''}`} />
              <span className="mdl-menu-item__text">{item.label}</span>
            </button>
          );
        })}
        {shown.length === 0 ? <div className="mdl-filter-menu__empty">No options</div> : null}
      </div>
      <div className="mdl-filter-menu__footer">
        {isTags ? (
          <label className="mdl-and-toggle"><Checkbox checked={andMode} onChange={(v) => onChange(col.id, current, v ? 'AND' : 'OR')} /> Match all tags</label>
        ) : <span />}
        <button className="mdl-link-btn" disabled={!current.length} onClick={() => onChange(col.id, [])}>CLEAR</button>
      </div>
    </Popup>
  );
}

export type TableProps = {
  models: ModelRow[];
  cols: ColDef[];
  sort: SortMeta[];
  filters: FilterState;
  options: FilterOptions;
  minimized: boolean;
  cardsCollapsed: boolean;
  selectedId?: string;
  checked: Set<string>;
  noMore: boolean;
  loading: boolean;
  hasFilters: boolean;
  contextId?: string;
  onRowClick: (m: ModelRow) => void;
  onRowDoubleClick: (m: ModelRow) => void;
  onCheck: (m: ModelRow, value: boolean, event: React.MouseEvent | React.KeyboardEvent) => void;
  onSelectAll: (kind: 'all' | 'none' | 'filtered') => void;
  onHeaderCheck: (value: boolean) => void;
  onSort: (field: string, shift: boolean) => void;
  onFilter: (id: string, value: string[], matchMode?: 'AND' | 'OR') => void;
  onResize: (id: string, width: number) => void;
  onReorder: (from: string, to: string) => void;
  onLoadMore: () => void;
  onContext: (m: ModelRow, point: { x: number; y: number }) => void;
  onRowMenu: (m: ModelRow, el: HTMLElement) => void;
  onClearFilters: () => void;
  onToggleCards: () => void;
  onClosePanel?: () => void;
  onMoveSelection?: (dir: 1 | -1) => void;
};

const SORT_LABELS: Record<string, string> = { created: 'Created', last_update: 'Updated', name: 'Name', framework: 'Framework', ready: 'Status', comment: 'Description' };

/** Models table with sorting, filtering, resizing and infinite scroll. */
export function ModelsTable(props: TableProps) {
  const { models, cols, sort, filters, options, minimized, selectedId, checked } = props;
  const scroller = useRef<HTMLDivElement>(null);
  const [filterCol, setFilterCol] = useState<{ col: ColDef; el: HTMLElement } | null>(null);
  const [selMenu, setSelMenu] = useState<HTMLElement | null>(null);
  const [sortMenu, setSortMenu] = useState<HTMLElement | null>(null);
  const [dragCol, setDragCol] = useState<string | null>(null);

  const maybeLoadMore = () => {
    const el = scroller.current;
    if (!el || props.noMore || props.loading) return;
    if (el.scrollTop + el.clientHeight >= el.scrollHeight - 300) props.onLoadMore();
  };
  useEffect(() => { maybeLoadMore(); });

  const sortOf = (id: string) => sort.find((s) => s.field === id)?.order;
  const allChecked = models.length > 0 && models.every((m) => checked.has(m.id));
  const someChecked = !allChecked && models.some((m) => checked.has(m.id));
  const totalWidth = useMemo(() => cols.reduce((sum, c) => sum + c.width, 0), [cols]);

  const startResize = (col: ColDef, event: React.MouseEvent) => {
    event.preventDefault();
    event.stopPropagation();
    const startX = event.clientX;
    const startW = col.width;
    const move = (e: MouseEvent) => props.onResize(col.id, Math.max(50, startW + e.clientX - startX));
    const up = () => { window.removeEventListener('mousemove', move); window.removeEventListener('mouseup', up); };
    window.addEventListener('mousemove', move);
    window.addEventListener('mouseup', up);
  };

  const onKeyDown = (event: React.KeyboardEvent) => {
    if (event.key === 'ArrowDown') { event.preventDefault(); props.onMoveSelection?.(1); }
    if (event.key === 'ArrowUp') { event.preventDefault(); props.onMoveSelection?.(-1); }
  };

  const empty = !props.loading && models.length === 0;
  const noData = empty ? (
    <div className={`mdl-no-output${minimized ? ' centered' : ''}`}>
      {props.hasFilters ? <span>No matching results. <a className="link" onClick={props.onClearFilters}>Clear filters</a></span> : <span>No data to show</span>}
    </div>
  ) : null;

  if (minimized) {
    const primary = sort[0];
    return (
      <div className={`mdl-table-container card-view${props.cardsCollapsed ? ' collapsed' : ''}`} onKeyDown={onKeyDown}>
        <div className="mdl-card-header">
          <div className="mdl-card-header__left">
            <Checkbox checked={allChecked} indeterminate={someChecked} onChange={(v) => props.onHeaderCheck(v)} label="Select All Loaded Models" />
            <i className="al-icon al-ico-dropdown-arrow drop-down" data-id="Checkbox Dropdown" onClick={(e) => setSelMenu(e.currentTarget)} />
            <span className="mdl-card-header__title">MODEL LIST</span>
            <button className="mdl-icon-btn" title={props.cardsCollapsed ? 'Expand cards' : 'Collapse cards'} onClick={props.onToggleCards}><Icon name={props.cardsCollapsed ? 'al-ico-flat-view' : 'al-ico-compact-view'} /></button>
          </div>
          <div className="mdl-card-header__right">
            <button className="mdl-card-sort" onClick={(e) => setSortMenu(e.currentTarget)}>SORTED BY <Icon name="al-ico-dropdown-arrow" size="sm" /></button>
            <button className={`mdl-icon-btn${props.hasFilters ? ' active' : ''}`} title="Filters" data-id="cardFilter" onClick={(e) => { const c = cols.find((x) => x.id === 'tags'); if (c) setFilterCol({ col: c, el: e.currentTarget }); }}><Icon name="al-ico-filter" /></button>
          </div>
        </div>
        <div className="mdl-scroller" ref={scroller} onScroll={maybeLoadMore} tabIndex={0}>
          {models.map((model) => {
            const selected = model.id === selectedId;
            return (
              <div
                key={model.id}
                className={`mdl-card${selected ? ' selected' : ''}${props.contextId === model.id ? ' context' : ''}`}
                data-id="modelCard"
                onClick={() => props.onRowClick(model)}
                onContextMenu={(e) => { e.preventDefault(); props.onContext(model, { x: e.clientX, y: e.clientY }); }}
              >
                <div className="mdl-card__row">
                  <Checkbox checked={checked.has(model.id)} onChange={(v, e) => props.onCheck(model, v, e)} />
                  <span className="mdl-card__name" title={model.name}>{model.name}</span>
                  {model.system_tags?.includes('shared') ? <Icon name="al-ico-link" size="sm" /> : null}
                  <StatusLabel ready={model.ready} showLabel={!props.cardsCollapsed} />
                  <button className="mdl-card__menu mdl-icon-btn" aria-label="Model menu" onClick={(e) => { e.stopPropagation(); props.onRowMenu(model, e.currentTarget); }}><Icon name="al-ico-dots-v-menu" /></button>
                </div>
                {!props.cardsCollapsed ? (
                  <>
                    <div className="mdl-card__tags"><TagList tags={model.tags} sysTags={sysTagsOf(model)} /></div>
                    <div className="mdl-card__compact">Updated {formatRelative(model.last_update)} by {model.user?.name || 'Unknown User'}{model.task?.name ? <><span className="dot">●</span>{model.task.name}</> : null}</div>
                  </>
                ) : null}
              </div>
            );
          })}
          {props.loading ? <div className="mdl-loading-row"><span className="spinner" /></div> : null}
          {noData}
        </div>
        <Popup anchor={selMenu} onClose={() => setSelMenu(null)} className="mdl-ctx">
          <div className="mdl-menu-title">Select from project</div>
          <MenuItem dataId="All Option" onClick={() => { setSelMenu(null); props.onSelectAll('all'); }}>All</MenuItem>
          <MenuItem dataId="None Option" onClick={() => { setSelMenu(null); props.onSelectAll('none'); }}>None</MenuItem>
          <MenuItem dataId="All Matching Filter Option" onClick={() => { setSelMenu(null); props.onSelectAll('filtered'); }}>All matching filter</MenuItem>
        </Popup>
        <Popup anchor={sortMenu} onClose={() => setSortMenu(null)} className="mdl-ctx">
          {cols.filter((c) => c.sortable).map((c) => (
            <MenuItem key={c.id} onClick={() => { setSortMenu(null); props.onSort(c.id, false); }} trailing={primary?.field === c.id ? <Icon name={primary.order === 1 ? 'al-ico-arrow-up' : 'al-ico-arrow-down'} size="sm" /> : null}>{c.label ?? SORT_LABELS[c.id] ?? c.header}</MenuItem>
          ))}
        </Popup>
        {filterCol ? <FilterMenu col={filterCol.col} anchor={filterCol.el} onClose={() => setFilterCol(null)} filters={filters} options={options} onChange={props.onFilter} /> : null}
      </div>
    );
  }

  return (
    <div className="mdl-table-container" onKeyDown={onKeyDown}>
      <div className="mdl-scroller" ref={scroller} onScroll={maybeLoadMore} tabIndex={0}>
        <table className="mdl-table" style={{ width: totalWidth }}>
          <colgroup>{cols.map((c) => <col key={c.id} style={{ width: c.width }} />)}</colgroup>
          <thead>
            <tr className="header">
              {cols.map((col) => {
                const order = sortOf(col.id);
                const active = filters[col.id]?.value?.length > 0;
                return (
                  <th
                    key={col.id}
                    data-col-id={col.id}
                    className={col.id === 'selected' ? 'selected-col' : ''}
                    draggable={col.id !== 'selected'}
                    onDragStart={() => setDragCol(col.id)}
                    onDragOver={(e) => { if (dragCol && dragCol !== col.id && col.id !== 'selected') e.preventDefault(); }}
                    onDrop={() => { if (dragCol && dragCol !== col.id) props.onReorder(dragCol, col.id); setDragCol(null); }}
                    onDragEnd={() => setDragCol(null)}
                  >
                    {col.id === 'selected' ? (
                      <div className="mdl-th-check">
                        <Checkbox checked={allChecked} indeterminate={someChecked} onChange={(v) => props.onHeaderCheck(v)} label="Select All Loaded Models" />
                        <i className="al-icon al-ico-dropdown-arrow drop-down" data-id="Checkbox Dropdown" onClick={(e) => setSelMenu(e.currentTarget)} />
                      </div>
                    ) : (
                      <div className="mdl-th">
                        {col.sortable ? (
                          <button className={`mdl-th__sort${order ? ' active' : ''}`} aria-label={`Sort by ${col.header}`} data-id={`sort-${col.id}`} onClick={(e) => props.onSort(col.id, e.shiftKey)}>
                            <Icon name={order === 1 ? 'al-ico-sort-asc' : order === -1 ? 'al-ico-sort-desc' : 'al-ico-sort-off'} size="sm" />
                          </button>
                        ) : null}
                        <span className="mdl-th__title" title={col.metadataKey ? `metadata.${col.metadataKey}` : col.header}>{col.header}</span>
                        {col.filterable ? (
                          <button className={`mdl-th__filter${active ? ' active' : ''}`} aria-label={`Filter ${col.header}`} data-id={`filter-${col.id}`} onClick={(e) => setFilterCol({ col, el: e.currentTarget })}>
                            <Icon name="al-ico-filter" size="sm" />
                          </button>
                        ) : null}
                      </div>
                    )}
                    {col.id !== 'selected' ? <span className="mdl-th__resize" onMouseDown={(e) => startResize(col, e)} onClick={(e) => e.stopPropagation()} /> : null}
                  </th>
                );
              })}
            </tr>
          </thead>
          <tbody>
            {models.map((model, index) => (
              <tr
                key={model.id}
                className={`mdl-row${index % 2 ? ' even' : ''}${model.id === selectedId ? ' selected' : ''}${props.contextId === model.id ? ' context' : ''}`}
                data-id="modelRow"
                tabIndex={0}
                onClick={() => props.onRowClick(model)}
                onDoubleClick={() => props.onRowDoubleClick(model)}
                onContextMenu={(e) => { e.preventDefault(); props.onContext(model, { x: e.clientX, y: e.clientY }); }}
              >
                {cols.map((col, ci) => (
                  <td key={col.id} className={col.id === 'selected' ? 'selected-col' : ''}>
                    <Cell col={col} model={model} checked={checked.has(model.id)} onCheck={props.onCheck} />
                    {ci === cols.length - 1 ? <button className="mdl-row-menu" aria-label="Model menu" data-id="rowMenu" onClick={(e) => { e.stopPropagation(); props.onRowMenu(model, e.currentTarget); }}><Icon name="al-ico-dots-v-menu" size="sm" /></button> : null}
                  </td>
                ))}
              </tr>
            ))}
          </tbody>
        </table>
        {props.loading ? <div className="mdl-loading-row"><span className="spinner" /></div> : null}
        {noData}
      </div>
      <Popup anchor={selMenu} onClose={() => setSelMenu(null)} className="mdl-ctx">
        <div className="mdl-menu-title">Select from project</div>
        <MenuItem dataId="All Option" onClick={() => { setSelMenu(null); props.onSelectAll('all'); }}>All</MenuItem>
        <MenuItem dataId="None Option" onClick={() => { setSelMenu(null); props.onSelectAll('none'); }}>None</MenuItem>
        <MenuItem dataId="All Matching Filter Option" onClick={() => { setSelMenu(null); props.onSelectAll('filtered'); }}>All matching filter</MenuItem>
      </Popup>
      {filterCol ? <FilterMenu col={filterCol.col} anchor={filterCol.el} onClose={() => setFilterCol(null)} filters={filters} options={options} onChange={props.onFilter} /> : null}
    </div>
  );
}

function Cell({ col, model, checked, onCheck }: { col: ColDef; model: ModelRow; checked: boolean; onCheck: TableProps['onCheck'] }) {
  switch (col.id) {
    case 'selected': return <Checkbox checked={checked} onChange={(v, e) => onCheck(model, v, e)} />;
    case 'id': return <span className="ellipsis" title={model.id}>{model.id}</span>;
    case 'name':
      return (
        <div className="mdl-name">
          <span className="model-name ellipsis" title={model.name}>{model.name}</span>
          {model.system_tags?.includes('shared') ? <Icon name="al-ico-link" size="sm" className="ms-2" /> : null}
        </div>
      );
    case 'tags': return <TagList tags={model.tags} sysTags={sysTagsOf(model)} />;
    case 'users': return <span className="ellipsis" title={model.user?.name ?? 'Unknown User'}>{model.user?.name ?? 'Unknown User'}</span>;
    case 'project.name': return <span className="ellipsis" title={model.project?.name}>{model.project?.name}</span>;
    case 'task.name': return <span className="ellipsis" title={model.task?.name}>{model.task?.name}</span>;
    case 'ready': return <StatusLabel ready={model.ready} />;
    case 'last_update': return <span className="ellipsis" title={formatDate(model.last_update)}>{formatRelative(model.last_update)}</span>;
    case 'comment': return <span className="ellipsis" title={model.comment}>{model.comment}</span>;
    case 'framework': return <span className="ellipsis">{model.framework}</span>;
    default: {
      if (col.metadataKey) {
        const v = model.metadata?.[col.metadataKey]?.value;
        return <span className="ellipsis" title={v}>{v}</span>;
      }
      return <span className="ellipsis">{displayValue(model[col.id])}</span>;
    }
  }
}
