import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { api } from '../../lib/api';
import { GeneralData } from './CardList';
import { useCompare } from './context';
import { LIMITED_VIEW_LIMIT, useMetricTasks, type DebugSample, type MetricTask } from './data';
import { Dropdown, Icon, IconButton } from './parts';

const ALL_IMAGES = '-- All --';

type Iteration = { iter: number; events: DebugSample[] };
type TaskState = {
  metrics: string[];
  metric?: string;
  iterations: Iteration[];
  scrollId?: string | null;
  beginning: boolean;
  now: boolean;
  loaded: boolean;
};

const AUDIO = /\.(wav|mp3|ogg|flac|m4a|aac)(\?|$)/i;
const VIDEO = /\.(mp4|webm|mov|avi|mkv)(\?|$)/i;
const HTML = /\.(html?)(\?|$)/i;

const mediaType = (sample: DebugSample): 'image' | 'audio' | 'video' | 'html' => {
  const url = sample.url ?? '';
  if (AUDIO.test(url)) return 'audio';
  if (VIDEO.test(url)) return 'video';
  if (HTML.test(url)) return 'html';
  return 'image';
};

const fileName = (url: string) => decodeURIComponent(url.split('?')[0].split('/').pop() ?? url);

function Snippet({ sample, onClick }: { sample: DebugSample; onClick: () => void }) {
  const [error, setError] = useState(false);
  const type = mediaType(sample);
  return (
    <div className={`item-snippet${error ? ' load-error' : ''}`} onClick={onClick}>
      {error ? (
        <div className="error-box">
          <Icon name="alert-outline" className="xl" />
          <div>Unable to load image</div>
          <small className="ellipsis">{fileName(sample.url)}</small>
        </div>
      ) : type === 'image' ? (
        <img src={sample.url} alt={sample.url} onError={() => setError(true)} data-id="sourceImage" />
      ) : type === 'video' ? (
        <video src={sample.url} preload="metadata" onError={() => setError(true)} />
      ) : type === 'html' ? (
        <iframe className="html-viewer" src={sample.url} width={400} height={400} sandbox="allow-scripts allow-popups" referrerPolicy="origin-when-cross-origin" title={sample.variant} />
      ) : (
        <div className="audio-box"><Icon name="audio" className="xxl" /></div>
      )}
      <div className="image-var" title={sample.variant}>{sample.variant}</div>
    </div>
  );
}

function Lightbox({ samples, index, onClose, onIndex }: { samples: DebugSample[]; index: number; onClose: () => void; onIndex: (index: number) => void }) {
  const sample = samples[index];
  useEffect(() => {
    const handler = (event: KeyboardEvent) => {
      if (event.key === 'Escape') onClose();
      if (event.key === 'ArrowRight' && index < samples.length - 1) onIndex(index + 1);
      if (event.key === 'ArrowLeft' && index > 0) onIndex(index - 1);
    };
    window.addEventListener('keydown', handler);
    return () => window.removeEventListener('keydown', handler);
  }, [index, samples.length, onClose, onIndex]);
  if (!sample) return null;
  const type = mediaType(sample);
  return (
    <div className="cmp-lightbox" onMouseDown={(event) => { if (event.target === event.currentTarget) onClose(); }}>
      <div className="lightbox-header">
        <div><b>{sample.metric}</b> / {sample.variant} <span className="muted">iteration {sample.iter}</span></div>
        <div className="d-flex">
          <a className="cmp-icon-button" href={sample.url} target="_blank" rel="noreferrer" title="Open in new tab"><Icon name="download" /></a>
          <IconButton icon="dialog-x" onClick={onClose} />
        </div>
      </div>
      <div className="lightbox-body">
        <IconButton icon="previous" disabled={index === 0} onClick={() => onIndex(index - 1)} />
        {type === 'video' ? <video src={sample.url} controls /> : type === 'audio' ? <audio src={sample.url} controls /> : type === 'html' ? <iframe src={sample.url} title={sample.variant} sandbox="allow-scripts" /> : <img src={sample.url} alt={sample.variant} />}
        <IconButton icon="next" disabled={index === samples.length - 1} onClick={() => onIndex(index + 1)} />
      </div>
      <div className="lightbox-footer">{fileName(sample.url)}</div>
    </div>
  );
}

