import { useEffect, useMemo, useState } from 'react';
import { useDebouncedValue } from './ui';
import { useQuery } from '@tanstack/react-query';
import { useNavigate } from 'react-router-dom';
import { api } from '../lib/api';
import { formatRelative } from '../lib/format';
import { routes } from '../lib/routes';

// Port of the official dashboard-search dialog (dashboard-search.effects.ts).
type TabId = 'projects' | 'datasets' | 'tasks' | 'models' | 'pipelines' | 'reports' | 'endpoints';

type Result = { id: string; name: string; path?: string; updated?: string; user?: string; link: string; icon: string };

type Entity = { id: string; name?: string; basename?: string; last_update?: string; last_change?: string; created?: string; user?: { name?: string }; project?: { id?: string; name?: string } };

const PAGE_SIZE = 10;
const tabs: { id: TabId; label: string }[] = [
  { id: 'projects', label: 'PROJECTS' },
  { id: 'datasets', label: 'DATASETS' },
  { id: 'tasks', label: 'TASKS' },
  { id: 'models', label: 'MODELS' },
  { id: 'pipelines', label: 'PIPELINES' },
  { id: 'reports', label: 'REPORTS' },
  { id: 'endpoints', label: 'ENDPOINTS' },
];

function escapeRegex(value: string): string {
  return value.replace(/[.*+?^${}()|[\]\\]/g, '\\$&');
}

function anyFilter(query: string, regExp: boolean, fields: string[]) {
  return query ? { _any_: { pattern: regExp ? query : escapeRegex(query), fields } } : {};
}

async function search(tab: TabId, query: string, regExp: boolean, users: string[]): Promise<Result[]> {
  const userFilter = users.length ? { user: users } : {};
  const common = { page: 0, page_size: PAGE_SIZE };
  const fromProject = (item: Entity, link: string, icon: string): Result => ({
    id: item.id, name: item.basename || item.name || item.id, path: item.name, updated: item.last_update ?? item.created, user: item.user?.name, link, icon,
  });
  const fromTask = (item: Entity, link: string, icon: string): Result => ({
    id: item.id, name: item.name || item.id, path: item.project?.name, updated: item.last_update ?? item.last_change, user: item.user?.name, link, icon,
  });
  switch (tab) {
    case 'projects':
    case 'datasets':
    case 'pipelines': {
      const systemTags = tab === 'projects' ? ['-pipeline', '-dataset'] : [tab === 'datasets' ? 'dataset' : 'pipeline'];
      const data = await api<{ projects: Entity[] }>('projects.get_all_ex', {
        ...common, ...anyFilter(query, regExp, ['basename', 'id']), ...(users.length ? { active_users: users } : {}),
        system_tags: systemTags, search_hidden: tab !== 'projects', order_by: ['-last_update'],
        only_fields: ['name', 'basename', 'company', 'user.name', 'created', 'last_update'],
      });
      const link = tab === 'projects' ? '/projects/' : tab === 'datasets' ? '/datasets/simple/' : '/pipelines/';
      const icon = tab === 'projects' ? 'al-ico-project-path' : tab === 'datasets' ? 'al-ico-datasets' : 'al-ico-pipelines';
      return (data.projects ?? []).map((item) => fromProject(item, `${link}${item.id}`, icon));
    }
    case 'tasks': {
      const data = await api<{ tasks: Entity[] }>('tasks.get_all_ex', {
        ...common, ...anyFilter(query, regExp, ['name', 'id']), ...userFilter, order_by: ['-last_update'],
        type: ['__$not', 'annotation_manual', '__$not', 'annotation', '__$not', 'dataset_import'],
        system_tags: ['-archived', '-pipeline', '-dataset'],
        only_fields: ['name', 'type', 'status', 'last_update', 'user.name', 'project.name'],
      });
      return (data.tasks ?? []).map((item) => fromTask(item, routes.task(item.id), 'al-ico-type-training'));
    }
    case 'models': {
      const data = await api<{ models: Entity[] }>('models.get_all_ex', {
        ...common, ...anyFilter(query, regExp, ['name', 'id']), ...userFilter, order_by: ['-last_change'],
        system_tags: ['-archived'],
        only_fields: ['name', 'created', 'last_change', 'user.name', 'project.name'],
      });
      return (data.models ?? []).map((item) => fromTask(item, routes.model(item.id), 'al-ico-model'));
    }
    case 'reports': {
      const data = await api<{ tasks: Entity[] }>('reports.get_all_ex', {
        ...common, ...anyFilter(query, regExp, ['id', 'name', 'tags', 'project', 'comment', 'report']), ...userFilter,
        order_by: ['-last_update'], system_tags: ['-archived'],
        only_fields: ['name', 'last_update', 'user.name', 'project.name'],
      });
      return (data.tasks ?? []).map((item) => fromTask(item, routes.report(item.id), 'al-ico-reports'));
    }
    case 'endpoints': {
      const data = await api<{ endpoints?: { id?: string; endpoint?: string; url?: string; model?: string; last_update?: string }[] }>('serving.get_endpoints', {});
      const pattern = query ? safeRegExp(regExp ? query : escapeRegex(query)) : null;
      return (data.endpoints ?? [])
        .filter((item) => !pattern || pattern.test(item.endpoint ?? '') || pattern.test(item.model ?? ''))
        .slice(0, PAGE_SIZE)
        .map((item) => ({ id: item.id ?? item.endpoint ?? '', name: item.endpoint ?? '', path: item.model, updated: item.last_update, link: '/endpoints/active', icon: 'al-ico-model-endpoints' }));
    }
  }
}

