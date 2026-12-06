import { useEffect, useMemo, useState, useTransition } from 'react';
import { useQueryClient } from '@tanstack/react-query';
import { api } from '../../../lib/api';
import { Modal } from '../../../components/ui';
import { buildDag, type DagItem } from './dag';
import { Diagram } from './Diagram';
import type { Kind } from './kinds';
import {
  CodeView, ConsoleView, ContentView, PreviewView, ResultsPanel, RunInfoPanel, VersionPanel, useTaskInfo, type ResultsMode, type TaskInfo,
} from './Panels';
import { errorMessage, parseJson } from '../../../lib/json';

function EditDescriptionDialog({ entity, onClose, onSaved }: { entity: TaskInfo; onClose: () => void; onSaved: () => void }) {
  const [text, setText] = useState(entity.comment ?? '');
  const [busy, startBusy] = useTransition();
  const [error, setError] = useState<string | null>(null);
  const save = () => startBusy(async () => {
    try {
      await api('tasks.edit', { task: entity.id, comment: text, force: true });
      onSaved();
      onClose();
    } catch (err) {
      setError(errorMessage(err));
    }
  });
  return (
    <Modal
      title="EDIT DESCRIPTION"
      iconClass="al-ico-edit"
      onClose={onClose}
      width={640}
      actions={(
        <>
          <button type="button" className="btn btn--outlined btn--stroked" data-id="CancelButton" onClick={onClose}>CANCEL</button>
          <button type="button" className="btn btn--primary btn--flat" data-id="SaveButton" disabled={busy} onClick={() => void save()}>SAVE</button>
        </>
      )}
    >
      <textarea className="textarea dp-edit-description" autoFocus value={text} onChange={(event) => setText(event.target.value)} data-id="descriptionField" />
      {error ? <div className="error-banner" role="alert">{error}</div> : null}
    </Modal>
  );
}

function stepDiff(entity: TaskInfo | null | undefined, step: DagItem | null): string | null {
  if (!entity || !step) return null;
  try {
    const raw = entity.configuration?.[step.data?.job_code_section || step.id]?.value;
    return (parseJson<{ script?: { diff?: string } }>(raw ?? ''))?.script?.diff ?? null;
  } catch {
    return null;
  }
}

