import { useState } from 'react';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { Copy, KeyRound, LogOut, Plus, Trash2 } from 'lucide-react';
import { useNavigate } from 'react-router-dom';
import { api } from '../lib/api';
import { useAuth } from '../lib/auth';
import { useServerInfo } from '../hooks';
import { Button, ErrorBanner, Modal, PageHeader, QueryBoundary, Tabs } from '../components/ui';

type SettingsTab = 'profile' | 'credentials' | 'server';
type Credential = { access_key: string; label?: string; last_used?: string; last_used_from?: string };
type NewCredential = { access_key: string; secret_key: string };
type LabelEditor = { mode: 'create' } | { mode: 'edit'; accessKey: string };

export function SettingsPage() {
  const { user, logout } = useAuth();
  const navigate = useNavigate();
  const queryClient = useQueryClient();
  const [tab, setTab] = useState<SettingsTab>('profile');
  const [creating, setCreating] = useState(false);
  const [revoking, setRevoking] = useState('');
  const [newCredential, setNewCredential] = useState<NewCredential | null>(null);
  const [credentialError, setCredentialError] = useState<unknown>(null);
  const [copied, setCopied] = useState('');
  const [labelEditor, setLabelEditor] = useState<LabelEditor | null>(null);
  const [labelValue, setLabelValue] = useState('');
  const server = useServerInfo();
  const credentials = useQuery({
    queryKey: ['credentials'],
    queryFn: async () => (await api<{ credentials: Credential[] }>('auth.get_credentials', {})).credentials ?? [],
  });

  const copy = async (label: string, value: string) => {
    try {
      await navigator.clipboard.writeText(value);
      setCopied(label);
      setCredentialError(null);
    } catch (caught) {
      setCredentialError(caught);
    }
  };

  const createCredential = async (label: string) => {
    setCreating(true);
    setCredentialError(null);
    try {
      const data = await api<{ credentials: NewCredential }>('auth.create_credentials', {
        label: label.trim() || undefined,
      });
      setNewCredential(data.credentials);
      setCopied('');
      setLabelEditor(null);
      await queryClient.invalidateQueries({ queryKey: ['credentials'] });
    } catch (caught) {
      setCredentialError(caught);
    } finally {
      setCreating(false);
    }
  };

  const updateCredentialLabel = async (accessKey: string, label: string) => {
    setCreating(true);
    setCredentialError(null);
    try {
      await api('auth.edit_credentials', { access_key: accessKey, label: label.trim() });
      setLabelEditor(null);
      await queryClient.invalidateQueries({ queryKey: ['credentials'] });
    } catch (caught) {
      setCredentialError(caught);
    } finally {
      setCreating(false);
    }
  };

  const saveLabel = () => {
    if (!labelEditor) return;
    if (labelEditor.mode === 'create') {
      void createCredential(labelValue);
    } else {
      void updateCredentialLabel(labelEditor.accessKey, labelValue);
    }
  };

  const revokeCredential = async (accessKey: string) => {
    if (!window.confirm(`Revoke access key ${accessKey}?`)) return;
    setRevoking(accessKey);
    setCredentialError(null);
    try {
      await api('auth.revoke_credentials', { access_key: accessKey });
      await queryClient.invalidateQueries({ queryKey: ['credentials'] });
    } catch (caught) {
      setCredentialError(caught);
    } finally {
      setRevoking('');
    }
  };

  return (
    <>
      <PageHeader title="Settings" subtitle={user?.name || user?.id} />
      <Tabs
        tabs={[{ value: 'profile', label: 'Profile' }, { value: 'credentials', label: 'API Credentials' }, { value: 'server', label: 'Server' }]}
        value={tab}
        onChange={setTab}
      />
      <div className="page-body">
        <div className="detail-grid">
          {tab === 'profile' ? (
            <section className="card">
              <h2 className="section-title">User profile</h2>
              <dl className="key-value">
                <dt>Name</dt><dd>{user?.name || '—'}</dd>
                <dt>User ID</dt><dd><code>{user?.id}</code></dd>
                <dt>Role</dt><dd>{user?.role || '—'}</dd>
                <dt>Company</dt><dd>{user?.company?.name || user?.company?.id || '—'}</dd>
              </dl>
              <Button variant="outlined" icon={<LogOut size={16} />} onClick={() => void logout().then(() => navigate('/login'))}>Sign out</Button>
            </section>
          ) : null}
          {tab === 'credentials' ? (
            <section className="card">
              <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 12, flexWrap: 'wrap' }}>
                <h2 className="section-title">API Credentials</h2>
                <Button
                  variant="primary"
                  icon={<Plus size={16} />}
                  onClick={() => {
                    setLabelValue('');
                    setLabelEditor({ mode: 'create' });
                  }}
                  disabled={creating}
                >
                  Create new credentials
                </Button>
              </div>
              <ErrorBanner error={credentialError} />
              <QueryBoundary loading={credentials.isLoading} error={credentials.error}>
                {(credentials.data ?? []).length === 0 ? <p className="cell-secondary">No API credentials yet.</p> : null}
                {(credentials.data ?? []).map((credential) => (
                  <div key={credential.access_key} style={{ display: 'flex', alignItems: 'center', gap: 10, flexWrap: 'wrap', margin: '12px 0' }}>
                    <span className="cell-primary">{credential.label || 'No label'}</span>
                    <code title={`Last used from ${credential.last_used_from || 'unknown'}`}>
                      <KeyRound size={13} style={{ verticalAlign: 'text-bottom' }} /> {credential.access_key}
                    </code>
                    <Button variant="outlined" icon={<Copy size={14} />} onClick={() => void copy('Access key', credential.access_key)}>Copy</Button>
                    <Button
                      variant="outlined"
                      onClick={() => {
                        setLabelValue(credential.label ?? '');
                        setLabelEditor({ mode: 'edit', accessKey: credential.access_key });
                      }}
                    >
                      Edit label
                    </Button>
                    <Button
                      variant="danger"
                      icon={<Trash2 size={14} />}
                      onClick={() => void revokeCredential(credential.access_key)}
                      disabled={revoking === credential.access_key}
                    >
                      {revoking === credential.access_key ? 'Revoking…' : 'Revoke'}
                    </Button>
                  </div>
                ))}
                <p className="cell-secondary" style={{ marginTop: 14 }}>Use an access key and its secret to sign in to the API and SDK.</p>
                {copied ? <p className="cell-secondary" role="status">{copied} copied to clipboard.</p> : null}
              </QueryBoundary>
            </section>
          ) : null}
          {tab === 'server' ? (
            <section className="card">
              <h2 className="section-title">Server information</h2>
              <QueryBoundary loading={server.isLoading} error={server.error}>
                <dl className="key-value">
                  <dt>Version</dt><dd>{server.data?.version}</dd>
                  <dt>Build</dt><dd>{server.data?.build}</dd>
                  <dt>API version</dt><dd>{server.data?.api_version}</dd>
                  <dt>Commit</dt><dd>{server.data?.commit || '—'}</dd>
                  <dt>Web UI</dt><dd>React 19 · Vite 8 · TypeScript 7</dd>
                </dl>
              </QueryBoundary>
            </section>
          ) : null}
        </div>
      </div>
      {labelEditor ? (
        <Modal
          title={labelEditor.mode === 'create' ? 'New API credentials' : 'Edit credential label'}
          onClose={() => setLabelEditor(null)}
          actions={(
            <>
              <Button onClick={() => setLabelEditor(null)}>Cancel</Button>
              <Button variant="primary" onClick={saveLabel} disabled={creating}>
                {creating ? 'Saving…' : labelEditor.mode === 'create' ? 'Create' : 'Save'}
              </Button>
            </>
          )}
        >
          <label className="field">
            <span>Label</span>
            <input
              className="input"
              value={labelValue}
              onChange={(event) => setLabelValue(event.target.value)}
              onKeyDown={(event) => { if (event.key === 'Enter') saveLabel(); }}
              placeholder="e.g. training-server"
              autoFocus
            />
          </label>
          <p className="cell-secondary">Optional. Use a label to identify where this credential is used.</p>
        </Modal>
      ) : null}
      {newCredential ? (
        <Modal
          title="New API credentials"
          onClose={() => setNewCredential(null)}
          actions={<Button variant="primary" onClick={() => setNewCredential(null)}>Done</Button>}
        >
          <p>Copy the secret key now. It will not be shown again.</p>
          <label className="field">
            <span>Access key</span>
            <input className="input" readOnly value={newCredential.access_key} onFocus={(event) => event.currentTarget.select()} />
          </label>
          <label className="field">
            <span>Secret key</span>
            <input className="input" readOnly value={newCredential.secret_key} onFocus={(event) => event.currentTarget.select()} />
          </label>
          <Button
            variant="outlined"
            icon={<Copy size={16} />}
            onClick={() => void copy('Credentials', `access_key: ${newCredential.access_key}\nsecret_key: ${newCredential.secret_key}`)}
          >
            Copy access key and secret
          </Button>
          {copied === 'Credentials' ? <p className="cell-secondary" role="status">Credentials copied to clipboard.</p> : null}
        </Modal>
      ) : null}
    </>
  );
}
