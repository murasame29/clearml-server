import { useEffect, useMemo, useRef, useState, type ReactNode } from 'react';
import { Link } from 'react-router-dom';
import { useQuery } from '@tanstack/react-query';
import type Plotly from 'plotly.js-dist-min';
import { api } from '../../../lib/api';
import { routes } from '../../../lib/routes';
import { CodeBlock, ToggleGroup, Duration } from './ui';
import type { DagItem } from './dag';
import { parseJson } from '../../../lib/json';
import { scaleBytes } from '../../../lib/format';

export type TaskInfo = {
  id: string;
  name: string;
  type?: string;
  status?: string;
  comment?: string;
  tags?: string[];
  system_tags?: string[];
  project?: { id: string; name?: string };
  company?: { id?: string };
  user?: { name?: string };
  started?: string;
  last_update?: string;
  hyperparams?: Record<string, Record<string, { name: string; value: string; type?: string }>>;
  configuration?: Record<string, { name?: string; value?: string }>;
  execution?: { queue?: { id: string }; artifacts?: { key: string; hash?: string; uri?: string; content_size?: number }[] };
  models?: { output?: { name?: string; model: { id: string; name: string; project?: { id: string } } }[] };
  last_metrics?: Record<string, Record<string, { metric: string; variant: string; value: number }>>;
  runtime?: Record<string, string | number>;
};

/** Loads a run or version task, optionally refreshing it. */
export function useTaskInfo(id?: string | null, refetchMs?: number) {
  return useQuery({
    queryKey: ['dp-task-info', id],
    enabled: Boolean(id),
    refetchInterval: refetchMs,
    queryFn: async () => {
      const res = await api<{ tasks: TaskInfo[] }>('tasks.get_by_id_ex', { id: [id] });
      return res.tasks?.[0] ?? null;
    },
  });
}

/** Formats a byte count, such as "1.5 MB". */
export function formatBytes(value?: number | null): string {
  if (value == null || Number.isNaN(Number(value))) return '';
  const { value: scaled, unit } = scaleBytes(Number(value));
  return `${Math.round(scaled * 100) / 100} ${unit}`;
}

/** Shortened id that copies the full id on click. */
export function IdBadge({ id }: { id: string }) {
  const [copied, setCopied] = useState(false);
  return (
    <span
      className="dp-id-badge"
      title={copied ? 'Copied' : `${id} (click to copy)`}
      onClick={() => {
        void navigator.clipboard?.writeText(id);
        setCopied(true);
        window.setTimeout(() => setCopied(false), 1500);
      }}
      data-id="idBadge"
    >
      <span className="dp-id-badge__label">ID</span>
      <span className="dp-id-badge__value">{id.slice(0, 8)}<span className="dp-id-badge__dots">...</span></span>
    </span>
  );
}

function ExpansionPanel({ title, actions, children, footer, className }: { title: string; actions?: ReactNode; children: ReactNode; footer?: ReactNode; className?: string }) {
  const [open, setOpen] = useState(true);
  return (
    <div className={`dp-expansion${className ? ` ${className}` : ''}`}>
      <div className="dp-expansion__header" role="button" tabIndex={0} aria-expanded={open} data-id="expandInfoPanel" onClick={() => setOpen((v) => !v)} onKeyDown={(event) => event.key === 'Enter' && setOpen((v) => !v)}>
        <span className="dp-expansion__title">{title}</span>
        <span className="dp-expansion__actions">{actions}</span>
        <span className={`al-icon al-ico-ico-chevron-down dp-expansion__arrow${open ? ' open' : ''}`} />
      </div>
      {open ? (
        <>
          {children}
          {footer}
        </>
      ) : null}
    </div>
  );
}

function exportJson(name: string, data: unknown) {
  const blob = new Blob([JSON.stringify(data, null, 2)], { type: 'application/json' });
  const url = URL.createObjectURL(blob);
  const link = document.createElement('a');
  link.href = url;
  link.download = `${name}.json`;
  link.click();
  URL.revokeObjectURL(url);
}

