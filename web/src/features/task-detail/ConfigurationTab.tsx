import { useEffect, useMemo, useState } from 'react';
import { useNavigate } from 'react-router-dom';
import { api } from '../../lib/api';
import { useTaskDetailContext } from './context';
import { TextEditModal } from './dialogs';
import { isEditable, isExample, useTaskMutation } from './api';
import type { HyperParam, TaskFull } from './api';
import { ConfirmModal, EditableSection, Icon, LabeledRow, ScrollTextarea, SectionHeader } from './widgets';
import { errorMessage } from '../../lib/json';

const SECTION_LABELS: Record<string, string> = { _legacy: 'General', properties: 'User Properties', design: 'General' };
const label = (section: string) => SECTION_LABELS[section] ?? section;

type Row = { id: number; name: string; value: string; type?: string; description?: string };

function CollapsibleGroup({ title, children }: { title: string; children: React.ReactNode }) {
  const [open, setOpen] = useState(true);
  return (
    <div className="td-group">
      <button type="button" className="td-group__header" onClick={() => setOpen((v) => !v)}>
        <span>{title}</span>
        <Icon name="ico-chevron-up" className={open ? '' : 'is-collapsed'} />
      </button>
      {open ? children : null}
    </div>
  );
}

function HyperParamSection({ task, section, editable }: { task: TaskFull; section: string; editable: boolean }) {
  const navigate = useNavigate();
  const { basePath } = useTaskDetailContext();
  const params = useMemo(() => Object.values(task.hyperparams?.[section] ?? {}).sort((a, b) => a.name.localeCompare(b.name)), [task.hyperparams, section]);
  const [editing, setEditing] = useState(false);
  const [rows, setRows] = useState<Row[]>([]);
  const [search, setSearch] = useState('');
  const [viewing, setViewing] = useState<null | { row: Row; readOnly: boolean }>(null);
  const [error, setError] = useState('');
  const [searchOpen, setSearchOpen] = useState(false);
  const mutation = useTaskMutation(task.id, async (input: { hyperparams: Row[] }) => {
    if (input.hyperparams.length) {
      await api('tasks.edit_hyper_params', {
        task: task.id,
        hyperparams: input.hyperparams.map((row) => ({ section, name: row.name, value: row.value, ...(row.type ? { type: row.type } : {}), ...(row.description ? { description: row.description } : {}) })),
        replace_hyperparams: 'section',
      });
    } else {
      await api('tasks.delete_hyper_params', { task: task.id, hyperparams: [{ section }] });
    }
  });

  useEffect(() => { setEditing(false); setSearch(''); setError(''); }, [section, task.id]);

  const start = () => {
    setRows(params.map((p, i) => ({ id: i, name: p.name, value: p.value ?? '', type: p.type, description: p.description })));
    setEditing(true);
  };
  const names = rows.map((r) => r.name);
  const invalid = rows.some((r, i) => !r.name.length || /[.$ ]/.test(r.name) || names.indexOf(r.name) !== i);
  const save = () => {
    setError('');
    mutation.mutate({ hyperparams: rows }, {
      onSuccess: () => {
        setEditing(false);
        if (!rows.length) navigate(`${basePath}/hyper-params`);
      },
      onError: (err) => setError(errorMessage(err)),
    });
  };
  const filtered = params.filter((p) => !search || p.name.includes(search) || (p.value ?? '').includes(search));

  return (
    <EditableSection
      className="td-light"
      editable={editable}
      editing={editing}
      saving={mutation.isPending}
      disableSave={invalid}
      onEdit={start}
      onCancel={() => setEditing(false)}
      onSave={save}
      extraButtons={null}
    >
      <SectionHeader label={label(section).toUpperCase()} />
      {error ? <div className="td-error">{error}</div> : null}
      {!editing ? (
        <div className={`td-search-inline ${searchOpen || search ? 'is-open' : ''}`} onMouseEnter={() => setSearchOpen(true)} onMouseLeave={() => setSearchOpen(false)}>
          <Icon name="search" />
          <input value={search} placeholder="Search" onChange={(e) => setSearch(e.target.value)} />
        </div>
      ) : null}
      {editing ? (
        <div className="td-params-form">
          {rows.map((row, index) => (
            <div className="td-params-form__row" key={row.id}>
              <input className="td-input" placeholder="Parameter" data-id="parameterField" value={row.name} onChange={(e) => setRows(rows.map((r) => (r.id === row.id ? { ...r, name: e.target.value } : r)))} />
              <div className="td-params-form__value">
                <input className="td-input" placeholder="Value" data-id="valueField" value={row.value} onChange={(e) => setRows(rows.map((r) => (r.id === row.id ? { ...r, value: e.target.value } : r)))} />
                {row.value.length > 24 ? <button type="button" className="td-icon-btn td-icon-btn--sm" onClick={() => setViewing({ row, readOnly: false })} aria-label="Edit value"><Icon name="edit" /></button> : null}
              </div>
              <button type="button" className="td-icon-btn" data-id="deleteUserProperty" onClick={() => setRows(rows.filter((_, i) => i !== index))} aria-label="Remove parameter"><Icon name="trash" /></button>
              {!row.name.length || names.indexOf(row.name) !== index || /[.$ ]/.test(row.name) ? (
                <span className="td-field-error">{!row.name.length ? 'Required' : names.indexOf(row.name) !== index ? 'key already exists' : '.(dot) $(dollar) and space are not allowed in parameter key.'}</span>
              ) : null}
            </div>
          ))}
          <button type="button" className="td-btn td-btn--stroked" onClick={() => setRows([...rows, { id: Math.max(-1, ...rows.map((r) => r.id)) + 1, name: '', value: '' }])}>
            <Icon name="plus" data-id="AddParamterButton" />ADD PARAMETER
          </button>
        </div>
      ) : (
        <div className="td-params-table">
          {filtered.map((param: HyperParam) => (
            <div className="td-params-table__row" key={param.name} onDoubleClick={() => (param.value ?? '').length >= 150 ? setViewing({ row: { id: 0, name: param.name, value: param.value ?? '' }, readOnly: true }) : undefined}>
              <span className="td-ellipsis td-params-table__name" title={param.name}>{param.name}</span>
              <span className="td-params-table__value">
                <span className="td-ellipsis" title={param.value}>{param.value}</span>
                {(param.value ?? '').length >= 150 ? (
                  <button type="button" className="td-icon-btn td-icon-btn--sm" aria-label="View all" onClick={() => setViewing({ row: { id: 0, name: param.name, value: param.value ?? '' }, readOnly: true })}><Icon name="line-expand" /></button>
                ) : null}
              </span>
              {param.type && param.type !== 'legacy' || param.description ? (
                <span className="td-params-table__desc" title={`${param.type ? `Type: ${param.type}\n` : ''}${param.description ?? ''}`}><Icon name="description" /></span>
              ) : null}
            </div>
          ))}
          {!filtered.length ? <div className="td-no-changes">{params.length ? 'No matching parameters' : 'No parameters'}</div> : null}
        </div>
      )}
      {viewing ? (
        <TextEditModal
          title={`${viewing.readOnly ? 'VIEW' : 'EDIT'} PARAMETER: "${viewing.row.name}"`}
          value={viewing.row.value}
          readOnly={viewing.readOnly}
          onClose={() => setViewing(null)}
          onSave={(value) => setRows(rows.map((r) => (r.id === viewing.row.id ? { ...r, value } : r)))}
        />
      ) : null}
    </EditableSection>
  );
}

