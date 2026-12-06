import { useCallback, useEffect, useRef, useState } from 'react';
import { api } from '../../lib/api';
import { LineChart } from './LineChart';
import { SelectBox } from './common';
import { addStats, getLastTimestamp, WORKER_STATS_PARAM_INFO, type StatsEntity, type Topic } from './stats';
import { timeFrameOptions } from './utils';

const COLORS = ['#a4a1fb', '#ff8a15', '#1da9ff', '#a5dcff', '#3f3f3f', '#464b37', '#848871', '#52489f', '#4c7273', '#ffd4a8'];

const PARAM_OPTIONS = [
  { label: 'CPU and GPU Usage', value: 'cpu_usage;gpu_usage' },
  { label: 'Memory Usage', value: 'memory_used' },
  { label: 'GPU Memory', value: 'gpu_memory_used' },
  { label: 'Network Usage', value: 'network_rx;network_tx' },
];
const Y_LABELS: Record<string, string> = { 'cpu_usage;gpu_usage': 'Usage %', memory_used: 'Bytes', gpu_memory_used: 'Bytes', 'network_rx;network_tx': 'Bytes/sec' };
const UNITS: Record<string, string> = { memory_used: 'Byte', gpu_memory_used: 'Byte', 'network_rx;network_tx': 'B/s' };

type ActivitySeries = { dates: number[]; counts: number[] };

/** Worker utilization or activity charts. */
export function WorkersStats({ workerId }: { workerId: string | null }) {
  const [timeFrame, setTimeFrame] = useState(String(3 * 3600));
  const [param, setParam] = useState('cpu_usage;gpu_usage');
  const [stats, setStats] = useState<Topic[] | null>(null);
  const [error, setError] = useState(false);
  const chartRef = useRef<HTMLDivElement>(null);
  const statsRef = useRef<Topic[] | null>(null);

  const fetchStats = useCallback(async (maxPoints: number, signal: { cancelled: boolean }) => {
    const now = Math.floor(Date.now() / 1000);
    const range = parseInt(timeFrame, 10);
    const keys = param.split(';').map((key) => ({ key }));
    const granularity = Math.max(Math.floor(range / maxPoints), workerId ? 10 : 40);
    const current = statsRef.current ? structuredClone(statsRef.current) : null;
    const span = current?.some((topic) => topic.dates.length > 1) ? now - getLastTimestamp(current) + granularity : range;
    try {
      const workerStats = async (id: string): Promise<Topic[]> => {
        const split = keys.some(({ key }) => key === 'cpu_usage' || key === 'gpu_memory_used');
        const res = await api<{ workers: StatsEntity[] }>('workers.get_stats', {
          from_date: now - span, to_date: now, worker_ids: [id], items: keys, interval: granularity, ...(split && { split_by_resource: true }),
        });
        return addStats(current, res.workers ?? [], maxPoints, keys, 'worker', WORKER_STATS_PARAM_INFO);
      };
      const activityStats = async (): Promise<Topic[]> => {
        const res = await api<{ total: ActivitySeries; active: ActivitySeries }>('workers.get_activity_report', { from_date: now - span, to_date: now, interval: granularity });
        const entity: StatsEntity = {
          activity: '',
          metrics: [
            { metric: 'total', dates: res.total.dates, stats: [{ aggregation: 'count', values: res.total.counts }] },
            { metric: 'active', dates: res.active.dates, stats: [{ aggregation: 'count', values: res.active.counts }] },
          ],
        };
        return addStats(current, [entity], maxPoints, [{ key: 'active' }, { key: 'total' }], 'activity', {
          total: { title: 'Total Workers', multiply: 1 },
          active: { title: 'Active Workers', multiply: 1 },
        });
      };
      const next = workerId ? await workerStats(workerId) : await activityStats();
      if (signal.cancelled) return;
      statsRef.current = next;
      setStats(next);
      setError(false);
    } catch {
      if (signal.cancelled) return;
      statsRef.current = [];
      setStats([]);
      setError(true);
    }
  }, [timeFrame, param, workerId]);

  useEffect(() => {
    const signal = { cancelled: false };
    statsRef.current = null;
    setStats(null);
    const width = chartRef.current?.clientWidth || 1000;
    const maxPoints = Math.min(0.8 * width, 1000);
    const range = parseInt(timeFrame, 10);
    const granularity = Math.max(Math.floor(range / maxPoints), 40);
    void fetchStats(maxPoints, signal);
    const timer = window.setInterval(() => void fetchStats(maxPoints, signal), granularity * 1000);
    return () => {
      signal.cancelled = true;
      window.clearInterval(timer);
    };
  }, [fetchStats, timeFrame]);

  const unit = workerId ? UNITS[param] : undefined;
  return (
    <section className="orch-stats workers-stats" aria-label="Workers statistics">
      <div className="orch-stats__header">
        <div className="orch-stats__left">
          {workerId ? (
            <SelectBox className="param-selector" label="Chart parameter" value={param} options={PARAM_OPTIONS} onChange={setParam} />
          ) : <div className="orch-stats__title">Workers Utilization</div>}
          {error ? <span className="al-icon al-ico-alert-outline orch-warning" title="Data temporarily not available" /> : null}
        </div>
        <SelectBox className="time-selector" label="Time frame" value={timeFrame} options={timeFrameOptions} onChange={setTimeFrame} />
      </div>
      <div ref={chartRef} className="orch-stats__chart">
        <LineChart range={parseInt(timeFrame, 10)} data={stats} colors={COLORS} unit={unit} yLabel={workerId ? Y_LABELS[param] : 'Count'} loading={stats === null} />
      </div>
    </section>
  );
}
