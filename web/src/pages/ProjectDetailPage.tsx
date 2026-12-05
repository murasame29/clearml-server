import { Link, useParams } from 'react-router-dom';
import { PageHeader, QueryBoundary, StatusBadge, Tags } from '../components/ui';
import { formatDate } from '../lib/format';
import { useProject, useTasks } from '../hooks';
import { routes } from '../lib/routes';

export function ProjectDetailPage() {
  const { projectId: id } = useParams<{ projectId: string }>();
  const project = useProject(id);
  const tasks = useTasks({ project: id, pageSize: 100 });

  return (
    <>
      <PageHeader
        title={project.data?.name ?? 'Project'}
        subtitle={project.data ? `${tasks.data?.length ?? 0} experiments` : undefined}
        actions={<Link className="btn btn--primary" to={routes.tasks(id)}>New experiment</Link>}
      />
      <QueryBoundary loading={project.isLoading || tasks.isLoading} error={project.error ?? tasks.error}>
        <div className="page-body">
          {project.data?.description ? <p style={{ marginTop: 0, maxWidth: 900 }}>{project.data.description}</p> : null}
          <div className="card" style={{ marginBottom: 20 }}>
            <dl className="key-value">
              <dt>Project ID</dt><dd><code>{id}</code></dd>
              <dt>Created</dt><dd>{formatDate(project.data?.created)}</dd>
              <dt>Last updated</dt><dd>{formatDate(project.data?.last_update)}</dd>
              <dt>Tags</dt><dd><Tags values={project.data?.tags} /></dd>
            </dl>
          </div>
          <div className="table-container">
            <table className="data-table">
              <thead><tr><th>Experiment</th><th>Type</th><th>Status</th><th>Last iteration</th><th>Last update</th></tr></thead>
              <tbody>
                {(tasks.data ?? []).map((task) => (
                  <tr key={task.id} data-row-link="true" onClick={() => window.location.assign(routes.task(task.id))}>
                    <td className="cell-primary"><Link to={routes.task(task.id)}>{task.name}</Link></td>
                    <td>{task.type}</td>
                    <td><StatusBadge status={task.status} /></td>
                    <td>{task.last_iteration ?? 0}</td>
                    <td>{formatDate(task.last_update)}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        </div>
      </QueryBoundary>
    </>
  );
}
