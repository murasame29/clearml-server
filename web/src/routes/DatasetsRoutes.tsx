import { Route, Routes } from 'react-router-dom';
import { DatasetsPage } from '../pages/DatasetsPage';

// Official: /datasets, /datasets/simple/:projectId/{datasets,projects,tasks,compare-tasks}.
export function DatasetsRoutes() {
  return (
    <Routes>
      <Route index element={<DatasetsPage />} />
      <Route path="simple/:projectId/*" element={<DatasetsPage />} />
    </Routes>
  );
}
