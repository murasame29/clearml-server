import { useState, useTransition } from 'react';
import { NavLink, Navigate, useParams } from 'react-router-dom';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { api } from '../lib/api';
import { useAuth } from '../lib/auth';
import { formatRelative } from '../lib/format';
import { usePreferences, type Preferences, type S3Credential } from '../lib/preferences';
import { useServerInfo } from '../hooks';
import { useRowKeys } from '../lib/uid';
import { Button, ErrorBanner, Modal, QueryBoundary } from '../components/ui';
import { fireAndForget } from '../lib/async';

const sections = [
  { id: 'profile', label: 'Profile' },
  { id: 'webapp-configuration', label: 'Configuration' },
  { id: 'workspace-configuration', label: 'Workspace' },
];

type Credential = { access_key: string; label?: string; last_used?: string; last_used_from?: string };
type NewCredential = { access_key: string; secret_key: string };

function Footer() {
  const server = useServerInfo();
  const build = server.data ? `${server.data.version}-${server.data.build}` : '—';
  return (
    <footer className="settings-footer">
      <div className="version">{`WebApp: ${build} • Server: ${build} • API: ${server.data?.api_version ?? '—'}`}</div>
    </footer>
  );
}

function ProfileSection() {
  const { user } = useAuth();
  const queryClient = useQueryClient();
  const [editing, setEditing] = useState(false);
  const [name, setName] = useState(user?.name ?? '');
  const [error, setError] = useState<unknown>(null);
  const [copied, setCopied] = useState(false);

  const save = async () => {
    if (name.trim().length < 2 || !user) return;
    try {
      await api('users.update', { user: user.id, name: name.trim() });
      setEditing(false);
      await queryClient.invalidateQueries();
      window.location.reload();
    } catch (caught) {
      setError(caught);
    }
  };

  return (
    <div className="profile-section">
      <ErrorBanner error={error} />
      <div className="profile-card">
        <div className="profile-avatar" />
        <div className="profile-name">
          {editing ? (
            <div className="profile-edit">
              <input className="input" value={name} autoFocus aria-label="Name" onChange={(event) => setName(event.target.value)} onKeyDown={(event) => { if (event.key === 'Enter') void save(); if (event.key === 'Escape') setEditing(false); }} />
              <Button variant="icon" aria-label="Save name" onClick={() => void save()} disabled={name.trim().length < 2}><span className="al-ico-success" /></Button>
              <Button variant="icon" aria-label="Cancel editing" onClick={() => { setEditing(false); setName(user?.name ?? ''); }}><span className="al-ico-dialog-x" /></Button>
            </div>
          ) : (
            <button className="profile-name__value" onClick={() => setEditing(true)} title="Edit name">{user?.name || '—'}<span className="al-ico-edit profile-name__edit" /></button>
          )}
          <button className="id-badge" onClick={() => fireAndForget(async () => { await navigator.clipboard?.writeText(user?.id ?? ''); setCopied(true); })} title={`Copy user ID\n${user?.id ?? ''}`} aria-label="Copy user ID"><svg xmlns="http://www.w3.org/2000/svg" width="22" height="18" viewBox="0 0 22 18" aria-hidden="true"><rect className="id-rect" width="22" height="18" /><path className="id-text" d="M6,5h2v8h-2V5ZM16,8.5v1c0,1.93-1.57,3.5-3.5,3.5h-3.5V5h3.5c1.93,0,3.5,1.57,3.5,3.5ZM14,8.5c0-.83-.67-1.5-1.5-1.5h-1.5v4h1.5c.83,0,1.5-.67,1.5-1.5v-1Z" /></svg></button>
        </div>
        {copied ? <span className="cell-secondary" role="status">Copied to clipboard</span> : null}
      </div>
    </div>
  );
}

const toggles: { key: keyof Preferences; label: string; icon?: string; info?: string }[] = [
  { key: 'showHidden', label: 'Show Hidden Projects', icon: 'al-ico-ghost' },
  { key: 'hideExamples', label: "Don't show ClearML examples" },
  { key: 'hideProTips', label: "Don't show pro tips periodically" },
  { key: 'hideEnterpriseFeatures', label: "Don't show Enterprise Features" },
  { key: 'blockUserScript', label: "Block running user's scripts in the browser", info: 'Block any user and 3rd party scripts from running anywhere in the WebApp. Note: Disabling this protection may compromise the security of your WebApp.' },
  { key: 'hideRedactedArguments', label: 'Hide specific container arguments', info: 'Redact the values for the specified container arguments in task information.' },
];

