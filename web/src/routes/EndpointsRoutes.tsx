import { Navigate, Route, Routes } from 'react-router-dom';
import { ServingPage } from '../pages/ServingPage';

// Official: /endpoints/active[/:endpointId], /endpoints/loading.
/** Routes under /endpoints. */
export function EndpointsRoutes() {
  return (
    <Routes>
      <Route index element={<Navigate to="active" replace />} />
      <Route path=":tab/*" element={<ServingPage />} />
    </Routes>
  );
}
