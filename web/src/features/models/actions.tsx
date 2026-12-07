import { useCallback, useEffect, useMemo, useState, type ReactNode } from 'react';
import { Button, Modal, useDebouncedValue } from '../../components/ui';
import {
  archiveModels, deleteModels, getCompanyTags, getModelTags, getProjectsList, isArchived as modelIsArchived, moveModels, publishModels, unarchiveModels, updateTags, type ModelRow,
  companyId,
} from './api';
import { ConfirmDialog, Icon, MenuItem, Popup, toast } from './widgets';
import { canModify, useMyAccess } from '../access/api';
import { fireAndForget } from '../../lib/async';
import { errorMessage } from '../../lib/json';

/** True for example models, which have no company. */
export const isReadOnly = (m?: ModelRow | null) => !m || !companyId(m);

/** Tells which models the caller cannot change: examples, and models in projects where RBAC grants only view. */
export type ModelLock = (m?: ModelRow | null) => boolean;

/** Builds the lock for the given models from the caller's access levels; it equals `isReadOnly` when RBAC is off. */
export function useModelLock(models: ModelRow[]): ModelLock {
  const ids = useMemo(() => models.map((m) => m.project?.id ?? ''), [models]);
  const { levels } = useMyAccess(ids);
  return useCallback((m) => isReadOnly(m) || !canModify(levels[m?.project?.id ?? ''] ?? 'unrestricted'), [levels]);
}

const selectable = (models: ModelRow[], locked: ModelLock) => models.filter((m) => !locked(m));

export type MenuAvailability = { available: number; disable: boolean; filtered: ModelRow[] };
/** Models of a selection that an action applies to. */
export function availability(models: ModelRow[], kind: 'publish' | 'archive' | 'delete' | 'move' | 'tags', locked: ModelLock = isReadOnly): MenuAvailability {
  const filtered = kind === 'publish' ? selectable(models, locked).filter((m) => !m.ready)
    : kind === 'delete' ? selectable(models, locked).filter(modelIsArchived)
      : selectable(models, locked);
  return { available: filtered.length, disable: filtered.length === 0, filtered };
}

/** Menu label with the number of models it applies to. */
export const itemText = (n: number, name: string, multiple: boolean) => (!multiple ? name : n > 0 ? `${name} (${n} item${n > 1 ? 's' : ''}) ` : name);

function pastify(op: string) {
  return op === 'publish' ? 'published' : op === 'archive' ? 'archived' : op === 'restore' ? 'restored' : `${op}d`;
}

function notify(res: { succeeded?: unknown[]; failed?: unknown[] }, total: number, op: string, undo?: () => void) {
  const failed = res.failed?.length ?? 0;
  const ok = res.succeeded?.length ?? total - failed;
  const msg = ok === 0
    ? `${total === 1 ? '' : total} model${total > 1 ? 's' : ''} failed to ${op}`
    : `${total === 1 ? '' : ok} ${total > ok ? `of ${total}` : ''} model${ok > 1 ? 's' : ''} ${pastify(op)} successfully`;
  toast(failed > 0 ? 'error' : 'success', msg.replace(/\s+/g, ' ').trim(), ok > 0 && undo ? { name: 'Undo', run: undo } : undefined);
}

type DialogState =
  | { kind: 'publish'; models: ModelRow[] }
  | { kind: 'delete'; models: ModelRow[] }
  | { kind: 'move'; models: ModelRow[] }
  | null;

