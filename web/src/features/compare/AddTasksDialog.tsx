import { useEffect, useMemo, useRef, useState } from 'react';
import { createPortal } from 'react-dom';
import { useInfiniteQuery, useQuery } from '@tanstack/react-query';
import { api } from '../../lib/api';
import { agoText } from './CardList';
import { Icon, IconButton, StatusLabel, Toggle, showToast, useClickOutside } from './parts';

const COMPARE_LIMIT = 100;
const PAGE_SIZE = 50;

type Row = {
  id: string; name: string; type?: string; status?: string; tags?: string[]; system_tags?: string[];
  project?: { id?: string; name?: string }; user?: { id?: string; name?: string }; started?: string;
};

type Filters = { type: string[]; status: string[]; project: string[]; user: string[]; tags: string[] };
const EMPTY_FILTERS: Filters = { type: [], status: [], project: [], user: [], tags: [] };

const TYPES = ['training', 'testing', 'inference', 'data_processing', 'application', 'monitor', 'controller', 'optimizer', 'service', 'qc', 'custom'];
const STATUSES = ['created', 'queued', 'in_progress', 'stopped', 'published', 'publishing', 'closed', 'failed', 'completed', 'unknown'];
const STATUS_LABEL: Record<string, string> = { created: 'Draft', queued: 'Pending', in_progress: 'Running', stopped: 'Aborted', published: 'Published', publishing: 'Publishing', closed: 'Closed', failed: 'Failed', completed: 'Completed', unknown: 'Unknown' };
const TYPE_LABEL = (value: string) => value.replace(/_/g, ' ').replace(/^\w/, (char) => char.toUpperCase());

const FIELDS = ['name', 'type', 'status', 'tags', 'system_tags', 'project.name', 'user.name', 'started', 'last_update'];

type FilterOption = { value: string; label: string };

function FilterMenu({ title, options, value, onChange, searchable }: { title: string; options: FilterOption[]; value: string[]; onChange: (value: string[]) => void; searchable?: boolean }) {
  const [open, setOpen] = useState(false);
  const [search, setSearch] = useState('');
  const ref = useClickOutside<HTMLSpanElement>(open, () => setOpen(false));
  const shown = options.filter((option) => option.label.toLowerCase().includes(search.toLowerCase()));
  return (
    <span className="filter-wrap" ref={ref}>
      <i className={`al-icon al-ico-${value.length ? 'filter' : 'filter-outlined'} filter-icon${value.length ? ' active' : ''}`} title={`Filter ${title}`} onClick={() => setOpen((state) => !state)} />
      {open ? (
        <div className="cmp-filter-menu">
          {searchable ? <input autoFocus placeholder="Search" value={search} onChange={(event) => setSearch(event.target.value)} /> : null}
          <div className="list">
            {shown.map((option) => (
              <label key={option.value} className="item">
                <input type="checkbox" checked={value.includes(option.value)} onChange={() => onChange(value.includes(option.value) ? value.filter((item) => item !== option.value) : [...value, option.value])} />
                <span>{option.label}</span>
              </label>
            ))}
            {shown.length === 0 ? <div className="item empty">No options</div> : null}
          </div>
          {value.length ? <button type="button" className="cmp-text-button" onClick={() => onChange([])}>CLEAR</button> : null}
        </div>
      ) : null}
    </span>
  );
}

