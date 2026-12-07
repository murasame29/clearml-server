import { useState } from 'react';
import { useNavigate, useParams } from 'react-router-dom';
import { useQueryClient } from '@tanstack/react-query';
import { Button, ErrorBanner, Loading } from '../components/ui';
import { usePreferences } from '../lib/preferences';
import { routes } from '../lib/routes';
import { ConfirmDialog, TagList, ToastHost, toast } from '../features/projects/widgets';
import { MarkdownEditor, type UploadResult } from '../features/reports/MarkdownEditor';
import { AddTagMenu, MoveReportDialog } from '../features/reports/ReportParts';
import { isArchived, useReportReadOnly, reportsApi, useInvalidateReports, useReportDetail, useReportTags } from '../features/reports/api';
import '../features/projects/projects.css';
import '../features/reports/reports.css';
import { errorMessage } from '../lib/json';
import { fireAndForget } from '../lib/async';

const filesBase = () => `${window.location.origin}/files`;
const safeName = (name: string) => name.replace(/[\\/]/g, '_');

function IconButton({ icon, title, onClick, dataId, disabled }: { icon: string; title: string; onClick: () => void; dataId?: string; disabled?: boolean }) {
  return (
    <button type="button" className="pr-icon-btn" title={title} aria-label={title} data-id={dataId} onClick={onClick} disabled={disabled}>
      <span className={`al-icon ${icon}`} />
    </button>
  );
}

