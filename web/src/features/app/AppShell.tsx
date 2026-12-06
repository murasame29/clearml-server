import { useEffect, useRef, useState, useSyncExternalStore } from 'react';
import { useLocation } from 'react-router-dom';
import { GettingStartedDialog } from '../../components/HelpDialogs';
import { Modal } from '../../components/ui';
import { api } from '../../lib/api';
import { useAuth } from '../../lib/auth';
import { LeaveGuardHost } from './leaveGuard';
import { S3AccessHost } from './S3AccessHost';
import { loadTips, markTipsShown, ProTipsDialog, tipsDue, tipsEnabled } from './tips';
import './app-shell.css';
import { fireAndForget } from '../../lib/async';

const FIRST_LOGIN_KEY = 'firstLogin';
const UI_UPDATE_INTERVAL = 3 * 60 * 1000;
let baseline: string | undefined | null = null;
const anyDialogOpen = () => document.querySelector('.modal-backdrop') !== null;

// In-memory `firstLogin` flag of the official view reducer.
let firstLogin = false;
const firstLoginListeners = new Set<() => void>();
const setFirstLogin = (value: boolean) => { firstLogin = value; firstLoginListeners.forEach((listener) => listener()); };
const useFirstLogin = () => useSyncExternalStore((listener) => { firstLoginListeners.add(listener); return () => { firstLoginListeners.delete(listener); }; }, () => firstLogin);

// user-preferences.ts: a user whose server preferences have no `version` yet is on their first login.
function useFirstLoginInit(userId?: string) {
  useEffect(() => {
    if (!userId) return;
    void api<{ preferences: Record<string, unknown> }>('users.get_preferences', {}).then((data) => {
      if (!data.preferences?.version) {
        localStorage.setItem(FIRST_LOGIN_KEY, '0');
        void api('users.set_preferences', { preferences: { version: 1, firstLogin: true }, return_updated: false });
      } else if (!localStorage.getItem(FIRST_LOGIN_KEY)) {
        localStorage.setItem(FIRST_LOGIN_KEY, `${Date.now()}`);
      }
      if (!parseInt(localStorage.getItem(FIRST_LOGIN_KEY) || '0', 10)) {
        setFirstLogin(true);
        localStorage.setItem(FIRST_LOGIN_KEY, `${Date.now()}`);
      }
    }).catch(() => undefined);
  }, [userId]);
}

// dashboard.component.ts: welcome dialog while firstLogin is set.
function WelcomeOnDashboard() {
  const { pathname } = useLocation();
  const first = useFirstLogin();
  const [shown, setShown] = useState(false);
  const onDashboard = pathname.startsWith('/dashboard');
  useEffect(() => { if (first && onDashboard && !shown) setShown(true); }, [first, onDashboard, shown]);
  if (!shown || !first) return null;
  return <GettingStartedDialog initialStep={1} onClose={() => setFirstLogin(false)} />;
}

// tips.service.ts: periodic Pro Tips, evaluated one second after a route change.
function PeriodicTips({ userId }: { userId?: string }) {
  const { pathname } = useLocation();
  const [open, setOpen] = useState(false);
  const last = pathname.split('/').filter(Boolean).pop() ?? '';
  const previous = useRef<string | null>(null);
  useEffect(() => {
    if (!userId || previous.current === last) return undefined;
    const timer = window.setTimeout(() => {
      if (firstLogin || anyDialogOpen() || !tipsDue()) return;
      fireAndForget(async () => {
        const [enabled, tips] = await Promise.all([tipsEnabled(), loadTips()]);
        if (!enabled || !tips.length || anyDialogOpen() || firstLogin) return;
        previous.current = last;
        markTipsShown();
        setOpen(true);
      });
    }, 1000);
    return () => window.clearTimeout(timer);
  }, [userId, last]);
  return open ? <ProTipsDialog automatic hideDontShow={false} onClose={() => setOpen(false)} /> : null;
}

// ui-updates.service.ts: poll version.json and offer a reload when the docker image changed.
function UiUpdateNotice() {
  const [show, setShow] = useState(false);
  useEffect(() => {
    const check = () => {
      fetch('/version.json', { cache: 'no-store' })
        .then((response) => (response.ok ? response.json() as Promise<Record<string, string>> : null))
        .then((online) => {
          if (!online) return;
          const image = online['docker-image'];
          if (baseline === null) { baseline = image; return; }
          if (image !== baseline && !anyDialogOpen()) setShow(true);
        })
        .catch(() => undefined);
    };
    check();
    const timer = window.setInterval(check, UI_UPDATE_INTERVAL);
    return () => window.clearInterval(timer);
  }, []);
  if (!show) return null;
  return (
    <Modal
      title="New version available"
      onClose={() => setShow(false)}
      subHeader="Click the reload button below to reload the web page"
      width={430}
      actions={<div className="leave-guard__actions"><button type="button" className="btn btn--outlined" onClick={() => setShow(false)}>CANCEL</button><button type="button" className="btn btn--primary btn--flat" onClick={() => window.location.reload()}>RELOAD</button></div>}
    >
      <span />
    </Modal>
  );
}

/** App frame that adds the welcome dialog, pro tips and the unsaved-changes guard. */
export function AppShell() {
  const { user } = useAuth();
  useFirstLoginInit(user?.id);
  return (
    <>
      <WelcomeOnDashboard />
      <PeriodicTips userId={user?.id} />
      <UiUpdateNotice />
      <S3AccessHost />
      <LeaveGuardHost />
    </>
  );
}
