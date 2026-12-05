import { Link, useParams } from 'react-router-dom';
import { PageHeader, QueryBoundary, Tags } from '../components/ui';
import { formatDate, projectName } from '../lib/format';
import { useModel } from '../hooks';
import { routes } from '../lib/routes';

export function ModelDetailPage() {
  const { id } = useParams<{ id: string }>();
  const model = useModel(id);
  const current = model.data;

  return (
    <>
      <PageHeader title={current?.name ?? 'Model'} actions={<Link className="btn btn--outlined" to={routes.models()}>Back to models</Link>} />
      <QueryBoundary loading={model.isLoading} error={model.error}>
        {!current ? <div className="page-body">Model not found.</div> : (
          <div className="page-body">
            <div className="detail-grid">
              <section className="card">
                <h2 className="section-title">Details</h2>
                <dl className="key-value">
                  <dt>ID</dt><dd><code>{current.id}</code></dd>
                  <dt>Project</dt><dd><Link to={routes.project(current.project?.id)}>{projectName(current.project)}</Link></dd>
                  <dt>Framework</dt><dd>{current.framework || '—'}</dd>
                  <dt>Ready</dt><dd>{current.ready ? 'Yes' : 'No'}</dd>
                  <dt>Created</dt><dd>{formatDate(current.created)}</dd>
                  <dt>Last updated</dt><dd>{formatDate(current.last_update)}</dd>
                  <dt>URI</dt><dd>{current.uri || '—'}</dd>
                  <dt>Tags</dt><dd><Tags values={current.tags} /></dd>
                </dl>
              </section>
              <section className="card">
                <h2 className="section-title">Metadata</h2>
                <pre className="code-block">{JSON.stringify(current.metadata ?? {}, null, 2)}</pre>
              </section>
              <section className="card">
                <h2 className="section-title">Labels</h2>
                <pre className="code-block">{JSON.stringify(current.labels ?? {}, null, 2)}</pre>
              </section>
              {current.task?.id ? (
                <section className="card">
                  <h2 className="section-title">Produced by experiment</h2>
                  <Link to={routes.task(current.task.id)}>{current.task.name || current.task.id}</Link>
                </section>
              ) : null}
            </div>
          </div>
        )}
      </QueryBoundary>
    </>
  );
}
