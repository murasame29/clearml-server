import { useCallback, useEffect, useMemo, useRef, useState, type ReactNode } from 'react';
import { Navigate, useNavigate, useParams } from 'react-router-dom';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { useShowOnlyUserWork, setShowOnlyUserWork } from '../../../lib/workScope';
import { useAuth } from '../../../lib/auth';
import {
  deleteProject,
  fetchFeatureProjects,
  fetchProjectName,
  fetchProjectTags,
  fetchUsers,
  isExample,
  updateProject,
  validateDelete,
  EXCLUDE,
  type DeleteStats,
  type FeatureProject,
} from './api';
import { ConfirmDialog, DeleteDialog, EmptyStateContent, NewEntityDialog } from './Dialogs';
import { KINDS, PAGE_SIZE, getDefaultNested, kindRoutes, setDefaultNested, type Kind } from './kinds';
import { RunPipelineDialog, type RunResult } from './RunDialog';
import { startPipeline } from './ops';
import { EmptyTags, MenuButton, Tag, ToggleGroup, timeAgo, type MenuItem } from './ui';
import { errorMessage } from '../../../lib/json';
import { scaleBytes } from '../../../lib/format';

const cleanPath = (name: string, showLast = true) => {
  const clean = name.replace('.datasets/', '').replace('.pipelines/', '').replace('/.reports', '').replace('.reports', 'Root project');
  return showLast ? clean : clean.substring(0, clean.lastIndexOf('/'));
};
const shortName = (name: string) => {
  const short = name.substring(name.lastIndexOf('/') + 1);
  return (name.startsWith('[') && !short.startsWith('[') ? '[' : '') + short;
};

function formatSize(bytes?: number | null): string {
  if (bytes == null || Number.isNaN(bytes)) return 'N/A';
  const { value, unit } = scaleBytes(bytes);
  return `${Number(value.toFixed(1))}${unit}`;
}

type CounterType = 'empty' | 'running' | 'pending' | 'completed' | 'failed' | 'total';

function Counter({ value, label, type = 'empty', underLabel }: { value?: number | string | null; label: string; type?: CounterType; underLabel?: string }) {
  const text = value == null ? '0' : typeof value === 'number' && value >= 100000 ? `${Math.round(value / 1000)}K` : String(value);
  const size = text.length > 4 ? 14 : text.length > 3 ? 17 : 23;
  return (
    <div className="dp-counter">
      <div className={`dp-counter__circle ${type}`} data-id="cardStats">
        <div className="dp-counter__value" style={{ fontSize: size }}>{text}</div>
      </div>
      <div className="dp-counter__label">{label}</div>
      {underLabel ? <div className="dp-counter__label leave-space">{underLabel}</div> : null}
    </div>
  );
}

function MultiCounter({ label, items }: { label: string; items: { value: string; label: string }[] }) {
  return (
    <div className="dp-counter">
      <div className="dp-counter__circle multi" data-id="cardStats">
        {items.map((item) => (
          <div key={item.label}>
            <div className={`dp-counter__sub${item.value === 'N/A' ? ' no-value' : ''}`}>{item.value}</div>
            <div className="dp-counter__sublabel">{item.label}</div>
          </div>
        ))}
      </div>
      <div className="dp-counter__label">{label}</div>
    </div>
  );
}

function InlineName({ editing, initial, onCommit, onCancel, children }: { editing: boolean; initial: string; onCommit: (value: string) => void; onCancel: () => void; children: ReactNode }) {
  const [value, setValue] = useState(initial);
  useEffect(() => setValue(initial), [initial, editing]);
  const valid = value.trim().length >= 1 && !value.includes('/');
  if (!editing) return <>{children}</>;
  return (
    <span className="dp-inline-edit" onClick={(event) => event.stopPropagation()}>
      <input
        className="dp-inline-edit__input"
        autoFocus
        value={value}
        data-id="renameInput"
        onChange={(event) => setValue(event.target.value)}
        onKeyDown={(event) => {
          if (event.key === 'Enter' && valid) onCommit(value.trim());
          if (event.key === 'Escape') onCancel();
        }}
      />
      <button type="button" className="al-icon al-ico-success dp-inline-edit__ok" disabled={!valid} aria-label="Apply" onClick={() => onCommit(value.trim())} />
      <button type="button" className="al-icon al-ico-dialog-x dp-inline-edit__cancel" aria-label="Cancel" onClick={onCancel} />
    </span>
  );
}

