import { Route, Routes } from 'react-router-dom';
import { PipelinesPage } from '../pages/PipelinesPage';

// Official: /pipelines, /pipelines/:projectId/{pipelines,projects,tasks,compare-tasks}.
export function PipelinesRoutes() {
  return (
    <Routes>
      <Route index element={<PipelinesPage />} />
      <Route path=":projectId/*" element={<PipelinesPage />} />
    </Routes>
  );
}
