import { useEffect, useId, useRef, useSyncExternalStore } from 'react';
import { useBlocker } from 'react-router-dom';
import { Modal } from '../../components/ui';
import './app-shell.css';

// Port of leaving-before-save-alert.guard / general-leaving-before-save-alert.guard.
type Entry = { dirty: boolean; onLeaveConfirmed?: () => void };
const entries = new Map<string, Entry>();
const listeners = new Set<() => void>();
const version = { snapshot: 0 };
const emit = () => { version.snapshot += 1; listeners.forEach((listener) => listener()); };
const subscribe = (listener: () => void) => { listeners.add(listener); return () => { listeners.delete(listener); }; };
const hasDirty = () => [...entries.values()].some((entry) => entry.dirty);

/** Register an editor as dirty while `dirty` is true; leaving the page then asks for confirmation. */
export function useUnsavedChangesGuard(dirty: boolean, onLeaveConfirmed?: () => void) {
  const id = useId();
  const callback = useRef(onLeaveConfirmed);
  callback.current = onLeaveConfirmed;
  useEffect(() => {
    entries.set(id, { dirty, onLeaveConfirmed: () => callback.current?.() });
    emit();
    return () => { entries.delete(id); emit(); };
  }, [id, dirty]);
}

/** Shows the "leave without saving" dialog for guarded routes. */
export function LeaveGuardHost() {
  useSyncExternalStore(subscribe, () => version.snapshot);
  const blocker = useBlocker(({ currentLocation, nextLocation }) => {
    if (!hasDirty()) return false;
    if (new URLSearchParams(nextLocation.search).get('unGuard') === 'true') return false;
    return currentLocation.pathname !== nextLocation.pathname;
  });

  useEffect(() => {
    if (blocker.state === 'blocked' && !hasDirty()) blocker.proceed();
  }, [blocker]);

  if (blocker.state !== 'blocked') return null;
  const stay = () => blocker.reset();
  const leave = () => {
    entries.forEach((entry) => { if (entry.dirty) entry.onLeaveConfirmed?.(); });
    blocker.proceed();
  };
  return (
    <Modal
      title="Attention"
      iconClass="al-ico-alert"
      onClose={stay}
      width={500}
      actions={<div className="leave-guard__actions"><button type="button" className="btn btn--text" data-id="leaveStay" onClick={stay}>Stay</button><button type="button" className="btn btn--primary btn--flat" data-id="leaveConfirm" onClick={leave}>Leave</button></div>}
    >
      <p className="leave-guard__text">You have unsaved changes. Do you want to stay on this page or leave without saving?</p>
    </Modal>
  );
}