function TagList({ tags, onRemove }: { tags?: string[]; onRemove?: (tag: string) => void }) {
  return (
    <div className="dp-taglist">
      {(tags ?? []).map((tag) => <Tag key={tag} caption={tag} onRemove={onRemove ? () => onRemove(tag) : undefined} />)}
    </div>
  );
}

type CardMenuProps = {
  kind: Kind;
  project: FeatureProject;
  allTags: string[];
  onRename: () => void;
  onClone?: () => void;
  onDelete: () => void;
  onAddTag: (tag: string) => void;
};

function CardMenu({ kind, project, allTags, onRename, onClone, onDelete, onAddTag }: CardMenuProps) {
  const items: MenuItem[] = [
    ...(kind === 'pipelines' && onClone ? [{ label: 'Clone', icon: 'al-ico-add', onClick: onClone, testId: 'runInNewPipelineButton' }] : []),
    { label: 'Rename', icon: 'al-ico-edit', onClick: onRename, testId: 'renameButton' },
    {
      label: 'Add Tag',
      icon: 'al-ico-tag',
      testId: 'addTagButton',
      children: [
        {
          render: () => <TagPicker allTags={allTags} current={project.tags ?? []} onPick={onAddTag} />,
        },
      ],
    },
    { divider: true },
    { label: 'Delete', icon: 'al-ico-trash', onClick: onDelete, testId: 'deleteButton' },
  ];
  return (
    <MenuButton className="dp-card__menu al-icon al-ico-bars-menu" items={items} title="Card menu" testId={kind === 'datasets' ? 'datasetCardMenu' : 'pipelineCardMenu'} align="end">
      {null}
    </MenuButton>
  );
}

/** Tag picker for dataset and pipeline cards. */
export function TagPicker({ allTags, current, onPick }: { allTags: string[]; current: string[]; onPick: (tag: string) => void }) {
  const [text, setText] = useState('');
  const options = allTags.filter((tag) => !current.includes(tag) && tag.toLowerCase().includes(text.toLowerCase()));
  const canNew = text.trim() && !allTags.includes(text.trim()) && !current.includes(text.trim());
  return (
    <div className="dp-tagpicker">
      <input className="input" value={text} onChange={(event) => setText(event.target.value)} placeholder="Search or add tag" data-id="tagSearchInputField" onKeyDown={(event) => {
        if (event.key === 'Enter' && canNew) onPick(text.trim());
      }} />
      <div className="dp-tagpicker__list">
        {canNew ? <button type="button" className="dp-menu__item" onClick={() => onPick(text.trim())}><span className="al-icon al-ico-add" />New tag: {text.trim()}</button> : null}
        {options.map((tag) => (
          <button type="button" key={tag} className="dp-menu__item" onClick={() => onPick(tag)}><Tag caption={tag} /></button>
        ))}
        {!canNew && options.length === 0 ? <div className="dp-tagpicker__empty">No tags</div> : null}
      </div>
    </div>
  );
}

