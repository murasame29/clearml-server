import { useMemo, useState } from 'react';
import { useNavigate, useParams, useSearchParams } from 'react-router-dom';
import { Button, ErrorBanner, Loading, useDebouncedValue } from '../components/ui';
import { useAuth } from '../lib/auth';
import { routes } from '../lib/routes';
import { useShowOnlyUserWork } from '../lib/workScope';
import { CardSearch, EMPTY_FILTERS, FilterMenu, SortMenu, nextSort, type CardFilters, type SortState } from '../features/projects/ListHeader';
import { ConfirmDialog, DotsLoadMore, ToastHost, toast } from '../features/projects/widgets';
import {
  isArchived,
  reportsApi,
  useInvalidateReports,
  useReportProjectsPage,
  useReportTags,
  useReportsPage,
  type IReport,
} from '../features/reports/api';
import { canModify, useProjectLevel } from '../features/access/api';
import { NestedReportCard } from '../features/reports/NestedReportCard';
import { MoveReportDialog, NewReportDialog, ReportCard } from '../features/reports/ReportParts';
import '../features/projects/projects.css';
import '../features/reports/reports.css';
import { errorMessage } from '../lib/json';
import { fireAndForget } from '../lib/async';

const STATUS_OPTIONS = [{ label: 'Draft', value: 'created' }, { label: 'Published', value: 'published' }];

type DialogState =
  | { type: 'new' }
  | { type: 'move'; report: IReport }
  | { type: 'delete'; report: IReport };

function ViewToggle({ nested, disabled, onChange }: { nested: boolean; disabled: boolean; onChange: (nested: boolean) => void }) {
  return (
    <div className="pr-view-toggle" role="group" aria-label="View">
      <button type="button" className={!nested ? 'selected' : ''} title="List view" disabled={disabled} onClick={() => { if (nested) onChange(false); }}>
        <span className="al-icon al-ico-flat-view" />
      </button>
      <button type="button" className={nested ? 'selected' : ''} title="Project view" disabled={disabled} onClick={() => { if (!nested) onChange(true); }}>
        <span className="al-icon al-ico-project-path" />
      </button>
    </div>
  );
}

