import { useState } from 'react';
import { ColumnFilter, Popover } from './ColumnFilter';
import type { FilterValue, TableFilters, TaskCol } from './model';
import { useDebouncedValue } from '../../components/ui';
import { useFilterOptions } from './TasksTable';

type Props = {
  cols: TaskCol[];
  filters: TableFilters;
  projectId?: string;
  archived: boolean;
  onFilter: (colId: string, value: FilterValue, matchMode?: 'AND' | 'OR') => void;
  onClearAll: () => void;
};

// Official sm-table-card-filter: a filter button whose menu lists the showInCardFilters columns, each opening its option list.
/** Filter menu of the task cards view. */
export function TaskCardFilter({ cols, filters, projectId, archived, onFilter, onClearAll }: Props) {
  const [anchor, setAnchor] = useState<DOMRect | null>(null);
  const [active, setActive] = useState<{ col: TaskCol; top: number } | null>(null);
  const [search, setSearch] = useState('');
  const debounced = useDebouncedValue(search);
  const { options, loading, noMore, loadMore } = useFilterOptions(active?.col, projectId, archived, debounced);
  const columns = cols.filter((col) => col.showInCardFilters);
  const isFiltering = Object.values(filters).some((filter) => filter.value.length > 0);
  const close = () => { setAnchor(null); setActive(null); setSearch(''); };
  const open = (col: TaskCol, top: number) => { setSearch(''); setActive({ col, top }); };
  return (
    <div className={`tk-card-filter ${isFiltering ? 'active' : 'deactive'}`} data-id="Detailed View Filter">
      <button
        type="button"
        className={`tk-header-icon${anchor ? ' menu-opened' : ''}`}
        data-id="filterIcon"
        title="Filter"
        aria-label="Filter"
        onClick={(event) => (anchor ? close() : setAnchor(event.currentTarget.getBoundingClientRect()))}
      >
        <span className={`al-icon ${isFiltering ? 'al-ico-filter-on' : 'al-ico-filter-off'}`}><span className="path1" /><span className="path2" /></span>
      </button>
      {anchor ? (
        <Popover anchorRect={anchor} onClose={close} className="table-card-filter-menu">
          {columns.map((col) => (
            <button
              type="button"
              key={col.id}
              data-id="filterButton"
              className={`tk-menu__item tk-card-filter__item${active?.col.id === col.id ? ' open' : ''}`}
              onClick={(event) => open(col, event.currentTarget.offsetTop)}
            >
              <span className="al-icon al-ico-completed sm" style={{ visibility: filters[col.id]?.value.length ? 'visible' : 'hidden' }} />
              <span className="tk-menu__text">{col.header}</span>
              <span className="al-icon al-ico-dropdown-arrow sm tk-card-filter__arrow" />
            </button>
          ))}
          <hr />
          <button type="button" className="tk-menu__item" data-id="clearAllButton" disabled={!isFiltering} onClick={() => { onClearAll(); close(); }}>
            <span className="tk-menu__text">Clear all</span>
          </button>
          {active ? (
            <div className="tk-menu tk-card-filter__sub" style={{ top: active.top }}>
              <ColumnFilter
                col={active.col}
                value={filters[active.col.id]?.value ?? []}
                options={options}
                loading={loading}
                search={search}
                onSearch={setSearch}
                matchMode={filters[active.col.id]?.matchMode}
                onMatchMode={(mode) => onFilter(active.col.id, filters[active.col.id]?.value ?? [], mode)}
                onChange={(next) => onFilter(active.col.id, next, filters[active.col.id]?.matchMode)}
                noMore={noMore}
                onLoadMore={loadMore}
              />
            </div>
          ) : null}
        </Popover>
      ) : null}
    </div>
  );
}