/** Model actions with their dialogs and toasts. */
export function useModelActions({ onChanged }: { onChanged: (info: { ids: string[]; changes?: Partial<ModelRow>; removed?: boolean; moved?: { id?: string; name?: string } }) => void }) {
  const [dialog, setDialog] = useState<DialogState>(null);

  const archive = useCallback(async (models: ModelRow[], skipUndo = false) => {
    const ids = models.map((m) => m.id);
    try {
      const res = await archiveModels(ids);
      notify(res, ids.length, 'archive', skipUndo ? undefined : () => { fireAndForget(async () => { const r = await unarchiveModels(ids); notify(r, ids.length, 'restore'); onChanged({ ids, removed: true }); }); });
      const failed = new Set((res.failed ?? []).map((f) => f.id));
      onChanged({ ids: ids.filter((id) => !failed.has(id)), removed: true });
    } catch (error) {
      toast('error', `Failed To Archive models: ${errorMessage(error)}`);
    }
  }, [onChanged]);

  const restore = useCallback(async (models: ModelRow[], skipUndo = false) => {
    const ids = models.map((m) => m.id);
    try {
      const res = await unarchiveModels(ids);
      notify(res, ids.length, 'restore', skipUndo ? undefined : () => { fireAndForget(async () => { const r = await archiveModels(ids); notify(r, ids.length, 'archive'); onChanged({ ids, removed: true }); }); });
      const failed = new Set((res.failed ?? []).map((f) => f.id));
      onChanged({ ids: ids.filter((id) => !failed.has(id)), removed: true });
    } catch (error) {
      toast('error', `Failed To Restore models: ${errorMessage(error)}`);
    }
  }, [onChanged]);

  const publish = useCallback(async (models: ModelRow[]) => {
    const ids = models.map((m) => m.id);
    try {
      const res = await publishModels(ids);
      notify(res, ids.length, 'publish');
      const failed = new Set((res.failed ?? []).map((f) => f.id));
      onChanged({ ids: ids.filter((id) => !failed.has(id)), changes: { ready: true } });
    } catch (error) {
      toast('error', `Your attempt to publish models failed. ${errorMessage(error)}`);
    }
  }, [onChanged]);

  const remove = useCallback(async (models: ModelRow[]) => {
    const ids = models.map((m) => m.id);
    try {
      const res = await deleteModels(ids, true);
      const failed = new Set((res.failed ?? []).map((f) => f.id));
      if (failed.size) toast('error', `${failed.size} model${failed.size > 1 ? 's were' : ' was'} not deleted: ${res.failed?.[0]?.error?.msg ?? ''}`);
      onChanged({ ids: ids.filter((id) => !failed.has(id)), removed: true });
    } catch (error) {
      toast('error', `Failed to delete models: ${errorMessage(error)}`);
    }
  }, [onChanged]);

  const move = useCallback(async (models: ModelRow[], project: { id?: string; name?: string }) => {
    const ids = models.map((m) => m.id);
    try {
      const res = await moveModels(ids, project);
      toast('success', `Model moved successfully to ${project.name ?? 'Projects root'}`);
      onChanged({ ids, removed: true, moved: { id: project.id ?? res.project_id, name: project.name } });
    } catch (error) {
      toast('error', `Failed to Move model: ${errorMessage(error)}`);
    }
  }, [onChanged]);

  const addTag = useCallback(async (models: ModelRow[], tag: string) => {
    const ids = models.map((m) => m.id);
    try {
      const res = await updateTags(ids, [tag]);
      if (res.updated === ids.length) {
        for (const m of models) onChanged({ ids: [m.id], changes: { tags: Array.from(new Set([...(m.tags ?? []), tag])).sort() } });
      } else toast('error', 'Not all tags were applied');
    } catch {
      toast('error', 'Failed to apply tags');
    }
  }, [onChanged]);

  const removeTag = useCallback(async (models: ModelRow[], tag: string) => {
    const ids = models.map((m) => m.id);
    try {
      await updateTags(ids, undefined, [tag]);
      for (const m of models) onChanged({ ids: [m.id], changes: { tags: (m.tags ?? []).filter((t) => t !== tag) } });
      toast('success', `“${tag}” tag has been removed from “${models[0]?.name}” model`, { name: 'Undo', run: () => { void addTag(models.map((m) => ({ ...m, tags: (m.tags ?? []).filter((t) => t !== tag) })), tag); } });
    } catch (error) {
      toast('error', errorMessage(error));
    }
  }, [onChanged, addTag]);

  const download = useCallback((model: ModelRow) => {
    if (!model.uri) return;
    if (/^https?:\/\//.test(model.uri)) window.open(model.uri, '_blank', 'noopener');
    else toast('warn', `Cannot download from ${model.uri}`);
  }, []);

  const dialogs: ReactNode = (
    <>
      {dialog?.kind === 'publish' ? (
        <ConfirmDialog
          title="PUBLISH"
          iconClass="al-ico-publish"
          yes="Publish"
          no="Cancel"
          onClose={(ok) => { const d = dialog; setDialog(null); if (ok) void publish(d.models); }}
          body={<><b>{dialog.models.length === 1 ? dialog.models[0].name : `${dialog.models.length} models`}</b> status will be set to Published.<br /><br />Published models are read-only and cannot be reset.</>}
        />
      ) : null}
      {dialog?.kind === 'delete' ? (
        <ConfirmDialog
          title={`Delete model${dialog.models.length > 1 ? 's' : ''}`}
          iconClass="al-ico-trash"
          yes="DELETE"
          no="CANCEL"
          danger
          onClose={(ok) => { const d = dialog; setDialog(null); if (ok) void remove(d.models); }}
          body={<><div>Are you sure you want to delete {dialog.models.length === 1 ? `"${dialog.models[0].name}"` : `${dialog.models.length} models`} ?</div><div>This will also remove the model weights file. Note: Tasks using deleted models will no longer be able to run.</div></>}
        />
      ) : null}
      {dialog?.kind === 'move' ? <MoveDialog models={dialog.models} onClose={(project) => { const d = dialog; setDialog(null); if (project) void move(d.models, project); }} /> : null}
    </>
  );

  return {
    dialogs,
    archive, restore, publish, remove, move, addTag, removeTag, download,
    askPublish: (models: ModelRow[]) => setDialog({ kind: 'publish', models }),
    askDelete: (models: ModelRow[]) => setDialog({ kind: 'delete', models }),
    askMove: (models: ModelRow[]) => setDialog({ kind: 'move', models }),
  };
}

export type ModelActions = ReturnType<typeof useModelActions>;

function MoveDialog({ models, onClose }: { models: ModelRow[]; onClose: (project: { id?: string; name?: string } | null) => void }) {
  const [text, setText] = useState('');
  const [projects, setProjects] = useState<{ id: string; name: string }[]>([]);
  const [touched, setTouched] = useState(false);
  const debouncedText = useDebouncedValue(text, 200);
  useEffect(() => {
    fireAndForget(async () => { setProjects(await getProjectsList(debouncedText.trim() || undefined)); }, () => setProjects([]));
  }, [debouncedText]);
  const currentIds = Array.from(new Set(models.map((m) => m.project?.id).filter(Boolean)));
  const current = projects.find((p) => p.id === currentIds[0]);
  const reference = models.length > 1 ? `${models.length} models` : models[0]?.name ?? '';
  const trimmed = text.trim();
  const exact = projects.find((p) => p.name === trimmed);
  const same = Boolean(exact && currentIds.length === 1 && exact.id === currentIds[0]);
  const error = !trimmed ? (touched ? 'Please provide a Project' : '') : same ? "Can't move the model to its current location" : '';
  const filtered = projects.filter((p) => p.name !== '.reports' && !p.name.startsWith('.'));
  return (
    <Modal
      title="MOVE TO PROJECT"
      iconClass="al-ico-move-to"
      onClose={() => onClose(null)}
      actions={<><Button variant="primary" disabled={!trimmed || same} data-id="MoveButton" onClick={() => onClose(exact ? { id: exact.id, name: exact.name } : { name: trimmed })}>MOVE</Button><Button variant="outlined" data-id="CancelButton" onClick={() => onClose(null)}>CANCEL</Button></>}
    >
      <div className="mdl-move">
        <div className="mdl-move__message"><b>{reference.length > 80 ? `${reference.slice(0, 77)}...` : reference}</b> will be moved{current ? <> from <b>{current.name}</b></> : null} to the selected project.</div>
        <label className="mdl-field">
          <span>Project</span>
          <input className="mdl-input" autoFocus value={text} placeholder="Search for project path" data-id="searchForProjectPathField" onChange={(e) => { setText(e.target.value); setTouched(true); }} />
        </label>
        {error ? <div className="mdl-error">{error}</div> : null}
        <div className="mdl-move__list">
          {trimmed && !exact ? <button className="mdl-move__item" onClick={() => setText(trimmed)}>"{trimmed}" <span className="mdl-new">(Create New)</span></button> : null}
          {filtered.map((p) => <button key={p.id} className={`mdl-move__item${p.id === currentIds[0] ? ' disabled' : ''}`} disabled={p.id === currentIds[0]} onClick={() => setText(p.name)}>{p.name}</button>)}
        </div>
      </div>
    </Modal>
  );
}

/** Tag picker for models. */
export function TagsPopup({ anchor, onClose, selectedTags, projectId, onSelect }: { anchor: HTMLElement | { x: number; y: number } | null; onClose: () => void; selectedTags: string[]; projectId?: string; onSelect: (tag: string) => void }) {
  const [text, setText] = useState('');
  const [projectTags, setProjectTags] = useState<string[]>([]);
  const [companyTags, setCompanyTags] = useState<string[]>([]);
  const [byProject, setByProject] = useState(projectId !== '*');
  useEffect(() => {
    if (!anchor) return;
    setText('');
    fireAndForget(async () => { setProjectTags(await getModelTags(projectId)); }, () => setProjectTags([]));
    fireAndForget(async () => { setCompanyTags(await getCompanyTags()); }, () => setCompanyTags([]));
  }, [anchor, projectId]);
  const all = useMemo(() => {
    const src = byProject && projectId !== '*' ? projectTags : Array.from(new Set([...projectTags, ...companyTags]));
    return src.filter((t) => t && !selectedTags.includes(t) && t.toLowerCase().includes(text.toLowerCase())).sort();
  }, [byProject, projectId, projectTags, companyTags, selectedTags, text]);
  const canCreate = text.trim().length > 0 && ![...projectTags, ...companyTags].includes(text.trim());
  const pick = (tag: string) => { onSelect(tag); onClose(); };
  return (
    <Popup anchor={anchor} onClose={onClose} className="mdl-tags-menu" width={260}>
      <div className="mdl-tags-menu__filter">
        <input autoFocus className="mdl-input" placeholder="Add Tag" value={text} onChange={(e) => setText(e.target.value)} onKeyDown={(e) => { if (e.key === 'Enter' && text.trim()) pick(text.trim()); }} />
        {projectId !== '*' ? <button className={`mdl-icon-btn${byProject ? ' active' : ''}`} title="Toggle all/project-only tags" data-id="tagFilterButton" onClick={() => setByProject((v) => !v)}><Icon name="al-ico-filter" /></button> : null}
        <Icon name={text ? 'al-ico-dialog-x' : 'al-ico-search'} onClick={() => setText('')} />
      </div>
      <div className="mdl-tags-menu__list">
        {canCreate ? <button className="mdl-menu-item" onClick={() => pick(text.trim())}>"{text.trim()}" <span className="mdl-new">(Create New)</span></button> : null}
        {all.slice(0, 100).map((t) => <button key={t} className="mdl-menu-item" data-id="addTagListElement" onClick={() => pick(t)}>{t}</button>)}
      </div>
    </Popup>
  );
}

/** Context menu of one or more models. */
export function ModelMenu({
  anchor, onClose, models, current, tableMode, multiple, actions, onDetails, projectId, align,
}: {
  anchor: HTMLElement | { x: number; y: number } | null;
  onClose: () => void;
  models: ModelRow[];
  current: ModelRow;
  tableMode: boolean;
  multiple: boolean;
  actions: ModelActions;
  onDetails?: () => void;
  projectId?: string;
  align?: 'left' | 'right';
}) {
  const [tagsAnchor, setTagsAnchor] = useState<{ x: number; y: number } | null>(null);
  const locked = useModelLock(models);
  const publish = availability(models, 'publish', locked);
  const del = availability(models, 'delete', locked);
  const arch = availability(models, 'archive', locked);
  const move = availability(models, 'move', locked);
  const tags = availability(models, 'tags', locked);
  const archivedMode = modelIsArchived(current);
  const example = locked(current);
  const close = () => { setTagsAnchor(null); onClose(); };
  const selectedTags = useMemo(() => {
    const counts = new Map<string, number>();
    models.forEach((m) => (m.tags ?? []).forEach((t) => counts.set(t, (counts.get(t) ?? 0) + 1)));
    return [...counts.entries()].filter(([, n]) => n === models.length).map(([t]) => t);
  }, [models]);
  if (!anchor) return null;
  return (
    <>
      <Popup anchor={anchor} onClose={tagsAnchor ? () => undefined : close} className="mdl-ctx" align={align}>
        {tableMode ? <><MenuItem icon="al-ico-experiment-view" dataId="detailsOption" onClick={() => { close(); onDetails?.(); }}>Details</MenuItem><hr /></> : null}
        <MenuItem icon="al-ico-publish" dataId="publishOption" disabled={publish.disable} onClick={() => { close(); actions.askPublish(publish.filtered); }}>{itemText(publish.available, 'Publish', multiple)}</MenuItem>
        {archivedMode ? <MenuItem icon="al-ico-trash" dataId="removeOption" disabled={del.disable} onClick={() => { close(); actions.askDelete(del.filtered); }}>{itemText(del.available, 'Delete', multiple)}</MenuItem> : null}
        <MenuItem icon={archivedMode ? 'al-ico-restore' : 'al-ico-archive'} dataId="archiveOption" disabled={arch.disable} onClick={() => { close(); if (archivedMode) void actions.restore(arch.filtered); else void actions.archive(arch.filtered); }}>{itemText(arch.available, archivedMode ? 'Restore from Archive' : 'Archive', multiple)}</MenuItem>
        <hr />
        <MenuItem icon="al-ico-tag" dataId="addTagOption" disabled={example || tags.disable} trailing={<Icon name="al-ico-caret-right" size="sm" />} onClick={(e) => { const r = e.currentTarget.getBoundingClientRect(); setTagsAnchor({ x: r.right, y: r.top }); }}>{itemText(models.length, 'Add Tag', multiple)}</MenuItem>
        <hr />
        <MenuItem icon="al-ico-download" dataId="downloadOption" disabled={!current.uri || !/^https?:/.test(current.uri)} onClick={() => { close(); actions.download(current); }}>Download</MenuItem>
        <MenuItem icon="al-ico-move-to" dataId="moveToProjectOption" disabled={example || move.disable} onClick={() => { close(); actions.askMove(move.filtered); }}>{itemText(move.available, 'Move to Project', multiple)}</MenuItem>
      </Popup>
      <TagsPopup anchor={tagsAnchor} onClose={close} selectedTags={selectedTags} projectId={projectId} onSelect={(tag) => { void actions.addTag(tags.filtered, tag); }} />
    </>
  );
}