function FeatureCard({
  kind, project, nested, allTags, hideMenu, hidePathIcon, onClick, onRename, onClone, onDelete, onAddTag, onRemoveTag, onSubProject,
}: {
  kind: Kind;
  project: FeatureProject;
  nested: boolean;
  allTags: string[];
  hideMenu: boolean;
  hidePathIcon: boolean;
  onClick: (project: FeatureProject) => void;
  onRename: (project: FeatureProject, name: string) => void;
  onClone: (project: FeatureProject) => void;
  onDelete: (project: FeatureProject) => void;
  onAddTag: (project: FeatureProject, tag: string) => void;
  onRemoveTag: (project: FeatureProject, tag: string) => void;
  onSubProject: (project: FeatureProject, sub: { id: string; name: string }) => void;
}) {
  const [editing, setEditing] = useState(false);
  const [tab, setTab] = useState<1 | 2>(1);
  const info = KINDS[kind];
  const subProjects = (project.sub_projects ?? []).filter((sub) => !sub.name.includes('.pipelines') && !sub.name.includes('.datasets') && !sub.name.includes('.reports'));
  const status = project.stats?.active?.status_count ?? {};
  const example = !project.isRoot && isExample(project);
  const base = project.basename ?? shortName(project.name);
  const path = cleanPath(project.name, false);
  const title = nested ? base : shortName(project.name);

  const body = nested
    ? kind === 'pipelines' ? (
        <>
          <Counter value={project.stats?.active?.status_count?.in_progress ?? 0} label="RUNNING" type={project.stats?.active?.status_count?.in_progress === 0 ? 'empty' : 'running'} />
          <Counter value={project.stats?.active?.completed_tasks_24h ?? 0} label="COMPLETED" underLabel="(24 hrs)" type={project.stats?.active?.completed_tasks_24h === 0 ? 'empty' : 'completed'} />
          <Counter value={status.failed} label="FAILED" type={status.failed ? 'failed' : 'empty'} />
        </>
      ) : (
        <>
          <Counter value={project.stats?.datasets?.count ?? 0} label="DATASETS" type={project.stats?.datasets?.count === 0 ? 'empty' : 'pending'} />
          <div className="dp-counter">
            <div className="dp-counter__circle multi tags">
              <div className="dp-counter__tags">
                {(project.stats?.datasets?.tags?.length ?? 0) > 0 ? <TagList tags={project.stats?.datasets?.tags} /> : <EmptyTags />}
              </div>
            </div>
            <div className="dp-counter__label">TAGS IN USE</div>
          </div>
        </>
      )
    : kind === 'pipelines' ? (
        <>
          <Counter value={status.in_progress} label="RUNNING" type={status.in_progress ? 'running' : 'empty'} />
          <Counter value={status.queued} label="PENDING" type={status.queued ? 'pending' : 'empty'} />
          <Counter value={status.completed} label="COMPLETED" type={status.completed ? 'completed' : 'empty'} />
          <Counter value={status.failed} label="FAILED" type={status.failed ? 'failed' : 'empty'} />
        </>
      ) : (
        <>
          <Counter value={project.stats?.active?.total_tasks} label="VERSIONS" />
          <MultiCounter
            label="LATEST VERSION"
            items={[
              { value: project.dataset_stats?.file_count != null ? String(project.dataset_stats.file_count) : 'N/A', label: 'FILES' },
              { value: formatSize(project.dataset_stats?.total_size), label: 'SIZE' },
            ]}
          />
        </>
      );

  return (
    <div
      className={`dp-card${nested ? ' dp-card--nested' : ''}`}
      data-id="projectCard"
      onClick={() => onClick(project)}
    >
      {nested ? (
        <div className="dp-card__folder-tab" onClick={(event) => event.stopPropagation()}>
          <div className={`dp-card__tab1${subProjects.length ? '' : ' single'}`} onClick={() => setTab(1)}>
            <svg width="64" height="20" viewBox="0 0 64 20" aria-hidden="true">
              {subProjects.length ? <path className="dp-tab dp-tab--2" d="M30.06,0H64V20H30.06C29.93,19.78,30.06,11.93,30.06,0Z" /> : null}
              <path className="dp-tab" d="M35.61,0H6A6,6,0,0,0,0,6V20H60C44.82,12.36,49.37,0,35.61,0Z" />
            </svg>
          </div>
          {subProjects.length ? (
            <>
              <div className={`dp-card__tab2 text${tab === 2 ? ' active' : ''}`} onClick={() => setTab(2)}>{subProjects.length} sub projects</div>
              <div className={`dp-card__tab2${tab === 2 ? ' active' : ''}`} onClick={() => setTab(2)}>
                <svg width="28" height="20" viewBox="0 0 28 20" aria-hidden="true"><path className="dp-tab dp-tab--2" d="M3.61,0C17.37,0,12.82,12.36,28,20H0V0Z" /></svg>
              </div>
            </>
          ) : null}
        </div>
      ) : null}
      <div className={`dp-card__container${nested ? ' is-folder' : ''}`}>
        {tab === 2 && nested ? (
          <div className="dp-card__second" onClick={(event) => event.stopPropagation()}>
            {subProjects.map((sub) => (
              <a key={sub.id} className="dp-card__sub" title={cleanPath(sub.name)} onClick={() => onSubProject(project, sub)}>
                {cleanPath(sub.name).split('/').slice(-2).join(' / ')}
              </a>
            ))}
          </div>
        ) : (
          <div className="dp-card__first">
            <header className={editing ? 'rename-state' : undefined}>
              <div className="dp-card__name">
                <InlineName
                  editing={editing}
                  initial={shortName(project.name)}
                  onCancel={() => setEditing(false)}
                  onCommit={(value) => {
                    setEditing(false);
                    onRename(project, project.name.substring(0, project.name.lastIndexOf('/') + 1) + value);
                  }}
                >
                  <span className="dp-card__title">
                    <span className="dp-card__project-name" data-id="dataSetName" title={nested ? base : cleanPath(project.name)}>{title}</span>
                    {!nested && !hidePathIcon && path ? <i className="al-icon al-ico-project-path sm dp-card__path" title={path} /> : null}
                  </span>
                </InlineName>
                {nested && project.system_tags?.includes('default') ? <div className="dp-card__sample">Sample</div> : null}
                {!nested && !hideMenu ? (
                  <CardMenu
                    kind={kind}
                    project={project}
                    allTags={allTags}
                    onRename={() => setEditing(true)}
                    onClone={() => onClone(project)}
                    onDelete={() => onDelete(project)}
                    onAddTag={(tag) => onAddTag(project, tag)}
                  />
                ) : null}
              </div>
              {!nested ? (
                kind === 'pipelines' ? (
                  project.stats?.active?.last_task_run
                    ? <span className="dp-card__last-run" title={new Date(project.stats.active.last_task_run).toLocaleString()}>Last run {timeAgo(project.stats.active.last_task_run)}</span>
                    : <div className="dp-card__last-run">No pipeline runs yet</div>
                ) : project.last_update
                  ? <span className="dp-card__last-run" title={new Date(project.last_update).toLocaleString()}>Updated {timeAgo(project.last_update)}</span>
                  : <span className="dp-card__last-run" />
              ) : null}
            </header>
            {nested ? <div className="dp-card__line" /> : <div className="dp-card__line" />}
            <div className="dp-card__body"><div className="dp-card__counters">{body}</div></div>
            <footer className="dp-card__footer">
              <div className="dp-card__footer-tags">
                {!nested && !hideMenu ? (
                  <TagList tags={project.tags} onRemove={(tag) => onRemoveTag(project, tag)} />
                ) : (
                  <TagList tags={project.tags} />
                )}
              </div>
              {example ? <div className="dp-card__ribbon"><div className="txt"><div>EXAMPLE</div></div></div> : null}
            </footer>
          </div>
        )}
      </div>
      <span className="dp-sr">{info.entity}</span>
    </div>
  );
}

