import { useCallback, useEffect, useEffectEvent, useMemo, useRef, useState } from 'react';
import { api } from '../../lib/api';
import { GeneralData } from './CardList';
import { useCompare } from './context';
import { LIMITED_VIEW_LIMIT, useMetricTasks, type DebugSample, type MetricTask } from './data';
import { Dropdown, Icon } from './parts';
import { DebugSampleViewer } from '../graphs/DebugSampleViewer';
import { DebugSnippet } from '../graphs/DebugSnippet';
import { copyEmbedCode } from '../graphs/embed';
import type { DebugSampleRef } from '../graphs/debugMedia';
import { fireAndForget } from '../../lib/async';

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

  const loadMetrics = useEffectEvent(async (scope: { cancelled: boolean }) => {
      const res = await api<{ metrics: { task: string; metrics: string[] }[] }>('events.get_task_metrics', { tasks: [taskId], event_type: 'training_debug_image' });
      if (scope.cancelled) return;
      const metrics = res.metrics?.find((item) => item.task === taskId)?.metrics ?? [];
      setState((prev) => ({ ...prev, metrics, loaded: true }));
      const metric = metrics.includes(state.metric ?? '') ? state.metric : metrics[0];
      if (metric !== undefined) {
        const images = await fetchImages(metric, 'refresh');
        if (!scope.cancelled) setState((prev) => ({ ...prev, metric, iterations: images.iterations, scrollId: images.scrollId, beginning: false, now: true }));
      }
  });
  useEffect(() => {
    const scope = { cancelled: false };
    fireAndForget(() => loadMetrics(scope));
    return () => { scope.cancelled = true; };
  }, [taskId, tick]);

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

  const embed = (sample: DebugSampleRef) => { void copyEmbedCode({ type: 'sample', objects: [taskId], objectType: 'task', metrics: [sample.metric], variants: [sample.variant] }); };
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
                  <DebugSnippet key={`${sample.key ?? sample.url}-${sample.variant}`} sample={{ ...sample, task: sample.task ?? taskId }} onClick={() => setViewer(flat.indexOf(sample))} onEmbed={embed} />
                ))}
              </div>
            ) : null}
          </div>
        );
      })}
      {viewer !== null && flat[viewer] ? <DebugSampleViewer sample={{ ...flat[viewer], task: flat[viewer].task ?? taskId }} isAllMetrics={state.metric === ALL_IMAGES} onEmbed={embed} onClose={() => setViewer(null)} /> : null}
    </div>
  );
}

/** Debug image comparison per iteration. */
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
