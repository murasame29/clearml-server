import { Suspense, useCallback, useEffect, useRef, useState } from 'react';
import { lazyNamed } from '../../lib/lazy';
import type { ReactNode } from 'react';
import { useLocation, useNavigate } from 'react-router-dom';
import { ArtifactsTab } from './ArtifactsTab';
import { ConfigurationTab } from './ConfigurationTab';
import { DebugImagesTab } from './DebugImagesTab';
import { ExecutionTab } from './ExecutionTab';
import { InfoTab } from './InfoTab';
import { TaskDetailContext } from './context';
import { isEditable, isExample, tasksEdit, useTaskFull, useTaskMutation } from './api';
import type { TaskFull } from './api';
import { IconButton, IdBadge, Icon } from './widgets';
import { TaskMenu } from '../tasks/TaskMenu';
import type { TaskRow } from '../tasks/model';
import './task-detail.css';
import { containsTarget } from '../../lib/dom';
import { Loading } from '../../components/ui';

// The chart tabs pull in plotly, so they load when first opened.
const ScalarsTab = lazyNamed(async () => (await import('./ScalarsTab')).ScalarsTab);
const PlotsTab = lazyNamed(async () => (await import('./PlotsTab')).PlotsTab);
const ConsoleTab = lazyNamed(async () => (await import('./ConsoleTab')).ConsoleTab);

export const TASK_TABS = [
  { key: 'execution', label: 'EXECUTION', path: 'execution' },
  { key: 'hyper-params', label: 'CONFIGURATION', path: 'hyper-params' },
  { key: 'artifacts', label: 'ARTIFACTS', path: 'artifacts' },
  { key: 'general', label: 'INFO', path: 'general' },
  { key: 'log', label: 'CONSOLE', path: 'log' },
  { key: 'scalars', label: 'SCALARS', path: 'scalars' },
  { key: 'plots', label: 'PLOTS', path: 'plots' },
  { key: 'debugImages', label: 'DEBUG SAMPLES', path: 'debugImages' },
] as const;

const STATUS_LABELS: Record<string, string> = { created: 'Draft', queued: 'Pending', in_progress: 'Running', completed: 'Completed', published: 'Published', failed: 'Failed', stopped: 'Aborted', closed: 'Completed' };
const STATUS_COLOR: Record<string, string> = { created: 'draft', queued: 'pending', in_progress: 'running', completed: 'completed', published: 'published', failed: 'failed', stopped: 'completed', closed: 'completed' };
const TAG_COLORS: Record<string, string> = {};
const LAST_TAB_KEY = 'clearml-react-last-task-tab';

function tagColor(tag: string) {
  if (TAG_COLORS[tag]) return TAG_COLORS[tag];
  return tag.startsWith('opt:') ? '#385879' : '#434141';
}

function InlineName({ task, editable }: { task: TaskFull; editable: boolean }) {
  const [editing, setEditing] = useState(false);
  const [text, setText] = useState(task.name);
  const mutation = useTaskMutation(task.id, (name: string) => tasksEdit(task.id, { name }));
  useEffect(() => { setText(task.name); }, [task.name]);
  const valid = text.trim().length >= 2;
  const commit = () => {
    if (!valid) return;
    if (text !== task.name) mutation.mutate(text.trim());
    setEditing(false);
  };
  if (editing) {
    return (
      <div className="td-inline-edit td-inline-edit--active">
        <input
          autoFocus
          className="td-input"
          value={text}
          onChange={(event) => setText(event.target.value)}
          onKeyDown={(event) => {
            if (event.key === 'Enter') commit();
            if (event.key === 'Escape') { setText(task.name); setEditing(false); }
          }}
        />
        <IconButton icon="success" title="Save" onClick={commit} disabled={!valid} />
        <IconButton icon="dialog-x" title="Cancel" onClick={() => { setText(task.name); setEditing(false); }} />
      </div>
    );
  }
  return (
    <div className="td-inline-edit">
      <div className="td-experiment-name"><span className="td-ellipsis" title={task.name}>{task.name}</span></div>
      {editable ? <IconButton icon="edit" title="Edit name" className="td-inline-edit__pen" onClick={() => setEditing(true)} dataId="editName" /> : null}
    </div>
  );
}

