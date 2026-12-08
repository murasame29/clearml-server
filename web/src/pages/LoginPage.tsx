import { useState, useTransition } from 'react';
import { Navigate, useLocation, useNavigate } from 'react-router-dom';
import { useAuth } from '../lib/auth';
import { Button, Loading, TextField } from '../components/ui';
import { isRecord } from '../lib/json';

/** Login page for simple and fixed-user modes. */
export function LoginPage() {
  const { user, loading, loginMode, simpleUsers, login, simpleLogin } = useAuth();
  const navigate = useNavigate();
  const location = useLocation();
  const [username, setUsername] = useState('');
  const [password, setPassword] = useState('');
  const [error, setError] = useState('');
  const [submitting, startSubmitting] = useTransition();
  const state: unknown = location.state;
  const from = isRecord(state) && typeof state.from === 'string' && state.from ? state.from : '/dashboard';

  if (user) return <Navigate to={from} replace />;

  const simple = loginMode?.mode === 'simple';
  const submit = (event: React.FormEvent) => startSubmitting(async () => {
    event.preventDefault();
    setError('');
    try {
      if (simple) {
        await simpleLogin(username.trim());
      } else {
        await login(username.trim(), password.trim());
      }
      navigate(from, { replace: true });
    } catch (caught) {
      setError(caught instanceof Error ? caught.message : 'Login failed');
    }
  });

  return (
    <div className="login-page">
      <div className="login-form dark-theme">
        <div className="login-section">
          <section>
            <img className="logo" src="/assets/logo-white.svg" alt="ClearML" width="130" height="42" />
            {loading ? <Loading label="Loading login options…" /> : null}
            {!loading && !loginMode ? <div className="errors" role="alert">Unable to load login options from the server.</div> : null}
            {!loading && loginMode ? (
              <form onSubmit={submit} noValidate>
                <div className="username-input pt-4">
                  <TextField
                    label={simple ? 'Full Name' : 'Username'}
                    value={username}
                    onChange={setUsername}
                    required
                    autoFocus
                    placeholder=" "
                    listId={simple ? 'login-users' : undefined}
                  />
                  {simple ? (
                    <datalist id="login-users">
                      {simpleUsers.map((candidate) => <option key={candidate.id} value={candidate.name} />)}
                    </datalist>
                  ) : null}
                </div>
                {!simple ? (
                  <div className="username-input">
                    <TextField label="Password" type="password" value={password} onChange={setPassword} required placeholder=" " />
                  </div>
                ) : null}
                {error ? <div className="errors" role="alert">{error}</div> : null}
                <Button variant="primary" type="submit" disabled={submitting || !username || (!simple && !password)}>
                  {submitting ? 'Signing in…' : simple ? 'START' : 'LOGIN'}
                </Button>
                <div className="terms-of-use">
                  <div className="mb-1">ClearML server is freely provided according to its License.</div>
                  <div>The security, configuration, and maintenance of this instance are the responsibility of the deploying organization.</div>
                </div>
              </form>
            ) : null}
          </section>
        </div>
      </div>
    </div>
  );
}
