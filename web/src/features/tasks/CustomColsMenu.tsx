import { useEffect, useMemo, useState } from 'react';
import { Checkbox } from './TaskCells';
import { createMetricCol, createParamCol, fetchHyperParams, fetchMetricVariants, type HyperParam, type MetricVariant } from './customCols';
import type { MetricValueType, TaskCol } from './model';
import { fireAndForget } from '../../lib/async';

type Mode = 'standard' | 'metrics' | 'params';
const ENTRIES_LIMIT = 300;
const VALUE_TYPES: Array<{ type: MetricValueType; label: string }> = [{ type: 'value', label: 'LAST' }, { type: 'min_value', label: 'MIN' }, { type: 'max_value', label: 'MAX' }];

type Props = {
  cols: TaskCol[];
  projectId: string;
  onToggle: (id: string) => void;
  onRemove: (id: string) => void;
  onAdd: (col: TaskCol) => void;
  onClearParams: () => void;
};

function MetricsPicker({ cols, variants, onBack, onAdd, onRemove }: { cols: TaskCol[]; variants: MetricVariant[] | null; onBack: () => void; onAdd: Props['onAdd']; onRemove: Props['onRemove'] }) {
  const [search, setSearch] = useState('');
  const [expanded, setExpanded] = useState<Record<string, boolean>>(() => Object.fromEntries(cols.filter((col) => col.custom === 'metric').map((col) => [col.metricHash ?? '', true])));
  const [opened, setOpened] = useState<Record<string, boolean>>({});
  const selected = useMemo(() => {
    return cols.filter((col) => col.custom === 'metric').reduce<Record<string, MetricValueType[]>>((map, col) => {
      const key = `${col.metricHash}${col.variantHash}`;
      return { ...map, [key]: [...(map[key] ?? []), col.valueType ?? 'value'] };
    }, {});
  }, [cols]);
  const tree = useMemo(() => {
    const needle = search.toLowerCase();
    const grouped = new Map<string, MetricVariant[]>();
    (variants ?? []).filter((item) => !needle || `${item.metric} ${item.variant}`.toLowerCase().includes(needle)).forEach((item) => {
      grouped.set(item.metric, [...(grouped.get(item.metric) ?? []), item]);
    });
    return [...grouped.entries()];
  }, [variants, search]);
  const shown = tree.slice(0, ENTRIES_LIMIT);
  const toggleVariant = (variant: MetricVariant, on: boolean) => {
    const key = `${variant.metric_hash}${variant.variant_hash}`;
    setOpened((current) => ({ ...current, [key]: on }));
    if (!on) VALUE_TYPES.forEach(({ type }) => onRemove(createMetricCol(variant, type).id));
  };
  const toggleType = (variant: MetricVariant, type: MetricValueType, on: boolean) => {
    const col = createMetricCol(variant, type);
    if (on) onAdd(col); else onRemove(col.id);
  };
  return (
    <div className="tk-custom-pick" onClick={(event) => event.stopPropagation()}>
      <div className="tk-custom-pick__head">
        <i className="al-icon sm-md al-ico-back pointer" data-id="Back button" onClick={onBack} />
        <h3>SELECT METRIC TO DISPLAY</h3>
      </div>
      <div className="tk-custom-pick__search"><span className="al-icon al-ico-search sm" /><input placeholder="Search metric" value={search} onChange={(event) => setSearch(event.target.value)} autoFocus /></div>
      <div className="tk-custom-pick__list">
        {!variants ? <div className="tk-custom-pick__empty"><span className="spinner" /></div> : null}
        {variants && tree.length === 0 ? <div className="tk-custom-pick__empty">No data to show</div> : null}
        {shown.map(([metric, items]) => {
          const open = Boolean(search) || expanded[items[0].metric_hash];
          const hasSelected = items.some((item) => selected[`${item.metric_hash}${item.variant_hash}`]?.length);
          return (
            <div key={items[0].metric_hash} className="tk-custom-pick__metric">
              <button type="button" className="tk-custom-pick__metric-head" data-id="metricType" onClick={() => setExpanded((current) => ({ ...current, [items[0].metric_hash]: !current[items[0].metric_hash] }))}>
                <span className="tk-ellipsis" title={metric}>{metric}</span>
                {hasSelected ? <span className="tk-custom-pick__dot" /> : null}
                <span className={`al-icon al-ico-dropdown-arrow sm tk-custom-pick__arrow${open ? ' open' : ''}`} />
              </button>
              {open ? items.map((variant) => {
                const key = `${variant.metric_hash}${variant.variant_hash}`;
                const types = selected[key] ?? [];
                const on = types.length > 0 || opened[key];
                return (
                  <div key={key} className="tk-custom-pick__variant">
                    <div className="tk-custom-pick__variant-label" onClick={() => toggleVariant(variant, !on)}><Checkbox checked={Boolean(on)} testId="selectMetricCheckbox" onChange={(value) => toggleVariant(variant, value)} /><span className="tk-ellipsis" title={variant.variant}>{variant.variant}</span></div>
                    {on ? (
                      <div className="tk-custom-pick__types">
                        {VALUE_TYPES.map(({ type, label }) => (
                          <div key={type} onClick={() => toggleType(variant, type, !types.includes(type))}><Checkbox checked={types.includes(type)} testId={`select${label[0]}${label.slice(1).toLowerCase()}MetricCheckbox`} onChange={(value) => toggleType(variant, type, value)} />{label}</div>
                        ))}
                      </div>
                    ) : null}
                  </div>
                );
              }) : null}
            </div>
          );
        })}
        {tree.length > ENTRIES_LIMIT ? <div className="tk-custom-pick__more">And {tree.length - ENTRIES_LIMIT} more, use search to narrow selection</div> : null}
      </div>
    </div>
  );
}