function TaskColumn({ taskId, task, multi, first, last, bound, onToggleBound, tick, registry }: { taskId: string; task?: MetricTask; multi: boolean; first: boolean; last: boolean; bound: boolean; onToggleBound: () => void; tick: number; registry: React.MutableRefObject<Record<string, (mode: 'refresh' | 'older' | 'newer') => Promise<void>>> }) {
  const [state, setState] = useState<TaskState>({ metrics: [], iterations: [], beginning: false, now: true, loaded: false });
  const [open, setOpen] = useState<Record<number, boolean>>({});
  const [viewer, setViewer] = useState<number | null>(null);

  const fetchImages = useCallback(async (metric: string | undefined, mode: 'refresh' | 'older' | 'newer', scrollId?: string | null) => {
    const res = await api<{ metrics: { iterations: Iteration[] }[]; scroll_id?: string }>('events.debug_images', {
      metrics: [{ task: taskId, metric: metric === ALL_IMAGES ? null : metric }],
      iters: 3,
      scroll_id: mode === 'refresh' ? null : scrollId ?? null,
      navigate_earlier: mode !== 'newer',
      refresh: mode === 'refresh',
    });
    const iterations = res.metrics?.[0]?.iterations ?? [];
    return { iterations, scrollId: res.scroll_id };
  }, [taskId]);

  useEffect(() => {
    let cancelled = false;
    void (async () => {
      const res = await api<{ metrics: { task: string; metrics: string[] }[] }>('events.get_task_metrics', { tasks: [taskId], event_type: 'training_debug_image' });
      if (cancelled) return;
      const metrics = res.metrics?.find((item) => item.task === taskId)?.metrics ?? [];
      setState((prev) => ({ ...prev, metrics, loaded: true }));
      const metric = metrics.includes(state.metric ?? '') ? state.metric : metrics[0];
      if (metric !== undefined) {
        const images = await fetchImages(metric, 'refresh');
        if (!cancelled) setState((prev) => ({ ...prev, metric, iterations: images.iterations, scrollId: images.scrollId, beginning: false, now: true }));
      }
    })();
    return () => { cancelled = true; };
  }, [taskId, tick]); // eslint-disable-line react-hooks/exhaustive-deps

  const go = async (mode: 'refresh' | 'older' | 'newer', metric = state.metric) => {
    if (bound && metric === state.metric) {
      await Promise.all(Object.values(registry.current).map((fn) => fn(mode)));
      return;
    }
    await runGo(mode, metric);
  };

  const runGo = async (mode: 'refresh' | 'older' | 'newer', metric = state.metric) => {
    const images = await fetchImages(metric, mode, state.scrollId);
    if (images.iterations.length === 0) {
      setState((prev) => ({ ...prev, beginning: mode === 'older' ? true : prev.beginning, now: mode === 'newer' ? true : prev.now }));
      return;
    }
    setState((prev) => ({
      ...prev, metric, iterations: images.iterations, scrollId: images.scrollId,
      beginning: false, now: mode === 'refresh' ? true : mode === 'newer' ? false : false,
    }));
  };

  registry.current[taskId] = (mode) => runGo(mode);
  useEffect(() => () => { delete registry.current[taskId]; }, [taskId, registry]);

  const flat = useMemo(() => state.iterations.flatMap((iteration) => iteration.events), [state.iterations]);
  const hasMetrics = state.metrics.length > 0;
  const iterLabels = state.iterations.length ? [state.iterations.at(-1)?.iter, state.iterations[0]?.iter] : [];

  return (
    <div className={`single-debug-images-container${last ? '' : ' separator'}`}>
      {multi ? <header>{task ? <GeneralData task={task} /> : null}</header> : null}
      <div className={`navigator-container${bound ? ' active' : ''}${first ? ' first' : ''}${last ? ' last' : ''}`}>
        <div className={`connector-icon-container pointer${bound ? ' active' : ''}${last ? ' hidden' : ''}`} title="Sync browsing" onClick={onToggleBound} data-id="syncBrowsing">
          <Icon name={bound ? 'connect' : 'disconnect'} />
        </div>
        {hasMetrics ? (
          <div className="metric-bar">
            <label>Metric:</label>
            <Dropdown
              className="metric-select"
              value={state.metric ?? ALL_IMAGES}
              options={[ALL_IMAGES, ...state.metrics].map((metric) => ({ value: metric, label: metric }))}
              trigger={<span className="ellipsis">{state.metric ?? ALL_IMAGES}</span>}
              onChange={(metric) => { setState((prev) => ({ ...prev, metric })); void go('refresh', metric); }}
            />
            <label>Iterations:</label>
            <div className={`al-icon al-ico-next-batch${state.beginning ? ' disabled' : ''}`} title="Older images" onClick={() => void go('older')} data-id="OlderImages" />
            <b className="text-right">{iterLabels[0]}</b>
            <div className="al-icon al-ico-between" />
            <b>{iterLabels[1]}</b>
            <div className={`al-icon al-ico-prev-batch${state.now ? ' disabled' : ''}`} title="Newer images" onClick={() => void go('newer')} data-id="NewerImages" />
            <div className={`al-icon al-ico-back-to-top${state.now ? ' disabled' : ''}`} title="Newest samples" onClick={() => void go('refresh')} data-id="NewestSamples" />
          </div>
        ) : null}
      </div>
      {state.loaded && !hasMetrics ? (
        <div className="no-images cmp-no-output"><Icon name="debug-samples" className="xxl" /><h4>NO DEBUG SAMPLES</h4></div>
      ) : null}
      {state.iterations.map((iteration, index) => {
        const expanded = open[iteration.iter] ?? index === 0;
        return (
          <div key={iteration.iter} className="images-section">
            <div className="debug-header" onClick={() => setOpen((prev) => ({ ...prev, [iteration.iter]: !expanded }))} data-id="debugHeader">
              <Icon name="ico-chevron-down" className={expanded ? 'rotate-180' : ''} />
              <span className="title">{iteration.iter}</span>
            </div>
            {expanded ? (
              <div className="grid">
                {iteration.events.map((sample) => (
                  <Snippet key={`${sample.key ?? sample.url}-${sample.variant}`} sample={sample} onClick={() => setViewer(flat.indexOf(sample))} />
                ))}
              </div>
            ) : null}
          </div>
        );
      })}
      {viewer !== null ? <Lightbox samples={flat} index={viewer} onIndex={setViewer} onClose={() => setViewer(null)} /> : null}
    </div>
  );
}

export default function DebugImagesView() {
  const { ids, tick } = useCompare();
  const [bound, setBound] = useState(false);
  const registry = useRef<Record<string, (mode: 'refresh' | 'older' | 'newer') => Promise<void>>>({});
  const shown = ids.slice(0, LIMITED_VIEW_LIMIT);
  const tasks = useMetricTasks(shown, tick, ['id', 'name', 'type', 'status', 'last_update', 'project.name', 'tags', 'published', 'last_iteration'], 'debug-tasks');
  return (
    <div className="cmp-debug-images">
      <div className="images-container">
        {shown.map((id, index) => (
          <TaskColumn key={id} taskId={id} task={tasks.data?.find((item) => item.id === id)} registry={registry} multi={shown.length > 1} first={index === 0} last={index === shown.length - 1} bound={bound} onToggleBound={() => setBound((state) => !state)} tick={tick} />
        ))}
        {ids.length > LIMITED_VIEW_LIMIT ? (
          <div className="limit-message-container"><div className="limit-message"><Icon name="info-circle" className="mb-2" />Only the first {LIMITED_VIEW_LIMIT} tasks are available for this view...</div></div>
        ) : null}
      </div>
    </div>
  );
}