export function AddTasksDialog({ selected, onClose, onApply }: { projectId?: string; selected: string[]; onClose: () => void; onApply: (ids: string[]) => void }) {
  const [search, setSearch] = useState('');
  const [debounced, setDebounced] = useState('');
  const [archived, setArchived] = useState(false);
  const [filters, setFilters] = useState<Filters>(EMPTY_FILTERS);
  const [order, setOrder] = useState<string>('-started');
  const [checked, setChecked] = useState<string[]>(selected);
  const scroller = useRef<HTMLDivElement>(null);

  useEffect(() => {
    const timer = window.setTimeout(() => setDebounced(search), 300);
    return () => window.clearTimeout(timer);
  }, [search]);
  useEffect(() => {
    const onKey = (event: KeyboardEvent) => { if (event.key === 'Escape') onClose(); };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  }, [onClose]);

  const request = useMemo(() => ({
    order_by: [order],
    ...(debounced ? { _any_: { pattern: debounced.replace(/[.+?^*${}()|[\]\\]/g, '\\$&'), fields: ['id', 'name', 'comment', 'system_tags', 'models.output.model', 'models.input.model'] } } : {}),
    ...(filters.project.length ? { project: filters.project } : {}),
    ...(filters.type.length ? { type: filters.type } : {}),
    ...(filters.status.length ? { status: filters.status } : {}),
    ...(filters.user.length ? { user: filters.user } : {}),
    ...(filters.tags.length ? { tags: filters.tags } : {}),
    ...(archived ? {} : { system_tags: ['-archived'] }),
    only_fields: FIELDS,
  }), [order, debounced, filters, archived]);

  const tasks = useInfiniteQuery({
    queryKey: ['compare', 'add-dialog', request],
    initialPageParam: 0,
    queryFn: async ({ pageParam }) => {
      const data = await api<{ tasks: Row[] }>('tasks.get_all_ex', { ...request, page: pageParam, page_size: PAGE_SIZE });
      return data.tasks ?? [];
    },
    getNextPageParam: (last, pages) => (last.length < PAGE_SIZE ? undefined : pages.length),
  });

  const selectedRows = useQuery({
    queryKey: ['compare', 'add-dialog-selected', selected],
    queryFn: async () => {
      const data = await api<{ tasks: Row[] }>('tasks.get_all_ex', { id: selected, only_fields: FIELDS });
      return selected.map((id) => data.tasks.find((task) => task.id === id)).filter((task): task is Row => Boolean(task));
    },
  });

  const rows = useMemo(() => {
    const seen = new Set<string>();
    const out: Row[] = [];
    [...(selectedRows.data ?? []), ...(tasks.data?.pages.flat() ?? [])].forEach((row) => {
      if (!seen.has(row.id)) {
        seen.add(row.id);
        out.push(row);
      }
    });
    return out;
  }, [selectedRows.data, tasks.data]);

  const users = useQuery({
    queryKey: ['compare', 'users'],
    queryFn: async () => (await api<{ users: { id: string; name: string }[] }>('users.get_all_ex', { active_in_projects: [] })).users,
  });
  const projects = useQuery({
    queryKey: ['compare', 'projects-options'],
    queryFn: async () => (await api<{ projects: { id: string; name: string }[] }>('projects.get_all_ex', { page: 0, page_size: 200, only_fields: ['name'], search_hidden: false })).projects,
  });
  const tagsQuery = useQuery({
    queryKey: ['compare', 'tags-options'],
    queryFn: async () => (await api<{ tags: string[] }>('projects.get_task_tags', { projects: [] })).tags,
  });

  const toggleRow = (row: Row) => {
    setChecked((state) => {
      if (state.includes(row.id)) {
        if (state.length === 1) {
          showToast('Compare module should include at least one experiment');
          return state;
        }
        return state.filter((id) => id !== row.id);
      }
      if (state.length >= COMPARE_LIMIT) {
        showToast(`${COMPARE_LIMIT} or fewer experiments can be compared`);
        return state;
      }
      return [...state, row.id];
    });
  };

  const onScroll = () => {
    const element = scroller.current;
    if (element && element.scrollTop + element.clientHeight > element.scrollHeight - 200 && tasks.hasNextPage && !tasks.isFetchingNextPage) void tasks.fetchNextPage();
  };

  const sortBy = (field: string) => setOrder((current) => (current === field ? `-${field}` : current === `-${field}` ? field : `-${field}`));
  const sortIcon = (field: string) => (order === field ? 'upward' : order === `-${field}` ? 'downward' : null);
  const hasFilters = Object.values(filters).some((list) => list.length > 0);

  return createPortal(
    <div className="cmp-dialog-backdrop" onMouseDown={(event) => { if (event.target === event.currentTarget) onClose(); }}>
      <section className="cmp-dialog" role="dialog" aria-modal="true" aria-label="Select compared tasks">
        <IconButton icon="dialog-x" className="stick-to-corner" onClick={onClose} data-id="Cross" />
        <div className="dialog-title">Select compared tasks</div>
        <div className="dialog-content">
          <div className="search-row">
            <div className="cmp-search-box">
              <input placeholder="Start typing task name or ID to add to your comparison" value={search} onChange={(event) => setSearch(event.target.value)} />
              <Icon name="search" />
            </div>
            <div className="d-flex-center">
              <Toggle checked={archived} onChange={setArchived} label="Include Archived" />
              <IconButton icon={hasFilters ? 'filter' : 'filter-off'} title="Clear filters" disabled={!hasFilters} onClick={() => setFilters(EMPTY_FILTERS)} />
            </div>
          </div>
          <div className="cmp-add-table">
            <div className="thead">
              <span />
              <span className="th"><span className="sort" onClick={() => sortBy('type')}>{sortIcon('type') ? <Icon name={sortIcon('type') as string} size="sm" /> : <span className="sort-placeholder" />}TYPE</span>
                <FilterMenu title="type" options={TYPES.map((value) => ({ value, label: TYPE_LABEL(value) }))} value={filters.type} onChange={(type) => setFilters({ ...filters, type })} /></span>
              <span className="th"><span className="sort" onClick={() => sortBy('name')}>{sortIcon('name') ? <Icon name={sortIcon('name') as string} size="sm" /> : <span className="sort-placeholder" />}NAME</span></span>
              <span className="th">TAGS<FilterMenu title="tags" searchable options={(tagsQuery.data ?? []).map((value) => ({ value, label: value }))} value={filters.tags} onChange={(tags) => setFilters({ ...filters, tags })} /></span>
              <span className="th">STATUS<FilterMenu title="status" options={STATUSES.map((value) => ({ value, label: STATUS_LABEL[value] }))} value={filters.status} onChange={(status) => setFilters({ ...filters, status })} /></span>
              <span className="th">PROJECT<FilterMenu title="project" searchable options={(projects.data ?? []).map((project) => ({ value: project.id, label: project.name }))} value={filters.project} onChange={(project) => setFilters({ ...filters, project })} /></span>
              <span className="th">USER<FilterMenu title="user" searchable options={(users.data ?? []).map((user) => ({ value: user.id, label: user.name }))} value={filters.user} onChange={(user) => setFilters({ ...filters, user })} /></span>
              <span className="th"><span className="sort" onClick={() => sortBy('started')}>{sortIcon('started') ? <Icon name={sortIcon('started') as string} size="sm" /> : <span className="sort-placeholder" />}STARTED</span></span>
            </div>
            <div className="tbody" ref={scroller} onScroll={onScroll}>
              {rows.map((row) => (
                <div key={row.id} className={`tr${checked.includes(row.id) ? ' checked' : ''}`} onClick={() => toggleRow(row)}>
                  <span className="td check"><input type="checkbox" checked={checked.includes(row.id)} onChange={() => toggleRow(row)} onClick={(event) => event.stopPropagation()} /></span>
                  <span className="td type"><Icon name={row.type === 'controller' ? 'pipelines' : 'training'} />{TYPE_LABEL(row.type ?? 'training')}</span>
                  <span className="td name" title={row.name}>{row.name}</span>
                  <span className="td tags">{(row.system_tags ?? []).filter((tag) => tag === 'example' || tag === 'pipeline').map((tag) => <span key={tag} className="cmp-tag system">{tag}</span>)}{(row.tags ?? []).map((tag) => <span key={tag} className="cmp-tag" title={tag}>{tag}</span>)}</span>
                  <span className="td status"><StatusLabel status={row.status} /></span>
                  <span className="td project" title={row.project?.name}>{row.project?.name}</span>
                  <span className="td user">{row.user?.name}</span>
                  <span className="td started">{row.started ? agoText(row.started) : ''}</span>
                </div>
              ))}
              {tasks.isFetching ? <div className="tr loading">Loading…</div> : null}
              {!tasks.isFetching && rows.length === 0 ? <div className="tr loading">No tasks found</div> : null}
            </div>
          </div>
        </div>
        <div className="dialog-actions">
          <button type="button" className="cmp-outlined-button" onClick={onClose} data-id="CancelButton">CANCEL</button>
          <button type="button" className="cmp-flat-button" disabled={checked.length === 0} onClick={() => onApply(checked)} data-id="ApplyButton">APPLY</button>
        </div>
      </section>
    </div>,
    document.body,
  );
}