function ParamsPicker({ cols, params, onBack, onAdd, onRemove, onClear }: { cols: TaskCol[]; params: HyperParam[] | null; onBack: () => void; onAdd: Props['onAdd']; onRemove: Props['onRemove']; onClear: () => void }) {
  const [search, setSearch] = useState('');
  const [expanded, setExpanded] = useState<Record<string, boolean>>({});
  const selectedIds = new Set(cols.filter((col) => col.custom === 'param').map((col) => col.id));
  const groups = useMemo(() => {
    const needle = search.toLowerCase();
    const grouped = new Map<string, HyperParam[]>();
    (params ?? []).filter((item) => !needle || `${item.section}.${item.name}`.toLowerCase().includes(needle)).forEach((item) => grouped.set(item.section, [...(grouped.get(item.section) ?? []), item]));
    return [...grouped.entries()].sort(([a], [b]) => a.localeCompare(b));
  }, [params, search]);
  return (
    <div className="tk-custom-pick" onClick={(event) => event.stopPropagation()}>
      <div className="tk-custom-pick__head">
        <i className="al-icon sm-md al-ico-back pointer" data-id="Back Button" onClick={onBack} />
        <h3>SELECT HYPERPARAMETERS TO DISPLAY</h3>
      </div>
      <div className="tk-custom-pick__search"><span className="al-icon al-ico-search sm" /><input data-id="searchParameterField" placeholder="Search parameters" value={search} onChange={(event) => setSearch(event.target.value)} autoFocus /></div>
      <div className="tk-custom-pick__actions">{selectedIds.size > 0 ? <a href="#clear" data-id="Clear Selection" onClick={(event) => { event.preventDefault(); onClear(); }}>Clear Selection</a> : null}</div>
      <div className="tk-custom-pick__list">
        {!params ? <div className="tk-custom-pick__empty"><span className="spinner" /></div> : null}
        {params && groups.length === 0 ? <div className="tk-custom-pick__empty">No data to show</div> : null}
        {groups.map(([section, items]) => {
          const open = Boolean(search) || expanded[section];
          return (
            <div key={section} className="tk-custom-pick__metric">
              <button type="button" className="tk-custom-pick__metric-head" data-id="expansionPanelHeader" onClick={() => setExpanded((current) => ({ ...current, [section]: !current[section] }))}>
                <span className="tk-ellipsis" title={section}>{section}</span>
                {items.some((item) => selectedIds.has(createParamCol(item.section, item.name).id)) ? <span className="tk-custom-pick__dot" /> : null}
                <span className={`al-icon al-ico-dropdown-arrow sm tk-custom-pick__arrow${open ? ' open' : ''}`} />
              </button>
              {open ? items.map((item) => {
                const col = createParamCol(item.section, item.name);
                return (
                  <div key={col.id} className="tk-custom-pick__variant-label tk-custom-pick__param" onClick={() => (selectedIds.has(col.id) ? onRemove(col.id) : onAdd(col))}>
                    <Checkbox checked={selectedIds.has(col.id)} testId="selectParametersCheckbox" onChange={(value) => (value ? onAdd(col) : onRemove(col.id))} />
                    <span className="tk-ellipsis" title={item.name}>{item.name}</span>
                  </div>
                );
              }) : null}
            </div>
          );
        })}
      </div>
    </div>
  );
}

