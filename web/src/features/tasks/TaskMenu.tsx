import { useEffect, useLayoutEffect, useMemo, useRef, useState, type ReactNode } from 'react';
import { createPortal } from 'react-dom';
import { useLocation, useNavigate } from 'react-router-dom';
import { fetchCompanyTags, fetchTaskTags, exportTask as exportTaskApi } from './api';
import { ICONS, isArchived, type TaskRow } from './model';
import { commonTags, computeAvailabilities, menuText } from './selection';
import { useTaskActions, type TaskDoneInfo } from './useTaskActions';
import './tasks.css';
import { containsTarget } from '../../lib/dom';
import { fireAndForget } from '../../lib/async';

type Anchor = { x: number; y: number };

export type TaskMenuProps = {
  /** Row the menu was opened on (or the task shown in a details page). */
  task?: TaskRow;
  /** Current selection; when omitted the menu acts on `task` only. */
  tasks?: TaskRow[];
  projectId?: string | null;
  /** Context-menu mode: fixed position. Omit for the hamburger-button mode. */
  anchor?: Anchor | null;
  onClose?: () => void;
  onDone?: (info: TaskDoneInfo) => void;
  /** Table mode shows the Details entry (official `tableMode`). */
  tableMode?: boolean;
};

/** Context menu entry. */
export function MenuItem({ icon, label, onClick, disabled, hasSubmenu, testId, onMouseEnter }: {
  icon?: string; label: ReactNode; onClick?: () => void; disabled?: boolean; hasSubmenu?: boolean; testId?: string; onMouseEnter?: () => void;
}) {
  return (
    <button type="button" className="tk-menu__item" role="menuitem" disabled={disabled} onClick={onClick} onMouseEnter={onMouseEnter} data-id={testId}>
      {icon ? <span aria-hidden="true" className={`al-icon ${icon} tk-menu__icon`} /> : <span aria-hidden="true" className="tk-menu__icon" />}
      <span className="tk-menu__text">{label}</span>
      {hasSubmenu ? <svg className="tk-menu__arrow" viewBox="0 0 5 10" focusable="false"><polygon points="0,0 5,5 0,10" /></svg> : null}
    </button>
  );
}

/** Tag picker with project and company tags and a "create new" entry. */
export function TagsPanel({ currentTags, projectTags, companyTags, filterByProject, onToggleFilter, onSelect, style }: {
  currentTags: string[];
  projectTags: string[];
  companyTags: string[] | null;
  filterByProject: boolean;
  onToggleFilter?: () => void;
  onSelect: (tag: string) => void;
  style?: React.CSSProperties;
}) {
  const [text, setText] = useState('');
  const [limit, setLimit] = useState(20);
  const inputRef = useRef<HTMLInputElement>(null);
  useEffect(() => { inputRef.current?.focus(); }, []);
  const source = filterByProject || !companyTags ? projectTags : companyTags;
  const all = useMemo(() => [...new Set(source)].filter((tag) => !currentTags.includes(tag)), [source, currentTags]);
  const filtered = all.filter((tag) => !text.trim() || tag.toLowerCase().includes(text.trim().toLowerCase()));
  const trimmed = text.trim();
  return (
    <div className="tk-menu tk-tags-menu" style={style} onMouseDown={(event) => event.stopPropagation()}>
      <div className="tk-tags-menu__filter">
        <input
          ref={inputRef}
          className="tk-tags-menu__input"
          placeholder="Add Tag"
          value={text}
          autoComplete="off"
          onChange={(event) => { setText(event.target.value); setLimit(20); }}
          onKeyDown={(event) => { event.stopPropagation(); if (event.key === 'Enter' && trimmed) onSelect(trimmed); }}
        />
        {onToggleFilter && companyTags !== null ? (
          <button type="button" className={`tk-tags-menu__toggle${filterByProject ? ' active' : ''}`} title="Toggle all/project-only tags" data-id="tagFilterButton" onClick={onToggleFilter}>
            <span className="al-icon al-ico-filter-on sm" />
          </button>
        ) : null}
        {text ? (
          <button type="button" className="tk-tags-menu__clear" onClick={() => setText('')}><span className="al-icon al-ico-dialog-x sm" /></button>
        ) : <span className="al-icon al-ico-search tk-tags-menu__search" />}
      </div>
      <div className="tk-tags-menu__list">
        {trimmed && !source.includes(trimmed) ? (
          <button type="button" className="tk-menu__item" onClick={() => onSelect(trimmed)}>
            <span className="tk-menu__text">&quot;{trimmed}&quot; <span className="tk-new" data-id="createNewTag">(Create New)</span></span>
          </button>
        ) : null}
        {filtered.slice(0, limit).map((tag) => (
          <button type="button" key={tag} className="tk-menu__item" title={tag} data-id="addTagListElement" onClick={() => onSelect(tag)}>
            <span className="tk-menu__text">{tag}</span>
          </button>
        ))}
        {filtered.length > limit ? <button type="button" className="tk-menu__more" onClick={() => setLimit((value) => value + 20)}>• • •</button> : null}
      </div>
    </div>
  );
}

