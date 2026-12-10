import { Suspense, useCallback, useEffect, useMemo, useState, useTransition, type ReactNode } from 'react';
import { lazyNamed } from '../../lib/lazy';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { Link } from 'react-router-dom';
import { api } from '../../lib/api';
import { routes } from '../../lib/routes';
import { nextUid } from '../../lib/uid';
import { Button, Modal, useDebouncedValue } from '../../components/ui';
import { companyId, editModel, formatModelDate, fetchModelInfo, isArchived, isLocalFile, updateModel, type ModelRow } from './api';
import { availability, isReadOnly, ModelMenu, useModelLock, TagsPopup, type ModelActions } from './actions';
import { useUnsavedChangesGuard } from '../app/leaveGuard';
import { ConfirmDialog, CopyButton, IdBadge, Icon, InlineEdit, Spinner, TagList, toast } from './widgets';
import { errorMessage, isRecord } from '../../lib/json';
// plotly loads when a chart tab opens.
const ScalarsView = lazyNamed(async () => (await import('./ModelCharts')).ScalarsView);
const PlotsView = lazyNamed(async () => (await import('./ModelCharts')).PlotsView);


export const INFO_TABS = [
  { name: 'general', label: 'GENERAL' },
  { name: 'network', label: 'NETWORK' },
  { name: 'labels', label: 'LABELS' },
  { name: 'metadata', label: 'METADATA' },
  { name: 'tasks', label: 'LINEAGE' },
  { name: 'scalars', label: 'SCALARS' },
  { name: 'plots', label: 'PLOTS' },
] as const;

type Change = { ids: string[]; changes?: Partial<ModelRow>; removed?: boolean; moved?: { id?: string; name?: string } };

function EditableSection({ title, canEdit, editing, saving, disableSave, hideEdit, onEdit, onSave, onCancel, children, extra }: {
  title: string; canEdit: boolean; editing: boolean; saving?: boolean; disableSave?: boolean; hideEdit?: boolean; onEdit: () => void; onSave: () => void; onCancel: () => void; children: ReactNode; extra?: ReactNode;
}) {
  useUnsavedChangesGuard(editing, onCancel);
  return (
    <section className={`mdl-section${editing ? ' in-edit' : ''}`}>
      <header className="mdl-section__header">
        <h4>{title}</h4>
        <div className="mdl-section__buttons">
          {extra}
          {canEdit && !editing && !hideEdit ? <button className="mdl-stroked-btn" data-id="editButton" onClick={onEdit}><Icon name="al-ico-edit" /> EDIT</button> : null}
        </div>
      </header>
      <div className="mdl-section__body">{children}</div>
      {editing ? (
        <footer className="mdl-section__footer">
          <Button variant="primary" disabled={disableSave || saving} data-id="saveButton" onClick={onSave}>{saving ? 'SAVING...' : 'SAVE'}</Button>
          <Button variant="outlined" data-id="cancelButton" onClick={onCancel}>CANCEL</Button>
        </footer>
      ) : null}
    </section>
  );
}

function LabeledRow({ label, children, top }: { label: string; children: ReactNode; top?: boolean }) {
  return <div className={`mdl-labeled-row${top ? ' top' : ''}`}><div className="mdl-labeled-row__label">{label}:</div><div className="mdl-labeled-row__value">{children}</div></div>;
}

