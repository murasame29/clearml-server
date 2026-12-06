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
import { readJson } from '../../lib/json';

const FIRST_LOGIN_KEY = 'firstLogin';
const UI_UPDATE_INTERVAL = 3 * 60 * 1000;
const uiVersion: { baseline: string | undefined | null } = { baseline: null };
const anyDialogOpen = () => document.querySelector('.modal-backdrop') !== null;

// In-memory `firstLogin` flag of the official view reducer.
const firstLoginState = { value: false };
const firstLoginListeners = new Set<() => void>();
const setFirstLogin = (value: boolean) => { firstLoginState.value = value; firstLoginListeners.forEach((listener) => listener()); };
const useFirstLogin = () => useSyncExternalStore((listener) => { firstLoginListeners.add(listener); return () => { firstLoginListeners.delete(listener); }; }, () => firstLoginState.value);

// user-preferences.ts: a user whose server preferences have no `version` yet is on their first login.
function useFirstLoginInit(userId?: string) {
  useEffect(() => {
    if (!userId) return;
    fireAndForget(async () => {
      const data = await api<{ preferences: Record<string, unknown> }>('users.get_preferences', {});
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
    });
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
  const last = pathname.split('/').filter(Boolean).at(-1) ?? '';
  const previous = useRef<string | null>(null);
  useEffect(() => {
    if (!userId || previous.current === last) return undefined;
    const timer = window.setTimeout(() => {
      if (firstLoginState.value || anyDialogOpen() || !tipsDue()) return;
      fireAndForget(async () => {
        const [enabled, tips] = await Promise.all([tipsEnabled(), loadTips()]);
        if (!enabled || !tips.length || anyDialogOpen() || firstLoginState.value) return;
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
      fireAndForget(async () => {
        const response = await fetch('/version.json', { cache: 'no-store' });
        if (!response.ok) return;
        const image = (await readJson<Record<string, string | undefined>>(response))['docker-image'];
        if (uiVersion.baseline === null) { uiVersion.baseline = image; return; }
        if (image !== uiVersion.baseline && !anyDialogOpen()) setShow(true);
      });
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
