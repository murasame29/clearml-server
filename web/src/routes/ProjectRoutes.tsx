import { Navigate, Route, Routes, useParams } from 'react-router-dom';
import { routes } from '../lib/routes';
import { ExperimentDetailPage } from '../pages/ExperimentDetailPage';
import { ExperimentsPage } from '../pages/ExperimentsPage';
import { ModelDetailPage } from '../pages/ModelDetailPage';
import { ModelsPage } from '../pages/ModelsPage';
import { ProjectDetailPage } from '../pages/ProjectDetailPage';
import { ProjectsPage } from '../pages/ProjectsPage';
import { ComparePage } from '../features/compare/ComparePage';

// Official: /projects/:projectId/{overview,projects,tasks,models,compare-tasks,compare-models}.
function ProjectIndex() {
  const { projectId } = useParams<{ projectId: string }>();
  return <Navigate to={routes.tasks(projectId)} replace />;
}

export function ProjectRoutes() {
  return (
    <Routes>
      <Route index element={<ProjectsPage />} />
      <Route path=":projectId" element={<ProjectIndex />} />
      <Route path=":projectId/projects" element={<ProjectsPage />} />
      <Route path=":projectId/overview" element={<ProjectDetailPage />} />
      <Route path=":projectId/experiments/*" element={<ProjectIndex />} />
      <Route path=":projectId/tasks" element={<ExperimentsPage />} />
      <Route path=":projectId/tasks/:id/*" element={<ExperimentDetailPage />} />
      <Route path=":projectId/models" element={<ModelsPage />} />
      <Route path=":projectId/models/:id/*" element={<ModelDetailPage />} />
      <Route path=":projectId/compare-tasks/*" element={<ComparePage />} />
      <Route path=":projectId/compare-models/*" element={<div className="empty-state"><h3>Compare models</h3></div>} />
    </Routes>
  );
}
