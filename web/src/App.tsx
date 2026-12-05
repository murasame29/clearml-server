import { Navigate, Route, Routes, useLocation } from 'react-router-dom';
import { Layout } from './components/Layout';
import { Loading } from './components/ui';
import { useAuth } from './lib/auth';
import { DashboardPage } from './pages/DashboardPage';
import { DatasetsPage } from './pages/DatasetsPage';
import { ExperimentDetailPage } from './pages/ExperimentDetailPage';
import { ExperimentsPage } from './pages/ExperimentsPage';
import { LoginPage } from './pages/LoginPage';
import { ModelDetailPage } from './pages/ModelDetailPage';
import { ModelsPage } from './pages/ModelsPage';
import { PipelinesPage } from './pages/PipelinesPage';
import { ProjectDetailPage } from './pages/ProjectDetailPage';
import { ProjectsPage } from './pages/ProjectsPage';
import { ReportDetailPage } from './pages/ReportDetailPage';
import { ReportsPage } from './pages/ReportsPage';
import { ServingPage } from './pages/ServingPage';
import { SettingsPage } from './pages/SettingsPage';
import { WorkersQueuesPage } from './pages/WorkersQueuesPage';

function Protected({ children }: { children: React.ReactNode }) {
  const { user, loading } = useAuth();
  const location = useLocation();
  if (loading) return <Loading label="Loading ClearML…" />;
  if (!user) return <Navigate to="/login" replace state={{ from: `${location.pathname}${location.search}` }} />;
  return <Layout>{children}</Layout>;
}

export function App() {
  return (
    <Routes>
      <Route path="/login" element={<LoginPage />} />
      <Route path="/" element={<Navigate to="/dashboard" replace />} />
      <Route path="/dashboard" element={<Protected><DashboardPage /></Protected>} />
      <Route path="/projects" element={<Protected><ProjectsPage /></Protected>} />
      <Route path="/projects/:id" element={<Protected><ProjectDetailPage /></Protected>} />
      <Route path="/datasets" element={<Protected><DatasetsPage /></Protected>} />
      <Route path="/experiments" element={<Protected><ExperimentsPage /></Protected>} />
      <Route path="/experiments/:id" element={<Protected><ExperimentDetailPage /></Protected>} />
      <Route path="/models" element={<Protected><ModelsPage /></Protected>} />
      <Route path="/models/:id" element={<Protected><ModelDetailPage /></Protected>} />
      <Route path="/queues" element={<Navigate to="/workers-and-queues/queues" replace />} />
      <Route path="/workers" element={<Navigate to="/workers-and-queues/workers" replace />} />
      <Route path="/workers-and-queues" element={<Navigate to="/workers-and-queues/workers" replace />} />
      <Route path="/workers-and-queues/:tab" element={<Protected><WorkersQueuesPage /></Protected>} />
      <Route path="/reports" element={<Protected><ReportsPage /></Protected>} />
      <Route path="/reports/:id" element={<Protected><ReportDetailPage /></Protected>} />
      <Route path="/pipelines" element={<Protected><PipelinesPage /></Protected>} />
      <Route path="/endpoints" element={<Navigate to="/endpoints/active" replace />} />
      <Route path="/endpoints/:tab" element={<Protected><ServingPage /></Protected>} />
      <Route path="/serving" element={<Protected><ServingPage /></Protected>} />
      <Route path="/settings" element={<Navigate to="/settings/profile" replace />} />
      <Route path="/settings/:section" element={<Protected><SettingsPage /></Protected>} />
      <Route path="*" element={<Protected><div className="empty-state"><h3>Page not found</h3><p>The requested ClearML page does not exist.</p></div></Protected>} />
    </Routes>
  );
}
