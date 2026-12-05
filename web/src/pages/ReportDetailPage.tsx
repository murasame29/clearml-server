import { Link, useParams } from 'react-router-dom';
import ReactMarkdown from 'react-markdown';
import remarkGfm from 'remark-gfm';
import { useReport } from '../hooks';
import { PageHeader, QueryBoundary, StatusBadge } from '../components/ui';
import { formatDate, projectName } from '../lib/format';

export function ReportDetailPage() {
  const { id } = useParams<{ id: string }>();
  const report = useReport(id);
  const current = report.data;

  return (
    <>
      <PageHeader
        title={current?.name ?? 'Report'}
        subtitle={current ? <StatusBadge status={current.status} /> : undefined}
        actions={<Link className="btn btn--outlined" to="/reports">Back to reports</Link>}
      />
      <QueryBoundary loading={report.isLoading} error={report.error}>
        {!current ? <div className="page-body">Report not found.</div> : (
          <div className="page-body">
            <div className="card" style={{ marginBottom: 20 }}>
              <dl className="key-value">
                <dt>Project</dt><dd>{projectName(current.project)}</dd>
                <dt>Created</dt><dd>{formatDate(current.created)}</dd>
                <dt>Last updated</dt><dd>{formatDate(current.last_update)}</dd>
                <dt>Description</dt><dd>{current.comment || '—'}</dd>
              </dl>
            </div>
            <article className="card report-body">
              <ReactMarkdown remarkPlugins={[remarkGfm]}>{current.report || '*This report has no content yet.*'}</ReactMarkdown>
            </article>
          </div>
        )}
      </QueryBoundary>
    </>
  );
}
