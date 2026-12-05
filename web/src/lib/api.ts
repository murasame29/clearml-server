export type ApiMeta = {
  result_code?: number;
  result_msg?: string;
  endpoint?: { name?: string };
};

export type ApiEnvelope<T> = {
  meta?: ApiMeta;
  data: T;
};

const TOKEN_KEY = 'clearml-react-token';
const API_ROOT = (import.meta.env.VITE_API_URL as string | undefined)?.replace(/\/$/, '') ?? '/api';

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

export function getToken(): string | null {
  return localStorage.getItem(TOKEN_KEY);
}

export function setToken(token: string | null): void {
  if (token) {
    localStorage.setItem(TOKEN_KEY, token);
  } else {
    localStorage.removeItem(TOKEN_KEY);
  }
}

export function apiUrl(endpoint: string): string {
  return `${API_ROOT}/${endpoint.replace(/^\//, '')}`;
}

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
  let payload: ApiEnvelope<T> | undefined;
  try {
    payload = text ? (JSON.parse(text) as ApiEnvelope<T>) : undefined;
  } catch {
    payload = undefined;
  }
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

export type LoginMode = {
  mode: 'simple' | 'password';
  fixedUsers: boolean;
  authenticated: boolean;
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

export async function getLoginMode(): Promise<LoginMode> {
  const data = await api<{
    basic: { enabled: boolean; guest?: LoginMode['guest'] };
    authenticated: boolean;
  }>('login.supported_modes', {}, { token: null });
  return {
    mode: data.basic.enabled ? 'password' : 'simple',
    fixedUsers: Boolean(data.basic.enabled),
    authenticated: Boolean(data.authenticated),
    guest: data.basic.guest ?? { enabled: false },
  };
}

export async function getWebCredentials(): Promise<WebCredentials> {
  try {
    const base = import.meta.env.BASE_URL.endsWith('/') ? import.meta.env.BASE_URL : `${import.meta.env.BASE_URL}/`;
    const response = await fetch(`${base}credentials.json`, { cache: 'no-store' });
    if (!response.ok) throw new Error('credentials.json unavailable');
    const data = (await response.json()) as Partial<WebCredentials>;
    if (data.userKey && data.userSecret && data.companyID) {
      return { userKey: data.userKey, userSecret: data.userSecret, companyID: data.companyID };
    }
  } catch {
    // The official web server also falls back to its built-in web credentials.
  }
  return DEFAULT_WEB_CREDENTIALS;
}

export async function getLoginUsers(credentials: WebCredentials): Promise<LoginUser[]> {
  const data = await api<{ users: Array<{ id: string; name: string }> }>(
    'users.get_all',
    {},
    { basic: { key: credentials.userKey, secret: credentials.userSecret } },
  );
  return data.users.map((user) => ({ id: user.id, name: user.name }));
}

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
  const payload = (await response.json()) as ApiEnvelope<{ token: string }>;
  if (!response.ok || (payload.meta?.result_code ?? 200) >= 400 || !payload.data?.token) {
    throw new ApiError(payload.meta?.result_msg || 'Login failed', response.status, 'auth.login');
  }
  return payload.data.token;
}

export async function logout(): Promise<void> {
  try {
    await api('auth.logout', {});
  } finally {
    setToken(null);
  }
}
