import { useEffect, useRef, useState, type ReactNode } from 'react';
import { setShowOnlyUserWork, useShowOnlyUserWork } from '../../lib/workScope';
import { EXCLUDED_KEY, useProjectTags, useUsers, type SortField } from './api';
import { Menu, MenuDivider, MenuItem } from './widgets';

export type CardFilters = {
  tags: string[];
  tagsAll: boolean;
  users: string[];
  status: string[];
};

export const EMPTY_FILTERS: CardFilters = { tags: [], tagsAll: false, users: [], status: [] };

export type SortState = { field: SortField; desc: boolean };

export function nextSort(current: SortState, field: SortField): SortState {
  if (current.field === field) return { field, desc: !current.desc };
  return { field, desc: field === 'last_update' };
}

export function sortTitle(field: SortField) {
  return field.includes('name') ? 'NAME' : 'RECENT';
}

type StatusOption = { label: string; value: string };

function SubMenu({ label, active, children, onOpen }: { label: string; active: boolean; children: ReactNode; onOpen?: () => void }) {
  const [open, setOpen] = useState(false);
  return (
    <div className="pr-submenu">
      <button
        type="button"
        className={`pr-menu-item${open ? ' pr-menu-item--open' : ''}`}
        onClick={() => { setOpen((value) => { if (!value) onOpen?.(); return !value; }); }}
      >
        <span className={`al-icon ${active ? 'al-ico-success' : ''}`} />
        <span className="pr-menu-item__label">{label}</span>
        <span className="al-icon al-ico-caret-right pr-menu-item__check" />
      </button>
      {open ? <div className="pr-menu-panel pr-submenu__panel"><div className="pr-menu-content">{children}</div></div> : null}
    </div>
  );
}

function CheckList({ options, selected, supportExclude, onChange }: {
  options: Array<{ label: string; value: string }>;
  selected: string[];
  supportExclude?: boolean;
  onChange: (value: string[]) => void;
}) {
  const toggle = (value: string) => {
    const excluded = `${EXCLUDED_KEY}${value}`;
    if (selected.includes(value)) onChange(supportExclude ? selected.filter((item) => item !== value).concat(excluded) : selected.filter((item) => item !== value));
    else if (selected.includes(excluded)) onChange(selected.filter((item) => item !== excluded));
    else onChange([...selected, value]);
  };
  return (
    <div className="pr-check-list">
      {options.map((option) => {
        const state = selected.includes(option.value) ? 'on' : selected.includes(`${EXCLUDED_KEY}${option.value}`) ? 'off' : 'none';
        return (
          <button type="button" key={option.value} className="pr-check-item" onClick={() => toggle(option.value)}>
            <span className={`pr-checkbox pr-checkbox--${state}`}>
              {state === 'on' ? <span className="al-icon al-ico-sqr-ok" /> : state === 'off' ? <span className="al-icon al-ico-sqr-cancel" /> : <span className="al-icon al-ico-sqr-empty" />}
            </span>
            <span className="pr-check-item__label" title={option.label}>{option.label}</span>
          </button>
        );
      })}
    </div>
  );
}

