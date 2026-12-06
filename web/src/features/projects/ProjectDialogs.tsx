import { useEffect, useMemo, useState, useTransition } from 'react';
import { Button, Modal, useDebouncedValue } from '../../components/ui';
import { api } from '../../lib/api';
import {
  OUTPUT_DEST_PATTERN,
  deleteStatsBreakdown,
  escapeRegex,
  isDeletableProject,
  locationOf,
  shortName,
  useInvalidateProjects,
  useProjectOptions,
  validateProjectDelete,
  type DeleteStats,
  type ProjectRow,
} from './api';
import { EntitySelector, type EntityOption } from './EntitySelector';
import { ConfirmDialog, OutlinedField, toast } from './widgets';
import { errorMessage } from '../../lib/json';
import { fireAndForget } from '../../lib/async';

export const PROJECTS_ROOT = 'Projects root';

function errorText(error: unknown) {
  return errorMessage(error);
}

/** Options for the project-path selector, including the virtual "Projects root" entry. */
export function useProjectPathOptions(text: string, includeRoot = true) {
  const search = useDebouncedValue(text === PROJECTS_ROOT ? '' : text, 250);
  const query = useProjectOptions(search);
  const projects = useMemo(() => (query.data?.pages.flatMap((page) => page.projects) ?? []), [query.data]);
  const showRoot = includeRoot && (text === '' || PROJECTS_ROOT.toLowerCase().includes(text.toLowerCase()));
  const options: EntityOption[] = useMemo(
    () => [...(showRoot ? [{ id: null, name: PROJECTS_ROOT }] : []), ...projects.map((project) => ({ id: project.id, name: project.name }))],
    [projects, showRoot],
  );
  return {
    options,
    names: options.map((option) => option.name),
    loading: query.isFetching,
    hasMore: Boolean(query.hasNextPage),
    loadMore: () => { if (query.hasNextPage && !query.isFetchingNextPage) void query.fetchNextPage(); },
    ready: !query.isLoading,
  };
}

async function projectExists(fullName: string) {
  const data = await api<{ projects: Array<{ id: string }> }>('projects.get_all_ex', {
    name: `^${escapeRegex(fullName)}$`,
    search_hidden: true,
    only_fields: ['name'],
  });
  return (data.projects ?? []).length > 0;
}

/* ---------------- NEW PROJECT (project-dialog create mode) ---------------- */

