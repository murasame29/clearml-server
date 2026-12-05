import { Navigate, Route, Routes } from 'react-router-dom';
import { WorkersQueuesPage } from '../pages/WorkersQueuesPage';

export function WorkersQueuesRoutes() {
  return (
    <Routes>
      <Route index element={<Navigate to="workers" replace />} />
      <Route path=":tab/*" element={<WorkersQueuesPage />} />
    </Routes>
  );
}
