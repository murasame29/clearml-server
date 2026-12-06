import { useEffect, useMemo, useRef, useState, type ReactNode, useTransition } from 'react';
import { Modal, useDebouncedValue } from '../../components/ui';
import { fetchProjectOptions, fetchQueues, fetchTasksForEnqueue, type CloneData, type ProjectOption, type QueueRef } from './api';
import { isDevelopment, isReadOnly, type TaskRow } from './model';
import { containsTarget } from '../../lib/dom';
import { errorMessage } from '../../lib/json';
import { fireAndForget } from '../../lib/async';

export const DIALOG_MD = 640;

/** Shortens text to `max` characters with an ellipsis. */
export const truncate = (value: string, max = 80) => (value.length > max ? `${value.slice(0, max - 3)}...` : value);

/** Button row of a dialog. */
export function DialogButtons({ children, align }: { children: ReactNode; align?: 'start' }) {
  return <div className={`tk-dialog-buttons${align === 'start' ? ' start' : ''}`}>{children}</div>;
}

/** Primary dialog button. */
export function FlatButton({ children, onClick, disabled, testId }: { children: ReactNode; onClick: () => void; disabled?: boolean; testId?: string }) {
  return <button type="button" className="btn btn--flat tk-btn-flat" onClick={onClick} disabled={disabled} data-id={testId}>{children}</button>;
}

/** Secondary dialog button. */
export function StrokedButton({ children, onClick, disabled, testId }: { children: ReactNode; onClick: () => void; disabled?: boolean; testId?: string }) {
  return <button type="button" className="btn btn--stroked tk-btn-stroked" onClick={onClick} disabled={disabled} data-id={testId}>{children}</button>;
}

/** Bold text with an optional title. */
export function Bold({ children, title }: { children: ReactNode; title?: string }) {
  return <b title={title}>{children}</b>;
}

/** Names of the tasks an action applies to. */
export function TaskNames({ tasks }: { tasks: TaskRow[] }) {
  if (tasks.length === 1) {
    return <span className="tk-ellipsis-inline tk-bold" title={tasks[0].name}>{tasks[0].name}</span>;
  }
  return <span className="tk-bold">{tasks.length} tasks</span>;
}

/* ------------------------------ Confirm ------------------------------ */

/** Yes/no confirmation dialog. */
export function ConfirmDialog({
  title, iconClass, children, yes, no = 'Cancel', onResult, extra,
}: {
  title: string;
  iconClass: string;
  children: ReactNode;
  yes: string;
  no?: string;
  onResult: (confirmed: boolean, neverShowAgain?: boolean) => void;
  extra?: ReactNode;
}) {
  const [never, setNever] = useState(false);
  return (
    <Modal title={title} iconClass={iconClass} width={DIALOG_MD} onClose={() => onResult(false)}>
      <div className="tk-dialog-text">{children}</div>
      {extra ? <label className="tk-checkbox"><input type="checkbox" checked={never} onChange={(event) => setNever(event.target.checked)} /><span>Don&apos;t show this again</span></label> : null}
      <DialogButtons>
        <FlatButton onClick={() => onResult(true, never)} testId="ConfirmButton">{yes.toUpperCase()}</FlatButton>
        <StrokedButton onClick={() => onResult(false)} testId="CancelButton">{no.toUpperCase()}</StrokedButton>
      </DialogButtons>
    </Modal>
  );
}

/* ------------------------------ Autocomplete ------------------------------ */

/** Outlined form field with a floating label and error text. */
export function OutlineField({ label, children, error, focused }: { label: string; children: ReactNode; error?: string | null; focused?: boolean }) {
  return (
    <div className={`tk-outline${focused ? ' focused' : ''}${error ? ' invalid' : ''}`}>
      <fieldset aria-hidden="true"><legend><span>{label}</span></legend></fieldset>
      <label className="tk-outline__label">{label}</label>
      {children}
      {error ? <div className="tk-outline__error">{error}</div> : null}
    </div>
  );
}

/** Calls `onClose` on a click outside the returned element. */
export function useOutsideClose(onClose: () => void) {
  const ref = useRef<HTMLDivElement>(null);
  useEffect(() => {
    const handler = (event: MouseEvent) => {
      if (ref.current && !containsTarget(ref.current, event.target)) onClose();
    };
    document.addEventListener('mousedown', handler);
    return () => document.removeEventListener('mousedown', handler);
  }, [onClose]);
  return ref;
}

