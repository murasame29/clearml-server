import { useEffect, useEffectEvent, useState } from 'react';
import { Link, useNavigate } from 'react-router-dom';
import { useQuery } from '@tanstack/react-query';
import { api } from '../../lib/api';
import { routes } from '../../lib/routes';
import { Modal } from '../../components/ui';
import { useTaskDetailContext } from './context';
import { isEditable, refModelId, tasksEdit, useTaskMutation } from './api';
import type { Artifact, TaskFull, TaskModelRef } from './api';
import { EditableSection, IdBadge, Icon, LabeledRow, ScrollTextarea, SectionHeader } from './widgets';
import { fieldOf, optionOf } from '../../lib/json';
import { scaleBytes } from '../../lib/format';

type ModelInfo = { id: string; name: string; uri?: string; design?: unknown; framework?: string; project?: { id?: string }; task?: { id?: string; name?: string; project?: { id?: string } } };

function fileSize(bytes?: number) {
  if (bytes === undefined || bytes === null) return '';
  const { value, unit } = scaleBytes(bytes);
  return `${unit === 'B' ? value : value.toFixed(1)} ${unit}`;
}

const SECTIONS = ['input-model', 'output-model', 'artifact', 'other'] as const;
const isLocal = (uri?: string) => Boolean(uri) && /^(file:\/\/|\/|[A-Za-z]:\\)/.test(uri ?? '');
const designText = (design: unknown): string => {
  if (typeof design === 'string') return design;
  if (design && typeof design === 'object') {
    const inner = fieldOf(design, 'design');
    if (typeof inner === 'string' && Object.keys(design).length === 1) return inner;
    return JSON.stringify(design, null, 2);
  }
  return '';
};

function useModels(ids: string[]) {
  const key = ids.join(',');
  return useQuery({
    queryKey: ['task-models', key],
    enabled: ids.length > 0,
    queryFn: async () => (await api<{ models: ModelInfo[] }>('models.get_by_id_ex', { id: ids })).models ?? [],
  });
}

function ModelPicker({ onPick, onClose }: { onPick: (model: ModelInfo) => void; onClose: () => void }) {
  const [search, setSearch] = useState('');
  const query = useQuery({
    queryKey: ['model-picker', search],
    queryFn: async () => (await api<{ models: ModelInfo[] }>('models.get_all_ex', { page: 0, page_size: 50, order_by: ['-last_update'], only_fields: ['name', 'uri', 'framework', 'project'], ...(search ? { _any_: { pattern: search, fields: ['name', 'id'] } } : {}) })).models ?? [],
  });
  return (
    <Modal title="SELECT MODEL" onClose={onClose} width={700}>
      <input className="td-search" placeholder="Search" value={search} onChange={(e) => setSearch(e.target.value)} />
      <div className="td-picker">
        {(query.data ?? []).map((model) => (
          <button type="button" key={model.id} className="td-picker__item" onClick={() => { onPick(model); onClose(); }}>
            <Icon name="model" /><span className="td-ellipsis">{model.name}</span><span className="td-picker__meta">{model.framework}</span>
          </button>
        ))}
      </div>
    </Modal>
  );
}

