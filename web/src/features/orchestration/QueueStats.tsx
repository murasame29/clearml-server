import { useCallback, useEffect, useRef, useState } from 'react';
import { api } from '../../lib/api';
import { LineChart } from './LineChart';
import { SelectBox } from './common';
import { addFullRangeMarkers, addStats, removeFullRangeMarkers, type StatsEntity, type Topic } from './stats';
import { timeFrameOptions, waitTimeFormatter } from './utils';

type QueueMetrics = { dates: number[]; avg_waiting_times: number[]; queue_lengths: number[] };
type Stats = { wait: Topic[] | null; length: Topic[] | null };

export function QueueStats({ queueId, caption, refreshKey }: { queueId: string | null; caption?: string; refreshKey?: number }) {
  const [timeFrame, setTimeFrame] = useState(String(3 * 3600));
  const [stats, setStats] = useState<Stats>({ wait: null, length: null });
  const [error, setError] = useState(false);
  const waitRef = useRef<HTMLDivElement>(null);
  const statsRef = useRef<Stats>({ wait: null, length: null });

  const load = useCallback(async (maxPoints: number, signal: { cancelled: boolean }) => {
    const now = Math.floor(Date.now() / 1000);
    const range = parseInt(timeFrame, 10);
    const granularity = Math.max(Math.floor(range / maxPoints), queueId ? 10 : 40);
    try {
      const res = await api<{ queues?: QueueMetrics[] }>('queues.get_queue_metrics', {
        from_date: now - range, to_date: now, queue_ids: queueId ? [queueId] : undefined, interval: granularity,
      });
      if (signal.cancelled) return;
      let next: Stats = { wait: null, length: null };
      if (res?.queues) {
        const current: Stats = structuredClone(statsRef.current);
        if (Array.isArray(current.wait) && current.wait.some((topic) => topic.dates.length > 1)) removeFullRangeMarkers(current.wait);
        if (Array.isArray(current.length) && current.length.some((topic) => topic.dates.length > 1)) removeFullRangeMarkers(current.length);
        const metrics = res.queues[0] ?? { dates: [], avg_waiting_times: [], queue_lengths: [] };
        const waitData = [{ wait: '', metrics: [{ metric: 'queueAvgWait', dates: metrics.dates ?? [], stats: [{ aggregation: 'duration', values: metrics.avg_waiting_times ?? [] }] }] }] as StatsEntity[];
        const lenData = [{ length: '', metrics: [{ metric: 'queueLen', dates: metrics.dates ?? [], stats: [{ aggregation: 'count', values: metrics.queue_lengths ?? [] }] }] }] as StatsEntity[];
        next = {
          wait: addStats(current.wait, waitData, maxPoints, [{ key: 'queueAvgWait' }], 'wait', { queueAvgWait: { title: 'Queue Average Wait Time', multiply: 1 } }),
          length: addStats(current.length, lenData, maxPoints, [{ key: 'queueLen' }], 'length', { queueLen: { title: 'Queues Average Length', multiply: 1 } }),
        };
        if (next.wait?.some((topic) => topic.dates.length > 0)) addFullRangeMarkers(next.wait as Topic[], now - range, now);
        if (next.length?.some((topic) => topic.dates.length > 0)) addFullRangeMarkers(next.length as Topic[], now - range, now);
      }
      statsRef.current = next;
      setStats(next);
      setError(false);
    } catch {
      if (signal.cancelled) return;
      statsRef.current = { wait: [], length: [] };
      setStats({ wait: [], length: [] });
      setError(true);
    }
  }, [timeFrame, queueId]);

  useEffect(() => {
    const signal = { cancelled: false };
    statsRef.current = { wait: null, length: null };
    setStats({ wait: null, length: null });
    const maxPoints = waitRef.current?.clientWidth || 1000;
    const width = Math.min(0.8 * (waitRef.current?.clientWidth || 1000), 1000);
    const granularity = Math.max(Math.floor(parseInt(timeFrame, 10) / width), 40);
    void load(maxPoints, signal);
    const timer = window.setInterval(() => void load(maxPoints, signal), granularity * 1000);
    return () => {
      signal.cancelled = true;
      window.clearInterval(timer);
    };
  }, [load, timeFrame, refreshKey]);

  const range = parseInt(timeFrame, 10);
  const loading = !(stats.wait || stats.length);
  const warning = error ? <span className="al-icon al-ico-alert-outline orch-warning" title="Data temporarily not available" /> : null;
  return (
    <div className="orch-queue-stats">
      <section className="orch-stats" aria-label="Task wait time">
        <div className="orch-stats__header">
          <div className="orch-stats__title"><div className="ellipsis">{caption ?? 'Overall'} Task Wait Time</div>{warning}</div>
        </div>
        <div ref={waitRef} className="orch-stats__chart">
          <LineChart range={range} data={stats.wait} unit="sec" yTickFormatter={waitTimeFormatter} loading={loading} />
        </div>
      </section>
      <section className="orch-stats right" aria-label="Queued tasks">
        <div className="orch-stats__header">
          <div className="orch-stats__title"><div className="ellipsis">{caption ?? 'Overall'} Queued Tasks</div>{warning}</div>
          <SelectBox className="time-selector" label="Time frame" value={timeFrame} options={timeFrameOptions} onChange={setTimeFrame} />
        </div>
        <div className="orch-stats__chart">
          <LineChart range={range} data={stats.length} loading={loading} />
        </div>
      </section>
    </div>
  );
}