const STATUS_NAMES: Record<string, string> = { queued: 'Pending', in_progress: 'Running', stopped: 'Aborted', created: 'Draft', closed: 'Completed' };
const statusLabel = (status?: string) => STATUS_NAMES[status ?? ''] ?? (status ? status[0].toUpperCase() + status.slice(1) : '');

/** Pipeline run or step info panel. */
export function RunInfoPanel({ entity, step, isController }: { entity?: TaskInfo | null; step?: DagItem | null; isController: boolean }) {
  const data = step?.data;
  const status = data ? data.status || 'pending' : undefined;
  const showDetails = !step || (data?.job_id === entity?.id && !data?.isStage);
  const sections = isController ? { Args: {} } : (entity?.hyperparams ?? {});
  const metrics = Object.values(entity?.last_metrics ?? {}).flatMap((variants) => Object.values(variants ?? {}));
  return (
    <ExpansionPanel
      className="dp-info"
      title={isController ? 'RUN INFO' : data?.isStage ? 'STAGE INFO' : 'STEP INFO'}
      actions={entity?.id ? (
        <button type="button" className="dp-icon-btn al-icon al-ico-export" title={isController ? 'Export pipeline information (JSON)' : 'Export step information (JSON)'} data-id="exportInfo" onClick={(event) => { event.stopPropagation(); exportJson(entity.name, entity); }} />
      ) : null}
      footer={entity?.id ? (
        <footer className="dp-expansion__footer">
          <Link className="dp-arr-link" to={routes.task(entity.id, entity.project?.id)} target="_blank" data-id="fullDetailsLink">
            Full details<i className="al-icon al-ico-link-arrow sm" data-id="fullDetailsArrow" />
          </Link>
        </footer>
      ) : null}
    >
      {entity ? (
        <div className="dp-info__body">
          {step ? (
            <header className="dp-info__step">
              {data?.isStage ? <span className="al-icon al-ico-grid-view" /> : <i className={`al-icon md al-ico-type-${(entity.type ?? 'training').replace('_', '-')}`} />}
              <div className="name" title={step.name}>{step.name}</div>
              {!data?.isStage ? (
                <div className="dp-info__status-row">
                  <div className="status" data-status={status} data-id="infoStepStatus">{status}</div>
                  {data?.job_id ? <IdBadge id={data.job_id} /> : null}
                </div>
              ) : null}
            </header>
          ) : (
            <div className="dp-info__id"><IdBadge id={entity.id} /></div>
          )}
          {showDetails ? (
            <>
              <div className="dp-info__section">
                <div className="header">PARAMETERS</div>
                {Object.keys(sections).flatMap((section) =>
                  Object.values(entity.hyperparams?.[section] ?? {})
                    .filter((param) => !param.name.startsWith('_'))
                    .map((param) => (
                      <div className="param" key={`${section}.${param.name}`}>
                        <div className="key" title={param.name}>{param.name}</div>
                        <div className="value" title={param.value}>{param.value}</div>
                      </div>
                    )),
                )}
              </div>
              <div className="dp-info__section">
                <div className="header">METRICS</div>
                {metrics.length > 0 ? metrics.map((metric) => (
                  <div className="param" key={`${metric.metric}/${metric.variant}`}>
                    <div className="key" title={`${metric.metric}/${metric.variant}`}>{metric.metric}/{metric.variant}</div>
                    <div className="value" title={String(metric.value)}>{metric.value}</div>
                  </div>
                )) : <div className="empty-msg" data-id="emptyMsg">No data to show</div>}
              </div>
              <div className="dp-info__section">
                <div className="header">ARTIFACTS</div>
                {(entity.execution?.artifacts?.length ?? 0) > 0 ? entity.execution?.artifacts?.map((artifact) => (
                  <div className="param" key={artifact.hash || artifact.uri || artifact.key}>
                    <div className="key" title={artifact.key}>{artifact.key}</div>
                    <div className="value">{formatBytes(artifact.content_size)}</div>
                  </div>
                )) : <div className="empty-msg" data-id="emptyMsg">No data to show</div>}
              </div>
              <div className="dp-info__section">
                <div className="header">MODELS</div>
                {(entity.models?.output?.length ?? 0) > 0 ? entity.models?.output?.map((model) => (
                  <div className="param" key={model.model.id}>
                    <div className="key"><Link to={routes.model(model.model.id, model.model.project?.id)} target="_blank">{model.name || model.model.name}</Link></div>
                  </div>
                )) : <div className="empty-msg" data-id="emptyMsg">No data to show</div>}
              </div>
            </>
          ) : null}
          {data?.isStage ? (
            <>
              <div className="dp-info__section">
                <div className="header">Step count by status</div>
                {Object.entries(data.statusCount ?? {}).filter(([, count]) => count > 0).map(([key, count]) => (
                  <div className="param" key={key}><span className="key">{key[0].toUpperCase() + key.slice(1)}:</span><span className="value">{count}</span></div>
                ))}
              </div>
              {(data.computingTime ?? 0) > 0 ? (
                <div className="dp-info__section"><div className="header">Steps computing time: <Duration seconds={data.computingTime} /></div></div>
              ) : null}
            </>
          ) : null}
        </div>
      ) : <div className="dp-info__body" />}
    </ExpansionPanel>
  );
}

