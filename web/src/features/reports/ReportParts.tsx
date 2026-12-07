import { useEffect, useRef, useState, type KeyboardEvent, type MouseEvent, useTransition } from 'react';
import { Button, Modal, useDebouncedValue } from '../../components/ui';
import { formatRelative } from '../../lib/format';
import { routes } from '../../lib/routes';
import { api } from '../../lib/api';
import { EntitySelector } from '../projects/EntitySelector';
import { PROJECTS_ROOT, useProjectPathOptions } from '../projects/ProjectDialogs';
import { Menu, MenuDivider, MenuItem, OutlinedField, TagList, toast, useMenuClose } from '../projects/widgets';
import { isExampleReport, projectPathName, useReportReadOnly, type IReport } from './api';
import { errorMessage } from '../../lib/json';

/* ---------- Tags menu (sm-tags-menu) ---------- */

/** Tag picker for reports. */
export function TagsMenuPanel({ existing, allTags, onSelect }: { existing: string[]; allTags: string[]; onSelect: (tag: string) => void }) {
  const [text, setText] = useState('');
  const input = useRef<HTMLInputElement>(null);
  useEffect(() => { input.current?.focus(); }, []);
  const term = text.trim();
  const options = allTags.filter((tag) => !existing.includes(tag) && tag.toLowerCase().includes(term.toLowerCase()));
  const submit = () => { if (term && !existing.includes(term)) onSelect(term); };
  return (
    <div className="pr-tags-menu" onKeyDown={(event: KeyboardEvent) => event.stopPropagation()}>
      <div className="pr-filter-search">
        <input ref={input} value={text} placeholder="Add Tag" autoComplete="off" aria-label="Add Tag" onChange={(event) => setText(event.target.value)} onKeyDown={(event) => { if (event.key === 'Enter') { event.preventDefault(); submit(); } }} />
        {text ? <button type="button" onClick={() => setText('')} aria-label="Clear"><span className="al-icon al-ico-dialog-x" /></button> : <span className="al-icon al-ico-search" />}
      </div>
      <div className="pr-filter-results">
        {term && !allTags.includes(term) && !existing.includes(term) ? (
          <button type="button" className="pr-menu-item" data-id="createNewTag" onClick={submit}>&quot;{term}&quot; <span className="pr-select__new">(Create New)</span></button>
        ) : null}
        {options.map((tag) => <button type="button" className="pr-menu-item" key={tag} onClick={() => onSelect(tag)}><span className="pr-menu-item__label">{tag}</span></button>)}
      </div>
    </div>
  );
}

/** "Add tag" menu entry with its picker. */
export function AddTagMenu({ existing, allTags, onSelect, button }: {
  existing: string[];
  allTags: string[];
  onSelect: (tag: string) => void;
  button: (state: { open: boolean; toggle: () => void }) => React.ReactNode;
}) {
  return (
    <Menu className="pr-tags-anchor" button={button}>
      <MenuTagsInner existing={existing} allTags={allTags} onSelect={onSelect} />
    </Menu>
  );
}


function MenuTagsInner({ existing, allTags, onSelect }: { existing: string[]; allTags: string[]; onSelect: (tag: string) => void }) {
  const close = useMenuClose();
  return <TagsMenuPanel existing={existing} allTags={allTags} onSelect={(tag) => { onSelect(tag); close(); }} />;
}

/* ---------- Status label ---------- */

/** Draft or published label of a report. */
export function StatusLabel({ status }: { status?: string }) {
  const published = status === 'published';
  return (
    <span className={`pr-report-status${published ? ' pr-report-status--published' : ''}`} data-id="reportStatus">
      <span className={`al-icon ${published ? 'al-ico-status-published' : 'al-ico-status-draft'}`} />
      {published ? 'Published' : 'Draft'}
    </span>
  );
}

/** Project path without the hidden .reports folder. */
export function cleanProjectPath(name?: string) {
  return (name ?? '').replace(/\/?\.reports$/, '') || 'Projects root';
}

/* ---------- Report card ---------- */

