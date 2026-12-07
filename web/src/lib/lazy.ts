import { lazy, type ComponentType } from 'react';

const RELOAD_KEY = 'clearml-lazy-reload';

/**
 * Loads a chunk; if the import fails (typically a 404 for a hashed chunk removed by a newer deploy),
 * reloads the page once to pick up the new index.html. The sessionStorage flag stops a reload loop
 * when the failure is not caused by a stale deploy.
 */
export async function loadWithReload<T>(
  load: () => Promise<T>,
  storage: Pick<Storage, 'getItem' | 'setItem' | 'removeItem'> = sessionStorage,
  reload: () => void = () => location.reload(),
): Promise<T> {
  try {
    const result = await load();
    storage.removeItem(RELOAD_KEY);
    return result;
  } catch (error) {
    if (storage.getItem(RELOAD_KEY)) throw error;
    storage.setItem(RELOAD_KEY, '1');
    reload();
    // Keep Suspense pending while the page reloads instead of flashing an error.
    return new Promise<T>(() => {});
  }
}

/** `React.lazy` for a named export: `lazyNamed(async () => (await import('./Page')).Page)`. */
export function lazyNamed<P extends object>(load: () => Promise<ComponentType<P>>) {
  return lazy(async () => ({ default: await loadWithReload(load) }));
}