function ConfigObjectSection({ task, name, editable }: { task: TaskFull; name: string; editable: boolean }) {
  const config = task.configuration?.[name];
  const [dialog, setDialog] = useState(false);
  const [clear, setClear] = useState(false);
  const mutation = useTaskMutation(task.id, (value: string) => api('tasks.edit_configuration', {
    task: task.id,
    configuration: [{ name, value, type: config?.type, description: config?.description }],
  }));
  return (
    <>
      <EditableSection editable={false} editing={false} onEdit={() => undefined} onCancel={() => undefined} onSave={() => undefined}>
        <SectionHeader label={label(name).toUpperCase()} />
        <LabeledRow label="TYPE">{config?.type === 'legacy' ? '' : config?.type}</LabeledRow>
        <LabeledRow label="DESCRIPTION">{config?.description}</LabeledRow>
      </EditableSection>
      <EditableSection
        className="td-grow"
        editable={editable}
        editing={false}
        hideEditButton={Boolean(config?.value)}
        onEdit={() => setDialog(true)}
        onCancel={() => undefined}
        onSave={() => undefined}
        extraButtons={config?.value ? (
          <>
            <button type="button" className="td-btn td-btn--stroked" onClick={() => setDialog(true)}>EDIT</button>
            <button type="button" className="td-btn td-btn--stroked" onClick={() => setClear(true)}>CLEAR</button>
          </>
        ) : null}
      >
        <SectionHeader label="CONFIGURATION OBJECT" />
        <ScrollTextarea value={config?.value} emptyMessage="No changes logged" />
      </EditableSection>
      {dialog ? <TextEditModal title="EDIT CONFIGURATION OBJECT" value={config?.value ?? ''} onClose={() => setDialog(false)} onSave={(value) => mutation.mutate(value)} /> : null}
      {clear ? (
        <ConfirmModal title="Clear configuration object" body="Are you sure you want to clear the entire contents of the configuration object?" yes="Clear" no="Keep" icon="al-ico-trash" onClose={() => setClear(false)} onYes={() => mutation.mutate('')} />
      ) : null}
    </>
  );
}

