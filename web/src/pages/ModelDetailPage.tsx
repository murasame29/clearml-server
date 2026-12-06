import { useNavigate, useSearchParams } from 'react-router-dom';
import { routes } from '../lib/routes';
import type { ModelRow } from '../features/models/api';
import type { ModelActions } from '../features/models/actions';
import { ModelInfo } from '../features/models/ModelInfo';

/** URL of a model detail tab. */
export const modelTabUrl = (projectId: string, modelId: string, tab: string, maximized: boolean) =>
  maximized ? `${routes.model(modelId, projectId, 'output')}/${tab}` : routes.model(modelId, projectId, tab);

/** Model detail panel next to the models list. */
export function ModelDetailPage({ projectId, modelId, tab, maximized, listModel, actions, refreshKey, onChange, onClose }: {
  projectId: string;
  modelId: string;
  tab: string;
  maximized: boolean;
  listModel?: ModelRow;
  actions: ModelActions;
  refreshKey: number;
  onChange: (c: { ids: string[]; changes?: Partial<ModelRow>; removed?: boolean; moved?: { id?: string; name?: string } }) => void;
  onClose: () => void;
}) {
  const navigate = useNavigate();
  const [search] = useSearchParams();
  const suffix = search.toString() ? `?${search.toString()}` : '';
  return (
    <ModelInfo
      modelId={modelId}
      projectId={projectId}
      minimized={!maximized}
      tab={tab}
      listModel={listModel}
      actions={actions}
      refreshKey={refreshKey}
      onChange={onChange}
      onClose={onClose}
      onTab={(t) => { navigate(`${modelTabUrl(projectId, modelId, t, maximized)}${suffix}`); }}
      onMaximize={() => { navigate(`${modelTabUrl(projectId, modelId, tab, true)}${suffix}`); }}
      onMinimize={() => { navigate(`${modelTabUrl(projectId, modelId, tab, false)}${suffix}`); }}
    />
  );
}