function GeneralTab({ model, canEdit, actions, onUpdate }: { model: ModelRow; canEdit: boolean; actions: ModelActions; onUpdate: (changes: Record<string, unknown>) => Promise<void> }) {
  const local = isLocalFile(model.uri);
  const kpis: { label: string; value: string; link?: string }[] = [
    { label: 'CREATED AT', value: formatModelDate(model.created) },
    { label: 'UPDATED AT', value: formatModelDate(model.last_update) },
    { label: 'FRAMEWORK', value: model.framework || 'NA' },
    { label: 'STATUS', value: model.ready === undefined ? 'NA' : model.ready ? 'Published' : 'Draft' },
    { label: 'MODEL URL', value: model.uri || 'NA' },
    { label: 'USER', value: model.user?.name || 'NA' },
    { label: 'ARCHIVED', value: isArchived(model) ? 'Yes' : 'No' },
    { label: 'PROJECT', value: model.project?.name || 'NA' },
  ];
  return (
    <div className="mdl-general">
      {kpis.map((k) => (
        <LabeledRow key={k.label} label={k.label}>
          <span className={`value${k.label === 'MODEL URL' ? ' preserve-spaces url' : ''}`}>{k.value}</span>
          {k.label === 'MODEL URL' && model.uri ? (local ? <CopyButton text={k.value} /> : <button className="mdl-icon-btn ms-2" data-id="downloadIcon" aria-label="Download" onClick={() => actions.download(model)}><Icon name="al-ico-download" /></button>) : null}
        </LabeledRow>
      ))}
      <LabeledRow label="DESCRIPTION" top>
        <InlineEdit value={model.comment ?? ''} multiline editable={canEdit} onSave={(comment) => void onUpdate({ comment })}>
          <span className="preserve-spaces value me-3">{model.comment ? model.comment : '-'}</span>
        </InlineEdit>
      </LabeledRow>
    </div>
  );
}

function designOf(design: unknown): { key?: string; value: string } {
  if (typeof design === 'string') return { value: design };
  if (isRecord(design)) {
    const keys = Object.keys(design);
    const key = keys.find((k) => !!design[k]) ?? keys[0];
    const value = key ? design[key] : undefined;
    return { key, value: typeof value === 'string' ? value : '' };
  }
  return { value: '' };
}

function NetworkTab({ model, canEdit, onSave }: { model: ModelRow; canEdit: boolean; onSave: (changes: Record<string, unknown>) => Promise<void> }) {
  const { key, value } = designOf(model.design);
  const [editing, setEditing] = useState(false);
  const [draft, setDraft] = useState(value);
  const [confirmClear, setConfirmClear] = useState(false);
  const editable = canEdit && !model.ready;
  const save = async (text: string) => { const k = key ?? (typeof model.design === 'string' ? undefined : 'design');
    await onSave({ design: k ? { [k]: text } : text }); setEditing(false); };
  return (
    <>
      <EditableSection title="MODEL CONFIGURATION" canEdit={false} editing={false} hideEdit onEdit={() => undefined} onSave={() => undefined} onCancel={() => undefined}
        extra={editable ? <>
          <button className="mdl-flat-btn" data-id="editModelConfigurationButton" onClick={() => { setDraft(value); setEditing(true); }}>EDIT</button>
          {value ? <button className="mdl-stroked-btn" data-id="clearModelConfiguration" onClick={() => setConfirmClear(true)}><Icon name="al-ico-trash" /> CLEAR</button> : null}
        </> : null}>
        <pre className="mdl-scroll-textarea">{value}</pre>
      </EditableSection>
      {editing ? (
        <Modal title="EDIT MODEL CONFIGURATION" onClose={() => setEditing(false)} width={760}
          actions={<><Button variant="primary" data-id="saveButton" onClick={() => void save(draft)}>SAVE</Button><Button variant="outlined" onClick={() => setEditing(false)}>CANCEL</Button></>}>
          <textarea className="mdl-input mdl-code-edit" value={draft} onChange={(e) => setDraft(e.target.value)} spellCheck={false} />
        </Modal>
      ) : null}
      {confirmClear ? <ConfirmDialog title="Clear model configuration" iconClass="al-ico-trash" yes="Clear" no="Keep" body="Are you sure you want to clear the entire contents of Model Configuration?" onClose={(ok) => { setConfirmClear(false); if (ok) void save(''); }} /> : null}
    </>
  );
}