/** Dataset or pipeline project cards, flat or nested. */
export function CardsPage({ kind, scoped }: { kind: Kind; scoped?: 'list' | 'nested' | 'index' }) {
  const info = KINDS[kind];
  const { projectId } = useParams<{ projectId?: string }>();
  const nested = scoped === 'nested';
  const navigate = useNavigate();
  const queryClient = useQueryClient();
  const { user } = useAuth();
  const myWork = useShowOnlyUserWork();
  const [orderBy, setOrderBy] = useState('last_update');
  const [desc, setDesc] = useState(true);
  const [search, setSearch] = useState('');
  const [searchOpen, setSearchOpen] = useState(false);
  const [tags, setTags] = useState<string[]>([]);
  const [tagsAnd, setTagsAnd] = useState(false);
  const [users, setUsers] = useState<string[]>([]);
  const [size, setSize] = useState(PAGE_SIZE);
  const [debouncedSearch, setDebouncedSearch] = useState('');
  const [creating, setCreating] = useState(false);
  const [deleting, setDeleting] = useState<{ project: FeatureProject; stats: DeleteStats } | null>(null);
  const [blocked, setBlocked] = useState<{ project: FeatureProject; stats: DeleteStats } | null>(null);
  const [running, setRunning] = useState<FeatureProject | null>(null);
  const [warning, setWarning] = useState<string | null>(null);
  const [toast, setToast] = useState<string | null>(null);
  const [error, setError] = useState<string | null>(null);
  const toastTimer = useRef<number | undefined>(undefined);

  useEffect(() => {
    const timer = window.setTimeout(() => setDebouncedSearch(search), 300);
    return () => window.clearTimeout(timer);
  }, [search]);
  useEffect(() => setSize(PAGE_SIZE), [orderBy, desc, debouncedSearch, tags, tagsAnd, users, projectId, nested, myWork]);

  const selected = projectId && projectId !== '*' ? projectId : undefined;
  const selectedProject = useQuery({
    queryKey: ['dp-project-name', selected],
    enabled: Boolean(selected),
    queryFn: () => fetchProjectName(selected ?? ''),
  });
  const activeUsers = myWork && user?.id ? [user.id] : users;
  const ready = !selected || Boolean(selectedProject.data);

  const list = useQuery({
    queryKey: ['dp-projects', kind, nested, selected, selectedProject.data?.name, orderBy, desc, debouncedSearch, tags, tagsAnd, activeUsers, size],
    enabled: ready,
    queryFn: () => fetchFeatureProjects({
      kind, nested, projectId: selected, projectName: selectedProject.data?.name, orderBy, desc, search: debouncedSearch, tags, tagsAnd, users: activeUsers, size,
    }),
    placeholderData: (previous) => previous,
  });
  const allTags = useQuery({ queryKey: ['dp-tags', kind, selected], queryFn: () => fetchProjectTags(kind, selected) });
  const userOptions = useQuery({ queryKey: ['dp-users'], queryFn: fetchUsers });

  const projects = useMemo(() => list.data?.projects ?? [], [list.data]);
  const showToast = useCallback((message: string) => {
    setToast(message);
    window.clearTimeout(toastTimer.current);
    toastTimer.current = window.setTimeout(() => setToast(null), 4000);
  }, []);
  const refresh = useCallback(() => {
    void queryClient.invalidateQueries({ queryKey: ['dp-projects'] });
    void queryClient.invalidateQueries({ queryKey: ['dp-tags'] });
  }, [queryClient]);

  useEffect(() => {
    if (nested && selected && selectedProject.isSuccess && list.isSuccess && projects.length === 0 && !debouncedSearch) {
      navigate(kindRoutes.list(kind, selected), { replace: true });
    }
  }, [nested, selected, selectedProject.isSuccess, list.isSuccess, projects.length, debouncedSearch, kind, navigate]);

  if (scoped === 'index' && getDefaultNested(kind)) {
    return <Navigate to={kindRoutes.nested(kind, '*')} replace />;
  }

  const sortTitle = orderBy.includes('name') ? 'NAME' : 'RECENT';
  const setOrder = (field: string) => {
    if (field === orderBy) setDesc((value) => !value);
    else {
      setOrderBy(field);
      setDesc(field === 'last_update');
    }
  };

  const onCardClick = (project: FeatureProject) => {
    if (nested) {
      const own = (project.sub_projects ?? []).filter((sub) => !sub.name.slice(project.name.length).startsWith(`/${info.hiddenFolder}`) && !sub.name.includes(info.hiddenFolder));
      const hasSub = own.length > 0 && !project.isRoot;
      navigate(hasSub ? kindRoutes.nested(kind, project.id) : kindRoutes.list(kind, project.id));
    } else {
      navigate(kindRoutes.tasks(kind, project.id));
    }
  };
  const onSubProject = (project: FeatureProject, sub: { id: string; name: string }) => {
    const hasSub = (project.sub_projects ?? []).some((other) => other.name.startsWith(`${sub.name}/`) && !other.name.slice(sub.name.length).startsWith(`/${info.hiddenFolder}`));
    navigate(hasSub ? kindRoutes.nested(kind, sub.id) : kindRoutes.list(kind, sub.id));
  };

  const wrap = async (action: () => Promise<unknown>) => {
    setError(null);
    try {
      await action();
      refresh();
    } catch (err) {
      setError(errorMessage(err));
    }
  };

  const onRename = (project: FeatureProject, name: string) => void wrap(() => updateProject(project.id, { name }));
  const onAddTag = (project: FeatureProject, tag: string) => void wrap(() => updateProject(project.id, { tags: [...(project.tags ?? []), tag] }));
  const onRemoveTag = (project: FeatureProject, tag: string) => void wrap(() => updateProject(project.id, { tags: (project.tags ?? []).filter((item) => item !== tag) }));
  const onDelete = (project: FeatureProject) => void wrap(async () => {
    const stats = await validateDelete(project.id);
    if (stats.non_archived_tasks + stats.non_archived_models === 0) setDeleting({ project, stats });
    else setBlocked({ project, stats });
  });
  const unarchived = (stats: DeleteStats) => `${stats.non_archived_tasks} un-archived ${info.itemName}${stats.non_archived_tasks > 1 ? 's' : ''}`;

  const toggleNested = (value: boolean) => {
    setDefaultNested(kind, value);
    navigate(value ? kindRoutes.nested(kind, '*') : info.root);
  };

  const hasProjects = projects.length > 0 || Boolean(debouncedSearch) || tags.length > 0 || users.length > 0 || myWork;
  const showEmpty = list.isSuccess && projects.length === 0 && !hasProjects;
  const inEmptyState = showEmpty;

  const filterActive = myWork || tags.length > 0 || users.length > 0;
  const tagState = (tag: string) => (tags.includes(tag) ? 'include' : tags.includes(EXCLUDE + tag) ? 'exclude' : 'none');
  const cycleTag = (tag: string) => {
    const current = tagState(tag);
    const rest = tags.filter((item) => item !== tag && item !== EXCLUDE + tag);
    setTags(current === 'none' ? [...rest, tag] : current === 'include' ? [...rest, EXCLUDE + tag] : rest);
  };

  const filterItems = (): MenuItem[] => [
    { label: 'My Work', selectable: true, checked: myWork, keepOpen: true, onClick: () => setShowOnlyUserWork(!myWork), testId: 'MyWorkFilterOption' },
    {
      label: 'Tags',
      selectable: true,
      checked: tags.length > 0,
      testId: 'TagOption',
      children: [
        { render: () => <TagFilterBody allTags={allTags.data ?? []} state={tagState} cycle={cycleTag} and={tagsAnd} setAnd={setTagsAnd} /> },
      ],
    },
    {
      label: 'Users',
      selectable: true,
      checked: users.length > 0,
      disabled: myWork,
      testId: 'UsersOption',
      children: (userOptions.data ?? []).map((item) => ({
        label: item.name,
        selectable: true,
        checked: users.includes(item.id),
        keepOpen: true,
        onClick: () => setUsers((current) => (current.includes(item.id) ? current.filter((id) => id !== item.id) : [...current, item.id])),
      })),
    },
    { divider: true },
    { label: 'Clear all', disabled: !filterActive, testId: 'clearAllFilter', onClick: () => { setShowOnlyUserWork(false); setTags([]); setUsers([]); } },
  ];

  return (
    <div className={`dp-page${inEmptyState ? ' dp-page--empty' : ''}`} data-kind={kind}>
      <div className="dp-list">
        <div className="dp-list__header">
          <div className="dp-list__left">
            <MenuButton className="dp-recent" items={[
              { label: 'Recent', selectable: true, checked: sortTitle === 'RECENT', onClick: () => setOrder('last_update'), suffix: sortTitle === 'RECENT' ? <span className={`al-icon ${desc ? 'al-ico-downward' : 'al-ico-upward'} dp-menu__order`} /> : undefined, testId: 'Recent' },
              { label: 'Name', selectable: true, checked: sortTitle === 'NAME', onClick: () => setOrder('basename'), suffix: sortTitle === 'NAME' ? <span className={`al-icon ${desc ? 'al-ico-downward' : 'al-ico-upward'} dp-menu__order`} /> : undefined },
            ]}>
              {sortTitle} <span className="al-icon al-ico-dropdown-arrow" />
            </MenuButton>
            <MenuButton className="dp-icon-button" items={filterItems()} title="Filter" testId="FilterMenuIcon">
              <span className={`al-icon ${filterActive ? 'al-ico-filter-on' : 'al-ico-filter-off'}`} />
            </MenuButton>
            <ToggleGroup
              className="dp-view-toggle"
              value={nested || Boolean(scoped === 'list' && selected)}
              options={[
                { value: false, icon: 'al-ico-flat-view', label: 'List view' },
                { value: true, icon: 'al-ico-project-path', label: 'Project view' },
              ]}
              onChange={(value) => {
                const inProjectView = nested || Boolean(scoped === 'list' && selected);
                if (inProjectView && value) return;
                toggleNested(value);
              }}
            />
            <div className={`dp-search${searchOpen ? ' open' : ''}`}>
              <button type="button" className="dp-icon-button" aria-label="Search" title="Search" onClick={() => setSearchOpen((value) => !value)}>
                <span className="al-icon al-ico-search" />
              </button>
              {searchOpen ? (
                <input
                  className="dp-search__input"
                  autoFocus
                  value={search}
                  placeholder={`Search for ${info.entity}s`}
                  aria-label="Search"
                  onChange={(event) => setSearch(event.target.value)}
                  onBlur={() => !search && setSearchOpen(false)}
                />
              ) : null}
            </div>
          </div>
          <div className="dp-list__right">
            <button type="button" className="btn btn--primary dp-new" data-id={kind === 'datasets' ? 'New Dataset' : 'New Pipeline'} onClick={() => setCreating(true)}>
              <span className="al-icon al-ico-add" />{info.newLabel}
            </button>
          </div>
        </div>
        {error ? <div className="error-banner dp-list__error" role="alert">{error}</div> : null}
        {projects.map((project, index) => (
          <FeatureCard
            key={`${project.id}${index}`}
            kind={kind}
            project={project}
            nested={nested}
            allTags={allTags.data ?? []}
            hideMenu={project.name === 'All Tasks' || Boolean(project.isRoot) || isExample(project)}
            hidePathIcon={Boolean(selected)}
            onClick={onCardClick}
            onRename={onRename}
            onClone={setRunning}
            onDelete={onDelete}
            onAddTag={onAddTag}
            onRemoveTag={onRemoveTag}
            onSubProject={onSubProject}
          />
        ))}
        {list.isLoading || (list.isFetching && projects.length === 0) ? <div className="dp-list__loading"><span className="spinner" aria-hidden="true" /></div> : null}
        {showEmpty ? (
          <div className="dp-empty">
            <div className="dp-empty__icon"><span className={`al-icon ${info.icon} xxl`} /></div>
            <div className="dp-empty__title">NO {info.title} TO SHOW</div>
            <div className="dp-empty__sub">Run your first {info.entity} to see it displayed here</div>
            <EmptyStateContent kind={kind} dark />
          </div>
        ) : null}
        {list.isSuccess && projects.length > 0 && (list.data?.hasMore ?? false) ? (
          <div className="dp-list__more">
            <button type="button" className="btn btn--outlined" onClick={() => setSize((value) => value + PAGE_SIZE)} data-id="loadMore">LOAD MORE</button>
          </div>
        ) : null}
      </div>
      {creating ? <NewEntityDialog kind={kind} onClose={() => setCreating(false)} /> : null}
      {blocked ? (
        <ConfirmDialog
          title={`Unable to Delete ${info.entity[0].toUpperCase()}${info.entity.slice(1)}`}
          iconClass="al-ico-alert"
          no="OK"
          onClose={() => setBlocked(null)}
        >
          You cannot delete {info.entity} &quot;<b>{blocked.project.name.split('/').at(-1)}</b>&quot; with un-archived {info.itemName}s. <br />
          You have {unarchived(blocked.stats)} in this {info.entity}. <br />
          If you wish to delete this {info.entity}, you must first archive or delete these items .
        </ConfirmDialog>
      ) : null}
      {deleting ? (
        <DeleteDialog
          header={`Delete ${kind === 'datasets' ? 'dataset' : 'pipeline'}`}
          name={deleting.project.name}
          message={kind === 'datasets' && deleting.stats.tasks > 0 ? `${deleting.stats.tasks} version${deleting.stats.tasks > 1 ? 's' : ''} will be deleted and ${deleting.stats.tasks === 1 ? 'its' : 'their'} data. This may take a few minutes.` : undefined}
          onDelete={async (artifacts) => {
            await deleteProject(deleting.project.id, artifacts);
            return { failed: [] };
          }}
          onClose={(deleted) => {
            setDeleting(null);
            if (deleted) {
              refresh();
              showToast(`${info.entity} deleted`);
            }
          }}
        />
      ) : null}
      {running ? (
        <RunPipelineDialog
          projectId={running.id}
          createNewPipeline
          onClose={() => setRunning(null)}
          onConfirm={async (result: RunResult) => {
            const res = await startPipeline(result);
            setRunning(null);
            if (res.queue_watched === false) setWarning(result.queue);
            if (result.createNewPipeline && !result.existingPipeline && res.new_project?.id) navigate(kindRoutes.tasks('pipelines', res.new_project.id, res.pipeline));
            else navigate(kindRoutes.tasks('pipelines', running.id, res.pipeline));
          }}
        />
      ) : null}
      {warning ? (
        <ConfirmDialog title="No workers on queue" iconClass="al-ico-alert" no="OK" onClose={() => setWarning(null)}>
          The selected queue has no workers listening to it, the pipeline will stay pending until a worker is attached.
        </ConfirmDialog>
      ) : null}
      {toast ? <div className="dp-toast" role="status">{toast}</div> : null}
    </div>
  );
}