function UsageStatsToggle() {
  const queryClient = useQueryClient();
  const stats = useQuery({
    queryKey: ['report-stats-option'],
    queryFn: () => api<{ enabled: boolean; supported: boolean }>('server.report_stats_option', {}),
  });
  if (!stats.data?.supported) return null;
  return (
    <div className="preference">
      <label className="switch">
        <input
          type="checkbox"
          checked={stats.data.enabled}
          onChange={(event) => { const enabled = event.target.checked; fireAndForget(async () => { await api('server.report_stats_option', { enabled }); await queryClient.invalidateQueries({ queryKey: ['report-stats-option'] }); }); }}
        />
        <span className="switch__track" />
        <span className="switch__label">Send anonymous usage data (Global setting)</span>
      </label>
    </div>
  );
}

function RedactedArgumentsModal({ initial, onClose, onSave }: { initial: { key: string }[]; onClose: () => void; onSave: (value: { key: string }[]) => void }) {
  const [rows, setRows] = useState(initial.map((row) => row.key));
  const rowKeys = useRowKeys(rows.length);
  const valid = rows.every((row) => row.trim());
  return (
    <Modal
      title="Hide Container Arguments"
      onClose={onClose}
      actions={<><Button onClick={onClose}>Cancel</Button><Button variant="primary" disabled={!valid} onClick={() => onSave(rows.map((key) => ({ key: key.trim() })))}>Save</Button></>}
    >
      <p className="cell-secondary">Hide values of the following container arguments.</p>
      {rows.map((row, index) => (
        <div className="row-field" key={rowKeys.keys[index]}>
          <input className="input" aria-label={`Argument ${index + 1}`} value={row} onChange={(event) => setRows(rows.map((value, i) => (i === index ? event.target.value : value)))} />
          <Button variant="icon" aria-label="Remove argument" onClick={() => { rowKeys.remove(index); setRows(rows.filter((_, i) => i !== index)); }}><span className="al-ico-trash" /></Button>
        </div>
      ))}
      <Button onClick={() => setRows([...rows, ''])}>+ Add argument</Button>
    </Modal>
  );
}

const emptyS3: S3Credential = { Bucket: '', Key: '', Secret: '', Token: '', Region: '', Endpoint: '' };
const S3_FIELDS: (keyof S3Credential)[] = ['Bucket', 'Key', 'Secret', 'Token', 'Region', 'Endpoint'];

function S3AccessModal({ initial, onClose, onSave }: { initial: S3Credential[]; onClose: () => void; onSave: (value: S3Credential[]) => void }) {
  const [rows, setRows] = useState<S3Credential[]>(initial.length ? initial : [{ ...emptyS3 }]);
  const rowKeys = useRowKeys(rows.length);
  const set = (index: number, key: keyof S3Credential, value: string) => setRows(rows.map((row, i) => (i === index ? { ...row, [key]: value } : row)));
  return (
    <Modal
      title="WEB APP CLOUD ACCESS"
      onClose={onClose}
      actions={<><Button onClick={onClose}>Cancel</Button><Button variant="primary" onClick={() => onSave(rows.filter((row) => row.Bucket.trim()))}>Save</Button></>}
    >
      <table className="data-table s3-table">
        <thead><tr><th>Bucket</th><th>Key</th><th>Secret / SAS</th><th>Token</th><th>AWS Region</th><th>Host (Endpoint)</th><th /></tr></thead>
        <tbody>
          {rows.map((row, index) => (
            <tr key={rowKeys.keys[index]}>
              {S3_FIELDS.map((key) => (
                <td key={key}>
                  <input className="input" aria-label={`${key} ${index + 1}`} type={key === 'Secret' || key === 'Token' ? 'password' : 'text'} value={row[key]} onChange={(event) => set(index, key, event.target.value)} />
                  {key === 'Endpoint' && row.Endpoint.startsWith('http://') ? <span className="cell-secondary" title="Insecure endpoint">⚠</span> : null}
                </td>
              ))}
              <td><Button variant="icon" aria-label="Remove access key" onClick={() => { rowKeys.remove(index); setRows(rows.filter((_, i) => i !== index)); }}><span className="al-ico-trash" /></Button></td>
            </tr>
          ))}
        </tbody>
      </table>
      <Button onClick={() => setRows([...rows, { ...emptyS3 }])}>+ Add Access Keys</Button>
    </Modal>
  );
}