type LabelRow = { uid: string; label: string; id: string };
function LabelsTab({ model, canEdit, onSave }: { model: ModelRow; canEdit: boolean; onSave: (changes: Record<string, unknown>) => Promise<void> }) {
  const toRows = useCallback((): LabelRow[] => Object.entries(model.labels ?? {}).map(([label, id]) => ({ uid: nextUid(), label, id: String(id) })).sort((a, b) => Number(a.id) - Number(b.id)), [model.labels]);
  const [rows, setRows] = useState(toRows);
  const [editing, setEditing] = useState(false);
  const [saving, startSaving] = useTransition();
  useEffect(() => { if (!editing) setRows(toRows()); }, [toRows, editing]);
  const labels = rows.map((r) => r.label.trim());
  const dup = (i: number) => labels[i] !== '' && labels.filter((l) => l === labels[i]).length > 1;
  const invalid = rows.some((r, i) => !r.label.trim() || r.id === '' || !/^\d+$/.test(r.id) || dup(i));
  const save = () => startSaving(async () => {
    await onSave({ labels: Object.fromEntries(rows.map((r) => [r.label.trim(), Number(r.id)])) });
    setEditing(false);
  });
  const update = (i: number, patch: Partial<Omit<LabelRow, 'uid'>>) => setRows((cur) => cur.map((r, idx) => (idx === i ? { ...r, ...patch } : r)));
  return (
    <EditableSection title="LABELS" canEdit={canEdit && !model.ready} editing={editing} saving={saving} disableSave={invalid} onEdit={() => setEditing(true)} onSave={save} onCancel={() => { setEditing(false); setRows(toRows()); }}>
      {editing ? (
        <div className="mdl-edit-table">
          <div className="mdl-edit-table__head"><span>LABEL</span><span>ID</span><span /></div>
          {rows.map((r, i) => (
            <div className="mdl-edit-table__row" key={r.uid}>
              <div><input className="mdl-input" value={r.label} data-id="parameterLabelField" onChange={(e) => update(i, { label: e.target.value })} />{!r.label.trim() ? <div className="mdl-error">Required</div> : dup(i) ? <div className="mdl-error">Label must be unique.</div> : null}</div>
              <div><input className="mdl-input" type="number" min={0} step={1} value={r.id} data-id="parameterKeyField" onChange={(e) => update(i, { id: e.target.value })} />{r.id !== '' && !/^\d+$/.test(r.id) ? <div className="mdl-error">Only integers are allowed</div> : null}</div>
              <button className="mdl-icon-btn" data-id="deleteIcon" aria-label="Delete" onClick={() => setRows((cur) => cur.filter((_, idx) => idx !== i))}><Icon name="al-ico-trash" /></button>
            </div>
          ))}
          <button className="mdl-flat-btn icon-only" data-id="addParameterButton" aria-label="Add label" onClick={() => setRows((cur) => [...cur, { uid: nextUid(), label: '', id: String(cur.length + 1) }])}><Icon name="al-ico-plus" /></button>
        </div>
      ) : (
        <div className="mdl-view-table">
          <div className="mdl-view-table__head"><div>LABEL</div><div>ID</div></div>
          {rows.map((r) => <div className="mdl-view-table__row" key={r.label}><div>{r.label}</div><div>{r.id}</div></div>)}
          {rows.length === 0 ? <div className="mdl-no-output"><span>No labels</span></div> : null}
        </div>
      )}
    </EditableSection>
  );
}

