import { useSyncExternalStore } from 'react';

type Toast = { id: number; severity: 'success' | 'error' | 'warn'; message: string };

let toasts: Toast[] = [];
let nextId = 1;
const listeners = new Set<() => void>();

const emit = () => listeners.forEach((listener) => listener());

export function showToast(severity: Toast['severity'], message: string) {
  const id = nextId++;
  toasts = [...toasts, { id, severity, message }];
  emit();
  window.setTimeout(() => {
    toasts = toasts.filter((toast) => toast.id !== id);
    emit();
  }, 5000);
}

const subscribe = (listener: () => void) => {
  listeners.add(listener);
  return () => { listeners.delete(listener); };
};

export function ToastHost() {
  const items = useSyncExternalStore(subscribe, () => toasts);
  if (!items.length) return null;
  return (
    <div className="orch-toasts" role="status" aria-live="polite">
      {items.map((toast) => (
        <div key={toast.id} className={`orch-toast ${toast.severity}`}>{toast.message}</div>
      ))}
    </div>
  );
}

export const errorMessage = (error: unknown) => (error instanceof Error ? error.message : String(error));
