import { useEffect, useState } from 'react';
import { Modal } from '../../components/ui';
import { LeaveGuardHost } from './leaveGuard';
import { S3AccessHost } from './S3AccessHost';
import './app-shell.css';
import { fireAndForget } from '../../lib/async';
import { readJson } from '../../lib/json';

const UI_UPDATE_INTERVAL = 3 * 60 * 1000;
const uiVersion: { baseline: string | undefined | null } = { baseline: null };
const anyDialogOpen = () => document.querySelector('.modal-backdrop') !== null;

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

/** App frame that adds the UI update notice, the S3 access prompt and the unsaved-changes guard. */
export function AppShell() {
  return (
    <>
      <UiUpdateNotice />
      <S3AccessHost />
      <LeaveGuardHost />
    </>
  );
}
