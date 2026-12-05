import { useState } from 'react';
import { Link, useParams } from 'react-router-dom';
import { useQuery } from '@tanstack/react-query';
import { CartesianGrid, Line, LineChart, ResponsiveContainer, Tooltip, XAxis, YAxis } from 'recharts';
import { api } from '../lib/api';
import { formatDate, formatDuration, projectName, titleCase } from '../lib/format';
import { useTask } from '../hooks';
import { EmptyState, PageHeader, QueryBoundary, StatusBadge, Tabs, Tags } from '../components/ui';
import type { DebugImage, Plot, ScalarSeries } from '../lib/types';
import { routes } from '../lib/routes';

const tabs = [
  { value: 'overview', label: 'Overview' },
  { value: 'hyperparameters', label: 'Hyperparameters' },
  { value: 'configuration', label: 'Configuration' },
  { value: 'artifacts', label: 'Artifacts' },
  { value: 'models', label: 'Models' },
  { value: 'scalars', label: 'Scalars' },
  { value: 'plots', label: 'Plots' },
  { value: 'debug', label: 'Debug Samples' },
  { value: 'console', label: 'Console' },
] as const;

type TabValue = (typeof tabs)[number]['value'];

function JsonBlock({ value }: { value: unknown }) {
  return <pre className="code-block">{JSON.stringify(value ?? {}, null, 2)}</pre>;
}

function Scalars({ taskId }: { taskId: string }) {
  const query = useQuery({
    queryKey: ['scalars', taskId],
    queryFn: async (): Promise<ScalarSeries[]> => {
      const metrics = await api<{ metrics: Record<string, string[]> | { name: string; variants: string[] }[] }>(
        'events.get_scalar_metrics_and_variants',
        { task: taskId },
      );
      const metricNames = Array.isArray(metrics.metrics)
        ? metrics.metrics.map((metric) => metric.name)
        : Object.keys(metrics.metrics ?? {});
      const series: ScalarSeries[] = [];
      for (const metric of metricNames.slice(0, 12)) {
        const data = await api<{ events: { variant: string; iter?: number; value?: number; timestamp?: number }[] }>(
          'events.get_scalar_metric_data',
          { task: taskId, metric, no_scroll: true },
        );
        const variants = new Map<string, { x: number; y: number }[]>();
        for (const event of data.events ?? []) {
          const points = variants.get(event.variant) ?? [];
          points.push({ x: event.iter ?? 0, y: event.value ?? 0 });
          variants.set(event.variant, points);
        }
        for (const [variant, points] of variants) series.push({ metric, variant, points });
      }
      return series;
    },
  });

  if (query.isLoading) return <QueryBoundary loading error={null}><span /></QueryBoundary>;
  if (query.error) return <QueryBoundary loading={false} error={query.error}><span /></QueryBoundary>;
  if (!query.data?.length) return <EmptyState title="No scalar metrics" description="This experiment has not reported scalar metrics." />;
  return (
    <div className="card-grid">
      {query.data.map((series) => (
        <section className="card chart-card" key={`${series.metric}-${series.variant}`}>
          <h3>{series.metric} / {series.variant}</h3>
          <ResponsiveContainer width="100%" height={240}>
            <LineChart data={series.points}>
              <CartesianGrid strokeDasharray="3 3" stroke="#e5e8f1" />
              <XAxis dataKey="x" />
              <YAxis />
              <Tooltip />
              <Line type="monotone" dataKey="y" stroke="#0060a7" strokeWidth={2} dot={false} />
            </LineChart>
          </ResponsiveContainer>
        </section>
      ))}
    </div>
  );
}

function Plots({ taskId }: { taskId: string }) {
  const query = useQuery({
    queryKey: ['plots', taskId],
    queryFn: async () => (await api<{ plots: Plot[] }>('events.get_task_plots', { task: taskId, batch_size: 50 })).plots ?? [],
  });
  if (query.isLoading) return <QueryBoundary loading error={null}><span /></QueryBoundary>;
  if (query.error) return <QueryBoundary loading={false} error={query.error}><span /></QueryBoundary>;
  if (!query.data?.length) return <EmptyState title="No plots" description="This experiment has not reported plots." />;
  return (
    <div className="card-grid">
      {query.data.map((plot, index) => (
        <section className="card" key={`${plot.metric}-${plot.variant}-${index}`}>
          <h3>{plot.metric} / {plot.variant}</h3>
          <JsonBlock value={plot.plot_str} />
        </section>
      ))}
    </div>
  );
}