function TagList({ task, editable }: { task: TaskFull; editable: boolean }) {
  const [adding, setAdding] = useState(false);
  const [value, setValue] = useState('');
  const mutation = useTaskMutation(task.id, (tags: string[]) => tasksEdit(task.id, { tags }));
  const tags = task.tags ?? [];
  const add = () => {
    const tag = value.trim();
    if (tag && !tags.includes(tag)) mutation.mutate([...tags, tag]);
    setValue('');
    setAdding(false);
  };
  return (
    <div className="td-tag-list">
      {isExample(task) ? (
        <span className="td-sys-tag"><svg width="8" height="16" viewBox="0 0 8 16" aria-hidden="true"><path d="M1 3l5 5-5 5" fill="none" stroke="#0060a7" strokeWidth="1.5" /></svg>example</span>
      ) : null}
      {tags.map((tag) => (
        <span key={tag} className="td-user-tag" style={{ '--tag-color': tagColor(tag) }}>
          <span className="td-user-tag__content" title={tag}>{tag}</span>
          <span className="td-user-tag__arrow" />
          {editable ? <button type="button" className="td-user-tag__remove" aria-label={`Remove ${tag}`} onClick={() => mutation.mutate(tags.filter((t) => t !== tag))}><Icon name="dialog-x" /></button> : null}
        </span>
      ))}
      {editable ? (adding ? (
        <input
          autoFocus
          className="td-tag-input"
          placeholder="Add tag"
          value={value}
          onChange={(event) => setValue(event.target.value)}
          onBlur={add}
          onKeyDown={(event) => { if (event.key === 'Enter') add(); if (event.key === 'Escape') { setValue(''); setAdding(false); } }}
        />
      ) : <button type="button" className="td-tag-add" onClick={() => setAdding(true)} aria-label="Add tag" data-id="addTag"><Icon name="plus" /></button>) : null}
    </div>
  );
}

function DescriptionPopover({ task, editable }: { task: TaskFull; editable: boolean }) {
  const [open, setOpen] = useState(false);
  const [editing, setEditing] = useState(false);
  const [text, setText] = useState('');
  const ref = useRef<HTMLSpanElement>(null);
  const mutation = useTaskMutation(task.id, (comment: string) => tasksEdit(task.id, { comment }));
  useEffect(() => {
    if (!open) return undefined;
    const close = (event: MouseEvent) => { if (!containsTarget(ref.current, event.target)) { setOpen(false); setEditing(false); } };
    document.addEventListener('mousedown', close);
    return () => document.removeEventListener('mousedown', close);
  }, [open]);
  return (
    <span className="td-popover-host" ref={ref}>
      <IconButton icon={task.comment ? 'task-desc' : 'task-desc-outline'} title="Description" onClick={() => setOpen((v) => !v)} className={open ? 'is-open' : ''} dataId="descriptionIcon" />
      {open ? (
        <div className="td-popover td-popover--description">
          <div className="td-popover__title">DESCRIPTION</div>
          {editing ? (
            <>
              <textarea className="td-description" rows={4} value={text} onChange={(event) => setText(event.target.value)} />
              <div className="td-popover__actions">
                <button type="button" className="td-btn td-btn--stroked" onClick={() => setEditing(false)}>CANCEL</button>
                <button type="button" className="td-btn td-btn--flat" onClick={() => mutation.mutate(text, { onSuccess: () => setEditing(false) })}>SAVE</button>
              </div>
            </>
          ) : (
            <>
              <div className="td-popover__text">{task.comment || 'No description'}</div>
              {!isExample(task) && editable !== false ? (
                <div className="td-popover__actions"><button type="button" className="td-btn td-btn--stroked" onClick={() => { setText(task.comment ?? ''); setEditing(true); }}>EDIT</button></div>
              ) : null}
            </>
          )}
        </div>
      ) : null}
    </span>
  );
}

