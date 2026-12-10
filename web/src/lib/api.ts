export type ApiMeta = {
  result_code?: number;
  result_msg?: string;
  endpoint?: { name?: string };
};

export type ApiEnvelope<T> = {
  meta?: ApiMeta;
  data: T;
};

import { parseJson, readJson } from './json';

const TOKEN_KEY = 'clearml-react-token';

/** localStorage key of the session token, shared by every tab. */
export const TOKEN_STORAGE_KEY = TOKEN_KEY;
const API_ROOT = import.meta.env.VITE_API_URL?.replace(/\/$/, '') ?? '/api';

export class ApiError extends Error {
  constructor(
    message: string,
    readonly status: number,
    readonly endpoint: string,
  ) {
    super(message);
    this.name = 'ApiError';
  }
}

/** Returns the stored session token. */
export function getToken(): string | null {
  return localStorage.getItem(TOKEN_KEY);
}

/** Stores or clears the session token. */
export function setToken(token: string | null): void {
  if (token) {
    localStorage.setItem(TOKEN_KEY, token);
  } else {
    localStorage.removeItem(TOKEN_KEY);
  }
}

/** Builds the URL of an API endpoint. */
export function apiUrl(endpoint: string): string {
  return `${API_ROOT}/${endpoint.replace(/^\//, '')}`;
}

/** Calls an API endpoint and returns `data`, throwing ApiError on HTTP or `meta.result_code` failures. */
export async function api<T>(
  endpoint: string,
  body: Record<string, unknown> = {},
  options: {
    token?: string | null;
    signal?: AbortSignal;
    basic?: { key: string; secret: string };
  } = {},
): Promise<T> {
  const token = options.token === undefined ? getToken() : options.token;
  const headers: Record<string, string> = { 'Content-Type': 'application/json' };
  if (options.basic) {
    headers.Authorization = `Basic ${btoa(`${options.basic.key}:${options.basic.secret}`)}`;
  } else if (token) {
    headers.Authorization = `Bearer ${token}`;
  }
  const response = await fetch(apiUrl(endpoint), {
    method: 'POST',
    headers,
    body: JSON.stringify(body),
    signal: options.signal,
  });
  const text = await response.text();
  const payload = parseEnvelope<T>(text);
  if (!response.ok || !payload || (payload.meta?.result_code ?? 200) >= 400) {
    if (response.status === 401) {
      setToken(null);
      window.dispatchEvent(new Event('clearml:unauthorized'));
    }
    throw new ApiError(
      payload?.meta?.result_msg || text || response.statusText,
      response.status,
      endpoint,
    );
  }
  return payload.data;
}

function parseEnvelope<T>(text: string): ApiEnvelope<T> | undefined {
  if (!text) return undefined;
  try {
    return parseJson<ApiEnvelope<T>>(text);
  } catch {
    return undefined;
  }
}

export type SSOProvider = {
  name: string;
  displayName: string;
  url: string;
};

export type LoginMode = {
  mode: 'simple' | 'password';
  fixedUsers: boolean;
  authenticated: boolean;
  ssoProviders: SSOProvider[];
  /** When set, the page offers only the SSO providers. */
  ssoExclusive: boolean;
  guest: {
    enabled: boolean;
    username?: string;
    password?: string;
    name?: string;
  };
};

export type WebCredentials = {
  userKey: string;
  userSecret: string;
  companyID: string;
};

export type LoginUser = {
  id: string;
  name: string;
};

const DEFAULT_WEB_CREDENTIALS: WebCredentials = {
  userKey: 'EYVQ385RW7Y2QQUH88CZ7DWIQ1WUHP',
  userSecret: 'XhkH6a6ds9JBnM_MrahYyYdO-wS2bqFSm8gl-V0UZXH26Ydd6Eyi28TeBEoSr6Z3Bes',
  companyID: 'd1bd92a3b039400cbafc60a7a5b1e52b',
};

/** Reads which login mode the server supports. */
export async function getLoginMode(): Promise<LoginMode> {
  const data = await api<{
    basic: { enabled: boolean; guest?: LoginMode['guest'] };
    authenticated: boolean;
    sso_providers?: Array<{ name?: string; display_name?: string; url?: string }>;
    sso_exclusive?: boolean;
  }>('login.supported_modes', {}, { token: null });
  const ssoProviders = (data.sso_providers ?? [])
    .filter((provider) => provider.name && provider.url)
    .map((provider) => ({ name: provider.name ?? '', displayName: provider.display_name || provider.name || '', url: provider.url ?? '' }));
  return {
    mode: data.basic.enabled ? 'password' : 'simple',
    fixedUsers: Boolean(data.basic.enabled),
    authenticated: Boolean(data.authenticated),
    ssoProviders,
    ssoExclusive: Boolean(data.sso_exclusive) && ssoProviders.length > 0,
    guest: data.basic.guest ?? { enabled: false },
  };
}

