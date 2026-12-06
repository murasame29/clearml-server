import { createRoot } from 'react-dom/client';
import { useSyncExternalStore } from 'react';

export type ToastAction = { name: string; run: () => void };
export type Toast = { id: number; severity: 'success' | 'error' | 'warn'; message: string; actions?: ToastAction[] };

const store: { toasts: Toast[]; counter: number; mounted: boolean } = { toasts: [], counter: 0, mounted: false };
const listeners = new Set<() => void>();
const emit = () => listeners.forEach((listener) => listener());

function dismiss(id: number) {
  store.toasts = store.toasts.filter((toast) => toast.id !== id);
  emit();
}

function ToastHost() {
  const items = useSyncExternalStore((listener) => { listeners.add(listener); return () => listeners.delete(listener); }, () => store.toasts);
  return (
    <div className="tk-toasts">
      {items.map((toast) => (
        <div className={`tk-toast tk-toast--${toast.severity}`} key={toast.id} role="status">
          <span className="tk-toast__message">{toast.message}</span>
          {toast.actions?.map((action) => (
            <button type="button" key={action.name} className="tk-toast__action" onClick={() => { action.run(); dismiss(toast.id); }}>{action.name}</button>
          ))}
          <button type="button" className="tk-toast__close" aria-label="Close" onClick={() => dismiss(toast.id)}><span className="al-icon al-ico-dialog-x sm" /></button>
        </div>
      ))}
    </div>
  );
}

/** Shows a toast with optional action buttons. */
export function notify(severity: Toast['severity'], message: string, actions?: ToastAction[]) {
  if (!store.mounted && typeof document !== 'undefined') {
    store.mounted = true;
    const host = document.createElement('div');
    document.body.appendChild(host);
    createRoot(host).render(<ToastHost />);
  }
  store.counter += 1;
  const id = store.counter;
  store.toasts = [...store.toasts, { id, severity, message, actions }];
  emit();
  window.setTimeout(() => dismiss(id), severity === 'error' ? 10000 : 6000);
}
