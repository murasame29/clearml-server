import { useMemo, useState } from 'react';
import { Icon } from './parts';

export type GroupedList = Record<string, Record<string, unknown>>;

/** Groups metric/variant pairs by metric, with the metric itself as a selectable entry. */
export function buildMetricsList(metrics: { metric: string; variant: string }[]): GroupedList {
  return metrics.reduce<GroupedList>((acc, { metric, variant }) => {
    acc[metric] = { ...(acc[metric] ?? {}), [variant]: {} };
    return acc;
  }, {});
}

/** Lists "metric - variant" entries without grouping. */
export function buildMetricsListFlat(metrics: { metric: string; variant: string }[]): GroupedList {
  return metrics.reduce<GroupedList>((acc, { metric, variant }) => {
    acc[`${metric} - ${variant}`] = {};
    return acc;
  }, {});
}

function filterList(list: GroupedList, term: string): GroupedList {
  if (!term) return list;
  const needle = term.toLowerCase();
  const filtered: GroupedList = {};
  Object.keys(list).forEach((key) => {
    if (key.toLowerCase().includes(needle)) filtered[key] = list[key];
    else {
      const sub: Record<string, unknown> = {};
      Object.keys(list[key]).forEach((subKey) => { if (subKey.toLowerCase().includes(needle)) sub[subKey] = list[key][subKey]; });
      if (Object.keys(sub).length > 0) filtered[key] = sub;
    }
  });
  return filtered;
}

type Props = {
  list: GroupedList;
  nested: boolean;
  checked: string[];
  searchTerm: string;
  placeholder?: string;
  title?: string;
  onSearch: (term: string) => void;
  onChange: (checked: string[]) => void;
  onSelectItem?: (id: string) => void;
};