/** Report card with status, tags and a menu. */
export function ReportCard({
  report,
  allTags,
  isArchive,
  hideMenu,
  onOpen,
  onRename,
  onShare,
  onMoveTo,
  onAddTag,
  onRemoveTag,
  onArchive,
  onDelete,
}: {
  report: IReport;
  allTags: string[];
  isArchive: boolean;
  hideMenu?: boolean;
  onOpen: (report: IReport) => void;
  onRename: (report: IReport, name: string) => void;
  onShare: (report: IReport) => void;
  onMoveTo: (report: IReport) => void;
  onAddTag: (report: IReport, tag: string) => void;
  onRemoveTag: (report: IReport, tag: string) => void;
  onArchive: (report: IReport, archive: boolean) => void;
  onDelete: (report: IReport) => void;
}) {
  const example = isExampleReport(report);
  const readOnly = useReportReadOnly(report);
  const [renaming, setRenaming] = useState(false);
  const [name, setName] = useState(report.name);
  const nameError = name.trim().length < 3;
  const commit = () => {
    if (!nameError && name !== report.name) onRename(report, name.trim());
    setRenaming(false);
  };
  const stop = (event: MouseEvent) => event.stopPropagation();
  return (
    <div className="pr-report-card" onClick={() => onOpen(report)} role="link" tabIndex={0} data-id="reportCard" onKeyDown={(event) => { if (event.key === 'Enter' && !renaming) onOpen(report); }}>
      <div className="pr-report-card__container">
        <header className={renaming ? 'rename-state' : undefined}>
          <div className="card-name">
            {renaming ? (
              <input
                className="rename-input"
                value={name}
                autoFocus
                aria-label="Report name"
                onClick={stop}
                onChange={(event) => setName(event.target.value)}
                onBlur={commit}
                onKeyDown={(event) => {
                  if (event.key === 'Enter') commit();
                  if (event.key === 'Escape') { setName(report.name); setRenaming(false); }
                }}
              />
            ) : (
              <span className="title">
                <span className="report-name" title={report.name}>{report.name}</span>
                {report.project?.name !== '.reports' ? <span className="al-icon al-ico-project-path sm pr-report-card__path" title={cleanProjectPath(report.project?.name)} /> : null}
              </span>
            )}
            {!hideMenu && !readOnly ? (
              <Menu
                className="menu-wrapper"
                button={({ open, toggle }) => (
                  <button type="button" className={`pr-card-menu-button${open ? ' menu-opened' : ''}`} aria-label="Report menu" onClick={toggle}>
                    <span className="al-icon al-ico-bars-menu" />
                  </button>
                )}
              >
                <MenuItem label="Rename" icon="al-ico-edit" dataId="renameOption" onClick={() => { setName(report.name); setRenaming(true); }} />
                <MenuItem label="Share" icon="al-ico-shared-item" dataId="shareOption" onClick={() => onShare(report)} />
                <TagSubMenu report={report} allTags={allTags} onAddTag={onAddTag} />
                <MenuDivider />
                <MenuItem label="Move to" icon="al-ico-move-to" dataId="moveToOption" onClick={() => onMoveTo(report)} />
                <MenuItem label={isArchive ? 'Restore from archive' : 'Archive'} icon={isArchive ? 'al-ico-restore' : 'al-ico-archive'} dataId="archiveOption" onClick={() => onArchive(report, !isArchive)} />
                {isArchive ? <MenuItem label="Delete" icon="al-ico-trash" dataId="deleteOption" onClick={() => onDelete(report)} /> : null}
              </Menu>
            ) : null}
          </div>
          <div className="sub-title"><div>{report.user?.name}</div></div>
          <div className="sub-title">
            <div className="last-run" title={report.last_update ? new Date(report.last_update).toLocaleString() : undefined}>{report.last_update ? `Updated ${formatRelative(report.last_update).replace(/ ago$/, '')} ago` : ''}</div>
            <StatusLabel status={report.status} />
          </div>
        </header>
        <div className="line" />
        <div className="comment"><span>{report.comment}</span></div>
        <footer>
          {!hideMenu && !readOnly ? <TagList tags={report.tags} onRemove={(tag) => onRemoveTag(report, tag)} /> : <TagList tags={report.tags} />}
          {example ? <div className="ribbon"><div className="txt">EXAMPLE</div></div> : null}
        </footer>
      </div>
    </div>
  );
}


function TagSubMenu({ report, allTags, onAddTag }: { report: IReport; allTags: string[]; onAddTag: (report: IReport, tag: string) => void }) {
  const [open, setOpen] = useState(false);
  const close = useMenuClose();
  return (
    <div className="pr-submenu">
      <button type="button" className={`pr-menu-item${open ? ' pr-menu-item--open' : ''}`} data-id="addTagOption" onClick={() => setOpen((value) => !value)}>
        <span className="al-icon al-ico-tag" />
        <span className="pr-menu-item__label">Add Tag</span>
        <span className="al-icon al-ico-caret-right pr-menu-item__check" />
      </button>
      {open ? (
        <div className="pr-menu-panel pr-submenu__panel">
          <div className="pr-menu-content">
            <TagsMenuPanel existing={report.tags ?? []} allTags={allTags} onSelect={(tag) => { onAddTag(report, tag); close(); }} />
          </div>
        </div>
      ) : null}
    </div>
  );
}

/* ---------- Dialogs ---------- */

type ProjectTarget = { id: string | null; name: string; isNew?: boolean };
const projectRef = (target: ProjectTarget): { id: string | undefined; name: string | undefined } => ({ id: target.id ?? undefined, name: target.name });

function resolveProject(text: string, optionsList: Array<{ id: string | null; name: string }>): ProjectTarget {
  const found = optionsList.find((option) => option.name === text);
  if (found) return { id: found.id, name: found.name };
  return { id: null, name: text, isNew: true };
}