/** Text field with a suggestion list and an optional "create new" entry. */
export function Autocomplete<T extends { id?: string }>({
  label, value, onChange, options, display, onSelect, createNew, error, placeholder, autoFocus, testId, loading,
}: {
  label: string;
  value: string;
  onChange: (value: string) => void;
  options: T[];
  display: (item: T) => string;
  onSelect: (item: T) => void;
  createNew?: (name: string) => T;
  error?: string | null;
  placeholder?: string;
  autoFocus?: boolean;
  testId?: string;
  loading?: boolean;
}) {
  const [open, setOpen] = useState(false);
  const ref = useOutsideClose(() => setOpen(false));
  const exact = options.some((item) => display(item) === value.trim());
  return (
    <div className="tk-autocomplete" ref={ref}>
      <OutlineField label={label} error={error} focused={open}>
        <input
          className="tk-outline__input"
          value={value}
          placeholder={placeholder}
          autoFocus={autoFocus}
          data-id={testId}
          autoComplete="off"
          onFocus={() => setOpen(true)}
          onChange={(event) => { onChange(event.target.value); setOpen(true); }}
        />
      </OutlineField>
      {open ? (
        <div className="tk-autocomplete__panel" role="listbox">
          {createNew && value.trim() && !exact ? (
            <button type="button" className="tk-autocomplete__item" onClick={() => { onSelect(createNew(value.trim())); setOpen(false); }}>
              &quot;{value.trim()}&quot; <span className="tk-new">(Create New)</span>
            </button>
          ) : null}
          {options.map((item) => (
            <button type="button" key={item.id ?? display(item)} className="tk-autocomplete__item" title={display(item)} onClick={() => { onSelect(item); setOpen(false); }}>
              {display(item)}
            </button>
          ))}
          {loading ? <div className="tk-autocomplete__empty">Loading…</div> : null}
        </div>
      ) : null}
    </div>
  );
}

function useProjectSearch(initial: string) {
  const [search, setSearch] = useState(initial);
  const debounced = useDebouncedValue(search, 250);
  const [options, setOptions] = useState<ProjectOption[] | null>(null);
  useEffect(() => {
    const scope = { cancelled: false };
    fireAndForget(async () => { const projects = await fetchProjectOptions(debounced); if (!scope.cancelled) setOptions(projects); }, () => { if (!scope.cancelled) setOptions([]); });
    return () => { scope.cancelled = true; };
  }, [debounced]);
  return { search, setSearch, options };
}

/* ------------------------------ Select queue ------------------------------ */

const DEFAULT_QUEUE_TAG = 'default';
const queueMemory: { previous: QueueRef | null } = { previous: null };
/** Remembers the queue used last so the next enqueue dialog preselects it. */
export const setPreviouslyUsedQueue = (queue: QueueRef) => { queueMemory.previous = queue; };

/** Picks the last used queue, else the default-tagged one, else the first. */
export function pickDefaultQueue(queues: QueueRef[]) {
  return queues.find((queue) => queueMemory.previous?.id === queue.id) ?? queues.find((queue) => queue.system_tags?.includes(DEFAULT_QUEUE_TAG)) ?? queues[0];
}

