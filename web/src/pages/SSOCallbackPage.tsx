import { useEffect, useRef } from 'react';
import { useNavigate, useSearchParams } from 'react-router-dom';
import { Loading } from '../components/ui';
import { useAuth } from '../lib/auth';

/** Keeps only a local path; the server filters next as well. */
function safeNext(next: string | null): string {
  if (!next || !next.startsWith('/') || next.startsWith('//') || next.includes('\\') || next === '/') return '/dashboard';
  return next;
}

/** Finishes an SSO login: exchanges the session cookie for a token and continues to the requested page. */
export function SSOCallbackPage() {
  const { completeSSO } = useAuth();
  const navigate = useNavigate();
  const [params] = useSearchParams();
  const started = useRef(false);

  useEffect(() => {
    if (started.current) return;
    started.current = true;
    const next = safeNext(params.get('next'));
    const finish = async () => {
      try {
        await completeSSO(params.get('provider') ?? '');
        await navigate(next, { replace: true });
      } catch {
        await navigate('/login?sso_error=invalid_response', { replace: true });
      }
    };
    void finish();
  }, [completeSSO, navigate, params]);

  return (
    <div className="login-page">
      <div className="login-form dark-theme">
        <div className="login-section">
          <section>
            <img className="logo" src="/assets/logo-white.svg" alt="ClearML" width="130" height="42" />
            <Loading label="Signing in…" />
          </section>
        </div>
      </div>
    </div>
  );
}