type MetaRow = { uid: string; key: string; type: string; value: string };
function MetadataTab({ model, canEdit, onSave }: { model: ModelRow; canEdit: boolean; onSave: (changes: Record<string, unknown>) => Promise<void> }) {
  const toRows = useCallback((): MetaRow[] => Object.values(model.metadata ?? {}).map((m) => ({ uid: nextUid(), key: m.key, type: m.type ?? '', value: m.value ?? '' })), [model.metadata]);
  const [rows, setRows] = useState(toRows);
  const [editing, setEditing] = useState(false);
  const [saving, startSaving] = useTransition();
  useEffect(() => { if (!editing) setRows(toRows()); }, [toRows, editing]);
  const keys = rows.map((r) => r.key.trim());
  const dup = (i: number) => keys[i] !== '' && keys.filter((k) => k === keys[i]).length > 1;
  const invalid = rows.some((r, i) => !r.key.trim() || !r.type.trim() || dup(i));
  const save = () => startSaving(async () => {
    await onSave({ metadata: Object.fromEntries(rows.map((r) => [r.key, { key: r.key, type: r.type, value: r.value }])) });
    setEditing(false);
  });
  const update = (i: number, patch: Partial<Omit<MetaRow, 'uid'>>) => setRows((cur) => cur.map((r, idx) => (idx === i ? { ...r, ...patch } : r)));
  return (
    <EditableSection title="Metadata" canEdit={canEdit} editing={editing} saving={saving} disableSave={invalid} onEdit={() => setEditing(true)} onSave={save} onCancel={() => { setEditing(false); setRows(toRows()); }}>
      {editing ? (
        <div className="mdl-edit-table meta">
          {rows.length > 0 ? <div className="mdl-edit-table__head"><span>Key*</span><span>Type*</span><span>Value</span><span /></div> : null}
          {rows.map((r, i) => (
            <div className="mdl-edit-table__row" key={r.uid}>
              <div><input className="mdl-input" placeholder="Key" data-id="keyField" value={r.key} onChange={(e) => update(i, { key: e.target.value })} />{!r.key.trim() ? <div className="mdl-error">Required</div> : dup(i) ? <div className="mdl-error">Key must be unique</div> : null}</div>
              <div><input className="mdl-input" placeholder="Type" data-id="typeField" value={r.type} onChange={(e) => update(i, { type: e.target.value })} />{!r.type.trim() ? <div className="mdl-error">Required</div> : null}</div>
              <div><input className="mdl-input" placeholder="Value" data-id="valueField" value={r.value} onChange={(e) => update(i, { value: e.target.value })} /></div>
              <button className="mdl-icon-btn" data-id="deleteIcon" aria-label="Delete" onClick={() => setRows((cur) => cur.filter((_, idx) => idx !== i))}><Icon name="al-ico-trash" /></button>
            </div>
          ))}
          <button className="mdl-stroked-btn icon-only" data-id="addMetaDataButton" aria-label="Add metadata" onClick={() => setRows((cur) => [...cur, { uid: nextUid(), key: '', type: '', value: '' }])}><Icon name="al-ico-plus" /></button>
        </div>
      ) : (
        <div className="mdl-view-table three">
          <div className="mdl-view-table__head"><div>Key</div><div>Type</div><div>Value</div></div>
          {rows.map((r) => <div className="mdl-view-table__row" key={r.key}><div className="ellipsis" title={r.key}>{r.key}</div><div className="ellipsis" title={r.type}>{r.type}</div><div className="ellipsis" title={r.value}>{r.value}</div></div>)}
          {rows.length === 0 ? <div className="mdl-no-output"><span>No metadata</span></div> : null}
        </div>
      )}
    </EditableSection>
  );
}