/** Dataset version info panel. */
export function VersionPanel({ entity, onEditDescription }: { entity?: TaskInfo | null; onEditDescription: (entity: TaskInfo) => void }) {
  const rt = entity?.runtime ?? {};
  const size = (key: string) => (rt[key] != null ? formatBytes(Number(rt[key])) : '-');
  const value = (key: string) => (rt[key] != null ? String(rt[key]) : '-');
  const statusMap: Record<string, string> = { in_progress: 'Uploading', completed: 'Final', closed: 'Final' };
  return (
    <ExpansionPanel
      className="dp-info dp-info--dataset"
      title="VERSION INFO"
      footer={entity?.id ? (
        <footer className="dp-expansion__footer">
          <Link className="dp-arr-link" to={routes.task(entity.id, entity.project?.id)} target="_blank" data-id="taskInfoLink">
            Task information<i className="al-icon al-ico-link-arrow sm" data-id="taskInfoIcon" />
          </Link>
        </footer>
      ) : null}
    >
      {entity ? (
        <div className="dp-info__body">
          <div className="dp-info__dataset-header">
            <div className="name ellipsis" data-id="datasetName" title={entity.name}>{entity.name}{rt.version ? ` v${rt.version}` : ''}</div>
            <span data-id="datasetStatus" className={`status dp-ds-status ${entity.status}`}>{statusMap[entity.status ?? ''] ?? statusLabel(entity.status)}</span>
          </div>
          <div className="dp-info__section">
            <div className="param"><div className="key" data-id="id">ID</div><IdBadge id={entity.id} /></div>
            <div className="param continue"><div className="key" data-id="size">Size</div><div className="value" data-id="sizeValue" title={`${rt.ds_total_size ?? ''} (original)`}>{size('ds_total_size')}<span className="comment">(original)</span></div></div>
            <div className="param"><div className="key" /><div className="value" title={`${rt.ds_total_size_compressed ?? ''} (compressed)`}>{size('ds_total_size_compressed')}<span className="comment">(compressed)</span></div></div>
            <div className="param"><div className="key" data-id="fileCount">File count</div><div className="value" data-id="fileCountValue">{value('ds_file_count')}</div></div>
            <div className="param"><div className="key" data-id="linkCount">Link count</div><div className="value" data-id="linkCountValue">{value('ds_link_count')}</div></div>
          </div>
          <div className="dp-info__section">
            <div className="header">FILES CHANGED</div>
            <div className="param"><div className="key">Added</div><div className="value" data-id="addedValue">{value('ds_change_add')}</div></div>
            <div className="param"><div className="key">Modified</div><div className="value" data-id="modifiedValue">{value('ds_change_modify')}</div></div>
            <div className="param"><div className="key">Removed</div><div className="value" data-id="removedValue">{value('ds_change_remove')}</div></div>
            <div className="param"><div className="key">Size Difference</div>{rt.ds_change_size ? <div className="value" data-id="sizeValue">{formatBytes(Number(rt.ds_change_size))}</div> : null}</div>
          </div>
          <div className="dp-info__section dp-info__description">
            <div className="header">
              <span>DESCRIPTION</span>
              <button type="button" className="dp-icon-btn al-icon al-ico-edit" data-id="editIcon" aria-label="Edit description" onClick={() => onEditDescription(entity)} />
            </div>
            <div className="param continue h-auto"><div className="multi-line-value">{entity.comment}</div></div>
          </div>
        </div>
      ) : <div className="dp-info__body" />}
    </ExpansionPanel>
  );
}