// Official: reports-page (flat list) and nested-reports-page (project view), webapp-common/reports.
/** Report cards, flat or grouped by project. */
export function ReportsPage({ nested = false }: { nested?: boolean }) {
  const { projectId: routeProjectId } = useParams<{ projectId?: string }>();
  const projectId = routeProjectId && routeProjectId !== '*' ? routeProjectId : undefined;
  const navigate = useNavigate();
  const [searchParams, setSearchParams] = useSearchParams();
  const { user } = useAuth();
  const onlyMine = useShowOnlyUserWork();
  const invalidate = useInvalidateReports();
  const canCreate = canModify(useProjectLevel(projectId));
  const archive = searchParams.get('archive') === 'true';

  const [search, setSearch] = useState('');
  const debouncedSearch = useDebouncedValue(search.trim(), 300);
  const [sort, setSort] = useState<SortState>({ field: 'last_update', desc: true });
  const [filters, setFilters] = useState<CardFilters>(EMPTY_FILTERS);
  const [dialog, setDialog] = useState<DialogState | null>(searchParams.get('new') === '1' ? { type: 'new' } : null);
  const tags = useReportTags();
  const userIds = useMemo(() => (onlyMine && user?.id ? [user.id] : filters.users), [onlyMine, user?.id, filters.users]);

  const flat = useReportsPage({
    archive,
    orderBy: sort.field === 'basename' || sort.field === 'name' ? 'name' : 'last_update',
    desc: sort.desc,
    search: debouncedSearch,
    projectId,
    userIds,
    status: filters.status,
    tags: filters.tags,
    tagsAll: filters.tagsAll,
    enabled: !nested,
  });
  const nestedList = useReportProjectsPage({
    parent: projectId,
    search: debouncedSearch,
    orderBy: sort.field === 'name' ? 'basename' : 'last_update',
    desc: sort.desc,
    userIds,
    tags: filters.tags,
    tagsAll: filters.tagsAll,
  });

  const reports = useMemo(() => flat.data?.pages.flatMap((page) => page.reports) ?? [], [flat.data]);
  const projects = useMemo(() => nestedList.data?.pages.flatMap((page) => page.projects) ?? [], [nestedList.data]);

  const closeDialog = () => {
    setDialog(null);
    if (searchParams.has('new')) {
      searchParams.delete('new');
      setSearchParams(searchParams, { replace: true });
    }
  };

  const toggleArchive = () => {
    const next = new URLSearchParams(searchParams);
    if (archive) next.delete('archive'); else next.set('archive', 'true');
    setSearchParams(next);
  };

  const toggleNested = (value: boolean) => {
    if (value) navigate(`/reports/${projectId ?? '*'}/projects`);
    else navigate(routes.reports());
  };

  const act = async (action: () => Promise<unknown>, failure: string) => {
    try {
      await action();
      await invalidate();
    } catch (error) {
      toast(`${failure}: ${errorMessage(error)}`, 'error');
    }
  };

  const rename = (report: IReport, name: string) => void act(() => reportsApi.update(report.id, { name }), 'failed to update report');
  const addTag = (report: IReport, tag: string) => void act(() => reportsApi.update(report.id, { tags: [...(report.tags ?? []), tag].sort() }), 'failed to update report');
  const removeTag = (report: IReport, tag: string) => void act(() => reportsApi.update(report.id, { tags: (report.tags ?? []).filter((item) => item !== tag) }), 'failed to update report');
  const share = (report: IReport) => {
    fireAndForget(async () => {
      await navigator.clipboard?.writeText(`${window.location.origin}/reports/${report.project?.id ?? '*'}/${report.id}`);
      toast('Report link copied to clipboard');
    }, () => toast('Failed to copy link', 'error'));
  };
  const moveToArchive = (report: IReport, toArchive: boolean) => {
    const run = async (item: IReport, archiveIt: boolean, skipUndo: boolean): Promise<void> => {
      await act(() => (archiveIt ? reportsApi.archive(item.id) : reportsApi.unarchive(item.id)), archiveIt ? 'Failed To Archive reports' : 'Failed To restore reports');
      if (!skipUndo) toast(archiveIt ? 'Report archived successfully' : 'Report restored successfully', 'success', { label: 'Undo', run: () => void run(item, !archiveIt, true) });
    };
    void run(report, toArchive, false);
  };
  const open = (report: IReport) => { navigate(`/reports/${report.project?.id ?? '*'}/${report.id}${archive ? '?archive=true' : ''}`); };

  const loading = nested ? nestedList.isLoading : flat.isLoading;
  const error = nested ? nestedList.error : flat.error;
  const hasNext = nested ? nestedList.hasNextPage : flat.hasNextPage;
  const fetchingNext = nested ? nestedList.isFetchingNextPage : flat.isFetchingNextPage;
  const empty = !loading && (nested ? projects.length === 0 : reports.length === 0);

  return (
    <>
      <div className={`projects-grid pr-report-grid${archive ? ' archive-mode' : ''}`}>
        <div className="projects-header sm-card-list-header">
          <div className="projects-header__left">
            <SortMenu sort={sort} onChange={(field) => setSort((current) => nextSort(current, field === 'basename' ? 'name' : field))} />
            <FilterMenu filters={filters} onChange={setFilters} statusOptions={nested ? undefined : STATUS_OPTIONS} tagOptions={tags.data} />
            <ViewToggle nested={nested} disabled={archive} onChange={toggleNested} />
            <CardSearch value={search} onChange={setSearch} placeholder="Search for reports" />
          </div>
          <div className="pr-header-right">
            {!nested ? (
              <Button variant="outlined" className="pr-archive-toggle" data-id="toggleArchive" onClick={toggleArchive} icon={<span className={`al-icon ${archive ? 'al-ico-exit-archive' : 'al-ico-archive'}`} />}>
                {archive ? 'EXIT ARCHIVE' : 'OPEN ARCHIVE'}
              </Button>
            ) : null}
            <Button className="projects-new" variant="primary" icon={<span className="al-ico-add" />} data-id="createNewReport" disabled={archive || !canCreate} onClick={() => setDialog({ type: 'new' })}>NEW REPORT</Button>
          </div>
        </div>
        {loading ? <div className="pr-empty-grid"><Loading /></div> : null}
        {error ? <div className="pr-empty-grid"><ErrorBanner error={error} /></div> : null}
        {empty ? (
          <div className="pr-empty-grid pr-empty-state">
            <span className="al-icon al-ico-reports" />
            <h4 className="pr-no-data-title">NO REPORTS TO SHOW</h4>
            {!archive ? <Button variant="primary" data-id="createNewReport" disabled={!canCreate} onClick={() => setDialog({ type: 'new' })}>NEW REPORT</Button> : null}
          </div>
        ) : null}
        {!nested && !loading ? reports.map((report) => (
          <ReportCard
            key={report.id}
            report={report}
            allTags={tags.data ?? []}
            isArchive={archive}
            onOpen={open}
            onRename={rename}
            onShare={share}
            onMoveTo={(item) => setDialog({ type: 'move', report: item })}
            onAddTag={addTag}
            onRemoveTag={removeTag}
            onArchive={moveToArchive}
            onDelete={(item) => setDialog({ type: 'delete', report: item })}
          />
        )) : null}
        {nested && !loading ? projects.map((project) => (
          <NestedReportCard
            key={project.id}
            project={project}
            to={(project.sub_projects?.length ?? 0) > 0 ? `/reports/${project.id}/projects` : routes.reportsInProject(project.id)}
            onOpen={(item, hasSubs) => { navigate(hasSubs ? `/reports/${item.id}/projects` : routes.reportsInProject(item.id)); }}
            onOpenSub={(id) => { navigate(`/reports/${id}/projects`); }}
          />
        )) : null}
        {hasNext ? (
          <div className="pr-empty-grid">
            <DotsLoadMore loading={fetchingNext} onLoadMore={() => { if (!fetchingNext) void (nested ? nestedList.fetchNextPage() : flat.fetchNextPage()); }} />
          </div>
        ) : null}
      </div>
      {dialog?.type === 'new' ? (
        <NewReportDialog
          defaultProjectName={projects.find((item) => item.id === projectId)?.name}
          defaultProjectId={projectId}
          onClose={(created) => {
            closeDialog();
            if (created) { void invalidate(); navigate(routes.report(created.id, created.project_id)); }
          }}
        />
      ) : null}
      {dialog?.type === 'move' ? (
        <MoveReportDialog
          report={dialog.report}
          onClose={(moved) => { closeDialog(); if (moved) void invalidate(); }}
        />
      ) : null}
      {dialog?.type === 'delete' ? (
        <ConfirmDialog
          title="DELETE"
          iconClass="al-ico-trash"
          yes="DELETE"
          no="Cancel"
          body={<p>Permanently Delete Report</p>}
          onClose={(confirmed) => {
            const report = dialog.report;
            closeDialog();
            if (confirmed && isArchived(report)) {
              fireAndForget(async () => { await act(() => reportsApi.remove(report.id), 'Failed To delete reports'); toast('Report deleted successfully'); });
            }
          }}
        />
      ) : null}
      <ToastHost />
    </>
  );
}
