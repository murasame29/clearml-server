import { useEffect, useMemo, useRef, useState } from 'react';
import { fetchCompanyTags, fetchTaskTags } from './api';
import { ICONS, type TaskRow } from './model';
import { allArchived, allReadOnly, commonTags, computeAvailabilities, hasReadOnly, menuText } from './selection';
import { TagsPanel } from './TaskMenu';
import { useTaskActions, type TaskDoneInfo } from './useTaskActions';
import { containsTarget } from '../../lib/dom';
import { fireAndForget } from '../../lib/async';

const COMPARE_LIMIT = 100;

function FooterButton({ icon, title, description, disabled, onClick, testId, stroked }: {
  icon?: string; title?: string; description: string; disabled?: boolean; onClick: () => void; testId: string; stroked?: boolean;
}) {
  return (
    <span className="tk-footer__cell" title={description}>
      <button type="button" className={title ? `tk-footer__button${stroked ? ' stroked' : ''}` : 'tk-footer__icon-button'} disabled={disabled} data-id={`footer-${testId}`} onClick={onClick}>
        {icon ? <span className={`al-icon ${icon}`} /> : null}
        {title ? <span>{title}</span> : null}
      </button>
    </span>
  );
}

/** Bulk action bar shown when several tasks are selected. */
export function TasksFooter({ tasks, projectId, visible, showAllActive, onToggleShowAll, onDone }: {
  tasks: TaskRow[];
  projectId?: string | null;
  visible: boolean;
  showAllActive: boolean;
  onToggleShowAll: () => void;
  onDone: (info: TaskDoneInfo) => void;
}) {
  const { dialog, actions } = useTaskActions({ projectId, onDone });
  const data = useMemo(() => computeAvailabilities(tasks), [tasks]);
  const archived = allArchived(tasks);
  const onlyExamples = allReadOnly(tasks);
  const [tagsAnchor, setTagsAnchor] = useState<DOMRect | null>(null);
  const [projectTags, setProjectTags] = useState<string[]>([]);
  const [companyTags, setCompanyTags] = useState<string[] | null>(null);
  const [filterByProject, setFilterByProject] = useState(true);
  const tagButton = useRef<HTMLSpanElement>(null);

  useEffect(() => {
    if (!tagsAnchor) return;
    fireAndForget(async () => { setProjectTags(await fetchTaskTags(projectId ?? undefined)); }, () => setProjectTags([]));
    if (companyTags === null) fireAndForget(async () => { setCompanyTags(await fetchCompanyTags()); });
  }, [tagsAnchor, projectId, companyTags]);

  const text = (count: number, name: string) => menuText(count, name, true);
  const disabledText = (message: string, fallback: string) => (onlyExamples ? fallback : message);

  return (
    <>
      <div className={`tk-footer${visible ? ' footer-visible' : ''}`} data-id="footerActionMenuBar">
        {visible ? (
          <div className="tk-footer__container">
            <span className="tk-footer__cell">
              <button type="button" className="tk-footer__button show-all" data-id="footer-showAllItems" onClick={onToggleShowAll}>
                <span>{showAllActive ? 'SHOW ALL TASKS' : `SHOW ${tasks.length} TASKS SELECTED`}</span>
              </button>
            </span>
            <FooterButton
              icon={ICONS.compare}
              title="COMPARE"
              stroked
              testId="compare"
              description={tasks.length > COMPARE_LIMIT ? `${COMPARE_LIMIT} or fewer tasks can be compared` : 'COMPARE'}
              disabled={tasks.length > COMPARE_LIMIT || tasks.length < 2}
              onClick={() => { actions.compare(tasks); }}
            />
            <div className="tk-footer__divider" />
            <FooterButton
              icon={archived ? ICONS.restore : ICONS.archive}
              testId="archive"
              description={data.archive.disable ? disabledText(`Only tasks owned can be ${archived ? 'Restore' : 'Archive'}`, archived ? 'Restore' : 'Archive') : text(data.archive.available, archived ? 'Restore from Archive' : 'Archive')}
              disabled={data.archive.disable}
              onClick={() => void actions.archive(tasks)}
            />
            {archived ? (
              <FooterButton icon={ICONS.remove} testId="delete" description={data.delete.disable ? 'Delete' : text(data.delete.available, 'Delete')} disabled={data.delete.disable} onClick={() => void actions.remove(tasks)} />
            ) : null}
            <div className="tk-footer__divider" />
            {!archived ? (
              <FooterButton icon={ICONS.enqueue} testId="enqueue" description={data.enqueue.disable ? disabledText("You can only enqueue tasks with ‘Draft’/'Aborted' status", 'Enqueue') : text(data.enqueue.available, 'Enqueue')} disabled={data.enqueue.disable} onClick={() => void actions.enqueue(tasks)} />
            ) : null}
            {!archived ? (
              <FooterButton icon={ICONS.retry} testId="retry" description={data.retry.disable ? disabledText("You can only retry tasks with ‘Failed' status", 'Retry') : text(data.retry.available, 'Retry')} disabled={data.retry.disable} onClick={() => void actions.enqueue(tasks, true)} />
            ) : null}
            {!data.dequeue.disable ? (
              <FooterButton icon={ICONS.dequeue} testId="dequeue" description={text(data.dequeue.available, 'Dequeue')} onClick={() => void actions.dequeue(tasks)} />
            ) : null}
            <FooterButton icon={ICONS.reset} testId="reset" description={data.reset.disable ? disabledText('You can only reset non-draft, non-published tasks', 'Reset') : text(data.reset.available, 'Reset')} disabled={data.reset.disable} onClick={() => void actions.reset(tasks)} />
            <FooterButton icon={ICONS.abort} testId="abort" description={data.abort.disable ? disabledText('You can only abort tasks with ‘Running’ status', 'Abort') : text(data.abort.available, 'Abort')} disabled={data.abort.disable} onClick={() => void actions.abort(tasks)} />
            <FooterButton icon={ICONS.abortAll} testId="abortAllChildren" description={data.abortAllChildren.disable ? disabledText('You can only abort all children of tasks with Type Controller or Optimizer ', 'Abort all children') : `Abort all children for (${data.abortAllChildren.available} items)`} disabled={data.abortAllChildren.disable} onClick={() => void actions.abortAllChildren(tasks)} />
            <FooterButton icon={ICONS.publish} testId="publish" description={data.publish.disable ? disabledText('You can only publish tasks that have already been executed', 'Publish') : text(data.publish.available, 'Publish')} disabled={data.publish.disable} onClick={() => void actions.publish(tasks)} />
            <div className="tk-footer__divider" />
            <span className="tk-footer__cell tags-container" ref={tagButton} title={allReadOnly(tasks) ? 'Tags' : text(data.tags.available, 'Add Tag')}>
              <button type="button" className="tk-footer__icon-button" data-id="footer-tags" disabled={allReadOnly(tasks)} onClick={() => setTagsAnchor(tagsAnchor ? null : (tagButton.current?.getBoundingClientRect() ?? null))}>
                <span className={`al-icon ${ICONS.tag}`} />
              </button>
            </span>
            <div className="tk-footer__divider" />
            <FooterButton icon={ICONS.moveTo} testId="moveTo" description={text(data.moveTo.available, 'Move To')} disabled={data.moveTo.disable} onClick={() => void actions.move(tasks)} />
            {hasReadOnly(tasks) ? (
              <div className="tk-footer__warning"><span className="al-icon al-ico-alert" /><span>Selected read-only items cannot be modified</span></div>
            ) : null}
          </div>
        ) : null}
      </div>
      {tagsAnchor ? (
        <FooterTags
          anchor={tagsAnchor}
          onClose={() => setTagsAnchor(null)}
          currentTags={commonTags(tasks)}
          projectTags={projectTags}
          companyTags={companyTags}
          filterByProject={filterByProject && (projectId ?? '*') !== '*'}
          onToggle={(projectId ?? '*') !== '*' ? () => setFilterByProject((value) => !value) : undefined}
          onSelect={(tag) => { setTagsAnchor(null); void actions.addTag(data.tags.selected, tag); }}
        />
      ) : null}
      {dialog}
    </>
  );
}

function FooterTags({ anchor, onClose, ...rest }: {
  anchor: DOMRect; onClose: () => void; currentTags: string[]; projectTags: string[]; companyTags: string[] | null; filterByProject: boolean; onToggle?: () => void; onSelect: (tag: string) => void;
}) {
  const ref = useRef<HTMLDivElement>(null);
  useEffect(() => {
    const down = (event: MouseEvent) => { if (ref.current && !containsTarget(ref.current, event.target)) onClose(); };
    document.addEventListener('mousedown', down);
    return () => document.removeEventListener('mousedown', down);
  }, [onClose]);
  return (
    <div ref={ref} className="tk-footer-tags" style={{ left: anchor.left, bottom: window.innerHeight - anchor.top + 8 }}>
      <TagsPanel currentTags={rest.currentTags} projectTags={rest.projectTags} companyTags={rest.companyTags} filterByProject={rest.filterByProject} onToggleFilter={rest.onToggle} onSelect={rest.onSelect} style={{ position: 'static' }} />
    </div>
  );
}