/** Dialog to create a report. */
export function NewReportDialog({ defaultProjectId, defaultProjectName, onClose }: { defaultProjectId?: string; defaultProjectName?: string; onClose: (created?: { id: string; project_id: string }) => void }) {
  const [name, setName] = useState('');
  const [touched, setTouched] = useState(false);
  const [description, setDescription] = useState('');
  const [project, setProject] = useState(defaultProjectName ?? PROJECTS_ROOT);
  const [saving, startSaving] = useTransition();
  const [serverError, setServerError] = useState<string | null>(null);
  const options = useProjectPathOptions(project);
  void defaultProjectId;
  const nameError = touched && !name.trim() ? 'Please add name.' : name && name.trim().length < 3 ? 'Report name should contain at least 3 characters.' : null;
  const projectError = !project.trim() ? 'Please select project.' : null;
  const invalid = !name.trim() || name.trim().length < 3 || Boolean(projectError);

  const create = () => startSaving(async () => {
    setServerError(null);
    try {
      const target = resolveProject(project, options.options);
      const projectId = target.isNew ? (await api<{ id: string }>('projects.create', { name: target.name })).id : target.id ?? undefined;
      const created = await api<{ id: string; project_id: string }>('reports.create', {
        name: name.trim(),
        ...(description ? { comment: description } : {}),
        ...(projectId ? { project: projectId } : {}),
      });
      onClose(created);
    } catch (error) {
      setServerError(errorMessage(error));
      toast('failed to create a new report', 'error');
    }
  });

  return (
    <Modal title="CREATE NEW REPORT" iconClass="al-ico-reports" width={640} onClose={() => onClose()}>
      <form className="pr-form" onSubmit={(event) => { event.preventDefault(); if (!invalid && !saving) void create(); }}>
        <OutlinedField label="Report name" error={nameError}>
          <input className="pr-input" value={name} autoFocus autoComplete="off" aria-label="Report name" onBlur={() => setTouched(true)} onChange={(event) => setName(event.target.value)} />
        </OutlinedField>
        <EntitySelector
          label="Project"
          required
          value={project}
          onChange={setProject}
          options={options.options}
          error={projectError}
          loading={options.loading}
          hasMore={options.hasMore}
          onLoadMore={options.loadMore}
          onCreateNew={() => undefined}
        />
        <OutlinedField label="Description">
          <textarea className="pr-input pr-textarea" value={description} aria-label="Description" onChange={(event) => setDescription(event.target.value)} />
        </OutlinedField>
        {serverError ? <div className="pr-form__error" role="alert">{serverError}</div> : null}
        <div className="pr-form__actions">
          <Button type="submit" variant="primary" disabled={invalid || saving} data-id="Create Report">CREATE REPORT</Button>
        </div>
      </form>
    </Modal>
  );
}

/** Dialog to move a report to another project. */
export function MoveReportDialog({ report, onClose }: { report: IReport; onClose: (moved?: { project_id: string; project_name: string }) => void }) {
  const current = projectPathName(report) || PROJECTS_ROOT;
  const [project, setProject] = useState(current);
  const [touched, setTouched] = useState(false);
  const [saving, startSaving] = useTransition();
  const options = useProjectPathOptions(project);
  const debounced = useDebouncedValue(project, 0);
  void debounced;
  const same = project === current;
  const error = touched && !project.trim() ? 'Please provide a Project' : same && touched ? "Can't move the report to its current location" : null;
  const disabled = !project.trim() || same || saving;

  const move = () => startSaving(async () => {
    try {
      const target = project === PROJECTS_ROOT ? { id: undefined, name: undefined } : projectRef(resolveProject(project, options.options));
      const res = await api<{ project_id: string }>('reports.move', {
        task: report.id,
        ...(target.id ? { project: target.id } : {}),
        ...(!target.id && target.name ? { project_name: target.name } : {}),
        ...(target.id && target.name ? { project_name: target.name } : {}),
      });
      toast(`Report moved successfully to ${target.name ?? 'Projects root'}`);
      onClose({ project_id: res.project_id, project_name: target.name ?? 'Projects root' });
    } catch (e) {
      toast(`failed to move report: ${errorMessage(e)}`, 'error');
    }
  });

  const reference = report.name.length > 80 ? `${report.name.slice(0, 77)}...` : report.name;
  return (
    <Modal title="MOVE TO PROJECT" iconClass="al-ico-move-to" width={640} onClose={() => onClose()}>
      <div className="pr-dynamic-subtitle">
        <b>{reference}</b> will be moved from <b>{current}</b> to the selected project.
      </div>
      <form className="pr-form" onSubmit={(event) => { event.preventDefault(); if (!disabled) void move(); }}>
        <div onBlur={() => setTouched(true)}>
          <EntitySelector
            label="Project"
            required
            value={project}
            onChange={setProject}
            options={options.options}
            error={error}
            loading={options.loading}
            hasMore={options.hasMore}
            onLoadMore={options.loadMore}
            onCreateNew={() => undefined}
            autoFocus
          />
        </div>
        <div className="pr-form__actions pr-form__actions--row">
          <Button variant="primary" type="submit" disabled={disabled} data-id="MoveButton">MOVE</Button>
          <Button variant="outlined" type="button" onClick={() => onClose()} data-id="CancelButton">CANCEL</Button>
        </div>
      </form>
    </Modal>
  );
}

/** URL of a report. */
export function reportRoute(report: IReport) {
  return routes.report(report.id, report.project?.id ?? '*');
}