/** Menu to show, hide and add metric or hyper-parameter columns. */
export function CustomColsMenu({ cols, projectId, onToggle, onRemove, onAdd, onClearParams }: Props) {
  const [mode, setMode] = useState<Mode>('standard');
  const [variants, setVariants] = useState<MetricVariant[] | null>(null);
  const [params, setParams] = useState<HyperParam[] | null>(null);
  const [failed, setFailed] = useState(false);
  useEffect(() => {
    const scope = { cancelled: false };
    fireAndForget(async () => { const items = await fetchMetricVariants(projectId); if (!scope.cancelled) setVariants(items); }, () => { if (!scope.cancelled) { setVariants([]); setFailed(true); } });
    fireAndForget(async () => { const items = await fetchHyperParams(projectId); if (!scope.cancelled) setParams(items); }, () => { if (!scope.cancelled) setParams([]); });
    return () => { scope.cancelled = true; };
  }, [projectId]);

  if (mode === 'metrics') return <MetricsPicker cols={cols} variants={variants} onBack={() => setMode('standard')} onAdd={onAdd} onRemove={onRemove} />;
  if (mode === 'params') return <ParamsPicker cols={cols} params={params} onBack={() => setMode('standard')} onAdd={onAdd} onRemove={onRemove} onClear={onClearParams} />;
  const loading = variants === null || params === null;
  return (
    <div onClick={(event) => event.stopPropagation()}>
      <div className="tk-menu__title">CUSTOMIZE COLUMNS</div>
      <div className="tk-cols-list">
        {cols.filter((col) => !col.fixed).map((col) => (
          <div className="tk-menu__item tk-cols-item" key={col.id} title={col.header} onClick={() => onToggle(col.id)}>
            <Checkbox checked={!col.hidden} onChange={() => onToggle(col.id)} />
            <span className="tk-menu__text tk-ellipsis">{col.header}</span>
            {col.custom ? <span className="al-icon al-ico-dialog-x sm tk-cols-item__remove" data-id="removeColumn" title="Remove column" onClick={(event) => { event.stopPropagation(); onRemove(col.id); }} /> : null}
          </div>
        ))}
      </div>
      <div className="tk-menu__title">ADD CUSTOM COLUMN</div>
      {loading ? <div className="tk-custom-pick__empty"><span className="spinner" /></div> : null}
      <div className="tk-custom-buttons">
        <button type="button" className="tk-custom-button" disabled={!variants?.length || failed} onClick={() => setMode('metrics')}>
          <span className="al-icon al-ico-plus sm" data-id="AddCustomMetaDataButton" /><span data-id="Metric Button">ADD METRIC</span>
        </button>
        <button type="button" className="tk-custom-button" disabled={!params?.length} onClick={() => setMode('params')}>
          <span className="al-icon al-ico-plus sm" /><span data-id="Hyperparameters Button">HYPERPARAMETERS</span>
        </button>
      </div>
    </div>
  );
}
