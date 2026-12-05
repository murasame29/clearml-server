import { CardsPage } from '../features/pipelines/common/CardsPage';
import '../features/pipelines/pipelines.css';
import '../features/datasets/datasets.css';

export function DatasetsPage({ scoped }: { scoped: 'index' | 'list' | 'nested' }) {
  return <CardsPage kind="datasets" scoped={scoped} />;
}
