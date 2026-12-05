import { Link } from 'react-router-dom';
import { Plus, ServerCog } from 'lucide-react';
import { QueryBoundary, StatusBadge } from '../components/ui';
import { formatDate, projectName } from '../lib/format';
import { useProjects, useReports, useTasks } from '../hooks';

export function DashboardPage() {
  const projects = useProjects('', 6);
  const reports = useReports('', 4);
  const tasks = useTasks({ pageSize: 8 });

  return (
    <div className="dashboard-body">
      <div className="recent">
        <section className="sm-card-list-layout">
          <div className="sm-card-list-header">
            <div className="recent-title">
              RECENT PROJECTS
              <Link className="btn" to="/projects">VIEW ALL</Link>
            </div>
            <Link className="btn btn--primary" to="/projects?new=1"><Plus size={16} /> NEW PROJECT</Link>
          </div>
          <QueryBoundary loading={projects.isLoading} error={projects.error}>
            {(projects.data ?? []).map((project) => (
              <Link className="card" to={`/projects/${project.id}`} key={project.id}>
                <h3 className="card__title">{project.name}</h3>
                <p className="card__description">{project.description || 'No description provided.'}</p>
                <div className="card__meta"><span>Updated {formatDate(project.last_update)}</span></div>
              </Link>
            ))}
          </QueryBoundary>
        </section>

        <section className="sm-card-list-layout">
          <div className="sm-card-list-header">
            <div className="recent-title">
              RECENT REPORTS
              <Link className="btn" to="/reports">VIEW ALL</Link>
            </div>
            <Link className="btn btn--primary" to="/reports?new=1"><Plus size={16} /> NEW REPORT</Link>
          </div>
          <QueryBoundary loading={reports.isLoading} error={reports.error}>
            {(reports.data ?? []).map((report) => (
              <Link className="card" to={`/reports/${report.id}`} key={report.id}>
                <h3 className="card__title">{report.name}</h3>
                <p className="card__description">{report.comment || 'ClearML report'}</p>
                <div className="card__meta"><span>{projectName(report.project)}</span><span>{formatDate(report.last_update)}</span></div>
              </Link>
            ))}
          </QueryBoundary>
        </section>

        <section>
          <div className="recent-header">
            <div className="recent-title">RECENT TASKS</div>
            <Link className="btn" to="/workers-and-queues"><ServerCog size={16} /> MANAGE WORKERS AND QUEUES</Link>
          </div>
          <div className="table-container">
            <QueryBoundary loading={tasks.isLoading} error={tasks.error}>
              <table className="data-table">
                <thead><tr><th>Name</th><th>Project</th><th>Status</th><th>Last update</th></tr></thead>
                <tbody>
                  {(tasks.data ?? []).map((task) => (
                    <tr key={task.id} data-row-link="true" onClick={() => window.location.assign(`/experiments/${task.id}`)}>
                      <td className="cell-primary">{task.name}</td>
                      <td>{projectName(task.project)}</td>
                      <td><StatusBadge status={task.status} /></td>
                      <td>{formatDate(task.last_update)}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </QueryBoundary>
          </div>
        </section>
      </div>
    </div>
  );
}