/** Loads the web app credentials, falling back to the official built-in ones. */
export async function getWebCredentials(): Promise<WebCredentials> {
  try {
    const base = import.meta.env.BASE_URL.endsWith('/') ? import.meta.env.BASE_URL : `${import.meta.env.BASE_URL}/`;
    const response = await fetch(`${base}credentials.json`, { cache: 'no-store' });
    if (!response.ok) throw new Error('credentials.json unavailable');
    const data = await readJson<Partial<WebCredentials>>(response);
    if (data.userKey && data.userSecret && data.companyID) {
      return { userKey: data.userKey, userSecret: data.userSecret, companyID: data.companyID };
    }
  } catch {
    // The official web server also falls back to its built-in web credentials.
  }
  return DEFAULT_WEB_CREDENTIALS;
}

/** Lists the users offered on the simple login page. */
export async function getLoginUsers(credentials: WebCredentials): Promise<LoginUser[]> {
  const data = await api<{ users: Array<{ id: string; name: string }> }>(
    'users.get_all',
    {},
    { basic: { key: credentials.userKey, secret: credentials.userSecret } },
  );
  return data.users.map((user) => ({ id: user.id, name: user.name }));
}

/** Creates a user for simple login and returns its id. */
export async function createLoginUser(credentials: WebCredentials, name: string): Promise<string> {
  const [givenName, ...familyParts] = name.split(/\s+/);
  const id = typeof crypto.randomUUID === 'function'
    ? crypto.randomUUID()
    : `${Date.now()}-${Math.random().toString(16).slice(2)}`;
  const data = await api<{ id: string }>(
    'auth.create_user',
    {
      email: `user-${id}@test.ai`,
      name,
      company: credentials.companyID,
      given_name: givenName,
      family_name: familyParts.join(' ') || givenName,
    },
    { basic: { key: credentials.userKey, secret: credentials.userSecret } },
  );
  return data.id;
}

/** Logs in with key and secret and returns the session token. */
export async function login(accessKey: string, secretKey: string, impersonateUser?: string): Promise<string> {
  const credentials = btoa(`${accessKey}:${secretKey}`);
  const headers: Record<string, string> = {
    'Content-Type': 'application/json',
    Authorization: `Basic ${credentials}`,
  };
  if (impersonateUser) headers['X-Clearml-Impersonate-As'] = impersonateUser;
  const response = await fetch(apiUrl('auth.login'), {
    method: 'POST',
    headers,
    body: '{}',
  });
  const payload = await readJson<ApiEnvelope<{ token: string }>>(response);
  if (!response.ok || (payload.meta?.result_code ?? 200) >= 400 || !payload.data?.token) {
    throw new ApiError(payload.meta?.result_msg || 'Login failed', response.status, 'auth.login');
  }
  return payload.data.token;
}

const SSO_PROVIDER_KEY = 'clearml-react-sso-provider';

/** Remembers which SSO provider the current session came from, so sign-out can end it there. */
export function setSSOProvider(provider: string | null): void {
  if (provider) {
    localStorage.setItem(SSO_PROVIDER_KEY, provider);
  } else {
    localStorage.removeItem(SSO_PROVIDER_KEY);
  }
}

/** Returns the SSO provider of the current session. */
export function getSSOProvider(): string | null {
  return localStorage.getItem(SSO_PROVIDER_KEY);
}

/** Exchanges the session cookie set by the SSO callback for a token. */
export async function loginWithSessionCookie(): Promise<string> {
  const data = await api<{ token: string }>('auth.login', {}, { token: null });
  if (!data.token) throw new ApiError('Login failed', 401, 'auth.login');
  return data.token;
}

/** Ends an SSO session at the server (and the identity provider when single logout is on). It is a POST so that a link or image cannot log the user out. */
export function ssoLogout(provider: string, token: string | null): void {
  const form = document.createElement('form');
  form.method = 'POST';
  form.action = apiUrl(`sso/saml/${encodeURIComponent(provider)}/logout`);
  if (token) {
    const input = document.createElement('input');
    input.type = 'hidden';
    input.name = 'token';
    input.value = token;
    form.appendChild(input);
  }
  document.body.appendChild(form);
  form.submit();
}

/** Logs out and clears the stored token. */
export async function logout(): Promise<void> {
  try {
    await api('auth.logout', {});
  } finally {
    setToken(null);
  }
}