function ConfigurationSection() {
  const [prefs, update, loaded] = usePreferences();
  const [redactedOpen, setRedactedOpen] = useState(false);
  const [s3Open, setS3Open] = useState(false);
  const [error, setError] = useState<unknown>(null);
  const save = (patch: Partial<Preferences>) => fireAndForget(() => update(patch), setError);

  return (
    <div className="settings-section">
      <ErrorBanner error={error} />
      <h3 className="settings-title settings-title--header">USER PREFERENCES</h3>
      {!loaded ? <p className="cell-secondary">Loading…</p> : (
        <div className="preferences">
          <UsageStatsToggle />
          {toggles.map((toggle) => (
            <div className="preference" key={toggle.key}>
              <label className="switch">
                <input type="checkbox" checked={Boolean(prefs[toggle.key])} onChange={(event) => save({ [toggle.key]: event.target.checked })} />
                <span className="switch__track" />
                <span className="switch__label">{toggle.label}</span>
              </label>
              {toggle.icon ? <span className={`preference__icon ${toggle.icon}`} /> : null}
              {toggle.info ? <span className="preference__info al-ico-info-circle" title={toggle.info} /> : null}
              {toggle.key === 'hideRedactedArguments' ? <button className="link-button" onClick={() => setRedactedOpen(true)}>Edit</button> : null}
            </div>
          ))}
        </div>
      )}
      <h3 className="settings-title settings-title--cloud">WEB APP CLOUD ACCESS <span className="preference__info al-ico-info-circle" title="Local, browser cached, access tokens that allow the WebApp to access your cloud storage." /></h3>
      {prefs.s3Credentials.length ? (
        <table className="data-table s3-table">
          <thead><tr><th>Bucket</th><th>Key</th><th>AWS Region</th><th>Host (Endpoint)</th></tr></thead>
          <tbody>{prefs.s3Credentials.map((row) => <tr key={row.Bucket}><td>{row.Bucket}</td><td>{row.Key}</td><td>{row.Region || '—'}</td><td>{row.Endpoint || '—'}</td></tr>)}</tbody>
        </table>
      ) : null}
      <button className="add-button" onClick={() => setS3Open(true)}><span className="al-ico-add" />Add Access Keys</button>
      {redactedOpen ? <RedactedArgumentsModal initial={prefs.redactedArguments} onClose={() => setRedactedOpen(false)} onSave={(value) => { save({ redactedArguments: value }); setRedactedOpen(false); }} /> : null}
      {s3Open ? <S3AccessModal initial={prefs.s3Credentials} onClose={() => setS3Open(false)} onSave={(value) => { save({ s3Credentials: value }); setS3Open(false); }} /> : null}
    </div>
  );
}