/** Run or version detail pane with the DAG and the results panel. */
export function InfoPane({ kind, taskId, onRefresh }: { kind: Kind; taskId: string; onRefresh?: () => void }) {
  const queryClient = useQueryClient();
  const info = useTaskInfo(taskId, 15_000);
  const entity = info.data;
  const [step, setStep] = useState<DagItem | null>(null);
  const [staging, setStaging] = useState(false);
  const [focusStage, setFocusStage] = useState<string | null>(null);
  const [showLog, setShowLog] = useState(false);
  const [maximized, setMaximized] = useState(false);
  const [mode, setMode] = useState<ResultsMode>(kind === 'datasets' ? 'Content' : 'Console');
  const [shrink, setShrink] = useState(false);
  const [editing, setEditing] = useState<TaskInfo | null>(null);

  const rawStruct = kind === 'datasets' ? entity?.configuration?.['Dataset Struct']?.value : entity?.configuration?.Pipeline?.value;
  const hasHash = Boolean(entity?.runtime?._pipeline_hash);
  const dag = useMemo(
    () => buildDag(rawStruct, { staging, focusStage, resetRuntime: kind === 'pipelines' && !hasHash }),
    [rawStruct, staging, focusStage, kind, hasHash],
  );

  useEffect(() => {
    setStep(null);
    setStaging(false);
    setFocusStage(null);
    setShowLog(false);
    setMode(kind === 'datasets' ? 'Content' : 'Console');
  }, [taskId, kind]);

  useEffect(() => {
    if (kind !== 'datasets' || step || dag.items.length === 0) return;
    const own = dag.items.find((item) => item.data.job_id === taskId) ?? dag.items[dag.items.length - 1];
    setStep(own);
  }, [kind, dag.items, step, taskId]);

  useEffect(() => {
    const onKey = (event: KeyboardEvent) => {
      if (event.key === 'Escape') setShowLog(false);
    };
    document.addEventListener('keydown', onKey);
    return () => document.removeEventListener('keydown', onKey);
  }, []);

  useEffect(() => {
    if (!step) return;
    const fresh = dag.items.find((item) => item.id === step.id);
    if (fresh && fresh !== step) setStep(fresh);
    if (!fresh && kind === 'pipelines') setStep(null);
  }, [dag.items, step, kind]);

  const stepJobId = kind === 'datasets' ? step?.data.job_id : hasHash ? step?.data.job_id : undefined;
  const stepEntity = useTaskInfo(stepJobId && stepJobId !== taskId ? stepJobId : null, 15_000);
  const selectedEntity: TaskInfo | null | undefined = step && stepJobId ? (stepJobId === taskId ? entity : stepEntity.data ?? null) : step ? null : entity;
  const consoleTaskId = step ? stepJobId : entity?.id;

  const select = (item?: DagItem) => {
    if (kind === 'datasets' && !item) return;
    setStep(item ?? null);
    if (!item || (kind === 'pipelines' && !(hasHash && item.data.job_id))) setShowLog(false);
  };
  const openLog = (item?: DagItem) => {
    if (item) setStep(item);
    setShowLog(true);
  };

  const title = kind === 'datasets'
    ? `${selectedEntity?.name ?? ''}${selectedEntity?.runtime?.version ? ` v${selectedEntity.runtime.version}` : ''}`
    : step?.name ?? entity?.name ?? '';

  if (info.isLoading) return <div className="dp-pane dp-pane--loading"><span className="spinner" /></div>;
  if (!entity) return <div className="dp-pane dp-pane--loading">Not found</div>;

  return (
    <div className={`dp-pane dp-pane--${kind}`} data-id={kind === 'pipelines' ? 'pipelineInfo' : 'versionInfo'}>
      {focusStage ? (
        <div className="dp-stage-title">
          <button type="button" className="dp-icon-btn al-icon al-ico-arrow-left" aria-label="Back to stages" onClick={() => { setFocusStage(null); setStaging(true); setStep(null); }} />
          Stage details: {focusStage}
        </div>
      ) : null}
      {kind === 'pipelines' ? (
        <RunInfoPanel entity={selectedEntity} step={step} isController={!step || (selectedEntity?.type === 'controller')} />
      ) : (
        <VersionPanel entity={selectedEntity} onEditDescription={setEditing} />
      )}
      <div className="dp-pane__buttons">
        <button type="button" className="btn btn--primary dp-pane__details" data-id={kind === 'pipelines' ? 'consoleDetailsButton' : 'detailsButton'} onClick={() => (kind === 'datasets' ? setShowLog((value) => !value) : setShowLog(true))}>
          <span className="al-icon al-ico-console" />DETAILS
        </button>
        {kind === 'pipelines' && !focusStage && dag.hasStages ? (
          <button type="button" className={`btn btn--outlined btn--stroked dp-pane__stages${staging ? ' staged' : ''}`} onClick={() => { setStaging((value) => !value); if (staging) setStep(null); }}>
            <span className="al-icon al-ico-grid-view" />{staging ? 'EXPAND STAGES' : 'COLLAPSE STAGES'}
          </button>
        ) : null}
      </div>
      <Diagram
        kind={kind}
        rows={kind === 'datasets' ? [...dag.rows].reverse() : dag.rows}
        selectedId={step?.id}
        extended={showLog}
        shrink={shrink}
        resetKey={`${taskId}-${staging}-${focusStage}`}
        onSelect={select}
        onOpenLog={openLog}
        onExpandStage={(item) => {
          setShrink(true);
          setFocusStage(item.id);
          setStaging(false);
          setStep(null);
          window.setTimeout(() => setShrink(false), 1000);
        }}
      />
      {showLog ? (
        <ResultsPanel
          kind={kind}
          title={title}
          mode={mode}
          setMode={setMode}
          maximized={maximized}
          onToggleMaximize={() => setMaximized((value) => !value)}
          onClose={() => setShowLog(false)}
        >
          {mode === 'Console' ? <ConsoleView taskId={consoleTaskId} /> : null}
          {mode === 'Preview' ? <PreviewView taskId={consoleTaskId} /> : null}
          {mode === 'Code' ? <CodeView code={stepDiff(entity, step)} /> : null}
          {mode === 'Content' ? <ContentView datasetId={step?.data.job_id} csv={selectedEntity?.configuration?.['Dataset Content']?.value} /> : null}
        </ResultsPanel>
      ) : null}
      {editing ? (
        <EditDescriptionDialog
          entity={editing}
          onClose={() => setEditing(null)}
          onSaved={() => {
            void queryClient.invalidateQueries({ queryKey: ['dp-task-info'] });
            onRefresh?.();
          }}
        />
      ) : null}
    </div>
  );
}