type LogEvent = { timestamp?: number; level?: string; worker?: string; msg?: string };

/** Console log of a task. */
export function ConsoleView({ taskId }: { taskId?: string | null }) {
  const ref = useRef<HTMLDivElement>(null);
  const logs = useQuery({
    queryKey: ['dp-task-log', taskId],
    enabled: Boolean(taskId),
    refetchInterval: 10_000,
    queryFn: async () => {
      const res = await api<{ events: LogEvent[] }>('events.get_task_log', { task: taskId, order: 'asc', batch_size: 1000 });
      return res.events ?? [];
    },
  });
  useEffect(() => {
    if (ref.current) ref.current.scrollTop = ref.current.scrollHeight;
  }, [logs.data]);
  if (!taskId) return <div className="dp-no-output"><div>NO OUTPUT TO SHOW</div></div>;
  if (logs.isLoading) return <div className="dp-no-output"><span className="spinner" /></div>;
  if (!logs.data?.length) return <div className="dp-no-output" data-id="noOutput"><span className="al-icon al-ico-log xxl" /><h4>NO LOG DATA</h4></div>;
  return (
    <div className="dp-console" ref={ref} data-id="consoleOutput">
      {logs.data.map((event, index) => (
        <div className={`dp-console__line ${event.level ?? ''}`} key={index}>{(event.msg ?? '').replace(/\r?\n$/, '')}</div>
      ))}
    </div>
  );
}

function PlotItem({ plot }: { plot: { metric?: string; variant?: string; plot_str?: string } }) {
  const ref = useRef<HTMLDivElement>(null);
  useEffect(() => {
    if (!ref.current || !plot.plot_str) return undefined;
    const element = ref.current;
    const plotStr = plot.plot_str;
    const state: { cancelled: boolean; loaded?: typeof Plotly } = { cancelled: false };
    void (async () => {
      try {
        const { default: lib } = await import('plotly.js-dist-min');
        if (state.cancelled) return;
        state.loaded = lib;
        const figure = parseJson<{ data?: Plotly.Data[]; layout?: Partial<Plotly.Layout> }>(plotStr);
        await lib.newPlot(element, figure.data ?? [], { ...(figure.layout ?? {}), autosize: true, height: 360, title: undefined }, { displaylogo: false, responsive: true });
      } catch {
        element.textContent = 'Unable to render plot';
      }
    })();
    return () => { state.cancelled = true; state.loaded?.purge(element); };
  }, [plot.plot_str]);
  return (
    <div className="dp-plot">
      <div className="dp-plot__title">{plot.metric}{plot.variant ? ` / ${plot.variant}` : ''}</div>
      <div ref={ref} />
    </div>
  );
}