type TaskRow = { id: string; name: string; status?: string; tags?: string[]; system_tags?: string[]; project?: { id?: string } };
function LineageTab({ model }: { model: ModelRow }) {
  const [search, setSearch] = useState('');
  const debounced = useDebouncedValue(search, 250);
  const query = useQuery({
    queryKey: ['model-tasks', model.id, debounced],
    queryFn: async () => (await api<{ tasks: TaskRow[] }>('tasks.get_all_ex', {
      'models.input.model': model.id, size: 100, order_by: ['-last_update'], only_fields: ['name', 'status', 'tags', 'system_tags', 'project'],
      ...(debounced ? { _any_: { pattern: debounced.replace(/[.*+?^${}()|[\]\\]/g, '\\$&'), fields: ['id', 'name', 'comment', 'system_tags'] } } : {}),
    })).tasks ?? [],
  });
  const taskLink = (t: { id: string; project?: { id?: string } }) => routes.task(t.id, t.project?.id ?? '*');
  return (
    <div className="mdl-lineage">
      <header className="mdl-lineage__created">
        <h4>CREATED BY</h4>
        {model.task?.id ? <Link className="ms-3" to={routes.task(model.task.id, model.task.project?.id ?? '*')} target="_blank">{model.task.name}</Link> : <span className="ms-3 muted">N/A</span>}
        {model.task?.id ? <span className="ms-3"><IdBadge id={model.task.id} /></span> : null}
      </header>
      <div className="mdl-lineage__used">
        <div className="mdl-lineage__bar">
          <h4>USED BY</h4>
          <input className="mdl-input ms-auto" placeholder="Search for tasks" data-id="searchTasksField" value={search} onChange={(e) => setSearch(e.target.value)} />
          <button className="mdl-icon-btn" title="Clear filters" disabled={!search} onClick={() => setSearch('')}><Icon name="al-ico-filter-reset" /></button>
        </div>
        {query.isLoading ? <Spinner /> : (
          <table className="mdl-table lineage">
            <colgroup><col style={{ width: 400 }} /><col style={{ width: 300 }} /><col style={{ width: 130 }} /><col style={{ width: 100 }} /></colgroup>
            <thead><tr className="header"><th><div className="mdl-th"><span className="mdl-th__title">NAME</span></div></th><th><div className="mdl-th"><span className="mdl-th__title">TAGS</span></div></th><th><div className="mdl-th"><span className="mdl-th__title">STATUS</span></div></th><th><div className="mdl-th"><span className="mdl-th__title">ID</span></div></th></tr></thead>
            <tbody>
              {(query.data ?? []).map((t) => (
                <tr key={t.id} className="mdl-row" onClick={() => window.open(taskLink(t), '_blank')}>
                  <td><span className="model-name ellipsis" title={t.name}>{t.name}</span></td>
                  <td><TagList tags={t.tags} sysTags={t.system_tags?.filter((s) => s === 'development' || s === 'example')} /></td>
                  <td><span className={`mdl-task-status ${t.status}`}>{(t.status ?? '').replace(/_/g, ' ')}</span></td>
                  <td><span className="ellipsis">{t.id}</span></td>
                </tr>
              ))}
            </tbody>
          </table>
        )}
        {!query.isLoading && (query.data ?? []).length === 0 ? <div className="mdl-no-output centered"><span>{debounced ? 'No matching results.' : 'No data to show'}</span></div> : null}
      </div>
    </div>
  );
}