/** Floating menu container kept inside the viewport. */
export function MenuSurface({ anchor, onClose, children, align = 'left' }: { anchor: Anchor; onClose: () => void; children: ReactNode; align?: 'left' | 'right' }) {
  const ref = useRef<HTMLDivElement>(null);
  const [pos, setPos] = useState<Anchor>(anchor);
  useLayoutEffect(() => {
    const el = ref.current;
    if (!el) return;
    const rect = el.getBoundingClientRect();
    const start = align === 'right' ? anchor.x - rect.width : anchor.x;
    const x = start + rect.width > window.innerWidth - 8 ? Math.max(8, window.innerWidth - rect.width - 8) : start;
    const y = anchor.y + rect.height > window.innerHeight - 8 ? Math.max(8, window.innerHeight - rect.height - 8) : anchor.y;
    setPos({ x, y });
  }, [anchor, align]);
  useEffect(() => {
    const down = (event: MouseEvent) => { if (ref.current && !containsTarget(ref.current, event.target)) onClose(); };
    const key = (event: KeyboardEvent) => { if (event.key === 'Escape') onClose(); };
    const scroll = () => onClose();
    document.addEventListener('mousedown', down);
    window.addEventListener('keydown', key);
    window.addEventListener('resize', scroll);
    return () => {
      document.removeEventListener('mousedown', down);
      window.removeEventListener('keydown', key);
      window.removeEventListener('resize', scroll);
    };
  }, [onClose]);
  return createPortal(
    <div ref={ref} className="tk-menu entity-context-menu" role="menu" style={{ left: pos.x, top: pos.y }} onContextMenu={(event) => event.preventDefault()}>
      {children}
    </div>,
    document.body,
  );
}

