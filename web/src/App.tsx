import { Navigate, Route, Routes, useLocation, useParams } from 'react-router-dom';
import { Layout } from './components/Layout';
import { Loading } from './components/ui';
import { useAuth } from './lib/auth';
import { routes } from './lib/routes';
import { DashboardPage } from './pages/DashboardPage';
import { LoginPage } from './pages/LoginPage';
import { SettingsPage } from './pages/SettingsPage';
import { DatasetsRoutes } from './routes/DatasetsRoutes';
import { EndpointsRoutes } from './routes/EndpointsRoutes';
import { ProjectRoutes } from './routes/ProjectRoutes';
import { PipelinesRoutes } from './routes/PipelinesRoutes';
import { ReportsRoutes } from './routes/ReportsRoutes';
import { WorkersQueuesRoutes } from './routes/WorkersQueuesRoutes';

function Protected({ children }: { children: React.ReactNode }) {
  const { user, loading } = useAuth();
  const location = useLocation();
  if (loading) return <Loading label="Loading ClearML…" />;
  if (!user) return <Navigate to="/login" replace state={{ from: `${location.pathname}${location.search}` }} />;
  return <Layout>{children}</Layout>;
}

function LegacyRedirect({ to }: { to: (id: string) => string }) {
  const { id } = useParams<{ id: string }>();
  const { search } = useLocation();
  return <Navigate to={`${to(id ?? '')}${search}`} replace />;
}

/** Root component: providers and the route tree. */
export function App() {
  const { search } = useLocation();
  return (
    <Routes>
      <Route path="/login" element={<LoginPage />} />
      <Route path="/" element={<Navigate to="/dashboard" replace />} />
      <Route path="/dashboard" element={<Protected><DashboardPage /></Protected>} />
      <Route path="/projects/*" element={<Protected><ProjectRoutes /></Protected>} />
      <Route path="/reports/*" element={<Protected><ReportsRoutes /></Protected>} />
      <Route path="/datasets/*" element={<Protected><DatasetsRoutes /></Protected>} />
      <Route path="/pipelines/*" element={<Protected><PipelinesRoutes /></Protected>} />
      <Route path="/workers-and-queues/*" element={<Protected><WorkersQueuesRoutes /></Protected>} />
      <Route path="/endpoints/*" element={<Protected><EndpointsRoutes /></Protected>} />
      <Route path="/settings" element={<Navigate to="/settings/profile" replace />} />
      <Route path="/settings/:section" element={<Protected><SettingsPage /></Protected>} />
      {/* Pre-official React URLs kept as redirects. */}
      <Route path="/experiments" element={<Navigate to={`${routes.tasks()}${search}`} replace />} />
      <Route path="/experiments/:id" element={<LegacyRedirect to={(id) => routes.task(id)} />} />
      <Route path="/models" element={<Navigate to={`${routes.models()}${search}`} replace />} />
      <Route path="/models/:id" element={<LegacyRedirect to={(id) => routes.model(id)} />} />
      <Route path="/queues" element={<Navigate to={routes.queues()} replace />} />
      <Route path="/workers" element={<Navigate to={routes.workers()} replace />} />
      <Route path="/serving" element={<Navigate to={routes.endpoints()} replace />} />
      <Route path="*" element={<Protected><div className="empty-state"><h3>Page not found</h3><p>The requested ClearML page does not exist.</p></div></Protected>} />
    </Routes>
  );
}