export function FilterMenu({
  filters,
  onChange,
  statusOptions,
  tagOptions,
}: {
  filters: CardFilters;
  onChange: (filters: CardFilters) => void;
  statusOptions?: StatusOption[];
  tagOptions?: string[];
}) {
  const onlyMine = useShowOnlyUserWork();
  const projectTags = useProjectTags();
  const users = useUsers();
  const [tagSearch, setTagSearch] = useState('');
  const tags = (tagOptions ?? projectTags.data ?? []).filter((tag) => tag.toLowerCase().includes(tagSearch.toLowerCase()));
  const hasFilter = onlyMine || filters.tags.length > 0 || filters.users.length > 0 || filters.status.length > 0;
  return (
    <Menu
      className="pr-filter-menu"
      onOpenChange={(open) => { if (!open) setTagSearch(''); }}
      button={({ open, toggle }) => (
        <button className={`icon-button projects-filter-button${open ? ' menu-opened' : ''}`} aria-label="Filter" data-id="FilterMenuIcon" onClick={toggle}>
          <span className={hasFilter ? 'al-ico-filter-on' : 'al-ico-filter-off'} />
        </button>
      )}
    >
      <MenuItem label="My Work" icon={onlyMine ? 'al-ico-success' : ''} keepOpen dataId="MyWorkFilterOption" onClick={() => setShowOnlyUserWork(!onlyMine)} />
      <SubMenu label="Tags" active={filters.tags.length > 0}>
        <div className="pr-filter-search">
          <input value={tagSearch} onChange={(event) => setTagSearch(event.target.value)} autoComplete="off" aria-label="Search tags" data-id="tagSearchInputField" />
          {tagSearch ? <button type="button" onClick={() => setTagSearch('')} aria-label="Clear"><span className="al-icon al-ico-dialog-x" /></button> : <span className="al-icon al-ico-search" />}
        </div>
        <div className="pr-filter-type">
          <button type="button" className={filters.tagsAll ? '' : 'selected'} onClick={() => onChange({ ...filters, tagsAll: false })}>Any</button>
          <button type="button" className={filters.tagsAll ? 'selected' : ''} onClick={() => onChange({ ...filters, tagsAll: true })}>All</button>
        </div>
        <div className="pr-filter-results">
          <CheckList options={tags.map((tag) => ({ label: tag, value: tag }))} selected={filters.tags} supportExclude onChange={(value) => onChange({ ...filters, tags: value })} />
        </div>
        {tags.length > 0 ? <div className="pr-filter-explanation">Click to include tag. Click again to exclude.</div> : <div className="pr-filter-explanation">No tags</div>}
      </SubMenu>
      <SubMenu label="Users" active={filters.users.length > 0}>
        <div className="pr-filter-results">
          <CheckList
            options={(users.data ?? []).map((user) => ({ label: user.name || 'Unknown User', value: user.id }))}
            selected={filters.users}
            onChange={(value) => onChange({ ...filters, users: value })}
          />
        </div>
      </SubMenu>
      {statusOptions?.length ? (
        <SubMenu label="Status" active={filters.status.length > 0}>
          <CheckList options={statusOptions} selected={filters.status} onChange={(value) => onChange({ ...filters, status: value })} />
        </SubMenu>
      ) : null}
      <MenuDivider />
      <MenuItem
        label={<span className="pr-menu-item__clear">Clear all</span>}
        disabled={!hasFilter}
        keepOpen
        dataId="clearAllFilter"
        onClick={() => { setShowOnlyUserWork(false); onChange(EMPTY_FILTERS); }}
      />
    </Menu>
  );
}

export function SortMenu({ sort, onChange }: { sort: SortState; onChange: (field: SortField) => void }) {
  const title = sortTitle(sort.field);
  const order = sort.desc ? 'desc' : 'asc';
  return (
    <Menu
      button={({ open, toggle }) => (
        <button className={`projects-recent${open ? ' menu-opened' : ''}`} onClick={toggle} data-id="SortMenu">
          {title} <span className="al-ico-dropdown-arrow" />
        </button>
      )}
    >
      <MenuItem label="Recent" sortOrder={title === 'RECENT' && order} onClick={() => onChange('last_update')} dataId="Recent" />
      <MenuItem label="Name" sortOrder={title === 'NAME' && order} onClick={() => onChange('name')} />
    </Menu>
  );
}

export function CardSearch({ value, onChange, placeholder }: { value: string; onChange: (value: string) => void; placeholder: string }) {
  const [open, setOpen] = useState(Boolean(value));
  const input = useRef<HTMLInputElement>(null);
  useEffect(() => { if (open) input.current?.focus(); }, [open]);
  return (
    <>
      <button className="icon-button projects-search-button" aria-label="Search" onClick={() => setOpen(true)}>
        <span className="al-ico-search" />
      </button>
      {open ? (
        <div className="pr-search-wrap">
          <input
            ref={input}
            className="projects-search"
            value={value}
            onChange={(event) => onChange(event.target.value)}
            onBlur={() => { if (!value) setOpen(false); }}
            placeholder={placeholder}
            aria-label={placeholder}
          />
          {value ? <button type="button" className="pr-search-clear" aria-label="Clear search" onClick={() => { onChange(''); input.current?.focus(); }}><span className="al-icon al-ico-dialog-x" /></button> : null}
        </div>
      ) : null}
    </>
  );
}

export function useDebounced<T>(value: T, delay = 300): T {
  const [state, setState] = useState(value);
  useEffect(() => {
    const timer = window.setTimeout(() => setState(value), delay);
    return () => window.clearTimeout(timer);
  }, [value, delay]);
  return state;
}