/** Context menu of one or more tasks. */
export function TaskMenu({ task, tasks, projectId, anchor, onClose, onDone, tableMode = true }: TaskMenuProps) {
  const contextMode = anchor !== undefined;
  const [buttonAnchor, setButtonAnchor] = useState<Anchor | null>(null);
  const buttonRef = useRef<HTMLButtonElement>(null);
  const position = contextMode ? anchor : buttonAnchor;
  const close = () => { setButtonAnchor(null); onClose?.(); };
  const { dialog, actions } = useTaskActions({ projectId, onDone });
  const { pathname } = useLocation();
  const navigate = useNavigate();
  // Official `minimizedView`: false on the full-screen (/output) task page, which swaps the item for "View in Task Table".
  const fullScreenPath = /^(\/projects\/[^/]+\/tasks\/[^/]+)\/output(\/[^/]*)?$/.exec(pathname);

  const row = task ?? tasks?.[0];
  const selection = useMemo(() => (tasks && tasks.length > 0 ? tasks : row ? [row] : []), [tasks, row]);
  const multiple = selection.length > 1;
  const data = useMemo(() => computeAvailabilities(selection), [selection]);
  const archived = isArchived(row);

  const [tagsOpen, setTagsOpen] = useState(false);
  const [projectTags, setProjectTags] = useState<string[]>([]);
  const [companyTags, setCompanyTags] = useState<string[] | null>(null);
  const [filterByProject, setFilterByProject] = useState(true);
  const tagItemRef = useRef<HTMLDivElement>(null);
  const [tagPos, setTagPos] = useState<{ left: number; top: number } | null>(null);

  useEffect(() => {
    if (!position) { setTagsOpen(false); return; }
    fireAndForget(async () => { setProjectTags(await fetchTaskTags(projectId ?? row?.project?.id)); }, () => setProjectTags([]));
  }, [position, projectId, row?.project?.id]);

  const openTags = () => {
    const rect = tagItemRef.current?.getBoundingClientRect();
    if (rect) setTagPos({ left: rect.right - 4, top: rect.top });
    setTagsOpen(true);
    if (companyTags === null) fireAndForget(async () => { setCompanyTags(await fetchCompanyTags()); });
  };

  const run = (fn: () => void | Promise<void>) => () => { close(); void fn(); };
  const text = (available: number, name: string) => menuText(available, name, multiple);

  return (
    <>
      {!contextMode ? (
        <button
          ref={buttonRef}
          type="button"
          className={`tk-menu-button${buttonAnchor ? ' menu-opened' : ''}`}
          data-id="menuIcon"
          aria-label="Task menu"
          onClick={() => {
            const rect = buttonRef.current?.getBoundingClientRect();
            setButtonAnchor(buttonAnchor ? null : { x: rect?.right ?? 0, y: (rect?.bottom ?? 0) + 4 });
          }}
        >
          <span className="al-icon al-ico-bars-menu" />
        </button>
      ) : null}
      {position && row ? (
        <MenuSurface anchor={position} onClose={close} align={contextMode ? 'left' : 'right'}>
          {tableMode ? <MenuItem icon={ICONS.details} label="Details" testId="Details Option" onClick={run(() => actions.details(row))} /> : null}
          {fullScreenPath ? (
            <MenuItem icon={ICONS.chart} label="View in Task Table" testId="View Full Screen Option" onClick={run(() => navigate(`${fullScreenPath[1]}${fullScreenPath[2] ?? '/execution'}`))} />
          ) : (
            <MenuItem icon={ICONS.chart} label="View Full Screen" testId="View Full Screen Option" onClick={run(() => actions.fullScreen(row))} />
          )}
          <hr />
          <MenuItem icon={ICONS.queued} label="Manage Queue" testId="Manage Queue Option" disabled={data.queue.disable} onClick={run(() => actions.manageQueue(row))} />
          <MenuItem icon={ICONS.worker} label="View Worker" testId="View Worker Option" disabled={data.viewWorker.disable} onClick={run(() => actions.viewWorker(row))} />
          <hr />
          {archived ? <MenuItem icon={ICONS.remove} label={text(data.delete.available, 'Delete')} testId="Delete Option" disabled={data.delete.disable} onClick={run(() => actions.remove(selection))} /> : null}
          <MenuItem
            icon={archived ? ICONS.restore : ICONS.archive}
            label={text(data.archive.available, archived ? 'Restore from Archive' : 'Archive')}
            testId="Archive Option"
            disabled={data.archive.disable}
            onClick={run(() => actions.archive(selection))}
          />
          {!data.enqueue.disable && !archived ? <MenuItem icon={ICONS.enqueue} label={text(data.enqueue.available, 'Enqueue')} testId="Enqueue Option" onClick={run(() => actions.enqueue(selection))} /> : null}
          {!data.retry.disable && !archived ? <MenuItem icon={ICONS.retry} label={text(data.retry.available, 'Retry')} testId="Retry Option" onClick={run(() => actions.enqueue(selection, true))} /> : null}
          {!data.dequeue.disable ? <MenuItem icon={ICONS.dequeue} label={text(data.dequeue.available, 'Dequeue')} testId="Dequeue Option" onClick={run(() => actions.dequeue(selection))} /> : null}
          <MenuItem icon={ICONS.reset} label={text(data.reset.available, 'Reset')} testId="Reset Option" disabled={data.reset.disable} onClick={run(() => actions.reset(selection))} />
          <MenuItem icon={ICONS.abort} label={text(data.abort.available, 'Abort')} testId="Abort Option" disabled={data.abort.disable} onClick={run(() => actions.abort(selection))} />
          {!data.abortAllChildren.disable ? <MenuItem icon={ICONS.abortAll} label={text(data.abortAllChildren.available, 'Abort All Children')} onClick={run(() => actions.abortAllChildren(selection))} /> : null}
          <MenuItem icon={ICONS.publish} label={text(data.publish.available, 'Publish')} testId="Publish Option" disabled={data.publish.disable} onClick={run(() => actions.publish(selection))} />
          <hr />
          <div ref={tagItemRef} onMouseEnter={() => !data.tags.disable && openTags()} onMouseLeave={() => undefined}>
            <MenuItem icon={ICONS.tag} label={text(data.tags.available, 'Add Tag')} hasSubmenu testId="Add Tag Option" disabled={data.tags.disable} onClick={openTags} />
          </div>
          <hr />
          <MenuItem icon={ICONS.clone} label="Clone" testId="Clone Option" onClick={run(() => actions.clone(row))} />
          <MenuItem icon={ICONS.moveTo} label={text(data.moveTo.available, 'Move to Project')} testId="Move To Project Option" disabled={data.moveTo.disable} onClick={run(() => actions.move(selection))} />
          <hr />
          <MenuItem icon="al-ico-export" label="Export" testId="exportTaskButton" onClick={run(() => exportTaskApi(row.id))} />
        </MenuSurface>
      ) : null}
      {position && row && tagsOpen && tagPos ? createPortal(
        <TagsPanel
          style={{ left: tagPos.left, top: tagPos.top }}
          currentTags={commonTags(selection)}
          projectTags={projectTags}
          companyTags={companyTags}
          filterByProject={filterByProject && (projectId ?? '*') !== '*'}
          onToggleFilter={(projectId ?? '*') !== '*' ? () => setFilterByProject((value) => !value) : undefined}
          onSelect={(tag) => { close(); void actions.addTag(selection, tag); }}
        />,
        document.body,
      ) : null}
      {dialog}
    </>
  );
}
