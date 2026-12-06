import { Navigate, useParams } from 'react-router-dom';
import { HeaderTabs } from '../features/orchestration/common';
import { QueuesView } from '../features/orchestration/QueuesView';
import { ToastHost } from '../features/orchestration/toast';
import { WorkersView } from '../features/orchestration/WorkersView';
import '../features/orchestration/orchestration.css';

const tabs = [
  { to: '/workers-and-queues/workers', label: 'WORKERS' },
  { to: '/workers-and-queues/queues', label: 'QUEUES' },
];

/** Workers and queues page. */
export function WorkersQueuesPage() {
  const { tab } = useParams<{ tab: string }>();
  if (tab !== 'workers' && tab !== 'queues') return <Navigate to="/workers-and-queues/workers" replace />;
  return (
    <div className="orch-content">
      <HeaderTabs tabs={tabs} />
      {tab === 'queues' ? <QueuesView /> : <WorkersView />}
      <ToastHost />
    </div>
  );
}