/** Dialog to choose the queue to enqueue tasks to. */
export function SelectQueueDialog({ tasks, retry, onResult }: { tasks: TaskRow[]; retry?: boolean; onResult: (queue: QueueRef | null) => void }) {
  const [queues, setQueues] = useState<QueueRef[] | null>(null);
  const [forEnqueue, setForEnqueue] = useState<TaskRow[] | null>(null);
  const [text, setText] = useState('');
  const [selected, setSelected] = useState<QueueRef | null>(null);

  useEffect(() => {
    fireAndForget(async () => {
      const list = await fetchQueues();
      setQueues(list);
      const initial = pickDefaultQueue(list);
      if (initial) { setSelected(initial); setText(initial.caption ?? initial.name); }
    });
    fireAndForget(async () => { setForEnqueue(await fetchTasksForEnqueue(tasks.map((task) => task.id))); }, () => setForEnqueue([]));
  }, [tasks]);

  const warning = forEnqueue?.some((task) => {
    const script = task.script;
    return !(script && (script.diff || (script.repository && script.entry_point)));
  });
  const filtered = useMemo(() => {
    const needle = text.toLowerCase();
    if (!selected || selected.caption !== text) return (queues ?? []).filter((queue) => !needle || queue.name.toLowerCase().includes(needle) || queue.display_name?.toLowerCase().includes(needle));
    return queues ?? [];
  }, [queues, text, selected]);
  const reference = tasks.length < 2 ? tasks[0]?.name ?? '' : `${tasks.length} tasks `;

  return (
    <Modal title={`${retry ? 'Retry' : 'Enqueue'} Task`} iconClass={retry ? 'al-ico-retry' : 'al-ico-enqueue'} width={DIALOG_MD} onClose={() => onResult(null)}>
      <form className="tk-form" onSubmit={(event) => { event.preventDefault(); if (selected) onResult(selected); }}>
        {reference ? (
          <p className="tk-enqueue-text">
            <b title={reference.length > 80 ? reference : undefined}>{truncate(reference)}</b>
            {retry ? (
              <> {tasks.length > 1 ? 'have' : 'has'} previously failed - Make sure you’ve corrected the problem before rerunning.<br />Select queue for execution.</>
            ) : <> will be scheduled for execution through the selected queue.</>}
          </p>
        ) : null}
        {warning ? <p className="tk-warning-text"><b>Note: Some tasks seems to not contain any executable code.<br />If enqueued to run, they might produce no results.</b></p> : null}
        <Autocomplete
          label="Queue"
          value={text}
          options={filtered}
          display={(queue) => queue.caption ?? queue.name}
          onChange={(value) => { setText(value); setSelected(null); }}
          onSelect={(queue) => { setSelected(queue); setText(queue.caption ?? queue.name); }}
          error={text && !selected ? 'Please provide a value' : null}
          testId="Select Queue"
        />
      </form>
      <DialogButtons>
        <StrokedButton onClick={() => onResult(null)} testId="CancelButton">CANCEL</StrokedButton>
        <FlatButton onClick={() => selected && onResult(selected)} disabled={!selected} testId="EnqueueButton">ENQUEUE</FlatButton>
      </DialogButtons>
    </Modal>
  );
}

/* ------------------------------ Delete / Reset ------------------------------ */

export type DeleteOutcome = { confirmed: boolean };

/** Delete or reset confirmation that reports per-task failures. */
export function DeleteResetDialog({
  tasks, resetMode, run, onResult,
}: {
  tasks: TaskRow[];
  resetMode: boolean;
  run: (deleteArtifacts: boolean) => Promise<Array<{ id: string; message: string }>>;
  onResult: (confirmed: boolean) => void;
}) {
  const [deleteArtifacts, setDeleteArtifacts] = useState(true);
  const [busy, startBusy] = useTransition();
  const [failed, setFailed] = useState<Array<{ id: string; message: string }> | null>(null);
  const [error, setError] = useState<string | null>(null);
  const devWarning = resetMode && tasks.some((task) => isDevelopment(task));
  const name = tasks.length === 1 ? tasks[0].name : `${tasks.length} tasks`;
  const header = `${resetMode ? 'Reset' : 'Delete'} task${tasks.length > 1 ? 's' : ''}`;

  const confirm = () => startBusy(async () => {
    try {
      const result = await run(deleteArtifacts);
      if (result.length === 0) onResult(true);
      else setFailed(result);
    } catch (err) {
      setError(errorMessage(err));
      setFailed([]);
    }
  });

  if (busy || failed) {
    return (
      <Modal title={header} iconClass={resetMode ? 'al-ico-alert' : 'al-ico-trash'} width={DIALOG_MD} onClose={() => failed && onResult(true)}>
        {!failed ? (
          <div>
            <div>Deleting</div>
            <div className="tk-progress"><span /></div>
          </div>
        ) : (
          <div>
            {error ? <div className="tk-error-text">{error}</div> : null}
            {failed.length > 0 ? (
              <div>
                <div>The following tasks were not {resetMode ? 'reset' : 'deleted'}:</div>
                <ul className="tk-failed-list">
                  {failed.map((item) => {
                    const task = tasks.find((candidate) => candidate.id === item.id);
                    return <li key={item.id}><div>{task?.name ?? item.id}</div><div className="tk-error-reason">{item.message}</div></li>;
                  })}
                </ul>
              </div>
            ) : null}
            <DialogButtons><StrokedButton onClick={() => onResult(true)}>CLOSE</StrokedButton></DialogButtons>
          </div>
        )}
      </Modal>
    );
  }

  return (
    <Modal title={header} iconClass={resetMode ? 'al-ico-alert' : 'al-ico-trash'} width={DIALOG_MD} onClose={() => onResult(false)}>
      {resetMode ? (
        <>
          <div className="tk-dialog-text"><span className="tk-entity-name" title={name}>{name}</span> will be reset.</div>
          {devWarning ? (
            <div className="tk-dialog-text">
              <b>Note: resetting a DEV task</b> Any subsequent runs of the task will overwrite any changes made to it in the Web-App.
              <div>To avoid this, <b>clone the task</b> and work with the cloned task.</div>
            </div>
          ) : null}
        </>
      ) : (
        <>
          <div className="tk-dialog-text tk-center">
            <span>Are you sure you want to delete {tasks.length === 1 ? '"' : ''}</span>
            <span className="tk-entity-name" title={name}>{name}</span>
            <span>{tasks.length === 1 ? '"' : ''} ?</span>
          </div>
          <div className="tk-dialog-text">This will also remove all captured logs, results, artifacts and debug samples.</div>
        </>
      )}
      <label className="tk-checkbox tk-delete-artifacts">
        <input type="checkbox" checked={deleteArtifacts} onChange={(event) => setDeleteArtifacts(event.target.checked)} data-id="removeArtifactsCheckbox" />
        <span>Remove all related artifacts and debug samples from ClearML file server</span>
      </label>
      <DialogButtons>
        <FlatButton onClick={() => void confirm()} testId="DeleteButton">{resetMode ? 'RESET' : 'DELETE'}</FlatButton>
        <StrokedButton onClick={() => onResult(false)} testId="CancelButton">CANCEL</StrokedButton>
      </DialogButtons>
    </Modal>
  );
}

