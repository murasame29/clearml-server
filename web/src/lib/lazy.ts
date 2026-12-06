import { lazy, type ComponentType } from 'react';

/** `React.lazy` for a named export: `lazyNamed(async () => (await import('./Page')).Page)`. */
export function lazyNamed<P extends object>(load: () => Promise<ComponentType<P>>) {
  return lazy(async () => ({ default: await load() }));
}
