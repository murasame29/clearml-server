import { Suspense } from 'react';
import { lazyNamed } from '../lib/lazy';
import { useParams } from 'react-router-dom';
import { useQueryClient } from '@tanstack/react-query';
import { Button, ErrorBanner, Loading } from '../components/ui';
import { api } from '../lib/api';
import { useProjectDetail } from '../features/projects/api';
import { ToastHost, toast } from '../features/projects/widgets';
import { usePreferences } from '../lib/preferences';
import '../features/projects/projects.css';
import { errorMessage } from '../lib/json';

// plotly and ace load with the overview, not with the project routes.
const MetricSnapshot = lazyNamed(async () => (await import('../features/projects/MetricSnapshot')).MetricSnapshot);
const MarkdownEditor = lazyNamed(async () => (await import('../features/reports/MarkdownEditor')).MarkdownEditor);

// Official: webapp-common/project-info (Metric Snapshot panel + markdown description).
/** Project overview page with the editable description. */
export function ProjectDetailPage() {
  const { projectId: id } = useParams<{ projectId: string }>();
  const project = useProjectDetail(id);
  const queryClient = useQueryClient();
  const [prefs] = usePreferences();
  const current = project.data;
  const example = Boolean(current) && !current?.company?.id;

  const save = async (description: string) => {
    if (!id) return;
    try {
      await api('projects.update', { project: id, description });
      await Promise.all([
        queryClient.invalidateQueries({ queryKey: ['project', id] }),
        queryClient.invalidateQueries({ queryKey: ['project-ex'] }),
      ]);
    } catch (error) {
      toast(`Failed to update project: ${errorMessage(error)}`, 'error');
      throw error;
    }
  };

  if (project.isLoading) return <Loading />;
  if (project.error) return <ErrorBanner error={project.error} />;

  return (
    <div className="pr-overview" data-id="projectOverview">
      {id ? <Suspense fallback={null}><MetricSnapshot projectId={id} /></Suspense> : null}
      <Suspense fallback={<Loading />}>
      <MarkdownEditor
        data={current?.description ?? ''}
        readOnly={example}
        blockUserScripts={prefs.blockUserScript}
        onSave={save}
        noData={example ? undefined : (startEditing) => (
          <div className="pr-overview__placeholder">
            <i className="al-icon al-ico-no-data-markdown xxl" />
            <div className="pr-no-data-title">THERE’S NOTHING HERE YET…</div>
            <Button variant="primary" onClick={startEditing}>ADD PROJECT OVERVIEW</Button>
          </div>
        )}
      />
      </Suspense>
      <ToastHost />
    </div>
  );
}
