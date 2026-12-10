import { useState } from 'react';
import { availability, itemText, useModelLock, TagsPopup, type ModelActions } from './actions';
import { isArchived, type ModelRow } from './api';
import { Icon } from './widgets';

const COMPARE_LIMIT = 100;

/** Bulk action bar for selected models. */
export function ModelsFooter({ selected, visible, showAll, onShowAll, onCompare, actions, projectId }: {
  selected: ModelRow[];
  visible: boolean;
  showAll: boolean;
  onShowAll: () => void;
  onCompare: () => void;
  actions: ModelActions;
  projectId?: string;
}) {
  const [tagsAnchor, setTagsAnchor] = useState<HTMLElement | null>(null);
  const allArchived = selected.length > 0 && selected.every(isArchived);
  const locked = useModelLock(selected);
  const onlyExamples = selected.length > 0 && selected.every(locked);
  const hasExample = selected.some(locked);
  const publish = availability(selected, 'publish', locked);
  const arch = availability(selected, 'archive', locked);
  const del = availability(selected, 'delete', locked);
  const move = availability(selected, 'move', locked);
  const tags = availability(selected, 'tags', locked);
  const counts = new Map<string, number>();
  selected.forEach((m) => (m.tags ?? []).forEach((t) => counts.set(t, (counts.get(t) ?? 0) + 1)));
  const common = [...counts.entries()].filter(([, n]) => n === selected.length).map(([t]) => t);
  const compareDisabled = selected.length > COMPARE_LIMIT || selected.length < 2;
  const iconBtn = (id: string, icon: string, tip: string, disabled: boolean | undefined, onClick: (e: React.MouseEvent<HTMLButtonElement>) => void) => (
    <span title={tip}><button className="mdl-icon-btn" data-id={`footer-${id}`} disabled={disabled} onClick={onClick}><Icon name={icon} /></button></span>
  );
  return (
    <div className={`mdl-footer${visible ? ' footer-visible' : ''}`}>
      {visible ? (
        <div className="mdl-footer__container" data-id="footerActionMenuBar">
          <button className="mdl-text-btn show-all" data-id="footer-showAllItems" onClick={onShowAll}>{showAll ? 'SHOW ALL MODELS' : `SHOW ${selected.length} MODELS SELECTED`}</button>
          <span title={compareDisabled ? `${COMPARE_LIMIT} or fewer models can be compared` : 'Compare'}>
            <button className="mdl-stroked-btn" data-id="footer-compare" disabled={compareDisabled} onClick={onCompare}><Icon name="al-ico-compare" /><span>COMPARE</span></button>
          </span>
          <span className="divider" />
          {iconBtn('archive', allArchived ? 'al-ico-restore' : 'al-ico-archive', itemText(arch.available, allArchived ? 'Restore from Archive' : 'Archive', true), arch.disable, () => { if (allArchived) void actions.restore(arch.filtered); else void actions.archive(arch.filtered); })}
          {allArchived ? iconBtn('delete', 'al-ico-trash', itemText(del.available, 'Delete', true), del.disable, () => actions.askDelete(del.filtered)) : null}
          {iconBtn('tags', 'al-ico-tag', itemText(tags.filtered.length, 'Add Tag', true), onlyExamples, (e) => setTagsAnchor(e.currentTarget))}
          <span className="divider" />
          {iconBtn('moveTo', 'al-ico-move-to', itemText(move.available, 'Move To', true), move.disable, () => actions.askMove(move.filtered))}
          {iconBtn('publish', 'al-ico-publish', itemText(publish.available, 'Publish', true), publish.disable, () => actions.askPublish(publish.filtered))}
          {hasExample ? <div className="warning"><Icon name="al-ico-alert" /><span>Selected read-only items cannot be modified</span></div> : null}
        </div>
      ) : null}
      <TagsPopup anchor={tagsAnchor} onClose={() => setTagsAnchor(null)} selectedTags={common} projectId={projectId} onSelect={(tag) => { void actions.addTag(tags.filtered, tag); }} />
    </div>
  );
}
