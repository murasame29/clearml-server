import { useSyncExternalStore } from 'react';
import { errorMessage } from '../../lib/json';

export { errorMessage };

type Toast = { id: number; severity: 'success' | 'error' | 'warn'; message: string };

const store: { toasts: Toast[]; nextId: number } = { toasts: [], nextId: 1 };
const listeners = new Set<() => void>();

const emit = () => listeners.forEach((listener) => listener());

/** Shows a toast on the orchestration pages. */
export function showToast(severity: Toast['severity'], message: string) {
  const id = store.nextId;
  store.nextId += 1;
  store.toasts = [...store.toasts, { id, severity, message }];
  emit();
  window.setTimeout(() => {
    store.toasts = store.toasts.filter((toast) => toast.id !== id);
    emit();
  }, 5000);
}

const subscribe = (listener: () => void) => {
  listeners.add(listener);
  return () => { listeners.delete(listener); };
};

/** Renders the orchestration toasts. */
export function ToastHost() {
  const items = useSyncExternalStore(subscribe, () => store.toasts);
  if (!items.length) return null;
  return (
    <div className="orch-toasts" role="status" aria-live="polite">
      {items.map((toast) => (
        <div key={toast.id} className={`orch-toast ${toast.severity}`}>{toast.message}</div>
      ))}
    </div>
  );
}