/** Model detail panel with its tabs and actions. */
export function ModelInfo({ modelId, projectId, minimized, tab, onTab, listModel, actions, onChange, onClose, onMaximize, onMinimize, refreshKey }: {
  modelId: string; projectId?: string; minimized: boolean; tab: string; onTab: (t: string) => void; listModel?: ModelRow; actions: ModelActions;
  onChange: (c: Change) => void; onClose: () => void; onMaximize: () => void; onMinimize: () => void; refreshKey: number;
}) {
  const qc = useQueryClient();
  const query = useQuery({ queryKey: ['model-info', modelId, refreshKey], queryFn: () => fetchModelInfo(modelId), placeholderData: (prev) => (prev?.id === modelId ? prev : undefined) });
  const model = useMemo(() => (query.data ? { ...(listModel?.id === modelId ? listModel : {}), ...query.data } : listModel?.id === modelId ? listModel : null), [query.data, listModel, modelId]);
  const [menu, setMenu] = useState<HTMLElement | null>(null);
  const [tagsAnchor, setTagsAnchor] = useState<HTMLElement | null>(null);
  const readOnly = isReadOnly(model);
  const locked = useModelLock(useMemo(() => (model ? [model] : []), [model]));
  const canEdit = !locked(model);

  const patch = useCallback((changes: Partial<ModelRow>) => {
    qc.setQueryData<ModelRow | null>(['model-info', modelId, refreshKey], (cur) => (cur ? { ...cur, ...changes } : cur));
    onChange({ ids: [modelId], changes });
  }, [qc, modelId, refreshKey, onChange]);

  const update = useCallback(async (changes: Record<string, unknown>) => {
    try {
      const res = await updateModel(modelId, changes);
      patch(res.fields ?? changes);
    } catch (error) {
      toast('error', `Update models failed: ${errorMessage(error)}`);
    }
  }, [modelId, patch]);

  const edit = useCallback(async (changes: Record<string, unknown>) => {
    try {
      await editModel(modelId, changes);
      patch(changes);
      void qc.invalidateQueries({ queryKey: ['model-info', modelId] });
    } catch (error) {
      toast('error', `Edit model failed: ${errorMessage(error)}`);
    }
  }, [modelId, patch, qc]);

  const rename = (name: string) => {
    if (name.trim().length > 2) void update({ name });
    else toast('error', 'Name must be more than three letters long');
  };

  if (!model) return query.isLoading ? <div className="mdl-info"><Spinner /></div> : <div className="mdl-info"><div className="mdl-no-output centered"><span>Model not found</span></div></div>;
  const sysTags = (model.system_tags ?? []).filter((t) => t !== 'archived' && t !== 'shared').concat(readOnly ? ['example'] : []);
  const tags = availability([model], 'tags', locked);
  const addTag = (tag: string) => void actions.addTag(tags.filtered, tag);
  const currentTab = INFO_TABS.some((t) => t.name === tab) ? tab : 'general';
  const tabBody = (): ReactNode => {
    switch (currentTab) {
      case 'network': return <NetworkTab model={model} canEdit={canEdit} onSave={edit} />;
      case 'labels': return <LabelsTab model={model} canEdit={canEdit} onSave={edit} />;
      case 'metadata': return <MetadataTab model={model} canEdit={canEdit} onSave={edit} />;
      case 'tasks': return <LineageTab model={model} />;
      case 'scalars': return <Suspense fallback={<Spinner />}><ScalarsView modelId={modelId} minimized={minimized} refreshKey={refreshKey} /></Suspense>;
      case 'plots': return <Suspense fallback={<Spinner />}><PlotsView modelId={modelId} minimized={minimized} refreshKey={refreshKey} /></Suspense>;
      default: return <GeneralTab model={model} canEdit={canEdit && Boolean(companyId(model))} actions={actions} onUpdate={update} />;
    }
  };
  const body = tabBody();
  return (
    <div className={`mdl-info${minimized ? ' minimized' : ''}`} data-id="modelInfo">
      <div className={`mdl-info__status ${model.ready ? 'published' : 'draft'}`}><span>{model.ready ? 'PUBLISHED' : 'DRAFT'}</span></div>
      <div className="mdl-info__container">
        <div className="mdl-info__header">
          <div className="mdl-info__title">
            <div className="mdl-info__name">
              <Icon name="al-ico-model" size="lg" className="me-3" />
              <InlineEdit value={model.name} required minLength={2} editable={canEdit} onSave={rename}>
                <div className="model-name"><span title={model.name} className="ellipsis">{model.name}</span></div>
              </InlineEdit>
            </div>
            <div className="mdl-info__buttons">
              {model.id ? <IdBadge id={model.id} /> : null}
              {minimized ? <button className="mdl-icon-btn" title="View Full Screen" data-id="fullscreenIcon" onClick={onMaximize}><Icon name="al-ico-info-max" /></button> : <button className="mdl-icon-btn" title="View in models table" data-id="experimentDetailsView" onClick={onMinimize}><Icon name="al-ico-info-min" /></button>}
              <button className="mdl-icon-btn" aria-label="Model menu" data-id="modelDetailsHamburgerMenu" onClick={(e) => setMenu(e.currentTarget)}><Icon name="al-ico-bars-menu" /></button>
              <button className="mdl-icon-btn" aria-label="Close" data-id="closeButton" onClick={onClose}><Icon name="al-ico-dialog-x" /></button>
            </div>
          </div>
          <div className="mdl-info__tags">
            <TagList tags={model.tags} sysTags={sysTags} onRemove={canEdit ? (tag) => void actions.removeTag([model], tag) : undefined} onAdd={canEdit ? (e) => setTagsAnchor(e.currentTarget) : undefined} />
          </div>
        </div>
        <nav className="mdl-info__tabs" aria-label="Model sections">
          {INFO_TABS.map((t) => <button key={t.name} role="tab" aria-selected={t.name === currentTab} data-id={`tab-${t.name}`} className={t.name === currentTab ? 'active' : ''} onClick={() => onTab(t.name)}>{t.label}</button>)}
        </nav>
        <div className="mdl-info__body">{body}</div>
      </div>
      <ModelMenu anchor={menu} onClose={() => setMenu(null)} models={[model]} current={model} tableMode={false} multiple={false} actions={actions} projectId={projectId} align="right" />
      <TagsPopup anchor={tagsAnchor} onClose={() => setTagsAnchor(null)} selectedTags={model.tags ?? []} projectId={projectId} onSelect={addTag} />
    </div>
  );
}