function ModelView({ task, model, output, fallbackName, editable }: { task: TaskFull; model?: ModelInfo; output: boolean; fallbackName?: string; editable: boolean }) {
  const [picking, setPicking] = useState(false);
  const mutation = useTaskMutation(task.id, (input: { model: string | null; name?: string }) => tasksEdit(task.id, { models: { input: input.model ? [{ name: input.name ?? 'input', model: input.model, type: 'input' }] : [] } }));
  const projectId = model?.project?.id || '*';
  return (
    <>
      <div className="td-model-view">
        <EditableSection editable={editable && !output} editing={false} hideEditButton onEdit={() => undefined} onCancel={() => undefined} onSave={() => undefined}
          extraButtons={editable && !output ? (
            <>
              <button type="button" className="td-icon-btn" title="Select model" data-id="selectModelButton" onClick={() => setPicking(true)}><Icon name="edit" /></button>
              {model?.id ? <button type="button" className="td-icon-btn" title="Remove model" onClick={() => mutation.mutate({ model: null })}><Icon name="trash" /></button> : null}
            </>
          ) : null}>
          <LabeledRow label="MODEL NAME">
            <span className="td-model-name">
              {model ? <Link to={routes.model(model.id, projectId)} target="_blank">{model.name}</Link> : fallbackName}
              {model?.uri && !isLocal(model.uri) ? <a className="td-icon-btn td-icon-btn--sm" href={model.uri} target="_blank" rel="noreferrer" aria-label="Download model"><Icon name="download" /></a> : null}
              {model?.uri && isLocal(model.uri) ? <button type="button" className="td-icon-btn td-icon-btn--sm" aria-label="Copy path" onClick={() => void navigator.clipboard?.writeText(model.uri ?? '')}><Icon name="copy-to-clipboard" /></button> : null}
            </span>
          </LabeledRow>
          {model?.id ? <LabeledRow label="MODEL ID"><IdBadge id={model.id} /></LabeledRow> : null}
          {!output && model?.task?.id ? (
            <LabeledRow label="CREATING TASK"><Link to={routes.task(model.task.id, model.task.project?.id ?? '*')} target="_blank">{model.task.name}</Link></LabeledRow>
          ) : null}
        </EditableSection>
      </div>
      <EditableSection className="td-grow" editable={false} editing={false} onEdit={() => undefined} onCancel={() => undefined} onSave={() => undefined}>
        {model?.id ? <SectionHeader label="MODEL CONFIGURATION" /> : null}
        <ScrollTextarea value={designText(model?.design)} emptyMessage="No changes logged" />
      </EditableSection>
      {picking ? <ModelPicker onClose={() => setPicking(false)} onPick={(picked) => mutation.mutate({ model: picked.id, name: 'input' })} /> : null}
    </>
  );
}

function ArtifactView({ artifact }: { artifact: Artifact }) {
  const link = artifact.uri && /^https?:/.test(artifact.uri);
  return (
    <>
      <EditableSection editable={false} editing={false} onEdit={() => undefined} onCancel={() => undefined} onSave={() => undefined}>
        <LabeledRow label="FILE PATH">
          <span className="td-model-name">
            {link ? <a href={artifact.uri} target="_blank" rel="noreferrer">{artifact.uri}</a> : <span className="td-uri">{artifact.uri}</span>}
            {artifact.uri && link ? <a className="td-icon-btn td-icon-btn--sm" href={artifact.uri} target="_blank" rel="noreferrer" aria-label="Download"><Icon name="download" /></a> : null}
            {artifact.uri && !link ? <button type="button" className="td-icon-btn td-icon-btn--sm" aria-label="Copy path" onClick={() => void navigator.clipboard?.writeText(artifact.uri ?? '')}><Icon name="copy-to-clipboard" /></button> : null}
          </span>
        </LabeledRow>
        <LabeledRow label="FILE SIZE">{fileSize(artifact.content_size)}</LabeledRow>
        <LabeledRow label="HASH">{artifact.hash}</LabeledRow>
        {(artifact.display_data ?? []).map(([key, value]) => <LabeledRow key={key} label={key.toUpperCase()}>{value}</LabeledRow>)}
      </EditableSection>
      <EditableSection className="td-grow" editable={false} editing={false} onEdit={() => undefined} onCancel={() => undefined} onSave={() => undefined}>
        <SectionHeader label="PREVIEW" />
        <ScrollTextarea value={artifact.type_data?.preview} emptyMessage="No changes logged" />
      </EditableSection>
    </>
  );
}