/* ------------------------------ Abort all children ------------------------------ */

/** Confirmation to abort the running children of pipeline tasks. */
export function AbortChildrenDialog({ shouldBeAborted, onResult }: { shouldBeAborted: TaskRow[] | null; onResult: (confirmed: boolean) => void }) {
  return (
    <Modal title="ABORT CHILD TASKS" iconClass="al-ico-abort-all" width={DIALOG_MD} onClose={() => onResult(false)}>
      {shouldBeAborted === null ? <div className="tk-dialog-text">Looking for child running tasks...</div> : (
        <div className="tk-dialog-text">
          {shouldBeAborted.length === 0 ? "Couldn't find any child running tasks" : shouldBeAborted.length === 1 ? 'this will abort one running child task' : `This will abort all ${shouldBeAborted.length} running child tasks`}
        </div>
      )}
      <DialogButtons>
        <StrokedButton onClick={() => onResult(false)} testId="CancelButton">CANCEL</StrokedButton>
        <FlatButton onClick={() => onResult(true)} disabled={!shouldBeAborted?.length} testId="AbortButton">ABORT</FlatButton>
      </DialogButtons>
    </Modal>
  );
}

/* ------------------------------ Clone ------------------------------ */

/** Dialog to clone a task into a project. */
export function CloneDialog({ task, onResult }: { task: TaskRow; onResult: (data: CloneData | null) => void }) {
  const initialProject = isReadOnly(task) ? '' : task.project?.name ?? '';
  const { search, setSearch, options } = useProjectSearch(initialProject);
  const [selected, setSelected] = useState<{ value: string; label: string } | null>(initialProject && task.project?.id ? { value: task.project.id, label: initialProject } : null);
  const [name, setName] = useState(`Clone of ${task.name}`);
  const [comment, setComment] = useState('');
  const [forceParent, setForceParent] = useState(false);
  const [forcePackages, setForcePackages] = useState(false);
  const [touched, setTouched] = useState(false);
  const writable = useMemo(() => (options ?? []).filter((project) => Boolean(project.company?.id)), [options]);
  const projectValue = search.trim();
  const projectError = touched && !projectValue ? 'Please provide a Project' : null;
  const valid = Boolean(projectValue) && Boolean(name.trim());
  const project = selected && selected.label === projectValue ? selected : { value: writable.find((item) => item.name === projectValue)?.id ?? '', label: projectValue };

  return (
    <Modal title="Clone Task" iconClass="al-ico-clone" width={DIALOG_MD} onClose={() => onResult(null)}>
      <div className="tk-dialog-text tk-reference">A draft copy of <b title={task.name.length > 80 ? task.name : undefined}>{truncate(task.name)}</b> will be created.</div>
      <form className="tk-form" onSubmit={(event) => event.preventDefault()}>
        <Autocomplete
          label="Project*"
          value={search}
          options={writable}
          display={(item) => item.name}
          onChange={(value) => { setSearch(value); setTouched(true); setSelected(null); }}
          onSelect={(item) => { setSearch(item.name); setSelected({ value: item.id, label: item.name }); }}
          createNew={(name) => ({ id: '', name })}
          error={projectError}
          loading={options === null}
          testId="ProjectField"
        />
        <OutlineField label="Name*" error={!name.trim() ? 'Please provide a name' : null}>
          <input className="tk-outline__input" value={name} onChange={(event) => setName(event.target.value)} autoComplete="off" data-id="ExperimentName" autoFocus />
        </OutlineField>
        <label className="tk-checkbox" data-id="setAsParentCheckbox">
          <input type="checkbox" checked={forceParent} onChange={(event) => setForceParent(event.target.checked)} />
          <span>Set <b title={task.name.length > 80 ? task.name : undefined}>{truncate(task.name)}</b> <span style={{ whiteSpace: 'nowrap' }}>as parent</span></span>
        </label>
        <label className="tk-checkbox" data-id="forceOriginalPackagesCheckbox">
          <input type="checkbox" checked={forcePackages} onChange={(event) => setForcePackages(event.target.checked)} />
          <span>Force original packages</span>
        </label>
        <OutlineField label="Description">
          <textarea className="tk-outline__input tk-outline__textarea" rows={3} value={comment} onChange={(event) => setComment(event.target.value)} />
        </OutlineField>
      </form>
      <DialogButtons>
        <StrokedButton onClick={() => onResult(null)} testId="CancelButton">CANCEL</StrokedButton>
        <FlatButton onClick={() => valid && onResult({ name: name.trim(), comment, forceParent, forceOriginalPackages: forcePackages, project })} disabled={!valid} testId="CloneButton">CLONE</FlatButton>
      </DialogButtons>
    </Modal>
  );
}

