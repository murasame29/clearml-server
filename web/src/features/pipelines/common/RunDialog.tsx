import { useEffect, useMemo, useRef, useState, useTransition } from 'react';
import { useQuery } from '@tanstack/react-query';
import { Modal } from '../../../components/ui';
import { api } from '../../../lib/api';
import { containsTarget } from '../../../lib/dom';
import { errorMessage } from '../../../lib/json';
import { fireAndForget } from '../../../lib/async';

export const PIPELINE_INFO_ONLY_FIELDS = [
  'id', 'name', 'user.name', 'company', 'type', 'status', 'status_changed', 'created', 'started', 'last_update', 'last_change',
  'completed', 'project.id', 'project.name', 'models.output.model.name', 'models.output.model.project', 'execution.artifacts',
  'execution.queue', 'configuration', 'hyperparams', 'system_tags', 'published', 'runtime', 'last_metrics',
  'runtime._pipeline_hash', 'runtime.version',
];

export type RunTask = {
  id: string;
  name: string;
  project?: { id: string; name?: string };
  hyperparams?: Record<string, Record<string, { name: string; value: string; type?: string }>>;
  runtime?: Record<string, string>;
  execution?: { queue?: { id: string } };
};

type Queue = { id: string; name: string; display_name?: string; caption: string };

export type RunResult = {
  task: string;
  queue: string;
  args: { name: string; value: string }[];
  createNewPipeline: boolean;
  new_project_name?: string;
  new_pipeline_name?: string;
  new_pipeline_version?: string;
  existingPipeline: boolean;
};

const VERSION_RE = /^\s*v?(?:(?:[0-9]+!)?[0-9]+(?:\.[0-9]+)*(?:[-_.]?(?:a|b|c|rc|alpha|beta|pre|preview)[-_.]?[0-9]*)?(?:(?:-[0-9]+)|(?:[-_.]?(?:post|rev|r)[-_.]?[0-9]*))?(?:[-_.]?dev[-_.]?[0-9]*)?)(?:\+[a-z0-9]+(?:[-_.][a-z0-9]+)*)?\s*$/i;
const INT_RE = /^\s*-?\d+\s*$/;
const FLOAT_RE = /^\s*-?\d*\.?\d+(e[+-]?\d+)?\s*$/i;

function ComboBox<T extends { key: string; label: string }>({
  value,
  onChange,
  options,
  onSelect,
  invalid,
  testId,
  onClear,
}: {
  value: string;
  onChange: (value: string) => void;
  options: T[];
  onSelect: (option: T) => void;
  invalid?: boolean;
  testId?: string;
  onClear?: () => void;
}) {
  const [open, setOpen] = useState(false);
  const ref = useRef<HTMLDivElement>(null);
  useEffect(() => {
    const onDown = (event: MouseEvent) => {
      if (!containsTarget(ref.current, event.target)) setOpen(false);
    };
    document.addEventListener('mousedown', onDown);
    return () => document.removeEventListener('mousedown', onDown);
  }, []);
  return (
    <div className="dp-combo" ref={ref}>
      <input
        className={`input${invalid ? ' invalid' : ''}`}
        value={value}
        data-id={testId}
        onFocus={() => setOpen(true)}
        onChange={(event) => {
          onChange(event.target.value);
          setOpen(true);
        }}
      />
      {onClear ? (
        <span className={`al-icon dp-combo__icon ${value ? 'al-ico-dialog-x pointer' : 'al-ico-search'}`} onClick={() => value && onClear()} />
      ) : null}
      {open && options.length > 0 ? (
        <div className="dp-combo__list" role="listbox">
          {options.map((option) => (
            <div
              key={option.key}
              role="option"
              aria-selected={false}
              className="dp-combo__option"
              data-id="queueListOption"
              title={option.label}
              onMouseDown={(event) => {
                event.preventDefault();
                onSelect(option);
                setOpen(false);
              }}
            >
              {option.label}
            </div>
          ))}
        </div>
      ) : null}
    </div>
  );
}

