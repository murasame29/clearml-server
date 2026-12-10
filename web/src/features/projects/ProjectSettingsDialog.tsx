import { useEffect, useMemo, useState, useTransition } from 'react';
import { useQuery } from '@tanstack/react-query';
import { Button, Modal } from '../../components/ui';
import { api } from '../../lib/api';
import { OUTPUT_DEST_PATTERN, locationOf, shortName, useInvalidateProjects, type ProjectRow } from './api';
import { PROJECTS_ROOT } from './ProjectDialogs';
import { OutlinedField, toast } from './widgets';
import { errorMessage, parseJson, optionOf } from '../../lib/json';
import { fireAndForget } from '../../lib/async';
import { useCanManageAccess } from '../access/api';
import { ProjectAccessTab } from '../access/ProjectAccessTab';

export type ScalarSettings = {
  groupBy: 'metric' | 'none';
  xAxisType: 'iter' | 'timestamp' | 'iso_time';
  smoothType: 'exponential' | 'runningAverage' | 'gaussian' | 'any';
  smoothWeight: number;
  smoothSigma: number;
  showOriginals: boolean;
  hiddenMetricsScalar: string[];
  projectLevel: boolean;
};

const DEFAULT_SETTINGS: ScalarSettings = {
  groupBy: 'metric',
  xAxisType: 'iter',
  smoothType: 'exponential',
  smoothWeight: 0,
  smoothSigma: 2,
  showOriginals: true,
  hiddenMetricsScalar: [],
  projectLevel: false,
};

const STORAGE_KEY = 'clearml-react-project-scalar-settings';

/** Reads the scalar chart settings saved for a project. */
export function loadScalarSettings(projectId: string): ScalarSettings {
  try {
    const all = parseJson<Record<string, Partial<ScalarSettings>>>(localStorage.getItem(STORAGE_KEY) ?? '{}');
    return { ...DEFAULT_SETTINGS, ...(all[projectId] ?? {}) };
  } catch {
    return DEFAULT_SETTINGS;
  }
}

function storedScalarSettings(): Record<string, ScalarSettings> {
  try {
    return parseJson<Record<string, ScalarSettings>>(localStorage.getItem(STORAGE_KEY) ?? '{}');
  } catch {
    return {};
  }
}

function saveScalarSettings(projectId: string, settings: ScalarSettings) {
  localStorage.setItem(STORAGE_KEY, JSON.stringify({ ...storedScalarSettings(), [projectId]: settings }));
}

type MetricVariant = { metric: string; variant?: string };

function useScalars(projectId: string) {
  return useQuery({
    queryKey: ['project-scalars', projectId],
    queryFn: async () => {
      const project = projectId === '*' ? null : projectId;
      const [tasks, models] = await Promise.all([
        api<{ metrics: MetricVariant[] }>('projects.get_unique_metric_variants', { project, include_subprojects: false }),
        api<{ metrics: MetricVariant[] }>('projects.get_unique_metric_variants', { project, include_subprojects: false, model_metrics: true }),
      ]);
      return [...(tasks.metrics ?? []), ...(models.metrics ?? [])].sort((a, b) => a.metric.localeCompare(b.metric));
    },
  });
}

function SelectField<T extends string>({ label, value, onChange, options }: { label: string; value: T; onChange: (value: T) => void; options: Array<{ value: T; name: string }> }) {
  return (
    <div className="pr-settings-field">
      <span className="pr-settings-field__label">{label}</span>
      <select className="pr-input pr-input--thin" value={value} onChange={(event) => onChange(optionOf(options.map((option) => option.value), event.target.value, value))} aria-label={label}>
        {options.map((option) => <option key={option.value} value={option.value}>{option.name}</option>)}
      </select>
    </div>
  );
}