/** Plots and debug images of a dataset version. */
export function PreviewView({ taskId }: { taskId?: string | null }) {
  const plots = useQuery({
    queryKey: ['dp-task-plots', taskId],
    enabled: Boolean(taskId),
    queryFn: async () => {
      const res = await api<{ plots: { metric?: string; variant?: string; plot_str?: string; iter?: number }[] }>('events.get_task_plots', { task: taskId, iters: 1 });
      return res.plots ?? [];
    },
  });
  const images = useQuery({
    queryKey: ['dp-task-images', taskId],
    enabled: Boolean(taskId),
    queryFn: async () => {
      const res = await api<{ metrics: { iterations?: { events?: { url?: string; metric?: string; variant?: string }[] }[] }[] }>('events.debug_images', { metrics: [{ task: taskId }], iters: 1 });
      return (res.metrics ?? []).flatMap((metric) => (metric.iterations ?? []).flatMap((it) => it.events ?? [])).filter((event) => event.url);
    },
  });
  if (!taskId || plots.isLoading || images.isLoading) return <div className="dp-no-output"><span className="spinner" /></div>;
  if (!plots.data?.length && !images.data?.length) return <div className="dp-no-output" data-id="noPreview">No preview to show</div>;
  return (
    <div className="dp-preview">
      {plots.data?.map((plot, index) => <PlotItem key={`${plot.metric}${plot.variant}${index}`} plot={plot} />)}
      {images.data?.length ? (
        <div className="dp-preview__images">
          {images.data.map((image, index) => (
            <figure key={`${image.url}${index}`}><img src={image.url} alt={`${image.metric ?? ''} ${image.variant ?? ''}`} /><figcaption>{image.metric} / {image.variant}</figcaption></figure>
          ))}
        </div>
      ) : null}
    </div>
  );
}

const FILE_ICONS: Record<string, [string, string]> = {
  png: ['al-ico-image', '#3a7777'], jpg: ['al-ico-image', '#3a7777'], jpeg: ['al-ico-image', '#3a7777'], gif: ['al-ico-image', '#3a7777'],
  mp4: ['al-ico-video', '#846300'], mov: ['al-ico-video', '#846300'], wmv: ['al-ico-video', '#846300'], avi: ['al-ico-video', '#846300'],
  mp3: ['al-ico-audio', '#833e65'], aac: ['al-ico-audio', '#833e65'], wav: ['al-ico-audio', '#833e65'],
  csv: ['al-ico-csv', '#145f82'], txt: ['al-ico-txt', '#803d3d'], zip: ['al-ico-zip', '#615555'], gz: ['al-ico-zip', '#615555'],
  pkl: ['al-ico-pkl', '#48507f'], py: ['al-ico-py', '#d1902e'], html: ['al-ico-code-file', '#a35151'], yaml: ['al-ico-code-file', '#a35151'], json: ['al-ico-code-file', '#a35151'],
};

