import { useCallback, useEffect, useState } from 'react';
import { api } from '../../lib/api';

const DOT = '--DOT--';
const DEFAULT_ALPHA = 0.35;

type Stored = Record<string, number[]>;

const decode = (stored: Stored): Stored => Object.fromEntries(Object.entries(stored).map(([key, value]) => [key.split(DOT).join('.'), value]));
const encode = (stored: Stored): Stored => Object.fromEntries(Object.entries(stored).map(([key, value]) => [key.split('.').join(DOT), value]));

export const rgbaToHex = (color: number[]) => `#${color.slice(0, 3).map((value) => Math.round(value).toString(16).padStart(2, '0')).join('')}`;

export function hexToRgb(hex: string): [number, number, number] {
  const value = hex.replace('#', '');
  return [parseInt(value.slice(0, 2), 16), parseInt(value.slice(2, 4), 16), parseInt(value.slice(4, 6), 16)];
}

const SAVE_DEBOUNCE_MS = 2000;
let cache: Stored | null = null;
let saveTimer = 0;
const listeners = new Set<(prefs: Stored) => void>();

async function load(): Promise<Stored> {
  if (cache) return cache;
  const res = await api<{ preferences?: Record<string, { colorPreferences?: Stored } | undefined> }>('users.get_preferences', {});
  cache = decode(res.preferences?.colorsPreference?.colorPreferences ?? {});
  return cache;
}

/** Task colors chosen with Edit Color, stored like the official app under `colorsPreference.colorPreferences`. */
export function useColorPreferences() {
  const [prefs, setPrefs] = useState<Stored>(cache ?? {});

  useEffect(() => {
    const scope = { cancelled: false };
    listeners.add(setPrefs);
    void load().then((loaded) => { if (!scope.cancelled) setPrefs({ ...loaded }); }).catch(() => undefined);
    return () => { scope.cancelled = true; listeners.delete(setPrefs); };
  }, []);

  const saveColor = useCallback(async (key: string, rgb: [number, number, number]) => {
    const current = await load();
    const alpha = current[key]?.[3] ?? DEFAULT_ALPHA;
    const next: Stored = { ...current, [key]: [rgb[0], rgb[1], rgb[2], alpha] };
    cache = next;
    listeners.forEach((listener) => listener({ ...next }));
    window.clearTimeout(saveTimer);
    saveTimer = window.setTimeout(() => {
      void api('users.set_preferences', { preferences: { colorsPreference: { colorPreferences: encode(cache ?? next) } }, return_updated: false }).catch(() => undefined);
    }, SAVE_DEBOUNCE_MS);
  }, []);

  return { prefs, saveColor };
}
