import { useSyncExternalStore } from 'react';

// Official "My Work / Team's Work" header filter, persisted per browser.
const KEY = 'clearml-react-show-only-user-work';
const listeners = new Set<() => void>();

function read(): boolean {
  return localStorage.getItem(KEY) === 'true';
}

/** Sets whether lists show only the current user's work. */
export function setShowOnlyUserWork(value: boolean) {
  localStorage.setItem(KEY, String(value));
  listeners.forEach((listener) => listener());
}

/** Subscribes to the "my work" filter. */
export function useShowOnlyUserWork(): boolean {
  return useSyncExternalStore(
    (listener) => { listeners.add(listener); return () => listeners.delete(listener); },
    read,
    () => false,
  );
}