/* ------------------------------ Move to project ------------------------------ */

/** Dialog to move tasks to another project. */
export function MoveDialog({ tasks, onResult }: { tasks: TaskRow[]; onResult: (project: { id?: string | null; name?: string } | null) => void }) {
  const { search, setSearch, options } = useProjectSearch('');
  const [selected, setSelected] = useState<ProjectOption | null>(null);
  const currentProjects = [...new Set(tasks.map((task) => task.project?.id).filter((id) => id !== undefined && id !== ''))];
  const current = (options ?? []).find((project) => project.id === currentProjects[0]) ?? (tasks[0]?.project?.name ? { id: tasks[0].project.id ?? '', name: tasks[0].project.name } : null);
  const reference = tasks.length > 1 ? `${tasks.length} tasks` : tasks[0]?.name ?? '';
  const value = search.trim();
  const writable = useMemo(() => (options ?? []).filter((project) => !!project.company?.id).map((project) => ({ ...project, disabled: project.name === tasks[0]?.project?.name })), [options, tasks]);
  const match = writable.find((project) => project.name === value);
  const same = Boolean(match && currentProjects.includes(match.id));
  const error = !value ? null : same ? "Can't move the task to its current location" : null;
  const valid = Boolean(value) && !same;

  return (
    <Modal title="MOVE TO PROJECT" iconClass="al-ico-move-to" width={DIALOG_MD} onClose={() => onResult(null)}>
      <div className="tk-dialog-text tk-reference">
        <b title={reference.length > 80 ? reference : undefined}>{truncate(reference)}</b> will be moved
        {current ? <span> from <b>{truncate(current.name)}</b></span> : null} to the selected project.
      </div>
      <form className="tk-form" onSubmit={(event) => { event.preventDefault(); if (valid) onResult(selected ?? match ?? { id: '', name: value }); }}>
        <Autocomplete
          label="Project*"
          placeholder="Search for project path"
          value={search}
          options={writable.filter((project) => !project.disabled)}
          display={(item) => item.name}
          onChange={(next) => { setSearch(next); setSelected(null); }}
          onSelect={(item) => { setSearch(item.name); setSelected(item.id ? item : { id: '', name: item.name }); }}
          createNew={(name) => ({ id: '', name, disabled: false })}
          error={error}
          loading={options === null}
          testId="searchForProjectPathField"
          autoFocus
        />
      </form>
      <DialogButtons>
        <FlatButton onClick={() => valid && onResult(selected ?? match ?? { id: '', name: value })} disabled={!valid} testId="MoveButton">MOVE</FlatButton>
        <StrokedButton onClick={() => onResult(null)} testId="CancelButton">CANCEL</StrokedButton>
      </DialogButtons>
    </Modal>
  );
}