/** Dialog to create a project. */
export function NewProjectDialog({
  baseProject,
  onClose,
}: {
  baseProject?: Pick<ProjectRow, 'id' | 'name'> | null;
  onClose: (created: boolean) => void;
}) {
  const invalidate = useInvalidateProjects();
  const [name, setName] = useState('');
  const [parent, setParent] = useState(baseProject && baseProject.id !== '*' && baseProject.name ? baseProject.name : PROJECTS_ROOT);
  const [description, setDescription] = useState('');
  const [destination, setDestination] = useState('');
  const [touched, setTouched] = useState(false);
  const [exists, setExists] = useState(false);
  const [saving, startSaving] = useTransition();
  const [serverError, setServerError] = useState<string | null>(null);
  const parentOptions = useProjectPathOptions(parent);

  const trimmed = name.trim();
  const fullName = `${parent === PROJECTS_ROOT || !parent ? '' : `${parent}/`}${name}`;
  const debouncedFull = useDebouncedValue(fullName, 300);

  useEffect(() => {
    const scope = { cancelled: false };
    if (!debouncedFull.trim() || name.includes('/')) { setExists(false); return undefined; }
    fireAndForget(async () => { const value = await projectExists(debouncedFull); if (!scope.cancelled) setExists(value); });
    return () => { scope.cancelled = true; };
  }, [debouncedFull, name]);

  const nameError = name.includes('/') ? "Project name can't contain slash (/)"
    : name && !trimmed ? "Name can't contain only spaces."
      : exists ? 'Project name in this path already exists.'
        : touched && !name ? 'Please add name.' : null;
  const parentError = !parent.trim() ? 'Please add name.' : null;
  const destError = destination && !OUTPUT_DEST_PATTERN.test(destination) ? 'Illegal output destination (e.g. s3://bucket. gs://bucket)' : null;
  const invalid = !trimmed || Boolean(nameError) || Boolean(parentError) || Boolean(destError);

  const create = () => startSaving(async () => {
    setServerError(null);
    try {
      await api('projects.create', {
        name: fullName,
        ...(description ? { description } : {}),
        default_output_destination: destination === '' ? null : destination,
      });
      toast(`${shortName(fullName)} has been created successfully in ${locationOf(fullName)}`);
      await invalidate();
      onClose(true);
    } catch (error) {
      toast('Project Created Failed', 'error');
      setServerError(errorText(error));
    }
  });

  return (
    <Modal title="NEW PROJECT" iconClass="al-ico-projects" width={640} onClose={() => onClose(false)}>
      <form className="pr-form" onSubmit={(event) => { event.preventDefault(); if (!invalid && !saving) void create(); }}>
        <OutlinedField label="Project name" required error={nameError}>
          <input className="pr-input" value={name} autoFocus autoComplete="off" aria-label="Project name" onBlur={() => setTouched(true)} onChange={(event) => setName(event.target.value)} />
        </OutlinedField>
        <EntitySelector
          label="Create in"
          required
          value={parent}
          onChange={setParent}
          options={parentOptions.options}
          error={parentError}
          loading={parentOptions.loading}
          hasMore={parentOptions.hasMore}
          onLoadMore={parentOptions.loadMore}
          onCreateNew={() => undefined}
        />
        <OutlinedField label="Description">
          <textarea className="pr-input pr-textarea" value={description} aria-label="Description" onChange={(event) => setDescription(event.target.value)} />
        </OutlinedField>
        <OutlinedField label="Default output destination" error={destError}>
          <input className="pr-input" value={destination} placeholder="e.g. s3://bucket. gs://bucket" aria-label="Default output destination" onChange={(event) => setDestination(event.target.value)} />
        </OutlinedField>
        {serverError ? <div className="pr-form__error" role="alert">{serverError}</div> : null}
        <div className="pr-form__actions">
          <Button type="submit" variant="primary" disabled={invalid || saving} data-id="Create Project">CREATE PROJECT</Button>
        </div>
      </form>
    </Modal>
  );
}

/* ---------------- MOVE TO (project-move-to-form) ---------------- */

/** Dialog to move a project. */
export function MoveProjectDialog({ project, onClose }: { project: ProjectRow; onClose: (moved: boolean) => void }) {
  const invalidate = useInvalidateProjects();
  const [destination, setDestination] = useState('');
  const [touched, setTouched] = useState(false);
  const [saving, startSaving] = useTransition();
  const [conflict, setConflict] = useState(false);
  const options = useProjectPathOptions(destination);
  const from = locationOf(project.name);
  const base = shortName(project.name);
  const target = destination === PROJECTS_ROOT ? '' : destination;
  const debounced = useDebouncedValue(target, 300);

  useEffect(() => {
    const scope = { cancelled: false };
    if (!debounced.trim()) { setConflict(false); return undefined; }
    fireAndForget(async () => { const value = await projectExists(`${debounced}/${base}`); if (!scope.cancelled) setConflict(value); });
    return () => { scope.cancelled = true; };
  }, [debounced, base]);

  const error = touched && !destination.trim() ? 'Please provide a Project'
    : destination && destination === from ? "Can't move a project to its current location"
      : target === project.name || target.startsWith(`${project.name}/`) ? "Can't move a project to its nested projects"
        : conflict ? `${destination} already contains a project named ${base}`
          : destination && !destination.trim() ? "Project name can't contain only spaces." : null;
  const disabled = !destination.trim() || Boolean(error) || saving;

  const move = () => startSaving(async () => {
    try {
      await api('projects.move', { project: project.id, new_location: target });
      toast(`${base} has been moved from ${from} to ${destination}`);
      await invalidate();
      onClose(true);
    } catch (e) {
      toast(`Project Move Failed: ${errorText(e)}`, 'error');
    }
  });

  return (
    <Modal title="MOVE TO" iconClass="al-ico-move-to" width={640} onClose={() => onClose(false)}>
      <div className="pr-dynamic-subtitle">
        <div>Move</div>
        <div><span className="pr-pname">{base}</span> from <span className="pr-pname">{from}</span></div>
        <div>To</div>
        <div>{destination ? <span className="pr-pname">{destination}</span> : <span className="pr-pholder">Project…</span>}</div>
      </div>
      <form className="pr-form" onSubmit={(event) => { event.preventDefault(); if (!disabled) void move(); }}>
        <div onBlur={() => setTouched(true)}>
          <EntitySelector
            label="Destination"
            required
            value={destination}
            onChange={setDestination}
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
          <Button variant="outlined" type="button" onClick={() => onClose(false)} data-id="CancelButton">CANCEL</Button>
          <Button variant="primary" type="submit" disabled={disabled} data-id="MoveButton">MOVE</Button>
        </div>
      </form>
    </Modal>
  );
}

