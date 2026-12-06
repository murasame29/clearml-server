import { Navigate, Route, Routes, useParams } from 'react-router-dom';
import { ComparePage } from '../features/pipelines/common/ComparePage';
import { TasksPage } from '../features/pipelines/common/TasksPage';
import { PipelinesPage } from '../pages/PipelinesPage';
import '../features/pipelines/pipelines.css';

function ToTasks() {
  const { projectId } = useParams<{ projectId: string }>();
  return <Navigate to={`/pipelines/${projectId}/tasks`} replace />;
}

// Official: /pipelines, /pipelines/:projectId/{pipelines,projects,tasks,compare-tasks}.
/** Routes under /pipelines. */
export function PipelinesRoutes() {
  return (
    <Routes>
      <Route index element={<PipelinesPage scoped="index" />} />
      <Route path=":projectId/pipelines" element={<PipelinesPage scoped="list" />} />
      <Route path=":projectId/projects" element={<PipelinesPage scoped="nested" />} />
      <Route path=":projectId/experiments/*" element={<ToTasks />} />
      <Route path=":projectId/tasks" element={<TasksPage kind="pipelines" />} />
      <Route path=":projectId/tasks/:taskId" element={<TasksPage kind="pipelines" />} />
      <Route path=":projectId/:segment/*" element={<ComparePage kind="pipelines" />} />
      <Route path="*" element={<Navigate to="/pipelines" replace />} />
    </Routes>
  );
}
