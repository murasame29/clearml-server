import { CardsPage } from '../features/pipelines/common/CardsPage';
import '../features/pipelines/pipelines.css';

/** Pipelines page in index, list or nested project mode. */
export function PipelinesPage({ scoped }: { scoped: 'index' | 'list' | 'nested' }) {
  return <CardsPage kind="pipelines" scoped={scoped} />;
}
