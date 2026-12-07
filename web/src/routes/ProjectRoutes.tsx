import { Suspense } from 'react';
import { lazyNamed } from '../lib/lazy';
import { Navigate, Route, Routes, useNavigate, useParams } from 'react-router-dom';
import { routes } from '../lib/routes';
import { TaskDetailPanel } from '../features/task-detail/TaskDetailPanel';
import { ExperimentsPage } from '../pages/ExperimentsPage';
import { ModelsPage } from '../pages/ModelsPage';
import { ProjectsPage } from '../pages/ProjectsPage';
import { Loading } from '../components/ui';

// Pages that draw charts or editors load on demand so the task list does not carry plotly or ace.
const ModelsComparePage = lazyNamed(async () => (await import('../features/models/ModelsComparePage')).ModelsComparePage);
const ProjectDetailPage = lazyNamed(async () => (await import('../pages/ProjectDetailPage')).ProjectDetailPage);
const ComparePage = lazyNamed(async () => (await import('../features/compare/ComparePage')).ComparePage);
const WorkloadsPage = lazyNamed(async () => (await import('../features/workloads/WorkloadsPage')).WorkloadsPage);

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
    <Suspense fallback={<Loading />}>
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
    </Suspense>
  );
}
