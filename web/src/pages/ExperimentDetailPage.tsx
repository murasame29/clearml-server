import type { ReactNode } from 'react';
import { useNavigate, useParams } from 'react-router-dom';
import { TaskDetailPanel } from '../features/task-detail/TaskDetailPanel';
import { routes } from '../lib/routes';

/** Task details: split-style panel at /tasks/:id/*, full screen at /tasks/:id/output/*. */
export function ExperimentDetailPage({ menuSlot }: { menuSlot?: ReactNode }) {
  const { projectId = '*', id, '*': splat = '' } = useParams<{ projectId: string; id: string; '*': string }>();
  const navigate = useNavigate();
  if (!id) return null;
  const maximized = splat === 'output' || splat.startsWith('output/');
  return (
    <div className="td-page">
      <TaskDetailPanel
        key={id}
        taskId={id}
        projectId={projectId}
        minimized={!maximized}
        menuSlot={menuSlot}
        onClose={() => { navigate(routes.tasks(projectId)); }}
      />
    </div>
  );
}
