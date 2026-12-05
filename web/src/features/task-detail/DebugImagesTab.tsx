import { useEffect, useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import { api } from '../../lib/api';
import { Icon } from './widgets';
import type { TaskFull } from './api';

type DebugEvent = { task: string; iter: number; metric: string; variant: string; url: string; timestamp: number; key?: string };
type Iteration = { iter: number; events: DebugEvent[] };
type Page = { metrics: { task: string; metric?: string; iterations: Iteration[] }[]; scroll_id?: string };

const ALL = 'All metrics';
const ITERS = 5;

function Viewer({ items, index, onClose, onIndex }: { items: DebugEvent[]; index: number; onClose: () => void; onIndex: (index: number) => void }) {
  const item = items[index];
  useEffect(() => {
    const onKey = (event: KeyboardEvent) => {
      if (event.key === 'Escape') onClose();
      if (event.key === 'ArrowLeft' && index > 0) onIndex(index - 1);
      if (event.key === 'ArrowRight' && index < items.length - 1) onIndex(index + 1);
    };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  }, [index, items.length, onClose, onIndex]);
  if (!item) return null;
  return (
    <div className="td-viewer" onMouseDown={(event) => { if (event.target === event.currentTarget) onClose(); }}>
      <header className="td-viewer__header">
        <div className="td-viewer__title">{item.metric} / {item.variant}</div>
        <span>Iteration {item.iter}</span>
        <a className="td-icon-btn" href={item.url} target="_blank" rel="noreferrer" title="Open in new tab"><Icon name="link-arrow" /></a>
        <button type="button" className="td-icon-btn" onClick={onClose} aria-label="Close"><Icon name="dialog-x" /></button>
      </header>
      <div className="td-viewer__body">
        <button type="button" className="td-icon-btn td-viewer__nav" disabled={index === 0} onClick={() => onIndex(index - 1)} aria-label="Previous"><Icon name="previous" /></button>
        <img src={item.url} alt={`${item.metric} ${item.variant}`} />
        <button type="button" className="td-icon-btn td-viewer__nav" disabled={index === items.length - 1} onClick={() => onIndex(index + 1)} aria-label="Next"><Icon name="next" /></button>
      </div>
      <footer className="td-viewer__footer">{index + 1} / {items.length}</footer>
    </div>
  );
}

export function DebugImagesTab({ task, refreshKey }: { task: TaskFull; refreshKey: number }) {
  const [metric, setMetric] = useState<string>('');
  const [scrollId, setScrollId] = useState<string | undefined>();
  const [direction, setDirection] = useState<'newest' | 'older' | 'newer'>('newest');
  const [collapsed, setCollapsed] = useState<Set<number>>(new Set());
  const [viewer, setViewer] = useState<number | null>(null);
  const [broken, setBroken] = useState<Set<string>>(new Set());

  const metricsQuery = useQuery({
    queryKey: ['task-debug-metrics', task.id, refreshKey],
    queryFn: async () => {
      const res = await api<{ metrics: { task: string; metrics: (string | { metric: string })[] }[] }>('events.get_task_metrics', { tasks: [task.id], event_type: 'training_debug_image' });
      return (res.metrics?.[0]?.metrics ?? []).map((m) => (typeof m === 'string' ? m : m.metric)).sort((a, b) => a.localeCompare(b));
    },
  });
  const metrics = metricsQuery.data ?? [];
  const selected = metric && metrics.includes(metric) ? metric : metrics[0] ?? '';

  const query = useQuery({
    queryKey: ['task-debug-images', task.id, selected, scrollId, direction, refreshKey],
    enabled: metricsQuery.isSuccess && metrics.length > 0,
    queryFn: async () => {
      const metricFilter = selected && selected !== ALL ? { metric: selected } : {};
      return api<Page>('events.debug_images', {
        metrics: [{ task: task.id, ...metricFilter }],
        iters: ITERS,
        ...(scrollId && direction !== 'newest' ? { scroll_id: scrollId, navigate_earlier: direction === 'older' } : {}),
      });
    },
  });

  const iterations = (query.data?.metrics ?? []).flatMap((m) => m.iterations ?? []).sort((a, b) => b.iter - a.iter);
  const flat = iterations.flatMap((it) => it.events);
  const newest = iterations[0]?.iter;
  const oldest = iterations[iterations.length - 1]?.iter;
  const nextScroll = query.data?.scroll_id;

  const go = (dir: 'newest' | 'older' | 'newer') => { setDirection(dir); if (dir === 'newest') setScrollId(undefined); else setScrollId(nextScroll); };

  if (metricsQuery.isLoading) return <div className="td-loading">Loading…</div>;
  if (!metrics.length) return <div className="td-no-output"><Icon name="debug-samples" className="td-xxl" /><h4>NO DEBUG SAMPLES</h4></div>;

  return (
    <div className="td-debug">
      <div className="td-debug__bar" data-id="metricBar">
        <label>Metric:</label>
        <select className="td-select" value={selected} onChange={(event) => { setMetric(event.target.value); setScrollId(undefined); setDirection('newest'); }} data-id="metricDropdownButton">
          <option value={ALL}>{ALL}</option>
          {metrics.map((m) => <option key={m} value={m}>{m}</option>)}
        </select>
        <label>Iterations:</label>
        <button type="button" className="td-icon-btn td-icon-btn--sm" title="Older images" data-id="OlderImages" onClick={() => go('older')}><Icon name="next-batch" /></button>
        <b>{oldest ?? ''}</b>
        <Icon name="between" />
        <b>{newest ?? ''}</b>
        <button type="button" className="td-icon-btn td-icon-btn--sm" title="Newer images" data-id="NewerImages" onClick={() => go('newer')}><Icon name="prev-batch" /></button>
        <button type="button" className="td-icon-btn td-icon-btn--sm" title="Newest samples" data-id="NewestSamples" onClick={() => go('newest')}><Icon name="back-to-top" /></button>
      </div>
      {query.isLoading ? <div className="td-loading">Loading…</div> : null}
      {iterations.map((iteration) => {
        const isCollapsed = collapsed.has(iteration.iter);
        return (
          <section className="td-debug__iteration" key={iteration.iter}>
            <button type="button" className="td-debug__iter-header" onClick={() => setCollapsed((current) => {
              const next = new Set(current);
              if (next.has(iteration.iter)) next.delete(iteration.iter); else next.add(iteration.iter);
              return next;
            })}>
              <Icon name="ico-chevron-up" className={isCollapsed ? 'is-collapsed' : ''} />
              <b>{iteration.iter}</b>
            </button>
            {!isCollapsed ? (
              <div className="td-debug__grid">
                {iteration.events.map((event) => {
                  const index = flat.indexOf(event);
                  const label = selected === ALL ? `${event.metric} - ${event.variant}` : event.variant;
                  return (
                    <button type="button" key={`${event.metric}/${event.variant}/${event.iter}`} className="td-debug__card" onClick={() => setViewer(index)} title={label}>
                      {broken.has(event.url) ? <span className="td-debug__broken"><Icon name="broken-file" /></span> : (
                        <img src={event.url} alt={label} loading="lazy" onError={() => setBroken((current) => new Set(current).add(event.url))} />
                      )}
                      <span className="td-debug__caption">{label}</span>
                    </button>
                  );
                })}
              </div>
            ) : null}
          </section>
        );
      })}
      {viewer !== null ? <Viewer items={flat} index={viewer} onClose={() => setViewer(null)} onIndex={setViewer} /> : null}
    </div>
  );
}