/** File list of a dataset version, with the download command. */
export function ContentView({ datasetId, csv }: { datasetId?: string; csv?: string }) {
  const [copied, setCopied] = useState(false);
  const [widths, setWidths] = useState<[number, number]>([0, 150]);
  const rows = useMemo(() => {
    const [first = '', ...lines] = csv?.trimEnd().split('\n') ?? [];
    const header = first.split(/, ?/);
    const data = lines.map((line) => line.split(/, ?/));
    const sizeIsNumber = Number(data[0]?.[1]) && header[1]?.includes('ize');
    return { header, data: data.map((cells) => (sizeIsNumber ? [cells[0], formatBytes(parseInt(cells[1], 10) || 0), cells[2]] : cells)) };
  }, [csv]);
  const command = datasetId ? `clearml-data get --id ${datasetId}` : '';
  return (
    <div className="dp-content" data-id="datasetContent">
      {command ? (
        <div className="dp-content__download">
          <button
            type="button"
            className="dp-icon-btn al-icon al-ico-download"
            data-id="downloadButton"
            title={command}
            onClick={() => {
              void navigator.clipboard?.writeText(command);
              setCopied(true);
              window.setTimeout(() => setCopied(false), 3000);
            }}
          />
          {copied ? <span className="dp-content__copied">Command copied</span> : null}
        </div>
      ) : null}
      <table className="dp-content__table">
        <thead>
          <tr>
            {rows.header.map((caption, index) => (
              <th key={caption + index} style={index === 1 ? { width: widths[1] } : undefined} onDoubleClick={() => setWidths([0, 150])}>{caption}</th>
            ))}
          </tr>
        </thead>
        <tbody>
          {rows.data.map((cells, rowIndex) => (
            <tr key={rowIndex}>
              {cells.map((cell, index) => {
                if (index === 0) {
                  const ext = cell.match(/\.([^ .]+)$/)?.[1]?.toLowerCase();
                  const [icon, color] = (ext && FILE_ICONS[ext]) || ['al-ico-file', '#596c71'];
                  return <td key={index}><span className="ellipsis" title={cell}><span className={`al-icon ${icon} dp-file-icon`} style={{ color }} />{cell}</span></td>;
                }
                return <td key={index}><div className="ellipsis" title={cell}>{cell}</div></td>;
              })}
            </tr>
          ))}
        </tbody>
      </table>
      {rows.data.length === 0 ? <div className="dp-no-output">No content to show</div> : null}
    </div>
  );
}

export type ResultsMode = 'Console' | 'Code' | 'Content' | 'Preview';

/** Bottom panel with content, preview and console tabs. */
export function ResultsPanel({
  kind,
  title,
  mode,
  setMode,
  maximized,
  onToggleMaximize,
  onClose,
  children,
}: {
  kind: 'pipelines' | 'datasets';
  title: ReactNode;
  mode: ResultsMode;
  setMode: (mode: ResultsMode) => void;
  maximized: boolean;
  onToggleMaximize: () => void;
  onClose: () => void;
  children: ReactNode;
}) {
  const options: { value: ResultsMode; label: string }[] =
    kind === 'datasets'
      ? [{ value: 'Content', label: 'CONTENT' }, { value: 'Preview', label: 'PREVIEW' }, { value: 'Console', label: 'CONSOLE' }]
      : [{ value: 'Preview', label: 'PREVIEW' }, { value: 'Console', label: 'CONSOLE' }, { value: 'Code', label: 'CODE' }];
  return (
    <div className={`dp-results extend${maximized ? ' maximized' : ''}`} data-id="resultsPanel">
      <div className="dp-results__header">
        <div className="dp-results__name"><span className="al-icon al-ico-console" /><span className="text">{title}</span></div>
        <ToggleGroup className="dp-results__toggle" value={mode} onChange={setMode} options={options.map((option) => ({ value: option.value, label: option.label, text: option.label }))} />
        <div className="dp-results__close">
          <button type="button" className="dp-icon-btn al-icon" data-id="maxResultPanel" aria-label={maximized ? 'Minimize' : 'Maximize'} onClick={onToggleMaximize}>
            <span className={`al-icon ${maximized ? 'al-ico-min-panel' : 'al-ico-max-panel'}`} />
          </button>
          <button type="button" className="dp-icon-btn al-icon" data-id="closeResultPanel" aria-label="Close" onClick={onClose}><span className="al-icon al-ico-dialog-x" /></button>
        </div>
      </div>
      <div className="dp-results__content">{children}</div>
    </div>
  );
}

/** Code of a pipeline step. */
export function CodeView({ code }: { code?: string | null }) {
  if (!code) {
    return (
      <div className="dp-no-code" data-id="noCode">
        <span className="al-icon al-ico-no-data-code xxl" />
        <h4>NO CODE</h4>
      </div>
    );
  }
  return <CodeBlock code={code} mode="python" />;
}
