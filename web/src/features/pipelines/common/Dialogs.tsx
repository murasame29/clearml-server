import { useEffect, useMemo, useState, type ReactNode, useTransition } from 'react';
import { Modal } from '../../../components/ui';
import { CodeBlock, Checkbox } from './ui';
import { KINDS, type Kind } from './kinds';
import { errorMessage } from '../../../lib/json';

const DOCS = 'https://clear.ml/docs';

export const PIPELINE_CODE = `from clearml import PipelineDecorator

@PipelineDecorator.component(cache=True, execution_queue="default")
def step(size: int):
    import numpy as np
    return np.random.random(size=size)

@PipelineDecorator.pipeline(
    name='ingest',
    project='data processing',
    version='0.1'
)
def pipeline_logic(do_stuff: bool):
    if do_stuff:
        return step(size=42)

if __name__ == '__main__':
    # run the pipeline on the current machine, for local debugging
    # for scale-out, comment-out the following line (Make sure a
    # 'services' queue is available and serviced by a ClearML agent
    # running either in services mode or through K8S/Autoscaler)
    PipelineDecorator.run_locally()

    pipeline_logic(do_stuff=True)`;

/** Body of the "new pipeline" dialog and of the empty state. */
export function EmptyStateContent({ kind, dark }: { kind: Kind; dark?: boolean }) {
  const [ready, setReady] = useState(false);
  useEffect(() => {
    const timer = window.setTimeout(() => setReady(true), 300);
    return () => window.clearTimeout(timer);
  }, []);
  const link = (
    <a className={dark ? 'dark' : undefined} href={`${DOCS}/latest/docs/pipelines`} target="_blank" rel="noreferrer" data-id="documentationLink">
      documentation
    </a>
  );
  return (
    <div className={`dp-empty-content dp-empty-content--${kind}`}>
      <div className="dp-empty-content__code">
        <p>
            Run this code for a quick example (Requires ClearML 1.3 or above)<br />
            For more details see the {link}
          </p>
        {ready ? <CodeBlock code={PIPELINE_CODE} mode="python" height={490} /> : <div style={{ height: 490 }} />}
      </div>
      <div className="dp-empty-content__diagram">
        <i className="i-pipeline-empty-state" data-id="emptyPipelineDiagram" />
      </div>
    </div>
  );
}

/** "Create new pipeline" dialog with a code snippet. */
export function NewEntityDialog({ kind, onClose }: { kind: Kind; onClose: () => void }) {
  return (
    <Modal
      title={'CREATE NEW PIPELINE'}
      iconClass={KINDS[kind].icon}
      onClose={onClose}
      width={1246}
    >
      <EmptyStateContent kind={kind} />
    </Modal>
  );
}

/** Confirmation dialog. */
export function ConfirmDialog({
  title,
  iconClass,
  children,
  yes,
  no = 'CANCEL',
  onYes,
  onClose,
  danger,
}: {
  title: string;
  iconClass: string;
  children: ReactNode;
  yes?: string;
  no?: string;
  onYes?: () => void;
  onClose: () => void;
  danger?: boolean;
}) {
  return (
    <Modal title={title} iconClass={iconClass} onClose={onClose} width={500}>
      <div className="dp-confirm__body">{children}</div>
      <div className="dp-dialog-actions">
        <button type="button" className="btn btn--outlined btn--stroked" data-id="CancelButton" onClick={onClose}>{no}</button>
        {yes ? (
          <button type="button" className={`btn btn--primary btn--flat${danger ? ' dp-danger' : ''}`} data-id="ConfirmButton" onClick={onYes}>{yes}</button>
        ) : null}
      </div>
    </Modal>
  );
}

export type DeleteResult = { failed: { name: string; message: string }[] };

/** Delete confirmation that reports per-item failures. */
export function DeleteDialog({
  header,
  name,
  numSelected = 1,
  message,
  hideArtifacts,
  resetMode,
  note,
  onDelete,
  onClose,
}: {
  header: string;
  name: string;
  numSelected?: number;
  message?: string;
  hideArtifacts?: boolean;
  resetMode?: boolean;
  note?: ReactNode;
  onDelete: (deleteArtifacts: boolean) => Promise<DeleteResult>;
  onClose: (deleted: boolean) => void;
}) {
  const [artifacts, setArtifacts] = useState(true);
  const [busy, startBusy] = useTransition();
  const [result, setResult] = useState<DeleteResult | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [open, setOpen] = useState(false);
  const failed = result?.failed ?? [];

  const run = () => startBusy(async () => {
    try {
      const res = await onDelete(artifacts);
      if (res.failed.length === 0) onClose(true);
      else {
        setResult(res);
        setOpen(true);
      }
    } catch (err) {
      setError(errorMessage(err));
    }
  });

  const label = useMemo(() => (numSelected === 1 ? name : `${numSelected} ${header.replace(/^(Delete|Reset) /, '')}`), [name, numSelected, header]);

  return (
    <Modal title={header} iconClass={resetMode ? 'al-ico-alert' : 'al-ico-trash'} onClose={() => onClose(Boolean(result))} width={500}>
      {result ? (
        <>
          <div className="dp-delete__failed">
            <button type="button" className="dp-delete__toggle" onClick={() => setOpen((value) => !value)}>
              <span className={`al-icon al-ico-caret-right${open ? ' open' : ''}`} />
              The following items were not deleted:
            </button>
            {open ? (
              <ul>
                {failed.map((entity) => (
                  <li key={entity.name}><div>{entity.name}</div><div className="dp-delete__reason">{entity.message}</div></li>
                ))}
              </ul>
            ) : null}
          </div>
          <div className="dp-dialog-actions">
            <button type="button" className="btn btn--outlined btn--stroked" onClick={() => onClose(true)}>CLOSE</button>
          </div>
        </>
      ) : busy ? (
        <div className="dp-delete__progress">
          <div>Deleting</div>
          <div className="dp-progress"><div className="dp-progress__bar" /></div>
        </div>
      ) : (
        <>
          <div className="dp-delete__question">
            {resetMode ? (
              <><span className="dp-entity-name">{label}</span> will be reset.</>
            ) : (
              <>Are you sure you want to delete {numSelected === 1 ? '"' : ''}<span className="dp-entity-name" title={label}>{label}</span>{numSelected === 1 ? '"' : ''} ?</>
            )}
          </div>
          {message ? <div className="dp-delete__message">{message}</div> : null}
          {note}
          {error ? <div className="error-banner" role="alert">{error}</div> : null}
          <div className="dp-delete__artifacts" style={hideArtifacts ? { visibility: 'hidden' } : undefined}>
            <Checkbox checked={artifacts} onChange={setArtifacts} testId="removeArtifactsCheckbox" label="Remove all related artifacts and debug samples from ClearML file server" />
          </div>
          <div className="dp-dialog-actions dp-dialog-actions--reverse">
            <button type="button" className="btn btn--primary btn--flat" data-id="DeleteButton" onClick={() => void run()}>{resetMode ? 'RESET' : 'DELETE'}</button>
            <button type="button" className="btn btn--outlined btn--stroked" data-id="CancelButton" onClick={() => onClose(false)}>CANCEL</button>
          </div>
        </>
      )}
    </Modal>
  );
}
