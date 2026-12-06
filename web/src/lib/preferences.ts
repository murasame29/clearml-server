import { useCallback, useEffect, useRef, useState } from 'react';
import { api } from './api';

export type Preferences = {
  showHidden: boolean;
  hideExamples: boolean;
  disableHidpi: boolean;
  hideProTips: boolean;
  hideEnterpriseFeatures: boolean;
  blockUserScript: boolean;
  hideRedactedArguments: boolean;
  redactedArguments: { key: string }[];
  s3Credentials: S3Credential[];
};

export type S3Credential = {
  Bucket: string;
  Key: string;
  Secret: string;
  Token: string;
  Region: string;
  Endpoint: string;
};

export const DEFAULT_PREFERENCES: Preferences = {
  showHidden: false,
  hideExamples: false,
  disableHidpi: false,
  hideProTips: false,
  hideEnterpriseFeatures: false,
  blockUserScript: false,
  hideRedactedArguments: false,
  redactedArguments: [
    { key: 'CLEARML_API_SECRET_KEY' },
    { key: 'CLEARML_AGENT_GIT_PASS' },
    { key: 'AWS_SECRET_ACCESS_KEY' },
    { key: 'AZURE_STORAGE_KEY' },
  ],
  s3Credentials: [],
};

const PREF_KEY = 'react_web';
type StoredPreferences = { preferences?: { [PREF_KEY]?: Partial<Preferences> } };

/** Loads the React web app preferences of the current user. */
export async function loadPreferences(): Promise<Preferences> {
  const data = await api<StoredPreferences>('users.get_preferences', {});
  return { ...DEFAULT_PREFERENCES, ...data.preferences?.[PREF_KEY] };
}

/** Merges and saves preferences, returning the stored result. */
export async function savePreferences(patch: Partial<Preferences>): Promise<Preferences> {
  const next = { ...(await loadPreferences()), ...patch };
  await api('users.set_preferences', { preferences: { [PREF_KEY]: next }, return_updated: false });
  return next;
}

/** Returns the preferences, an update function, and whether they have loaded. */
export function usePreferences(): [Preferences, (patch: Partial<Preferences>) => Promise<void>, boolean] {
  const [prefs, setPrefs] = useState<Preferences>(DEFAULT_PREFERENCES);
  const [loaded, setLoaded] = useState(false);
  const current = useRef(prefs);
  current.current = prefs;

  useEffect(() => {
    const scope = { cancelled: false };
    const load = async () => {
      try {
        const stored = await loadPreferences();
        if (!scope.cancelled) setPrefs(stored);
      } catch {
        // Keep the defaults when preferences cannot be read.
      } finally {
        if (!scope.cancelled) setLoaded(true);
      }
    };
    void load();
    return () => { scope.cancelled = true; };
  }, []);

  const update = useCallback(async (patch: Partial<Preferences>) => {
    const next = { ...current.current, ...patch };
    current.current = next;
    setPrefs(next);
    await api('users.set_preferences', { preferences: { [PREF_KEY]: next }, return_updated: false });
    if (patch.disableHidpi !== undefined) localStorage.setItem('disableHidpi', String(patch.disableHidpi));
  }, []);

  return [prefs, update, loaded];
}
