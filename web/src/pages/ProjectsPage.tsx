import { useEffect, useMemo, useState } from 'react';
import { Navigate, useNavigate, useParams, useSearchParams } from 'react-router-dom';
import { Button, EmptyState, Loading, ErrorBanner, useDebouncedValue } from '../components/ui';
import { useAuth } from '../lib/auth';
import { usePreferences } from '../lib/preferences';
import { routes } from '../lib/routes';
import { useShowOnlyUserWork } from '../lib/workScope';
import { useProjectDetail, useProjectsPage, type ProjectRow } from '../features/projects/api';
import { CardSearch, EMPTY_FILTERS, FilterMenu, SortMenu, nextSort, type CardFilters, type SortState } from '../features/projects/ListHeader';
import { ProjectCard, projectLandingRoute, useOpenProject } from '../features/projects/ProjectCard';
import { DeleteProjectFlow, MoveProjectDialog, NewProjectDialog } from '../features/projects/ProjectDialogs';
import { ProjectSettingsDialog } from '../features/projects/ProjectSettingsDialog';
import { DotsLoadMore, ToastHost } from '../features/projects/widgets';
import '../features/projects/projects.css';
import { fireAndForget } from '../lib/async';
import { canModify, useMyAccess, useProjectLevel } from '../features/access/api';

// ProjectCard is consumed by DashboardPage.
export { ProjectCard };

type DialogState =
  | { type: 'new'; base?: ProjectRow | null }
  | { type: 'move'; project: ProjectRow }
  | { type: 'delete'; project: ProjectRow }
  | { type: 'settings'; project: ProjectRow };

