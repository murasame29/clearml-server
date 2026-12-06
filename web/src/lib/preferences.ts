import { useCallback, useEffect, useState } from 'react';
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

export async function loadPreferences(): Promise<Preferences> {
  const data = await api<{ preferences: Record<string, unknown> }>('users.get_preferences', {});
  return { ...DEFAULT_PREFERENCES, ...((data.preferences?.[PREF_KEY] ?? {}) as Partial<Preferences>) };
}

export async function savePreferences(patch: Partial<Preferences>): Promise<Preferences> {
  const next = { ...(await loadPreferences()), ...patch };
  await api('users.set_preferences', { preferences: { [PREF_KEY]: next }, return_updated: false });
  return next;
}

export function usePreferences(): [Preferences, (patch: Partial<Preferences>) => Promise<void>, boolean] {
  const [prefs, setPrefs] = useState<Preferences>(DEFAULT_PREFERENCES);
  const [loaded, setLoaded] = useState(false);

  useEffect(() => {
    let cancelled = false;
    void api<{ preferences: Record<string, unknown> }>('users.get_preferences', {})
      .then((data) => {
        const stored = (data.preferences?.[PREF_KEY] ?? {}) as Partial<Preferences>;
        if (!cancelled) setPrefs({ ...DEFAULT_PREFERENCES, ...stored });
      })
      .catch(() => undefined)
      .finally(() => { if (!cancelled) setLoaded(true); });
    return () => { cancelled = true; };
  }, []);

  const update = useCallback(async (patch: Partial<Preferences>) => {
    let next = DEFAULT_PREFERENCES;
    setPrefs((current) => { next = { ...current, ...patch }; return next; });
    await api('users.set_preferences', { preferences: { [PREF_KEY]: { ...next, ...patch } }, return_updated: false });
    if (patch.disableHidpi !== undefined) localStorage.setItem('disableHidpi', String(patch.disableHidpi));
  }, []);

  return [prefs, update, loaded];
}