function safeRegExp(source: string): RegExp | null {
  try {
    return new RegExp(source, 'i');
  } catch {
    return null;
  }
}

const viewAll: Record<TabId, (query: string) => string> = {
  projects: () => '/projects',
  datasets: () => '/datasets',
  tasks: (query) => `${routes.tasks()}${query ? `?search=${encodeURIComponent(query)}` : ''}`,
  models: () => routes.models(),
  pipelines: () => '/pipelines',
  reports: () => '/reports',
  endpoints: () => '/endpoints/active',
};

type User = { id: string; name: string };

/** Global search across projects, tasks, models and other entities. */
export function GlobalSearchDialog({ onClose, initialQuery = '' }: { onClose: () => void; initialQuery?: string }) {
  const navigate = useNavigate();
  const [input, setInput] = useState(initialQuery);
  const [regExp, setRegExp] = useState(false);
  const [tab, setTab] = useState<TabId>('projects');
  const [showFilters, setShowFilters] = useState(true);
  const [users, setUsers] = useState<string[]>([]);
  const [addingUser, setAddingUser] = useState(false);

  const query = useDebouncedValue(input.trim(), 300);

  useEffect(() => {
    const onKeyDown = (event: KeyboardEvent) => { if (event.key === 'Escape') onClose(); };
    window.addEventListener('keydown', onKeyDown);
    return () => window.removeEventListener('keydown', onKeyDown);
  }, [onClose]);

  const regexError = useMemo(() => {
    if (!regExp || !query) return '';
    try { new RegExp(query); return ''; } catch { return 'Invalid regular expression'; }
  }, [regExp, query]);

  const results = useQuery({
    queryKey: ['global-search', tab, query, regExp, users],
    enabled: !regexError,
    queryFn: () => search(tab, query, regExp, users),
  });
  const allUsers = useQuery({
    queryKey: ['users', 'search-filter'],
    queryFn: async () => (await api<{ users: User[] }>('users.get_all_ex', { only_fields: ['id', 'name'], order_by: ['name'] })).users ?? [],
  });

  const go = (path: string) => { onClose(); void navigate(path); };
  const tabLabel = tabs.find((item) => item.id === tab)?.label ?? '';

  return (
    <div className="modal-backdrop" onMouseDown={(event) => event.target === event.currentTarget && onClose()}>
      <section className="modal global-search" role="dialog" aria-modal="true" aria-label="Search all">
        <button type="button" className="modal__close" onClick={onClose} aria-label="Close dialog"><span className="al-icon al-ico-dialog-x" /></button>
        <div className="global-search__bar">
          <div className={`global-search__input${regexError ? ' invalid' : ''}`}>
            <input
              autoFocus
              aria-label="Search all"
              placeholder="Type to search"
              value={input}
              onChange={(event) => setInput(event.target.value)}
              onKeyDown={(event) => { if (event.key === 'Enter') go(viewAll[tab](input.trim())); }}
            />
            <button type="button" className={`global-search__regex${regExp ? ' active' : ''}`} aria-pressed={regExp} title="Regular expression" onClick={() => setRegExp((value) => !value)}>.*</button>
          </div>
          <button type="button" className="icon-only" title="Search with API" aria-label="Search with API" onClick={() => go(viewAll[tab](input.trim()))}><span className="al-icon al-ico-code" /></button>
        </div>
        {regexError ? <div className="global-search__error" role="alert">{regexError}</div> : null}
        <div className="global-search__tabs-row">
          <nav className="global-search__tabs" role="tablist">
            {tabs.map((item) => (
              <button key={item.id} type="button" role="tab" aria-selected={tab === item.id} className={tab === item.id ? 'active' : ''} onClick={() => setTab(item.id)}>{item.label}</button>
            ))}
          </nav>
          <button type="button" className={`icon-only global-search__filter-toggle${users.length ? ' active' : ''}`} aria-label="Toggle filters" aria-pressed={showFilters} onClick={() => setShowFilters((value) => !value)}><span className="al-icon al-ico-filter" /></button>
        </div>
        <div className="global-search__body">
          <div className="global-search__results">
            <div className="global-search__heading">{query ? `${tabLabel} MATCHING "${query}"` : `RECENTLY UPDATED ${tabLabel}`}</div>
            {results.isLoading ? <div className="loading"><div className="spinner" /></div> : null}
            {results.error ? <div className="error-banner" role="alert">{String(results.error)}</div> : null}
            {results.data && !results.data.length ? <div className="global-search__empty">No results found</div> : null}
            {(results.data ?? []).map((item) => (
              <button key={item.id} type="button" className="global-search__result" onClick={() => go(item.link)}>
                <span className={`al-icon ${item.icon} global-search__result-icon`} />
                <span className="global-search__result-text">
                  <span className="global-search__result-name">{item.name}</span>
                  <span className="global-search__result-meta">
                    {item.path ? <span className="ellipsis">{item.path}</span> : null}
                    {item.updated ? <span>{formatRelative(item.updated)}</span> : null}
                    {item.user ? <span>{item.user}</span> : null}
                  </span>
                </span>
              </button>
            ))}
            {results.data?.length ? <button type="button" className="link-button global-search__view-all" onClick={() => go(viewAll[tab](query))}>View all results</button> : null}
          </div>
          {showFilters ? (
            <aside className="global-search__filters" aria-label="Search filters">
              <div className="global-search__filter-header">
                <span>Users</span>
                <button type="button" className="icon-only" aria-label="Add user filter" onClick={() => setAddingUser((value) => !value)}><span className="al-icon al-ico-add" /></button>
              </div>
              {addingUser ? (
                <select className="select" aria-label="User filter" value="" onChange={(event) => { if (event.target.value) setUsers([...users, event.target.value]); setAddingUser(false); }}>
                  <option value="">Select user</option>
                  {(allUsers.data ?? []).filter((user) => !users.includes(user.id)).map((user) => <option key={user.id} value={user.id}>{user.name}</option>)}
                </select>
              ) : null}
              {users.length ? (
                <div className="tag-list">
                  {users.map((id) => (
                    <button key={id} type="button" className="tag" onClick={() => setUsers(users.filter((value) => value !== id))} aria-label="Remove user filter">
                      {allUsers.data?.find((user) => user.id === id)?.name ?? id} ×
                    </button>
                  ))}
                </div>
              ) : <div className="global-search__filter-empty">No users selected</div>}
              <hr />
              <button type="button" className="global-search__clear" disabled={!users.length} onClick={() => setUsers([])}>Clear all filters</button>
            </aside>
          ) : null}
        </div>
      </section>
    </div>
  );
}