function WorkspaceSection() {
  const queryClient = useQueryClient();
  const [labelEditor, setLabelEditor] = useState<{ mode: 'create' } | { mode: 'edit'; accessKey: string } | null>(null);
  const [labelValue, setLabelValue] = useState('');
  const [saving, startSaving] = useTransition();
  const [newCredential, setNewCredential] = useState<(NewCredential & { label?: string }) | null>(null);
  const [error, setError] = useState<unknown>(null);
  const [copied, setCopied] = useState('');
  const credentials = useQuery({
    queryKey: ['credentials'],
    queryFn: async () => (await api<{ credentials: Credential[] }>('auth.get_credentials', {})).credentials ?? [],
  });
  const origin = window.location.origin;
  const apiHost = `${origin}/api`;
  const filesHost = `${origin}/files`;

  const copy = async (label: string, value: string) => {
    try { await navigator.clipboard.writeText(value); setCopied(label); } catch (caught) { setError(caught); }
  };

  const saveLabel = () => startSaving(async () => {
    if (!labelEditor) return;
    setError(null);
    try {
      if (labelEditor.mode === 'create') {
        const data = await api<{ credentials: NewCredential }>('auth.create_credentials', { label: labelValue.trim() || undefined });
        setNewCredential({ ...data.credentials, label: labelValue.trim() });
        setCopied('');
      } else {
        await api('auth.edit_credentials', { access_key: labelEditor.accessKey, label: labelValue.trim() });
      }
      setLabelEditor(null);
      await queryClient.invalidateQueries({ queryKey: ['credentials'] });
    } catch (caught) {
      setError(caught);
    }
  });

  const revoke = async (accessKey: string) => {
    if (!window.confirm(`Revoke access key ${accessKey}?`)) return;
    try {
      await api('auth.revoke_credentials', { access_key: accessKey });
      await queryClient.invalidateQueries({ queryKey: ['credentials'] });
    } catch (caught) {
      setError(caught);
    }
  };

  const conf = newCredential ? `api {\n  web_server: ${origin}\n  api_server: ${apiHost}\n  files_server: ${filesHost}\n  credentials {\n    "access_key" = "${newCredential.access_key}"\n    "secret_key" = "${newCredential.secret_key}"\n  }\n}` : '';
  const jupyter = newCredential ? `%env CLEARML_WEB_HOST=${origin}\n%env CLEARML_API_HOST=${apiHost}\n%env CLEARML_FILES_HOST=${filesHost}\n%env CLEARML_API_ACCESS_KEY=${newCredential.access_key}\n%env CLEARML_API_SECRET_KEY=${newCredential.secret_key}` : '';

  return (
    <div className="settings-section">
      <ErrorBanner error={error} />
      <h3 className="settings-title settings-title--plain">API CREDENTIALS <span className="preference__info al-ico-info-circle" title="Key/secret credential pairs for ClearML SDK and agents." /></h3>
      <QueryBoundary loading={credentials.isLoading} error={credentials.error}>
        <table className="data-table credentials-table">
          <thead><tr><th>LABEL</th><th>KEY</th><th>LAST USED</th><th>WORKER/IP</th><th /></tr></thead>
          <tbody>
            {(credentials.data ?? []).map((credential) => (
              <tr key={credential.access_key}>
                <td>{credential.label || ''}</td>
                <td><code>{credential.access_key}</code></td>
                <td>{credential.last_used ? formatRelative(credential.last_used) : 'Never'}</td>
                <td>{credential.last_used_from || 'Not available'}</td>
                <td className="row-actions">
                  <Button variant="icon" aria-label={`Edit label ${credential.access_key}`} title="Edit label" onClick={() => { setLabelValue(credential.label ?? ''); setLabelEditor({ mode: 'edit', accessKey: credential.access_key }); }}><span className="al-ico-edit" /></Button>
                  <Button variant="icon" aria-label={`Revoke ${credential.access_key}`} title="Revoke" onClick={() => void revoke(credential.access_key)}><span className="al-ico-trash" /></Button>
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </QueryBoundary>
      <button className="add-button" onClick={() => { setLabelValue(''); setLabelEditor({ mode: 'create' }); }}><span className="al-ico-add" />Create new credentials</button>
      {labelEditor ? (
        <Modal
          title={labelEditor.mode === 'create' ? 'Create new credentials' : 'Edit credential label'}
          onClose={() => setLabelEditor(null)}
          actions={<><Button onClick={() => setLabelEditor(null)}>Cancel</Button><Button variant="primary" onClick={() => void saveLabel()} disabled={saving}>{saving ? 'Saving…' : labelEditor.mode === 'create' ? 'Create' : 'Save'}</Button></>}
        >
          <label className="field">
            <span>Label</span>
            <input className="input" aria-label="Credential label" value={labelValue} autoFocus placeholder="e.g. training-server" onChange={(event) => setLabelValue(event.target.value)} onKeyDown={(event) => { if (event.key === 'Enter') void saveLabel(); }} />
          </label>
        </Modal>
      ) : null}
      {newCredential ? (
        <Modal title="NEW CREDENTIALS" onClose={() => setNewCredential(null)} actions={<Button variant="primary" onClick={() => setNewCredential(null)}>Done</Button>}>
          <p>{newCredential.label ? `${newCredential.label} credentials` : 'New credentials'} created. Copy the secret key now; it will not be shown again.</p>
          <label className="field"><span>Access key</span><input className="input" aria-label="Access key" readOnly value={newCredential.access_key} /></label>
          <label className="field"><span>Secret key</span><input className="input" aria-label="Secret key" readOnly value={newCredential.secret_key} /></label>
          <h4 className="settings-subtitle">clearml.conf</h4>
          <pre className="code-block">{conf}</pre>
          <Button variant="outlined" onClick={() => void copy('clearml.conf', conf)}>Copy to clipboard</Button>
          <h4 className="settings-subtitle">Jupyter Notebook</h4>
          <pre className="code-block">{jupyter}</pre>
          <Button variant="outlined" onClick={() => void copy('Jupyter', jupyter)}>Copy to clipboard</Button>
          {copied ? <p className="cell-secondary" role="status">{copied} copied to clipboard.</p> : null}
        </Modal>
      ) : null}
    </div>
  );
}

/** Settings: profile, configuration and workspace. */
export function SettingsPage() {
  const { section } = useParams<{ section?: string }>();
  if (!section || !sections.some((item) => item.id === section)) return <Navigate to="/settings/profile" replace />;
  return (
    <div className="settings-container">
      <nav className="settings-drawer" aria-label="Settings navigation">
        {sections.map((item) => (
          <NavLink key={item.id} to={`/settings/${item.id}`} className={({ isActive }) => `settings-nav-item${isActive ? ' active' : ''}`}>
            {item.label}
          </NavLink>
        ))}
      </nav>
      <div className="settings-content">
        <div className="settings-body">
          {section === 'profile' ? <ProfileSection /> : null}
          {section === 'webapp-configuration' ? <ConfigurationSection /> : null}
          {section === 'workspace-configuration' ? <WorkspaceSection /> : null}
        </div>
        <Footer />
      </div>
    </div>
  );
}
