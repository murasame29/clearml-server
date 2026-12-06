import { Navigate, Route, Routes, useParams } from 'react-router-dom';
import { ComparePage } from '../features/pipelines/common/ComparePage';
import { TasksPage } from '../features/pipelines/common/TasksPage';
import { DatasetsPage } from '../pages/DatasetsPage';
import '../features/pipelines/pipelines.css';
import '../features/datasets/datasets.css';

function ToTasks() {
  const { projectId } = useParams<{ projectId: string }>();
  return <Navigate to={`/datasets/simple/${projectId}/tasks`} replace />;
}

// Official: /datasets, /datasets/simple/:projectId/{datasets,projects,tasks,compare-tasks}.
/** Routes under /datasets. */
export function DatasetsRoutes() {
  return (
    <Routes>
      <Route index element={<DatasetsPage scoped="index" />} />
      <Route path="simple/:projectId/datasets" element={<DatasetsPage scoped="list" />} />
      <Route path="simple/:projectId/projects" element={<DatasetsPage scoped="nested" />} />
      <Route path="simple/:projectId/experiments/*" element={<ToTasks />} />
      <Route path="simple/:projectId/tasks" element={<TasksPage kind="datasets" />} />
      <Route path="simple/:projectId/tasks/:taskId" element={<TasksPage kind="datasets" />} />
      <Route path="simple/:projectId/:segment/*" element={<ComparePage kind="datasets" />} />
      <Route path="*" element={<Navigate to="/datasets" replace />} />
    </Routes>
  );
}