// Official: webapp-common/reports/report (header, description drawer, markdown editor).
/** Report viewer and markdown editor. */
export function ReportDetailPage() {
  const { id } = useParams<{ id: string; projectId?: string }>();
  const navigate = useNavigate();
  const queryClient = useQueryClient();
  const invalidate = useInvalidateReports();
  const detail = useReportDetail(id);
  const tags = useReportTags();
  const [prefs] = usePreferences();
  const report = detail.data;

  const [editing, setEditing] = useState(false);
  const [expanded, setExpanded] = useState(false);
  const [showDescription, setShowDescription] = useState(false);
  const [editDesc, setEditDesc] = useState(false);
  const [desc, setDesc] = useState('');
  const [dialog, setDialog] = useState<'publish' | 'delete' | 'move' | null>(null);
  const [resources, setResources] = useState<Array<{ url: string; unused: boolean }>>([]);

  const readOnly = useReportReadOnly(report);
  const archived = isArchived(report);
  const draft = report?.status !== 'published';
  const printId = 'pr-print-area';

  const refresh = async () => {
    await Promise.all([invalidate(), queryClient.invalidateQueries({ queryKey: ['report-detail', id] })]);
  };

  const update = async (changes: Parameters<typeof reportsApi.update>[1], failure = 'failed to update report') => {
    if (!report) return;
    try {
      await reportsApi.update(report.id, changes);
      await refresh();
    } catch (error) {
      toast(`${failure}: ${errorMessage(error)}`, 'error');
      throw error;
    }
  };

  const addTag = (tag: string) => { if (report) fireAndForget(() => update({ tags: [...(report.tags ?? []), tag].sort() })); };
  const removeTag = (tag: string) => { if (report) fireAndForget(() => update({ tags: (report.tags ?? []).filter((item) => item !== tag) })); };

  const copyMarkdown = () => {
    fireAndForget(async () => { await navigator.clipboard?.writeText(report?.report ?? ''); toast('Report markdown copied to clipboard'); });
  };
  const share = () => {
    fireAndForget(async () => { await navigator.clipboard?.writeText(window.location.href); toast('Report link copied to clipboard'); });
  };
  const printReport = () => {
    document.body.classList.add('pr-printing');
    const done = () => { document.body.classList.remove('pr-printing'); window.removeEventListener('afterprint', done); };
    window.addEventListener('afterprint', done);
    window.setTimeout(() => window.print(), 300);
  };

  const archive = async () => {
    if (!report) return;
    try {
      if (archived) {
        await reportsApi.unarchive(report.id);
        toast('Report restored successfully');
      } else {
        await reportsApi.archive(report.id);
        toast('Report archived successfully');
      }
      await refresh();
    } catch (error) {
      toast(`${archived ? 'Failed To restore reports' : 'Failed To Archive reports'}: ${errorMessage(error)}`, 'error');
    }
  };

  const publish = async () => {
    if (!report) return;
    try {
      await reportsApi.publish(report.id);
      await refresh();
    } catch (error) {
      toast(`failed to publish report: ${errorMessage(error)}`, 'error');
    }
  };

  const remove = async () => {
    if (!report) return;
    try {
      await reportsApi.remove(report.id);
      toast('Report deleted successfully');
      await invalidate();
      navigate(routes.reports());
    } catch (error) {
      toast(`Failed To delete reports: ${errorMessage(error)}`, 'error');
    }
  };

  const upload = async (files: FileList): Promise<UploadResult[]> => {
    if (!report) return [];
    const valid = Array.from(files).filter((file) => file.type.startsWith('image/'));
    if (valid.length === 0) {
      toast('invalid file type', 'error');
      throw new Error('Invalid file type');
    }
    const form = new FormData();
    const results: UploadResult[] = valid.map((file) => {
      const path = `reports/${report.id}/${safeName(file.name)}`;
      form.append(path, file);
      return { name: file.name, url: `${filesBase()}/${encodeURI(path)}`, isImg: true };
    });
    try {
      const response = await fetch(filesBase(), { method: 'POST', body: form, credentials: 'include' });
      if (!response.ok) throw new Error(response.statusText);
    } catch (error) {
      toast(`Upload failed${error instanceof Error ? `: ${error.message}` : ''}`, 'error');
      throw error;
    }
    await update({ report_assets: Array.from(new Set([...(report.report_assets ?? []), ...results.map((item) => item.url)])) });
    return results;
  };

  const deleteResource = async (url: string) => {
    if (!report) return;
    try { await fetch(url, { method: 'DELETE', credentials: 'include' }); } catch { toast('failed to delete resource', 'error'); }
    setResources((current) => current.filter((item) => item.url !== url));
    try {
      await update({ report_assets: (report.report_assets ?? []).filter((item) => item !== url) });
    } catch {
      // update() already reported the failure.
    }
  };

  const calculateUnused = (markdown: string) => {
    setResources((report?.report_assets ?? []).map((url) => ({ url, unused: !markdown.includes(url) })));
  };

  if (detail.isLoading) return <Loading />;
  if (detail.error) return <ErrorBanner error={detail.error} />;
  if (!report) return <div className="pr-empty-state">Report not found.</div>;

  return (
    <div className="pr-report-page" data-id="reportPage">
      <div className="pr-report-header">
        <div className="pr-report-header__name" title={report.name}>{report.name}</div>
        {!editing ? (
          <div className="pr-report-header__actions">
            <div className="pr-report-header__tags">
              <TagList tags={report.tags} onRemove={readOnly ? undefined : removeTag} />
              {!readOnly ? (
                <AddTagMenu
                  existing={report.tags ?? []}
                  allTags={tags.data ?? []}
                  onSelect={addTag}
                  button={({ toggle }) => (
                    <button type="button" className="pr-add-tag" data-id="addTagButton" onClick={toggle}>
                      <span className="al-icon al-ico-add" />ADD TAG
                    </button>
                  )}
                />
              ) : null}
            </div>
            <div className="pr-report-header__btns">
              <IconButton icon="al-ico-copy-to-clipboard" title="Copy report markdown to clipboard" dataId="copyReportMarkdownButton" onClick={copyMarkdown} />
              <IconButton icon="al-ico-pdf" title="Export to PDF" dataId="reportExportToPdfButton" onClick={printReport} />
              <IconButton icon="al-ico-shared-item" title="Share" dataId="shareReportButton" onClick={share} />
              <IconButton icon="al-ico-move-to" title="Move to Project" dataId="reportMoveToProjectButton" disabled={readOnly} onClick={() => setDialog('move')} />
              <IconButton icon={archived ? 'al-ico-restore' : 'al-ico-archive'} title={archived ? 'Restore' : 'Archive'} dataId="archiveReportButton" disabled={readOnly} onClick={() => void archive()} />
              {archived ? <IconButton icon="al-ico-trash" title="Delete" dataId="deleteReportButton" disabled={readOnly} onClick={() => setDialog('delete')} /> : null}
              {draft ? (
                <Button
                  variant="primary"
                  data-id="publishReportButton"
                  icon={<span className="al-icon al-ico-publish" />}
                  disabled={readOnly || !report.report?.trim()}
                  title={!report.report?.trim() ? "Can't publish an empty report" : undefined}
                  onClick={() => setDialog('publish')}
                >PUBLISH</Button>
              ) : null}
            </div>
          </div>
        ) : null}
      </div>
      <div className="pr-report-body">
        {!editing ? (
          <button type="button" className="pr-description-toggle" data-id="reportDescriptionButton" onClick={() => setShowDescription((value) => !value)}>
            <span className={`al-icon al-ico-caret-right${showDescription ? ' pr-rot' : ''}`} />Description
          </button>
        ) : null}
        {!editing && showDescription ? (
          <aside className="pr-report-drawer">
            <div className="description">
              {!readOnly && !editDesc ? <Button variant="outlined" data-id="editReportDescription" onClick={() => { setDesc(report.comment ?? ''); setEditDesc(true); }}>EDIT</Button> : null}
              <textarea placeholder="Report description" value={editDesc ? desc : report.comment ?? ''} disabled={!editDesc} onChange={(event) => setDesc(event.target.value)} aria-label="Report description" />
              {editDesc ? (
                <div className="buttons">
                  <Button variant="outlined" data-id="cancelButton" onClick={() => setEditDesc(false)}>CANCEL</Button>
                  <Button variant="primary" data-id="saveButton" disabled={desc === (report.comment ?? '')} onClick={() => fireAndForget(async () => { await update({ comment: desc }); setEditDesc(false); })}>SAVE</Button>
                </div>
              ) : null}
            </div>
          </aside>
        ) : null}
        <div className={`pr-report-main${editing ? ' pr-report-main--edit' : ''}${expanded ? ' pr-report-main--wide' : ''}`}>
          <div id={printId} className="pr-print-area pr-report-print">
            <MarkdownEditor
              data={report.report ?? ''}
              readOnly={!draft || readOnly}
              blockUserScripts={prefs.blockUserScript}
              expandable
              fillHeight={editing}
              onExpandChange={setExpanded}
              onEditModeChange={setEditing}
              onSave={async (markdown) => {
                await update({ report: markdown });
                Array.from(window.frames).forEach((frame) => frame.postMessage('renderPlot', '*'));
              }}
              upload={!readOnly && draft ? upload : undefined}
              resources={resources}
              onDeleteResource={(url) => void deleteResource(url)}
              onImageMenuOpened={calculateUnused}
              noData={!readOnly && draft ? (startEditing) => (
                <div className="pr-overview__placeholder">
                  <i className="al-icon al-ico-reports xxl" />
                  <div className="pr-no-data-title">THERE&apos;S NOTHING HERE YET…</div>
                  <Button variant="primary" data-id="editReportButton" onClick={startEditing}>START EDITING THE REPORT</Button>
                </div>
              ) : undefined}
            />
          </div>
        </div>
      </div>
      {dialog === 'publish' ? (
        <ConfirmDialog
          title="PUBLISH REPORT"
          iconClass="al-ico-publish"
          yes="Publish"
          no="Cancel"
          body={<p>After publishing the report it can no longer be edited</p>}
          onClose={(confirmed) => { setDialog(null); if (confirmed) void publish(); }}
        />
      ) : null}
      {dialog === 'delete' ? (
        <ConfirmDialog
          title="DELETE"
          iconClass="al-ico-trash"
          yes="DELETE"
          no="Cancel"
          body={<p>Permanently Delete Report</p>}
          onClose={(confirmed) => { setDialog(null); if (confirmed) void remove(); }}
        />
      ) : null}
      {dialog === 'move' ? (
        <MoveReportDialog
          report={report}
          onClose={(moved) => {
            setDialog(null);
            if (moved) { void invalidate(); navigate(routes.report(report.id, moved.project_id)); }
          }}
        />
      ) : null}
      <ToastHost />
    </div>
  );
}