/** Task artifacts and models tab. */
export function ArtifactsTab({ task, segments }: { task: TaskFull; segments: string[] }) {
  const { basePath, minimized } = useTaskDetailContext();
  const navigate = useNavigate();
  const editable = isEditable(task);
  const withIds = (refs: TaskModelRef[]) => refs.flatMap((ref) => {
    const id = refModelId(ref);
    return id ? [{ ref, id }] : [];
  });
  const inputRefs = withIds(task.models?.input ?? []);
  const outputRefs = withIds(task.models?.output ?? []);
  const models = useModels([...inputRefs, ...outputRefs].map((m) => m.id));
  const modelById = new Map((models.data ?? []).map((m) => [m.id, m]));
  const artifacts = task.execution?.artifacts ?? [];
  const audit = artifacts.filter((a) => a.mode === 'input');
  const other = artifacts.filter((a) => a.mode !== 'input');

  const kind = segments[0] ? optionOf(SECTIONS, segments[0], 'other') : undefined;
  const key = segments[1] ? decodeURIComponent(segments[1]) : '';
  const mode = segments[2] ? decodeURIComponent(segments[2]) : '';
  const go = (path: string) => { navigate(`${basePath}/artifacts/${path}`); };

  const openDefault = useEffectEvent(() => {
    if (inputRefs.length || editable) go(`input-model/${encodeURIComponent(inputRefs[0]?.id ?? 'input-model')}`);
    else if (outputRefs.length) go(`output-model/${encodeURIComponent(outputRefs[0].id)}`);
    else if (audit.length) go(`artifact/${encodeURIComponent(audit[0].key)}/${audit[0].mode}`);
    else if (other.length) go(`other/${encodeURIComponent(other[0].key)}/${other[0].mode}`);
  });
  useEffect(() => {
    if (!kind) openDefault();
  }, [kind, task.id, inputRefs.length, outputRefs.length, artifacts.length]);

  const hasAny = inputRefs.length || outputRefs.length || artifacts.length || editable;
  if (!hasAny) return <div className="td-no-output"><Icon name="artifacts" className="td-xxl" /><h4>NO ARTIFACTS RECORDED</h4></div>;

  const item = (id: string, icon: string, text: string, path: string, active: boolean) => (
    <button type="button" key={id} className={`td-nav-item ${active ? 'is-selected' : ''}`} onClick={() => go(path)}>
      <Icon name={icon} /><span className="td-ellipsis">{text}</span>
    </button>
  );
  const group = (title: string, children: React.ReactNode) => (
    <div className="td-group"><div className="td-group__header"><span>{title}</span><Icon name="ico-chevron-up" /></div>{children}</div>
  );

  const contentFor = (): React.ReactNode => {
    if (kind === 'input-model') {
      const entry = inputRefs.find((m) => m.id === key) ?? inputRefs.at(0);
      return <ModelView task={task} model={entry ? modelById.get(entry.id) : undefined} output={false} editable={editable} fallbackName={entry?.ref.name} />;
    }
    if (kind === 'output-model') {
      const entry = outputRefs.find((m) => m.id === key) ?? outputRefs.at(0);
      return <ModelView task={task} model={entry ? modelById.get(entry.id) : undefined} output editable={false} fallbackName={entry?.ref.name} />;
    }
    if (kind === 'artifact' || kind === 'other') {
      const found = artifacts.find((a) => a.key === key && (!mode || a.mode === mode));
      return found ? <ArtifactView artifact={found} /> : null;
    }
    return null;
  };
  const content = contentFor();

  return (
    <div className="td-split">
      <aside className={`td-split__nav ${minimized ? '' : 'td-split__nav--wide'}`}>
        {inputRefs.length || editable ? group('INPUT MODELS', inputRefs.length
          ? inputRefs.map(({ ref, id }) => item(`in-${id}`, 'import', ref.name ?? modelById.get(id)?.name ?? 'Input Model', `input-model/${encodeURIComponent(id)}`, kind === 'input-model' && key === id))
          : item('in-empty', 'import', 'Input Model', 'input-model/input-model', kind === 'input-model')) : null}
        {outputRefs.length ? group('OUTPUT MODELS', outputRefs.map(({ ref, id }) => item(`out-${id}`, 'export', ref.name ?? modelById.get(id)?.name ?? 'Output Model', `output-model/${encodeURIComponent(id)}`, kind === 'output-model' && key === id))) : null}
        {audit.length ? group('DATA AUDIT', audit.map((a) => item(`a-${a.key}`, 'data-audit', a.key, `artifact/${encodeURIComponent(a.key)}/${encodeURIComponent(a.mode ?? '')}`, kind === 'artifact' && key === a.key))) : null}
        {other.length ? group('OTHER', other.map((a) => item(`o-${a.key}`, 'data-audit', a.key, `other/${encodeURIComponent(a.key)}/${encodeURIComponent(a.mode ?? '')}`, kind === 'other' && key === a.key))) : null}
      </aside>
      <div className="td-split__content">{content}</div>
    </div>
  );
}