/* ---------------- DELETE (check + CommonDeleteDialog) ---------------- */

type ProjectDeleteResult = { urls?: { model_urls?: string[]; artifact_urls?: string[]; event_urls?: string[] } };

/** Validates and confirms a project delete. */
export function DeleteProjectFlow({ project, onClose }: { project: ProjectRow; onClose: (deleted: boolean) => void }) {
  const [stats, setStats] = useState<DeleteStats | null>(null);
  const [failure, setFailure] = useState<string | null>(null);

  useEffect(() => {
    const scope = { cancelled: false };
    fireAndForget(async () => {
      const value = await validateProjectDelete(project.id);
      if (!scope.cancelled) setStats(value);
    }, (error) => { if (!scope.cancelled) setFailure(errorText(error)); });
    return () => { scope.cancelled = true; };
  }, [project.id]);

  if (failure) {
    return <ConfirmDialog title="Unable to Delete Project" iconClass="al-ico-alert" yes="OK" hideNo body={failure} onClose={() => onClose(false)} />;
  }
  if (!stats) return null;
  const name = shortName(project.name);
  if (!isDeletableProject(stats)) {
    return (
      <ConfirmDialog
        title="Unable to Delete Project"
        iconClass="al-ico-alert"
        yes="OK"
        hideNo
        onClose={() => onClose(false)}
        body={(
          <>
            <p>You cannot delete project &quot;<b>{name}</b>&quot; with un-archived tasks, pipelines or datasets.</p>
            <p>You have {deleteStatsBreakdown(stats, 'unarchived', 'un-archived task')} in this project.</p>
            <p>If you wish to delete this project, you must first archive, delete, or move these items to another project.</p>
          </>
        )}
      />
    );
  }
  return <DeleteProjectDialog project={project} stats={stats} onClose={onClose} />;
}

async function deleteFile(url: string): Promise<boolean> {
  try {
    const response = await fetch(url, { method: 'DELETE', credentials: 'include' });
    return response.ok || response.status === 404;
  } catch {
    return false;
  }
}