/** Dialog to run a pipeline with parameters, queue and an optional new version. */
export function RunPipelineDialog({
  task,
  projectId,
  createNewPipeline: initialCreateNew,
  onClose,
  onConfirm,
}: {
  task?: RunTask | null;
  projectId?: string;
  createNewPipeline?: boolean;
  onClose: () => void;
  onConfirm: (result: RunResult) => Promise<void>;
}) {
  const controller = useQuery({
    queryKey: ['run-dialog-controller', task?.id, projectId],
    queryFn: async () => {
      if (task?.hyperparams?.Args) return task;
      const res = await api<{ tasks: RunTask[] }>('tasks.get_all_ex', {
        project: projectId && projectId !== '*' ? projectId : undefined,
        type: ['controller'],
        ...(task?.id ? { id: [task.id] } : { order_by: ['-started'], page_size: 1 }),
        only_fields: PIPELINE_INFO_ONLY_FIELDS,
      });
      return res.tasks?.[0] ?? null;
    },
  });
  const base = controller.data;
  const queuesQuery = useQuery({
    queryKey: ['run-dialog-queues'],
    queryFn: async () => {
      const res = await api<{ queues: { id: string; name: string; display_name?: string }[] }>('queues.get_all_ex', {
        only_fields: ['id', 'name', 'display_name', 'entries', 'workers'],
      });
      return (res.queues ?? []).map<Queue>((queue) => ({
        ...queue,
        caption: queue.display_name ? `${queue.display_name} (${queue.name})` : queue.name,
      }));
    },
  });
  const queues = useMemo(() => queuesQuery.data ?? [], [queuesQuery.data]);

  const createNew = Boolean(initialCreateNew);
  const [pipelineName, setPipelineName] = useState('');
  const [pipelineVersion, setPipelineVersion] = useState('');
  const [project, setProject] = useState<string | null>(null);
  const [queueText, setQueueText] = useState('');
  const [queueId, setQueueId] = useState<string | null>(null);
  const [params, setParams] = useState<{ name: string; value: string; type?: string }[] | null>(null);
  const [touched, setTouched] = useState(false);
  const [busy, startBusy] = useTransition();
  const [error, setError] = useState<string | null>(null);
  const [existing, setExisting] = useState(false);
  const [projectOptions, setProjectOptions] = useState<string[]>([]);

  useEffect(() => {
    if (!base) return;
    setParams((current) => current ?? Object.values(base.hyperparams?.Args ?? {}).filter((param) => !param.name?.startsWith('_')));
    setProject((current) => {
      if (current !== null || !base.project?.name) return current;
      return base.project.name.includes('/.pipelines/') ? base.project.name.split('/.pipelines/')[0] : base.project.name;
    });
  }, [base]);

  useEffect(() => {
    if (!base || queueId || queues.length === 0) return;
    const preselected = queues.find((queue) => queue.id === base.execution?.queue?.id);
    if (preselected) {
      setQueueId(preselected.id);
      setQueueText(preselected.caption);
    }
  }, [base, queues, queueId]);

  useEffect(() => {
    const timer = window.setTimeout(() => {
      fireAndForget(async () => {
        const res = await api<{ projects: { name: string }[] }>('projects.get_all_ex', {
          _any_: project ? { pattern: project.replace(/[.*+?^${}()|[\]\\/]/g, '\\$&'), fields: ['basename'] } : undefined,
          page: 0,
          page_size: 20,
          allow_public: false,
          only_fields: ['name'],
          order_by: ['name'],
        });
        setProjectOptions((res.projects ?? []).map((item) => item.name));
      }, () => setProjectOptions([]));
    }, 300);
    return () => window.clearTimeout(timer);
  }, [project]);

  useEffect(() => {
    if (!createNew || !base?.id || !project || !pipelineName) {
      setExisting(false);
      return undefined;
    }
    const task = base.id;
    const timer = window.setTimeout(() => {
      fireAndForget(async () => {
        const res = await api<{ existing_project?: { name: string } }>('pipelines.check_new_run', {
          task,
          new_project_name: project,
          new_pipeline_name: pipelineName,
        });
        setExisting(Boolean(res.existing_project));
      }, () => setExisting(false));
    }, 400);
    return () => window.clearTimeout(timer);
  }, [createNew, base?.id, project, pipelineName]);

  const nameError = !createNew ? null : !pipelineName.trim() ? 'Pipeline name is required.' : pipelineName.includes('/') ? "Pipeline name can't contain slash (/)" : pipelineName.trim().length < 3 ? 'Pipeline name should contain at least 3 characters.' : null;
  const versionError = createNew && pipelineVersion && !VERSION_RE.test(pipelineVersion) ? 'Invalid version format' : null;
  const projectError = createNew && !(project ?? '').trim() ? 'Project is required.' : null;
  const queueError = !queueId;
  const paramErrors = (params ?? []).map((param) =>
    param.type === 'int' && !INT_RE.test(param.value ?? '') && param.value !== '' ? 'Please provide an integer'
      : param.type === 'float' && !FLOAT_RE.test(param.value ?? '') && param.value !== '' ? 'Please provide a float' : null,
  );
  const invalid = Boolean(nameError || versionError || projectError || queueError || paramErrors.some(Boolean));

  const version = base?.runtime?.version ?? base?.hyperparams?.properties?.version?.value;
  const title = base ? (version ? `${base.name} v${version}` : base.name) : '';

  const submit = () => startBusy(async () => {
    setTouched(true);
    if (invalid || !base || !queueId) return;
    setError(null);
    try {
      await onConfirm({
        task: base.id,
        queue: queueId,
        args: (params ?? []).map((param) => ({ name: param.name, value: param.value })),
        createNewPipeline: createNew,
        new_project_name: project ?? undefined,
        new_pipeline_name: pipelineName || undefined,
        new_pipeline_version: pipelineVersion || undefined,
        existingPipeline: existing,
      });
    } catch (err) {
      setError(errorMessage(err));
    }
  });

  return (
    <Modal
      title={createNew ? 'RUN IN NEW PIPELINE' : 'NEW RUN'}
      iconClass="al-ico-pipelines"
      subHeader={title}
      onClose={onClose}
      width={640}
      actions={
        <>
          <button type="button" className="btn btn--outlined btn--stroked" data-id="cancleNewRun" onClick={onClose}>CANCEL</button>
          <button type="button" className="btn btn--primary btn--flat" data-id="confirmNewRun" disabled={busy || controller.isLoading || (touched && invalid)} onClick={() => void submit()}>RUN</button>
        </>
      }
    >
      <form className="dp-run" onSubmit={(event) => event.preventDefault()}>
        {controller.isLoading ? <div className="dp-run__loading">Loading…</div> : null}
        {base === null ? <div className="error-banner">No pipeline run found to start a new run from.</div> : null}
        {createNew ? (
          <>
            <div className="dp-run__section">New Pipeline Details</div>
            <div className="dp-run__line">
              <div className={`dp-run__key${touched && nameError ? ' error' : ''}`}>Pipeline name*</div>
              <div className="dp-run__value">
                <input className="input" value={pipelineName} data-id="pipelineNameField" onChange={(event) => setPipelineName(event.target.value)} />
                {touched && nameError ? <div className="dp-run__error">{nameError}</div> : null}
              </div>
            </div>
            <div className="dp-run__line">
              <div className={`dp-run__key${versionError ? ' error' : ''}`}>Initial version</div>
              <div className="dp-run__value">
                <input className="input" value={pipelineVersion} data-id="pipelineVersionField" onChange={(event) => setPipelineVersion(event.target.value)} />
                {versionError ? <div className="dp-run__error">{versionError}</div> : null}
              </div>
            </div>
            <div className="dp-run__line">
              <div className={`dp-run__key${touched && projectError ? ' error' : ''}`}>Project*</div>
              <div className="dp-run__value">
                <ComboBox
                  value={project ?? ''}
                  onChange={setProject}
                  options={projectOptions.map((name) => ({ key: name, label: name }))}
                  onSelect={(option) => setProject(option.label)}
                  testId="projectField"
                />
                {touched && projectError ? <div className="dp-run__error">{projectError}</div> : null}
                {existing ? (
                  <div className="dp-run__warning">
                    <span className="al-icon al-ico-alert sm" />
                    <div>
                      <b>{project}</b> project already contains a <b>{pipelineName}</b> pipeline. Clicking <b>RUN</b> will create a new run in that pipeline, based on this run&apos;s structure and parameters.
                    </div>
                  </div>
                ) : null}
              </div>
            </div>
          </>
        ) : null}
        {params && params.length > 0 ? (
          <>
            <div className="dp-run__section">Parameters</div>
            {params.map((param, index) => (
              <div className="dp-run__line" key={param.name}>
                <div className="dp-run__key ellipsis" title={param.name}>{param.name}</div>
                <div className="dp-run__value">
                  <input
                    className="input"
                    data-id="parametersField"
                    value={param.value ?? ''}
                    onChange={(event) => setParams((current) => (current ?? []).map((item, i) => (i === index ? { ...item, value: event.target.value } : item)))}
                  />
                  {paramErrors[index] ? <div className="dp-run__error">{paramErrors[index]}</div> : null}
                </div>
              </div>
            ))}
          </>
        ) : null}
        <div className="dp-run__section">Configuration</div>
        <div className="dp-run__line">
          <div className={`dp-run__key${touched && queueError ? ' error' : ''}`}>Pipeline controller queue*</div>
          <div className="dp-run__value">
            <ComboBox
              value={queueText}
              invalid={touched && queueError}
              testId="queueField"
              onChange={(value) => {
                setQueueText(value);
                setQueueId(null);
              }}
              onClear={() => {
                setQueueText('');
                setQueueId(null);
              }}
              options={queues
                .filter((queue) => !queueText || queue.name.toLowerCase().includes(queueText.toLowerCase()) || queue.display_name?.toLowerCase().includes(queueText.toLowerCase()))
                .map((queue) => ({ key: queue.id, label: queue.caption }))}
              onSelect={(option) => {
                setQueueId(option.key);
                setQueueText(option.label);
              }}
            />
          </div>
        </div>
        {error ? <div className="error-banner" role="alert">{error}</div> : null}
      </form>
    </Modal>
  );
}
