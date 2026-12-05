import { useState } from 'react';
import { Navigate, useLocation, useNavigate } from 'react-router-dom';
import { useAuth } from '../lib/auth';
import { Button, TextField } from '../components/ui';

export function LoginPage() {
  const { user, login } = useAuth();
  const navigate = useNavigate();
  const location = useLocation();
  const [accessKey, setAccessKey] = useState('');
  const [secretKey, setSecretKey] = useState('');
  const [error, setError] = useState('');
  const [submitting, setSubmitting] = useState(false);
  const from = (location.state as { from?: string } | null)?.from || '/dashboard';

  if (user) return <Navigate to={from} replace />;

  const submit = async (event: React.FormEvent) => {
    event.preventDefault();
    setSubmitting(true);
    setError('');
    try {
      await login(accessKey.trim(), secretKey.trim());
      navigate(from, { replace: true });
    } catch (caught) {
      setError(caught instanceof Error ? caught.message : 'Login failed');
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <div className="login-page">
      <div className="login-form dark-theme">
        <div className="login-section">
          <section>
            <img className="logo" src="/assets/logo-white.svg" alt="ClearML" width="130" height="42" />
            <form onSubmit={submit} noValidate>
              <div className="username-input pt-4">
                <TextField label="Access Key" value={accessKey} onChange={setAccessKey} required autoFocus placeholder=" " />
              </div>
              <div className="username-input">
                <TextField label="Secret Key" type="password" value={secretKey} onChange={setSecretKey} required placeholder=" " />
              </div>
              {error ? <div className="errors" role="alert">{error}</div> : null}
              <Button variant="primary" type="submit" disabled={submitting || !accessKey || !secretKey}>
                {submitting ? 'Signing in…' : 'START'}
              </Button>
              <div className="terms-of-use">
                <div className="mb-1">ClearML server is freely provided according to its <a className="link" href="https://github.com/clearml/clearml-server/blob/master/LICENSE" target="_blank" rel="noreferrer">License</a>.</div>
                <div className="mb-1">The security, configuration, and maintenance of this instance are the responsibility of the deploying organization.</div>
                <div>For commercial support and enterprise features <a className="link" href="https://clear.ml/contact-us" target="_blank" rel="noreferrer">Contact ClearML</a>.</div>
              </div>
            </form>
          </section>
        </div>
        <div className="marketing-content-bottom">
          <a className="gh-btn" href="https://github.com/clearml/clearml" target="_blank" rel="noreferrer">★ Star ClearML on GitHub</a>
          <div className="github-text mb-3">If you ❤️ ClearML, ⭐ us on <a className="link" href="https://github.com/clearml/clearml" target="_blank" rel="noreferrer">GitHub</a></div>
          <div className="community-links">
            <a className="link" target="_blank" rel="noreferrer" href="https://joinslack.clear.ml">Join our Community on Slack</a>
            <a className="link" href="mailto:support@clear.ml">Contact Us</a>
          </div>
        </div>
      </div>
    </div>
  );
}
