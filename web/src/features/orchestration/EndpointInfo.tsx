import { useCallback, useEffect, useRef, useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import { api } from '../../lib/api';
import { CopyButton, SelectBox } from './common';
import { LineChart } from './LineChart';
import { fetchEndpointDetails, type Endpoint, type EndpointDetails, type HistoryResponse, type HistorySeries } from './servingModel';
import type { Topic } from './stats';
import { formatDuration, formatNumber, timeFrameOptions } from './utils';

const REFRESH_INTERVAL = 45000;
const NA = 'N/A';

const CHARTS: { label: string; value: string }[] = [
  { label: 'NUMBER OF REQUESTS', value: 'requests' },
  { label: 'REQUESTS PER MINUTE', value: 'requests_min' },
  { label: 'AVERAGE LATENCY (ms)', value: 'latency_ms' },
  { label: 'CPU COUNT', value: 'cpu_count' },
  { label: 'GPU COUNT', value: 'gpu_count' },
  { label: 'AVERAGE CPU LOAD (%)', value: 'cpu_util' },
  { label: 'AVERAGE GPU UTILIZATION (%)', value: 'gpu_util' },
  { label: 'MEMORY USAGE (GB)', value: 'ram_total' },
  { label: 'MEMORY FREE (GB)', value: 'ram_free' },
  { label: 'GPU MEMORY USAGE (GB)', value: 'gpu_ram_total' },
  { label: 'GPU MEMORY FREE (GB)', value: 'gpu_ram_free' },
  { label: 'NETWORK THROUGHPUT RX (MBps)', value: 'network_rx' },
  { label: 'NETWORK THROUGHPUT TX (MBps)', value: 'network_tx' },
];
const PRESET_COLORS = ['#a4a1fb', '#ff8a15', '#1da9ff', '#a5dcff', '#3f3f3f', '#464b37', '#848871', '#52489f', '#4c7273', '#ffd4a8', '#e53935', '#43a047', '#8e24aa'];
const MEAN_METRICS = ['cpu_util', 'gpu_util', 'latency_ms'];

const toTopic = (series: HistorySeries | undefined, index: number, forceTitle?: string): Topic | null => {
  if (!series) return null;
  const name = forceTitle ?? series.title ?? '';
  return {
    topic: index,
    topicName: name,
    topicID: name,
    dates: (series.dates ?? []).map((date, i) => ({ originalDate: date, date: new Date(date).toISOString(), value: series.values?.[i] ?? 0 })),
  };
};

function ServingChart({ label, metric, url, timeFrame, legends }: { label: string; metric: string; url: string; timeFrame: string; legends: React.MutableRefObject<string[]> }) {
  const [data, setData] = useState<Topic[] | null>(null);
  const dataRef = useRef<Topic[] | null>(null);

  const load = useCallback(async (refresh: boolean, signal: { cancelled: boolean }) => {
    const now = Math.floor(Date.now() / 1000);
    const range = parseInt(timeFrame, 10);
    const granularity = Math.max(Math.floor((range / (window.innerWidth || 1000)) * 2), 10);
    const current = dataRef.current;
    const first = current?.find((topic) => topic.dates.length > 0)?.dates.at(-1)?.originalDate;
    const doRefresh = refresh && !!current && first !== undefined;
    const from = doRefresh ? first / 1000 + granularity : now - range;
    try {
      const res = await api<HistoryResponse>('serving.get_endpoint_metrics_history', { endpoint_url: url, metric_type: metric, from_date: from, to_date: now, interval: granularity });
      if (signal.cancelled) return;
      const title = MEAN_METRICS.includes(metric) ? 'Mean' : 'Total';
      const instances = res.instances ?? {};
      const totalOnly = metric === 'cpu_count' || metric === 'gpu_count';
      const fetched = [
        ...(totalOnly || Object.keys(instances).length > 1 ? [toTopic(res.total, 0, title)] : []),
        ...(totalOnly ? [] : Object.keys(instances).map((key, index) => toTopic(instances[key], index + 1))),
      ].filter((topic) => topic !== null);
      const merge = (base: Topic[]): Topic[] => {
        if (!(doRefresh && current)) return base;
        const rangeStart = (now - range) * 1000;
        const oldTopics = current.filter((topic) => !base.some((t) => t.topicID === topic.topicID));
        return base.map((topic) => ({
          ...topic,
          dates: [...(current.find((t) => t.topicName === topic.topicName)?.dates.filter((d) => (d.originalDate ?? 0) > rangeStart) ?? []), ...topic.dates].sort((a, b) => (a.originalDate ?? 0) - (b.originalDate ?? 0)),
        })).concat(oldTopics);
      };
      const result = merge(fetched);
      legends.current = [...legends.current, ...result.map((topic) => topic.topicName).filter((name, index, all) => !legends.current.includes(name) && all.indexOf(name) === index)];
      dataRef.current = result;
      setData(result);
    } catch {
      if (signal.cancelled) return;
      if (!refresh) { dataRef.current = []; setData([]); }
    }
  }, [timeFrame, url, metric, legends]);

  useEffect(() => {
    const signal = { cancelled: false };
    dataRef.current = null;
    setData(null);
    void load(false, signal);
    const timer = window.setInterval(() => void load(true, signal), REFRESH_INTERVAL);
    return () => { signal.cancelled = true; window.clearInterval(timer); };
  }, [load]);

  // legends is a shared ref filled while loading, so the colors are read on every render.
  const colors = (data ?? []).map((topic) => PRESET_COLORS[Math.max(0, legends.current.indexOf(topic.topicName)) % PRESET_COLORS.length]);
  return (
    <section className="orch-stats serving-stats" aria-label={label}>
      <div className="orch-stats__header"><div className="orch-stats__title primary">{label}</div></div>
      <div className="orch-stats__chart"><LineChart range={parseInt(timeFrame, 10)} data={data} colors={colors} loading={data === null} yTickFormatter={(v) => String(Number(v.toFixed(3)))} /></div>
    </section>
  );
}

function LazyChart(props: React.ComponentProps<typeof ServingChart>) {
  const ref = useRef<HTMLDivElement>(null);
  const [visible, setVisible] = useState(false);
  useEffect(() => {
    const node = ref.current;
    if (!node) return undefined;
    const observer = new window.IntersectionObserver((entries) => { if (entries.some((e) => e.isIntersecting)) setVisible(true); });
    observer.observe(node);
    return () => observer.disconnect();
  }, []);
  return <div ref={ref} className={`chart-slot ${props.label}`} data-chart={props.metric}>{visible ? <ServingChart {...props} /> : <div className="chart-placeholder" />}</div>;
}

function Monitor({ url }: { url: string }) {
  const [timeFrame, setTimeFrame] = useState(String(3 * 3600));
  const [drawer, setDrawer] = useState(false);
  const [hidden, setHidden] = useState<string[]>([]);
  const [term, setTerm] = useState('');
  const legends = useRef<string[]>([]);
  const container = useRef<HTMLDivElement>(null);
  useEffect(() => { legends.current = []; }, [url]);
  const shown = CHARTS.filter((chart) => !hidden.includes(chart.label));
  const scrollTo = (label: string) => {
    const element = container.current?.querySelector<HTMLElement>(`[data-chart="${CHARTS.find((c) => c.label === label)?.value}"]`);
    container.current?.scrollTo({ top: element ? element.offsetTop - 60 : 0, behavior: 'smooth' });
  };
  return (
    <div className="serving-monitor">
      {drawer ? (
        <aside className="serving-monitor__drawer">
          <button type="button" className="orch-icon-btn close" aria-label="Close graph list" onClick={() => setDrawer(false)}><span className="al-icon al-ico-dialog-x" /></button>
          <input className="orch-drawer-search" placeholder="Search" aria-label="Search graphs" value={term} onChange={(event) => setTerm(event.target.value)} />
          <div className="orch-filter__options">
            {CHARTS.filter((c) => c.label.toLowerCase().includes(term.toLowerCase())).map((chart) => (
              <label key={chart.value}>
                <input type="checkbox" checked={!hidden.includes(chart.label)} onChange={(event) => setHidden((h) => (event.target.checked ? h.filter((x) => x !== chart.label) : [...h, chart.label]))} />
                <span className="ellipsis orch-pointer" onClick={() => scrollTo(chart.label)}>{chart.label}</span>
              </label>
            ))}
          </div>
        </aside>
      ) : null}
      <div className="serving-monitor__main">
        <div className="serving-monitor__header">
          <button type="button" className="orch-flat-icon" aria-label="Toggle Graphs" title="Toggle Graphs" onClick={() => setDrawer((v) => !v)}><span className="al-icon al-ico-eye-outline" /></button>
          <SelectBox className="time-selector" label="Time frame" value={timeFrame} options={timeFrameOptions} onChange={setTimeFrame} />
        </div>
        <div className="serving-monitor__charts" ref={container}>
          {shown.map((chart) => <LazyChart key={`${url}-${chart.value}`} label={chart.label} metric={chart.value} url={url} timeFrame={timeFrame} legends={legends} />)}
        </div>
      </div>
    </div>
  );
}

function General({ endpoint }: { endpoint: EndpointDetails }) {
  const links = useQuery({
    queryKey: ['orch-instance-links', endpoint.url, endpoint.instances?.map((i) => i.id).join(',')],
    queryFn: async () => Promise.all(endpoint.instances.map(async (instance) => {
      const refs = instance.reference ?? [];
      const instanceRef = refs.find((r) => r.type === 'app_instance');
      const modelRef = refs.find((r) => r.type === 'model');
      const taskRef = refs.find((r) => r.type === 'task');
      const urlRef = refs.find((r) => r.type === 'url');
      try {
        if (instanceRef) {
          const res = await api<{ tasks: { name: string; application?: { app_id?: { id?: string } } }[] }>('tasks.get_all_ex', { id: [instanceRef.value], only_fields: ['application.app_id', 'name'] });
          return { name: res.tasks[0].name, link: `/applications/${res.tasks[0].application?.app_id?.id}/info;experimentId=${instanceRef.value}?instancesFilter=All` };
        }
        if (modelRef && endpoint.model_source === 'ClearML') {
          const res = await api<{ models: { name: string; project?: { id?: string } }[] }>('models.get_all_ex', { id: [modelRef.value], only_fields: ['project', 'name'] });
          return { name: res.models[0].name, link: `/projects/${res.models[0].project?.id ?? '*'}/models/${modelRef.value}/general` };
        }
        if (taskRef) {
          const res = await api<{ tasks: { name: string; project?: { id?: string } }[] }>('tasks.get_all_ex', { id: [taskRef.value], only_fields: ['project', 'name'] });
          return { name: res.tasks[0].name, link: `/projects/${res.tasks[0].project?.id ?? '*'}/tasks/${taskRef.value}` };
        }
      } catch {
        return null;
      }
      return urlRef ? { name: urlRef.value, link: urlRef.value } : null;
    })),
  });
  const modelUrl = endpoint.instances?.[0]?.reference?.find((ref) => ref.type === 'url');
  const kpis: { label: string; value: string; href?: string }[] = [
    { label: 'ENDPOINT NAME', value: endpoint.endpoint || NA },
    { label: 'ENDPOINT URL', value: endpoint.url || NA, href: '' },
    { label: 'MODEL NAME', value: endpoint.model || NA, href: modelUrl?.value },
    { label: 'UPTIME', value: endpoint.uptime_sec ? formatDuration(endpoint.uptime_sec) : NA },
    { label: 'PREPROCESS ARTIFACT', value: endpoint.preprocess_artifact || NA },
    { label: 'INPUT TYPE', value: endpoint.input_type || NA },
    { label: 'INPUT SIZE', value: endpoint.input_size ? `${Number((endpoint.input_size / 1024).toFixed(2))} KB` : NA },
  ];
  return (
    <div className="serving-general">
      {kpis.map((kpi) => (
        <div key={kpi.label} className="orch-labeled-row">
          <div className="orch-labeled-row__label">{kpi.label}</div>
          <div className="orch-labeled-row__value info-value">
            {kpi.href === undefined ? <span>{kpi.value}</span> : kpi.href && kpi.value ? (
              <><a href={kpi.href} className="link" target="_blank" rel="noreferrer">{kpi.value}</a><span className="copy"><CopyButton text={kpi.href} label="Copy" /></span></>
            ) : kpi.label === 'ENDPOINT URL' ? (
              <><span>{kpi.value}</span><span className="copy"><CopyButton text={endpoint.url ?? ''} label="Copy" /></span></>
            ) : <span>{NA}</span>}
          </div>
        </div>
      ))}
      <div className="mid-title">MODEL INSTANCES LIST</div>
      <div className="orch-table instances-table">
        <table>
          <thead>
            <tr>{['INSTANCE ID', 'UPTIME', '# REQUESTS', 'REQUESTS/MIN', 'CPU COUNT', 'GPU COUNT', 'LATENCY'].map((h, i) => <th key={h} className={i === 0 ? 'first' : undefined}><div className="orch-sort"><span className="orch-sort__label">{h}</span></div></th>)}</tr>
          </thead>
          <tbody>
            {endpoint.instances.map((instance, index) => {
              const link = links.data?.[index];
              return (
                <tr key={instance.id}>
                  <td className="first">{link ? <a className="ellipsis" href={link.link} title={link.name}>{link.name}</a> : <span className="ellipsis" title={instance.id}>{instance.id}</span>}</td>
                  <td><span className="ellipsis">{formatDuration(instance.uptime_sec)}</span></td>
                  <td><span className="ellipsis">{formatNumber(instance.requests)}</span></td>
                  <td><span className="ellipsis">{formatNumber(instance.requests_min)}</span></td>
                  <td><span className="ellipsis">{instance.cpu_count}</span></td>
                  <td><span className="ellipsis">{instance.gpu_count}</span></td>
                  <td><span className="ellipsis">{instance.latency_ms}ms</span></td>
                </tr>
              );
            })}
          </tbody>
        </table>
      </div>
    </div>
  );
}

/** Model endpoint detail panel with general info and monitor charts. */
export function EndpointInfo({ endpoint, subTab, onTab, onClose, missing }: { endpoint: Endpoint | null; subTab: 'general' | 'monitor'; onTab: (tab: 'general' | 'monitor') => void; onClose: () => void; missing?: boolean }) {
  const details = useQuery({
    queryKey: ['orch-endpoint-details', endpoint?.url],
    queryFn: () => fetchEndpointDetails(endpoint?.url ?? ''),
    enabled: !!endpoint?.url,
    refetchInterval: REFRESH_INTERVAL,
  });
  return (
    <div className="orch-info serving-info">
      <div className="serving-info__header">
        <div className="orch-info__tabs" role="tablist">
          <button type="button" role="tab" aria-selected={subTab === 'general'} className={subTab === 'general' ? 'active' : ''} onClick={() => onTab('general')}>DETAILS</button>
          <button type="button" role="tab" aria-selected={subTab === 'monitor'} className={subTab === 'monitor' ? 'active' : ''} onClick={() => onTab('monitor')}>MONITOR</button>
        </div>
        <button type="button" className="orch-info__close" aria-label="Close" onClick={onClose}><span className="al-icon al-ico-dialog-x" /></button>
      </div>
      <div className="serving-info__body">
        {missing ? <div className="orch-info__empty">Endpoint not found</div> : !endpoint ? null : subTab === 'monitor' ? <Monitor url={endpoint.url ?? ''} /> : details.data ? <General endpoint={details.data} /> : null}
      </div>
    </div>
  );
}