function DebugSamples({ taskId }: { taskId: string }) {
  const query = useQuery({
    queryKey: ['debug-images', taskId],
    queryFn: async () => {
      const data = await api<{ metrics: { iterations: { events: DebugImage[] }[] }[] }>('events.debug_images', {
        metrics: [{ task: taskId }],
        iters: 5,
      });
      return (data.metrics ?? []).flatMap((metric) => metric.iterations.flatMap((iteration) => iteration.events));
    },
  });
  if (query.isLoading) return <QueryBoundary loading error={null}><span /></QueryBoundary>;
  if (query.error) return <QueryBoundary loading={false} error={query.error}><span /></QueryBoundary>;
  if (!query.data?.length) return <EmptyState title="No debug samples" description="This experiment has not reported debug images." />;
  return (
    <div className="debug-grid">
      {(query.data ?? []).map((image, index) => (
        <section className="card debug-card" key={`${image.metric}-${image.variant}-${index}`}>
          {image.url ? <img src={image.url} alt={`${image.metric ?? 'Debug'} ${image.variant ?? ''}`} /> : null}
          <h3>{image.metric} / {image.variant}</h3>
          <span className="cell-secondary">Iteration {image.iter ?? 0}</span>
        </section>
      ))}
    </div>
  );
}

function ConsoleLog({ taskId }: { taskId: string }) {
  const query = useQuery({
    queryKey: ['task-log', taskId],
    queryFn: async () => (await api<{ events: { msg: string; timestamp: number }[] }>('events.get_task_log', { task: taskId, batch_size: 200 })).events ?? [],
  });
  if (query.isLoading) return <QueryBoundary loading error={null}><span /></QueryBoundary>;
  if (query.error) return <QueryBoundary loading={false} error={query.error}><span /></QueryBoundary>;
  if (!query.data?.length) return <EmptyState title="No console output" description="This experiment has not reported console logs." />;
  return <pre className="code-block">{query.data.slice().reverse().map((event) => event.msg).join('\n')}</pre>;
}

export function ExperimentDetailPage() {
  const { id } = useParams<{ id: string }>();
  const [tab, setTab] = useState<TabValue>('overview');
  const task = useTask(id);
  const current = task.data;

  return (
    <>
      <PageHeader
        title={current?.name ?? 'Experiment'}
        subtitle={current ? <StatusBadge status={current.status} /> : undefined}
        actions={<Link className="btn btn--outlined" to={routes.tasks()}>Back to experiments</Link>}
      />
      <Tabs tabs={[...tabs]} value={tab} onChange={setTab} />
      <QueryBoundary loading={task.isLoading} error={task.error}>
        {!current ? <EmptyState title="Experiment not found" /> : (
          <div className="page-body">
            {tab === 'overview' ? (
              <div className="detail-grid">
                <section className="card">
                  <h2 className="section-title">Details</h2>
                  <dl className="key-value">
                    <dt>ID</dt><dd><code>{current.id}</code></dd>
                    <dt>Project</dt><dd><Link to={routes.project(current.project?.id)}>{projectName(current.project)}</Link></dd>
                    <dt>Type</dt><dd>{titleCase(current.type)}</dd>
                    <dt>Status</dt><dd><StatusBadge status={current.status} /></dd>
                    <dt>Created</dt><dd>{formatDate(current.created)}</dd>
                    <dt>Started</dt><dd>{formatDate(current.started)}</dd>
                    <dt>Completed</dt><dd>{formatDate(current.completed)}</dd>
                    <dt>Duration</dt><dd>{formatDuration(current.active_duration)}</dd>
                    <dt>Last iteration</dt><dd>{current.last_iteration ?? 0}</dd>
                    <dt>Tags</dt><dd><Tags values={current.tags} /></dd>
                  </dl>
                </section>
                <section className="card">
                  <h2 className="section-title">Description</h2>
                  <p>{current.comment || 'No description provided.'}</p>
                  <h2 className="section-title" style={{ marginTop: 24 }}>Execution</h2>
                  <dl className="key-value">
                    <dt>Repository</dt><dd>{String(current.script?.repository ?? '—')}</dd>
                    <dt>Entry point</dt><dd>{String(current.script?.entry_point ?? '—')}</dd>
                    <dt>Working directory</dt><dd>{String(current.script?.working_dir ?? '—')}</dd>
                    <dt>Python binary</dt><dd>{String(current.script?.binary ?? '—')}</dd>
                  </dl>
                </section>
              </div>
            ) : null}
            {tab === 'hyperparameters' ? <section className="card"><h2 className="section-title">Hyperparameters</h2><JsonBlock value={current.hyperparams} /></section> : null}
            {tab === 'configuration' ? <section className="card"><h2 className="section-title">Configuration</h2><JsonBlock value={current.configuration} /></section> : null}
            {tab === 'artifacts' ? <section className="card"><h2 className="section-title">Artifacts</h2><JsonBlock value={current.execution?.artifacts} /></section> : null}
            {tab === 'models' ? (
              <div className="detail-grid">
                <section className="card"><h2 className="section-title">Input models</h2><JsonBlock value={current.models?.input} /></section>
                <section className="card"><h2 className="section-title">Output models</h2><JsonBlock value={current.models?.output} /></section>
              </div>
            ) : null}
            {tab === 'scalars' && id ? <Scalars taskId={id} /> : null}
            {tab === 'plots' && id ? <Plots taskId={id} /> : null}
            {tab === 'debug' && id ? <DebugSamples taskId={id} /> : null}
            {tab === 'console' && id ? <ConsoleLog taskId={id} /> : null}
          </div>
        )}
      </QueryBoundary>
    </>
  );
}