/** Tag filter with include, exclude and AND/OR matching. */
export function TagFilterBody({ allTags, state, cycle, and, setAnd }: { allTags: string[]; state: (tag: string) => string; cycle: (tag: string) => void; and: boolean; setAnd: (value: boolean) => void }) {
  const [term, setTerm] = useState('');
  return (
    <div className="dp-filter" onMouseDown={(event) => event.stopPropagation()}>
      <input autoFocus className="input dp-filter__search" placeholder="Search" value={term} onChange={(event) => setTerm(event.target.value)} data-id="tagSearchInputField" />
      <div className="dp-filter__match">
        <button type="button" className={!and ? 'selected' : ''} onClick={() => setAnd(false)} data-id="AnyTagOption">Any</button>
        <button type="button" className={and ? 'selected' : ''} onClick={() => setAnd(true)} data-id="allTagOption">All</button>
      </div>
      <div className="dp-filter__results">
        {allTags.filter((tag) => tag.toLowerCase().includes(term.toLowerCase())).map((tag) => (
          <button type="button" key={tag} className={`dp-filter__tag ${state(tag)}`} onClick={() => cycle(tag)}>
            <span className={`dp-filter__mark ${state(tag)}`} />{tag}
          </button>
        ))}
      </div>
      {allTags.length > 0 ? <div className="dp-filter__hint">Click to include tag. Click again to exclude.</div> : <div className="dp-tagpicker__empty">No tags</div>}
    </div>
  );
}