function DeleteProjectDialog({ project, stats, onClose }: { project: ProjectRow; stats: DeleteStats; onClose: (deleted: boolean) => void }) {
  const invalidate = useInvalidateProjects();
  const [deleteArtifacts, setDeleteArtifacts] = useState(true);
  const [progress, setProgress] = useState<{ total: number; done: number } | null>(null);
  const [inProgress, startDelete] = useTransition();
  const [failedFiles, setFailedFiles] = useState<string[]>([]);
  const [filesOpen, setFilesOpen] = useState(false);
  const [finished, setFinished] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const breakdown = deleteStatsBreakdown(stats, 'total', 'task');
  const message = breakdown.trim().length > 0 ? `${breakdown} will be deleted, including their artifacts. This may take a few minutes.` : '';

  const remove = () => startDelete(async () => {
    try {
      const res = await api<ProjectDeleteResult>('projects.delete', {
        project: project.id,
        delete_contents: true,
        delete_external_artifacts: deleteArtifacts,
        force: true,
      });
      await invalidate();
      const urls = deleteArtifacts ? [...(res.urls?.model_urls ?? []), ...(res.urls?.artifact_urls ?? []), ...(res.urls?.event_urls ?? [])] : [];
      if (urls.length === 0) { onClose(true); return; }
      setProgress({ total: urls.length, done: 0 });
      // Files are deleted one by one so the progress bar can advance.
      const failed = await urls.reduce<Promise<string[]>>(async (previous, url, index) => {
        const failures = await previous;
        const deleted = await deleteFile(url);
        setProgress({ total: urls.length, done: index + 1 });
        return deleted ? failures : [...failures, url];
      }, Promise.resolve([]));
      setFailedFiles(failed);
      if (failed.length === 0) onClose(true);
      else { setFilesOpen(true); setFinished(true); }
    } catch (e) {
      setError(errorText(e));
    }
  });

  const percent = progress ? Math.round((progress.done / progress.total) * 100) : 0;
  return (
    <Modal title="Delete project" iconClass="al-ico-trash" width={500} onClose={() => { if (!inProgress || finished) onClose(finished); }}>
      {!inProgress ? (
        <div className="pr-delete">
          <div className="pr-delete__question">
            Are you sure you want to delete &quot;<span className="pr-delete__name" title={shortName(project.name)}>{shortName(project.name)}</span>&quot; ?
          </div>
          <div className="pr-delete__message">{message}</div>
          <label className="pr-delete__checkbox">
            <input type="checkbox" checked={deleteArtifacts} onChange={(event) => setDeleteArtifacts(event.target.checked)} data-id="removeArtifactsCheckbox" />
            <span>Remove all related artifacts and debug samples from ClearML file server</span>
          </label>
          {error ? <div className="pr-form__error" role="alert">{error}</div> : null}
          <div className="pr-delete__buttons">
            <Button variant="outlined" onClick={() => onClose(false)} data-id="CancelButton">CANCEL</Button>
            <Button variant="danger" onClick={() => void remove()} data-id="DeleteButton">DELETE</Button>
          </div>
        </div>
      ) : (
        <div className="pr-delete">
          <div>Deleting {percent > 0 ? `${percent}%` : ''}</div>
          <div className="pr-progress"><div className={`pr-progress__bar${progress ? '' : ' pr-progress__bar--indeterminate'}`} style={progress ? { width: `${percent}%` } : undefined} /></div>
          {progress ? <div className={`pr-delete__progress-message${finished ? ' pr-delete__progress-message--ok' : ''}`}>{finished ? 'Some artifacts were not deleted' : 'Deleting artifacts. This may take some time. Please do not close the window.'}</div> : null}
          {failedFiles.length > 0 ? (
            <div className="pr-delete__files">
              <button type="button" className="pr-delete__files-toggle" onClick={() => setFilesOpen((value) => !value)}>
                <span className={`al-icon al-ico-caret-right${filesOpen ? ' pr-rot' : ''}`} />The following artifacts were not deleted:
              </button>
              {filesOpen ? <div className="pr-delete__files-list">{failedFiles.slice(0, 1000).map((file) => <div key={file}>{file}</div>)}</div> : null}
            </div>
          ) : null}
          {finished ? <div className="pr-delete__buttons"><Button variant="outlined" onClick={() => onClose(true)}>CLOSE</Button></div> : null}
        </div>
      )}
    </Modal>
  );
}
