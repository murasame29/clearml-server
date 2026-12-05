import { useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import { Copy, KeyRound, LogOut } from 'lucide-react';
import { useNavigate } from 'react-router-dom';
import { api } from '../lib/api';
import { useAuth } from '../lib/auth';
import { useServerInfo } from '../hooks';
import { Button, PageHeader, QueryBoundary, Tabs } from '../components/ui';

type SettingsTab = 'profile' | 'credentials' | 'server';

export function SettingsPage() {
  const { user, logout } = useAuth();
  const navigate = useNavigate();
  const [tab, setTab] = useState<SettingsTab>('profile');
  const server = useServerInfo();
  const credentials = useQuery({
    queryKey: ['credentials'],
    queryFn: async () => (await api<{ credentials: { access_key: string; last_used?: string; last_used_from?: string }[] }>('auth.get_credentials', {})).credentials ?? [],
  });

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
              <h2 className="section-title">API Credentials</h2>
              <QueryBoundary loading={credentials.isLoading} error={credentials.error}>
                <div className="tag-list">
                  {(credentials.data ?? []).map((credential) => (
                    <code key={credential.access_key} title={`Last used from ${credential.last_used_from || 'unknown'}`}>
                      <KeyRound size={13} style={{ verticalAlign: 'text-bottom' }} /> {credential.access_key}
                    </code>
                  ))}
                </div>
                <p className="cell-secondary" style={{ marginTop: 14 }}>Use an access key and its secret to sign in to the API and SDK.</p>
              </QueryBoundary>
              <Button variant="outlined" icon={<Copy size={16} />} onClick={() => void navigator.clipboard.writeText(credentials.data?.[0]?.access_key ?? '')}>Copy access key</Button>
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
    </>
  );
}