/** Searchable checkbox list of metrics grouped by metric. */
export function SelectableGroupedFilterList({ list, nested, checked, searchTerm, placeholder = 'Find scalars', title, onSearch, onChange, onSelectItem }: Props) {
  const [open, setOpen] = useState<Set<string>>(() => new Set());
  const listNested = useMemo<GroupedList>(() => (nested ? list : Object.keys(list).reduce<GroupedList>((acc, key) => { acc[key] = {}; return acc; }, {})), [list, nested]);
  const filtered = useMemo(() => filterList(listNested, searchTerm), [listNested, searchTerm]);
  const allStrings = useMemo(() => Object.keys(listNested).flatMap((key) => [key, ...Object.keys(list[key] ?? {}).map((item) => key + item)]), [listNested, list]);
  const filteredStrings = useMemo(() => {
    const needle = searchTerm.toLowerCase();
    return Object.keys(filtered).flatMap((key) => [key, ...Object.keys(list[key] ?? {}).filter((item) => key.toLowerCase().includes(needle) || item.toLowerCase().includes(needle)).map((item) => key + item)]);
  }, [filtered, list, searchTerm]);
  const allSelected = allStrings.every((item) => checked.includes(item));
  const allFilteredSelected = filteredStrings.every((item) => checked.includes(item));

  const shouldHideParent = (parent: string, next: string[]) => !Object.keys(list[parent] ?? {}).some((item) => next.includes(parent + item));

  const toggleItem = (path: string, parent: string) => {
    const toggled = checked.includes(path) ? checked.filter((item) => item !== path) : [...checked, path];
    if (shouldHideParent(parent, toggled)) onChange(toggled.filter((item) => item !== parent));
    else onChange(toggled.includes(parent) ? toggled : [...toggled, parent]);
  };

  const toggleGroup = (key: string) => {
    const full = Object.keys(listNested[key] ?? {});
    const variants = full.map((item) => key + item);
    const expandable = full.length > 1;
    const hideAllMode = expandable ? variants.some((item) => checked.includes(item)) : checked.includes(key);
    if (hideAllMode) onChange(checked.filter((item) => item !== key && !variants.includes(item)));
    else onChange(Array.from(new Set([...checked, key, ...variants])));
  };

  const toggleAll = () => onChange(allSelected ? [] : allStrings);
  const toggleMatching = () => {
    if (allFilteredSelected) onChange(checked.filter((item) => !filteredStrings.includes(item)));
    else onChange(Array.from(new Set([...checked, ...filteredStrings])));
  };

  return (
    <div className="cmp-metric-list">
      {title ? <div className="d-flex justify-content-between mb-2"><span className="font-weight-bold">{title}</span></div> : null}
      <div className="underline-search">
        <input value={searchTerm} onChange={(event) => onSearch(event.target.value)} placeholder={placeholder} />
        {searchTerm ? <i className="al-icon al-ico-dialog-x pointer" onClick={() => onSearch('')} /> : <Icon name="search" />}
      </div>
      <div className="toggle-all-text">
        {searchTerm
          ? <span onClick={toggleMatching} data-id="hideShowMatchingButton">{allFilteredSelected ? 'Hide matching' : 'Show matching'}</span>
          : <span onClick={toggleAll} data-id="hideShowAllButton">{allSelected ? 'Hide all' : 'Show all'}</span>}
      </div>
      <div className="grouped-list" data-id="toggleGraphList">
        {Object.keys(filtered).map((key) => {
          const fullChildren = Object.keys(listNested[key] ?? {});
          const children = Object.keys(filtered[key]);
          const expandable = fullChildren.length > 1;
          const expanded = expandable && (open.has(key) || Boolean(searchTerm));
          const names = [key, ...fullChildren.map((child) => key + child)];
          const parentUnchecked = !names.some((name) => checked.includes(name));
          const displayName = fullChildren.length > 1 || !children[0] ? key : `${key} - ${children[0]}`;
          const on = expandable ? children.some((child) => checked.includes(key + child)) : checked.includes(key);
          return (
            <div key={key}>
              {expandable ? (
                <div className={`panel parent-node${expanded ? ' expanded' : ''}${parentUnchecked ? ' unchecked' : ''}`} onClick={() => setOpen((state) => { const next = new Set(state); if (next.has(key)) next.delete(key); else next.add(key); return next; })}>
                  <Icon name="next" size="sm" className="me-1 toggle-icon" />
                  <span className="ellipsis flex-grow-1 pe-1" title={displayName}>{displayName}</span>
                  <button type="button" className="cmp-icon-button sm" data-id="showHideGraphList" onClick={(event) => { event.stopPropagation(); toggleGroup(key); }}>
                    <Icon name={on ? 'show' : 'hide'} />
                  </button>
                </div>
              ) : (
                <div className="panel parent-node2">
                  <span className={`ellipsis flex-grow-1${on ? '' : ' unchecked'}`} title={displayName} onClick={() => onSelectItem?.(key)} data-id="toggleGraphItems">{displayName}</span>
                  <button type="button" className="cmp-icon-button sm" data-id="showHideGraphList" onClick={(event) => { event.stopPropagation(); toggleGroup(key); }}>
                    <Icon name={on ? 'show' : 'hide'} />
                  </button>
                </div>
              )}
              {expanded ? children.map((child, index) => {
                const path = key + child;
                const childOn = checked.includes(path);
                return (
                  <div key={child} className={`panel child-node${index === children.length - 1 ? ' last-child' : ''}`}>
                    <span className={`ellipsis flex-grow-1${childOn ? '' : ' unchecked'}`} title={child} onClick={() => onSelectItem?.(path)} data-id="toggleGraphItems">{child}</span>
                    <button type="button" className="cmp-icon-button sm" data-id="showHideGraphList" onClick={(event) => { event.stopPropagation(); toggleItem(path, key); }}>
                      <Icon name={childOn ? 'show' : 'hide'} />
                    </button>
                  </div>
                );
              }) : null}
            </div>
          );
        })}
      </div>
    </div>
  );
}
