import { useEffect, useMemo, useState } from 'react';
import { buildDag, type DagItem } from './dag';
import { Diagram } from './Diagram';
import type { Kind } from './kinds';
import {
  CodeView, ConsoleView, PreviewView, ResultsPanel, RunInfoPanel, useTaskInfo, type ResultsMode, type TaskInfo,
} from './Panels';
import { parseJson } from '../../../lib/json';

function stepDiff(entity: TaskInfo | null | undefined, step: DagItem | null): string | null {
  if (!entity || !step) return null;
  try {
    const raw = entity.configuration?.[step.data?.job_code_section || step.id]?.value;
    return (parseJson<{ script?: { diff?: string } }>(raw ?? ''))?.script?.diff ?? null;
  } catch {
    return null;
  }
}

/** Run detail pane with the DAG and the results panel. */
export function InfoPane({ kind, taskId }: { kind: Kind; taskId: string }) {
  const info = useTaskInfo(taskId, 15_000);
  const entity = info.data;
  const [step, setStep] = useState<DagItem | null>(null);
  const [staging, setStaging] = useState(false);
  const [focusStage, setFocusStage] = useState<string | null>(null);
  const [showLog, setShowLog] = useState(false);
  const [maximized, setMaximized] = useState(false);
  const [mode, setMode] = useState<ResultsMode>('Console');
  const [shrink, setShrink] = useState(false);

  const rawStruct = entity?.configuration?.Pipeline?.value;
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
    setMode('Console');
  }, [taskId, kind]);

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

  const stepJobId = hasHash ? step?.data.job_id : undefined;
  const stepEntity = useTaskInfo(stepJobId && stepJobId !== taskId ? stepJobId : null, 15_000);
  const selectedEntity: TaskInfo | null | undefined = step && stepJobId ? (stepJobId === taskId ? entity : stepEntity.data ?? null) : step ? null : entity;
  const consoleTaskId = step ? stepJobId : entity?.id;

  const select = (item?: DagItem) => {
    setStep(item ?? null);
    if (!item || (kind === 'pipelines' && !(hasHash && item.data.job_id))) setShowLog(false);
  };
  const openLog = (item?: DagItem) => {
    if (item) setStep(item);
    setShowLog(true);
  };

  const title = step?.name ?? entity?.name ?? '';

  if (info.isLoading) return <div className="dp-pane dp-pane--loading"><span className="spinner" /></div>;
  if (!entity) return <div className="dp-pane dp-pane--loading">Not found</div>;

  return (
    <div className={`dp-pane dp-pane--${kind}`} data-id="pipelineInfo">
      {focusStage ? (
        <div className="dp-stage-title">
          <button type="button" className="dp-icon-btn al-icon al-ico-arrow-left" aria-label="Back to stages" onClick={() => { setFocusStage(null); setStaging(true); setStep(null); }} />
          Stage details: {focusStage}
        </div>
      ) : null}
      <RunInfoPanel entity={selectedEntity} step={step} isController={!step || (selectedEntity?.type === 'controller')} />
      <div className="dp-pane__buttons">
        <button type="button" className="btn btn--primary dp-pane__details" data-id="consoleDetailsButton" onClick={() => setShowLog(true)}>
          <span className="al-icon al-ico-console" />DETAILS
        </button>
        {kind === 'pipelines' && !focusStage && dag.hasStages ? (
          <button type="button" className={`btn btn--outlined btn--stroked dp-pane__stages${staging ? ' staged' : ''}`} onClick={() => { setStaging((value) => !value); if (staging) setStep(null); }}>
            <span className="al-icon al-ico-grid-view" />{staging ? 'EXPAND STAGES' : 'COLLAPSE STAGES'}
          </button>
        ) : null}
      </div>
      <Diagram
        rows={dag.rows}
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
        </ResultsPanel>
      ) : null}
    </div>
  );
}
