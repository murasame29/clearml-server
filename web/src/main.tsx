// Feature styles stay global and in this order so lazy routes keep the cascade of the single bundle.
import './features/app/app-shell.css';
import './features/projects/projects.css';
import './features/pipelines/pipelines.css';
import './features/datasets/datasets.css';
import './features/orchestration/orchestration.css';
import './features/graphs/graphs.css';
import './features/task-detail/plots.css';
import './features/task-detail/scalars.css';
import './features/tasks/tasks.css';
import './features/task-detail/task-detail.css';
import './features/models/models.css';
import './features/reports/reports.css';
import './features/compare/compare.css';
import './features/workloads/workloads.css';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { StrictMode } from 'react';
import { createRoot } from 'react-dom/client';
import { createBrowserRouter, RouterProvider } from 'react-router-dom';
import { App } from './App';
import { AuthProvider } from './lib/auth';
import { preloadForPath } from './lib/preload';
import './styles/app.css';

preloadForPath(window.location.pathname);

const queryClient = new QueryClient({
  defaultOptions: {
    queries: {
      staleTime: 15_000,
      retry: 1,
      refetchOnWindowFocus: false,
    },
  },
});

// A data router is required by useBlocker (unsaved-changes guard).
const router = createBrowserRouter([
  { path: '*', element: <AuthProvider><App /></AuthProvider> },
]);

createRoot(document.getElementById('root')!).render(
  <StrictMode>
    <QueryClientProvider client={queryClient}>
      <RouterProvider router={router} />
    </QueryClientProvider>
  </StrictMode>,
);
