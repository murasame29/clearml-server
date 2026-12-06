import { readFileSync } from 'node:fs';
import path from 'node:path';
import { expect, type Page } from '@playwright/test';
import { parseJson, readJson } from '../src/lib/json';
import type { Seed } from './global-setup';

export const API_URL = process.env.E2E_API_URL ?? 'http://127.0.0.1:28008';
const ACCESS_KEY = process.env.E2E_ACCESS_KEY ?? 'EGRTCO8JMSIGI6S39GTP43NFWXDQOW';
const SECRET_KEY = process.env.E2E_SECRET_KEY ?? 'LPEJbGJ6bK4tujQcmrD3i1dbMBDdwUwelVa-LG0K0FFmY9bzH_H0Sw';
const USERNAME = process.env.E2E_USERNAME ?? 'demo';
const PASSWORD = process.env.E2E_PASSWORD ?? 'demo1234';

export type LoginMode = 'simple' | 'password';

/** Subcodes the server returns for an id that does not exist (tasks, models, queues, projects, reports use their own). */
export const NOT_FOUND_SUBCODES = [101, 201, 401, 701];

export type ApiResponse<T> = { httpStatus: number; resultCode: number; subcode: number; message: string; data: T };

type Envelope<T> = { meta?: { result_code?: number; result_subcode?: number; result_msg?: string }; data: T };

/** Basic credentials for the login mode the server runs in. */
export function basicAuthFor(mode: LoginMode): string {
  const [key, secret] = mode === 'password' ? [USERNAME, PASSWORD] : [ACCESS_KEY, SECRET_KEY];
  return `Basic ${Buffer.from(`${key}:${secret}`).toString('base64')}`;
}

/** Calls an endpoint and returns the HTTP status and `meta` without judging them. */
export async function apiRaw<T>(endpoint: string, body: Record<string, unknown>, authorization?: string): Promise<ApiResponse<T>> {
  const response = await fetch(`${API_URL}/${endpoint}`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json', ...(authorization ? { Authorization: authorization } : {}) },
    body: JSON.stringify(body),
  });
  const payload = await readJson<Envelope<T>>(response);
  return {
    httpStatus: response.status,
    resultCode: payload.meta?.result_code ?? 0,
    subcode: payload.meta?.result_subcode ?? 0,
    message: payload.meta?.result_msg ?? response.statusText,
    data: payload.data,
  };
}

/** Calls an endpoint and throws unless both the HTTP status and `meta.result_code` are 200. */
export async function apiChecked<T>(endpoint: string, body: Record<string, unknown>, authorization?: string): Promise<T> {
  const result = await apiRaw<T>(endpoint, body, authorization);
  if (result.httpStatus !== 200 || result.resultCode !== 200) {
    throw new Error(`${endpoint}: HTTP ${result.httpStatus}, result_code ${result.resultCode}: ${result.message}`);
  }
  return result.data;
}

const seedCache: { seed?: Seed } = {};

/** Entities that global-setup created for this run; read lazily because test files load before global-setup runs. */
export function seed(): Seed {
  seedCache.seed ??= parseJson<Seed>(readFileSync(path.join(process.cwd(), 'test-results', 'seed.json'), 'utf8'));
  return seedCache.seed;
}

/** Reads the login mode that global-setup stored for this run. */
export function seededLoginMode(): LoginMode {
  return seed().loginMode;
}

const session: { token?: string } = {};

/** Logs in once per worker with the seeded credentials and returns the bearer token. */
export async function sessionToken(): Promise<string> {
  if (!session.token) {
    const login = await apiChecked<{ token: string }>('auth.login', {}, basicAuthFor(seededLoginMode()));
    session.token = login.token;
  }
  return session.token;
}

/** Authenticated, checked call used by the specs to create, change and clean up data. */
export async function api<T = Record<string, unknown>>(endpoint: string, body: Record<string, unknown> = {}): Promise<T> {
  return apiChecked<T>(endpoint, body, `Bearer ${await sessionToken()}`);
}

/** Authenticated call that returns the response so a spec can assert on a failure. */
export async function apiResult<T = Record<string, unknown>>(endpoint: string, body: Record<string, unknown> = {}): Promise<ApiResponse<T>> {
  return apiRaw<T>(endpoint, body, `Bearer ${await sessionToken()}`);
}

/** Asserts through the API that an entity is gone: its get_by_id call must fail with a not-found subcode. */
export async function expectDeleted(getEndpoint: string, body: Record<string, unknown>): Promise<void> {
  const result = await apiResult(getEndpoint, body);
  expect(result.resultCode, `${getEndpoint} should report the entity as missing`).toBe(400);
  expect(NOT_FOUND_SUBCODES, `${getEndpoint} returned subcode ${result.subcode}: ${result.message}`).toContain(result.subcode);
}

/** Asserts through the API that a filtered list no longer contains any entity. */
export async function expectNoMatches(listEndpoint: string, body: Record<string, unknown>, field: string): Promise<void> {
  const data = await api<Record<string, unknown[]>>(listEndpoint, body);
  expect(data[field] ?? []).toHaveLength(0);
}

/** Bearer token of the user signed in to the page under test. */
export async function pageToken(page: Page): Promise<string> {
  const token = await page.evaluate(() => localStorage.getItem('clearml-react-token'));
  if (!token) throw new Error('the page has no session token; sign in first');
  return token;
}

/** Checked call made as the user signed in to the page, for per-user state such as preferences. */
export async function apiAs<T = Record<string, unknown>>(page: Page, endpoint: string, body: Record<string, unknown> = {}): Promise<T> {
  return apiChecked<T>(endpoint, body, `Bearer ${await pageToken(page)}`);
}