/** Project cards, with sub projects when a parent is selected. */
export function ProjectsPage() {
  const { projectId: routeProjectId } = useParams<{ projectId?: string }>();
  const projectId = routeProjectId && routeProjectId !== '*' ? routeProjectId : undefined;
  const [searchParams, setSearchParams] = useSearchParams();
  const navigate = useNavigate();
  const openProject = useOpenProject();
  const { user } = useAuth();
  const onlyMine = useShowOnlyUserWork();
  const [prefs] = usePreferences();

  const [search, setSearch] = useState(searchParams.get('search') ?? '');
  const debouncedSearch = useDebouncedValue(search.trim(), 300);
  const [sort, setSort] = useState<SortState>({ field: 'last_update', desc: true });
  const [filters, setFilters] = useState<CardFilters>(EMPTY_FILTERS);
  const [dialog, setDialog] = useState<DialogState | null>(searchParams.get('new') === '1' ? { type: 'new' } : null);

  const userIds = useMemo(() => (onlyMine && user?.id ? [user.id] : filters.users), [onlyMine, user?.id, filters.users]);
  const list = useProjectsPage({
    parent: projectId,
    search: debouncedSearch,
    orderBy: sort.field,
    desc: sort.desc,
    userIds,
    tags: filters.tags,
    tagsAll: filters.tagsAll,
    showHidden: prefs.showHidden,
  });
  const selected = useProjectDetail(projectId);
  const rootStats = useProjectDetail(projectId, true);

  const searching = debouncedSearch.length > 0;
  const parentLevel = useProjectLevel(projectId);
  const pageProjects = useMemo(() => list.data?.pages.flatMap((page) => page.projects) ?? [], [list.data]);

  const access = useMyAccess(useMemo(() => visibleProjects.map((project) => project.id), [visibleProjects]));

  useEffect(() => {
    if (searchParams.get('new') === '1') setDialog({ type: 'new' });
  }, [searchParams]);

  if (projectId && selected.data && (selected.data.sub_projects?.length ?? 0) === 0 && !searching) {
    return <Navigate to={routes.tasks(projectId)} replace />;
  }

  const closeDialog = () => {
    setDialog(null);
    if (searchParams.has('new')) {
      searchParams.delete('new');
      setSearchParams(searchParams, { replace: true });
    }
  };

  const extraCards = ((): ProjectRow[] => {
    if (searching) return [];
    if (!projectId) return [{ id: '*', name: 'All Tasks', basename: 'All Tasks', sub_projects: null }];
    if (!selected.data) return [];
    const allTasks: ProjectRow = { ...selected.data, id: projectId, name: 'All Tasks', basename: 'All Tasks', sub_projects: null };
    const own = rootStats.data;
    const exampleEmpty = own && !own.company?.id && own.own_models === 0 && own.own_tasks === 0;
    if (!own || exampleEmpty) return [allTasks];
    return [allTasks, { ...own, id: projectId, isRoot: true, sub_projects: null, name: `[${own.name}]`, basename: `[${own.basename ?? own.name.split('/').at(-1)}]` }];
  })();

  const openCard = (card: ProjectRow | undefined) => {
    if (!card) return;
    if (card.name === 'All Tasks') { navigate(routes.tasks(card.id)); return; }
    if (card.isRoot) { fireAndForget(async () => { await navigate(await projectLandingRoute(card.id)); }); return; }
    void openProject(card);
  };

  const cardTo = (card: ProjectRow) => (card.name === 'All Tasks' ? routes.tasks(card.id) : (card.sub_projects?.length ?? 0) > 0 ? routes.subProjects(card.id) : routes.project(card.id));

  const loading = list.isLoading || (Boolean(projectId) && selected.isLoading);
  const empty = !loading && pageProjects.length === 0 && extraCards.length === 0;

  return (
    <>
      <div className="projects-grid">
        <div className="projects-header sm-card-list-header">
          <div className="projects-header__left">
            <SortMenu sort={sort} onChange={(field) => setSort((current) => nextSort(current, field))} />
            <FilterMenu filters={filters} onChange={setFilters} />
            <CardSearch value={search} onChange={setSearch} placeholder="Search for projects" />
          </div>
          <Button className="projects-new" variant="primary" icon={<span className="al-ico-add" />} data-id="New Project" disabled={!canModify(parentLevel)} onClick={() => setDialog({ type: 'new', base: selected.data ?? null })}>NEW PROJECT</Button>
        </div>
        {loading ? <div style={{ gridColumn: '1 / -1' }}><Loading /></div> : null}
        {list.error ? <div style={{ gridColumn: '1 / -1' }}><ErrorBanner error={list.error} /></div> : null}
        {empty ? (
          <div style={{ gridColumn: '1 / -1' }}>
            <EmptyState title="No projects found" description="Create a project to start organizing experiments, models, and reports." />
          </div>
        ) : null}
        {!loading ? extraCards.map((card, index) => (
          <ProjectCard
            key={`extra-${card.id}-${index}`}
            project={card}
            title={card.isRoot ? undefined : 'All Tasks'}
            to={cardTo(card)}
            onOpen={openCard}
          />
        )) : null}
        {!loading ? pageProjects.map((project) => (
          <ProjectCard
            key={project.id}
            project={project}
            to={cardTo(project)}
            onOpen={openCard}
            onOpenSub={(id) => { navigate(routes.project(id)); }}
            onSettings={(item) => setDialog({ type: 'settings', project: item })}
            onNewProject={(item) => setDialog({ type: 'new', base: item })}
            onMoveTo={(item) => setDialog({ type: 'move', project: item })}
            onDelete={(item) => setDialog({ type: 'delete', project: item })}
            level={access.enabled ? access.levels[project.id] : undefined}
          />
        )) : null}
        {list.hasNextPage ? (
          <div style={{ gridColumn: '1 / -1' }}>
            <DotsLoadMore loading={list.isFetchingNextPage} onLoadMore={() => { if (!list.isFetchingNextPage) void list.fetchNextPage(); }} />
          </div>
        ) : null}
      </div>
      {dialog?.type === 'new' ? <NewProjectDialog baseProject={dialog.base} onClose={() => closeDialog()} /> : null}
      {dialog?.type === 'move' ? <MoveProjectDialog project={dialog.project} onClose={() => closeDialog()} /> : null}
      {dialog?.type === 'delete' ? <DeleteProjectFlow project={dialog.project} onClose={() => closeDialog()} /> : null}
      {dialog?.type === 'settings' ? <ProjectSettingsDialog project={dialog.project} onClose={() => closeDialog()} /> : null}
      <ToastHost />
    </>
  );
}
