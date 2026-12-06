import { Navigate, Route, Routes, useNavigate, useParams } from 'react-router-dom';
import { routes } from '../lib/routes';
import { TaskDetailPanel } from '../features/task-detail/TaskDetailPanel';
import { ExperimentsPage } from '../pages/ExperimentsPage';
import { ModelsComparePage } from '../features/models/ModelsComparePage';
import { ModelsPage } from '../pages/ModelsPage';
import { ProjectDetailPage } from '../pages/ProjectDetailPage';
import { ProjectsPage } from '../pages/ProjectsPage';
import { ComparePage } from '../features/compare/ComparePage';
import { WorkloadsPage } from '../features/workloads/WorkloadsPage';

// Official: /projects/:projectId/{overview,projects,tasks,models,compare-tasks,compare-models}.
function ProjectIndex() {
  const { projectId } = useParams<{ projectId: string }>();
  return <Navigate to={routes.tasks(projectId)} replace />;
}

// React Router cannot match the official `compare-tasks;ids=a,b` segment literally.
function CompareRoute() {
  const { section = '' } = useParams<{ section: string }>();
  if (section.startsWith('compare-models')) return <ModelsComparePage />;
  if (section.startsWith('compare-tasks') || section.startsWith('compare-experiments')) return <ComparePage />;
  return <ProjectIndex />;
}

// Official: /tasks[/:id/<tab>] is the split view (list + details); /tasks/:id/output/<tab> is the full-screen details.
function TasksRoute() {
  const { projectId = '*', '*': splat = '' } = useParams<{ projectId: string; '*': string }>();
  const navigate = useNavigate();
  const [id, section] = splat.split('/');
  if (id && section === 'output') {
    return (
      <div className="td-page">
        <TaskDetailPanel key={id} taskId={id} projectId={projectId} minimized={false} onClose={() => { navigate(routes.tasks(projectId)); }} />
      </div>
    );
  }
  return <ExperimentsPage />;
}

/** Routes under /projects. */
export function ProjectRoutes() {
  return (
    <Routes>
      <Route index element={<ProjectsPage />} />
      <Route path=":projectId" element={<ProjectIndex />} />
      <Route path=":projectId/projects" element={<ProjectsPage />} />
      <Route path=":projectId/overview" element={<ProjectDetailPage />} />
      <Route path=":projectId/workloads" element={<WorkloadsPage />} />
      <Route path=":projectId/experiments/*" element={<ProjectIndex />} />
      <Route path=":projectId/tasks/*" element={<TasksRoute />} />
      <Route path=":projectId/models/*" element={<ModelsPage />} />
      <Route path=":projectId/:section/*" element={<CompareRoute />} />
    </Routes>
  );
}
