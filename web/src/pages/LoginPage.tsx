import { useState, useTransition } from 'react';
import { Navigate, useLocation, useNavigate, useSearchParams } from 'react-router-dom';
import { useAuth } from '../lib/auth';
import { Button, Loading, TextField } from '../components/ui';
import { isRecord } from '../lib/json';

// Messages for the failure codes the SAML endpoint redirects with (docs/auth/sso-scim.md).
const SSO_ERRORS: Record<string, string> = {
  invalid_response: 'Single sign-on failed: the identity provider response could not be verified.',
  expired: 'Single sign-on failed: the sign-in has expired. Try again.',
  replay: 'Single sign-on failed: this sign-in was already used. Try again.',
  not_allowed: 'Your account is not allowed to sign in to this server.',
  user_disabled: 'Your account is deactivated. Contact your administrator.',
  provisioning_failed: 'Single sign-on failed: your account could not be created. Contact your administrator.',
};

/** Builds the SSO login URL that returns to the given page. */
function ssoHref(url: string, next: string): string {
  return `${url}${url.includes('?') ? '&' : '?'}next=${encodeURIComponent(next)}`;
}

/** Login page for simple and fixed-user modes, with the configured SSO providers. */
export function LoginPage() {
  const { user, loading, loginMode, simpleUsers, login, simpleLogin } = useAuth();
  const navigate = useNavigate();
  const location = useLocation();
  const [params] = useSearchParams();
  const [username, setUsername] = useState('');
  const [password, setPassword] = useState('');
  const [error, setError] = useState('');
  const [submitting, startSubmitting] = useTransition();
  const state: unknown = location.state;
  const from = isRecord(state) && typeof state.from === 'string' && state.from ? state.from : '/dashboard';
  const ssoErrorCode = params.get('sso_error');
  const ssoError = ssoErrorCode ? SSO_ERRORS[ssoErrorCode] ?? 'Single sign-on failed.' : '';

  if (user) return <Navigate to={from} replace />;

  const simple = loginMode?.mode === 'simple';
  const providers = loginMode?.ssoProviders ?? [];
  const exclusive = Boolean(loginMode?.ssoExclusive);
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
                {!exclusive ? (
                  <>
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
                  </>
                ) : null}
                {error || ssoError ? <div className="errors" role="alert">{error || ssoError}</div> : null}
                {!exclusive ? (
                  <Button variant="primary" type="submit" disabled={submitting || !username || (!simple && !password)}>
                    {submitting ? 'Signing in…' : simple ? 'START' : 'LOGIN'}
                  </Button>
                ) : null}
                {providers.length > 0 ? (
                  <div className={`sso-providers${exclusive ? ' sso-providers--only' : ''}`}>
                    {!exclusive ? <div className="sso-divider"><span>OR</span></div> : null}
                    {providers.map((provider) => (
                      <a key={provider.name} className="btn btn--outlined sso-button" href={ssoHref(provider.url, from)}>
                        {`SIGN IN WITH ${provider.displayName.toUpperCase()}`}
                      </a>
                    ))}
                  </div>
                ) : null}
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
