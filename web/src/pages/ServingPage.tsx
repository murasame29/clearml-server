import { Navigate, useParams } from 'react-router-dom';
import { HeaderTabs } from '../features/orchestration/common';
import { ServingView } from '../features/orchestration/ServingView';
import { ToastHost } from '../features/orchestration/toast';
import '../features/orchestration/orchestration.css';

const tabs = [
  { to: '/endpoints/active', label: 'ACTIVE' },
  { to: '/endpoints/loading', label: 'LOADING' },
];

/** Model endpoints page. */
export function ServingPage() {
  const { tab, '*': rest } = useParams<{ tab: string; '*': string }>();
  if (tab !== 'active' && tab !== 'loading') return <Navigate to="/endpoints/active" replace />;
  const [endpointId, subTab] = (rest ?? '').split('/').filter(Boolean);
  return (
    <div className="orch-content serving-content">
      <HeaderTabs tabs={tabs} />
      <ServingView mode={tab} endpointId={tab === 'active' ? endpointId : undefined} subTab={subTab} />
      <ToastHost />
    </div>
  );
}