/** Project settings: name, output destination and scalar chart defaults. */
export function ProjectSettingsDialog({ project, onClose }: { project: ProjectRow; onClose: (saved: boolean) => void }) {
  const invalidate = useInvalidateProjects();
  const readOnly = !project.company?.id;
  const [tab, setTab] = useState<'general' | 'scalars' | 'access'>('general');
  const canManageAccess = useCanManageAccess(project.id);
  const [name, setName] = useState(project.basename ?? shortName(project.name));
  const [destination, setDestination] = useState(project.default_output_destination ?? '');
  const [settings, setSettings] = useState<ScalarSettings>(() => loadScalarSettings(project.id));
  const [settingsChanged, setSettingsChanged] = useState(false);
  const [hiddenChanged, setHiddenChanged] = useState(false);
  const [search, setSearch] = useState('');
  const [saving, startSaving] = useTransition();
  const scalars = useScalars(project.id);
  const [details, setDetails] = useState<ProjectRow | null>(null);

  useEffect(() => {
    const scope = { cancelled: false };
    fireAndForget(async () => {
      const res = await api<{ projects: ProjectRow[] }>('projects.get_all_ex', { id: [project.id], only_fields: ['name', 'default_output_destination', 'company', 'basename'] });
      const found = res.projects?.[0];
      if (scope.cancelled || !found) return;
      setDetails(found);
      setDestination(found.default_output_destination ?? '');
    });
    return () => { scope.cancelled = true; };
  }, [project.id]);

  const parent = locationOf(project.name);
  const original = details?.basename ?? project.basename ?? shortName(project.name);
  const nameError = name.includes('/') ? "Project name can't contain slash (/)" : !name.trim() ? 'Please add name.' : null;
  const destError = destination && !OUTPUT_DEST_PATTERN.test(destination) ? 'Illegal output destination (e.g. s3://bucket. gs://bucket)' : null;
  const generalChanged = name !== original || destination !== (details?.default_output_destination ?? '');
  const generalInvalid = Boolean(nameError) || Boolean(destError);

  const scalarList = useMemo(() => {
    const items = scalars.data ?? [];
    const grouped = new Map([...new Set(items.map((item) => item.metric))].map((metric) => [
      metric,
      settings.groupBy === 'none' ? items.flatMap((item) => (item.metric === metric && item.variant ? [item.variant] : [])) : [],
    ]));
    const term = search.toLowerCase();
    return [...grouped.entries()].filter(([metric, variants]) => !term || metric.toLowerCase().includes(term) || variants.some((v) => v.toLowerCase().includes(term)));
  }, [scalars.data, settings.groupBy, search]);

  const isHidden = (key: string) => settings.hiddenMetricsScalar.includes(key);
  const toggleHidden = (keys: string[], hide: boolean) => {
    setHiddenChanged(true);
    setSettings((current) => {
      const rest = current.hiddenMetricsScalar.filter((key) => !keys.includes(key));
      return { ...current, hiddenMetricsScalar: hide ? [...rest, ...keys] : rest };
    });
  };
  const update = (changes: Partial<ScalarSettings>) => { setSettingsChanged(true); setSettings((current) => ({ ...current, ...changes })); };

  const save = () => startSaving(async () => {
    try {
      if (generalChanged) {
        await api('projects.update', {
          project: project.id,
          name: `${parent === PROJECTS_ROOT ? '' : `${parent}/`}${name}`,
          default_output_destination: destination === '' ? null : destination,
        });
        toast(`${name} has been updated successfully in ${parent}`);
      }
      if (settingsChanged || hiddenChanged) saveScalarSettings(project.id, { ...settings, projectLevel: true });
      await invalidate();
      onClose(true);
    } catch (error) {
      toast(`Project update failed: ${errorMessage(error)}`, 'error');
    }
  });

  const canSave = !readOnly && !generalInvalid && (generalChanged || settingsChanged || hiddenChanged) && !saving;
  const smoothLabel = settings.smoothType === 'gaussian' ? 'Kernel' : settings.smoothType === 'runningAverage' ? 'Window size' : 'Alpha';
  const sliderProps = settings.smoothType === 'gaussian' ? { min: 3, max: 15, step: 2 } : settings.smoothType === 'runningAverage' ? { min: 3, max: 35, step: 2 } : { min: 0, max: 0.999, step: 0.001 };

  return (
    <Modal title={`PROJECT SETTINGS: "${project.name}"`} iconClass="al-ico-projects" width={760} onClose={() => onClose(false)}>
      <div className="pr-tabs" role="tablist">
        <button type="button" role="tab" aria-selected={tab === 'general'} className={`pr-tab${tab === 'general' ? ' pr-tab--active' : ''}`} onClick={() => setTab('general')}>
          GENERAL{generalInvalid ? <span className="pr-invalid-dot" /> : null}
        </button>
        <button type="button" role="tab" aria-selected={tab === 'scalars'} className={`pr-tab${tab === 'scalars' ? ' pr-tab--active' : ''}`} onClick={() => setTab('scalars')}>SCALAR VIEW DEFAULTS</button>
        {canManageAccess ? <button type="button" role="tab" aria-selected={tab === 'access'} className={`pr-tab${tab === 'access' ? ' pr-tab--active' : ''}`} onClick={() => setTab('access')}>ACCESS</button> : null}
      </div>
      {tab === 'general' ? (
        <div className="pr-form pr-form--tab">
          <OutlinedField label="Project name" error={nameError}>
            <input className="pr-input" value={name} disabled={readOnly} onChange={(event) => setName(event.target.value)} aria-label="Project name" />
          </OutlinedField>
          <OutlinedField label="Project path">
            <input className="pr-input" value={parent} disabled aria-label="Project path" />
          </OutlinedField>
          <OutlinedField label="Default output destination" error={destError}>
            <input className="pr-input" value={destination} disabled={readOnly} onChange={(event) => setDestination(event.target.value)} aria-label="Default output destination" />
          </OutlinedField>
        </div>
      ) : tab === 'access' ? (
        <ProjectAccessTab project={{ id: project.id, name: project.name }} />
      ) : (
        <div className="pr-settings">
          <SelectField label="Group by" value={settings.groupBy} onChange={(value) => update({ groupBy: value })} options={[{ value: 'metric', name: 'Metric' }, { value: 'none', name: 'None' }]} />
          <SelectField label="Horizontal Axis" value={settings.xAxisType} onChange={(value) => update({ xAxisType: value })} options={[{ value: 'iter', name: 'Iterations' }, { value: 'timestamp', name: 'Time from start' }, { value: 'iso_time', name: 'Wall time' }]} />
          <SelectField label="Smoothing" value={settings.smoothType} onChange={(value) => update({ smoothType: value, ...(value !== 'gaussian' ? { smoothSigma: 2 } : {}) })} options={[{ value: 'exponential', name: 'Exp. Moving Average' }, { value: 'runningAverage', name: 'Running Average' }, { value: 'gaussian', name: 'Gaussian' }, { value: 'any', name: 'No Smoothing' }]} />
          {settings.smoothType !== 'any' ? (
            <>
              <div className="pr-settings-field">
                <span className="pr-settings-field__label">{smoothLabel}</span>
                <div className="pr-slider"><input type="range" {...sliderProps} value={settings.smoothWeight} onChange={(event) => update({ smoothWeight: Number(event.target.value) })} /><span>{settings.smoothWeight}</span></div>
              </div>
              {settings.smoothType === 'gaussian' ? (
                <div className="pr-settings-field">
                  <span className="pr-settings-field__label">Sigma</span>
                  <div className="pr-slider"><input type="range" min={0.5} max={3} step={0.1} value={settings.smoothSigma} onChange={(event) => update({ smoothSigma: Number(event.target.value) })} /><span>{settings.smoothSigma}</span></div>
                </div>
              ) : null}
              <label className="pr-settings-field pr-settings-field--toggle">
                <span className="pr-settings-field__label">Show Originals</span>
                <input type="checkbox" checked={settings.showOriginals} onChange={(event) => update({ showOriginals: event.target.checked })} />
              </label>
            </>
          ) : null}
          <div className="pr-scalars">
            <div className="pr-scalars__title">Default Scalars <span className="al-icon al-ico-info-circle sm" title="Control which metrics to display by default when viewing project's tasks/models scalars" /></div>
            <input className="pr-input pr-input--thin" placeholder="Search" value={search} onChange={(event) => setSearch(event.target.value)} aria-label="Search scalars" />
            <div className="pr-scalars__list">
              {scalarList.length === 0 ? <div className="pr-scalars__empty">{scalars.isLoading ? 'Loading…' : 'No scalars'}</div> : null}
              {scalarList.map(([metric, variants]) => (
                <div key={metric}>
                  <label className="pr-scalars__row">
                    <input type="checkbox" checked={!isHidden(metric)} onChange={(event) => toggleHidden([metric, ...variants.map((v) => `${metric}${v}`)], !event.target.checked)} />
                    <span>{metric}</span>
                  </label>
                  {variants.map((variant) => (
                    <label className="pr-scalars__row pr-scalars__row--variant" key={variant}>
                      <input type="checkbox" checked={!isHidden(metric) && !isHidden(`${metric}${variant}`)} onChange={(event) => toggleHidden([`${metric}${variant}`], !event.target.checked)} />
                      <span>{variant}</span>
                    </label>
                  ))}
                </div>
              ))}
            </div>
          </div>
        </div>
      )}
      <div className="pr-form__actions pr-form__actions--row">
        <Button variant="outlined" onClick={() => onClose(false)} data-id="Cancel">CANCEL</Button>
        <Button variant="primary" disabled={!canSave} onClick={() => void save()} data-id="Save">SAVE</Button>
      </div>
    </Modal>
  );
}