/** Task hyper-parameters and configuration objects tab. */
export function ConfigurationTab({ task, segments }: { task: TaskFull; segments: string[] }) {
  const { basePath, minimized } = useTaskDetailContext();
  const navigate = useNavigate();
  const editable = isEditable(task);
  const example = isExample(task);
  const hyperparams = task.hyperparams ?? {};
  const sections = Object.keys(hyperparams).filter((key) => key !== 'properties' && Object.keys(hyperparams[key] ?? {}).length > 0).sort((a, b) => a.localeCompare(b));
  const configs = Object.keys(task.configuration ?? {});

  const kind = segments[0] === 'configuration' ? 'configuration' : segments[0] === 'hyper-param' ? 'hyper-param' : null;
  const selected = segments[1] ? decodeURIComponent(segments[1]) : null;
  const first = sections[0] ?? 'properties';

  useEffect(() => {
    if (!kind) navigate(`${basePath}/hyper-params/hyper-param/${encodeURIComponent(first)}`, { replace: true });
  }, [kind, first, basePath, navigate]);

  const go = (path: string) => { navigate(`${basePath}/hyper-params/${path}`); };
  const item = (key: string, text: string, path: string, active: boolean) => (
    <button type="button" key={key} className={`td-nav-item ${active ? 'is-selected' : ''}`} onClick={() => go(path)} data-id={key}>
      <Icon name="data-audit" />
      <span className="td-ellipsis">{text}</span>
    </button>
  );

  return (
    <div className="td-split">
      <aside className={`td-split__nav ${minimized ? '' : 'td-split__nav--wide'}`}>
        <CollapsibleGroup title="USER PROPERTIES">
          {item('properties', 'Properties', 'hyper-param/properties', kind === 'hyper-param' && selected === 'properties')}
        </CollapsibleGroup>
        {sections.length ? (
          <CollapsibleGroup title="HYPERPARAMETERS">
            {sections.map((section) => item(`hp-${section}`, label(section), `hyper-param/${encodeURIComponent(section)}`, kind === 'hyper-param' && selected === section))}
          </CollapsibleGroup>
        ) : null}
        {configs.length ? (
          <CollapsibleGroup title="CONFIGURATION OBJECTS">
            {configs.map((name) => item(`cfg-${name}`, label(name), `configuration/${encodeURIComponent(name)}`, kind === 'configuration' && selected === name))}
          </CollapsibleGroup>
        ) : null}
      </aside>
      <div className="td-split__content">
        {kind === 'hyper-param' && selected ? <HyperParamSection task={task} section={selected} editable={selected === 'properties' ? !example : editable} /> : null}
        {kind === 'configuration' && selected ? <ConfigObjectSection task={task} name={selected} editable={editable} /> : null}
      </div>
    </div>
  );
}
