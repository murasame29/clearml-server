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
  options: { token?: string | null; signal?: AbortSignal } = {},
): Promise<T> {
  const token = options.token === undefined ? getToken() : options.token;
  const headers: Record<string, string> = { 'Content-Type': 'application/json' };
  if (token) headers.Authorization = `Bearer ${token}`;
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

export async function login(accessKey: string, secretKey: string): Promise<string> {
  const credentials = btoa(`${accessKey}:${secretKey}`);
  const response = await fetch(apiUrl('auth.login'), {
    method: 'POST',
    headers: {
      'Content-Type': 'application/json',
      Authorization: `Basic ${credentials}`,
    },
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
