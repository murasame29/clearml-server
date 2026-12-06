import { Route, Routes } from 'react-router-dom';
import { ReportDetailPage } from '../pages/ReportDetailPage';
import { ReportsPage } from '../pages/ReportsPage';

// Official: /reports, /reports/:projectId/{reports,projects}, /reports/:projectId/:reportId.
/** Routes under /reports. */
export function ReportsRoutes() {
  return (
    <Routes>
      <Route index element={<ReportsPage />} />
      <Route path=":projectId/reports" element={<ReportsPage />} />
      <Route path=":projectId/projects" element={<ReportsPage nested />} />
      <Route path=":projectId/:id" element={<ReportDetailPage />} />
      <Route path=":id" element={<ReportDetailPage />} />
    </Routes>
  );
}
