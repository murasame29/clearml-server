import { useEffect, useMemo, useRef, useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import { useParams } from 'react-router-dom';
import Plotly from 'plotly.js-dist-min';
import { api } from '../../lib/api';
import './workloads.css';

// Port of webapp-common/project-workloads (organization.get_project_workloads).
type Series = { id?: string | null; name: string | null; dates: number[]; duration: number[] };
type Total = { id?: string | null; name: string | null; duration: number };
type Workloads = { series?: Series[]; total?: Total[] };
type Response = { queues?: Workloads; projects?: Workloads; users?: Workloads };

const DAY = 24 * 3600;
const periods = [
  { label: '1 Week', seconds: 7 * DAY },
  { label: '1 Month', seconds: 30 * DAY },
  { label: '3 Months', seconds: 90 * DAY },
  { label: '6 Months', seconds: 180 * DAY },
];

const palette = ['#5a9bd5', '#ed7d31', '#a5a5a5', '#ffc000', '#4472c4', '#70ad47', '#9e480e', '#636363', '#997300', '#264478'];

function colorFor(name: string): string {
  const hash = [...name].reduce((acc, char) => (acc * 31 + char.charCodeAt(0)) | 0, 0);
  return palette[Math.abs(hash) % palette.length];
}

function label(name: string | null, local: boolean): string {
  return name === null ? (local ? 'Local Runs' : 'Unknown') : name;
}

function startDate(seconds: number): Date {
  const start = new Date(Date.now() - seconds * 1000 + DAY * 1000);
  start.setHours(0, 0, 0, 0);
  return start;
}

function WorkloadGraph({ title, data, local }: { title: string; data?: Workloads; local: boolean }) {
  const lineRef = useRef<HTMLDivElement>(null);
  const donutRef = useRef<HTMLDivElement>(null);
  useEffect(() => {
    const line = lineRef.current;
    const donut = donutRef.current;
    if (!line || !donut) return undefined;
    const series = data?.series ?? [];
    void Plotly.react(line, series.map((item) => {
      const name = label(item.name, local);
      return {
        type: 'scatter', mode: 'lines', name, line: { color: colorFor(name) },
        x: item.dates.map((date) => new Date(date * 1000)), y: item.duration.map((value) => value / 3600),
      };
    }), {
      margin: { l: 56, r: 16, t: 16, b: 40 }, showlegend: false, paper_bgcolor: 'transparent', plot_bgcolor: 'transparent',
      yaxis: { title: { text: 'hours' }, rangemode: 'tozero' }, xaxis: { type: 'date' },
    }, { displaylogo: false, responsive: true });
    const totals = data?.total ?? [];
    void Plotly.react(donut, [{
      type: 'pie', hole: 0.6, sort: false, textinfo: 'none',
      labels: totals.map((item) => label(item.name, local)),
      values: totals.map((item) => +(item.duration / 3600).toFixed(3)),
      marker: { colors: totals.map((item) => colorFor(label(item.name, local))) },
      hovertemplate: '%{label}: %{value} hours<extra></extra>',
    }], {
      margin: { l: 8, r: 8, t: 16, b: 16 }, paper_bgcolor: 'transparent', showlegend: true,
      legend: { orientation: 'v', x: 1, y: 0.5 },
    }, { displaylogo: false, responsive: true });
    return () => { Plotly.purge(line); Plotly.purge(donut); };
  }, [data, local]);
  return (
    <section className="wl-graph">
      <div className="wl-graph__header">{title}</div>
      <div className="wl-graph__body">
        <div className="wl-graph__line" ref={lineRef} />
        <div className="wl-graph__donut" ref={donutRef} />
      </div>
    </section>
  );
}

/** Project workloads page. */
export function WorkloadsPage() {
  const { projectId = '' } = useParams<{ projectId: string }>();
  const [local, setLocal] = useState(false);
  const [period, setPeriod] = useState(periods[0].seconds);
  const range = useMemo(() => ({ from: startDate(period).toISOString(), to: new Date().toISOString() }), [period]);
  const workloads = useQuery({
    queryKey: ['project-workloads', projectId, local, range.from],
    enabled: Boolean(projectId) && projectId !== '*',
    queryFn: () => api<Response>('organization.get_project_workloads', {
      projects: [projectId], include_development: local, from_date: range.from, to_date: range.to, usage_fields: ['duration'],
    }),
  });
  const data = workloads.data;
  const empty = !data || [data.queues, data.projects, data.users].every((item) => !(item?.total?.length));

  return (
    <div className="wl-page">
      <header className="wl-header">
        <label className="switch">
          <input type="checkbox" checked={local} onChange={(event) => setLocal(event.target.checked)} />
          <span className="switch__track" />
          <span className="switch__label">Include Local Runs</span>
        </label>
        <span className="wl-divider" />
        <select className="select wl-period" aria-label="Time period" value={period} onChange={(event) => setPeriod(Number(event.target.value))}>
          {periods.map((item) => <option key={item.seconds} value={item.seconds}>{item.label}</option>)}
        </select>
      </header>
      {workloads.isLoading ? <div className="loading"><div className="spinner" /></div> : null}
      {workloads.error ? <div className="error-banner" role="alert">{String(workloads.error)}</div> : null}
      {!workloads.isLoading && empty ? (
        <div className="wl-empty">
          <span className="al-icon al-ico-no-data-graph xxl" />
          <div className="wl-empty__title">No information available for the selected period</div>
          <div className="wl-empty__sub">Run additional workloads to see resource utilization</div>
        </div>
      ) : null}
      {!empty && data ? (
        <div className="wl-graphs">
          <WorkloadGraph title="Resource Breakdown" data={data.queues} local={local} />
          <WorkloadGraph title="Project Distribution" data={data.projects} local={local} />
          <WorkloadGraph title="User Activity" data={data.users} local={local} />
        </div>
      ) : null}
    </div>
  );
}