export type TaskDetailPanelProps = {
  taskId: string;
  /** Project scope used in URLs ('*' for all). */
  projectId?: string;
  /** Split-view layout (true) or full-screen `/output/*` layout (false). */
  minimized?: boolean;
  /** Rendered in the header, next to the maximize and close buttons (task actions menu). */
  menuSlot?: ReactNode;
  onClose?: () => void;
  /** Called with the new URL to switch between split and full-screen views. */
  onToggleMaximize?: () => void;
};

const entityRef = (ref?: { id?: string; name?: string }) => (ref?.id ? { id: ref.id, name: ref.name } : undefined);

/** The task menu works on list rows; the detail task has the same fields with optional reference ids. */
const asTaskRow = ({ models: _models, ...task }: TaskFull): TaskRow => ({ ...task, project: entityRef(task.project), user: entityRef(task.user) });

/** Task detail panel with its header, menu and tabs. */
export function TaskDetailPanel({ taskId, projectId = '*', minimized = true, menuSlot, onClose, onToggleMaximize }: TaskDetailPanelProps) {
  const location = useLocation();
  const navigate = useNavigate();
  const query = useTaskFull(taskId);
  const task = query.data;
  const [navExtra, setNavExtra] = useState<HTMLElement | null>(null);
  const [refreshKey, setRefreshKey] = useState(0);
  const [auto, setAuto] = useState(false);

  const scope = encodeURIComponent(projectId).replace('%2A', '*');
  const basePath = `/projects/${scope}/tasks/${taskId}${minimized ? '' : '/output'}`;
  const rest = location.pathname.startsWith(basePath) ? location.pathname.slice(basePath.length).split('/').filter(Boolean) : [];
  const tabKey = rest[0] ?? '';
  const known = TASK_TABS.find((tab) => tab.key === tabKey);
  const segments = rest.slice(1);

  useEffect(() => {
    if (!known) {
      const last = localStorage.getItem(LAST_TAB_KEY);
      const target = TASK_TABS.find((tab) => tab.key === last)?.path ?? 'execution';
      navigate(`${basePath}/${target === 'hyper-params' ? 'hyper-params' : target}`, { replace: true });
    } else {
      localStorage.setItem(LAST_TAB_KEY, known.key);
    }
  }, [known, basePath, navigate]);

  useEffect(() => {
    if (!auto) return undefined;
    const timer = window.setInterval(() => { setRefreshKey((v) => v + 1); void query.refetch(); }, 10_000);
    return () => window.clearInterval(timer);
  }, [auto, query]);

  const navRef = useCallback((el: HTMLElement | null) => setNavExtra(el), []);
  const status = task?.status ?? 'created';
  const editable = Boolean(task) && !isExample(task);
  const statusColor = `var(--td-status-${STATUS_COLOR[status] ?? 'draft'})`;

  const tab = known?.key;
  const tabBody = (): ReactNode => {
    if (!task || !tab) return null;
    switch (tab) {
      case 'execution': return <ExecutionTab task={task} />;
      case 'hyper-params': return <ConfigurationTab task={task} segments={segments} />;
      case 'artifacts': return <ArtifactsTab task={task} segments={segments} />;
      case 'general': return <InfoTab task={task} />;
      case 'log': return <ConsoleTab key={task.id} task={task} refreshKey={refreshKey} />;
      case 'scalars': return <Suspense fallback={<Loading />}><ScalarsTab task={task} refreshKey={refreshKey} /></Suspense>;
      case 'plots': return <Suspense fallback={<Loading />}><PlotsTab task={task} refreshKey={refreshKey} /></Suspense>;
      case 'debugImages': return <DebugImagesTab task={task} refreshKey={refreshKey} />;
      default: return null;
    }
  };
  const body = tabBody();
  const noBodyPadding = (tab === 'execution' && !minimized) || tab === 'log' || tab === 'scalars' || tab === 'plots' || tab === 'hyper-params' || tab === 'artifacts';

  return (
    <TaskDetailContext.Provider value={{ minimized, navExtra, basePath }}>
      <div className={`td-panel ${minimized ? 'td-panel--min' : 'td-panel--max'} ${tab === 'scalars' || tab === 'plots' ? 'td-tabs-wide' : ''}`} data-id="taskDetailPanel">
        <div className="td-status-line" style={{ '--status-color': statusColor }}>
          <span className="td-status-line__notch"><span className="td-status-line__label">{(STATUS_LABELS[status] ?? '').toUpperCase()}</span></span>
        </div>
        <header className="td-header">
          <div className="td-header__row">
            <div className="td-header__name">
              {task ? <i className={`al-icon al-ico-type-${task.type ?? 'training'} td-type-icon`} aria-hidden="true" /> : null}
              {task ? <InlineName task={task} editable={editable} /> : null}
            </div>
            <div className="td-header__actions">
              {task ? <IdBadge id={task.id} /> : null}
              {task ? <DescriptionPopover task={task} editable={editable} /> : null}
              {minimized ? (
                <IconButton icon="info-max" title="View Full Screen" onClick={onToggleMaximize ?? (() => navigate(`/projects/${scope}/tasks/${taskId}/output/${known?.path ?? 'execution'}`))} dataId="fullscreenIcon" />
              ) : (
                <IconButton icon="info-min" title="View in tasks table" onClick={onToggleMaximize ?? (() => navigate(`/projects/${scope}/tasks/${taskId}/${known?.path ?? 'execution'}`))} dataId="tasksDetailsView" />
              )}
              <span className="td-menu-slot" data-id="taskMenuSlot">{menuSlot ?? (task ? (
                <TaskMenu
                  task={asTaskRow(task)}
                  projectId={projectId === '*' ? null : projectId}
                  tableMode={false}
                  onDone={(info) => {
                    if (info.type === 'delete') navigate(`/projects/${scope}/tasks`);
                    else void query.refetch();
                  }}
                />
              ) : <IconButton icon="bars-menu" title="Menu" disabled />)}</span>
              {minimized ? <IconButton icon="dialog-x" title="Close" onClick={onClose ?? (() => navigate(`/projects/${scope}/tasks`))} dataId="Cross Button" /> : null}
            </div>
          </div>
          <div className="td-header__tags">{task ? <TagList task={task} editable={editable && task.status !== undefined} /> : null}</div>
        </header>
        <nav className="td-tabs" aria-label="Task sections">
          <div className="td-tabs__links">
            {TASK_TABS.map((item) => (
              <button type="button" key={item.key} className={`td-tab ${tab === item.key ? 'is-active' : ''}`} onClick={() => { navigate(`${basePath}/${item.path}`); }} data-id={item.key}>
                {item.label}
              </button>
            ))}
          </div>
          <div className="td-tabs__extra" ref={navRef}>
            {!minimized ? (
              <span className="td-refresh">
                <IconButton icon="refresh" title="Refresh" onClick={() => { setRefreshKey((v) => v + 1); void query.refetch(); }} />
                <IconButton icon={auto ? 'auto-refresh-pause' : 'auto-refresh-play'} title={auto ? 'Pause auto refresh' : 'Auto refresh'} onClick={() => setAuto((v) => !v)} />
              </span>
            ) : null}
          </div>
        </nav>
        <div className={`td-body ${noBodyPadding ? 'td-body--flush' : ''}`}>
          {query.isLoading ? <div className="td-loading">Loading…</div> : null}
          {!query.isLoading && !task ? <div className="td-no-output"><h4>TASK NOT FOUND</h4></div> : null}
          {body}
        </div>
      </div>
    </TaskDetailContext.Provider>
  );
}

export { isEditable };
